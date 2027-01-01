package managed

import (
	"encoding/json"
	"strings"
	"testing"
)

func firstGate(t *testing.T) Run {
	t.Helper()
	r := comparison(t)
	r.Step().Observation = sample(false)
	result(&r, decision(&r, "pass"))
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧实现覆盖了原有文件"}`)
	if r.Step().Kind != Review {
		t.Fatal(r.Problem)
	}
	return r
}

func TestBothReviewsBeforeOneRepair(t *testing.T) {
	const issue = `{"status":"rework","version":"candidate","evidence":"切换目录后同名的新文件会覆盖旧文件"}`
	const other = `{"status":"rework","version":"candidate","evidence":"取消一次保存后仍创建了两个空白文件"}`
	const stop = `{"status":"blocked","version":"candidate","evidence":"缺少必要证据，无法读取原件"}`
	a := firstGate(t)
	result(&a, firstReview)
	a.Begin(start, "separate")
	want := a.Prompt()
	for _, reply := range []string{other, compatibilityReview, stop} {
		r := firstGate(t)
		result(&r, issue)
		if r.Step().Kind != Review || r.Repairs != 0 || r.Previous(Review).State != "rejected" || r.Feedback != "" || r.Evidence() == nil {
			t.Fatal("editor already called before independent review", r.Step().Kind, r.State, r.Repairs)
		}
		raw, e := json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		r = Run{}
		if e = json.Unmarshal(raw, &r); e != nil {
			t.Fatal(e)
		}
		r.Begin(start, "separate")
		if r.Prompt() != want || r.Step().Proof == nil || r.Step().Proof.Preserved == nil || strings.Contains(r.Prompt(), "切换目录后") {
			t.Fatal("prior verdict changed the compatibility request")
		}
		r.Result(reply, start)
		if r.Evidence() == nil || r.AcceptedLesson() != nil {
			t.Fatal("negative verdict overturned")
		}
		if reply == stop {
			if r.State != Blocked || r.Repairs != 0 {
				t.Fatal("blocked opinion lost")
			}
			continue
		}
		if r.Repairs != 1 || r.Step().Kind != Execute || r.Head != "" || len(r.ControlFiles) != 0 || r.CompareBehavior {
			t.Fatal("expected one fresh repair", r.Problem)
		}
		p := r.Prompt()
		if strings.Count(p, "切换目录后同名的新文件") != 1 || strings.Contains(p, "核对已有路径") || strings.Contains(p, "只保留原始内容") || (reply == other) != (strings.Count(p, "两个空白文件") == 1) {
			t.Fatal("editor needs both objections once, never the other reviewer's endorsement")
		}
	}
}

func TestPendingObjectionSurvivesRetryAndStopsAtLimit(t *testing.T) {
	const reject = `{"status":"rework","version":"candidate","evidence":"相邻文件名发生冲突时会覆盖已有内容"}`
	r := firstGate(t)
	result(&r, reject)
	if r.Step().Kind != Review {
		t.Fatal("second reviewer missing")
	}
	result(&r, `{"status":"pass","version":"candidate"}`)
	if r.Step().Kind != Review || r.FormatRetries != 1 || strings.Contains(r.Prompt(), "相邻文件名") {
		t.Fatal("lost blind retry")
	}
	result(&r, compatibilityReview)
	if r.Repairs != 1 || r.Step().Kind != Execute || !strings.Contains(r.Prompt(), "相邻文件名") {
		t.Fatal("stale opinion lost")
	}
	r = firstGate(t)
	r.Repairs = MaxRepairs
	result(&r, reject)
	if r.State != Blocked || r.Repairs != MaxRepairs || !strings.Contains(r.Problem, "相邻文件名") {
		t.Fatal("repair limit changed")
	}
	r = firstGate(t)
	result(&r, `{"status":"rework","version":"other","evidence":"版本不匹配"}`)
	if r.State != Blocked || r.Repairs != 0 {
		t.Fatal("wrong version should block immediately")
	}
}

func TestRejectedReviewCannotBeJoinedAcrossTasksOrCommits(t *testing.T) {
	const reject = `{"status":"rework","version":"candidate","evidence":"同名文件覆盖了先前版本"}`
	for _, reply := range []string{reject, compatibilityReview} {
		for _, sameTask := range []bool{false, true} {
			r := firstGate(t)
			result(&r, reject)
			id := "another-task"
			if sameTask {
				id = r.Previous(Review).Task
			} else {
				r.Previous(Review).Version = "older"
			}
			r.Begin(start, id)
			r.Result(reply, start)
			if r.State != Blocked || r.Repairs != 0 || r.Evidence() == nil {
				t.Fatal("invalid pair was used for a decision", r.State, r.Repairs)
			}
		}
	}
}
