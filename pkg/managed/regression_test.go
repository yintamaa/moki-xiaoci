package managed

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/pkg/regression"
)

func fixed(t *testing.T) Run {
	t.Helper()
	r := demand(t, Git)
	r.Goal = "修复同名文件丢失，补回归测试"
	r.Base = "baseline"
	r.Begin(start, "")
	r.Complete("clone", start)
	result(&r, grouped)
	result(&r, "自述没有错误")
	r.Begin(start, "freeze")
	r.Head = "candidate"
	r.Step().Version = r.Head
	return r
}

func comparison(t *testing.T) Run {
	t.Helper()
	r := fixed(t)
	if !r.SetControl(true, []string{"test_files.py"}, start) {
		t.Fatal(r.Problem)
	}
	r.Complete("frozen", start)
	if !strings.Contains(r.Prompt(), "test_files.py") {
		t.Fatal(r.Prompt())
	}
	return r
}

func sample(red bool) *regression.Observation {
	o := &regression.Observation{Args: []string{"pytest", "test_files.py"}, Suite: "pytest", Total: 3}
	if red {
		o.Exit, o.Failed = 1, 1
	}
	return o
}

func TestRecordRequiresChangedFileEvidence(t *testing.T) {
	for _, reason := range []string{"missing", "unnamed"} {
		r := comparison(t)
		candidate := sample(false)
		candidate.TestScope = reason
		r.Step().Observation = candidate
		result(&r, decision(&r, "pass"))
		if r.State != Blocked || r.Step().Kind != Test || !strings.Contains(r.Problem, candidate.ScopeError().Error()) || r.Repairs != 0 || r.Evidence() == nil {
			t.Fatal(r.Problem)
		}
	}
	r := comparison(t)
	o := sample(false)
	o.TestScope = "matched"
	r.Step().Observation = o
	result(&r, decision(&r, "pass"))
	ctrl := sample(true)
	ctrl.TestScope = "unrelated"
	r.Step().Observation = ctrl
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"test_original 读取旧版的输入，原值与期望不一致"}`)
	if r.State != Blocked || r.Step().Kind != ControlTest || r.Repairs != 0 || !strings.Contains(r.Problem, "其他文件") || r.Evidence() == nil {
		t.Fatal(r.Problem)
	}
}

func TestControlUsesLocalTestSettingsOnly(t *testing.T) {
	r := comparison(t)
	const local = "使用项目专属解释器和测试数据库"
	r.Project.Rules.Test = local
	r.Step().Observation = sample(false)
	r.Step().Observation.Environment = []string{"PYTHONPATH"}
	r.Step().Observation.RuntimeID = strings.Repeat("a", 64)
	result(&r, decision(&r, "pass"))
	if p := r.Prompt(); !strings.Contains(p, local) || !strings.Contains(p, "PYTHONPATH") || strings.Contains(p, strings.Repeat("a", 64)) || strings.Contains(p, "三份文件内容均已核对") {
		t.Fatal("control lost local test settings or received an earlier verdict")
	}
	r.Step().Observation = sample(true)
	r.Step().Observation.Environment = []string{"PYTHONPATH"}
	r.Step().Observation.RuntimeID = strings.Repeat("b", 64)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"同名文件覆盖了目标文件，实际读取到不同的字节"}`)
	if r.State != Blocked || !strings.Contains(r.Problem, "环境") || r.Repairs != 0 {
		t.Fatal("drift misinterpreted as a product failure")
	}
	const settings = `两边用同一本地解释器，记录器前显式设置 LC_ALL=C GOFLAGS="-p=3"`
	r.Project.Memory = "本机项目资料中的测试入口"
	checkSettings := func() {
		t.Helper()
		before, step, ok := strings.Cut(r.Prompt(), "\n当前节点「")
		if !ok || strings.Contains(before, "LC_ALL=C") || strings.Count(step, settings) != 1 ||
			!strings.Contains(step, "记录器前") || strings.Contains(step, r.Project.Memory) {
			t.Error("explicit local retry settings must be part of this step, separate from reference materials")
		}
	}
	q := Command{Revision: r.Revision, Action: "retest", Version: r.Head, Feedback: settings}
	for _, change := range []func(*Run, *Command){
		func(_ *Run, c *Command) { c.Version = "old" },
		func(_ *Run, c *Command) { c.Feedback = " " },
		func(x *Run, _ *Command) { x.Project.Check = "provider" },
		func(x *Run, _ *Command) { x.Reference = "existing" },
		func(x *Run, _ *Command) { x.Project.Mode = Report },
		func(x *Run, _ *Command) { x.ControlFiles = nil },
		func(x *Run, _ *Command) { x.Retries = MaxRetries },
		func(x *Run, _ *Command) { x.Step().Observation = nil },
		func(x *Run, _ *Command) { x.Step().Observation = x.Previous(Test).Observation },
		func(x *Run, _ *Command) { x.Previous(Test).Version = "other" },
	} {
		x, c := r, q
		x.Steps = append([]Step(nil), r.Steps...)
		change(&x, &c)
		if x.Control(c, start) == nil || x.State != Blocked || x.Current != r.Current {
			t.Fatal("restarted an ineligible trial")
		}
	}
	previous := r.Current
	first := r.Previous(Test).Task
	if err := r.Control(q, start); err != nil {
		t.Fatal(err)
	}
	if r.Step().Kind != Freeze || r.Steps[previous].State != "failed" || r.Steps[previous].Observation == nil ||
		r.Head != "candidate" || r.Retries != 1 || r.Interventions != 1 || r.Repairs != 0 || r.Control(q, start) == nil {
		t.Fatal("comparison lost its scope, budget or history")
	}
	r.Begin(start, "")
	r.Complete("verified", start)
	checkSettings()
	if !strings.Contains(r.Prompt(), settings) || r.Step().Operation != "" {
		t.Fatal("new candidate didn't get a fresh operation and shared settings")
	}
	r.Step().Observation = sample(false)
	result(&r, decision(&r, "pass"))
	checkSettings()
	if r.Step().Kind != ControlTest || !strings.Contains(r.Prompt(), settings) || r.Previous(Test).Task == first {
		t.Fatal("control did not use the fresh trial")
	}
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"同名文件覆盖了目标文件，实际读取到不同的字节"}`)
	if r.Step().Kind != Review || strings.Contains(r.Prompt(), "LC_ALL=C") || r.Evidence() == nil {
		t.Fatal("unexpected access to retry or stale evidence")
	}
	result(&r, `{"status":"pass","version":"candidate","checks":[{"item":1,"probe":"同名但不同字节的内容","observed":"三份文件都和原件内容一致"}]}`)
	result(&r, compatibilityReview)
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
}

func TestControlBlocksVacuousAndMismatchedTests(t *testing.T) {
	const counter = `{"status":"reproduced","version":"candidate","evidence":"test_files 同名输入覆盖原文件，内容与预期不同"}`
	r := comparison(t)
	result(&r, decision(&r, "pass"))
	if r.State != Blocked {
		t.Fatal("self-attestation accepted")
	}
	for _, v := range []struct{ kind, state string }{{"same", Running}, {"missing", Blocked}, {"fewer", Blocked}, {"different", Blocked}, {"setup", Blocked}, {"tamper", Blocked}, {"plain", Blocked}, {"ok", Running}} {
		t.Run(v.kind, func(t *testing.T) {
			r := comparison(t)
			r.Step().Observation = sample(false)
			result(&r, decision(&r, "pass"))
			if s := r.Step(); s.Kind != ControlTest || strings.Contains(r.Prompt(), "三份文件内容均已核对") {
				t.Fatal("control is not isolated")
			}
			step := r.Step()
			step.Observation = sample(true)
			text := counter
			switch v.kind {
			case "same":
				step.Observation = sample(false)
			case "missing":
				step.Observation = nil
			case "fewer":
				step.Observation.Total--
			case "different":
				step.Observation.Args[1] = "foo.py"
			case "setup":
				step.Observation.Suite = ""
			case "tamper":
				text = strings.ReplaceAll(text, "candidate", "old")
			case "plain":
				text = decision(&r, "pass")
			}
			result(&r, text)
			if r.State != v.state {
				t.Fatal(r.State, r.Problem)
			}
			if v.kind == "same" {
				if r.Repairs != 1 || len(r.ControlFiles) > 0 || r.Step().Kind != Execute || r.Evidence() == nil {
					t.Fatal("ineffective test didn't cause a repair")
				}
			}
			if v.kind != "ok" {
				return
			}
			if r.Step().Kind != Review || strings.Contains(r.Prompt(), "同名输入覆盖原文件") {
				t.Fatal("control leaked")
			}
			reply := `{"status":"pass","version":"candidate","checks":[{"item":1,"probe":"同名输入字节不同","observed":"三份文件的内容分别与原件一致"}],"lesson":"多份同名文件须逐一比对内容，不能仅统计个数。"}`
			result(&r, reply)
			if r.Previous(Review).Lesson == "" || r.Evidence() == nil {
				t.Fatal("lost first review or accepted a single opinion")
			}
			result(&r, compatibilityReview)
			if err := r.Evidence(); err != nil {
				t.Fatal(err, r.State)
			}
			r.Previous(ControlTest).Observation = sample(false)
			if r.Evidence() == nil {
				t.Fatal("accepted stale proof")
			}
		})
	}
}

func TestRetrySettingsStayBoundToRecordedLocalTests(t *testing.T) {
	const marker = "仅本次按项目约定核对时区"
	for _, kind := range []string{Test, ControlTest} {
		r := comparison(t)
		r.Step().Kind, r.Step().Instruction = kind, marker
		for _, change := range []func(*Run){
			func(x *Run) { x.Reference = "external" },
			func(x *Run) { x.Project.Check = "provider" },
			func(x *Run) { x.Project.Mode = Report },
			func(x *Run) { x.ControlFiles = nil },
		} {
			x := r
			change(&x)
			refs, step, ok := strings.Cut(x.Prompt(), "\n当前节点「")
			if !ok || !strings.Contains(refs, marker) || strings.Contains(step, marker) {
				t.Fatal("promoted non-local feedback to an execution instruction", kind)
			}
		}
	}
}

func TestRegressionMissingReworkIsBounded(t *testing.T) {
	r := fixed(t)
	if r.SetControl(true, nil, start) || r.Step().Kind != Execute || r.Repairs != 1 {
		t.Fatal(r)
	}
	for n := 1; n <= MaxRepairs; n++ {
		result(&r, "repaired")
		r.Begin(start, "freeze")
		r.Head = fmt.Sprint("candidate", n)
		if r.SetControl(true, nil, start) {
			t.Fatal("missing tests")
		}
	}
	if r.State != Blocked || r.Repairs != MaxRepairs {
		t.Fatal(r.State, r.Repairs)
	}
}

func TestRequestedRegressionNeedsARecognizedTestFile(t *testing.T) {
	for _, goal := range []string{"修复数据丢失，补回归测试", "Fix rendering, add regression tests"} {
		r := fixed(t)
		r.Goal = goal
		if r.SetControl(false, nil, start) || r.Step().Kind != Execute || r.Repairs != 1 {
			t.Error("an unclassified change bypassed the requested test", goal)
		}
	}
	r := fixed(t)
	r.Title, r.Goal, r.Criteria = "修复文档", "修复文档示例的缩进", "示例可读"
	if !r.SetControl(false, nil, start) {
		t.Fatal("documentation-only change required a control")
	}
}

func TestInterruptedControlNeedsNewCompleteRun(t *testing.T) {
	for _, tc := range []struct {
		status, evidence string
		repair           bool
	}{
		{"reproduced", "TestMerge 同名键应该保留后值，旧代码访问字符串触发 panic", true},
		{"blocked", "TestMerge 运行环境中断", false},
		{"reproduced", "未确认是否触发 TestMerge 原问题", false},
	} {
		r := comparison(t)
		post := regression.Inspect("--- PASS: TestMerge (0.0s)\n--- PASS: TestNext (0.0s)\nPASS\nok pkg", 0)
		post.Args = []string{"go", "test", "-v"}
		r.Step().Observation = &post
		result(&r, decision(&r, "pass"))
		pre := regression.Inspect("--- FAIL: TestMerge (0.0s)\npanic: reflect\nFAIL pkg\nFAIL", 1)
		pre.Args = post.Args
		r.Step().Observation = &pre
		result(&r, fmt.Sprintf(`{"status":%q,"version":"candidate","evidence":%q}`, tc.status, tc.evidence))
		if tc.repair {
			if r.Repairs != 1 || r.Step().Kind != Execute || !strings.Contains(r.Prompt(), "TestMerge") || !strings.Contains(r.Prompt(), "保留诊断") {
				t.Fatal("missing targeted rework", r.Problem)
			}
		} else if r.State != Blocked || r.Repairs != 0 {
			t.Error("replayed unconfirmed failure", r.State, r.Problem)
		}
		if r.Evidence() == nil {
			t.Error("accepted partial run")
		}
	}
}

func TestExternalTasksAreNeverReplayed(t *testing.T) {
	r := fixed(t)
	r.Project.Check = "platform@1"
	if r.WantsControl() {
		t.Fatal("provider")
	}
	r.Project.Check = ""
	r.Project.Rules.Test = "使用授权的内部测试平台提测"
	if r.WantsControl() {
		t.Fatal("external instructions")
	}
	r.Project.Rules.Test = ""
	r.Reference = "already-sent"
	if r.WantsControl() {
		t.Fatal("receipt reference")
	}
	r.Project.Mode = Report
	if r.WantsControl() {
		t.Fatal("report")
	}
}

func TestIssueSymptomsRequestAControlWithoutAPrescribedFix(t *testing.T) {
	r := fixed(t)
	r.Title, r.Criteria = "", "行为符合预期"
	for _, tc := range []struct {
		goal  string
		needs bool
	}{
		{"pytest #15605。大整数比较抛出 OverflowError", true},
		{"Ticket 37578 date math is incorrect", true},
		{"https://github.com/example/demo/issues/1234 参数丢失", true},
		{"#12 支持另一个主题", false},
		{"为 #123tools 增加错误说明", false},
		{"更新错误说明", false},
	} {
		r.Goal = tc.goal
		if r.WantsControl() != tc.needs {
			t.Error(tc)
		}
	}
}

func TestTestOnlyDeliveryRecordsSingleCandidate(t *testing.T) {
	for _, goal := range []string{"只补测试，不改实现", "为日历扩充覆盖。仅修改项目单元测试。", "Only add tests for date rollover"} {
		r := fixed(t)
		r.Goal = goal
		if !r.WantsTestRecord() || r.WantsControl() || !r.SetControl(false, []string{"test_files.py"}, start) {
			t.Fatal(goal)
		}
		r.Complete("frozen", start)
		if r.Step().Kind != Test || !strings.Contains(r.Prompt(), "没有旧版对照") {
			t.Fatal("missing candidate instruction")
		}
		r.Step().Observation = sample(false)
		result(&r, decision(&r, "pass"))
		if r.Step().Kind != Review || len(r.ControlFiles) != 0 || r.CheckControl() == nil {
			t.Fatal("test-only work must not claim a failing baseline")
		}
		r.Begin(start, "readonly")
		if !strings.Contains(r.Prompt(), `"checks"`) || strings.Contains(r.Prompt(), "两次测试") {
			t.Fatal("incorrect scope")
		}
		r.Result(`{"status":"pass","version":"candidate","checks":[{"item":1,"probe":"检验内容相同与不同的两组文件","observed":"断言分别核对原文件字节和重名后的内容。按只读约束未运行测试，运行结果由专门步骤核验。"}]}`, start)
		if err := r.Evidence(); err != nil {
			t.Fatal(err)
		}
		r.Previous(Test).Observation = nil
		if r.Evidence() == nil {
			t.Fatal("accepted missing test evidence")
		}
	}
	for _, source := range []bool{false, true} {
		r := fixed(t)
		r.Goal = "只交付测试文件"
		var files []string
		if source {
			files = []string{"test_files.py"}
		}
		if r.SetControl(source, files, start) || r.Repairs != 1 || len(r.RecordFiles()) != 0 {
			t.Fatal("wrong scope or no tests")
		}
	}
	r := fixed(t)
	r.Goal = "修复问题，不能只补测试。"
	if !r.WantsControl() {
		t.Fatal("lost the required regression control")
	}
	r.Goal = "只补测试，复查外部报告。"
	r.Project.Rules.Test = "远程测试"
	if r.WantsTestRecord() {
		t.Fatal("remote task selected for local recording")
	}
}

func TestRecordedRejectionIsNotRunnerFailure(t *testing.T) {
	r := comparison(t)
	r.Criteria = "匹配分组但 check 返回 False 时，应正常报告断言失败。"
	text := "回调只收到原始异常组，返回 False 时正常报告 check 未通过。"
	if r.coverage(Test, text) == nil {
		t.Fatal("no machine evidence")
	}
	r.Step().Observation = sample(false)
	if err := r.coverage(Test, text); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{text + " 测试未通过", "返回 False 时正常报告 pytest 未通过。", "check 未通过"} {
		if r.coverage(Test, bad) == nil {
			t.Error(bad)
		}
	}
	r.Criteria = "匹配分组 check 需要返回 True"
	if r.coverage(Test, text) == nil {
		t.Fatal("the task required success")
	}
}

func TestReadOnlyScopeIsNotAnOmittedTest(t *testing.T) {
	for _, text := range []string{
		"本节点按职责未运行测试，实际执行结果由专门步骤核验。",
		"这里为静态核对，未实际执行。",
		"以下为代码推演，未实际运行：边界值 3 会走拒绝路径。",
		"按本节点只读分工未运行测试，以上为代码与断言的核对结果。",
		"按只读节点要求未运行测试，实际结果由专门步骤核验。",
		"未实际运行单测，执行结果由系统独立步骤核验，此处只作静态和实现推演。",
		"按节点分工本次未运行测试，实际运行结果及已有套件是否全部通过由专门步骤核验。",
		"本次结论限于独立只读复核，未执行测试，实际运行结果由专门步骤核验。",
		"按复核节点限制未执行测试，相关 RaisesGroup 测试运行交由专门步骤核验。",
		"以上为独立只读代码与测试覆盖复核，未运行测试，实际执行结果、退出状态及用例运行情况由专门步骤核验。",
		"本节点仅做只读代码审查与边界推演，未运行测试，实际执行结果由专门步骤核验。",
		"旧实现所有非零偏移均会因溢出导致测试失败。按本节点职责未运行测试，实际运行结果由专门步骤核验。",
	} {
		r := comparison(t)
		r.Step().Observation = sample(false)
		result(&r, decision(&r, "pass"))
		r.Step().Observation = sample(true)
		result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧版同名文件内容被覆盖"}`)
		r.Begin(start, "review")
		r.Step().Proof = nil // review already dispatched by a pre-checks Hub
		r.CompareBehavior = false
		r.Steps = append(r.Steps[:r.Current+1], r.Steps[r.Current+2:]...)
		r.Result(strings.Replace(decision(&r, "pass"), "三份文件内容均已核对", "检查边界值 2 和 3，断言能识别误用小于号。"+text, 1), start)
		if err := r.Evidence(); err != nil {
			t.Error(text, err)
		}
	}
}

