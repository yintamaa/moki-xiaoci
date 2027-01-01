package regression

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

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
		strings.Replace(string(old), `"exit":0`, `"exit":1,"Exit":0`, 1),
		strings.Replace(string(old), `,"failed":0`, "", 1),
	} {
		if _, err := ReadObservation([]byte(invalid)); err == nil {
			t.Error("accepted invalid wire data", invalid)
		}
	}
}
