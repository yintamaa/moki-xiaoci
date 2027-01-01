package recorder

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