func TestEvidenceDoesNotLookPastLatestFailedAttempt(t *testing.T) {
	for _, kind := range []string{Review, Test} {
		for _, state := range []string{"failed", "invalid"} {
			r := demand(t, Report)
			result(&r, single)
			result(&r, "原件")
			ready(t, &r)
			for i, s := range r.Steps {
				if s.Kind != kind {
					continue
				}
				// A failed attempt before a successful retry is expected.
				retry := s
				retry.State = state
				r.Steps = append(r.Steps, Step{})
				copy(r.Steps[i+1:], r.Steps[i:])
				r.Steps[i] = retry
				r.Current++
				if err := r.Evidence(); err != nil {
					t.Fatal(err)
				}
				r.Steps[i], r.Steps[i+1] = s, retry
				if r.Evidence() == nil {
					t.Errorf("borrowed an earlier %s after %s", kind, state)
				}
				break
			}
		}
	}
}

func TestReadOnlyDisclosureStillRequiresChecks(t *testing.T) {
	r := comparison(t)
	scope := "本次只读复核未执行测试，实际运行由专门步骤核验。"
	concrete := "边界值加一时断言返回 false。"
	if r.coverage(Review, concrete+scope) == nil {
		t.Fatal("scope excuse without a comparison")
	}
	r.Step().Observation = sample(false)
	result(&r, decision(&r, "pass"))
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧版同名文件内容被覆盖"}`)
	for _, s := range []string{
		scope, concrete + "本次未运行测试，依然缺少证据。", concrete + "测试仍然失败。" + scope,
		concrete + "遗漏项未验证。" + scope, concrete + "未执行测试。", concrete + "旧版与候选测试失败。",
		concrete + "旧版测试失败，候选仍然失败。", concrete + "本次复核发现候选未运行测试。",
		concrete + "静态核对表明外层单测未实际执行。", concrete + "这里只能静态核对，未实际执行，当前实现与预期不符。",
		concrete + "本次测试记录没有执行结果，未执行测试。",
		concrete + "以下为代码推演，未实际运行：候选仍能复现原问题。",
		concrete + "以下为代码推演，未实际运行：外层测试未执行。",
	} {
		if r.coverage(Review, s) == nil {
			t.Error("accepted: ", s)
		}
	}
	if r.coverage(Test, concrete+scope) == nil {
		t.Fatal("execution must run")
	}
}

