package managed

import (
	"strings"
	"testing"
)

func TestExpectedSetupFailureIsNotASkippedSuite(t *testing.T) {
	const criterion = "前置钩子抛出异常时保留原有状态，后续其他参数仍能运行。"
	const inner = "新增用例已通过，验证 setup 抛出 ValueError 时保留已有缓存，测试体未执行。"
	const control = "前置步骤抛出异常时返回原状态，后续两个参数已通过。"
	run := func(t *testing.T) Run {
		t.Helper()
		r := comparison(t)
		r.Criteria = criterion
		o := sample(false)
		o.CaseSet = strings.Repeat("a", 64)
		o.TestScope = "matched"
		r.Step().Observation = o
		return r
	}
	for _, line := range []string{inner, "用例已通过，验证 setup 完成后抛出 ValueError(\"empty\") 时保留上次状态 (3, 4)，测试体未执行。", "检查用例通过，断言初始化阶段抛出异常时，内层测试体没有运行。"} {
		r := run(t)
		if err := r.coverage(Test, line); err != nil {
			t.Errorf("missed expected result %q: %v", line, err)
		}
	}
	for _, bad := range []string{
		strings.Replace(inner, "测试体", "外层测试体", 1),
		strings.Replace(inner, "测试体", "测试集", 1),
		strings.Replace(inner, "测试体", "新增测试体", 1),
		strings.Replace(inner, "测试体", "下一用例的测试体", 1),
		strings.Replace(inner, "保留已有缓存", "应运行主体", 1),
		strings.Replace(inner, "保留已有缓存", "必须运行主体", 1),
		strings.Replace(inner, "保留已有缓存", "本次操作继续", 1),
		strings.Replace(inner, "保留已有缓存", "本应继续执行", 1),
		strings.Replace(inner, "通过", "未通过", 1),
		strings.Replace(inner, "已有缓存", "已有缓存，但", 1),
		strings.Replace(inner, "未执行。", "未执行是遗漏。", 1),
		"setup 抛出异常时测试体未执行。", "本轮测试体未执行。", "因依赖问题测试体未执行。",
		inner + "要验证的用例没有运行。", inner + "候选仍然崩溃。", inner + "1 skipped", inner + "必要断言未覆盖。",
	} {
		r := run(t)
		if err := r.coverage(Test, bad); err == nil {
			t.Errorf("missed omission %q", bad)
		}
	}
	for _, kind := range []string{"scope", "skips", "criteria", "detail", "record", "other", "positive-body", "wrong-item", "unexpected-fault"} {
		r := run(t)
		o := r.Step().Observation
		line := inner
		switch kind {
		case "scope":
			o.TestScope = ""
		case "skips":
			o.Skipped = 1
		case "criteria":
			r.Criteria = "每项用例的测试体都要执行"
		case "detail":
			o.CaseSet = ""
		case "record":
			r.Step().Observation = nil
		case "other":
			o.Failed = 1
		case "positive-body":
			r.Criteria = "初始化抛出异常时测试体仍须执行"
		case "unexpected-fault":
			r.Criteria = "初始化不应该抛出异常时继续处理"
		case "wrong-item":
			r.Criteria = criterion + "\n第二项验证正常调用"
			line = "1. " + control + "\n2. " + inner
		}
		if err := r.coverage(Test, line); err == nil {
			t.Errorf("wrong scope: %s", kind)
		}
	}
}
