package node

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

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