func TestExpectedNestedSkipIsNotOmittedOuterTest(t *testing.T) {
	r := comparison(t)
	r.Criteria = "钩子首参数发生 skip 后，其余参数应正常运行。\n普通异常不得影响下次运行。"
	line := "1. 保留首参数的跳过及原因，后续 one、two 均通过，内层结果为 2 passed、1 skipped。"
	text := line + "\n2. 首参数抛出 ValueError 后，下一例返回 two。"
	reason := "1. 首参触发 pytest.skip，断言确认保留 first skipped 原因，后续两例正常运行。\n2. 参数异常后下一例返回 two。"
	if r.coverage(Test, text) == nil || r.coverage(Test, reason) == nil {
		t.Fatal("unconfirmed result")
	}
	r.Step().Observation = sample(true)
	if r.coverage(Test, reason) == nil {
		t.Fatal("failed outer test")
	}
	r.Step().Observation = sample(false)
	if err := r.coverage(Test, text); err != nil {
		t.Error(err)
	}
	named := "1. 新增 test_hook_failure[skipped] 回归用例通过，首参数保留 dependency skipped 跳过原因，后续两个参数通过。\n2. 首参数异常后，下一例返回 two。"
	if err := r.coverage(Test, named); err != nil {
		t.Error("test parameter and expected diagnostic are not a skipped test", err)
	}
	asserted := "1. 新增 test_setup 通过，断言 1 skipped、2 passed，保留原始跳过原因，后续两个参数均通过。\n2. 首参数异常后，下一例返回 two。"
	keywords := "1. Skipped 属于 TEST_OUTCOME。输入 fixture:skipped、one、two，断言 skipped=1、passed=2、errors=0。\n2. 首参数异常后，下一例返回 two。"
	message := "1. 首参 fixture:skipped、后续 one、two，新增用例要求恰好一次跳过、两次通过并匹配 lookup skipped。\n2. 首参数异常后，下一例返回 two。"
	for _, expected := range []string{asserted, strings.Replace(asserted, "1 skipped、2 passed", "2 passed, 1 skipped", 1), keywords, message, reason,
		strings.Replace(keywords, "断言 skipped=1、passed=2、errors=0", "assert_outcomes(passed=2, skipped=1)", 1),
		strings.Replace(keywords, "Skipped 属于 TEST_OUTCOME", "捕获包含 Skipped 的 TEST_OUTCOME", 1)} {
		if err := r.coverage(Test, expected); err != nil {
			t.Error("expected nested counts named in a passing assertion", err)
		}
	}
	for _, other := range []string{
		strings.Replace(reason, "pytest.skip，", "", 1),
		strings.Replace(reason, "断言确认保留 first", "保留 suite", 1),
		strings.Replace(reason, "first", "1", 1),
		strings.Replace(reason, "原因", "原因，外层 1 skipped", 1),
		strings.Replace(reason, "原因", "原因，外层测试仍失败", 1),
		reason + " 外层测试未执行",
		strings.Replace(message, "lookup skipped", "1 skipped", 1),
		strings.Replace(message, "lookup skipped", "lookup skipped，外层测试仍失败", 1),
		strings.Replace(message, "匹配 lookup", "外层测试", 1),
		strings.Replace(keywords, "断言", "测试汇总", 1),
		strings.Replace(keywords, "passed=2", "passed=0", 1),
		strings.Replace(keywords, "fixture:skipped", "status:skipped", 1),
		strings.Replace(keywords, "属于 TEST_OUTCOME", "all tests", 1),
		strings.Replace(keywords, "errors=0", "errors=0。外层 1 skipped", 1),
		strings.Replace(asserted, "断言", "测试汇总", 1),
		strings.Replace(asserted, "2 passed", "0 passed", 1),
		asserted + " 1 skipped",
		asserted + " 实际仍失败",
		text + " 1 skipped", text + " 未执行测试。",
		strings.Replace(named, "回归用例通过", "skipped", 1),
		strings.Replace(named, "dependency", "2", 1),
		strings.Replace(named, "跳过原因", "实际缺少证据", 1),
		strings.Replace(named, "skipped]", "skipped]，结果未验证", 1),
		strings.Replace(text, "内层", "最终", 1),
		strings.Replace(text, "内层", "", 1),
	} {
		if r.coverage(Test, other) == nil {
			t.Error(other)
		}
	}
	r.Criteria = "不能跳过任何一项。\n普通异常不得影响下次运行。"
	if r.coverage(Test, text) == nil || r.coverage(Test, reason) == nil {
		t.Error("not a skip scenario")
	}
}

