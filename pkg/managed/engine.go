package managed

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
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

// encoding/json accepts repeated keys and case-insensitive matches. Reject
// ambiguous decisions before decoding, including keys inside plan items.
func uniqueFields(d *json.Decoder, depth int) bool {
	if depth > 4 {
		return false
	}
	t, err := d.Token()
	if err != nil || t == nil {
		return false
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if err != nil || !ok || seen[key] || strings.ToLower(key) != key || !uniqueFields(d, depth+1) {
				return false
			}
			seen[key] = true
		}
		t, err = d.Token()
		return err == nil && t == json.Delim('}')
	case json.Delim('['):
		for d.More() {
			if !uniqueFields(d, depth+1) {
				return false
			}
		}
		t, err = d.Token()
		return err == nil && t == json.Delim(']')
	}
	_, ok := t.(string)
	return ok
}

func decode(text string, out any) error {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") && strings.HasSuffix(text, "```") && len(text) >= 6 {
		header, body, ok := strings.Cut(text, "\n")
		if ok && (header == "```json" || header == "```") {
			text = strings.TrimSpace(strings.TrimSuffix(body, "```"))
		}
	}
	if !utf8.ValidString(text) || !uniqueFields(json.NewDecoder(strings.NewReader(text)), 0) {
		return errors.New("回执缺少明确的 JSON 字段，或包含重复、空值或无效字段")
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("未收到约定的完整 JSON，请检查工具输出或节点说明")
	}
	return nil
}

func parsePlan(text string) ([]Step, string, error) {
	var p plan
	if err := decode(text, &p); err != nil {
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
	if err := decode(text, &d); err != nil {
		return d, err
	}
	if version == "" || d.Version != version || d.Operation != operation {
		return d, errors.New("回执与本次操作或交付版本不符，未采纳")
	}
	if err := clean(&d.Evidence, "验收依据", 5000, true); err != nil {
		return d, err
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
		items, blocked, err := parsePlan(text)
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
		if strings.HasPrefix(text, "BLOCKED:") {
			r.Block(text, now)
			return
		}
		if utf8.RuneCountInString(text) > 12000 {
			r.Block("执行结果超过 12000 字，未将截断内容用于验收", now)
			return
		}
		r.Complete(text, now)
	case Test, Receipt, Review:
		var operation string
		if s.Kind == Receipt {
			operation = s.Operation
			if operation == "" {
				r.Block("测试操作编号缺失，不能核对回执", now)
				return
			}
		}
		d, err := ReadDecision(text, r.Head, operation)
		if err != nil {
			r.invalid(err, now)
			return
		}
		s.Output = d.Evidence
		switch d.Status {
		case "pending":
			s.Next = now.Add(30 * time.Second).UnixMilli()
			r.Waiting = "等待测试平台回执"
		case "pass":
			r.Complete(d.Evidence, now)
		case "blocked":
			r.Block(d.Evidence, now)
		case "rework":
			if r.Repairs >= MaxRepairs {
				r.Block("已达到自动返工上限，请核对结果。"+d.Evidence, now)
				return
			}
			s.State, s.Ended = "rejected", now.UnixMilli()
			r.Current++
			r.Repairs++
			r.rework(d.Evidence)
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
	if r.Head == "" {
		return errors.New("缺少待验收的交付版本")
	}
	kinds := []string{Freeze, Test}
	if r.Project.Check != "" {
		kinds = append(kinds, Receipt)
	}
	kinds = append(kinds, Review)
	// Only the latest generation counts. Even if a repair resulted in the
	// identical commit, never borrow an old test or review from before it.
	need := len(kinds) - 1
	for i := min(r.Current, len(r.Steps)) - 1; i >= 0 && need >= 0; i-- {
		s := r.Steps[i]
		if s.Kind == Execute || s.Kind == Plan {
			break
		}
		if s.Kind == Verify || s.State == "invalid" || s.State == "failed" {
			continue
		}
		if s.Kind != kinds[need] || s.State != "passed" || s.Version != r.Head || s.Output == "" ||
			s.Kind == Receipt && s.Operation == "" {
			break
		}
		need--
	}
	if need >= 0 {
		return errors.New("本版尚未取得完整的测试和独立复核依据")
	}
	if r.Project.Check != "" && r.Previous(Test).Operation != r.Previous(Receipt).Operation {
		return errors.New("测试步骤和平台回执的操作编号不同")
	}
	if r.Project.Mode == Report && r.ReportVersion() != r.Head {
		return errors.New("报告内容已变化，需重新核对")
	}
	return nil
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
	case q.Action == "retry" && r.State == Blocked && r.Step() != nil:
		if r.Retries >= MaxRetries {
			return errors.New("重试次数已达上限，请核对已有成果后另挂需求")
		}
		s := r.Step()
		if s.State == "failed" {
			if s.Task != "" && (s.Kind == Execute || s.Kind == Test && r.Project.Mode == Git) && q.Feedback == "" {
				return errors.New("请先查看已有产物，填写继续处理的要求，避免重复操作")
			}
			r.repeat()
		}
		if q.Feedback != "" {
			r.Feedback = q.Feedback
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
