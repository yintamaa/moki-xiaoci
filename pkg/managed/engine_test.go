package managed

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)

const grouped = `{"items":[{"criteria":[1]}]}`
const single = `{"items":[{"title":"检查","instruction":"提供依据"}]}`

func demand(t *testing.T, mode string) Run {
	t.Helper()
	p := Project{ID: "project", Name: "相册", Mode: mode, Target: Target{Node: "one", Workspace: "photo", Path: "/tmp/repo"}, Worker: "worker", Reviewer: "review", Memory: "同名保留", Rules: Rules{"先找反例", "区分内容", "三份同名", "核对旧版"}}
	d := Demand{Goal: "处理同名文件", Criteria: "不覆盖原图"}
	if p.Normalize() != nil || d.Normalize() != nil {
		t.Fatal("invalid fixture")
	}
	return New("job", p, d, start)
}

func result(r *Run, text string) { r.Begin(start, fmt.Sprint(r.Current)); r.Result(text, start) }
func seal(r *Run) {
	r.Begin(start, "seal")
	r.Head = r.ReportVersion()
	r.Step().Version = r.Head
	r.Complete("frozen "+r.Head, start)
}
func decision(r *Run, status string) string {
	return fmt.Sprintf(`{"status":%q,"version":%q,"evidence":"三份文件内容均已核对"}`, status, r.Head)
}
func ready(t *testing.T, r *Run) {
	t.Helper()
	seal(r)
	result(r, decision(r, "pass"))
	result(r, decision(r, "pass"))
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	r.Begin(start, "verify")
	r.Complete("checked", start)
	r.ReadyAt = start.UnixMilli()
	r.State = Ready
}

func TestReportRepairAndVersionedAcceptance(t *testing.T) {
	r := demand(t, Report)
	result(&r, "```json\n"+single+"\n```")
	if s := r.Step(); s.Kind != Execute || !strings.Contains(r.Prompt(), s.Instruction) {
		t.Fatal(s)
	}
	result(&r, "第一次分析")
	seal(&r)
	old := r.Head
	result(&r, decision(&r, "pass"))
	if r.Evidence() == nil {
		t.Fatal("review missing")
	}
	result(&r, decision(&r, "rework"))
	if r.Repairs != 1 || r.Step().Kind != Execute || r.Head != "" || r.Evidence() == nil || r.Card().AgentDone {
		t.Fatal("rework kept old evidence")
	}
	if !strings.Contains(r.Prompt(), "第一次分析") || !strings.Contains(r.Prompt(), "完整新版") {
		t.Fatal("no context for report correction")
	}
	result(&r, "第二次分析")
	version := r.ReportVersion()
	r.Steps[1].Output = "过期的分析"
	if r.ReportFrom == 0 || r.ReportVersion() != version {
		t.Fatal("old report changes the current digest")
	}
	if r.Card().Reviewed || !r.Card().AgentDone {
		t.Fatal("agent is not reviewer")
	}
	ready(t, &r)
	for i, s := range r.Steps[r.ReportFrom:] {
		if s.Kind != Test && s.Kind != Review {
			continue
		}
		view := r
		view.Current = r.ReportFrom + i
		if prompt := view.Prompt(); strings.Contains(prompt, "过期的分析") || !strings.Contains(prompt, "第二次分析") {
			t.Fatal("reviewer received the wrong generation of the report")
		}
	}
	if !r.Card().Reviewed || r.AcceptedAt != 0 {
		t.Fatal("premature acceptance")
	}
	if r.Control(Command{Action: "accept", Version: old}, start) == nil {
		t.Fatal("old version accepted")
	}
	if r.Control(Command{Action: "accept", Version: r.Head, Revision: 9}, start) == nil {
		t.Fatal("stale page accepted")
	}
	if r.Control(Command{Action: "return", Version: r.Head}, start) == nil {
		t.Fatal("missing feedback")
	}
	if err := r.Control(Command{Action: "return", Feedback: "补充证据"}, start); err != nil {
		t.Fatal(err)
	}
	result(&r, "最终分析")
	ready(t, &r)
	r.Previous(Execute).Output += "改动"
	if r.Control(Command{Action: "accept", Version: r.Head}, start) == nil {
		t.Fatal("mutated version accepted")
	}
	r.Previous(Execute).Output = "最终分析"
	if err := r.Control(Command{Action: "accept", Version: r.Head}, start); err != nil {
		t.Fatal(err)
	}
	if r.Returns != 1 || r.Repairs != 1 || r.Interventions != 1 || r.State != Accepted || r.Due() != 0 {
		t.Fatalf("wrong counts %+v", r.Card())
	}
}

