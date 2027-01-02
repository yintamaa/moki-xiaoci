package managed

import (
	"strings"
	"testing"
)

func TestNestedSummaryInstructionIsScopedToRecordedTests(t *testing.T) {
	r := comparison(t)
	const instruction = "内层实测匹配"
	if strings.Contains(r.Prompt(), instruction) {
		t.Fatal("ordinary test received nested guidance")
	}
	r.Criteria = "子测试失败时统计父测试和子测试的失败数。"
	if !strings.Contains(r.Prompt(), instruction) {
		t.Fatal("missing nested guidance")
	}
	r.Step().Kind = Review
	if strings.Contains(r.Prompt(), instruction) {
		t.Fatal("review inherited test guidance")
	}
}

func TestNestedCountsRequireMatchingRegression(t *testing.T) {
	const want = "混合运行失败的子测试和通过的子测试，父、子失败分别统计。"
	const body = "1 failed, 2 subtests passed, 1 subtests failed"
	const matched = "示例实际匹配 " + body + "。"
	const mixed = "test_counts 输入一个子测试失败的父测试、一个普通通过，实测匹配 1 failed, 1 passed, 1 subtests failed，退出码 1。"
	run := func() Run {
		r := comparison(t)
		r.Criteria = want
		o := sample(false)
		o.CaseSet = strings.Repeat("a", 64)
		o.TestScope = "matched"
		r.Step().Observation = o
		return r
	}
	for _, line := range []string{matched, mixed, "内层输出断言匹配 2 failed, 3 subtests failed。", "子进程实测匹配 1 failed, 1 subtest failed。记录器 3 passed。"} {
		r := run()
		if err := r.coverage(Test, line); err != nil {
			t.Errorf("missed %q: %v", line, err)
		}
		if err := r.coverage(Review, line); err == nil {
			t.Errorf("discounted independent finding %q", line)
		}
	}
	for _, line := range []string{
		body, "示例预期匹配 " + body, "外层实测匹配 " + body, "本版实际匹配 " + body,
		"示例实际匹配 1 failed", "内层实测匹配 1 failed, 1 passed。", "内层实测匹配 1 failed, 1 subtests failed，退出码 3。",
		"示例实际不匹配 " + body, "示例未能匹配 " + body, "测试失败。" + matched,
		matched + "外层 1 failed。", mixed + "本版仍失败。", matched + "本项未运行。",
		"实际结果不一致，但" + matched, matched + "新增测试被跳过。", matched + "0 failed, 1 skipped",
		strings.Replace(mixed, "一个普通通过", "一个外层测试失败", 1), strings.Replace(mixed, "实测匹配", "预计匹配", 1),
		matched + "实测不符。", "未执行指定测试，" + mixed, mixed + "第二次实测与预期不符。",
	} {
		r := run()
		if err := r.coverage(Test, line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	for _, criterion := range []string{"普通测试失败时检查退出码。", "子测试失败时收集日志。", "统计普通测试失败的数量。", "汇总中不应再有子测试失败。"} {
		r := run()
		r.Criteria = criterion
		if err := r.coverage(Test, matched); err == nil {
			t.Errorf("unrelated criterion %q", criterion)
		}
	}
	for _, change := range []string{"scope", "skip", "unnamed", "missing", "failed", "runtime", "other runner", "interrupted"} {
		r := run()
		o := r.Step().Observation
		switch change {
		case "scope":
			o.TestScope = ""
		case "skip":
			o.Skipped = 1
		case "unnamed":
			o.CaseSet = ""
		case "missing":
			r.Step().Observation = nil
		case "failed":
			o.Failed = 1
		case "runtime":
			o.RuntimeDelta = []string{"PYTHONPATH"}
		case "other runner":
			o.Suite = "unittest"
		case "interrupted":
			o.Interrupted = true
		}
		if err := r.coverage(Test, matched); err == nil {
			t.Error("invalid observation", change)
		}
	}
	r := run()
	r.Criteria = want + "\n" + "核对成功时的输出。"
	if err := r.coverage(Test, "1. "+mixed+"\n2. "+matched); err == nil {
		t.Error("a different criterion inherited the exemption")
	}
}
