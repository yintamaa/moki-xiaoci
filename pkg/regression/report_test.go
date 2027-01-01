package regression

import (
	"errors"
	"strings"
	"testing"
)

func observed(log string, exit int) Observation {
	o := Inspect(log, exit)
	o.Args = []string{"tester", "case.py"}
	return o
}

func TestNestedSuiteOutputIsNotTheFinalResult(t *testing.T) {
	// A pytester test runs its own tiny suite and compares the outcome.
	// Captured stdout includes the inner summary before the runner's one.
	good := observed("250 passed, 3 xfailed, 2 warnings in 8.9s", 0)
	bad := observed("======= 1 skipped, 2 errors in 0.2s =======\n=== 3 errors in 0.3s ===\n2 failed, 248 passed, 3 xfailed, 2 warnings in 9.3s", 1)
	if err := Compare(good, bad); err != nil {
		t.Fatal(err, good, bad)
	}
	verbose := "=== PASSES ===\n--- Captured stdout call ---\nERROR at setup of inner\nno tests ran in 0.1s\n=== short test summary info ===\nPASSED test_fixture\n250 passed, 3 xfailed, 2 warnings in 9.8s\n"
	if o := observed(verbose, 0); !o.Green() || o.Total != 250 {
		t.Fatal("counted output captured by a passing test", o)
	}
	for _, v := range []string{"ERROR: before\n" + verbose, verbose + "ERROR: after\n", "ImportError: bad\n" + verbose} {
		if observed(v, 0).Green() {
			t.Fatal("lost outer error")
		}
	}
	for _, log := range []string{
		"1 passed in 0.1s\n1 failed in 0.1s",
		"1 passed in 0.1s\n1 error in 0.2s",
		"Ran 2 tests in 0.4s\nOK\nRan 0 tests in 0.5s\nOK",
		"1 passed in 0.2s extra incomplete output",
	} {
		if o := observed(log, 0); o.Green() {
			t.Errorf("accepted a non-final result: %s", log)
		}
	}
}

func TestCompareRequiresExecutableControls(t *testing.T) {
	for _, tc := range []struct{ green, red string }{
		{"\x1b[32m31 passed in 0.07s\x1b[0m", "2 failed, 29 passed in 0.11s"},
		{"================= 8 passed, 3 skipped in 0.04s ===========", "= 2 failed, 6 passed, 3 skipped in 0.02s ="},
		{"Ran 42 tests in 0.04s\n\nOK\nother", "Ran 42 tests in 0.009s\n\nFAILED (failures=12)\nDestroying db"},
		{"Ran 3 tests in 0.01s\nOK (skipped=1)", "Ran 3 tests in 0.02s\nFAILED (failures=1, skipped=1)"},
		{"--- PASS: TestBoundary (0.01s)\nPASS\nok pkg", "--- FAIL: TestBoundary (0.00s)\nFAIL\nFAIL pkg"},
		{"# pass 1\n# fail 0", "# pass 0\n# fail 1"},
		{"test result: ok. 1 passed; 0 failed; 0 ignored", "test result: FAILED. 0 passed; 1 failed; 0 ignored"},
		{"Tests:       5 passed, 5 total", "Tests:       2 failed, 3 passed, 5 total"},
	} {
		green, red := observed(tc.green, 0), observed(tc.red, 1)
		if err := Compare(green, red); err != nil {
			t.Errorf("%s: %v, %+v vs %+v", tc.green, err, green, red)
		}
		if err := Compare(green, green); !errors.Is(err, ErrIneffective) {
			t.Errorf("no-op control: %v", err)
		}
		red.Args = []string{"tester", "unrelated.py"}
		if Compare(green, red) == nil {
			t.Fatal("different command")
		}
	}
	for _, log := range []string{"OK", "0 passed in 0.02s", "no tests ran in 0.20s", "2 skipped in 0.01s", "Ran 2 tests in 0.1s\nOK (skipped=2)", "Error collecting test\n1 passed in 0.01s", "1 passed, 1 error in 0.04s", "Ran 0 tests in 0.1s\nOK", "ok module (cached)"} {
		if o := observed(log, 0); o.Green() {
			t.Error("empty or erroneous suite", log)
		}
	}
	candidate := observed("2 passed in 0.1s", 0)
	if Compare(candidate, observed("1 failed, 1 passed, 1 skipped in 0.1s", 1)) == nil {
		t.Fatal("changed skip count")
	}
	for _, log := range []string{"ModuleNotFoundError: pkg\n2 failed in 0.1s", "1 failed in 0.02s", "2 passed in 0.1s", "ERROR: broken\n2 failed in 0.2s", "2 errors in 0.02s", "Failed", "2 skipped in 0.01s", "Ran 2 tests in 0.01s\nFAILED (errors=2)"} {
		if Compare(candidate, observed(log, 1)) == nil {
			t.Errorf("invalid red: %s", log)
		}
	}
}

