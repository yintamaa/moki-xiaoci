package managed

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yintamaa/life-agent/pkg/agentjson"
	"github.com/yintamaa/life-agent/pkg/evidence"
)

type item struct {
	Title       string `json:"title"`
	Instruction string `json:"instruction"`
}
type plan struct {
	Items   []item `json:"items"`
	Blocked string `json:"blocked,omitempty"`
}

// A decision is bound to an artifact version, never the status of a chat.
// A platform must also echo its durable operation ID.
type Decision struct {
	Status    string `json:"status"`
	Version   string `json:"version"`
	Evidence  string `json:"evidence"`
	Operation string `json:"operation,omitempty"`
}

func parsePlan(text string) ([]Step, string, error) {
	var p plan
	if err := agentjson.DecodeReply(text, &p); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(p.Blocked) != "" && len(p.Items) == 0 {
		return nil, Short(p.Blocked, 1000), nil
	}
	if len(p.Items) == 0 || len(p.Items) > MaxItems || p.Blocked != "" {
		return nil, "", fmt.Errorf("拆分结果须包含 1 到 %d 项明确的工作", MaxItems)
	}
	titles := map[string]bool{}
	var steps []Step
	for _, it := range p.Items {
		if err := clean(&it.Title, "步骤名", 100, true); err != nil {
			return nil, "", err
		}
		if titles[it.Title] {
			return nil, "", errors.New("拆分结果包含同名步骤，请明确各自要交付的内容")
		}
		titles[it.Title] = true
		if err := clean(&it.Instruction, "工作内容", 2000, true); err != nil {
			return nil, "", err
		}
		s := stage(Execute, it.Title)
		s.Instruction = it.Instruction
		steps = append(steps, s)
	}
	return steps, "", nil
}

func ReadDecision(text, version, operation string) (Decision, error) {
	var d Decision
	if operation != "" && !strings.HasPrefix(strings.TrimSpace(text), "{") {
		return d, errors.New("测试插件须返回一个完整 JSON 对象")
	}
	decode := agentjson.DecodeReply[Decision]
	if operation != "" {
		decode = agentjson.Decode[Decision]
	}
	if err := decode(text, &d); err != nil {
		return d, err
	}
	return validateDecision(d, version, operation)
}

func validateDecision(d Decision, version, operation string) (Decision, error) {
	if version == "" || d.Version != version || d.Operation != operation {
		return d, errors.New("回执与本次操作或交付版本不符，未采纳")
	}
	if err := clean(&d.Evidence, "验收依据", 5000, true); err != nil {
		return d, err
	}
	if d.Status == "pass" && operation == "" && agentjson.BareVerdict(d.Evidence) {
		return d, errors.New("请给出实际操作、观察结果和依据，不能只写通过")
	}
	switch d.Status {
	case "pass", "rework", "blocked":
	case "pending":
		if operation == "" {
			return d, errors.New("测试结果尚不确定")
		}
	default:
		return d, errors.New("只接受明确通过、需要返工或受阻的结论")
	}
	return d, nil
}

func (r *Run) Begin(now time.Time, id string) {
	s := r.Step()
	s.State, s.Started, s.Version = Running, now.UnixMilli(), r.Head
	r.Waiting = ""
	if s.Agent() {
		s.Task = id
		s.Runtime, _ = r.Role()
		if s.Kind == Review && r.Project.Mode == Git && r.recordedTests() {
			s.Proof = &ReviewProof{}
			// Persist the contract before dispatch. A running reviewer from
			// an older Hub must be able to finish using its original schema.
			if r.compatibilityStep() {
				s.Proof.Preserved = &BehaviorCheck{}
			}
		}
		// Allocate the idempotency key before the test turn. A retry of an
		// uncertain submission must look up that same operation, even if a
		// new agent task is required to do so.
		if s.Kind == Test {
			if s.Operation == "" {
				s.Operation = id
			}
			if check := r.receiptStep(); check != nil && check.Operation == "" {
				check.Operation = s.Operation
			}
		}
	} else if s.Kind == Receipt {
		if s.Operation == "" {
			s.Operation = id
		}
	}
}

func (r *Run) receiptStep() *Step {
	if r.Current+1 < len(r.Steps) && r.Steps[r.Current+1].Kind == Receipt {
		return &r.Steps[r.Current+1]
	}
	return nil
}

func (r *Run) Block(reason string, now time.Time) {
	r.NeedsApproval = false
	r.Problem, r.State, r.Waiting = Short(reason, 1500), Blocked, ""
	if s := r.Step(); s != nil && s.State == Running {
		s.State, s.Ended = "failed", now.UnixMilli()
		if s.Output == "" {
			s.Output = r.Problem
		}
	}
}