func TestControlCannotContradictItsVerdict(t *testing.T) {
	for _, reason := range []string{"旧版没有复现原问题，只有无关失败", "未运行任何测试", "环境异常，无法确认", "unrelated failure, bug not reproduced"} {
		r := comparison(t)
		r.Step().Observation = sample(false)
		result(&r, decision(&r, "pass"))
		r.Step().Observation = sample(true)
		result(&r, fmt.Sprintf(`{"status":"reproduced","version":"candidate","evidence":%q}`, reason))
		if r.State != Blocked {
			t.Error(reason)
		}
	}
}

func TestReviewerKnowsTestExecutionScopeButNotItsResult(t *testing.T) {
	r := comparison(t)
	r.Step().Observation = sample(false)
	result(&r, decision(&r, "pass"))
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧版观察到红色提示"}`)
	const note = "执行节点已记录本版与旧版的两次测试"
	if s := r.Prompt(); !strings.Contains(s, note) || strings.Contains(s, "红色提示") || strings.Contains(s, "三份文件内容均已核对") || strings.Contains(s, "test_files.py") {
		t.Fatal("review needs scope without command, counts or opinions")
	}
	r.Previous(ControlTest).Version = "older"
	if strings.Contains(r.Prompt(), note) {
		t.Fatal("assumed a run without current proof")
	}
}

