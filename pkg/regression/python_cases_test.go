package regression

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestPythonDefinitionsIgnoreFixtureSource(t *testing.T) {
	const before = "def test_same():\n    assert True\n\nclass TestGroup:\n    def test_change(self):\n        assert False\n"
	const after = `def test_same():
    assert True

# """ not a string.
class TestGroup:
    def test_change(self):
        assert True

    def test_context(self):
        code = r"""
def test_inner():
    assert False
"""
        def test_helper():
            return code
        assert test_helper()

class Other:
    def test_non_test(self):
        pass

class Labels(SimpleTestCase):
    async def test_tag(self):
        assert '"escaped' and '''example
def test_nonexistent():
    pass
'''

def helper():
    def test_nested():
        pass

async def test_top():
    pass
`
	files := make(PythonTests)
	files.Add("suite.py", before, after)
	want := []string{"Labels.test_tag", "TestGroup.test_change", "TestGroup.test_context", "test_top"}
	if !slices.Equal(files["suite.py"], want) {
		t.Fatal(files)
	}
	files.Add("support.py", "", "def make_test(): pass")
	files.Add("not.py.txt", "", after)
	if len(files) != 1 {
		t.Fatal(files)
	}
}

func TestNamedPythonGuardsAgainstWrongMethods(t *testing.T) {
	files := []string{"tests/test_trim.py"}
	c := TestChanges{PythonTests: PythonTests{files[0]: {"TestSpace.test_left", "TestSpace.test_right"}}}
	for _, suite := range []string{"pytest", "unittest"} {
		t.Run(suite, func(t *testing.T) {
			logs := func(failures bool) string {
				if suite == "pytest" {
					result, summary := "PASSED", "3 passed"
					if failures {
						result, summary = "FAILED", "1 failed, 2 passed"
					}
					return "tests/test_trim.py::TestSpace::test_sibling PASSED\n" +
						"tests/test_trim.py::TestSpace::test_left[value::one] " + result + "\n" +
						"tests/test_trim.py::TestSpace::test_right PASSED\n" + summary + " in 0.03s\n"
				}
				result, summary := "ok", "OK"
				if failures {
					result, summary = "FAIL", "FAILED (failures=1)"
				}
				return "test_sibling (test_trim.TestSpace.test_sibling) ... ok\n" +
					"test_left (test_trim.TestSpace.test_left) ... " + result + "\n" +
					"test_right (test_trim.TestSpace.test_right) ... ok\nRan 3 tests in 0.03s\n" + summary + "\n"
			}
			run := func(log string, rc int) Observation {
				o := c.Inspect(log, rc, files)
				o.Args = []string{suite, "-v"}
				data, err := json.Marshal(o)
				if err != nil || strings.Contains(string(data), "test_left") || strings.Contains(string(data), "TestSpace") {
					t.Fatal("method name in wire record")
				}
				got, err := ReadObservation(data)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			a, b := run(logs(false), 0), run(logs(true), 1)
			if a.TestScope != scopeMatched || b.TestScope != scopeMatched || Compare(a, b) != nil {
				t.Fatal(a, b)
			}
			for _, change := range [][2]string{{"test_left", "test_other"}, {"TestSpace", "TestOther"}} {
				if x := run(strings.ReplaceAll(logs(false), change[0], change[1]), 0); x.TestScope != scopeMissing || x.Green() {
					t.Error("accepted another method", x)
				}
			}
			wrong := strings.NewReplacer("test_sibling", "test_left", "test_left", "test_sibling").Replace(logs(true))
			if x := run(wrong, 1); x.TestScope != scopeUnrelated || Compare(a, x) == nil {
				t.Error("sibling counted", x)
			}
			if c.Inspect("2 passed in 0.1s", 0, files).TestScope != scopeUnnamed {
				t.Error("lost method list")
			}
		})
	}
}

func TestPythonMethodsSkipAndSubTest(t *testing.T) {
	const file = "tests/demo/test_api.py"
	c := TestChanges{PythonTests: PythonTests{file: {"TestAPI.test_input"}}}
	skipped := "test_input (demo.test_api.TestAPI.test_input) ... skipped 'platform'\ntest_other (demo.test_api.TestAPI.test_other) ... ok\nRan 2 tests in 0.12s\nOK (skipped=1)\n"
	if x := c.Inspect(skipped, 0, []string{file}); x.TestScope != scopeMissing || x.Total != 1 {
		t.Fatal(x)
	}
	failed := "test_input (demo.test_api.TestAPI.test_input) ... \n  test_input (demo.test_api.TestAPI.test_input) (a=2) ... FAIL\nRan 1 test in 0.01s\nFAILED (failures=1)\n"
	if x := c.Inspect(failed, 1, []string{file}); x.TestScope != scopeMatched || x.Failed != 1 {
		t.Fatal(x)
	}
	helper := "tests/demo/test_api.py::TestAPI::test_input PASSED\ntests/helpers.py::test_example FAILED\n1 failed, 1 passed in 0.2s"
	if x := c.Inspect(helper, 1, []string{file, "tests/helpers.py"}); x.TestScope != scopeUnrelated {
		t.Fatal(x)
	}
}

func TestChangesRequireACompatibleRunner(t *testing.T) {
	const module = "cases/test_example.py"
	var changes TestChanges
	if err := changes.Add(nil, module, "def test_foo(\n):\n    return 0\n", "def test_foo(\n):\n    return 1\n"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(changes.PythonTests[module], []string{"test_foo"}) {
		t.Fatal(changes.PythonTests)
	}
	for _, file := range []string{"tests/__init__.py", "conftest.py", "readme.md", "source.go"} {
		if TracksTestCases(file) {
			t.Error(file)
		}
	}
	if !TracksTestCases("api_test.go") || !TracksTestCases(module) {
		t.Fatal("missing supported files")
	}
	for _, log := range []string{"running 1 test\ntest result: ok. 1 passed; 0 failed; 0 ignored;", "1 passed in 0.1s", "test_unrelated.py::test_foo PASSED\n1 passed in 0.1s"} {
		o := changes.Inspect(log, 0, nil)
		o.Args = []string{"local"}
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ReadObservation(b); err != nil || o.Green() {
			t.Error(o, err)
		}
	}
}

func TestPythonChangesIncludeDecorators(t *testing.T) {
	const source = `import pytest

@pytest.mark.parametrize("value", ["A"])
def test_top(value):
    assert value

class TestGroup:
    @pytest.mark.asyncio
    @pytest.mark.parametrize(
        "value",
        ["A"],
    )
    async def test_text(self,value):
        assert value
    def test_sibling(self):
        pass
`
	files := make(PythonTests)
	files.Add("sample.py", source, strings.ReplaceAll(source, `["A"]`, `["A", "B"]`)+`
@pytest.fixture(scope="module")
def test_helper():
    pass
`)
	if want := []string{"TestGroup.test_text", "test_top"}; !slices.Equal(files["sample.py"], want) {
		t.Fatal(files)
	}
}
