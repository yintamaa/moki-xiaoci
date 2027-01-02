package managed

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yintamaa/life-agent/pkg/regression"
)

const claimPrefix = `^(?:[0-9]+[.、:：)）][ \t]*)?`

var (
	unverifiedCase = regexp.MustCompile(claimPrefix + `(?:缺少实际(?:核对|验证|测试)|(?:仍有|有)?(?:部分|必测|指定|关键|新增)(?:用例|测试|断言|场景)(?:未核对|漏跑))$`)
	outerSubject   = regexp.MustCompile(claimPrefix + `(?:外层(?:记录器|进程|测试|用例)?|主进程|记录器)[ \t]*(?:显示|汇总|结果)?[：: \t]*`)
	outerProblem   = regexp.MustCompile(`^(?:(?:执行|运行)?报错|(?:退出码|返回码)(?:为)?非零|(?:仍然?|依然|断言)?失败$|` +
		`(?:仍?有|共)?(?:必测|指定|关键|新增)?(?:用例|测试)漏跑|` +
		`(?:仍?有|共)?[ \t]*[1-9一二两三四五六七八九十][0-9一二两三四五六七八九十]*[ \t]*(?:项|次|个|条)?(?:用例|测试)?(?:失败|漏跑|未执行))`)
	outerValue  = regexp.MustCompile(`^(失败|跳过|预期失败|退出码|返回码)(?:数)?[ \t]*(?:为|=|:|：)?[ \t]*(-?[0-9]+)(?:[ \t]*(?:项|次|条|个))?$`)
	outerPassed = regexp.MustCompile(`^(?:实测|执行|运行|共)?[ \t]*([0-9]+)[ \t]*(?:项|条|个)(?:测试|用例)?全(?:部)?通过$`)
)

// A green observation cannot override a tester's contrary finding. Only
// compare counts explicitly attributed to the outer runner. An inner
// example or the baseline may itself be expected to fail.
func checkRecordedClaims(text string, o *regression.Observation) error {
	for sentence := range strings.FieldsFuncSeq(text, func(r rune) bool { return strings.ContainsRune("。；;！!\n", r) }) {
		outer := false
		skipped, expected := 0, 0
		for field := range strings.FieldsFuncSeq(sentence, func(r rune) bool { return strings.ContainsRune("，,、", r) }) {
			part := strings.TrimSpace(field)
			if unverifiedCase.MatchString(part) {
				return errors.New("测试回执说明仍有项目未验证，请核对必测用例和断言")
			}
			if at := outerSubject.FindStringIndex(part); at != nil {
				outer = true
				part = part[at[1]:]
			}
			if !outer {
				continue
			}
			if outerProblem.MatchString(part) {
				return errors.New("回执报告外层测试失败或漏跑，请核对本轮测试记录")
			}
			if n := outerPassed.FindStringSubmatch(part); n != nil {
				reported, err := strconv.Atoi(n[1])
				if err != nil || reported != o.Total {
					return fmt.Errorf("节点记录外层通过 %d 项，请核对回执的通过数", o.Total)
				}
				continue
			}
			n := outerValue.FindStringSubmatch(part)
			if n == nil {
				// Never carry the subject across unrelated prose.
				outer = part == "通过" || part == "已通过" || part == "全部通过" || part == "执行完成"
				continue
			}
			count, err := strconv.Atoi(n[2])
			if err != nil || count < 0 {
				return errors.New("回执中的外层计数或退出码无效")
			}
			switch n[1] {
			case "预期失败":
				expected = count
			case "跳过":
				skipped = count
			case "失败":
				if count != o.Failed {
					return fmt.Errorf("外层失败数不一致，节点记录 %d 项，回执填写 %d 项", o.Failed, count)
				}
			default:
				if count != o.Exit {
					return fmt.Errorf("外层退出码不一致，节点记录 %d，回执填写 %d", o.Exit, count)
				}
			}
			// The recorder groups skipped tests and expected failures.
			// Reject impossible totals without requiring both subtotals.
			if skipped > o.Skipped || expected > o.Skipped-skipped {
				return fmt.Errorf("外层跳过与预期失败合计超过节点记录的 %d 项，请核对回执", o.Skipped)
			}
		}
	}
	return nil
}
