package managed

import (
	"strings"
	"testing"
)

func TestRecordedSubtestMeasurements(t *testing.T) {
	const criteria = "有失败的子测试时分别统计子项和父测试的失败数。\n与普通用例混跑时，失败退出码和全部通过场景的统计正确。"
	const test = "test_files.py::test_counts"
	const mixed = "test_files.py::TestReport::test_mixed"
	const a = `{"item":1,"test":"` + test + `","expected":[1,2,1,0,1],"actual":[1,2,1,0,1]}`
	const b = `{"item":2,"test":"` + mixed + `","expected":[2,1,2,1,1],"actual":[2,1,2,1,1]}`
	const c = `{"item":2,"test":"` + test + `","expected":[0,0,3,1,0],"actual":[0,0,3,1,0]}`
	const wrap = `{"status":"pass","version":"candidate","measurements":[`
	const ok = wrap + a + "," + b + "," + c + `]}`
	run := func() Run {
		r := comparison(t)
		r.Goal = "修复 pytest 子测试的终端计数"
		r.Criteria = criteria
		o := sample(false)
		o.Args = []string{"pytest", "-v", "./" + test, mixed}
		o.CaseSet = strings.Repeat("a", 64)
		o.TestScope = "matched"
		r.Step().Observation = o
		return r
	}
	r := run()
	if p := r.Prompt(); !strings.Contains(p, "measurements") || strings.Contains(p, "pass 时 evidence") {
		t.Fatal("conflicting receipt instructions")
	}
	for _, kind := range []string{Plan, Execute, ControlTest, Review} {
		x := run()
		x.Step().Kind = kind
		if strings.Contains(x.Prompt(), "measurements") {
			t.Fatal("wrong role", kind)
		}
	}
	result(&r, ok)
	if r.State != Running || r.Step().Kind != ControlTest || r.Evidence() == nil {
		t.Fatalf("unexpected acceptance: %s %s", r.State, r.Problem)
	}
	proof := r.Previous(Test).Output
	if !strings.Contains(proof, test) || !strings.Contains(proof, mixed) || !strings.Contains(proof, "[2 1 2 1 1]") || strings.Count(proof, "实测") != 3 {
		t.Fatalf("lost counts: %s", proof)
	}
	if strings.Contains(r.Prompt(), proof) {
		t.Fatal("shared first verdict")
	}
	for _, bad := range []string{
		wrap + a + "," + b + `]}`,
		strings.NewReplacer("1,2,1,0,1", "0,0,3,2,0", "2,1,2,1,1", "0,0,3,4,0").Replace(ok),
		wrap + `]}`, wrap + b + `]}`, wrap + a + `]}`, wrap + a + "," + strings.Replace(a, `"item":1`, `"item":2`, 1) + `]}`,
		strings.Replace(ok, `"actual":[1,2`, `"actual":[2,2`, 1),
		strings.ReplaceAll(ok, "1,2,1,0,1", "1,2,1,1"),
		strings.ReplaceAll(ok, "1,2,1,0,1", "1,2,1,0,1,3"),
		strings.ReplaceAll(ok, "1,2,1,0,1", "1,-2,1,0,1"),
		strings.ReplaceAll(ok, "1,2,1,0,1", "1,2,1,0,0"),
		strings.ReplaceAll(ok, "1,2,1,0,1", "0,0,0,0,0"),
		strings.ReplaceAll(ok, "1,2,1,0,1", "1,2,null,0,1"),
		strings.Replace(ok, "candidate", "stale", 1),
		strings.Replace(ok, `"item":1`, `"item":3`, 1),
		strings.Replace(ok, `"item":1`, `"item":2,"item":1`, 1),
		strings.Replace(ok, `"item":1`, `"issue":"未验证","item":1`, 1),
		strings.Replace(ok, `"pass"`, `"blocked"`, 1),
		strings.Replace(ok, `"measurements"`, `"evidence":"外层失败 1","measurements"`, 1),
		strings.Replace(ok, mixed, "test_files.py::test_absent", 1), strings.Replace(ok, test, "-v", 1),
		strings.Replace(ok, test, "other.py::test_counts", 1),
	} {
		x := run()
		result(&x, bad)
		if x.State != Blocked || x.Step().Kind != Test || x.Evidence() == nil {
			t.Error("accepted", bad)
		}
	}
	for _, change := range []func(*Run){
		func(x *Run) { x.Step().Observation = nil },
		func(x *Run) { x.Step().Observation.CaseSet = "" },
		func(x *Run) { x.Step().Observation.TestScope = "missing" },
		func(x *Run) { x.Step().Observation.Suite = "unittest" },
		func(x *Run) { x.Step().Observation.Skipped = 1 },
		func(x *Run) { x.Step().Observation.Args = []string{"pytest", "test_files.py"} },
		func(x *Run) { x.Step().Observation.Exit = 1 },
		func(x *Run) { x.ControlFiles = []string{"other.py"} },
		func(x *Run) { x.Project.Check = "remote" },
		func(x *Run) { x.Criteria = "单独检查文本输出。" },
	} {
		x := run()
		change(&x)
		result(&x, ok)
		if x.State != Blocked {
			t.Fatal("missing or unbound observation")
		}
	}
	x := run()
	result(&x, `{"status":"pass","version":"candidate","evidence":"1. 具名测试核对了三项输入和失败数。\n2. 混跑的结果单独检查，退出码与期望一致。"}`)
	if x.Step().Kind != ControlTest || x.State != Running {
		t.Fatal("legacy test", x.Problem)
	}
	x = run()
	result(&x, `{"status":"blocked","version":"candidate","evidence":"测试缺少执行条件"}`)
	if x.State != Blocked || !strings.Contains(x.Problem, "测试缺少执行条件") {
		t.Fatal("lost objection", x.Problem)
	}
}
