package regression

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordedDependencyRootsAndTestSettings(t *testing.T) {
	for _, key := range []string{"DENO_DIR", "DENO_NO_UPDATE_CHECK", "NO_COLOR", "PYTHONHASHSEED", "GOMODCACHE", "PYTHONDONTWRITEBYTECODE", "PYTHONPYCACHEPREFIX"} {
		build := func(dir, value string) Observation {
			o := Observation{Args: []string{"tester"}, Suite: "tap", Total: 1}
			o.Runtime("tester", dir, func(name string) (string, bool) { return value, name == key })
			return o
		}
		root := t.TempDir()
		a, b := build(root, "first"), build(root, "second")
		b.Failed, b.Exit = 1, 1
		if Compare(a, b) == nil {
			t.Errorf("ignored %s mismatch", key)
		}
		body, _ := json.Marshal(a)
		if _, err := ReadObservation(body); err != nil || strings.Contains(string(body), "first") {
			t.Error(key, err)
		}
		if key == "DENO_DIR" || key == "GOMODCACHE" || key == "PYTHONPYCACHEPREFIX" {
			other := t.TempDir()
			a, b = build(root, filepath.Join(root, "deps")), build(other, filepath.Join(other, "deps"))
			if a.RuntimeID != b.RuntimeID {
				t.Error("relative cache root", key)
			}
		}
	}
}

func TestObservationWireCompatibility(t *testing.T) {
	old := []byte(`{"args":["tester"],"exit":0,"suite":"pytest","total":2,"failed":0}`)
	a, err := ReadObservation(old)
	if err != nil || !a.Green() {
		t.Fatal(err, a)
	}
	b := a
	b.Exit, b.Failed = 1, 1
	if Compare(a, b) != nil {
		t.Fatal("lost compatibility with two legacy records")
	}
	getenv := func(k string) (string, bool) {
		if k == "TZ" {
			return "private-zone", true
		}
		return "", false
	}
	dir := t.TempDir()
	a.Runtime(filepath.Join(dir, "first", "runner"), dir, getenv)
	if Compare(a, b) == nil {
		t.Fatal("mixed two generations")
	}
	b.Runtime(filepath.Join(dir, "other", "runner"), dir, getenv)
	if Compare(a, b) == nil {
		t.Fatal("different executables from PATH")
	}
	raw, err := json.Marshal(a)
	if err != nil || strings.Contains(string(raw), "private-zone") || strings.Contains(string(raw), "first") {
		t.Fatal("included path or setting in a receipt")
	}
	if v, err := ReadObservation(raw); err != nil || v.RuntimeID != a.RuntimeID {
		t.Fatal(err, v)
	}
	for _, invalid := range []string{
		strings.Replace(string(raw), `"TZ"`, `"not_a_test_setting"`, 1),
		strings.Replace(string(raw), `"TZ"`, `"TZ","TZ"`, 1),
		strings.Replace(string(raw), a.RuntimeID, "short", 1),
		strings.Replace(string(old), `"exit":0`, `"exit":0,"case_set":"abc"`, 1),
		strings.Replace(string(old), `"exit":0`, `"exit":1,"Exit":0`, 1),
		strings.Replace(string(old), `,"failed":0`, "", 1),
	} {
		if _, err := ReadObservation([]byte(invalid)); err == nil {
			t.Error("accepted invalid wire data", invalid)
		}
	}
}

func TestSameNameMismatchListsOnlyRecordedSettings(t *testing.T) {
	a := Observation{Args: []string{"tests"}, Suite: "pytest", Total: 1}
	dir := t.TempDir()
	get := func(v string) func(string) (string, bool) {
		return func(k string) (string, bool) { return v, k == "LANG" || k == "PYTHONPATH" }
	}
	a.Runtime("tests", dir, get("private-left"))
	b := a
	b.Exit = 1
	b.Failed = 1
	b.Runtime("tests", dir, get("private-right"))
	err := Compare(a, b)
	if err == nil || !strings.Contains(err.Error(), "PYTHONPATH") || !strings.Contains(err.Error(), "LANG") || strings.Contains(err.Error(), "private-") || strings.Contains(err.Error(), "TZ") {
		t.Fatalf("not actionable: %v", err)
	}
}

func TestRuntimeDriftDiagnostics(t *testing.T) {
	base := Observation{Args: []string{"tester"}, Suite: "pytest", Total: 2}
	candidate, control := base, base
	control.Exit, control.Failed = 1, 1
	lookup := func(key string) func(string) (string, bool) {
		return func(name string) (string, bool) {
			return "internal-value", name == key || name == "TZ"
		}
	}
	dir := t.TempDir()
	candidate.Runtime("tester", dir, lookup("PYTHONPATH"))
	control.Runtime("tester", dir, lookup("NODE_PATH"))
	err := Compare(candidate, control)
	if err == nil || !strings.Contains(err.Error(), "仅候选设置 PYTHONPATH") || !strings.Contains(err.Error(), "仅旧版设置 NODE_PATH") ||
		strings.Contains(err.Error(), "TZ") || strings.Contains(err.Error(), "internal-value") {
		t.Errorf("missing or misleading environment guidance: %v", err)
	}
	control.Runtime("another-tester", dir, lookup("PYTHONPATH"))
	if err := Compare(candidate, control); err == nil || !strings.Contains(err.Error(), "变量名相同") ||
		strings.Contains(err.Error(), "another-tester") || strings.Contains(err.Error(), "internal-value") {
		t.Errorf("should not guess a missing variable: %v", err)
	}
	control.Environment = []string{"unexpected-name"}
	if err := Compare(candidate, control); err == nil || strings.Contains(err.Error(), "unexpected-name") {
		t.Errorf("only list known environment keys: %v", err)
	}
}
func TestRuntimeDiagnosticsCannotWeakenComparison(t *testing.T) {
	a := Observation{Args: []string{"runner"}, Suite: "pytest", Total: 1}
	a.Runtime("runner", t.TempDir(), func(k string) (string, bool) { return "fixture", k == "LANG" || k == "TZ" })
	b := a
	b.Exit = 1
	b.Failed = 1
	for _, d := range [][]string{{"LANG", "TZ"}, {"LANG", "extra-field"}, {"LANG", "LANG"}, {"another/private/program"}, {"TZ", "program"}} {
		b.RuntimeDelta = d
		raw, _ := json.Marshal(b)
		if _, err := ReadObservation(raw); err == nil {
			t.Error("unexpected diagnostic accepted", d)
		}
	}
	b.RuntimeDelta = []string{"TZ"}
	if Compare(a, b) == nil {
		t.Fatal("inconsistent receipt ignored")
	}
	b.RuntimeID = strings.Repeat("8", 64)
	b.RuntimeDelta = []string{"program"}
	if err := Compare(a, b); err == nil || !strings.Contains(err.Error(), "程序路径") || strings.Contains(err.Error(), "TZ") {
		t.Error(err)
	}
	a.RuntimeDelta = []string{"program"}
	if a.Green() {
		t.Fatal("candidate with control-only details")
	}
}