func (r *Run) Complete(output string, now time.Time) {
	s := r.Step()
	s.State, s.Ended, s.Output = "passed", now.UnixMilli(), Short(output, 12000)
	r.Current++
	r.NeedsApproval = false
	r.Waiting, r.Problem, r.FormatRetries = "", "", 0
}

func (r *Run) invalid(err error, now time.Time) {
	// Only a read-only role may repeat a malformed response automatically.
	_, read := r.Role()
	if read && r.FormatRetries == 0 && r.Step().Agent() {
		r.FormatRetries++
		r.Step().State, r.Step().Ended = "invalid", now.UnixMilli()
		r.Step().Output = err.Error()
		r.repeat()
		return
	}
	r.Block(err.Error(), now)
}

// Consume a final agent result or a strictly bound platform receipt.
// It cannot produce an accepted run. That transition belongs to the user.
func (r *Run) Result(text string, now time.Time) {
	s := r.Step()
	if r.State != Running || s == nil || s.State != Running {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		r.Block("没有取得执行结果，请核对原任务", now)
		return
	}
	switch s.Kind {
	case Plan:
		var items []Step
		var blocked string
		var err error
		if r.Project.Mode == Git {
			items, blocked, err = groups(text, r.Criteria)
		} else {
			items, blocked, err = parsePlan(text)
		}
		if err != nil {
			r.invalid(err, now)
			return
		}
		if blocked != "" {
			r.Block(blocked, now)
			return
		}
		r.Steps = append(r.Steps, items...)
		r.testStages()
		r.Complete(fmt.Sprintf("已拆成 %d 项工作", len(items)), now)
	case Execute:
		if verdict := strings.ToUpper(text); strings.HasPrefix(verdict, "BLOCKED:") || strings.HasPrefix(verdict, "BLOCKED：") || strings.HasPrefix(verdict, "REVIEW_BLOCK") {
			r.Block(text, now)
			return
		}
		if utf8.RuneCountInString(text) > 12000 {
			r.Block("执行结果超过 12000 字，未将截断内容用于验收", now)
			return
		}
		r.Complete(text, now)
	case ControlTest:
		r.controlResult(text, now)
	case Test, Receipt, Review:
		var operation string
		if s.Kind == Receipt {
			operation = s.Operation
			if operation == "" {
				r.Block("测试操作编号缺失，不能核对回执", now)
				return
			}
		}
		var lesson string
		var d Decision
		var err error
		if s.Kind == Review && r.Project.Mode == Git {
			var reply reviewReply
			if err := agentjson.DecodeReply(text, &reply); err != nil {
				r.invalidDecision(text, err, now)
				return
			}
			lesson = strings.TrimSpace(reply.Lesson)
			var proof *ReviewProof
			if s.Proof != nil && reply.Status == "pass" {
				if (s.Proof.Preserved != nil) != (reply.Preserved != nil) {
					r.invalidDecision(text, errors.New("请仅在要求兼容性对照的通过回执中填写 preserved"), now)
					return
				}
				if reply.Evidence != "" {
					r.invalidDecision(text, errors.New("本次复核通过时只填写 checks，不使用文字回执代替逐项反例检查"), now)
					return
				}
				proof, lesson, err = reply.proof()
				if err == nil && proof.Preserved != nil {
					if prior := r.lastAssessment(); prior != nil && prior.State == "passed" && prior.Proof != nil && !proof.independentOf(prior.Proof) {
						err = errors.New("请独立核对另一组输入并写出相应观察，至少一项须提供新的输入与依据")
					}
				}
				if err == nil {
					reply.Evidence, err = r.renderReview(proof)
				}
				if err != nil {
					r.invalidDecision(text, err, now)
					return
				}
			} else if reply.Checks != nil || reply.Preserved != nil {
				r.invalidDecision(text, errors.New("只有本次要求逐项反例的通过回执才能包含 checks"), now)
				return
			}
			d, err = validateDecision(reply.Decision, r.Head, operation)
			if err == nil && proof != nil {
				s.Proof = proof
			}
		} else if s.Kind == Test && r.countMeasurements() {
			d, err = r.readMeasurements(text, s)
		} else {
			d, err = ReadDecision(text, r.Head, operation)
		}
		if err == nil && d.Status == "pass" && s.Kind != Receipt {
			if s.Kind == Review && evidence.CurrentMismatch(lesson) {
				r.Block("复核经验与通过结论冲突，请核对原件和回执", now)
				return
			}
			err = r.coverage(s.Kind, d.Evidence)
		}
		if err != nil {
			r.invalidDecision(text, err, now)
			return
		}
		if r.collectObjections(d, now) {
			return
		}
		s.Output = d.Evidence
		switch d.Status {
		case "pending":
			s.Next = now.Add(30 * time.Second).UnixMilli()
			r.Waiting = "等待测试平台回执"
		case "pass":
			if s.Kind == Test && len(r.RecordFiles()) > 0 && (s.Observation == nil || !s.Observation.Green()) {
				if s.Observation != nil && s.Observation.ScopeError() != nil {
					r.Block(s.Observation.Summary(), now)
					return
				}
				r.Block("未取得可识别的候选测试通过记录，请核对本轮测试命令、退出码和实际执行数量", now)
				return
			}
			if lesson != "" && clean(&lesson, "项目经验", 500, false) == nil {
				s.Lesson = lesson
			}
			r.Complete(d.Evidence, now)
		case "blocked":
			r.Block(d.Evidence, now)
		case "rework":
			r.reject(d.Evidence, now)
		}
	}
}

