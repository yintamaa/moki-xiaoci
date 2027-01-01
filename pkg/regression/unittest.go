package regression

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// TrackControlSources binds traceback evidence to files that changed between
// the two sealed revisions. Missing paths disable exception-based evidence.
func (c *TestChanges) TrackControlSources(modified []string) {
	c.PythonSources = nil
	if len(c.PythonTests) == 0 {
		return
	}
	for _, file := range modified {
		if strings.HasSuffix(file, ".py") {
			c.PythonSources = append(c.PythonSources, file)
		}
	}
}

const (
	unitSection     = "\n======================================================================\n"
	unitRule        = "\n----------------------------------------------------------------------\n"
	tracebackHeader = "Traceback (most recent call last):\n"
)

var (
	unitExceptionCase = regexp.MustCompile(`(?m)^(  )?((` + method + `)(?: \([^\n]*\))?) \.\.\. (ERROR|FAIL)[ \t]*$`)
	unitTraceFrame    = regexp.MustCompile(`(?m)^  File "([^"\n]+)", line [1-9][0-9]*, in ([^\n]+)\n`)
	explicitRaise     = regexp.MustCompile(`^ +raise ([\pL_][\pL\pN_]*)\(.*\)(?: from [\pL\pN_]+)?\n([\pL\pN_.]+)(?:: [^\n]*)?\n?$`)
	unitInfra         = regexp.MustCompile(`(?m)^(?:[\pL\pN_]+\.)*(?:OSError|IOError|PermissionError|FileNotFoundError|ModuleNotFoundError|SyntaxError|ImportError|TimeoutError|ConnectionError|OperationalError|MemoryError|RuntimeError)(?::|$)`)
)

// unittest reports errors for setup problems as well as exceptions raised
// by the implementation. Only consider the latter, with a full transcript
// from the old checkout and a matching traceback for every affected case.
func (c TestChanges) unitExceptions(text string, files []string, dir string) Observation {
	invalid := Observation{Exit: 1}
	if !filepath.IsAbs(dir) || len(c.PythonTests) == 0 || pytest.MatchString(text) || unitInfra.MatchString(text) || len(unittest.FindAllStringIndex(text, 2)) != 1 {
		return invalid
	}
	blocks := strings.Split(text, unitSection)
	cases := unitExceptionCase.FindAllStringSubmatch(blocks[0], -1)
	if len(cases) == 0 || len(blocks) != 1+len(cases) || setupFailure.MatchString(blocks[0]) {
		return invalid
	}
	// A subtest cannot belong to an already completed or skipped method.
	parents := make(map[string]bool)
	for _, parent := range unitCases.FindAllStringSubmatch(blocks[0], -1) {
		parents[parent[1]] = parent[2] == ""
	}
	// unittest prints all errors first, regardless of execution order.
	expected := make(map[string]string, len(cases))
	errorCount := 0
	for _, item := range cases {
		if item[1] != "" && !parents[item[3]] {
			return invalid
		}
		label := item[4] + ": " + item[2]
		if expected[label] != "" {
			return invalid
		}
		expected[label] = item[3]
		if item[4] == "ERROR" {
			errorCount++
		}
	}
	if errorCount == 0 {
		return invalid
	}
	for i, block := range blocks[1:] {
		label, detail, ok := strings.Cut(block, unitRule)
		test := expected[label]
		if !ok || test == "" || setupFailure.MatchString(detail) {
			return invalid
		}
		delete(expected, label)
		if i == len(cases)-1 {
			var summary string
			detail, summary, ok = strings.Cut(detail, unitRule)
			if !ok || !strings.HasPrefix(summary, "Ran ") {
				return invalid
			}
		}
		if !c.unitTrace(detail, test, dir, strings.HasPrefix(label, "FAIL: "), errorCount < len(cases)) {
			return invalid
		}
	}
	o, _ := inspectPython(text, 1, files, c.PythonTests, errorCount)
	if o.Suite != "unittest" || o.Failed != len(cases) || o.Total <= 0 || o.TestScope != scopeMatched || o.CaseSet == "" {
		return invalid
	}
	return o
}

func (c TestChanges) unitTrace(detail, test, dir string, assertion, mixed bool) bool {
	file, name := unitName(test)
	if _, ok := c.PythonTests[file]; !ok {
		file = "tests/" + file
	}
	if !slices.Contains(c.PythonTests[file], name) || !strings.HasPrefix(detail, tracebackHeader) {
		return false
	}
	// The last traceback in a chain must start inside the edited test.
	trace := detail[strings.LastIndex(detail, tracebackHeader)+len(tracebackHeader):]
	frames := unitTraceFrame.FindAllStringSubmatchIndex(trace, -1)
	if len(frames) == 0 || frames[0][0] != 0 {
		return false
	}
	first, last := frames[0], frames[len(frames)-1]
	methodName, _, _ := strings.Cut(test, " ")
	if trace[first[2]:first[3]] != filepath.Join(dir, file) || trace[first[4]:first[5]] != methodName {
		return false
	}
	if assertion {
		_, result, ok := strings.Cut(trace[last[1]:], "\n")
		return ok && strings.HasPrefix(result, "AssertionError: ")
	}
	line := explicitRaise.FindStringSubmatch(trace[last[1]:])
	if line == nil || len(frames) < 2 {
		return false
	}
	// A data conversion error raised downstream is supporting evidence only:
	// require both a direct call into changed code and a separate assertion.
	if mixed && line[1] == "ValueError" && line[2] == "ValueError" {
		caller := frames[1]
		return c.modifiedSource(dir, trace[caller[2]:caller[3]]) != ""
	}
	// Without an assertion, require the modified file itself to raise its
	// own project's qualified exception. An arbitrary runtime error is not proof.
	file = c.modifiedSource(dir, trace[last[2]:last[3]])
	module, _, _ := strings.Cut(line[2], ".")
	return strings.HasSuffix(line[2], "."+line[1]) && strings.HasPrefix(strings.TrimPrefix(file, "src/"), module+"/")
}

func (c TestChanges) modifiedSource(dir, file string) string {
	src, err := filepath.Rel(dir, file)
	if err != nil || !filepath.IsLocal(src) || filepath.Join(dir, src) != file || !slices.Contains(c.PythonSources, filepath.ToSlash(src)) {
		return ""
	}
	return filepath.ToSlash(src)
}
