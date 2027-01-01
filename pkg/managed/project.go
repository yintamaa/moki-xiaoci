// Package managed defines project-bound delegations, their evidence and
// lifecycle. It has no network, model, filesystem or database dependency.
package managed

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yintamaa/life-agent/pkg/regression"
)

const (
	Git        = "git"
	Report     = "report"
	MaxItems   = 6
	MaxRepairs = 2
	MaxReturns = 6
	MaxRetries = 8
)

// Target is the exact authorized location selected by the user. A workspace
// name alone may refer to a different directory after a reconnect.
type Target struct {
	Node      string `json:"node"`
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	Worktree  bool   `json:"worktree"`
}

type Rules struct {
	Plan    string `json:"plan"`
	Execute string `json:"execute"`
	Test    string `json:"test"`
	Review  string `json:"review"`
}

type Project struct {
	WorkerModel   string `json:"worker_model,omitempty"`
	ReviewerModel string `json:"reviewer_model,omitempty"`
	ID            string `json:"id"`
	Revision      int    `json:"revision"`
	Name          string `json:"name"`
	Target
	Mode     string `json:"mode"`
	Worker   string `json:"worker"`
	Reviewer string `json:"reviewer"`
	Memory   string `json:"memory"`
	// SelectLibrary preselects same-tag notes in the confirmation screen.
	// It is a choice on this exact target, never an authorization by name.
	SelectLibrary bool  `json:"select_library,omitempty"`
	Rules         Rules `json:"rules"`
	// Check is the ID of a host-configured verification adapter. An empty
	// value requests an agent test and never produces a platform receipt.
	Check    string `json:"check,omitempty"`
	Binding  string `json:"binding,omitempty"`
	Archived bool   `json:"archived,omitempty"`
}

func clean(s *string, label string, n int, required bool) error {
	*s = strings.TrimSpace(*s)
	if required && *s == "" {
		return fmt.Errorf("请填写%s", label)
	}
	if strings.ContainsRune(*s, 0) || utf8.RuneCountInString(*s) > n {
		return fmt.Errorf("%s不能包含空字符，最多 %d 字", label, n)
	}
	return nil
}

func (p *Project) Normalize() error {
	if err := clean(&p.Name, "项目名称", 80, true); err != nil {
		return err
	}
	if p.Node == "" || p.Workspace == "" || p.Path == "" {
		return errors.New("请选择确切的执行电脑和工作区")
	}
	if p.Mode != Git && p.Mode != Report {
		return errors.New("请选择隔离开发或只读报告")
	}
	if p.Worker == "" || p.Reviewer == "" {
		return errors.New("请选择执行工具和只读复核工具")
	}
	if err := clean(&p.Memory, "项目记忆", 8000, false); err != nil {
		return err
	}
	for _, v := range []*string{&p.Rules.Plan, &p.Rules.Execute, &p.Rules.Test, &p.Rules.Review} {
		if err := clean(v, "节点说明", 3000, false); err != nil {
			return err
		}
	}
	if p.Mode == Report && p.Check != "" {
		return errors.New("只读报告不使用代码测试插件")
	}
	return nil
}

type Demand struct {
	Title     string `json:"title"`
	Goal      string `json:"goal"`
	Criteria  string `json:"criteria"`
	Reference string `json:"reference,omitempty"`
	Minutes   int    `json:"minutes"`
	Interval  int    `json:"interval,omitempty"`
}

func (d *Demand) Normalize() error {
	if err := clean(&d.Goal, "需求", 8000, true); err != nil {
		return err
	}
	if err := clean(&d.Title, "标题", 100, false); err != nil {
		return err
	}
	if d.Title == "" {
		d.Title = Short(strings.Split(d.Goal, "\n")[0], 60)
	}
	if err := clean(&d.Criteria, "验收标准", 4000, true); err != nil {
		return err
	}
	if err := clean(&d.Reference, "测试单号", 200, false); err != nil {
		return err
	}
	if d.Minutes == 0 {
		d.Minutes = 120
	}
	if d.Minutes < 5 || d.Minutes > 1440 {
		return errors.New("每轮时限应为 5 到 1440 分钟")
	}
	if d.Interval != 0 && (d.Interval < 5 || d.Interval > 43200) {
		return errors.New("重复间隔应为 5 到 43200 分钟")
	}
	return nil
}

func Short(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n]) + "…"
	}
	return s
}

const (
	Running  = "running"
	Paused   = "paused"
	Blocked  = "blocked"
	Ready    = "ready"
	Accepted = "accepted"
	Stopped  = "stopped"

	Prepare     = "prepare"
	Plan        = "plan"
	Execute     = "execute"
	Freeze      = "freeze"
	Test        = "test"
	ControlTest = "control"
	Receipt     = "receipt"
	Review      = "review"
	Verify      = "verify"
)

