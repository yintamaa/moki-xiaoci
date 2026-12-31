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
