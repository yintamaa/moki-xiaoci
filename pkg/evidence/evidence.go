// Package evidence checks the shape and consistency of itemized observations.
// It cannot establish that a claim is true. Artifact and execution checks belong
// to the host that owns the particular task.
package evidence

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/yintamaa/life-agent/pkg/agentjson"
)

var (
	zeroCount = regexp.MustCompile(`(?i)\b0 (?:tests? )?(?:failed|skipped|pending|blocked)\b`)
	ordinal   = regexp.MustCompile(`^\s*([0-9]+)\s*[.、)）:：]\s*`)
	negative  = regexp.MustCompile(`(?i)未(?:能|曾|实际|完成)?(?:验证|核实|核查|复核|测试|执行|运行|覆盖|通过|达标|解决)|尚未完成|没有(?:验证|核实|运行|执行|测试|通过)|无法(?:确认|验证|核实|执行|测试)|证据不足|(?:仍|还|测试|编译|验收|复核|用例)(?:然)?失败|不(?:通过|达标|符合要求)|待(?:补测|确认|验证|核实)|缺少(?:证据|测试)|跳过(?:了)?(?:本项|测试|验证)|\b(?:not (?:yet )?(?:run|tested|verified|checked|covered|implemented|fixed|passing)|untested|unverified|unresolved|blocked|pending|skipped|todo|tests? failed|[1-9][0-9]* failed)\b`)
)

// Concrete rejects a restated verdict or explicit uncertainty. Be careful not
// to mistake a negative test ("拒绝未授权请求") for a negative finding.
func Concrete(text string) bool {
	text = strings.TrimSpace(text)
	if agentjson.BareVerdict(text) {
		return false
	}
	brief := strings.ToLower(strings.Trim(text, " \t\r\n，。！,.!-_…"))
	switch key(brief) {
	case "源码推演", "静态推演", "静态核查", "没有反例", "无反例", "源码推演无反例", "源码推演没有反例":
		return false
	}
	switch brief {
	case "", "n/a", "none", "null", "true", "done", "complete", "completed", "all passed", "all tests passed", "lgtm", "failed", "fail", "无", "暂无", "完成", "已完成", "达标", "符合", "符合要求", "验证通过", "测试通过", "核实通过", "全部达标", "失败", "没跑", "无异常", "已验证", "已核对", "无遗漏", "是", "具体操作、依据和结论":
		return false
	}
	return !Conflict(text)
}

// Anchor mismatches to a present-tense subject. The same symptoms on the
// baseline may be the expected outcome of a successful regression check.
var currentConflict = regexp.MustCompile(`(?i)REVIEW_BLOCK|(?:候选|当前|本版|新版|新实现|实测)(?:版本|实现|代码|补丁|结果|输出)?[ \t]*` +
	`(?:(?:仍然?|依然|还是)(?:会)?(?:失败|出错|未通过|报错|崩溃)|` +
	`(?:仍然?|依然|还是)?(?:与预期不(?:符|一致)|不符合验收(?:标准|要求)|(?:能|可|可以)?复现(?:了)?原(?:问题|错误|缺陷)|未修复原(?:问题|错误|缺陷)|(?:会)?抛出未处理(?:的)?异常))|` +
	`\b(?:(?:the )?(?:candidate|new version) still (?:fails|reproduces (?:the )?(?:bug|issue))|actual (?:result|output) does not match (?:the )?expected)\b`)

// CurrentMismatch identifies an explicit finding about the current result.
// Unlike Conflict it does not include missing details or an unrun check.
// A contradictory finding must survive an otherwise retryable format error.
func CurrentMismatch(text string) bool {
	return currentConflict.MatchString(text)
}

func Conflict(text string) bool {
	text = zeroCount.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "输入不符合要求时", "输入非法时")
	return negative.MatchString(text) || CurrentMismatch(text)
}

var (
	staticOnly   = regexp.MustCompile(`(?:无需|不要求|不必|禁止|不要)(?:实际)?(?:运行|执行)(?:代码|测试|命令)|(?:只做|仅做|仅限|只需)静态(?:核查|复核|检查|分析|推演)`)
	needsRun     = regexp.MustCompile(`实跑|实测|(?:实际|务必|必须|要求|需要|仍须|请|还要)(?:运行|执行)|(?:运行|执行)(?:输出|记录|证据|测试|代码|命令)|(?i)\b(?:run tests|must run)\b`)
	methodOnly   = regexp.MustCompile(`[（(](?:本轮|本次)?未(?:执行|运行)(?:代码|测试|命令)(?:，(?:任务)?只要求静态(?:核查|复核|检查|分析))?[）)]`)
	staticMethod = regexp.MustCompile(`(?m)(^|[。；;，,])[ \t]*(?:(?:本轮|本次|本人)(?:只做|仅做|仅作|仅进行)|(?:以上|上述)(?:均)?为)(?:基于源码的)?静态(?:推演|分析|核查|复核|检查)[，,][ \t]*未(?:实际)?(?:执行|运行)(?:代码|测试|命令)?(?:[，,；;](?:无|没有)反例)?[ \t]*([。；;，,]|$)`)
)

// AllowsStaticReview reports the scope in the original assignment. A
// reviewer's description of its own method cannot opt out of a test.
func AllowsStaticReview(instruction string, criteria []string) bool {
	brief := instruction + "\n" + strings.Join(criteria, "\n")
	return staticOnly.MatchString(brief) && !needsRun.MatchString(staticOnly.ReplaceAllString(brief, ""))
}

// ReviewScope handles a disclosure of the method used for source-only work.
// Only the original brief can opt out of execution. Keep contrary findings,
// including anything outside a self-contained description of the method.
func ReviewScope(instruction string, criteria []string, result string) string {
	if !AllowsStaticReview(instruction, criteria) {
		return result
	}
	return staticMethod.ReplaceAllString(methodOnly.ReplaceAllString(result, ""), "$1$2")
}

func key(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, ordinal.ReplaceAllString(text, ""))
}

// Distinct requires a separate observation for each item. A bare statement
// recopied under a different ordinal is one observation, not two.
func Distinct(observations []string) error {
	if len(observations) == 0 {
		return fmt.Errorf("请补充逐项核查依据")
	}
	seen := make(map[string]int, len(observations))
	for i, text := range observations {
		k := key(text)
		if k == "" || !Concrete(ordinal.ReplaceAllString(text, "")) {
			return fmt.Errorf("第 %d 项缺少明确依据或与通过结论冲突，请核查实际结果", i+1)
		}
		if previous := seen[k]; previous > 0 {
			return fmt.Errorf("第 %d 项重复了第 %d 项的依据，请分别给出实际结果", i+1, previous)
		}
		seen[k] = i + 1
	}
	return nil
}

// Numbered also validates legacy plain text when there is a single criterion.
func Numbered(count int, text string) error {
	if count <= 1 {
		return Distinct([]string{text})
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != count {
		return fmt.Errorf("验收共 %d 项，请按顺序逐项返回编号和核查依据，每项一行", count)
	}
	for i, line := range lines {
		m := ordinal.FindStringSubmatch(line)
		if m == nil || m[1] != fmt.Sprint(i+1) {
			return fmt.Errorf("缺少第 %d 项的序号或具体核查依据", i+1)
		}
	}
	return Distinct(lines)
}
