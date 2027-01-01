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
	var h hintCache
	projectHints := h.projectHints
	dir := t.TempDir()
	ctx := t.Context()
	if _, err := checkout.Git(ctx, dir, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "src")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"src/approx.go", "approx_test.go", "src/listurls.go", "admin_test.go", "untracked_test.go", "approx.py", ".env", "approx.go"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("never include body listurls"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := checkout.Git(ctx, dir, "add", "src", "approx_test.go", "admin_test.go", ".env"); err != nil {
		t.Fatal(err)
	}
	if _, err := checkout.Git(ctx, dir, "-c", "user.name=test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "initial"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(dir, "wrong"))
	q := "fix pytest.approx"
	got := projectHints(ctx, dir, q, "proj")
	if !strings.Contains(got, `["src/approx.go","approx_test.go"]`) || strings.Contains(got, "never") {
		t.Fatal(got)
	}
	const symptom = "listurls 显示错误\n修复 listurls 路径"
	if got := projectHints(ctx, dir, symptom, "proj"); !strings.Contains(got, "admin_test.go") || strings.Contains(got, "untracked_test") || strings.Contains(got, ".env") || strings.Contains(got, "never") {
		t.Fatal("missing indexed references", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin_test.go"), []byte("no reference"), 0600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(projectHints(ctx, dir, symptom, "proj"), "admin_test.go") {
		t.Fatal("used unstaged content")
	}
	if _, err := checkout.Git(ctx, dir, "add", "admin_test.go"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(projectHints(ctx, dir, symptom, "proj"), "admin_test.go") {
		t.Fatal("reused results after index change")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if projectHints(ctx, sub, q, "proj") != "" || projectHints(ctx, dir, "", "proj") != "" || projectHints(cancelled, dir, q, "proj") != "" {
		t.Fatal("must skip")
	}
}

func TestSymbolPatternsLimitCommonTestTrees(t *testing.T) {
	f := []string{"tests/foo/test_foo.py", "tests/app.py", "tests/page.spec.ts", "src/other.test.ts", "root_test.go"}
	if got := strings.Join(symbolPatterns(f), " "); got != "tests/*.py *.ts *.go" {
		t.Fatal(got)
	}
}
