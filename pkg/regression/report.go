// Package regression checks a local test invocation against its control.
// Only the configured worker invokes the recorder, under its usual sandbox
// and approvals. The scheduler never executes model-supplied commands.
package regression

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Observation contains test counts, not a transcript. The test framework
// and exit status must agree. "Skipped" never counts as an executed case.
type Observation struct {
	Args         []string `json:"args"`
	RuntimeID    string   `json:"runtime_id,omitempty"`
	Environment  []string `json:"environment,omitempty"`
	RuntimeDelta []string `json:"runtime_delta,omitempty"` // Diagnostic names only, never evidence of a match.
	Exit         int      `json:"exit"`
	Suite        string   `json:"suite"`
	Total        int      `json:"total"`
	Failed       int      `json:"failed"`
	Skipped      int      `json:"skipped,omitempty"`
	CaseSet      string   `json:"case_set,omitempty"`
	TestScope    string   `json:"test_scope,omitempty"`
	Interrupted  bool     `json:"interrupted,omitempty"`
}

var (
	ansi         = regexp.MustCompile("\x1b\\[[0-9;]*m")
	pytestCount  = regexp.MustCompile(`([0-9]+) (passed|failed|skipped|errors?|xpassed|xfailed|pending|todo)`)
	pytestPasses = regexp.MustCompile(`(?m)^={3,} PASSES ={3,}[ \t]*$`)
	goTests      = regexp.MustCompile(`(?m)^[ \t]*--- (PASS|FAIL|SKIP): (.+) \([0-9.]+s\)[ \t]*$`)
	goFail       = regexp.MustCompile(`(?im)^(?:# |\?|FAIL\s+.+\[(?:setup|build) failed\]|.*\[no tests to run\]|ok\s+.*\(cached\))`)
	goComplete   = regexp.MustCompile(`(?m)^(?:ok[ \t]+.+|FAIL(?:[ \t]+.+)?|PASS)\s*\z`)
	goPanic      = regexp.MustCompile(`(?m)^panic: `)
	tapPass      = regexp.MustCompile(`(?m)^# pass ([0-9]+)\s*$`)
	tapFail      = regexp.MustCompile(`(?m)^# fail ([0-9]+)\s*$`)
	tapResult    = regexp.MustCompile(`(?i)^(not ok|ok) ([0-9]+) - (.+?)(?: # (SKIP|TODO)(?: .*)?)?$`)
	tapPlan      = regexp.MustCompile(`^1\.\.([0-9]+)$`)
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
	return InspectTests(log, exit, nil)
}

// InspectTests checks named results against frozen repository-relative
// test paths. Files are identifiers, never opened or used as arguments.
func InspectTests(log string, exit int, files []string) Observation {
	return TestChanges{}.Inspect(log, exit, files)
}

// Inspect checks the same frozen declarations on both revisions.
func (c TestChanges) Inspect(log string, exit int, files []string) Observation {
	return c.inspect(log, exit, files, "")
}

// InspectControl additionally ties exception tracebacks to the isolated
// checkout. Neither paths nor exception messages leave the recorder.
func (c TestChanges) InspectControl(log string, exit int, files []string, root string) Observation {
	return c.inspect(log, exit, files, root)
}

func (c TestChanges) inspect(log string, exit int, files []string, root string) Observation {
	o := c.inspectTests(log, exit, files, root)
	if c.Empty() {
		return o
	}
	// Unknown or unrelated runners cannot provide a matching receipt.
	// Do not attach a scope flag that the wire format cannot represent.
	switch o.Suite {
	case "go", "pytest", "unittest", "tap":
	default:
		return Observation{Exit: exit, Interrupted: o.Interrupted}
	}
	c.GoTests.Check(&o, log)
	if len(c.PythonTests) > 0 && o.Suite != "pytest" && o.Suite != "unittest" ||
		len(c.DenoTests) > 0 && o.Suite != "tap" {
		o.TestScope = scopeMissing
		if o.CaseSet == "" {
			o.TestScope = scopeUnnamed
		}
	}
	return o
}

