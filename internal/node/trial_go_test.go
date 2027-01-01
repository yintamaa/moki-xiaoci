package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/pkg/checkout"
	"github.com/yintamaa/life-agent/pkg/regression/recorder"
)

func TestRecorderBindsGoCasesToBothGitVersions(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX script")
	}
	ctx := context.Background()
	root := t.TempDir()
	c := checkout.Candidate{Dir: root, Branch: "moki/go-tests"}
	git := func(args ...string) string {
		t.Helper()
		out, err := checkout.Git(ctx, root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", c.Branch)
	write("go.mod", "module example.org/sample\n")
	write("main.go", "package example\nfunc sample() int{return 0}\n")
	const first = "package example\nimport \"testing\"\nfunc TestOriginal(t *testing.T){}\n"
	write("main_test.go", first)
	const original = "def test_same(): pass\n"
	write("test_sample.py", original)
	const denoOriginal = `Deno.test("same", fn);` + "\n"
	write("sample_test.ts", denoOriginal)
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "test base")
	q := ManagedRequest{Base: git("rev-parse", "HEAD"), TrialFiles: []string{"main_test.go", "extra_test.go"}}
	write("main.go", "package example\nfunc sample() int{return 42}\n")
	write("main_test.go", first+"func TestNew(t *testing.T){if sample()!=42{t.Fatal()}}\n")
	write("extra_test.go", "package example\nimport \"testing\"\nfunc TestMore(t *testing.T){if sample()==0{t.Fatal()}}\n")
	write("test_sample.py", original+"def test_new(): pass\n")
	write("sample_test.ts", denoOriginal+`Deno.test("current", fn);`)
	head, _, err := c.Seal(ctx, q.Base)
	if err != nil {
		t.Fatal(err)
	}
	q.Head = head
	// An edit after the seal cannot change the expected list.
	write("extra_test.go", "package example\n")
	write("test_sample.py", original+"def test_later(): pass\n")
	write("sample_test.ts", denoOriginal+`Deno.test("later", fn);`)
	js := q
	js.TrialFiles = []string{"sample_test.ts"}
	deno, err := trialTests(ctx, c, js)
	if err != nil || strings.Join(deno.DenoTests["sample_test.ts"], ",") != "current" {
		t.Fatal(deno, err)
	}
	py := q
	py.TrialFiles = []string{"test_sample.py"}
	python, err := trialTests(ctx, c, py)
	if err != nil || strings.Join(python.PythonTests["test_sample.py"], ",") != "test_new" {
		t.Fatal(python, err)
	}
	tests, err := trialTests(ctx, c, q)
	if err != nil || strings.Join(tests.GoTests["example.org/sample"], ",") != "TestMore,TestNew" {
		t.Fatal(tests, err)
	}
	bad := q
	bad.TrialFiles = []string{"not_changed_test.go"}
	if _, err := trialTests(ctx, c, bad); err == nil {
		t.Fatal("untracked name accepted")
	}
	// Real foreground recorder with a deterministic Go runner transcript.
	t.Chdir(t.TempDir())
	if err := os.WriteFile("run", []byte("#!/bin/sh\nprintf '%s\\n' '--- PASS: TestOriginal (0.00s)' '--- PASS: TestNew (0.00s)' PASS 'ok example.org/sample 0.12s'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := recorder.Prepare(".", nil, q.TrialFiles...)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.RequireTests(tests); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	if _, err = recorder.Run(ctx, []string{filepath.Base(r.Dir), "--", "./run"}, &log); err != nil {
		t.Fatal(err)
	}
	o, err := r.Read()
	if err != nil || o.ScopeError() == nil || o.TestScope != "missing" || strings.Contains(log.String(), "TestMore") {
		t.Fatal(o, err)
	}
}
