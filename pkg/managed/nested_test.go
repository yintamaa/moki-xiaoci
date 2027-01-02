package managed

import (
	"strings"
	"testing"
)

func TestNestedSummaryInstructionIsScopedToRecordedTests(t *testing.T) {
	r := comparison(t)
	const instruction = "内层断言"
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

func TestMeasuredSubtestTablesKeepContradictions(t *testing.T) {
	const ten = "子测试失败时统计总数和通过数。"
	const one = "「1 failed, 1 subtests passed, 2 subtests failed」"
	const two = "「2 failed, 1 passed, 3 subtests failed」"
	const heading = "内层实测匹配，原始计数为"
	const mixed = "混排三组，预期普通失败 2、子测试失败 3、子测试通过 0。" + heading + two + "。"
	const ordered = heading + one + two + "。"
	const stop = "首次失败停止时匹配" + one + "，后者未执行第二个子测试。"
	const skips = "父测试跳过时匹配「1 skipped, 1 subtests failed」；子测试一跳过一失败时匹配「1 passed, 1 subtests failed」，详细模式另计「1 skipped」。"
	run := func() Run {
		r := comparison(t)
		r.Criteria = ten
		o := sample(false)
		o.CaseSet = strings.Repeat("f", 64)
		o.TestScope = "matched"
		r.Step().Observation = o
		return r
	}
	copy := expectedSubtestCounts(ten, ordered+stop)
	for _, token := range []string{"首次失败停止时匹配", "3 subtests", "第二个子测试", "1 subtests passed, 2 subtests"} {
		if !strings.Contains(copy, token) {
			t.Errorf("removed assertion detail %q in %s", token, copy)
		}
	}
	for _, line := range []string{mixed, ordered, ordered + stop, ordered + skips, mixed + "父测试关闭子测试详细显示后为" + one + "。"} {
		r := run()
		if err := r.coverage(Test, line); err != nil {
			t.Errorf("missed expected summary %s: %v", line, err)
		}
		if err := r.coverage(Review, line); err == nil {
			t.Errorf("waived reviewer %s", line)
		}
	}
	for _, line := range []string{
		"内层预期匹配" + one, "示例有子测试失败，预期为" + one,
		heading + "「1 failed」", heading + one + "，另有" + two, heading + one + "，退出码 3",
		ordered + "子测试实测为" + one + "，重跑又有" + two + "。",
		ordered + "当前子测试汇总匹配" + one + "。",
		ordered + "主进程子测试汇总匹配" + one + "。",
		ordered + "子测试未匹配" + one + "。",
		ordered + "子测试预期匹配" + one + "。",
		ordered + "普通子测试匹配" + one + "，后者未执行第二个子测试。",
		ordered + "首次失败停止时匹配" + one + "，后者未执行第二个子测试。另一个未执行。",
		ordered + "外层通过。子测试匹配" + one + "。", heading + "「1 failed, 1 failed, 1 subtests failed」",
		heading + "「1 failed, 1 subtests failed extra」", heading + "「1 failed, 1 skipped, 1 subtests failed」",
		"外层" + heading + one, "候选汇总为" + one, "本轮" + heading + one,
		"外层测试失败。" + ordered, ordered + "另有 1 failed。",
		ordered + "记录器实测" + two, ordered + "内层结果和预期不一致。", ordered + "外层用例未执行。",
		ordered + "未执行第二个子测试。", ordered + "首次失败停止时匹配" + two + "，后者未执行第二个测试。",
		ordered + "首次失败停止时匹配" + one + "，外层未执行第二个子测试。",
		ordered + "未执行第二个子测试，但其他断言通过。",
		ordered + "另计「1 skipped」。", ordered + "新增测试被跳过。",
		ordered + "另一个子测试失败 2。",
		strings.Replace(mixed, "子测试失败 3", "子测试失败 2", 1),
		ordered + "外层通过，然而有「1 failed, 1 subtests failed」。",
		ordered + "内层实测匹配「1 failed, 3 subtests failed」。本版依然复现原缺陷。",
	} {
		r := run()
		if err := r.coverage(Test, line); err == nil {
			t.Errorf("lost finding: %s", line)
		}
	}
}

func TestNumericSubtestAssertions(t *testing.T) {
	r := comparison(t)
	r.Criteria = "混跑时父测试与子测试失败数分别统计，失败退出码正确。"
	o := sample(false)
	o.CaseSet = strings.Repeat("d", 64)
	o.TestScope = "matched"
	r.Step().Observation = o
	const input = "内层混跑输入包含一个子测试失败的父测试、一个普通失败。"
	const match = "预期与实测均为父失败 2、子失败 1、子通过 2、普通通过 0、退出码 1。"
	const asserted = "另核对首次失败停止及中断断言，均匹配。"
	const stop = "首次失败停止时普通失败 1、子失败 1，第二个子测试未执行。"
	const measured = input + match
	const full = measured + asserted + stop
	for _, line := range []string{measured, "1. " + full, "内层输入为1 个子测试失败的父测试。预期与实测均为父失败 1、子失败 3、子通过 0、退出码 1。"} {
		if err := r.coverage(Test, line); err != nil {
			t.Error(line, err)
		}
		if err := r.coverage(Review, line); err == nil {
			t.Error("waived reviewer finding")
		}
	}
	for _, line := range []string{
		input, input + "按计划执行。" + match, strings.Replace(measured, "内层", "外层", 1),
		strings.Replace(measured, "预期与实测均为", "预期为", 1),
		strings.Replace(measured, "子失败 1", "子失败 0", 1),
		strings.Replace(measured, "退出码 1", "退出码 0", 1),
		full + "另有 1 failed。", full + "实际汇总不匹配。", full + "外层漏跑，测试未执行。",
		measured + stop, asserted + stop, measured + "外层通过。" + asserted + stop,
		measured + asserted + "另一个子测试未执行。",
		strings.Replace(full, "第二个子测试", "第二个必测用例", 1),
		strings.Replace(full, "第二个子测试", "外层第二个子测试", 1),
		strings.Replace(full, "第二个子测试", "第一个子测试", 1),
		full + "记录器退出码 1。",
	} {
		if err := r.coverage(Test, line); err == nil {
			t.Error("accepted", line)
		}
	}
	r.Criteria = "核对普通测试输出。"
	if r.coverage(Test, full) == nil {
		t.Fatal("unrelated requirement")
	}
}