func TestNamedProbeAndOldLifecycleAreNotRunnerOmissions(t *testing.T) {
	r := comparison(t)
	r.Criteria = "首项发生 skip 不应影响后续参数\n普通异常不得影响后续参数"
	r.Step().Observation = sample(false)
	result(&r, `{"status":"pass","version":"candidate","evidence":"1. 跳过一项后正常处理第二项\n2. 抛错一项后第二项正常返回"}`)
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧实现断言异常"}`)
	const extra = "\n2. 抛出异常后第二项返回原有值"
	const named = "1. 输入 fixture:skipped、0、two，其中 skipped 调用 pytest.skip，后两项通过"
	const old = "1. 基线中外层参数的默认 setup 尚未执行，因此回调没清理。新增用例断言跳过原因 lookup skipped，两个后续值均返回。"
	for _, line := range []string{named, old} {
		if err := r.coverage(Review, line+extra); err != nil {
			t.Errorf("unexpected finding %s: %s", line, err)
		}
	}
	for _, finding := range []string{
		named + "，外层 1 skipped",
		strings.Replace(named, "fixture:skipped", "fixture:first", 1),
		strings.Replace(named, "其中 skipped", "1 skipped", 1),
		strings.Replace(old, "基线", "本版", 1),
		strings.Replace(old, "基线中", "基线已执行，候选", 1),
		strings.Replace(old, "lookup skipped", "1 skipped", 1),
		strings.Replace(old, "setup", "测试", 1),
		old + "外层实际未运行",
	} {
		if r.coverage(Review, finding+extra) == nil {
			t.Errorf("missed omission: %s", finding)
		}
	}
	r.Previous(ControlTest).Version = "stale"
	if r.coverage(Review, old+extra) == nil {
		t.Fatal("discounted a finding with a stale control")
	}
}

