package regression

import (
	"encoding/json"
	"strings"
	"testing"
)

func scoped(log string, exit int, files ...string) Observation {
	o := InspectTests(log, exit, files)
	o.Args = []string{"tester", "--verbose"}
	return o
}

func TestChangedTestFileMustActuallyRun(t *testing.T) {
	for _, tc := range []struct{ name, log, file string }{
		{"pytest", "tests/test_existing.py::test_ok PASSED\n1 passed in 0.1s", "tests/test_fix.py"},
		{"skipped", "tests/test_existing.py::test_ok PASSED\ntests/test_fix.py::test_fix SKIPPED\n1 passed, 1 skipped in 0.1s", "tests/test_fix.py"},
		{"xfail", "tests/test_existing.py::test_ok PASSED\ntests/test_fix.py::test_fix XFAIL\n1 passed, 1 xfailed in 0.1s", "tests/test_fix.py"},
		{"same name in sibling package", "sibling/test_fix.py::test_fix PASSED\n1 passed in 0.1s", "tests/test_fix.py"},
		{"parameter is not a path", "./test_old.py::test_fn[tests/test_fix.py] PASSED\n1 passed in 0.1s", "tests/test_fix.py"},
		{"unittest", "test_old (foo.tests.Example.test_old) ... ok\nRan 1 test in 0.2s\nOK", "tests/bar/tests.py"},
		{"deno", "TAP version 14\n# ./old_test.ts\nok 1 - fix_test.ts\n# ./fix_test.ts\nok 2 - ignored # SKIP\n1..2", "fix_test.ts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if legacy := scoped(tc.log, 0); !legacy.Green() || legacy.CaseSet == "" {
				t.Fatal(legacy)
			}
			o := scoped(tc.log, 0, tc.file)
			if o.Green() || o.TestScope != scopeMissing || !strings.Contains(o.Summary(), "没有执行") {
				t.Fatal(o, o.Summary())
			}
			if Compare(o, o) == nil {
				t.Fatal("missed test was treated as evidence")
			}
		})
	}
}

func TestOnlyChangedFilesCanExplainTheRegression(t *testing.T) {
	for _, tc := range []struct{ name, file, green, unrelated, matched string }{
		{"pytest", "tests/test_fix.py",
			"tests/test_old.py::test_a PASSED\ntests/test_fix.py::test_b PASSED\n2 passed in 0.1s",
			"tests/test_old.py::test_a FAILED\ntests/test_fix.py::test_b PASSED\n1 failed, 1 passed in 0.1s",
			"tests/test_old.py::test_a FAILED\ntests/test_fix.py::test_b FAILED\n2 failed in 0.1s"},
		{"Deno", "src/fix_test.ts",
			"TAP version 14\n# ./src/old_test.ts\nok 1 - old\n# ./src/fix_test.ts\nok 2 - new\n1..2",
			"TAP version 14\n# ./src/old_test.ts\nnot ok 1 - old\n# ./src/fix_test.ts\nok 2 - new\n1..2",
			"TAP version 14\n# ./src/old_test.ts\nok 1 - old\n# ./src/fix_test.ts\nnot ok 2 - new\n1..2"},
		{"Django subTest", "tests/tools/tests.py",
			"test_old (other.tests.A.test_old) ... ok\ntest_fix (tools.tests.B.test_fix) ... ok\nRan 2 tests in 0.1s\nOK",
			"test_old (other.tests.A.test_old) ... FAIL\ntest_fix (tools.tests.B.test_fix) ... ok\nRan 2 tests in 0.1s\nFAILED (failures=1)",
			"test_old (other.tests.A.test_old) ... ok\ntest_fix (tools.tests.B.test_fix) ... \n  test_fix (tools.tests.B.test_fix) (v=5) ... FAIL\nRan 2 tests in 0.1s\nFAILED (failures=1)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok := scoped(tc.green, 0, tc.file)
			unrelated := scoped(tc.unrelated, 1, tc.file)
			failed := scoped(tc.matched, 1, tc.file)
			if !ok.Green() || ok.TestScope != scopeMatched || failed.TestScope != scopeMatched || Compare(ok, failed) != nil {
				t.Fatal(ok, failed, Compare(ok, failed))
			}
			if err := Compare(ok, unrelated); err == nil || unrelated.TestScope != scopeUnrelated || !strings.Contains(err.Error(), "其他文件") {
				t.Fatal(unrelated, err)
			}
			legacy := scoped(tc.matched, 1)
			if Compare(ok, legacy) == nil || Compare(scoped(tc.green, 0), failed) == nil {
				t.Fatal("mixed worker evidence")
			}
			for _, o := range []Observation{ok, unrelated, failed} {
				data, err := json.Marshal(o)
				if err != nil || strings.Contains(string(data), tc.file) {
					t.Fatal("unexpected evidence", string(data), err)
				}
				if checked, err := ReadObservation(data); err != nil || checked.TestScope != o.TestScope {
					t.Fatal(checked, err)
				}
			}
		})
	}
}

func TestScopeHelpersNamedAndQuiet(t *testing.T) {
	log := "testing\\python\\fixtures.py::test_b PASSED\n1 passed in 0.1s"
	if o := scoped(log, 0, "testing/python/fixtures.py", "testing/conftest.py", "testing/helper.py"); !o.Green() || o.TestScope != scopeMatched {
		t.Fatal(o)
	}
	if o := scoped(log, 0, "testing/python/fixtures.py", "tests/test_missing.py"); o.Green() {
		t.Fatal(o)
	}
	for _, files := range [][]string{nil, {"tests/conftest.py", "tests/__init__.py", "testing/support.py"}, {"other_test.ts"}} {
		if o := scoped("3 passed in 0.2s", 0, files...); !o.Green() || o.TestScope != "" {
			t.Fatal(o)
		}
	}
	if o := scoped("3 passed in 0.2s", 0, "tests/test_missing.py"); o.Green() || o.TestScope != scopeUnnamed {
		t.Fatal(o)
	}
	for _, bad := range []string{"null", "false", `"verified"`, `"matched"`, `"unrelated"`, `"missing"`} {
		if _, err := ReadObservation([]byte(`{"args":["t"],"suite":"pytest","total":3,"failed":0,"exit":0,"test_scope":` + bad + `}`)); err == nil {
			t.Fatal(bad)
		}
	}
}
