package node

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/pkg/checkout"
	"github.com/yintamaa/life-agent/pkg/regression"
	"github.com/yintamaa/life-agent/pkg/regression/recorder"
)

// Use the actual unittest runner. Subtests count as separate errors in
// its summary but as one method in the candidate and control case sets.
func TestRecorderBindsUnittestExceptionsToSealedCheckout(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required for unittest output")
	}
	ctx := t.Context()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := checkout.Candidate{Dir: filepath.Join(root, "candidate"), Branch: "moki/python-tests"}
	if err = os.MkdirAll(filepath.Join(c.Dir, "sample"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(c.Dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		v, err := checkout.Git(ctx, c.Dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	git("init", "-b", c.Branch)
	write("sample/__init__.py", "")
	write("sample/reader.py", "class InputError(Exception): pass\ndef read(x):\n    raise InputError(x)\n")
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "initial")
	q := ManagedRequest{Base: git("rev-parse", "HEAD"), TrialFiles: []string{"test_sample.py"}}
	write("sample/reader.py", "def read(x): return x\n")
	write("test_sample.py", `import unittest
from sample.reader import read

class Reader(unittest.TestCase):
    def test_input(self):
        for value in (1, 2):
            with self.subTest(value=value):
                self.assertEqual(read(value), value)
`)
	if q.Head, _, err = c.Seal(ctx, q.Base); err != nil {
		t.Fatal(err)
	}
	control, err := c.Control(ctx, filepath.Join(root, "compare", "checkout"), q.Base, q.Head)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := control.Close(); err != nil {
			t.Error(err)
		}
	})
	changes, err := trialTests(ctx, c, q)
	if err != nil {
		t.Fatal(err)
	}
	cmd := []string{python, "-B", "-E", "-S", "-m", "unittest", "-v", "test_sample"}
	run := func(dir string, expected []string) regression.Observation {
		t.Helper()
		t.Chdir(dir)
		r, err := recorder.Prepare(".", expected, q.TrialFiles...)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if err = r.RequireTests(changes); err != nil {
			t.Fatal(err)
		}
		var log strings.Builder
		_, err = recorder.Run(ctx, append([]string{filepath.Base(r.Dir), "--"}, cmd...), &log)
		if err != nil {
			t.Fatal(err)
		}
		o, err := r.Read()
		if err != nil || o.Total != 1 || o.TestScope != "matched" {
			t.Fatalf("%+v %v\n%s", o, err, log.String())
		}
		return o
	}
	candidate := run(c.Dir, nil)
	changes.TrackControlSources(control.Modified)
	old := run(control.Dir, candidate.Args)
	if err := regression.Compare(candidate, old); err != nil || old.Failed != 2 {
		t.Fatal(err, candidate, old)
	}
	if err := control.Verify(ctx, control.Head); err != nil {
		t.Fatal(err)
	}
}
