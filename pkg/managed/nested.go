package managed

import (
	"regexp"
	"strings"
)

// Count assertions from an inner pytest run must identify the example or
// its failing input, report an actual match, and include the subtest total.
// Match whole sentences so a finding about the outer runner survives.
const (
	innerSubject = `(?:内层|子进程|示例)(?:输出|结果|汇总)?[ \t:：]*`
	itemCount    = `(?:[一二两三四五六七八九十]+|[1-9][0-9]*[ \t]*)个`
	failingInput = `(?:test_[a-zA-Z0-9_]+[ \t]+)?输入` + itemCount + `子测试失败的父测试` +
		`(?:、` + itemCount + `[^。；;，,、\n]{1,32})*[,，][ \t]*`
	subtestSummary = `(?:实测|实际|断言)(?:已)?匹配[ \t:：]*[1-9][0-9]* failed` +
		`(?:[,，][ \t]*[1-9][0-9]* passed)?(?:[,，][ \t]*[1-9][0-9]* subtests? passed)?` +
		`[,，][ \t]*[1-9][0-9]* subtests? failed(?:[,，][ \t]*(?:内部|内层)?退出码(?:为)?[ \t]*1)?`
)

var (
	countSubject     = regexp.MustCompile(`统计|汇总|计数|退出码`)
	countConflict    = regexp.MustCompile(`外层|主进程|记录器|本版|候选|本轮|不应|不能|禁止|不得|应为|但|却`)
	countMismatch    = regexp.MustCompile(`不符|不一致|不匹配|未匹配|偏差|遗漏|少计|漏计|多计|未能|仍然?失败`)
	assertedSubtests = regexp.MustCompile(`^(?:[0-9]+[.、][ \t]*)?(?:` + innerSubject + `|` + failingInput + `)(` + subtestSummary + `)$`)
)

func expectedSubtestCounts(criterion, line string) string {
	if !strings.Contains(line, " failed") || !strings.Contains(criterion, "失败") || !countSubject.MatchString(criterion) || countMismatch.MatchString(line) ||
		!(strings.Contains(criterion, "子测试") || strings.Contains(criterion, "失败退出码")) || countConflict.MatchString(criterion) {
		return line
	}
	parts := strings.Split(line, "。")
	for i, part := range parts {
		m := assertedSubtests.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil || countConflict.MatchString(part) {
			continue
		}
		// Keep the input, observed values, exit code and every other finding.
		part = strings.Replace(part, "子测试失败的父测试", "子项失败的父测试", 1)
		parts[i] = strings.Replace(part, m[1], strings.Replace(m[1], " failed", " 个父失败", 1), 1)
	}
	return strings.Join(parts, "。")
}