func TestResumeLocalTestDoesNotInventVariables(t *testing.T) {
	for _, kind := range []string{Test, ControlTest} {
		t.Run(kind, func(t *testing.T) {
			r := comparison(t)
			if kind == ControlTest {
				r.Step().Observation = sample(false)
				result(&r, decision(&r, "pass"))
			}
			const note = "原执行环境和交付版本已核对。按原需求执行验证，如实记录观察结果和发现的问题。"
			r.Begin(start, "first")
			r.Block("既有任务的结果不转交", start)
			if err := r.Control(Command{Revision: r.Revision, Action: "retry", Feedback: note}, start); err != nil {
				t.Fatal(err)
			}
			refs, node, ok := strings.Cut(r.Prompt(), "\n当前节点「")
			if !ok || r.Step().Kind != kind || strings.Contains(refs, note) || strings.Count(node, note) != 1 || strings.Contains(node, "既有任务的结果") ||
				strings.Contains(node, "不能只使用项目默认值") || !strings.Contains(node, "没有新增设置时，沿用项目现有环境") ||
				!strings.Contains(node, "明确要求设置的变量") {
				t.Error("continuing a test must not require unspecified variable values")
			}
		})
	}
}

func TestRetryKeepsConfirmedComparisonSettings(t *testing.T) {
	r := comparison(t)
	r.Step().Observation = sample(false)
	r.Step().Observation.RuntimeID = strings.Repeat("a", 64)
	result(&r, decision(&r, "pass"))
	r.Step().Observation = sample(true)
	r.Step().Observation.RuntimeID = strings.Repeat("b", 64)
	const proof = `{"status":"reproduced","version":"candidate","evidence":"同名文件覆盖了目标文件，实际读取到不同的字节"}`
	result(&r, proof)
	const settings = "本组使用 LC_ALL=C 与 GOFLAGS=-p=2"
	if err := r.Control(Command{Revision: r.Revision, Action: "retest", Version: r.Head, Feedback: settings}, start); err != nil {
		t.Fatal(err)
	}
	r.Begin(start, "verify")
	r.Complete("verified", start)
	for _, kind := range []string{Test, ControlTest} {
		if r.Step().Kind != kind {
			t.Fatal(r.Step().Kind)
		}
		for i, note := range []string{"只重试当前步骤", "按约定环境继续核对"} {
			r.Begin(start, kind+note)
			r.Block("上轮观察到断言有问题", start)
			if err := r.Control(Command{Revision: r.Revision, Action: "retry", Feedback: kind + note}, start); err != nil {
				t.Fatal(err)
			}
			refs, node, ok := strings.Cut(r.Prompt(), "\n当前节点「")
			if !ok || strings.Contains(refs, settings) || strings.Count(node, settings) != 1 || strings.Count(node, kind+note) != 1 ||
				strings.Contains(node, "上轮观察") || (i > 0 && strings.Contains(node, "只重试当前步骤")) || (kind == ControlTest && strings.Contains(node, Test+"按约定环境")) {
				t.Errorf("%s retry %d: original comparison settings or isolation lost", kind, i+1)
			}
			other := r
			other.Head = "other"
			if strings.Contains(other.Prompt(), settings) {
				t.Error("reused different revision's local overrides")
			}
		}
		r.Step().Observation = sample(kind == ControlTest)
		if kind == Test {
			result(&r, decision(&r, "pass"))
		} else {
			result(&r, proof)
		}
	}
	if r.Step().Kind != Review || strings.Contains(r.Prompt(), settings) || strings.Contains(r.Prompt(), "继续核对") {
		t.Error("leaked context to review")
	}
}
