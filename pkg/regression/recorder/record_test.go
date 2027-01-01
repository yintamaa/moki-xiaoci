package recorder

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
