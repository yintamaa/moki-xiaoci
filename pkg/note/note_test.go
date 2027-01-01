package note

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDraftAndTurn(t *testing.T) {
	draft := Draft{Title: strings.Repeat("测", 31), Instruction: "  执行  ", DoneWhen: []string{" ", " 验证 "}}
	current, err := New(draft)
	if err != nil || current.State != Running || len([]rune(current.Title)) != 30 || current.Instruction != "执行" || len(current.DoneWhen) != 1 || current.DoneWhen[0] != "验证" {
		t.Fatal(current, err)
	}
	draft.DoneWhen = []string{" "}
	if _, err := New(draft); err == nil {
		t.Fatal("empty criteria")
	}
	for status, state := range map[string]string{"idle": Review, "failed": Review, "cancelled": NeedsUser, "done": Closed} {
		patch, changed := current.AfterTurn(status, "失败")
		if !changed || *patch.State != state {
			t.Fatal(status, patch)
		}
		saved := current
		saved.State = state
		if _, repeated := saved.AfterTurn(status, ""); repeated {
			t.Fatal("applied twice", status)
		}
	}
	if _, changed := current.AfterTurn("queued", ""); changed {
		t.Fatal("queued work treated as complete")
	}
}

func TestReworkAndUserDecision(t *testing.T) {
	current := Note{State: Review}
	decision := Decision{Verdict: "rework", MaxRework: 1, Feedback: "重试"}
	first, err := current.Decide(decision)
	if err != nil || *first.Round != 1 || *first.State != Running || current.Round != 0 {
		t.Fatal(first, err)
	}
	current.Round = *first.Round
	second, err := current.Decide(decision)
	if err != nil || *second.State != NeedsUser || *second.Round != 2 {
		t.Fatal(second, err)
	}
	current.State = *second.State
	if _, err := current.Decide(Decision{Verdict: Cancelled}); err == nil {
		t.Fatal("automated decision overrode user")
	}
	if _, err := current.Decide(Decision{Verdict: Accepted, User: true, Busy: true}); err == nil {
		t.Fatal("accepted running work")
	}
	closed, err := current.Decide(Decision{Verdict: Accepted, User: true})
	if err != nil || *closed.State != Closed || *closed.Outcome != Accepted || closed.Checks != nil {
		t.Fatal(closed, err)
	}
	current.State = Closed
	if _, err := current.Resume(); err == nil {
		t.Fatal("resumed closed work")
	}
}

func TestStoredNoteEvidence(t *testing.T) {
	var current Note
	if err := json.Unmarshal([]byte(`{"id":"n","main_id":"main","task_id":"task","state":"review","done_when":["test"],"round":1}`), &current); err != nil {
		t.Fatal(err)
	}
	if current.MainID != "main" || current.TaskID != "task" || current.Round != 1 {
		t.Fatal(current)
	}
	decision := Decision{Verdict: Accepted, RequireEvidence: true, Successful: true, Checks: []Check{{Criterion: "test", Met: true}}}
	if _, err := current.Decide(decision); err == nil {
		t.Fatal("accepted without evidence")
	}
	decision.Checks[0].Evidence = "passed"
	if _, err := current.Decide(decision); err == nil {
		t.Fatal("bare verdict accepted")
	}
	decision.Checks[0].Evidence = "go test ./pkg/note passed"
	patch, err := current.Decide(decision)
	if err != nil || current.Verified() {
		t.Fatal(current, err)
	}
	current.State, current.Outcome, current.Checks = *patch.State, *patch.Outcome, *patch.Checks
	if !current.Verified() {
		t.Fatal(current)
	}
}

func TestAlignChecks(t *testing.T) {
	n := Note{Title: "x", DoneWhen: []string{"a", "b"}}
	if _, err := n.AlignChecks(nil); err == nil {
		t.Fatal("no checks")
	}
	if _, err := n.AlignChecks([]Check{{Criterion: "a", Met: true}}); err == nil {
		t.Fatal("too few")
	}
	if _, err := n.AlignChecks([]Check{{Criterion: "a", Met: false}, {Criterion: "a", Met: true}}); err == nil {
		t.Fatal("duplicate must not mask an unmet criterion")
	}
	got, err := n.AlignChecks([]Check{{Criterion: "b", Met: true}, {Criterion: "a", Met: false}})
	if err != nil || got[0].Criterion != "a" || got[0].Met || got[1].Criterion != "b" {
		t.Fatalf("exact wording reorders: %+v %v", got, err)
	}
	got, err = n.AlignChecks([]Check{{Criterion: "第一条", Met: true}, {Criterion: "第二条", Met: true}})
	if err != nil || got[0].Criterion != "a" || got[1].Criterion != "b" {
		t.Fatalf("paraphrase aligns by order: %+v %v", got, err)
	}
}

func TestRoleCannotRelabelEvidence(t *testing.T) {
	n := Note{State: Review, DoneWhen: []string{"断网重试", "旧版升级"}}
	d := Decision{Successful: true, RequireEvidence: true, Verdict: Accepted, Checks: []Check{{Criterion: "首页", Met: true, Evidence: "首页可见"}, {Criterion: "设置", Met: true, Evidence: "设置可见"}}}
	if _, err := n.Decide(d); err == nil {
		t.Fatal("unrelated checks accepted")
	}
	d.Checks[0].Criterion = "旧版升级"
	d.Checks[1].Criterion = "断网重试"
	if _, err := n.Decide(d); err != nil {
		t.Fatal(err)
	}
}

func TestRejectedOrMisalignedEvidenceIsNotVerified(t *testing.T) {
	n := Note{State: Closed, Outcome: Accepted, DoneWhen: []string{"A", "B"}}
	for _, checks := range [][]Check{
		{{Criterion: "C", Met: true, Evidence: "触发 401"}, {Criterion: "B", Met: true, Evidence: "重试返回 200"}},
		{{Criterion: "A", Met: true, Evidence: "结果一致"}, {Criterion: "B", Met: true, Evidence: "结果一致。"}},
		{{Criterion: "A", Met: true, Evidence: "查询返回第 1 条"}, {Criterion: "B", Met: true, Evidence: "未运行该测试"}},
	} {
		n.Checks = checks
		if n.Verified() {
			t.Fatal(checks)
		}
	}
	if _, err := New(Draft{Title: "A", Instruction: "测试", DoneWhen: []string{"A", " A "}}); err == nil {
		t.Fatal("duplicate criterion")
	}
}

func TestNewRoundOrManualClosureCannotVerifyPreviousChecks(t *testing.T) {
	n := Note{State: Review, DoneWhen: []string{"old"}, Checks: []Check{{Criterion: "old", Met: true, Evidence: "原内容返回 200"}}}
	patches := []Patch{}
	if p, err := n.Decide(Decision{User: true, Verdict: Accepted}); err != nil {
		t.Fatal(err)
	} else {
		patches = append(patches, p)
	}
	if p, err := n.Resume(); err != nil {
		t.Fatal(err)
	} else {
		patches = append(patches, p)
	}
	p, _ := n.AfterTurn("done", "")
	patches = append(patches, p)
	for _, patch := range patches {
		if patch.Checks == nil || len(*patch.Checks) != 0 {
			t.Errorf("prior evidence would be reused: %+v", patch)
		}
	}
}
