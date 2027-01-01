package regression

import (
	"io/fs"
	"path"
	"slices"
	"strings"
)

// TestChanges is local to one recording. The recorder sends only a
// test_scope verdict, not test names, module names or source text.
type TestChanges struct {
	GoTests       GoTests             `json:"go_tests,omitempty"`
	PythonTests   PythonTests         `json:"python_tests,omitempty"`
	DenoTests     map[string][]string `json:"deno_tests,omitempty"`
	PythonSources []string            `json:"python_sources,omitempty"` // Control only, never on the Hub receipt.
}

// Empty reports whether this request needs no case-level checks.
func (c TestChanges) Empty() bool {
	return len(c.GoTests) == 0 && len(c.PythonTests) == 0 && len(c.DenoTests) == 0
}

// TracksTestCases selects test paths whose declarations can be checked
// inside the recorder. Common Python support modules do not declare cases.
func TracksTestCases(file string) bool {
	switch path.Base(file) {
	case "conftest.py", "__init__.py":
		return false
	}
	return strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, ".py") || denoPath(file)
}

// Add records only the names of changed tests in the two sealed versions.
// For Go, repo must be rooted at the candidate so it can resolve go.mod.
func (c *TestChanges) Add(repo fs.FS, file, before, after string) error {
	if !TracksTestCases(file) {
		return nil
	}
	if strings.HasSuffix(file, ".py") {
		if c.PythonTests == nil {
			c.PythonTests = make(PythonTests)
		}
		c.PythonTests.Add(file, before, after)
		return nil
	}
	if denoPath(file) {
		names := appendChanges(c.DenoTests[file], denoDefinitions(before), denoDefinitions(after))
		if len(names) > 0 {
			if c.DenoTests == nil {
				c.DenoTests = make(map[string][]string)
			}
			c.DenoTests[file] = names
		}
		return nil
	}
	if c.GoTests == nil {
		c.GoTests = make(GoTests)
	}
	return c.GoTests.Add(repo, file, before, after)
}

func appendChanges(names []string, before, after map[string]string) []string {
	// An undecodable earlier file does not mean zero old cases.
	if before == nil || after == nil {
		return names
	}
	for name, body := range after {
		if body != "" && before[name] != body {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
