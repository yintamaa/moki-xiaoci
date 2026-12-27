package work

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

func TestReconnectedWorkspaceKeepsOriginalTarget(t *testing.T) {
	ctx := t.Context()
	live := &liveLocalRuntime{make(chan agent.Spec, 8), make(chan string, 2), make(chan struct{}), make(chan struct{})}
	r := newLocalRig(t, live)
	// A preset or legacy client sends just the name on the first turn.
	task, err := r.m.Create(ctx, CreateReq{Node: "desktop", Workspace: "repo", Runtime: "codex", Instruction: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	first := waitStatus(t, r.m.store, task.ID, store.TaskIdle)
	<-live.started
	r.close()
	r.open()
	original, err := r.m.link("desktop")
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.m.store.TaskEvents(ctx, task.ID, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []node.WorkspaceInfo{
		{Name: "repo", Path: t.TempDir()},
		{Name: "repo", Path: first.Workdir, Worktree: true},
		{Name: "renamed", Path: first.Workdir},
	} {
		r.m.register(&remoteLink{name: "desktop", info: node.Info{Workspaces: []node.WorkspaceInfo{changed}}})
		if err := r.m.Continue(ctx, task.ID, "stay in the original project"); !errors.Is(err, workspace.ErrMoved) {
			t.Fatalf("changed workspace accepted: %+v %v", changed, err)
		}
	}
	after, err := r.m.store.TaskEvents(ctx, task.ID, 0, 500)
	if err != nil || len(after) != len(before) || len(live.started) != 0 {
		t.Fatalf("wrong project received input: %d -> %d, %v", len(before), len(after), err)
	}
	old, err := r.m.store.GetTask(ctx, task.ID)
	if err != nil || old.WorkspaceTarget == nil || !old.WorkspaceTarget.Matches(first.Workdir, false) ||
		old.Workdir != first.Workdir || old.SessionID != first.SessionID || old.Status != store.TaskIdle {
		t.Fatalf("original binding changed: %+v %v", old, err)
	}
	r.m.register(original)
	if err := r.m.Continue(ctx, task.ID, "back"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, r.m.store, task.ID, store.TaskIdle)
	if s := <-live.started; s.SessionID != first.SessionID || s.Workdir != first.Workdir {
		t.Fatal("did not resume the original directory and native session")
	}
}

func TestLocalWorkspaceTargetAcrossReconnect(t *testing.T) {
	ctx := t.Context()
	live := &liveLocalRuntime{make(chan agent.Spec, 8), make(chan string, 2), make(chan struct{}), make(chan struct{})}
	r := newLocalRig(t, live)
	project, err := workspace.Inspect(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	project.Name = "other"
	if _, err := r.m.AddWorkspace(ctx, "desktop", project); err != nil {
		t.Fatal(err)
	}
	req := CreateReq{Node: "desktop", Workspace: project.Name, Runtime: "codex", Instruction: "hello"}
	for _, bad := range []workspace.Location{{Path: filepath.Join(project.Path, "sub")}, {Path: project.Path, Worktree: true}} {
		req.WorkspaceTarget = &bad
		if task, err := r.m.Create(ctx, req); err == nil || task.ID != "" {
			t.Fatal("stored changed target", task, err)
		}
	}
	if tasks, err := r.m.store.TasksByOrigin(ctx, "", 10, ""); err != nil || len(tasks) != 0 {
		t.Fatal(tasks, err)
	}
	req.WorkspaceTarget = &project.Location
	task, err := r.m.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	first := waitStatus(t, r.m.store, task.ID, store.TaskIdle)
	if s := <-live.started; s.Workdir != project.Path || first.Workspace != "other" || first.SessionID == "" {
		t.Fatal("wrong folder", s.Workdir, first)
	}
	r.close()
	r.open()
	if len(r.m.Nodes(ctx)[0].Info.Workspaces) != 2 {
		t.Fatal("reconnect lost project")
	}
	if err := r.m.Continue(ctx, task.ID, "again"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, r.m.store, task.ID, store.TaskIdle)
	if s := <-live.started; s.SessionID != first.SessionID || s.Workdir != project.Path {
		t.Fatal("changed thread", s.Workdir)
	}
}