func TestCompareChecksCaseIdentityAsWellAsCount(t *testing.T) {
	for _, tc := range []struct{ good, bad, swapped string }{
		{
			"--- PASS: TestMerge (0.02s)\n    --- PASS: TestMerge/x (0.01s)\n    --- SKIP: TestMerge/y (0.00s)\nPASS\nok pkg",
			"--- FAIL: TestMerge (0.01s)\n    --- SKIP: TestMerge/y (0.00s)\n    --- FAIL: TestMerge/x (0.01s)\nFAIL\nFAIL pkg",
			"--- FAIL: TestMerge (0.01s)\n    --- SKIP: TestMerge/x (0.00s)\n    --- FAIL: TestMerge/y (0.01s)\nFAIL\nFAIL pkg",
		},
		{
			"test_merge.py::test_x[a b] PASSED [ 50%]\ntest_merge.py::test_y PASSED [100%]\n2 passed in 0.05s",
			"test_merge.py::test_y PASSED [ 50%]\ntest_merge.py::test_x[a b] FAILED [100%]\n1 failed, 1 passed in 0.03s",
			"test_merge.py::test_y PASSED [ 50%]\ntest_merge.py::test_z FAILED [100%]\n1 failed, 1 passed in 0.03s",
		},
	} {
		candidate := observed(tc.good, 0)
		if err := Compare(candidate, observed(tc.bad, 1)); err != nil {
			t.Error("order of parallel tests should not matter", err)
		}
		if Compare(candidate, observed(tc.swapped, 1)) == nil {
			t.Error("a different failing test set was accepted")
		}
	}
	for _, invalid := range []string{
		"--- PASS: TestX (0.02s)\nPASS\nok pkg (cached)",
		"--- PASS: TestX (0.02s)\n=== RUN   TestY",
		"--- PASS: TestX (0.02s)\nPASS\nok pkg\npanic: after test",
	} {
		if observed(invalid, 0).Green() {
			t.Error("stale or incomplete test run", invalid)
		}
	}
}

func TestTAPPlanAndIndividualCases(t *testing.T) {
	const green = "TAP version 14\n# ./unit_test.ts\nok 1 - smoke\nok 2 - empty value\nok 3 - optional # SKIP\n1..3\n"
	const red = "TAP version 14\n# ./unit_test.ts\nnot ok 1 - empty value\n  ---\n  {\"message\":\"values differ\"}\n  ...\nok 2 - smoke\nok 3 - optional # SKIP\n1..3\nerror: Test failed\n"
	a, b := observed(green, 0), observed(red, 1)
	if err := Compare(a, b); err != nil || a.CaseSet == "" || b.Failed != 1 || a.Total != 2 || a.Skipped != 1 {
		t.Error("valid TAP pair", a, b, err)
	}
	for _, bad := range []string{
		strings.Replace(red, "smoke", "unrelated", 1),
		strings.Replace(red, "1..3", "", 1),
		strings.Replace(red, "1..3", "1..4", 1),
		strings.Replace(red, "ok 2", "ok 1", 1),
		strings.Replace(red, "values differ", "NotCapable: Requires net access", 1),
		strings.Replace(red, "error: Test failed", "Bail out! lost worker", 1),
		red + red,
	} {
		if Compare(a, observed(bad, 1)) == nil {
			t.Errorf("invalid or different TAP run %q", bad)
		}
	}
	if observed("TAP version 14\nok 1 - optional # SKIP\n1..1\n", 0).Green() {
		t.Fatal("only skipped")
	}
}