func (c TestChanges) inspectTests(log string, exit int, files []string, root string) Observation {
	out := Observation{Exit: exit}
	text := strings.ReplaceAll(ansi.ReplaceAllString(log, ""), "\r", "")
	if exit != 0 && exit != 1 {
		return out
	}
	if before, lines, ok := strings.Cut(text, "TAP version 14\n"); ok && (before == "" || strings.HasSuffix(before, "\n")) {
		// Deno prints this specific footer even on a normal failed assertion.
		body := strings.TrimSuffix(strings.TrimSpace(lines), "\nerror: Test failed")
		if setupFailure.MatchString(before+body) || strings.Contains(body, "NotCapable:") {
			return out
		}
		return tap14(body, exit, files, c.DenoTests)
	}
	// pytest -rA emits arbitrary captured stdout for passing tests. Pytester
	// in particular includes intentionally broken inner sessions here. Keep
	// the outer failures, short summary and counts on either side intact.
	if passes := pytestPasses.FindStringIndex(text); passes != nil {
		summary := strings.LastIndex(text, " short test summary info ")
		if summary > passes[1] && strings.Contains(text[passes[1]:summary], " Captured stdout ") && pytest.MatchString(text[summary:]) {
			text = text[:passes[0]] + text[summary:]
		}
	}
	if setupFailure.MatchString(text) && (exit != 1 || !nestedSetupOnly(text)) {
		if exit == 1 && root != "" && len(c.PythonSources) > 0 {
			return c.unitExceptions(text, files, root)
		}
		return out
	}
	if result, ok := inspectPython(text, exit, files, c.PythonTests, 0); ok {
		return result
	}
	if ms := jsTests.FindAllStringSubmatch(text, -1); len(ms) > 0 {
		out.Suite = "js"
		return pythonOrJS(out, ms[len(ms)-1][1])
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
	if ms := goTests.FindAllStringSubmatch(text, -1); len(ms) > 0 && !goFail.MatchString(text) && goComplete.MatchString(text) {
		out.Suite = "go"
		out.Interrupted = goPanic.MatchString(text)
		names := make([]string, 0, len(ms))
		for _, m := range ms {
			names = append(names, caseID(m[2], m[1] == "SKIP"))
			if m[1] == "SKIP" {
				out.Skipped++
				continue
			}
			out.Total++
			if m[1] == "FAIL" {
				out.Failed++
			}
		}
		out.CaseSet = caseSet(names)
	}
	return out
}

// Deno's flat TAP stream has a trailing plan and no pass/fail counters.
// Reject interrupted, nested or mixed streams instead of guessing a count.
func tap14(body string, exit int, files []string, edits map[string][]string) Observation {
	scope := namedScope(files, "tap", edits)
	empty := Observation{Exit: exit}
	o := Observation{Exit: exit, Suite: "tap"}
	var ids []string
	var file string
	i := strings.LastIndexByte(body, '\n')
	if i < 0 {
		return empty
	}
	plan := tapPlan.FindStringSubmatch(body[i+1:])
	if plan == nil {
		return empty
	}
	for line := range strings.SplitSeq(body[:i], "\n") {
		if strings.HasPrefix(line, "# ./") {
			file = line[2:]
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "  ") && !tapResult.MatchString(strings.TrimSpace(line)) {
			continue
		}
		m := tapResult.FindStringSubmatch(line)
		if m == nil || number(m[2]) != len(ids)+1 {
			return empty
		}
		skip := m[4] != ""
		scope.record(file, m[3], skip, strings.EqualFold(m[1], "not ok"))
		ids = append(ids, caseID(file+"\x00"+m[3], skip))
		if skip {
			o.Skipped++
		} else {
			o.Total++
			if strings.EqualFold(m[1], "not ok") {
				o.Failed++
			}
		}
	}
	if len(ids) == 0 || number(plan[1]) != len(ids) {
		return empty
	}
	o.CaseSet = caseSet(ids)
	o.TestScope = scope.verdict(o)
	return o
}

func caseID(name string, skipped bool) string {
	if skipped {
		return "skip " + name
	}
	return "run " + name
}

// Preserve duplicates and skips, not parameter values or other test output.
// A concurrent runner can finish the tests in any order.
func caseSet(ids []string) string {
	slices.Sort(ids)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(ids, "\n"))))
}

func pythonOrJS(out Observation, summary string) Observation {
	for _, m := range pytestCount.FindAllStringSubmatch(summary, -1) {
		switch m[2] {
		case "passed":
			out.Total += number(m[1])
		case "skipped", "xfailed", "pending", "todo":
			out.Skipped += number(m[1])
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
	return o.Exit == 0 && o.ScopeError() == nil && len(o.RuntimeDelta) == 0 && !o.Interrupted && o.Suite != "" && o.Total > 0 && o.Failed == 0 && len(o.Args) > 0
}

func (o Observation) Summary() string {
	if err := o.ScopeError(); err != nil {
		return fmt.Sprintf("%s · exit %d · %s", o.Suite, o.Exit, err)
	}
	if o.Suite == "" && o.Interrupted {
		return fmt.Sprintf("exit %d · 测试输出过长，记录不完整。请缩短日志和异常栈，保留用例名、最终汇总及测试范围后重试", o.Exit)
	}
	if o.Suite == "" {
		return fmt.Sprintf("exit %d · 未识别完整测试摘要，请核对执行环境和输出格式", o.Exit)
	}
	return fmt.Sprintf("%s · exit %d · %d executed · %d failures · %d skipped or expected failures", o.Suite, o.Exit, o.Total, o.Failed, o.Skipped)
}

func Compare(candidate, control Observation) error {
	if err := candidate.ScopeError(); err != nil {
		return err
	}
	if !candidate.Green() {
		return errors.New("没有取得候选版本实际执行且通过的测试摘要")
	}
	if !slices.Equal(candidate.Args, control.Args) {
		return errors.New("对照命令或参数与候选不一致，不能证明回归有效")
	}
	if !slices.Equal(candidate.Environment, control.Environment) || candidate.RuntimeID != control.RuntimeID {
		return runtimeMismatch(candidate, control)
	}
	if len(control.RuntimeDelta) != 0 {
		return errors.New("环境差异明细和摘要不一致，请重新核对两次测试")
	}
	if control.Interrupted && candidate.Suite == "go" && control.Suite == "go" && control.Exit == 1 && control.Failed > 0 {
		return ErrInterrupted
	}
	if control.Suite == "" || control.Suite != candidate.Suite || control.Total != candidate.Total || control.Skipped != candidate.Skipped {
		return errors.New("对照测试未执行完整、环境异常或测试数量不一致，请核对原日志")
	}
	if control.Interrupted || candidate.CaseSet != control.CaseSet {
		return errors.New("对照未完整执行相同的测试用例，请核对用例名、跳过项和执行条件")
	}
	if err := control.ScopeError(); err != nil {
		return err
	}
	if candidate.TestScope != control.TestScope {
		return errors.New("两次测试核对的文件范围不一致，请在相同版本的执行节点重新测试")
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

var ErrInterrupted = errors.New("旧版触发 panic 中断了对照，请在回归测试中把意外 panic 记为该用例失败并保留诊断，确保其余用例继续。保留原有断言和测试范围")
