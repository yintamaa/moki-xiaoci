package node

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/pkg/checkout"
	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

func TestManagedReadOnlyClaudeSeesVerifiedArtifact(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		v, err := checkout.Git(ctx, root, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return v
	}
	git("init", "-b", "main")
	git("-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "base")
	n := &Node{cfg: Config{Name: "lab", DataDir: t.TempDir(), Workspaces: []Workspace{{Name: "repo", Path: root, Worktree: true}}}}
	q := ManagedRequest{Target: managed.Target{Node: "lab", Workspace: "repo", Path: root, Worktree: true},
		ID: "mj-123456789abcdefghijkl", Mode: managed.Git, Base: git("rev-parse", "HEAD"), Action: managed.Prepare}
	p, err := n.ManagedCheckout(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	req := TurnReq{Managed: &q, ReadOnly: true, Runtime: "claude-code", TaskID: "managed-review", ResumeDir: ManagedMarker,
		Workspace: "repo", WorkspaceTarget: &workspace.Location{Path: root, Worktree: true}, Prompt: "原始标准"}
	bind := func(r TurnReq, wantDiff bool) {
		t.Helper()
		if err := n.bindManaged(ctx, &r); err != nil || strings.Contains(r.Prompt, "git diff") != wantDiff || !strings.HasSuffix(r.Prompt, req.Prompt) || r.DeliveryDir != p.Directory {
			t.Fatalf("diff=%v, prompt=%q, err=%v", wantDiff, r.Prompt, err)
		}
		if wantDiff && !strings.Contains(r.Prompt, "+verified change") {
			t.Fatal("missing candidate patch")
		}
	}
	bind(req, false) // planner has no candidate
	change := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(p.Directory, "artifact.txt"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	freeze := func() {
		t.Helper()
		q.Action = managed.Freeze
		r, err := n.ManagedCheckout(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		q.Action, q.Head = "agent", r.Head
	}
	change("verified change\n")
	freeze()
	bind(req, true)
	other := req
	other.ReadOnly = false
	bind(other, false)
	other = req
	other.Runtime = "codex"
	bind(other, false)
	change("different change")
	other = req
	if n.bindManaged(ctx, &other) == nil {
		t.Fatal("changed candidate")
	}
	change(strings.Repeat("more changes\n", 5000))
	freeze()
	other = req
	if err := n.bindManaged(ctx, &other); err == nil || !strings.Contains(err.Error(), "拆分") {
		t.Fatalf("truncated patch accepted: %v", err)
	}
}

func TestManagedConfinesReportsToAuthorizedWorkspace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	n := &Node{cfg: Config{Name: "local", DataDir: t.TempDir(), Workspaces: []Workspace{{Name: "photos", Path: dir}}}}
	q := ManagedRequest{Mode: managed.Report, Action: "inspect", ID: "mj-123456789abcdefghijkl", Target: managed.Target{Node: "local", Workspace: "photos", Path: dir}}
	req := TurnReq{Managed: &q, ReadOnly: true, TaskID: "managed-valid", ResumeDir: ManagedMarker, Workspace: "photos", WorkspaceTarget: &workspace.Location{Path: dir}}
	for _, edit := range []func(*TurnReq){
		func(r *TurnReq) { r.ReadOnly = false },
		func(r *TurnReq) { r.ResumeDir = "" },
		func(r *TurnReq) { r.WorkspaceTarget = nil },
		func(r *TurnReq) { r.WorkspaceTarget = &workspace.Location{Path: dir, Worktree: true} },
		func(r *TurnReq) { r.DeliveryDir = dir },
		func(r *TurnReq) { r.TaskID = "regular" },
		func(r *TurnReq) { r.SessionID = "existing" },
		func(r *TurnReq) { r.Interactive = true },
	} {
		unsafe := req
		edit(&unsafe)
		if n.bindManaged(ctx, &unsafe) == nil {
			t.Fatal("accepted an unrelated task or unsafe option")
		}
	}
	good := req
	if err := n.bindManaged(ctx, &good); err != nil || good.ResumeDir != "" || good.DeliveryDir != dir {
		t.Fatal(good, err)
	}
	bad := q
	bad.ID = "../outside"
	if _, err := n.ManagedCheckout(ctx, bad); err == nil {
		t.Fatal("invalid job id")
	}
	bad = q
	bad.Target.Path = t.TempDir()
	if _, err := n.ManagedCheckout(ctx, bad); !errors.Is(err, workspace.ErrMoved) {
		t.Fatal("moved project", err)
	}
	params, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{node: n}
	n.hub = c
	if _, err := c.handleManaged(ctx, Frame{Params: params}); err == nil {
		t.Fatal("unpaired client")
	}
	if n.bindManaged(ctx, &req) == nil {
		t.Fatal("unpaired turn")
	}
	c.local = true
	if _, err := c.handleManaged(ctx, Frame{Params: params}); err != nil {
		t.Fatal(err)
	}
	n.cfg.ProjectFolders.Disabled = true
	if _, err := c.handleManaged(ctx, Frame{Params: params}); err == nil {
		t.Fatal("ignored disabled project folders")
	}
}
