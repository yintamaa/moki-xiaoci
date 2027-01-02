package managed

import (
	"regexp"
	"strings"
)

// Count assertions from an inner pytest run must identify the example or
// its failing input, report an actual match, and include the subtest total.
// Match whole sentences so a finding about the outer runner survives.
const (
	innerSubject  = `(?:内层|子进程|示例)(?:输出|结果|汇总)?[ \t:：]*`
	itemCount     = `(?:[一二两三四五六七八九十]+|[1-9][0-9]*[ \t]*)个`
	failingParent = itemCount + `子测试失败的父测试`
	failingInput  = `(?:test_[a-zA-Z0-9_]+[ \t]+)?输入` + failingParent +
		`(?:、` + itemCount + `[^。；;，,、\n]{1,32})*[,，][ \t]*`
	subtestSummary = `(?:实测|实际|断言)(?:已)?匹配[ \t:：]*[1-9][0-9]* failed` +
		`(?:[,，][ \t]*[1-9][0-9]* passed)?(?:[,，][ \t]*[1-9][0-9]* subtests? passed)?` +
		`[,，][ \t]*[1-9][0-9]* subtests? failed(?:[,，][ \t]*(?:内部|内层)?退出码(?:为)?[ \t]*1)?`
)

var (
	countSubject     = regexp.MustCompile(`统计|汇总|计数|退出码`)
	countConflict    = regexp.MustCompile(`外层|主进程|记录器|本版|候选|本轮|本次|当前|额外失败|实际汇总|不应|不能|禁止|不得|应为|但|却`)
	countMismatch    = regexp.MustCompile(`不符|不一致|不匹配|预期匹配|预计匹配|预期均匹配|未匹配|并非|没有匹配|未实测|实际失败|偏差|遗漏|少计|漏计|多计|未能|仍然?失败`)
	assertedSubtests = regexp.MustCompile(`^(?:[0-9]+[.、][ \t]*)?(?:` + innerSubject + `|` + failingInput + `)(` + subtestSummary + `)$`)
)

func expectedSubtestCounts(criterion, line string) string {
	if !strings.Contains(line, " failed") && !strings.Contains(line, "父失败") {
		return line
	}
	if !strings.Contains(criterion, "失败") || !countSubject.MatchString(criterion) || countMismatch.MatchString(line) ||
		!(strings.Contains(criterion, "子测试") || strings.Contains(criterion, "失败退出码")) || countConflict.MatchString(criterion) {
		return line
	}
	parts := strings.Split(line, "。")
	if strings.Contains(line, "父失败") {
		measuredCounts(parts)
	}
	for i, part := range parts {
		m := assertedSubtests.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil || countConflict.MatchString(part) {
			continue
		}
		// Keep the input, observed values, exit code and every other finding.
		part = strings.Replace(part, "子测试失败的父测试", "子项失败的父测试", 1)
		parts[i] = strings.Replace(part, m[1], strings.Replace(m[1], " failed", " 个父失败", 1), 1)
	}
	if strings.Contains(line, "「") {
		measuredSubtests(parts)
	}
	return strings.Join(parts, "。")
}

// A pytester test may verify several inner runs. Recognize a table only
// when the entire sentence is a measured set of numeric results. Later
// examples must identify a subtest scenario and repeat the comparison.
// Never discard arbitrary quoted prose, or the outer runner's result.
const (
	stopMode       = `(?:首次失败停止|遇错停止|--exitfirst)`
	failedChildren = `([1-9][0-9]*) subtests? failed`
	failedGroup    = `「[1-9][0-9]* failed(?:, [1-9][0-9]* passed)?(?:, [1-9][0-9]* subtests? passed)?, ` + failedChildren + `」`
	skippedGroup   = `「[1-9][0-9]* skipped, ` + failedChildren + `」`
)

