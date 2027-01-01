package regression

import (
	"regexp"
	"strings"
)

var (
	pytest      = regexp.MustCompile(`(?m)^=*[ \t]*((?:[0-9]+ (?:failed|passed|skipped|deselected|warnings?|errors?|xfailed|xpassed)(?:, )?)+) in [0-9.]+s(?: \([0-9:]+\))?[ \t]*=*[ \t]*$`)
	unittest    = regexp.MustCompile(`(?m)^Ran ([0-9]+) tests? in [0-9.]+s\s+(OK|FAILED)(?: \(([^)\n]+)\))?\s*$`)
	pythonCount = regexp.MustCompile(`([a-zA-Z ]+)=([0-9]+)`)
	pytestCases = regexp.MustCompile(`(?m)^([^ \t\n]+\.py::[^\n]+?) (PASSED|FAILED|XFAIL|SKIPPED)(?: \([^\n]*\))?[ \t]*(?:\[[ \t]*[0-9]+%\])?[ \t]*$`)
	// Django can print the last migration before the first method, and
	// unittest can put the method's short description on a separate line.
	method      = `(?:test[\pL\pN_]*|runTest) \([^()\n]+\)`
	unitCases   = regexp.MustCompile(`(?m)(?:^|\.\.\.)(` + method + `)(?:\n[^\n]*)? \.\.\.[ \t]*(ok|FAIL|expected failure|skipped[^\n]*)?[ \t]*$`)
	subFailures = regexp.MustCompile(`(?m)^  ` + method + `(?:\n[^\n]*)? [^\n]+ \.\.\. FAIL[ \t]*$`)
)

// A framework's own tests can print the output of another runner.
// Only the final summary describes the command we started.
func inspectPython(text string, exit int) (Observation, bool) {
	py := pytest.FindAllStringIndex(text, -1)
	unit := unittest.FindAllStringIndex(text, -1)
	if len(py) == 0 && len(unit) == 0 {
		return Observation{}, false
	}
	invalid := Observation{Exit: exit}
	out := invalid
	var cases [][]string
	failed := 0
	if len(unit) > 0 && (len(py) == 0 || unit[len(unit)-1][0] > py[len(py)-1][0]) {
		pos := unit[len(unit)-1]
		m := unittest.FindStringSubmatch(text[pos[0]:pos[1]])
		out.Suite, out.Total = "unittest", number(m[1])
		for _, p := range pythonCount.FindAllStringSubmatch(m[3], -1) {
			switch strings.TrimSpace(p[1]) {
			case "failures":
				out.Failed += number(p[2])
			case "skipped", "expected failures":
				out.Skipped += number(p[2])
				out.Total -= number(p[2])
			default:
				return invalid, true
			}
		}
		if (m[2] == "OK") != (out.Failed == 0) {
			return invalid, true
		}
		body, _, _ := strings.Cut(text[:pos[0]], "\n======================================================================")
		cases = unitCases.FindAllStringSubmatch(body, -1)
		// subTest failures count separately but their parent runs once.
		failed = len(subFailures.FindAllStringIndex(body, -1))
	} else {
		pos := py[len(py)-1]
		out.Suite = "pytest"
		out = pythonOrJS(out, pytest.FindStringSubmatch(text[pos[0]:pos[1]])[1])
		body, _, _ := strings.Cut(text[:pos[0]], " FAILURES ===")
		cases = pytestCases.FindAllStringSubmatch(body, -1)
	}
	// Quiet runs report totals only. Never downgrade a partial or
	// contradictory verbose transcript to a quiet run.
	if len(cases) == 0 && failed == 0 {
		return out, true
	}
	skipped := 0
	names := make([]string, 0, len(cases))
	for _, c := range cases {
		status := c[2]
		skip := status == "SKIPPED" || status == "XFAIL" || strings.HasPrefix(status, "skipped") || status == "expected failure"
		if skip {
			skipped++
		}
		if status == "FAIL" || status == "FAILED" {
			failed++
		}
		names = append(names, caseID(c[1], skip))
	}
	if len(cases) != out.Total+out.Skipped || skipped != out.Skipped || failed != out.Failed {
		return invalid, true
	}
	out.CaseSet = caseSet(names)
	return out, true
}
