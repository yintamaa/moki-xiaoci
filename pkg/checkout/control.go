package checkout

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yintamaa/life-agent/pkg/projectfiles"
)

// Delta is computed from two complete commits, never from a diffstat, message,
// or a path supplied by a caller. Only regular, present tests can be replayed.
type Delta struct {
	Source bool     `json:"source"`
	Tests  []string `json:"tests,omitempty"`
}

func (c Candidate) Delta(ctx context.Context, base, head string) (Delta, error) {
	return c.delta(ctx, base, head, nil, nil)
}

// TestEdits reads only regular test blobs identified by the two commits.
// A requested name never becomes a filesystem path or a Git argument.
func (c Candidate) TestEdits(ctx context.Context, base, head string, files []string, inspect func(file, before, after string) error) error {
	if inspect == nil {
		return errors.New("缺少测试文件核对方法")
	}
	pending := make(map[string]bool)
	for _, f := range files {
		pending[f] = true
	}
	_, err := c.delta(ctx, base, head, nil, func(file, prev, next string) error {
		if !pending[file] {
			return nil
		}
		delete(pending, file)
		var old string
		var err error
		if prev != "" {
			old, err = Git(ctx, c.Dir, "cat-file", "blob", prev)
			if err != nil {
				return err
			}
		}
		current, err := Git(ctx, c.Dir, "cat-file", "blob", next)
		if err != nil {
			return err
		}
		return inspect(file, old, current)
	})
	if err == nil && len(pending) > 0 {
		return errors.New("测试范围与固定提交不符，请重新核对改动文件")
	}
	return err
}

func (c Candidate) delta(ctx context.Context, base, head string, modified func(string), visit func(file, prev, next string) error) (Delta, error) {
	var d Delta
	if !Version(base) || !Version(head) {
		return d, errors.New("缺少回归对照版本")
	}
	raw, err := Git(ctx, c.Dir, "diff", "--raw", "--no-abbrev", "--no-renames", "--no-ext-diff", "--no-textconv", "-z", base, head, "--")
	if err != nil {
		return d, err
	}
	for raw != "" {
		meta, rest, ok := strings.Cut(raw, "\x00")
		file, remaining, ok2 := strings.Cut(rest, "\x00")
		fields := strings.Fields(meta)
		if !ok || !ok2 || len(fields) != 5 || file == "" {
			return d, errors.New("无法完整核对改动文件")
		}
		raw = remaining
		oldFile := fields[0] == ":100644" || fields[0] == ":100755"
		newFile := fields[1] == "100644" || fields[1] == "100755"
		switch projectfiles.Class(file) {
		case "source":
			d.Source = true
			if modified != nil && oldFile && newFile && fields[4] == "M" && fields[2] != fields[3] {
				modified(file)
			}
		case "test":
			if newFile {
				if len(d.Tests) >= 100 {
					return d, errors.New("涉及超过 100 个测试文件，请按功能拆分后逐批验证")
				}
				d.Tests = append(d.Tests, file)
				if visit != nil {
					previous := fields[2]
					if !oldFile {
						previous = ""
					}
					if !Version(fields[3]) || previous != "" && !Version(previous) {
						return d, errors.New("无法核验测试文件版本")
					}
					if err := visit(file, previous, fields[3]); err != nil {
						return d, err
					}
				}
			}
		}
	}
	return d, nil
}

// Control creates a disposable repository containing exactly the base with
// the changed tests from head. No remote, linked worktree, shared index,
// uncommitted data or scripts from the host. dir must not exist. The caller
// must close the control even if starting the test fails.
type Control struct {
	Candidate
	Head     string
	Modified []string `json:"-"` // Regular implementation files with changed contents on both revisions.
	root     string
}

func (c *Control) Close() error {
	if c.root == "" {
		return nil
	}
	dir := c.root
	c.root = ""
	return os.RemoveAll(dir)
}

func (c Candidate) Control(ctx context.Context, dir, base, head string) (*Control, error) {
	if err := c.Inspect(ctx, base); err != nil {
		return nil, err
	}
	if err := c.Verify(ctx, head); err != nil {
		return nil, err
	}
	var modified []string
	d, err := c.delta(ctx, base, head, func(file string) { modified = append(modified, file) }, nil)
	if err != nil {
		return nil, err
	}
	if !d.Source || len(d.Tests) == 0 {
		return nil, errors.New("缺少可对照的实现与测试文件")
	}
	// Reserve a new parent exclusively. Never clear a pre-existing checkout.
	root := filepath.Dir(dir)
	if filepath.Base(dir) != "checkout" || filepath.Dir(root) != filepath.Dir(c.Dir) {
		return nil, errors.New("对照目录不在隔离区")
	}
	if err = os.Mkdir(root, 0700); err != nil {
		return nil, errors.New("无法创建独立对照目录，请检查磁盘和已有副本")
	}
	q := &Control{Candidate: Candidate{Dir: dir, Branch: "moki/control"}, Modified: modified, root: root}
	complete := false
	defer func() {
		if !complete {
			_ = q.Close()
		}
	}()
	cloned, err := q.Clone(ctx, c.Dir, "")
	if err != nil {
		return nil, err
	}
	if cloned != head {
		return nil, errors.New("创建对照期间候选发生变化")
	}
	if _, err = Git(ctx, dir, "restore", "--source="+base, "--worktree", "--staged", "--", ":/"); err != nil {
		return nil, err
	}
	restore := []string{"--literal-pathspecs", "restore", "--source=" + head, "--worktree", "--staged", "--"}
	if _, err = Git(ctx, dir, append(restore, d.Tests...)...); err != nil {
		return nil, err
	}
	q.Head, _, err = q.Seal(ctx, base)
	if err != nil {
		return nil, err
	}
	// Check both halves after clean/smudge and indexing, including file modes.
	paths, err := Git(ctx, dir, "diff", "--no-renames", "--no-ext-diff", "--no-textconv", "--name-only", "-z", base, q.Head, "--")
	if err != nil || !slices.Equal(strings.Split(strings.TrimSuffix(paths, "\x00"), "\x00"), d.Tests) {
		return nil, errors.New("对照副本含测试之外的变化")
	}
	diff := []string{"--literal-pathspecs", "diff", "--exit-code", "--no-renames", "--no-ext-diff", "--no-textconv", head, q.Head, "--"}
	if _, err = Git(ctx, dir, append(diff, d.Tests...)...); err != nil {
		return nil, errors.New("对照用例与候选内容不同")
	}
	complete = true
	return q, nil
}
