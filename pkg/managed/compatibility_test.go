package managed

import (
	"encoding/json"
	"strings"
	"testing"
)

const firstReview = `{"status":"pass","version":"candidate","checks":[{"item":1,"probe":"同名文件的内容不同","observed":"能依次读取三个文件的字节"}]}`
const compatibilityReview = `{"status":"pass","version":"candidate","checks":[{"item":1,"probe":"一个原图重复导入两次","observed":"核对已有路径和写入逻辑，两版都只保留原始内容"}],"preserved":{"input":"导入一张同名同内容原图，比较文件数","before":1,"after":1}}`

func reviewed(t *testing.T) Run {
	t.Helper()
	r := comparison(t)
	r.Step().Observation = sample(false)
	result(&r, decision(&r, "pass"))
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"失败时读到了第二份文件的内容"}`)
	result(&r, firstReview)
	return r
}

func TestAcceptedLessonUsesOnlyTheVerifiedReviewPair(t *testing.T) {
	r := reviewed(t)
	a := r.Previous(Review)
	a.Lesson = "核对同名文件的内容与顺序"
	task := a.Task
	result(&r, compatibilityReview)
	if r.AcceptedLesson() != nil {
		t.Fatal("learned before acceptance")
	}
	r.State = Accepted
	if s := r.AcceptedLesson(); s == nil || s.Task != task {
		t.Fatal("discarded this version's primary lesson")
	}
	b := r.Previous(Review)
	b.Lesson = "核对重复导入后保留的内容"
	if s := r.AcceptedLesson(); s != b {
		t.Fatal("did not prefer the last reviewed lesson")
	}
	b.Version = "other"
	if r.AcceptedLesson() != nil {
		t.Fatal("incomplete evidence authorized learning")
	}
	b.Version = r.Head
	for i := range r.Steps {
		r.Steps[i].Lesson = ""
	}
	stale := *b
	stale.Lesson = "已被后续交付取代"
	r.Steps = append([]Step{stale}, r.Steps...)
	r.Current++
	if r.Evidence() != nil || r.AcceptedLesson() != nil {
		t.Fatal("borrowed an older lesson for the same commit")
	}
}

func TestPreservedObservableCannotBeAnAgreement(t *testing.T) {
	for _, value := range []string{`"相同"`, `"无变化"`, `"unchanged"`, `"same as before"`} {
		r := reviewed(t)
		reply := strings.NewReplacer(`"before":1`, `"before":`+value, `"after":1`, `"after":`+value).Replace(compatibilityReview)
		result(&r, reply)
		if r.Evidence() == nil || r.FormatRetries != 1 {
			t.Fatal("a bare agreement replaced an observation", value)
		}
	}
}

func TestFirstCandidateNeedsBlindCompatibilityCheck(t *testing.T) {
	r := reviewed(t)
	if r.Step().Kind != Review || r.Evidence() == nil {
		t.Fatal("first candidate went directly to verification")
	}
	r.Begin(start, "blind")
	p := r.Prompt()
	if !strings.Contains(p, `"preserved"`) || strings.Contains(p, "三个文件的字节") || strings.Contains(p, "失败时读到了") {
		t.Fatal("missing or contaminated comparison")
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"extra":     strings.Replace(compatibilityReview, `"after":1`, `"after":2,"extra":"label"`, 1),
		"type":      strings.Replace(compatibilityReview, `"after":1`, `"after":"1"`, 1),
		"flag":      strings.Replace(compatibilityReview, `"before":1,"after":1`, `"before":false,"after":"false"`, 1),
		"order":     strings.Replace(compatibilityReview, `"before":1,"after":1`, `"before":[1,2],"after":[2,1]`, 1),
		"precision": strings.Replace(compatibilityReview, `"before":1,"after":1`, `"before":9007199254740992,"after":9007199254740993`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			var v Run
			if err := json.Unmarshal(b, &v); err != nil {
				t.Fatal(err)
			}
			v.Result(text, start)
			if v.State != Blocked || v.FormatRetries != 0 || v.Evidence() == nil {
				t.Fatal("lost conflicting compatibility result", v.State)
			}
		})
	}
	for _, text := range []string{firstReview, strings.Replace(compatibilityReview, `"after":1`, `"after":1,"after":1`, 1), strings.Replace(compatibilityReview, `"after":1`, `"after":null`, 1)} {
		var v Run
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		v.Result(text, start)
		if v.Evidence() == nil || v.Step().Kind != Review || v.FormatRetries != 1 {
			t.Fatal("malformed guard was not independently retried")
		}
		result(&v, compatibilityReview)
		if err := v.Evidence(); err != nil {
			t.Fatal(err)
		}
	}
	r.Result(compatibilityReview, start)
	if err := r.Evidence(); err != nil || !strings.Contains(r.Previous(Review).Output, "导入一张同名") {
		t.Fatal("lost evidence", err, r.Problem)
	}
	r.Previous(Review).Proof.Preserved.After = json.RawMessage(`2`)
	if r.Evidence() == nil {
		t.Fatal("changed result reused at acceptance")
	}
}

func TestCompatibilityReceiptUpgradeAndIndependence(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{`["",false,1]`, `[ "", false, 1 ]`},
		{`"\u0061"`, `"a"`},
		{`false`, `false`},
	} {
		r := reviewed(t)
		reply := strings.Replace(compatibilityReview, `"before":1,"after":1`, `"before":`+tc.before+`,"after":`+tc.after, 1)
		result(&r, reply)
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var v Run
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		if err := v.Evidence(); err != nil {
			t.Fatalf("%s: %v", tc.before, err)
		}
	}
	old := reviewed(t)
	old.Begin(start, "old")
	old.Step().Proof = &ReviewProof{} // already dispatched by a single-schema Hub
	old.Result(strings.Replace(firstReview, "同名文件的内容不同", "使用路径别名重复写入", 1), start)
	if err := old.Evidence(); err != nil {
		t.Fatalf("invalidated existing review: %v", err)
	}
	r := reviewed(t)
	repeated := strings.Replace(firstReview, `]}`, `],"preserved":{"input":"文件数","before":1,"after":1}}`, 1)
	result(&r, repeated)
	if r.FormatRetries != 1 || r.Evidence() == nil || strings.Contains(r.Prompt(), "三个文件的字节") {
		t.Fatal("same observations were counted twice")
	}
	result(&r, compatibilityReview)
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
}

func TestRepairCarriesCounterexamplesOnlyToEditor(t *testing.T) {
	r := comparison(t)
	for i, reason := range []string{"原图被第二次导入覆盖", "切换目录时漏掉空文件"} {
		r.Step().Observation = sample(false)
		result(&r, decision(&r, "pass"))
		r.Step().Observation = sample(true)
		result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧版覆盖首份文件"}`)
		result(&r, `{"version":"candidate","status":"rework","evidence":"`+reason+`"}`)
		result(&r, compatibilityReview)
		p := r.Prompt()
		if strings.Count(p, reason) != 1 || !strings.Contains(p, "原图被第二次导入覆盖") || strings.Contains(p, "自述没有错误") {
			t.Errorf("repair %d lost a counterexample or carried previous assertions", i+1)
		}
		result(&r, "自述没有错误")
		r.Begin(start, "freeze")
		r.Head = "candidate"
		r.Step().Version = r.Head
		if !r.SetControl(true, []string{"test_files.py"}, start) {
			t.Fatal(r.Problem)
		}
		r.Complete("frozen", start)
		if strings.Contains(r.Prompt(), "被第二次导入") || strings.Contains(r.Prompt(), reason) {
			t.Fatal("objections in test prompt")
		}
	}
}
