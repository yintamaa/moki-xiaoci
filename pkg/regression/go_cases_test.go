package regression

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestGoScopeTracksOnlyEditedTopLevelTests(t *testing.T) {
	repo := fstest.MapFS{
		"go.mod":        {Data: []byte("module parent\n")},
		"apps/m/go.mod": {Data: []byte("// another module\nmodule \"example.org/m\"\n")},
	}
	const before = "package parser\nfunc TestKeep(t *testing.T) {}\nfunc TestEdge(t *testing.T) { t.Fatal() }\n"
	const after = `package parser
func TestKeep(t *testing.T) {}
//line from-elsewhere.go:12
func TestEdge(t *testing.T) { check(t) }
func TestEnd(t *testing.T) {
 t.Run("empty", func(t *testing.T){})
}
// func TestComment(t *testing.T){}
func Testhelper(t *testing.T){}
func (x target) TestMethod(t *testing.T){}
func TestMain(m *testing.M){}
`
	wanted := make(GoTests)
	if err := wanted.Add(repo, "apps/m/parse/read_test.go", before, after); err != nil {
		t.Fatal(err)
	}
	if err := wanted.Add(repo, "apps/m/more_test.go", "", "package misc\nfunc helper(){}"); err != nil {
		t.Fatal(err)
	}
	if len(wanted) != 1 || strings.Join(wanted["example.org/m/parse"], ",") != "TestEdge,TestEnd" {
		t.Fatal(wanted)
	}
	const one = "--- PASS: TestEdge (0.00s)\n"
	const two = "--- PASS: TestEnd (0.01s)\n    --- PASS: TestEnd/empty (0.00s)\n"
	const ok = "PASS\nok  \texample.org/m/parse\t0.123s\n"
	const fail = "FAIL\nFAIL\texample.org/m/parse\t0.114s\nFAIL\n"
	const other = "PASS\nok  \texample.org/elsewhere/parse\t0.134s\n"
	run := func(log string, exit int) Observation {
		o := Inspect(log, exit)
		wanted.Check(&o, log)
		o.Args = []string{"go", "test", "-count=1", "-v", "./parse"}
		return o
	}
	green := run(one+two+ok, 0)
	red := run(one+strings.ReplaceAll(two, "PASS", "FAIL")+fail, 1)
	if err := Compare(green, red); err != nil || green.TestScope != scopeMatched || red.TestScope != scopeMatched {
		t.Fatal(green, red, err)
	}
	for _, log := range []string{one + ok, one + two + other, one + other + two + ok, one + "--- SKIP: TestEnd (0.00s)\n" + ok, one + "--- PASS: TestEnd/misleading (0.00s)\n" + ok, one + two + "PASS"} {
		x := run(log, 0)
		if x.Green() || x.TestScope != scopeMissing {
			t.Error("wrong tests", log, x)
		}
	}
	wrong := run(one+two+"--- FAIL: TestOther (0.00s)\n"+fail, 1)
	if wrong.TestScope != scopeUnrelated {
		t.Error("failure from an unchanged sibling", wrong)
	}
	for _, o := range []Observation{green, red, wrong} {
		b, err := json.Marshal(o)
		if parsed, readErr := ReadObservation(b); readErr != nil || parsed.TestScope != o.TestScope {
			t.Error(parsed, readErr)
		}
		if err != nil || strings.Contains(string(b), "TestEdge") || strings.Contains(string(b), "example.org") {
			t.Error("leaked local name")
		}
	}
}

func TestGoScopeNeedsReliableSources(t *testing.T) {
	for _, tc := range []struct{ file, old, new string }{
		{"../x_test.go", "", "package x"},
		{"impl.go", "", "package x"},
		{"test_test.go", "bad Go", "package x"},
		{"test_test.go", "", "package x\nfunc TestNew(t *testing.T){}"},
	} {
		if make(GoTests).Add(fstest.MapFS{}, tc.file, tc.old, tc.new) == nil {
			t.Fatal(tc)
		}
	}
	g := make(GoTests)
	repo := fstest.MapFS{"go.mod": {Data: []byte("module example.org/project\n")}}
	if got, err := testBodies("package x\nfunc TestMain(t *alias.T){}"); err != nil || got["TestMain"] == "" {
		t.Error("missed TestMain(*T)")
	}
	if got, err := testBodies("package x\nfunc TestMain(m *M){}"); err != nil || len(got) != 0 {
		t.Error("selected TestMain(*M)")
	}
	var missing GoTests
	if missing.Add(repo, "new_test.go", "", "package x") == nil {
		t.Error("nil target")
	}
	if err := g.Add(fstest.MapFS{"go.mod": {Mode: fs.ModeNamedPipe}}, "new_test.go", "", "package x\nfunc TestNew(t *testing.T){}"); err == nil {
		t.Error("non-regular go.mod")
	}
	if err := g.Add(repo, "new_test.go", "", "package x\nfunc TestNew(t *testing.T){}"); err != nil || len(g["example.org/project"]) != 1 {
		t.Fatal(g, err)
	}
	o := Inspect("2 passed in 0.1s", 0)
	g.Check(&o, "2 passed in 0.1s")
	if o.Green() || o.TestScope != scopeUnnamed {
		t.Error("an unrelated suite replaced Go evidence", o)
	}
}