var (
	innerTable       = regexp.MustCompile(`^(?:[0-9]+[.、][ \t]*)?内层(?:实测|实际|断言)(?:已)?匹配[，,：: \t]*(?:原始)?(?:计数|汇总)?(?:分别)?(?:为)?[ \t]*(?:` + failedGroup + `)+$`)
	namedCase        = regexp.MustCompile(`父测试|子测试|嵌套|首次失败停止|遇错停止|--exitfirst`)
	expectedSubtests = regexp.MustCompile(`预期[^。；;]{0,64}?子测试失败[ \t]+([1-9][0-9]*)\b`)
	anotherResult    = regexp.MustCompile(`(?:(?:实际|实测|[，,]|时均?|失败)匹配|实测均?为|计数仍?为|显示后为)[ \t]*` + failedGroup)
	assertedStop     = regexp.MustCompile(`(` + stopMode + `(?:时)?(?:均)?匹配` + failedGroup + `[，,][ \t]*(?:后者)?)(?:未|没有)执行(第[二三四五六七八九2-9]个子测试)$`)
	assertedSkip     = regexp.MustCompile(`(?:父|子)测试跳过时(?:均)?匹配` + skippedGroup)
	detailSkip       = regexp.MustCompile(`子测试[^，,。；;\n]{0,12}跳过[^，,。；;\n]{0,12}匹配「[1-9][0-9]* passed, ` + failedChildren + `」[，,][ \t]*(?:详细模式)?(?:另计|另显示)「[1-9][0-9]* skipped」`)
)

func measuredSubtests(parts []string) {
	table := false
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if countConflict.MatchString(part) {
			table = false
			continue
		}
		if m := innerTable.FindStringSubmatch(part); m != nil {
			table = true
			// Only a single result can corroborate a preceding expected count.
			if i > 0 && strings.Count(part, "「") == 1 && !countConflict.MatchString(parts[i-1]) {
				prev := parts[i-1]
				want := expectedSubtests.FindStringSubmatch(prev)
				if want != nil && want[1] == m[1] {
					parts[i-1] = strings.Replace(prev, want[0], strings.Replace(want[0], "子测试失败", "子项失败数", 1), 1)
				}
			}
			parts[i] = strings.ReplaceAll(part, " failed", " 次失败")
			continue
		}
		if !table || !namedCase.MatchString(part) {
			continue
		}
		part = assertedStop.ReplaceAllString(part, "${1}按条件停止于${3}之前")
		part = anotherResult.ReplaceAllStringFunc(part, func(s string) string { return strings.Replace(s, " failed", " 次失败", 1) })
		mark := func(s string) string { return strings.Replace(s, " skipped", " 次跳过", 1) }
		part = assertedSkip.ReplaceAllStringFunc(part, mark)
		parts[i] = detailSkip.ReplaceAllStringFunc(part, mark)
	}
}

var (
	measuredInput   = regexp.MustCompile(`^(?:[0-9]+[.、][ \t]*)?内层(?:混跑|混合)?输入(?:包含|为|[：:])?[ \t]*` + failingParent + `(?:、` + itemCount + `[^，,、。；;\n]{1,24})*$`)
	measuredFailure = regexp.MustCompile(`^预期与实测均为父失败 [1-9][0-9]*、子失败 [1-9][0-9]*、子通过 [0-9]+(?:、普通通过 [0-9]+)?、退出码 1(?:，各测试状态逐条匹配)?$`)
	stopAssertion   = regexp.MustCompile(stopMode + `[^。；;\n]{0,20}断言[，,]均匹配$`)
	innerStopped    = regexp.MustCompile(`^(` + stopMode + `时普通失败 1、子失败 1[，,])(第[二2]个子测试)未执行$`)
)

// A failed child may be part of the input. Require an adjacent, complete
// match with nonzero failures and the expected nonzero exit. An early stop
// needs its own successful assertion before accounting for an unrun child.
func measuredCounts(parts []string) {
	inner := false
	for i := 1; i < len(parts); i++ {
		prev, cur := strings.TrimSpace(parts[i-1]), strings.TrimSpace(parts[i])
		if countConflict.MatchString(prev) || countConflict.MatchString(cur) {
			inner = false
			continue
		}
		if measuredFailure.MatchString(cur) && measuredInput.MatchString(prev) {
			parts[i-1] = strings.Replace(parts[i-1], "子测试失败的父测试", "子项失败的父测试", 1)
			inner = true
		}
		if inner && stopAssertion.MatchString(prev) {
			parts[i] = innerStopped.ReplaceAllString(cur, "${1}按条件停止于${2}之前")
		}
	}
}
