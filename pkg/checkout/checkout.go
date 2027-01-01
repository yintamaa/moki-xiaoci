// Package checkout creates isolated Git candidates. Callers authorize a
// source and allocate a private directory. No input here is model output.
package checkout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Candidate struct{ Dir, Branch string }

var sha = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

func Version(s string) bool { return sha.MatchString(s) }

type output struct{ data bytes.Buffer }

func (b *output) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 4<<20 {
		return 0, errors.New("Git 输出过长，未能完整核验")
	}
	return b.data.Write(p)
}

// Keep Git diagnostics (which may contain authenticated URLs) out of user
// records. Disable hooks on all operations, including clone and commit.
func Git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	// A launch from a Git hook must not redirect an add or commit to the
	// caller's repository or index. Keep tool, user and credential settings.
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_SHALLOW_FILE":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1")
	cmd.WaitDelay = 3 * time.Second
	var out output
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Git 调用失败，请检查仓库、磁盘和权限 (%w)", err)
	}
	return strings.TrimSpace(out.data.String()), nil
}

// Root rejects subdirectories and repositories found by walking up from an
// uninitialized workspace. They are not grants to read an enclosing project.
func Root(ctx context.Context, path string) (string, error) {
	head, err := rootRef(ctx, path, "--verify")
	if err != nil {
		return "", err
	}
	if !Version(head) {
		return "", errors.New("无法确认基线，请先为项目创建首次提交")
	}
	return head, nil
}

// Resolve the root and the requested form of HEAD in one Git invocation.
// Split at the last line so a newline in a local path cannot shift the ref.
func rootRef(ctx context.Context, path, form string) (string, error) {
	raw, err := Git(ctx, path, "rev-parse", "--show-toplevel", form, "HEAD")
	n := strings.LastIndexByte(raw, '\n')
	if err != nil || n < 1 {
		return "", errors.New("无法确认 Git 仓库根目录及基线，请先选择已提交的仓库")
	}
	top := strings.TrimSuffix(raw[:n], "\r")
	a, ae := os.Stat(path)
	b, be := os.Stat(top)
	if ae != nil || be != nil || !os.SameFile(a, b) {
		return "", errors.New("请选择 Git 仓库根目录，或改用只读报告")
	}
	return raw[n+1:], nil
}

func (c Candidate) Clone(ctx context.Context, src, target string) (string, error) {
	if _, err := os.Lstat(c.Dir); os.IsNotExist(err) {
		root := filepath.Dir(c.Dir)
		if err = os.MkdirAll(root, 0700); err != nil {
			return "", err
		}
		tmp, err := os.MkdirTemp(root, "prepare-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		args := []string{"clone", "--no-local", "--single-branch"}
		if target != "" {
			args = append(args, "--branch", target)
		}
		if _, err = Git(ctx, root, append(args, "--", src, tmp)...); err != nil {
			return "", err
		}
		if _, err = Git(ctx, tmp, "remote", "remove", "origin"); err != nil {
			return "", err
		}
		if _, err = Git(ctx, tmp, "switch", "-c", c.Branch); err != nil {
			return "", err
		}
		if err = os.Rename(tmp, c.Dir); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	head, err := Root(ctx, c.Dir)
	if err != nil {
		return "", err
	}
	return head, c.Verify(ctx, head)
}

func (c Candidate) Verify(ctx context.Context, want string) error {
	// Porcelain v2 reports HEAD, the branch and tree state together. A
	// detached checkout of the correct commit is not the assigned branch.
	raw, err := Git(ctx, c.Dir, "status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z")
	if err != nil || !strings.HasSuffix(raw, "\x00") {
		return errors.New("无法核对交付版本和工作目录，请重新验证")
	}
	var head, branch string
	for line := range strings.SplitSeq(strings.TrimSuffix(raw, "\x00"), "\x00") {
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			head = strings.TrimPrefix(line, "# branch.oid ")
		case strings.HasPrefix(line, "# branch.head "):
			branch = strings.TrimPrefix(line, "# branch.head ")
		case !strings.HasPrefix(line, "# "):
			return errors.New("交付目录存在未提交的改动，请重新验证")
		}
	}
	if head != want || !Version(want) {
		return errors.New("交付版本发生变化，请重新开发和验证")
	}
	if c.Branch != "" && c.Branch != branch {
		return errors.New("交付分支被改动")
	}
	return nil
}

func (c Candidate) Tree(ctx context.Context) (string, error) {
	if _, err := Git(ctx, c.Dir, "add", "-A"); err != nil {
		return "", err
	}
	return Git(ctx, c.Dir, "write-tree")
}

// Inspect checks identity independently from cleanliness. An execution turn
// can leave changes for the next writer. A reviewer must see a sealed tree.
func (c Candidate) Inspect(ctx context.Context, base string) error {
	for _, path := range []string{c.Dir, filepath.Join(c.Dir, ".git")} {
		if stat, err := os.Lstat(path); err != nil || !stat.IsDir() {
			return errors.New("隔离副本缺失或被替换，请核对后重试")
		}
	}
	branch, err := rootRef(ctx, c.Dir, "--symbolic-full-name")
	if err != nil || branch != "refs/heads/"+c.Branch {
		return errors.New("交付分支被改动")
	}
	if !Version(base) {
		return errors.New("基线版本不完整")
	}
	if _, err = Git(ctx, c.Dir, "merge-base", "--is-ancestor", base, "HEAD"); err != nil {
		return errors.New("交付基线被改动")
	}
	if remotes, err := Git(ctx, c.Dir, "remote"); err != nil || remotes != "" {
		return errors.New("隔离副本出现远端，请检查后再继续")
	}
	return nil
}

// Seal is idempotent across a crash just after commit. A successful check
// may require no changes. Never synthesize an empty commit in that case.
func (c Candidate) Seal(ctx context.Context, base string) (head, stat string, err error) {
	if err = c.Inspect(ctx, base); err != nil {
		return
	}
	tree, err := c.Tree(ctx)
	if err != nil {
		return
	}
	prior, err := Git(ctx, c.Dir, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return
	}
	if tree != prior {
		_, err = Git(ctx, c.Dir, "-c", "user.name=Moki", "-c", "user.email=moki@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "Moki candidate "+c.Branch)
		if err != nil {
			return
		}
	}
	head, err = Git(ctx, c.Dir, "rev-parse", "HEAD")
	if err != nil {
		return
	}
	if err = c.Verify(ctx, head); err != nil {
		return
	}
	stat, err = Git(ctx, c.Dir, "diff", "--no-ext-diff", "--no-textconv", "--stat", base, head)
	if err == nil && stat == "" {
		stat = "相对基线没有文件改动"
	}
	return
}
