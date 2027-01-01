package regression

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestControlRequiresExceptionFromEditedTestAndSource(t *testing.T) {
	dir := t.TempDir()
	const file = "tests/data/test_reader.py"
	const source = "data/reader.py"
	const id = "test_text (data.test_reader.Reader.test_text)"
	const want = id + " (line=2)"
	const end = "\nRan 1 test in 0.1s\n"
	c := TestChanges{}
	if err := c.Add(nil, file, "", "class Reader(unittest.TestCase):\n    def test_text(self):\n        check()\n"); err != nil {
		t.Fatal(err)
	}
	c.TrackControlSources([]string{source, "docs/readme.txt"})
	files := []string{file}
	green := c.Inspect(id+" ... ok"+end+"OK", 0, files)
	green.Args = []string{"python", "-m", "unittest", "-v"}
	if !green.Green() || green.TestScope != scopeMatched || len(c.PythonTests[file]) != 1 {
		t.Fatal(green, c)
	}
	trace := tracebackHeader + `  File "` + filepath.Join(dir, file) + `", line 7, in test_text
    read(text)
  File "` + filepath.Join(dir, source) + `", line 10, in read
    raise InputError() from exc
data.errors.InputError
`
	log := id + " ... \n  " + want + " ... ERROR\n" + unitSection +
		"ERROR: " + want + unitRule + trace + unitRule + strings.TrimPrefix(end, "\n") + "FAILED (errors=1)"
	match := func(changes TestChanges, text, root string) bool {
		t.Helper()
		o := changes.InspectControl(text, 1, files, root)
		o.Args = green.Args
		return Compare(green, o) == nil
	}
	if !match(c, log, dir) || !match(c, strings.ReplaceAll(log, "\n", "\r\n"), dir) {
		t.Fatal("confirmed implementation error rejected")
	}
	if match(c, log, filepath.Dir(dir)) || match(c, log, "") || c.Inspect(log, 1, files).Suite != "" || c.InspectControl(log, 0, files, dir).Suite != "" {
		t.Fatal("exception counted outside the isolated control")
	}
	b, err := json.Marshal(c.InspectControl(log, 1, files, dir))
	if err != nil || strings.Contains(string(b), "InputError") || strings.Contains(string(b), "reader") {
		t.Fatal("receipt contained traceback data", err)
	}
	for _, change := range [][2]string{
		{" ... \n", " ... ok\n"}, {"(line=2)", "(line=3)"}, {"ERROR: " + want, "ERROR: setUpClass"},
		{"in test_text\n", "in setUp\n"}, {"test_reader.py", "test_reader_copy.py"},
		{filepath.Join(dir, source), filepath.Join(dir, "data/other.py")}, {"raise InputError", "raise ValueError"},
		{"data.errors.InputError", "plugin.errors.InputError"}, {"data.errors.InputError", "ValueError: broken"},
		{"errors=1", "errors=2"}, {"errors=1", "errors=1, interrupted"}, {"errors=1", "errors=1, errors=1"},
		{"errors=1", "failures=1"}, {"FAILED (errors=1)", "OK"}, {"Ran 1", "Ran 2"},
	} {
		bad := strings.Replace(log, change[0], change[1], 1)
		if bad == log || match(c, bad, dir) {
			t.Errorf("did not reject %q", change)
		}
	}
	for _, cause := range []string{"ModuleNotFoundError: dependency", "SyntaxError: invalid", "PermissionError", "OSError: disk", "db.OperationalError: offline", "ERROR: setUpClass", "ERROR at teardown of x"} {
		if match(c, strings.Replace(log, trace, tracebackHeader+cause+"\n\n"+trace, 1), dir) {
			t.Error(cause)
		}
	}
	c.TrackControlSources(nil)
	if match(c, log, dir) {
		t.Fatal("missing sealed source paths")
	}
}

func TestControlValueErrorNeedsSeparateChangedAssertion(t *testing.T) {
	dir := t.TempDir()
	const file = "tests/test_values.py"
	const source = "values/view.py"
	files := []string{file}
	c := TestChanges{PythonTests: PythonTests{file: {"Suite.test_input", "Suite.test_literal"}}}
	c.TrackControlSources([]string{source})
	const first = "test_input (test_values.Suite.test_input)"
	const second = "test_literal (test_values.Suite.test_literal)"
	frame := func(file, method string) string {
		return `  File "` + filepath.Join(dir, file) + `", line 3, in ` + method + "\n"
	}
	raised := "ERROR: " + first + unitRule + tracebackHeader + frame(file, "test_input") + "    render(item)\n" +
		frame(source, "render") + "    format(item)\n" + frame("lib/format.py", "format") + "    raise ValueError(key)\nValueError: missing field\n"
	fail := "FAIL: " + second + unitRule + tracebackHeader + frame(file, "test_literal") + "    self.assertFalse(ok)\nAssertionError: unexpected field\n"
	// The assertion ran first, but its stack is printed after the exception.
	log := second + " ... FAIL\n" + first + " ... ERROR\n" + unitSection + raised + unitSection + fail +
		unitRule + "Ran 2 tests in 0.1s\nFAILED (failures=1, errors=1)"
	green := c.Inspect(first+" ... ok\n"+second+" ... ok\nRan 2 tests in 0.1s\nOK", 0, files)
	red := c.InspectControl(log, 1, files, dir)
	green.Args = []string{"unittest", "-v"}
	red.Args = green.Args
	if red.Failed != 2 || Compare(green, red) != nil {
		t.Fatal(green, red)
	}
	onlyInput := TestChanges{PythonTests: PythonTests{file: {"Suite.test_input"}}}
	onlyInput.TrackControlSources([]string{source})
	withoutAssertion := first + " ... ERROR\n" + unitSection + raised + unitRule + "Ran 1 test in 0.1s\nFAILED (errors=1)"
	if onlyInput.InspectControl(withoutAssertion, 1, files, dir).Suite != "" || onlyInput.InspectControl(log, 1, files, dir).Suite != "" {
		t.Fatal("downstream ValueError alone or with an unrelated assertion")
	}
	for _, bad := range []string{
		strings.ReplaceAll(log, "ValueError", "TypeError"),
		strings.Replace(log, "view.py", "not_changed.py", 1),
		strings.Replace(log, "AssertionError", "KeyError", 1),
		strings.Replace(log, "in test_literal", "in tearDown", 1),
		strings.Replace(log, "in test_input", "in helper", 1),
	} {
		if o := c.InspectControl(bad, 1, files, dir); o.Suite != "" {
			t.Error("unsupported failure counted", o)
		}
	}
}
