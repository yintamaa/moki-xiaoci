package regression

import (
	"regexp"
	"strings"
)

var (
	pytest      = regexp.MustCompile(`(?m)^=*[ \t]*((?:[0-9]+ (?:failed|passed|skipped|deselected|warnings?|errors?|xfailed|xpassed)(?:, )?)+) in [0-9.]+s(?: \([0-9:]+\))?[ \t]*=*[ \t]*$`)
	unittest    = regexp.MustCompile(`(?m)^Ran ([0-9]+) tests? in [0-9.]+s\s+(OK|FAILED)(?: \(([^)\n]+)\))?\s*$`)
	pytestCases = regexp.MustCompile(`(?m)^([^ \t\n]+\.py::[^\n]+?) (PASSED|FAILED|XFAIL|SKIPPED)(?: \([^\n]*\))?[ \t]*(?:\[[ \t]*[0-9]+%\])?[ \t]*$`)
	// Django can print the last migration before the first method, and
	// unittest can put the method's short description on a separate line.
	method      = `(?:test[\pL\pN_]*|runTest) \([^()\n]+\)`
	unitCases   = regexp.MustCompile(`(?m)(?:^|\.\.\.)(` + method + `)(?:\n[^\n]*)? \.\.\.[ \t]*(ok|FAIL|ERROR|expected failure|skipped[^\n]*)?[ \t]*$`)
	subFailures = regexp.MustCompile(`(?m)^  ` + method + `(?:\n[^\n]*)? [^\n]+ \.\.\. (?:FAIL|ERROR)[ \t]*$`)
	pyFailures  = regexp.MustCompile(`(?m)^={3,} FAILURES ={3,}[ \t]*$`)
	pyCapture   = regexp.MustCompile(`(?m)^-{3,} Captured stdout call -{3,}\n={3,} test session starts ={3,}[ \t]*$`)
	pyAssertion = regexp.MustCompile(`(?m)^E +AssertionError\b`)
	pySetupLine = regexp.MustCompile(`(?m)^ERROR at (?:setup|teardown) of `)
)

// A pytester assertion can include a whole failing session in captured
// stdout. Ignore only that inner session's setup/teardown labels. Imports,
// missing programs, incomplete captures and outer errors still stop the run.
func nestedSetupOnly(text string) bool {
	failures := pyFailures.FindStringIndex(text)
	if failures == nil || !pytestCases.MatchString(text[:failures[0]]) || setupFailure.MatchString(text[:failures[0]]) {
		return false
	}
	body := text[failures[1]:]
	var seen bool
	for {
		header := pyCapture.FindStringIndex(body)
		if header == nil {
			break
		}
		outer := body[:header[0]]
		body = body[header[1]:]
		inner := pytest.FindStringIndex(body)
		if !pyAssertion.MatchString(outer) || setupFailure.MatchString(outer) || inner == nil ||
			setupFailure.MatchString(pySetupLine.ReplaceAllString(body[:inner[0]], "")) {
			return false
		}
		body = body[inner[1]:]
		seen = true
	}
	return seen && !setupFailure.MatchString(body) && pytest.MatchString(body)
}

// A framework's own tests can print the output of another runner.
// Only the final summary describes the command we started.
func inspectPython(text string, exit int, files []string, edits PythonTests, verifiedErrors int) (Observation, bool) {
	py := pytest.FindAllStringIndex(text, -1)
	unit := unittest.FindAllStringIndex(text, -1)
	if len(py) == 0 && len(unit) == 0 {
		return Observation{}, false
	}
	invalid := Observation{Exit: exit}
	out := invalid
	var cases [][]string
	var scope fileScope
	failed := 0
	if len(unit) > 0 && (len(py) == 0 || unit[len(unit)-1][0] > py[len(py)-1][0]) {
		pos := unit[len(unit)-1]
		m := unittest.FindStringSubmatch(text[pos[0]:pos[1]])
		out.Suite, out.Total = "unittest", number(m[1])
		if !unitCounts(&out, m[3], verifiedErrors) || (m[2] == "OK") != (out.Failed == 0) {
			return invalid, true
		}
		body, _, _ := strings.Cut(text[:pos[0]], unitSection)
		cases = unitCases.FindAllStringSubmatch(body, -1)
		// subTest failures count separately but their parent runs once.
		scope = namedScope(files, out.Suite, edits)
		for _, sub := range subFailures.FindAllString(body, -1) {
			if strings.HasSuffix(strings.TrimSpace(sub), " ERROR") && verifiedErrors == 0 {
				return invalid, true
			}
			failed++
			scope.unit(strings.TrimSpace(sub), false, true)
		}
	} else {
		pos := py[len(py)-1]
		out.Suite = "pytest"
		scope = namedScope(files, out.Suite, edits)
		out = pythonOrJS(out, pytest.FindStringSubmatch(text[pos[0]:pos[1]])[1])
		body := text[:pos[0]]
		if section := pyFailures.FindStringIndex(body); section != nil {
			body = body[:section[0]]
		}
		cases = pytestCases.FindAllStringSubmatch(body, -1)
	}
	// Quiet runs report totals only. Never downgrade a partial or
	// contradictory verbose transcript to a quiet run.
	if len(cases) == 0 && failed == 0 {
		out.TestScope = scope.verdict(out)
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
		if status == "ERROR" && verifiedErrors == 0 {
			return invalid, true
		}
		isFailure := status == "FAIL" || status == "FAILED" || status == "ERROR"
		if out.Suite == "unittest" {
			scope.unit(c[1], skip, isFailure)
		} else {
			file, node, _ := strings.Cut(c[1], "::")
			node, _, _ = strings.Cut(node, "[")
			scope.record(file, strings.ReplaceAll(node, "::", "."), skip, isFailure)
		}
		if isFailure {
			failed++
		}
		names = append(names, caseID(c[1], skip))
	}
	if len(cases) != out.Total+out.Skipped || skipped != out.Skipped || failed != out.Failed {
		return invalid, true
	}
	out.CaseSet = caseSet(names)
	out.TestScope = scope.verdict(out)
	return out, true
}

// Do not accept a partial match of a summary with contradictory totals or
// an unrecognized result category. Subtest failures can outnumber methods.
func unitCounts(o *Observation, summary string, verifiedErrors int) bool {
	seen := map[string]bool{}
	if summary != "" {
		for field := range strings.SplitSeq(summary, ",") {
			key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
			n := number(value)
			if !ok || n == 0 || seen[key] {
				return false
			}
			seen[key] = true
			switch key {
			case "errors":
				if n != verifiedErrors {
					return false
				}
				o.Failed += n
			case "failures":
				o.Failed += n
			case "skipped", "expected failures":
				o.Skipped += n
				o.Total -= n
			default:
				return false
			}
		}
	}
	return o.Total >= 0 && seen["errors"] == (verifiedErrors > 0)
}