func (r *Run) rework(reason string) {
	r.Steps = r.Steps[:r.Current]
	if r.Project.Mode == Report {
		r.ReportFrom = r.Current
	}
	s := stage(Execute, "根据反馈修正")
	s.Instruction = reason
	r.Steps = append(r.Steps, s)
	r.testStages()
	r.Feedback = reason
	r.ControlFiles, r.TestOnlyFiles, r.CompareBehavior = nil, nil, false
	r.Head, r.Changes, r.Waiting, r.Problem = "", "", "", ""
	r.State, r.ReadyAt, r.FormatRetries = Running, 0, 0
}

func (r *Run) repeat() {
	s := r.Step()
	copyStep := stage(s.Kind, s.Title)
	copyStep.Instruction = s.Instruction
	// Re-query the original operation after any ambiguous provider result.
	copyStep.Operation = s.Operation
	r.Current++
	r.Steps = append(r.Steps, Step{})
	copy(r.Steps[r.Current+1:], r.Steps[r.Current:])
	r.Steps[r.Current] = copyStep
}

func (r *Run) ReportVersion() string {
	var results []string
	for _, s := range r.Steps[r.ReportFrom:r.Current] {
		if s.Kind == Execute && s.State == "passed" {
			results = append(results, s.Title, s.Output)
		}
	}
	data, _ := json.Marshal(results)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (r *Run) Evidence() error {
	_, err := r.checkEvidence()
	return err
}

// AcceptedLesson selects at most one source, newest first, from the
// reviews that actually authorized the accepted Git delivery. The host
// must recheck the source task, workspace, permissions and note.
func (r *Run) AcceptedLesson() *Step {
	if r.State != Accepted || r.Project.Mode != Git {
		return nil
	}
	s, err := r.checkEvidence()
	if err != nil {
		return nil
	}
	return s
}

func (r *Run) checkEvidence() (*Step, error) {
	if r.Head == "" {
		return nil, errors.New("缺少待验收的交付版本")
	}
	kinds := []string{Freeze, Test}
	if len(r.TestOnlyFiles) > 0 && !r.recordedTests() {
		return nil, errors.New("本次仅修改测试，缺少对应版本的有效执行记录")
	}
	if len(r.ControlFiles) > 0 {
		if err := r.CheckControl(); err != nil {
			return nil, err
		}
		kinds = append(kinds, ControlTest)
	}
	if r.Project.Check != "" {
		kinds = append(kinds, Receipt)
	}
	kinds = append(kinds, Review)
	var lastReview, lesson *Step
	if r.CompareBehavior {
		if len(r.ControlFiles) == 0 {
			return nil, errors.New("兼容性复核缺少对应版本的回归对照")
		}
		kinds = append(kinds, Review)
	}
	// Only the latest generation counts. Even if a repair resulted in the
	// identical commit, never borrow an old test or review from before it.
	need := len(kinds) - 1
	for i := min(r.Current, len(r.Steps)) - 1; i >= 0 && need >= 0; i-- {
		s := r.Steps[i]
		if s.Kind == Execute || s.Kind == Plan {
			break
		}
		// The host rechecks checkout drift on every Verify, including a
		// retry after the user restored a previously modified checkout.
		if s.Kind == Verify {
			continue
		}
		// An earlier invalid attempt is superseded only by a successful
		// retry of that very step. A later failure invalidates older proof.
		if (s.State == "invalid" || s.State == "failed") && need+1 < len(kinds) && s.Kind == kinds[need+1] {
			continue
		}
		if s.Kind != kinds[need] || s.State != "passed" || s.Version != r.Head || s.Output == "" ||
			s.Kind == Receipt && s.Operation == "" {
			break
		}
		if s.Kind == Review && r.CompareBehavior {
			if s.Task == "" || s.Proof == nil || lastReview != nil && (lastReview.Task == s.Task || lastReview.Output == s.Output ||
				lastReview.Proof.Preserved != nil && !lastReview.Proof.independentOf(s.Proof)) {
				return nil, errors.New("需由两次独立的只读复核分别提供当前版本的核查依据")
			}
			lastReview = &r.Steps[i]
		}
		if s.Kind == Test || s.Kind == Review {
			if s.Proof != nil {
				text, err := r.renderReview(s.Proof)
				if s.Kind != Review || err != nil || text != s.Output {
					return nil, errors.New("本次逐项复核记录不完整或与展示依据不符")
				}
			}
			if err := r.coverage(s.Kind, s.Output); err != nil {
				return nil, err
			}
		}
		if s.Kind == Review && s.Lesson != "" {
			if evidence.CurrentMismatch(s.Lesson) {
				return nil, errors.New("复核经验与通过结论冲突，请核对原件和回执")
			}
			if lesson == nil {
				lesson = &r.Steps[i]
			}
		}
		need--
	}
	if need >= 0 {
		return nil, errors.New("本版尚未取得完整的测试和独立复核依据")
	}
	if r.Project.Check != "" && r.Previous(Test).Operation != r.Previous(Receipt).Operation {
		return nil, errors.New("测试步骤和平台回执的操作编号不同")
	}
	if r.Project.Mode == Report && r.ReportVersion() != r.Head {
		return nil, errors.New("报告内容已变化，需重新核对")
	}
	return lesson, nil
}

// Commands apply to the revision the user actually saw.
type Command struct {
	Revision int    `json:"revision"`
	Action   string `json:"action"`
	Feedback string `json:"feedback"`
	Version  string `json:"version"`
}

func (r *Run) Control(q Command, now time.Time) error {
	if r.Revision != q.Revision {
		return errors.New("作业已变化，请刷新后再操作")
	}
	if err := clean(&q.Feedback, "补充意见", 2000, false); err != nil {
		return err
	}
	next := now.Add(time.Duration(r.Minutes) * time.Minute).UnixMilli()
	switch {
	case q.Action == "pause" && r.State == Running:
		r.State = Paused
	case q.Action == "resume" && r.State == Paused:
		r.State = Running
		r.Deadline = next
	case q.Action == "stop" && r.State != Accepted && r.State != Stopped:
		r.NeedsApproval = false
		r.State, r.Waiting, r.NextAt = Stopped, "", 0
		if s := r.Step(); s != nil && s.State == Running {
			s.State, s.Ended = Stopped, now.UnixMilli()
		}
	case (q.Action == "retry" || q.Action == "retest") && r.State == Blocked && r.Step() != nil:
		if r.Retries >= MaxRetries {
			return errors.New("重试次数已达上限，请核对已有成果后另挂需求")
		}
		s := r.Step()
		if q.Action == "retest" {
			if err := r.restartComparison(q); err != nil {
				return err
			}
		} else if s.State == "failed" {
			if s.Task != "" && (s.Kind == Execute || s.Kind == ControlTest || s.Kind == Test && r.Project.Mode == Git) && q.Feedback == "" {
				return errors.New("请先查看已有产物，填写继续处理的要求，避免重复操作")
			}
			r.repeat()
		}
		if q.Action == "retry" && q.Feedback != "" {
			if step := r.Step(); step.Kind == Test || step.Kind == ControlTest {
				step.Instruction = q.Feedback
			} else {
				r.Feedback = q.Feedback
			}
		}
		r.Retries++
		r.Deadline, r.State, r.Problem, r.Waiting = next, Running, "", ""
	case q.Action == "return" && (r.State == Ready || r.State == Blocked) && r.Previous(Execute) != nil:
		if s := r.Step(); s != nil && s.Kind == Execute {
			return errors.New("还有未完成的步骤，请补充后从原步骤继续")
		}
		if q.Feedback == "" {
			return errors.New("请说明还需要修改什么")
		}
		if r.Returns >= MaxReturns {
			return errors.New("已达退回上限，请另挂需求")
		}
		if s := r.Step(); s != nil {
			s.State, s.Ended = "rejected", now.UnixMilli()
			r.Current++
		}
		r.Returns++
		r.Deadline = next
		r.rework(q.Feedback)
	case q.Action == "accept" && r.State == Ready:
		if q.Version != r.Head {
			return errors.New("交付版本已变化，请重新查看")
		}
		if err := r.Evidence(); err != nil {
			return err
		}
		r.State, r.AcceptedAt = Accepted, now.UnixMilli()
		if r.Interval > 0 && r.Superseded == "" {
			r.NextAt = now.Add(time.Duration(r.Interval) * time.Minute).UnixMilli()
		}
		return nil
	case (q.Action == "pause_schedule" || q.Action == "resume_schedule") && r.Interval > 0 && r.Superseded == "" && r.State != Stopped:
		r.SchedulePaused = q.Action == "pause_schedule"
		if !r.SchedulePaused && r.State == Accepted {
			r.NextAt = now.Add(time.Duration(r.Interval) * time.Minute).UnixMilli()
		}
		return nil
	default:
		return errors.New("当前状态不能这样操作，请刷新核对")
	}
	r.Interventions++
	return nil
}
