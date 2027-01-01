package regression

import (
	"strings"
	"testing"
)

func TestUnittestVerboseComparesMethodsAndSkips(t *testing.T) {
	const ok = "  Applying migrations...test_month (dates.Suite.test_month)\nmonth boundary ... ok\ntest_alias (dates.Suite.test_alias) ... skipped 'optional'\ntest_depth (dates.Suite.test_depth) ... ok\nRan 3 tests in 0.01s\nOK (skipped=1)"
	const red = "test_depth (dates.Suite.test_depth) ... ok\ntest_month (dates.Suite.test_month)\nmonth boundary ... \n  test_month (dates.Suite.test_month) (i=1) ... FAIL\n  test_month (dates.Suite.test_month) (i=2) ... FAIL\ntest_alias (dates.Suite.test_alias) ... skipped 'absent'\nFAIL: test_month (dates.Suite.test_month) (i=1)\nRan 3 tests in 0.02s\nFAILED (failures=2, skipped=1)"
	candidate, control := observed(ok, 0), observed(red, 1)
	if err := Compare(candidate, control); err != nil {
		t.Fatal(err, candidate, control)
	}
	for _, bad := range []string{
		strings.ReplaceAll(red, "dates.Suite.", "other.Suite."),
		strings.NewReplacer("test_alias", "test_depth", "test_depth", "test_alias").Replace(red),
		strings.Replace(red, "test_depth (dates.Suite.test_depth) ... ok\n", "", 1),
		strings.Replace(red, "skipped 'absent'", "ok", 1),
	} {
		if Compare(candidate, observed(bad, 1)) == nil {
			t.Error("different test IDs or skipped tests counted as identical")
		}
	}
	if candidate.CaseSet == "" || control.CaseSet == "" || control.Failed != 2 || control.Skipped != 1 {
		t.Fatal("no runnable identity", candidate, control)
	}
}

func TestPythonResultsUseOuterSummaryAndCompleteCaseList(t *testing.T) {
	const incomplete = "test_only.py::test_first PASSED [ 50%]\n2 passed in 0.01s"
	const wrong = "test_only.py::test_first FAILED [100%]\n1 passed in 0.01s"
	const skipped = "test_only.py::test_first SKIPPED [100%]\n1 passed in 0.01s"
	for _, s := range []string{incomplete, wrong, skipped, "Ran 1 test in 0.01s\nOK\n1 failed in 0.02s"} {
		if observed(s, 0).Green() {
			t.Errorf("accepted inconsistent output %q", s)
		}
	}
	const outer = "test_api.py::test_fixture PASSED [100%]\n=== PASSES ===\n--- Captured stdout call ---\nRan 5 tests in 0.01s\nFAILED (failures=2)\n1 passed in 0.02s"
	if got := observed(outer, 0); !got.Green() || got.Suite != "pytest" || got.Total != 1 || got.CaseSet == "" {
		t.Fatalf("counted nested suite %+v", got)
	}
}
