package checkout

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCandidateOnlySealsItsOwnWork(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := Git(ctx, dir, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run(src, "init", "-b", "main")
	if _, err := Root(ctx, src); err == nil {
		t.Fatal("accepted unborn HEAD")
	}
	write(src, "a", "before\n")
	run(src, "add", "a")
	run(src, "-c", "user.name=Local", "-c", "user.email=local@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "base")
	base, err := Root(ctx, src)
	if err != nil || !Version(base) {
		t.Fatal(base, err)
	}
	nested := filepath.Join(src, "sub")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Root(ctx, nested); err == nil {
		t.Fatal("allowed enclosing repository")
	}
	write(src, "a", "uncommitted\n")
	run(src, "add", "a")
	write(src, "private", "local\n")
	t.Setenv("GIT_DIR", filepath.Join(src, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(src, ".git", "index"))
	t.Setenv("GIT_WORK_TREE", src)
	c := Candidate{filepath.Join(t.TempDir(), "copy"), "moki/sample"}
	for i := 0; i < 2; i++ {
		if got, err := c.Clone(ctx, src, ""); err != nil || got != base {
			t.Fatalf("clone %d %s %v", i, got, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(c.Dir, "a")); err != nil || string(got) != "before\n" {
		t.Fatal("staged data leaked")
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "private")); !os.IsNotExist(err) || run(c.Dir, "remote") != "" {
		t.Fatal("copied private files or remote")
	}
	if got, _, err := c.Seal(ctx, base); err != nil || got != base {
		t.Fatal("empty commit", err)
	}
	write(c.Dir, "a", "result\n")
	write(c.Dir, "new", "test\n")
	if c.Verify(ctx, base) == nil {
		t.Fatal("accepted dirty copy")
	}
	got, stat, err := c.Seal(ctx, base)
	if got == base || !Version(got) || err != nil || stat == "" {
		t.Fatal(got, stat, err)
	}
	if repeat, _, err := c.Seal(ctx, base); err != nil || repeat != got || c.Verify(ctx, base) == nil {
		t.Fatal("seal was not idempotent", err)
	}
	if run(src, "rev-parse", "HEAD") != base || run(src, "show", ":a") != "uncommitted" {
		t.Fatal("modified source")
	}
	run(c.Dir, "remote", "add", "origin", src)
	if c.Inspect(ctx, base) == nil {
		t.Fatal("unexpected remote")
	}
	run(c.Dir, "remote", "remove", "origin")
	run(c.Dir, "switch", "--detach")
	if c.Inspect(ctx, base) == nil || c.Verify(ctx, got) == nil {
		t.Fatal("accepted detached candidate")
	}
	run(c.Dir, "switch", c.Branch)
	write(c.Dir, "# branch.oid "+got, "untracked\n")
	if c.Verify(ctx, got) == nil {
		t.Fatal("untracked file mistaken for a header")
	}
	if c.Inspect(ctx, "HEAD") == nil {
		t.Fatal("accepted symbolic base")
	}
	shadow := Candidate{filepath.Join(t.TempDir(), "shadow"), c.Branch}
	if err := os.Symlink(c.Dir, shadow.Dir); err == nil && shadow.Inspect(ctx, base) == nil {
		t.Fatal("accepted substituted path")
	}
}
