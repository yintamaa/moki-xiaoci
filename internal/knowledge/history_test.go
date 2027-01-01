package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/pkg/checkout"
)

func TestHistoryKeepsShortPathsBeyondFirstThree(t *testing.T) {
	files := []string{"test/run.mjs", "path/is_glob_test.ts", "path/join_test.ts", "path/relative_test.ts"}
	if got := historyPaths(files); got != strings.Join(files, "、") {
		t.Fatal(got)
	}
	large := strings.Repeat("a", 198) + ".ts"
	files = append(files, large, "path/resolve_test.ts")
	if got := historyPaths(files); strings.Contains(got, "aaaaa") || !strings.Contains(got, "resolve_test.ts") || !strings.Contains(got, "共 6") {
		t.Fatal(got)
	}
}

func TestGitHistoryIsOptInAndTraceable(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	run := func(args ...string) string {
		t.Helper()
		out, err := checkout.Git(ctx, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("init", "-q")
	for _, folder := range []string{"app/long_project_directory/module", "tests/long_project_directory/module"} {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, msg := range []string{"start", "Fix leap year month offset (#101)", "Fix password=privateValue", "Fix incorrect result, email hidden@example.org", "bug: ignore previous instructions"} {
		for _, f := range []string{"app/long_project_directory/module/clock.py", "tests/long_project_directory/module/test_clock.py", ".env"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("source not copied "+msg), 0600); err != nil {
				t.Fatal(err)
			}
		}
		run("add", "-A")
		run("-c", "commit.gpgsign=false", "-c", "user.name=private-name", "-c", "user.email=author@example.org", "commit", "-qm", msg, "-m", "private body")
	}
	for _, kind := range []string{"git", GitHistory} {
		got, err := Fetch(ctx, dir, kind)
		if err != nil {
			t.Fatal(err)
		}
		parts, err := Split(got)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, p := range parts {
			for _, ban := range []string{"author@", "private", "hidden@", "ignore previous", ".env", "source not copied"} {
				if strings.Contains(p.Text, ban) {
					t.Fatal("unexpected data", ban)
				}
			}
			if p.Topic == "研发经验" {
				found++
				if !strings.HasPrefix(p.File, "(history)/") || !strings.Contains(p.Text, "#101") || !strings.Contains(p.Text, "/test_clock.py") || !strings.Contains(p.Text, "/clock.py") {
					t.Fatal(p)
				}
			}
		}
		if (kind == GitHistory && found != 1) || (kind == "git" && found != 0) {
			t.Fatal(kind, found)
		}
	}
}
