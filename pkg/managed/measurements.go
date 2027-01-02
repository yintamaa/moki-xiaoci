package managed

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/yintamaa/life-agent/pkg/agentjson"
)

// Inner test runs can fail by design. Keep their counts separate from
// the recorder's observations of the actual process. No test command is
// constructed from these values.
type testMeasurement struct {
	Item     int    `json:"item"`
	Test     string `json:"test"`
	Expected []int  `json:"expected"`
	Actual   []int  `json:"actual"`
}

func (r Run) countMeasurements() bool {
	if !r.localTests() || len(r.ControlFiles) == 0 || !strings.Contains(r.Criteria, "子测试") ||
		!strings.Contains(strings.ToLower(r.Title+"\n"+r.Goal+"\n"+r.Project.Rules.Test), "pytest") {
		return false
	}
	if !slices.ContainsFunc(r.ControlFiles, func(f string) bool { return strings.HasSuffix(f, ".py") }) {
		return false
	}
	for _, item := range requirements(r.Criteria) {
		if !countSubject.MatchString(item) || !strings.Contains(item, "失败") || countConflict.MatchString(item) {
			return false
		}
	}
	return true
}

var testSelector = regexp.MustCompile(`^(?:[\p{L}\p{N}_]+::)*test_[\p{L}\p{N}_]+$`)

func (r Run) readMeasurements(text string, s *Step) (Decision, error) {
	var reply struct {
		Decision
		Measurements []testMeasurement `json:"measurements"`
	}
	if err := agentjson.DecodeReply(text, &reply); err != nil {
		return Decision{}, err
	}
	// Preserve the prose contract of tests dispatched before an upgrade,
	// including objections and unavailable measurements.
	if reply.Measurements == nil {
		return validateDecision(reply.Decision, r.Head, "")
	}
	if reply.Status != "pass" || len(reply.Measurements) == 0 || reply.Evidence != "" {
		return Decision{}, errors.New("只有通过的测试可提交非空 measurements，不能与文字回执混用")
	}
	o := s.Observation
	if s.Version != r.Head || o == nil || !o.Green() || o.Suite != "pytest" || o.Skipped != 0 || o.CaseSet == "" || o.TestScope == "" {
		return Decision{}, errors.New("请核对本版全部具名测试的执行范围和结果")
	}
	items := requirements(r.Criteria)
	lines := make([]string, len(items))
	failures, success := false, false
	for _, row := range reply.Measurements {
		i := row.Item - 1
		if i < 0 || i >= len(items) {
			return Decision{}, errors.New("测试统计的验收项编号超出范围")
		}
		file, name, ok := strings.Cut(row.Test, "::")
		if !ok || !strings.HasSuffix(file, ".py") || !slices.Contains(r.ControlFiles, file) || !testSelector.MatchString(name) ||
			(!slices.Contains(o.Args, row.Test) && !slices.Contains(o.Args, "./"+row.Test)) {
			return Decision{}, fmt.Errorf("第 %d 项的测试名未对应到本版记录器的具名参数与改动文件", row.Item)
		}
		if len(row.Expected) != 5 || !slices.Equal(row.Expected, row.Actual) {
			return Decision{}, fmt.Errorf("第 %d 项的五个统计值不全或实测与预期不符", row.Item)
		}
		a := row.Actual
		if slices.Min(a) < 0 || slices.Max(a[:4]) == 0 || a[4] > 255 || (a[0] > 0 && a[4] == 0) {
			return Decision{}, fmt.Errorf("第 %d 项的测试计数和退出码无效或相互矛盾", row.Item)
		}
		failures = failures || a[1] > 0 && a[4] != 0
		success = success || a[0] == 0 && a[1] == 0 && a[2] > 0 && a[4] == 0
		if lines[i] == "" {
			lines[i] = fmt.Sprintf("%d. 内层按父失败、子失败、子通过、普通通过、退出码核对", row.Item)
		}
		lines[i] += fmt.Sprintf("。%s 预期 %v，实测 %v", row.Test, row.Expected, row.Actual)
	}
	for i, line := range lines {
		if line == "" {
			return Decision{}, fmt.Errorf("第 %d 项缺少本次测试的实测数据", i+1)
		}
	}
	if !failures || (strings.Contains(r.Criteria, "全部通过") && !success) {
		return Decision{}, errors.New("未取得子测试失败或验收要求的全部通过场景，请核对计数与退出码")
	}
	reply.Evidence = strings.Join(lines, "\n")
	return validateDecision(reply.Decision, r.Head, "")
}
