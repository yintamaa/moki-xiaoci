package regression

import (
	"io/fs"
	"path"
	"strings"
)

// TestChanges is local to one recording. The recorder sends only a
// test_scope verdict, not test names, module names or source text.
type TestChanges struct {
	GoTests     GoTests     `json:"go_tests,omitempty"`
	PythonTests PythonTests `json:"python_tests,omitempty"`
}

// TracksTestCases selects test paths whose declarations can be checked
// inside the recorder. Common Python support modules do not declare cases.
func TracksTestCases(file string) bool {
	switch path.Base(file) {
	case "conftest.py", "__init__.py":
		return false
	}
	return strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, ".py")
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
	if c.GoTests == nil {
		c.GoTests = make(GoTests)
	}
	return c.GoTests.Add(repo, file, before, after)
}
