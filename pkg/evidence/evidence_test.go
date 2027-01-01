package evidence

import "testing"

func TestSeparateFindings(t *testing.T) {
	for _, s := range []string{"1. ok\n2. OK", "1. 完成\n2. 已完成", "1. 未实际验证\n2. 打开设置成功", "1. 本项跳过测试\n2. ok", "1. 报表导出正常\n2. 报表 导出正常。", "1. 看到第一页\n3. 看到第三页", "1. Tests failed\n2. 看到设置页", "1. 测试通过\n2. 已验证", "1. 已复核\n2. not yet tested"} {
		if Numbered(2, s) == nil {
			t.Error(s)
		}
	}
	for _, s := range []string{"1. 断网失败后能重试\n2. 未授权请求返回 403，符合预期", "1、错误输入被拒绝\r\n2、pytest: 100 passed, 0 failed", "1) 旧版本抛出 OverflowError\n2) 修复后实际值等于 True"} {
		if err := Numbered(2, s); err != nil {
			t.Error(s, err)
		}
	}
}

func TestReviewScopeComesFromTask(t *testing.T) {
	const source = "源码第 2 行上界含 10，代入后为真（未执行代码，任务只要求静态核查）"
	const brief = "静态核查，不要求运行测试"
	if !Concrete(ReviewScope(brief, nil, source)) {
		t.Fatal("source-only evidence refused")
	}
	for _, raw := range []string{
		ReviewScope("确认取值", nil, source),
		ReviewScope(brief, []string{"必须运行测试并保留输出"}, source),
		ReviewScope(brief, nil, source+"，仍有一项未验证"),
		ReviewScope(brief, nil, "（未执行代码）"),
		ReviewScope(brief, nil, "该路径未执行代码"),
	} {
		if Concrete(raw) {
			t.Error(raw)
		}
	}
}

func TestScopedStaticDisclosureRequiresSeparateEvidence(t *testing.T) {
	const brief = "检查边界，只做静态推演，不要求运行测试"
	const disclosure = "本轮只做静态推演，未实际执行，无反例。"
	const checked = "代入 10 走闭区间分支，返回 True；" + disclosure
	const source = "以上为基于源码的静态推演，未实际执行；没有反例。"
	if err := Numbered(2, ReviewScope(brief, nil, "1. "+checked+"\n2. 代入 -1 小于下界，返回 False。"+source)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		ReviewScope("核对边界", nil, checked),
		ReviewScope(brief, []string{"必须运行测试"}, checked),
		ReviewScope(brief, []string{"另请执行测试"}, checked),
		ReviewScope(brief, nil, disclosure),
		ReviewScope(brief, nil, source),
		ReviewScope(brief, nil, "源码推演（未执行代码），无反例。"),
		ReviewScope(brief, nil, "1. 源码推演（未执行代码）"),
		ReviewScope(brief, nil, source+"当前与预期不符"),
		ReviewScope(brief, nil, "当前版本未实际执行；没有反例。"),
		ReviewScope(brief, nil, checked+"当前仍能复现原问题"),
		ReviewScope(brief, nil, "代入 10 正常；本次只做静态核查，未实际执行，且未覆盖下界"),
		ReviewScope(brief, nil, "本轮只做静态推演，未实际执行必经的分支。"),
		ReviewScope(brief, nil, "执行者未实际执行，已阅读静态分析"),
	} {
		if Numbered(1, raw) == nil {
			t.Errorf("invalid static evidence accepted: %q", raw)
		}
	}
}

func TestExplicitContradictionsInCurrentFindings(t *testing.T) {
	for _, text := range []string{
		"当前实现与预期不符，第二项返回空值", "候选仍能复现原问题", "实测结果不符合验收标准",
		"本版仍会抛出未处理异常", "当前版本未修复原问题", "the candidate still reproduces the bug",
		"actual result does not match the expected output", "当前实现仍会失败", "本版依然报错", "REVIEW_BLOCK",
	} {
		if Concrete(text) || !CurrentMismatch(text) {
			t.Errorf("accepted a contrary finding: %s", text)
		}
	}
	for _, text := range []string{
		"旧版与预期不符，候选第二项返回 2", "输入不符合要求时拒绝提交，返回 400", "新版无法复现原问题",
		"旧实现仍能复现原问题，替换后为真", "命名中包含未修复字样的示例正常保留",
	} {
		if !Concrete(text) || CurrentMismatch(text) {
			t.Errorf("rejected negative example: %s", text)
		}
	}
	for _, text := range []string{"第二项未验证", "未实际运行", "1 skipped", "缺少证据"} {
		if CurrentMismatch(text) || !Conflict(text) {
			t.Errorf("missing proof is distinct from evidence of a regression: %s", text)
		}
	}
}
