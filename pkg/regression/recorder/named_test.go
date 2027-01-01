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
	if os.PathSeparator != '/' {
		t.Skip("POSIX fixture")
	}
	t.Chdir(t.TempDir())
	const file = "test_items.py"
	if err := os.WriteFile("run-tests", []byte("#!/bin/sh\nprintf '%s\\n' 'test_items.py::test_old PASSED' '1 passed in 0.01s'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	r, err := Prepare(".", nil, file)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var expected regression.TestChanges
	if err := expected.Add(nil, file, "def test_old(): pass", "def test_old(): pass\ndef test_new(): pass"); err != nil {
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
