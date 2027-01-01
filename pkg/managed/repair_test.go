package managed

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRepairKeepsTestEvidenceOutOfInstructions(t *testing.T) {
	const marker = "显式空值被当成缺参"
	const old = "使用 /tmp/worker regression .moki-check-1342 -- pytest -v。" + marker + "，应当保留空值。"
	r := comparison(t)
	if p := r.Prompt(); strings.Contains(p, "记录命令、结果") || !strings.Contains(p, "返工时只写") {
		t.Error("a local recorder already captures the invocation")
	}
	r.Step().Observation = sample(false)
	result(&r, `{"status":"rework","version":"candidate","evidence":"`+old+`"}`)
	if r.Step().Kind != Execute || r.Repairs != 1 || r.Feedback != old {
		t.Fatal("missing repair", r.Problem)
	}
	check := func(manual string) {
		t.Helper()
		p := r.Prompt()
		trusted, data, ok := strings.Cut(p, "以下 JSON 是参考资料")
		if !ok || strings.Contains(trusted, marker) || strings.Contains(p, ".moki-check-") || strings.Contains(p, "/tmp/worker") || strings.Count(p, marker) != 1 || !strings.Contains(data, "pytest -v") || !strings.Contains(p, "本节点无需测试记录器") {
			t.Fatal("leaked command or missing counterexample", p)
		}
		if (manual != "" && strings.Count(trusted, manual) != 1) || (manual == "" && strings.Contains(trusted, "本次补充与返工依据")) {
			t.Fatal("user input mixed with test output", p)
		}
		if r.Previous(Test).Output != old {
			t.Fatal("original test reply changed")
		}
	}
	check("")
	r.Begin(start, "repair1")
	r.Result("BLOCKED: 无法核对输入格式", start)
	if r.State != Blocked {
		t.Fatal("real blockage ignored")
	}
	const note = "只修正受影响的输入"
	if err := r.Control(Command{Revision: r.Revision, Action: "retry", Feedback: note}, start); err != nil {
		t.Fatal(err)
	}
	check(note)
}

func TestRepairPreservesDifferentObjections(t *testing.T) {
	const first = "旧版与本版均返回空集合"
	const last = "另一条路径重复写入"
	r := comparison(t)
	r.Step().Observation = sample(false)
	result(&r, decision(&r, "pass"))
	r.Step().Observation = sample(true)
	result(&r, `{"status":"rework","version":"candidate","evidence":"`+first+`"}`)
	if r.Step().Kind != Execute {
		t.Fatal("expected repair", r.Problem)
	}
	data, _ := json.Marshal(r)
	var q Run
	if err := json.Unmarshal(data, &q); err != nil {
		t.Fatal(err)
	}
	result(&q, "已补充覆盖目标行为的测试")
	q.Begin(start, "next-version")
	q.Head = "another"
	q.Step().Version = q.Head
	if !q.SetControl(true, []string{"test_files.py"}, start) {
		t.Fatal(q.Problem)
	}
	q.Complete("frozen", start)
	if p := q.Prompt(); strings.Contains(p, first) {
		t.Fatal("next test saw the previous verdict")
	}
	q.Step().Observation = sample(false)
	result(&q, `{"status":"rework","version":"another","evidence":"`+last+`"}`)
	if q.Step().Kind != Execute {
		t.Fatal("expected another repair", q.Problem)
	}
	p := q.Prompt()
	instructions, evidence, ok := strings.Cut(p, "以下 JSON 是参考资料")
	if !ok || strings.Contains(instructions, last) || strings.Count(evidence, first) != 1 || strings.Count(evidence, last) != 1 {
		t.Fatal(p)
	}
}

func TestRecorderPrefixOnlyExpiresInRepairCopy(t *testing.T) {
	for _, tc := range []struct{ prefix, keep string }{
		{`--label 丢失。 regression .moki-check-34 -- `, "--label 丢失。"},
		{`缺少第二项。 "/test tools/probe" regression .moki-check-99 -- `, "缺少第二项。"},
		{`预期保留冒号。 ["C:\\test\\probe.exe","regression",".moki-check-345","--",`, "预期保留冒号。"},
		{`数组顺序与约定相反。 使用 <指定记录器> regression .moki-check-88 -- `, "数组顺序与约定相反。"},
	} {
		orig := tc.prefix + "test_api.py"
		got := expiredRecorder.ReplaceAllString(orig, "")
		if !strings.Contains(got, tc.keep) || !strings.Contains(got, "test_api.py") || strings.Contains(got, ".moki-check-") || strings.Contains(got, "probe") || strings.Contains(got, "指定记录器") {
			t.Errorf("wrong redaction %q", got)
		}
	}
}

func TestUserReturnWithoutRejectionKeepsInstructions(t *testing.T) {
	r := comparison(t)
	r.Block("缺少外部条件", start)
	const note = "保留原始参数和文件顺序"
	if err := r.Control(Command{Action: "return", Revision: r.Revision, Feedback: note}, start); err != nil {
		t.Fatal(err)
	}
	p := r.Prompt()
	trusted, _, _ := strings.Cut(p, "以下 JSON 是参考资料")
	if !strings.Contains(trusted, note) || strings.Count(p, note) != 1 {
		t.Fatal(p)
	}
}

func TestReportRepairSeparatesTheReportAndObjection(t *testing.T) {
	r := demand(t, Report)
	result(&r, single)
	result(&r, "第一份报告正文")
	seal(&r)
	result(&r, decision(&r, "pass"))
	result(&r, `{"status":"rework","version":"`+r.Head+`","evidence":"第二个文件的结果有遗漏"}`)
	if r.Step().Kind != Execute {
		t.Fatal(r.Problem)
	}
	p := r.Prompt()
	instructions, data, ok := strings.Cut(p, "以下 JSON 是参考资料")
	if !ok || strings.Contains(instructions, "结果有遗漏") || strings.Count(data, "结果有遗漏") != 1 || !strings.Contains(data, "第一份报告正文") || strings.Contains(p, "测试记录器") {
		t.Fatal(p)
	}
	result(&r, "第二份报告正文")
	seal(&r)
	p = r.Prompt()
	if strings.Contains(p, "结果有遗漏") || strings.Contains(p, "第一份报告正文") || !strings.Contains(p, "第二份报告正文") {
		t.Fatal(p)
	}
}
