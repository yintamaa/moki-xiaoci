package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yintamaa/life-agent/pkg/regression"
)

func TestRecordedPythonMethodIsBoundToThisRequest(t *testing.T) {
	checkRecordedNames(t, "test_items.py", "def test_old(): pass", "def test_new(): pass", "test_items.py::test_old PASSED\n1 passed in 0.01s")
}

func TestRecordedDenoCaseIsBoundToThisRequest(t *testing.T) {
	checkRecordedNames(t, "items_test.ts", `Deno.test("old", fn)`, `Deno.test("test_new", fn)`, "TAP version 14\n# ./items_test.ts\nok 1 - old\n1..1")
}

func checkRecordedNames(t *testing.T, file, before, added, output string) {
	t.Helper()
	if os.PathSeparator != '/' {
		t.Skip("POSIX fixture")
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("run-tests", []byte("#!/bin/sh\ncat <<'END'\n"+output+"\nEND\n"), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := Prepare(".", nil, file)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var expected regression.TestChanges
	if err := expected.Add(nil, file, before, before+"\n"+added); err != nil {
		t.Fatal(err)
	}
	if err := r.RequireTests(expected); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if _, err := Run(t.Context(), []string{filepath.Base(r.Dir), "--", "./run-tests"}, &log); err != nil {
		t.Fatal(err)
	}
	got, err := r.Read()
	if err != nil || got.TestScope != "missing" || got.Green() {
		t.Fatal(got, err)
	}
	b, err := json.Marshal(got)
	if err != nil || bytes.Contains(b, []byte("test_new")) || bytes.Contains(log.Bytes(), []byte("test_new")) {
		t.Fatal("local test name left the request")
	}
}