type Step struct {
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Instruction string `json:"instruction,omitempty"`
	State       string `json:"state"`
	Task        string `json:"task,omitempty"`
	Output      string `json:"output,omitempty"`
	Runtime     string `json:"runtime,omitempty"`
	Version     string `json:"version,omitempty"`
	Started     int64  `json:"started,omitempty"`
	Ended       int64  `json:"ended,omitempty"`
	// Operation stays stable for a verification provider across status reads.
	Operation   string                  `json:"operation,omitempty"`
	Approvals   int                     `json:"approvals,omitempty"`
	Next        int64                   `json:"next,omitempty"`
	Observation *regression.Observation `json:"observation,omitempty"`
	Lesson      string                  `json:"lesson,omitempty"`
	// Set when dispatching a new review with a verified regression control.
	// Older in-flight reviews keep their original numbered-text contract.
	Proof *ReviewProof `json:"review_proof,omitempty"`
}

func (s Step) Agent() bool {
	return s.Kind == Plan || s.Kind == Execute || s.Kind == Review || s.Kind == Test || s.Kind == ControlTest
}

type Run struct {
	ID        string      `json:"id"`
	Revision  int         `json:"revision"`
	Project   Project     `json:"project"`
	Knowledge []Reference `json:"knowledge,omitempty"`
	Demand
	State      string `json:"state"`
	Current    int    `json:"current"`
	Steps      []Step `json:"steps"`
	Created    int64  `json:"created"`
	Updated    int64  `json:"updated"`
	Deadline   int64  `json:"deadline"`
	ReadyAt    int64  `json:"ready_at,omitempty"`
	AcceptedAt int64  `json:"accepted_at,omitempty"`
	Base       string `json:"base,omitempty"`
	Head       string `json:"head,omitempty"`
	// A repaired report replaces the prior body. Keep earlier attempts only
	// in the timeline, outside the new digest and verification context.
	ReportFrom    int      `json:"report_from,omitempty"`
	Directory     string   `json:"directory,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Changes       string   `json:"changes,omitempty"`
	ControlFiles  []string `json:"control_files,omitempty"`
	TestOnlyFiles []string `json:"test_only_files,omitempty"`
	// Pinned when the candidate is frozen. Older jobs keep the single
	// review they were submitted with.
	CompareBehavior bool   `json:"compare_behavior,omitempty"`
	Problem         string `json:"problem,omitempty"`
	Waiting         string `json:"waiting,omitempty"`
	Repairs         int    `json:"repairs"`
	Returns         int    `json:"returns"`
	Retries         int    `json:"retries"`
	Interventions   int    `json:"interventions"`
	Approvals       int    `json:"approvals"`
	CancelTask      string `json:"cancel_task,omitempty"`
	Predecessor     string `json:"predecessor,omitempty"`
	NeedsApproval   bool   `json:"needs_approval,omitempty"`
	Feedback        string `json:"feedback,omitempty"`
	FormatRetries   int    `json:"format_retries,omitempty"`
	// Only the newest scheduled instance can own another due date.
	Series         string `json:"series,omitempty"`
	NextAt         int64  `json:"next_at,omitempty"`
	SchedulePaused bool   `json:"schedule_paused,omitempty"`
	Superseded     string `json:"superseded,omitempty"`
}

func stage(kind, title string) Step { return Step{Kind: kind, Title: title, State: "pending"} }
func New(id string, p Project, d Demand, now time.Time) Run {
	r := Run{ID: id, Project: p, Demand: d, State: Running, Created: now.UnixMilli(), Updated: now.UnixMilli(), Deadline: now.Add(time.Duration(d.Minutes) * time.Minute).UnixMilli()}
	if p.Mode == Git {
		r.Branch = "moki/" + id
		r.Steps = append(r.Steps, stage(Prepare, "准备隔离副本"))
	}
	r.Steps = append(r.Steps, stage(Plan, "拆分需求"))
	if d.Interval > 0 {
		r.Series = id
	}
	return r
}

func (r *Run) Step() *Step {
	if r.Current < 0 || r.Current >= len(r.Steps) {
		return nil
	}
	return &r.Steps[r.Current]
}

func (r *Run) Previous(kind string) *Step {
	for i := min(len(r.Steps), r.Current) - 1; i >= 0; i-- {
		if r.Steps[i].Kind == kind {
			return &r.Steps[i]
		}
	}
	return nil
}

func (r *Run) testStages() {
	label := "测试与验收检查"
	if r.Project.Mode == Report {
		label = "核查报告依据"
	}
	r.Steps = append(r.Steps, stage(Freeze, "固定交付版本"), stage(Test, label))
	if r.Project.Check != "" {
		r.Steps = append(r.Steps, stage(Receipt, "核验平台测试回执"))
	}
	r.Steps = append(r.Steps, stage(Review, "独立只读复核"), stage(Verify, "核对验收证据"))
}

func (r *Run) Role() (string, bool) {
	s := r.Step()
	if s != nil && (s.Kind == Review || s.Kind == Plan) {
		return r.Project.Reviewer, true
	}
	return r.Project.Worker, r.Project.Mode == Report
}

func (r *Run) Model() string {
	if s := r.Step(); s != nil && (s.Kind == Plan || s.Kind == Review) {
		return r.Project.ReviewerModel
	}
	return r.Project.WorkerModel
}
