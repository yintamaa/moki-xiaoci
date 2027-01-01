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
