package managed

import "testing"

func TestRecordedClaimsRespectScopeAndCounts(t *testing.T) {
	r := comparison(t)
	r.Step().Observation = sample(false)
	const observations = "同名文件改动后实际读取的内容和预期一致。"
	for _, footer := range []string{
		"外层记录器实测 3 条全部通过，失败 0、跳过 0、预期失败 0，退出码 0。",
		"外层通过，旧版退出码 1。内层退出码 2。",
		"内层样例预期失败 1，退出码 1。记录器返回码 0。",
		"内层预期 1 项失败，实测一致，外层退出码为 0。",
		"外层全部通过。测试输入为退出码 2。",
		"核对记录器的运行参数，预期失败 1。",
		"外层已通过，内层示例有 2 项失败，退出码 1。",
		"内层缺少实际验证时必须报错，断言符合预期。",
	} {
		if err := r.coverage(Test, observations+footer); err != nil {
			t.Errorf("scope %s: %v", footer, err)
		}
	}
	for _, footer := range []string{
		"内层 1 个用例失败，外层退出码为 0。", // No matching criterion or assertion.
		"外层记录器实测 4 条全部通过。", "外层有 1 项失败。", "外层失败 1。",
		"外层有必测用例漏跑。", "外层 2 个用例漏跑。", "外层执行报错。", "主进程退出码非零。",
		"记录器返回码为 1。", "外层进程退出码 -1。", "外层跳过数 1。",
		"有部分断言未核对。", "缺少实际验证。", "关键用例漏跑。", "外层仍有两次失败。",
		"外层记录器实测 3 条全部通过，失败 0、跳过 0、预期失败 0，退出码 2。",
		"外层记录器实测 3 条全部通过，失败 0、跳过 0、预期失败 1，退出码 0。",
		"外层已通过，退出码 1。", "外层执行完成，失败数为 1。", "外层通过，内层成功，记录器退出码 1。",
		"外层失败数为 999999999999999999999999。", "主进程通过，外层仍失败。", "外层断言失败。",
		"外层 3 条全部通过，失败 0、跳过 1，退出码 0。", "外层退出码为 0，记录器退出码为 2。",
	} {
		if err := r.coverage(Test, observations+footer); err == nil {
			t.Errorf("missed %s", footer)
		}
	}
	for _, line := range []string{"1. 缺少实际验证。", "1： 部分断言未核对。", "1) 记录器退出码为 2。"} {
		if r.coverage(Test, line) == nil {
			t.Error("missed numbered item", line)
		}
	}
	r.Step().Observation.Skipped = 2
	for _, counts := range []string{"跳过 2", "跳过 1、预期失败 1", "跳过 0、预期失败 2", "跳过 0"} {
		if err := r.coverage(Test, observations+"外层"+counts); err != nil {
			t.Error(counts, err)
		}
	}
	for _, counts := range []string{"跳过 3", "跳过 1、预期失败 2", "预期失败 3", "预期失败 2、跳过 1"} {
		if err := r.coverage(Test, observations+"外层"+counts); err == nil {
			t.Error("impossible", counts)
		}
	}
}
