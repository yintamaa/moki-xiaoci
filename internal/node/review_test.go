package node

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/checkout"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

func TestReadOnlyReviewReopensOnlyOriginalGitWorktree(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		if _, err := checkout.Git(ctx, dir, args...); err != nil {
			t.Fatal(args, err)
		}
	}
	git(root, "init", "-b", "main")
	git(root, "-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "base")
	ws := Workspace{Name: "project", Path: root, Worktree: true}
	n, err := New(Config{Name: "lab", DataDir: t.TempDir(), Workspaces: []Workspace{ws}}, &recHub{}, "")
	if err != nil {
		t.Fatal(err)
	}
	rt := &permissionRuntime{name: "codex", turns: make(chan agent.Spec, 4)}
	n.RegisterRuntime(rt)
	dir, err := n.prepareWorkdir(ctx, ws, "original-task")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "candidate.txt"), []byte("private worktree"), 0600); err != nil {
		t.Fatal(err)
	}
	req := TurnReq{Workspace: ws.Name, TaskID: "independent-task", Runtime: rt.name, ReviewTask: "original-task", ReadOnly: true, ResumeDir: dir, WorkspaceTarget: &workspace.Location{Path: ws.Path, Worktree: true}}
	for _, mutate := range []func(*TurnReq){
		func(q *TurnReq) { q.ReadOnly = false },
		func(q *TurnReq) { q.ReviewTask = "unrelated-task" },
		func(q *TurnReq) { q.ReviewTask = q.TaskID },
		func(q *TurnReq) { q.ResumeDir = ws.Path },
		func(q *TurnReq) { q.WorkspaceTarget = nil },
		func(q *TurnReq) { q.ResumeDir = "" },
		func(q *TurnReq) { q.Main = true },
		func(q *TurnReq) { q.SessionID = "biased" },
		func(q *TurnReq) { q.Interactive = true },
	} {
		bad := req
		mutate(&bad)
		if n.RunTurn(ctx, bad) == nil {
			t.Fatal("unsafe review dispatched")
		}
	}
	if err = n.RunTurn(ctx, req); err != nil {
		t.Fatal(err)
	}
	select {
	case spec := <-rt.turns:
		if !spec.ReadOnly || spec.Workdir != dir || spec.SessionID != "" {
			t.Fatal(spec)
		}
		if _, err = os.Stat(filepath.Join(root, "candidate.txt")); !os.IsNotExist(err) {
			t.Fatal("leaked into main")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing review")
	}
	if err = os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	req.TaskID = "retry-review"
	if n.RunTurn(ctx, req) == nil {
		t.Fatal("lost original was recreated")
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if n.RunTurn(ctx, req) == nil {
		t.Fatal("accepted a substituted directory")
	}
	git(dir, "init", "-b", "life-agent/original-task")
	git(dir, "-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "different project")
	if n.RunTurn(ctx, req) == nil {
		t.Fatal("accepted another repository's matching branch")
	}
}
