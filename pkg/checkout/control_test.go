package checkout

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCounterexampleUsesExactTestsAndUnchangedBase(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	c := Candidate{Dir: filepath.Join(root, "trial"), Branch: "moki/candidate"}
	if err := os.Mkdir(c.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := Git(ctx, c.Dir, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	write := func(p, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(c.Dir, p), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", c.Branch)
	write("impl.py", "return 0")
	write("test_calc.py", "assert always")
	write("old.py", "old")
	git("add", ".")
	git("-c", "user.email=moki@localhost", "-c", "user.name=Moki", "-c", "commit.gpgsign=false", "commit", "-m", "base")
	base := git("rev-parse", "HEAD")
	git("rm", "old.py")
	write("impl.py", "return 42")
	write("new.py", "extra")
	write("test_calc.py", "assert answer==42")
	write("test_n ew.py", "assert new")
	head, _, err := c.Seal(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	delta, err := c.Delta(ctx, base, head)
	if err != nil || !delta.Source || !slices.Equal(delta.Tests, []string{"test_calc.py", "test_n ew.py"}) {
		t.Fatal(delta, err)
	}
	path := filepath.Join(root, "compare", "checkout")
	if _, err = c.Control(ctx, path, head, base); err == nil {
		t.Fatal("reversed versions")
	}
	q, err := c.Control(ctx, path, base, head)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if !slices.Equal(q.Modified, []string{"impl.py"}) {
		t.Fatalf("modified source files: %q", q.Modified)
	}
	if _, err = c.Control(ctx, path, base, head); err == nil {
		t.Fatal("reused previous checkout")
	}
	for p, want := range map[string]string{"impl.py": "return 0", "test_calc.py": "assert answer==42", "old.py": "old", "test_n ew.py": "assert new"} {
		b, err := os.ReadFile(filepath.Join(path, p))
		if err != nil || string(b) != want {
			t.Fatal(p, string(b), err)
		}
	}
	if _, err := os.Stat(filepath.Join(path, "new.py")); !os.IsNotExist(err) {
		t.Fatal("leaked new source")
	}
	if q.Verify(ctx, q.Head) != nil || q.Inspect(ctx, base) != nil {
		t.Fatal("bad control")
	}
	if err := os.WriteFile(filepath.Join(path, "impl.py"), []byte("return 42"), 0600); err != nil {
		t.Fatal(err)
	}
	if q.Verify(ctx, q.Head) == nil {
		t.Fatal("mutated baseline")
	}
	if err = q.Close(); err != nil || c.Verify(ctx, head) != nil {
		t.Fatal("cleanup", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("leaked clone")
	}
}
