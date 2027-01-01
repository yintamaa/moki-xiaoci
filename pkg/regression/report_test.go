package regression

import (
	"errors"

	"testing"
)

func observed(log string, exit int) Observation {
	o := Inspect(log, exit)
	o.Args = []string{"tester", "case.py"}
	return o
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
	for _, log := range []string{"ModuleNotFoundError: pkg\n2 failed in 0.1s", "1 failed in 0.02s", "2 passed in 0.1s", "ERROR: broken\n2 failed in 0.2s", "2 errors in 0.02s", "Failed", "2 skipped in 0.01s", "Ran 2 tests in 0.01s\nFAILED (errors=2)"} {
		if Compare(candidate, observed(log, 1)) == nil {
			t.Errorf("invalid red: %s", log)
		}
	}
}