func TestUncertainEvidenceAndLimits(t *testing.T) {
	for _, bad := range []string{"ok", "{}", "[]", single + "{}", `{"items":[{"title":"x","instruction":"x","tool":"bash"}]}`, `{"items":[{"title":"t","instruction":"x"},{"title":"t","instruction":"y"}]}`} {
		r := demand(t, Report)
		result(&r, bad)
		if r.State != Running || r.FormatRetries != 1 || r.Step().Kind != Plan {
			t.Fatal(bad)
		}
		result(&r, bad)
		if r.State != Blocked || r.Due() != 0 {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"pass", "{}", "", `{"status":"pass","version":"x","evidence":""}`, `{"status":"pass","version":"other","evidence":"ok"}`, `{"status":"pending","version":"x","evidence":"ok"}`, `{"status":"pass","version":"x","evidence":"ok","operation":"other"}`} {
		if _, err := ReadDecision(bad, "x", ""); err == nil {
			t.Fatal("unsafe decision", bad)
		}
	}
	r := demand(t, Report)
	result(&r, single)
	for i := 0; i <= MaxRepairs; i++ {
		result(&r, "updated")
		seal(&r)
		result(&r, decision(&r, "rework"))
	}
	if r.Repairs != MaxRepairs || r.State != Blocked || r.Previous(Review) != nil {
		t.Fatal(r.Card())
	}
}

func TestCheckIdentityAndBackoff(t *testing.T) {
	r := demand(t, Git)
	r.Project.Check = "internal@1"
	r.Begin(start, "")
	r.Complete("clone", start)
	result(&r, grouped)
	result(&r, "changes")
	seal(&r)
	r.Begin(start, "pinned")
	if !strings.Contains(r.Prompt(), "pinned") {
		t.Fatal("test turn missing operation")
	}
	r.Result(decision(&r, "pass"), start)
	if r.Step().Kind != Receipt || r.Step().Agent() {
		t.Fatal("missing verification")
	}
	r.Begin(start, "different")
	receipt := Decision{Status: "pending", Operation: "pinned", Version: r.Head, Evidence: "运行中"}
	b, _ := json.Marshal(receipt)
	r.Result(string(b), start)
	if r.Due() != start.Add(30*time.Second).UnixMilli() {
		t.Fatal("early poll")
	}
	r.Result(decision(&r, "pass"), start)
	if r.State != Blocked || r.Due() != 0 {
		t.Fatal("missing operation")
	}
	if err := r.Control(Command{Action: "retry"}, start); err != nil {
		t.Fatal(err)
	}
	r.Begin(start, "new")
	if r.Step().Operation != "pinned" {
		t.Fatal("retry allocated a new operation")
	}
	receipt.Status = "pass"
	b, _ = json.Marshal(receipt)
	r.Result(string(b), start)
	result(&r, decision(&r, "pass"))
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	r.Previous(Receipt).Operation = "other"
	if r.Evidence() == nil {
		t.Fatal("wrong test operation")
	}
	r.Previous(Receipt).Operation = "pinned"
	r.Previous(Receipt).Version = "changed"
	if r.Evidence() == nil {
		t.Fatal("wrong receipt version")
	}
}

func TestScheduledDelegationAndLimits(t *testing.T) {
	r := demand(t, Report)
	r.Interval = 10
	result(&r, single)
	result(&r, "analysis")
	ready(t, &r)
	if r.Due() != 0 {
		t.Fatal("start before acceptance")
	}
	if err := r.Control(Command{Action: "accept", Version: r.Head}, start); err != nil {
		t.Fatal(err)
	}
	if r.Due() != start.Add(10*time.Minute).UnixMilli() {
		t.Fatal("bad schedule")
	}
	if r.Control(Command{Action: "pause_schedule"}, start) != nil || r.Due() != 0 {
		t.Fatal("pause schedule")
	}
	if r.Control(Command{Action: "resume_schedule"}, start.Add(time.Hour)) != nil || r.Due() <= start.Add(time.Hour).UnixMilli() {
		t.Fatal("catch-up run")
	}
	if r.Control(Command{Action: "return", Feedback: "more"}, start) == nil {
		t.Fatal("accepted run should be immutable")
	}
	r.Project.Check = "disallowed"
	if r.Project.Normalize() == nil {
		t.Fatal("read-only platform check")
	}
	for _, mins := range []int{-1, 1, 1441} {
		d := r.Demand
		d.Minutes = mins
		if d.Normalize() == nil {
			t.Fatalf("invalid budget %d", mins)
		}
	}
}

func TestPromptScopeAndRole(t *testing.T) {
	r := demand(t, Git)
	r.Begin(start, "")
	r.Complete("clone", start)
	for _, stage := range []struct {
		rule, rt string
		read     bool
	}{{"先找反例", "review", true}, {"区分内容", "worker", false}, {"三份同名", "worker", false}, {"核对旧版", "review", true}} {
		prompt := r.Prompt()
		rt, ro := r.Role()
		if !strings.Contains(prompt, r.Project.Memory) || !strings.Contains(prompt, stage.rule) || !strings.Contains(prompt, r.Criteria) || rt != stage.rt || ro != stage.read {
			t.Fatal(prompt)
		}
		switch r.Step().Kind {
		case Plan:
			result(&r, grouped)
		case Execute:
			result(&r, "done")
			seal(&r)
		default:
			result(&r, decision(&r, "pass"))
		}
	}
}

func TestRejectConflictingEvidenceOrStaleGeneration(t *testing.T) {
	for _, bad := range []string{
		`{"status":"blocked","status":"pass","version":"v","evidence":"ok"}`,
		`{"STATUS":"pass","version":"v","evidence":"ok"}`,
		`{"status":"pass","version":"v","evidence":"ok","operation":null}`,
		`{"status":"pass","version":"v","evid\u0065nce":"a","evidence":"ok"}`,
	} {
		if _, err := ReadDecision(bad, "v", ""); err == nil {
			t.Fatal("ambiguous decision", bad)
		}
	}
	if _, _, err := parsePlan(`{"items":[{"title":"x","title":"y","instruction":"ok"}]}`); err == nil {
		t.Fatal("ambiguous plan")
	}
	r := demand(t, Git)
	r.Begin(start, "")
	r.Complete("clone", start)
	result(&r, grouped)
	result(&r, "result")
	ready(t, &r)
	prev := r.Head
	if err := r.Control(Command{Action: "return", Feedback: "检查相同提交"}, start); err != nil {
		t.Fatal(err)
	}
	result(&r, "double checked")
	r.Begin(start, "")
	r.Head = prev
	r.Step().Version = prev
	r.Complete("same tree", start)
	if r.Evidence() == nil || strings.Contains(r.Prompt(), "三份文件内容均已核对") {
		t.Fatal("inherited evidence from prior generation")
	}
}

func TestUncertainTestSubmissionUsesOriginalOperation(t *testing.T) {
	r := demand(t, Git)
	r.Project.Check = "ci@1"
	r.Begin(start, "")
	r.Complete("clone", start)
	result(&r, grouped)
	result(&r, "result")
	seal(&r)
	r.Begin(start, "once")
	r.Result("unexpected", start)
	if r.State != Blocked || r.Control(Command{Action: "retry"}, start) == nil {
		t.Fatal("uncertain submission replayed")
	}
	if err := r.Control(Command{Action: "retry", Feedback: "只核对原测试"}, start); err != nil {
		t.Fatal(err)
	}
	r.Begin(start, "second")
	if r.receiptStep().Operation != "once" || !strings.Contains(r.Prompt(), "once") {
		t.Fatal("lost testing identity")
	}
	r.Result(decision(&r, "pass"), start)
	r.Begin(start, "third")
	if r.Step().Operation != "once" {
		t.Fatal("receipt mismatch")
	}
}

func TestBarePass(t *testing.T) {
	if _, err := ReadDecision(`{"status":"pass","version":"v","evidence":"ok"}`, "v", ""); err == nil {
		t.Fatal("bare pass")
	}
}

func TestCriteriaCoverage(t *testing.T) {
	criteria := "断网重试\n\n旧版升级"
	for _, bad := range []string{"1. 断网重试成功", "1. 断网重试成功\n1. 覆盖安装成功", "1. 重连成功\n2. ok"} {
		if checkCoverage(criteria, bad) == nil {
			t.Error(bad)
		}
	}
	if err := checkCoverage(criteria, "1. 断网重试成功\n2. 覆盖安装保留配对"); err != nil {
		t.Fatal(err)
	}
}

func TestCoverageRetry(t *testing.T) {
	r := demand(t, Report)
	r.Criteria = "断网重试\n旧版升级"
	result(&r, single)
	result(&r, "分析报告")
	seal(&r)
	full := strings.Replace(decision(&r, "pass"), "三份文件内容均已核对", `1. 断网重试成功\n2. 升级保留配对`, 1)
	for _, kind := range []string{Test, Review} {
		if !strings.Contains(r.Prompt(), "共 2 项") {
			t.Fatal(r.Prompt())
		}
		result(&r, decision(&r, "pass"))
		if r.Step().Kind != kind || r.FormatRetries != 1 {
			t.Fatal(r.Step())
		}
		result(&r, full)
	}
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
}
