// Package regression checks a local test invocation against its control.
// Only the configured worker invokes the recorder, under its usual sandbox
// and approvals. The scheduler never executes model-supplied commands.
package regression

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Observation contains test counts, not a transcript. The test framework
// and exit status must agree. "Skipped" never counts as an executed case.
type Observation struct {
	Args   []string `json:"args"`
	Exit   int      `json:"exit"`
	Suite  string   `json:"suite"`
	Total  int      `json:"total"`
	Failed int      `json:"failed"`
}

var (
	ansi         = regexp.MustCompile("\x1b\\[[0-9;]*m")
	pytest       = regexp.MustCompile(`(?m)^=*\s*((?:[0-9]+ (?:failed|passed|skipped|deselected|warnings?|errors?|xfailed|xpassed)(?:, )?)+) in [0-9.]+s`)
	pytestCount  = regexp.MustCompile(`([0-9]+) (passed|failed|errors?|xpassed)`)
	unittest     = regexp.MustCompile(`(?m)^Ran ([0-9]+) tests? in [0-9.]+s\s+(OK|FAILED)(?: \(([^)\n]+)\))?\s*$`)
	pythonCount  = regexp.MustCompile(`([a-zA-Z ]+)=([0-9]+)`)
	goTests      = regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL): .+ \([0-9.]+s\)\s*$`)
	goFail       = regexp.MustCompile(`(?im)^(?:# |\?|FAIL\s+.+\[(?:setup|build) failed\]|.*\[no tests to run\])`)
	tapPass      = regexp.MustCompile(`(?m)^# pass ([0-9]+)\s*$`)
	tapFail      = regexp.MustCompile(`(?m)^# fail ([0-9]+)\s*$`)
	cargo        = regexp.MustCompile(`(?m)^test result: (?:ok|FAILED)\. ([0-9]+) passed; ([0-9]+) failed;`)
	jsTests      = regexp.MustCompile(`(?m)^\s*Tests:?\s+((?:[0-9]+ (?:failed|passed|skipped|todo|pending)(?:,? \|? ?)?)+)(?:\([0-9]+\)|[0-9]+ total)`)
	setupFailure = regexp.MustCompile(`(?im)^(?:.*\b(?:ModuleNotFoundError|ImportError|SyntaxError|PermissionError|FileNotFoundError|NoClassDefFoundError):|.*\b(?:command not found|error collecting|setup failed|no tests (?:ran|found)|cannot find module|test suite failed to run)\b|ERROR:|ERROR at (?:setup|teardown))`)
)

func number(s string) int {
	v, err := strconv.ParseUint(s, 10, 31)
	if err != nil {
		return 0
	}
	return int(v)
}

// Inspect only recognizes explicit runner summaries. Unsupported formats,
// truncated results, infrastructure problems and a bare exit code fail closed.
func Inspect(log string, exit int) Observation {
	out := Observation{Exit: exit}
	text := strings.ReplaceAll(ansi.ReplaceAllString(log, ""), "\r", "")
	if exit < 0 || exit > 1 || setupFailure.MatchString(text) {
		return out
	}
	if m := unittest.FindStringSubmatch(text); m != nil {
		out.Suite = "unittest"
		out.Total = number(m[1])
		for _, p := range pythonCount.FindAllStringSubmatch(m[3], -1) {
			switch strings.TrimSpace(p[1]) {
			case "failures":
				out.Failed += number(p[2])
			case "skipped", "expected failures":
				out.Total -= number(p[2])
			default:
				return Observation{Exit: exit}
			}
		}
		if (m[2] == "OK") != (out.Failed == 0) {
			return Observation{Exit: exit}
		}
		return out
	}
	if m := pytest.FindStringSubmatch(text); m != nil {
		out.Suite = "pytest"
		return pythonOrJS(out, m[1])
	}
	if m := jsTests.FindStringSubmatch(text); m != nil {
		out.Suite = "js"
		return pythonOrJS(out, m[1])
	}
	if pass, fail := tapPass.FindStringSubmatch(text), tapFail.FindStringSubmatch(text); pass != nil && fail != nil {
		out.Suite = "tap"
		out.Failed = number(fail[1])
		out.Total = number(pass[1]) + out.Failed
		return out
	}
	if ms := cargo.FindAllStringSubmatch(text, -1); len(ms) > 0 {
		out.Suite = "cargo"
		for _, m := range ms {
			out.Total += number(m[1]) + number(m[2])
			out.Failed += number(m[2])
		}
		return out
	}
	if ms := goTests.FindAllStringSubmatch(text, -1); len(ms) > 0 && !goFail.MatchString(text) {
		out.Suite = "go"
		out.Total = len(ms)
		for _, m := range ms {
			if m[1] == "FAIL" {
				out.Failed++
			}
		}
	}
	return out
}

func pythonOrJS(out Observation, summary string) Observation {
	for _, m := range pytestCount.FindAllStringSubmatch(summary, -1) {
		switch m[2] {
		case "passed":
			out.Total += number(m[1])
		case "failed":
			out.Failed += number(m[1])
			out.Total += number(m[1])
		default:
			return Observation{Exit: out.Exit}
		}
	}
	return out
}

func (o Observation) Green() bool {
	return o.Exit == 0 && o.Suite != "" && o.Total > 0 && o.Failed == 0 && len(o.Args) > 0
}

func Compare(candidate, control Observation) error {
	if !candidate.Green() {
		return errors.New("没有取得候选版本实际执行且通过的测试摘要")
	}
	if !slices.Equal(candidate.Args, control.Args) {
		return errors.New("对照命令或参数与候选不一致，不能证明回归有效")
	}
	if control.Suite == "" || control.Suite != candidate.Suite || control.Total != candidate.Total {
		return errors.New("对照测试未执行完整、环境异常或测试数量不一致，请核对原日志")
	}
	if control.Green() {
		return ErrIneffective
	}
	if control.Exit != 1 || control.Failed <= 0 {
		return errors.New("未观察到旧版实际用例失败，不能证明测试有效")
	}
	return nil
}

var ErrIneffective = errors.New("相同用例在旧实现上也通过，请补充能检出原问题的断言")
