package recorder

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/regression"
)

func TestControlRuntimeDrift(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX fixture")
	}
	t.Setenv("LIFEAGENT_TASK_ID", "task-A")
	t.Setenv("PRIVATE_TOKEN", "never-store-this")
	t.Setenv("PYTHONPATH", "private-input")
	dir := t.TempDir()
	t.Chdir(dir)
	// The same arguments, exit codes and totals can hide a changed
	// import path, or even a different test runner on PATH.
	run := func(name, path string, fail bool) regression.Observation {
		t.Helper()
		here := filepath.Join(dir, name)
		if err := os.Mkdir(here, 0700); err != nil {
			t.Fatal(err)
		}
		t.Chdir(here)
		switch path {
		case "":
			if err := os.Unsetenv("PYTHONPATH"); err != nil {
				t.Fatal(err)
			}
		case ".":
			t.Setenv("PYTHONPATH", here)
		default:
			t.Setenv("PYTHONPATH", path)
		}
		summary := "echo '2 passed in 0.01s'"
		if fail {
			summary = "echo '1 failed, 1 passed in 0.01s'\nexit 1"
		}
		if err := os.WriteFile("tests", []byte("#!/bin/sh\n"+summary+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		r, err := Prepare(".", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if _, err = Run(t.Context(), []string{filepath.Base(r.Dir), "--", "./tests"}, io.Discard); err != nil {
			t.Fatal(err)
		}
		b, err := r.root.ReadFile("result.json")
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{"PRIVATE_TOKEN", "never-store-this", "task-A", "private-input", dir} {
			if bytes.Contains(b, []byte(private)) {
				t.Fatal("included environment value")
			}
		}
		o, err := r.Read()
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	candidate := run("candidate", "private-input", false)
	t.Setenv("LIFEAGENT_TASK_ID", "task-B")
	for _, path := range []string{"", "other"} {
		if err := regression.Compare(candidate, run("drift"+path, path, true)); err == nil {
			t.Error("different or missing import path counted as a red control")
		}
	}
	if err := regression.Compare(candidate, run("control", "private-input", true)); err != nil {
		t.Fatal(err)
	}
	if err := regression.Compare(run("here1", ".", false), run("here2", ".", true)); err != nil {
		t.Fatal(err)
	}
}

func TestAmbiguousReceipt(t *testing.T) {
	r, err := Prepare(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, b := range []string{
		`{"args":["test"],"exit":1,"exit":0,"suite":"pytest","total":1,"failed":0}`,
		`{"args":["test"],"suite":"pytest","total":1,"failed":0}`,
	} {
		if err := r.root.WriteFile("result.json", []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Read(); err == nil {
			t.Errorf("accepted %s", b)
		}
	}
}

func TestLongOutputCannotLoseTheNamedCases(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX fixture")
	}
	t.Chdir(t.TempDir())
	const script = "#!/bin/sh\nprintf 'test_dates.py::test_only PASSED [100%%]\\n%550000s\\n2 passed in 1.23s\\n' ''\n"
	if err := os.WriteFile("tests", []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := Prepare(".", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var log bytes.Buffer
	if exit, err := Run(t.Context(), []string{filepath.Base(r.Dir), "--", "./tests"}, &log); err != nil || exit != 0 {
		t.Fatal(exit, err)
	}
	o, err := r.Read()
	if err != nil || o.Green() || !strings.Contains(log.String(), "2 passed") || !strings.Contains(o.Summary(), "输出") {
		t.Fatal("lost the first test and accepted a summary", o, err)
	}
}

func TestRequestWithChangedTestFiles(t *testing.T) {
	for _, old := range []string{`null`, `["pytest","-v"]`} {
		q, err := decodeRequest([]byte(old))
		want := []string(nil)
		if old != "null" {
			want = []string{"pytest", "-v"}
		}
		if err != nil || len(q.Tests) != 0 || !slices.Equal(q.Expected, want) {
			t.Fatal(q, err)
		}
	}
	for _, n := range []int{100, 101} {
		files := make([]string, n)
		for i := range files {
			files[i] = "tests/test_" + strings.Repeat("a", 200) + ".py"
		}
		r, err := Prepare(t.TempDir(), []string{"pytest", "-v"}, files...)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := read(r.root, "request.json")
		if err != nil {
			t.Fatal(err)
		}
		q, err := decodeRequest(raw)
		if (err != nil) != (n > 100) || err == nil && (!slices.Equal(q.Tests, files) || !slices.Equal(q.Expected, []string{"pytest", "-v"})) {
			t.Fatal(n, err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLargeControlKeepsRequiredCaseNames(t *testing.T) {
	const test = "test_sample.py"
	r, err := Prepare(t.TempDir(), []string{"python", "-m", "unittest", "-v"}, test)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := regression.TestChanges{PythonTests: regression.PythonTests{test: {"Suite.test_name"}}}
	c.TrackControlSources([]string{strings.Repeat("a", requestLimit) + ".py"})
	if err := r.RequireTests(c); err != nil {
		t.Fatal(err)
	}
	b, err := read(r.root, "request.json")
	if err != nil {
		t.Fatal(err)
	}
	q, err := decodeRequest(b)
	if err != nil || len(q.PythonSources) != 0 || !slices.Equal(q.PythonTests[test], c.PythonTests[test]) || !slices.Equal(q.Tests, []string{test}) {
		t.Fatal("source hints must not displace test requirements", err)
	}
}

func TestRecorderIsolationAndOnceOnly(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX fixture")
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("tests", []byte("#!/bin/sh\nprintf '1 passed in 0.01s\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := Prepare(".", []string{"./tests"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	name := filepath.Base(r.Dir)
	var log bytes.Buffer
	for _, args := range [][]string{{"../" + name, "--", "./tests"}, {name, "--", "./different"}, {name, "--", "sh", "-c", "true"}, {name, "--", "./tests", "--token=must-not-log"}} {
		if _, err := Run(t.Context(), args, &log); err == nil {
			t.Fatal(args)
		}
	}
	cmd := []string{name, "--", "./tests"}
	if exit, err := Run(t.Context(), cmd, &log); err != nil || exit != 0 {
		t.Fatal(exit, err)
	}
	if _, err := Run(t.Context(), cmd, &log); err == nil {
		t.Fatal("ran twice")
	}
	o, err := r.Read()
	if err != nil || !o.Green() || o.Total != 1 || !strings.Contains(log.String(), "1 passed") {
		t.Fatal(o, err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Read(); err == nil {
		t.Fatal("stale receipt")
	}
}
func TestRuntimeDifferencesAreLocalAndSpecific(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("LANG", "private-language")
	t.Setenv("PYTHONPATH", "private-input")
	t.Setenv("TZ", "first-private-zone")
	t.Setenv("UNRELATED_TOKEN", "not-in-record")
	const job = "same-release"
	var cache Comparisons
	run := func(id, base string) regression.Observation {
		t.Helper()
		summary := "echo '2 passed in 0.01s'"
		var argv []string
		if base != "" {
			summary = "echo '1 failed, 1 passed in 0.01s'\nexit 1"
			argv = []string{"./test"}
		}
		if err := os.WriteFile("test", []byte("#!/bin/sh\n"+summary+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		r, err := cache.Prepare(dir, argv, id, base)
		if err != nil {
			t.Fatal(err)
		}
		folder := r.Dir
		defer func() {
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(folder); !os.IsNotExist(err) {
				t.Fatal("diagnostic files kept")
			}
		}()
		if _, err := Run(t.Context(), []string{filepath.Base(folder), "--", "./test"}, io.Discard); err != nil {
			t.Fatal(err)
		}
		if _, err := r.root.Lstat("local.key"); !os.IsNotExist(err) {
			t.Fatal("key left in directory")
		}
		o, err := r.Read()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(o)
		for _, s := range []string{"private", "not-in-record", "UNRELATED_TOKEN", "local.key"} {
			if bytes.Contains(b, []byte(s)) {
				t.Fatal("exposed local data")
			}
		}
		for _, v := range cache.recent {
			for _, m := range v.marks {
				if bytes.Contains(b, []byte(m)) {
					t.Fatal("exposed per-setting mark")
				}
			}
		}
		p, e := regression.ReadObservation(b)
		if e != nil || !slices.Equal(p.RuntimeDelta, o.RuntimeDelta) {
			t.Fatal(e)
		}
		return o
	}
	a := run(job, "")
	t.Setenv("TZ", "other-private-zone")
	t.Setenv("UNRELATED_TOKEN", "changed")
	b := run(job, a.RuntimeID)
	if !slices.Equal(b.RuntimeDelta, []string{"TZ"}) {
		t.Fatal(b.RuntimeDelta)
	}
	err := regression.Compare(a, b)
	if err == nil || !strings.Contains(err.Error(), "TZ") || strings.Contains(err.Error(), "LANG") || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	t.Setenv("PYTHONPATH", "other-input")
	if d := run(job, a.RuntimeID).RuntimeDelta; !slices.Equal(d, []string{"PYTHONPATH", "TZ"}) {
		t.Fatal(d)
	}
	for _, x := range []struct{ id, base string }{{"different-job", a.RuntimeID}, {job, "wrong-candidate"}} {
		c := run(x.id, x.base)
		if len(c.RuntimeDelta) > 0 || regression.Compare(a, c) == nil {
			t.Fatal("mixed two runs")
		}
	}
	v := cache.recent[job]
	v.at = time.Now().Add(-2 * time.Hour)
	cache.recent[job] = v
	if c := run(job, a.RuntimeID); len(c.RuntimeDelta) > 0 || regression.Compare(a, c) == nil {
		t.Fatal("stale evidence")
	}
	if len(cache.recent) != 0 {
		t.Fatal("stale entries retained")
	}
	a = run(job, "")
	if err := regression.Compare(a, run(job, a.RuntimeID)); err != nil || len(cache.recent) != 0 {
		t.Fatal(err)
	}
}
