package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/pkg/checkout"
)

func TestProjectHintsStayInsideTrackedRoot(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	if _, err := checkout.Git(ctx, dir, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "src")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"src/approx.go", "approx_test.go", "approx.py", ".env", "approx.go"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("never include body"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := checkout.Git(ctx, dir, "add", "src", "approx_test.go", ".env"); err != nil {
		t.Fatal(err)
	}
	if _, err := checkout.Git(ctx, dir, "-c", "user.name=test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "initial"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(dir, "wrong"))
	q := "fix pytest.approx"
	got := projectHints(ctx, dir, q)
	if !strings.Contains(got, `["src/approx.go","approx_test.go"]`) || strings.Contains(got, "never") {
		t.Fatal(got)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if projectHints(ctx, sub, q) != "" || projectHints(ctx, dir, "") != "" || projectHints(cancelled, dir, q) != "" {
		t.Fatal("must skip")
	}
}
