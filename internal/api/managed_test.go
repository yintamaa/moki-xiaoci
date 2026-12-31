package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/managed"
)

// Exercise the same handlers reached by the two paired shells, including
// rejecting a stale confirmation after an action on another device.
func TestManagedWorkbenchAndPhoneGrants(t *testing.T) {
	server, db, _ := setup(t)
	server.Auth = NewAuthenticator(AuthConfig{})
	server.Work = work.New(db)
	dir := t.TempDir()
	executor, err := node.New(node.Config{Name: "local", DataDir: t.TempDir(), Workspaces: []node.Workspace{{Name: "demo", Path: dir}}}, server.Work, "")
	if err != nil {
		t.Fatal(err)
	}
	executor.RegisterRuntime(&flowRuntime{})
	server.Work.Attach(work.LocalLink{N: executor})
	web, phone := server.Handler(), server.PhoneHandler()
	call := func(client, path string, body any, manage bool, want int, out any) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		method := http.MethodPost
		if body == nil {
			method = http.MethodGet
			b = nil
		}
		req := httptest.NewRequest(method, "http://localhost:7788/api/managed"+path, bytes.NewReader(b))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Origin", "http://localhost:7788")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "same-browser-command")
		if client != "web" || manage {
			req.Header.Set("X-Lifeagent-Admin", "1")
		}
		rec := httptest.NewRecorder()
		switch client {
		case "web":
			web.ServeHTTP(rec, req)
		case "android", "ios":
			if client == "ios" {
				req.Header.Set("User-Agent", "LifeAgentIOS/0.1")
			} else {
				req.Header.Set("User-Agent", "LifeAgentAndroid/0.1")
			}
			phone(manage, rec, req)
		}
		if rec.Code != want {
			t.Fatalf("%s %s %s: got %d, want %d: %s", client, method, path, rec.Code, want, rec.Body.String())
		}
		if out != nil {
			if err = json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var board struct {
		Targets   []work.ManagedTarget `json:"targets"`
		Manage    bool                 `json:"can_manage"`
		Knowledge bool                 `json:"knowledge_preview"`
		Runs      []managed.Card       `json:"runs"`
	}
	call("web", "", nil, true, 200, &board)
	if len(board.Targets) != 1 || !board.Manage || !board.Knowledge {
		t.Fatal(board)
	}
	for _, c := range []string{"android", "ios"} {
		for _, allowed := range []bool{false, true} {
			var view struct {
				Manage *bool `json:"can_manage"`
			}
			call(c, "", nil, allowed, 200, &view)
			if view.Manage == nil || *view.Manage != allowed {
				t.Fatalf("%s dashboard did not reflect the paired grant %v", c, allowed)
			}
		}
	}
	p := managed.Project{Name: "Demo", Mode: managed.Report, Target: board.Targets[0].Target, Memory: "project-only", Reviewer: "claude-code", Worker: "claude-code"}
	for _, c := range []string{"web", "android", "ios"} {
		call(c, "/projects/check", p, false, 403, nil)
		call(c, "/projects/check", p, true, 200, nil)
		call(c, "/projects", p, false, 403, nil)
		call(c, "/projects", map[string]string{"executable": "/bin/true"}, true, 400, nil)
	}
	if ps, err := db.ManagedProjects(t.Context()); err != nil || len(ps) != 0 {
		t.Fatal("dry run persisted a project", err)
	}
	original := p
	call("android", "/projects", p, true, 200, &p)
	if p.Revision != 1 || !strings.HasPrefix(p.ID, "mp-") {
		t.Fatal(p)
	}
	var replay managed.Project
	call("web", "/projects", original, true, 200, &replay)
	if p != replay {
		t.Fatal("project save created a duplicate")
	}
	moved := p
	moved.Path = t.TempDir()
	call("ios", "/projects", moved, true, 400, nil)
	q := work.ManagedBatch{ProjectID: p.ID, Revision: p.Revision, Demands: []managed.Demand{{Goal: "Check", Criteria: "Evidence"}}}
	var v work.ManagedPreview
	call("ios", "/preview", q, true, 200, &v)
	call("web", "/runs", q, true, 400, nil)
	if v.Knowledge != nil {
		t.Fatal("unaware client")
	}
	k, err := db.SaveKnowledge(t.Context(), store.Knowledge{Title: "Evidence", Body: "Sample note", Project: p.Workspace, Kind: "知识", State: "active"})
	if err != nil {
		t.Fatal(err)
	}
	q.WithKnowledge = true
	for _, c := range []string{"web", "android", "ios"} {
		call(c, "/preview", q, false, 403, nil)
		call(c, "/preview", q, true, 200, &v)
		if len(v.Knowledge) != 1 || len(v.Knowledge[0]) != 1 || v.Knowledge[0][0].ID != k.ID {
			t.Fatal("missing project note", c, v)
		}
	}
	q.Fingerprint = v.Fingerprint
	q.Selected = [][]string{{"other"}}
	var rejected struct {
		Repreview bool `json:"repreview"`
	}
	call("android", "/runs", q, true, 409, &rejected)
	if !rejected.Repreview {
		t.Fatal("stale knowledge must allow a fresh preview")
	}
	q.Selected = [][]string{{k.ID}}
	var runs []managed.Card
	call("web", "/runs", q, true, 200, &runs)
	if len(runs) != 1 {
		t.Fatal(runs)
	}
	path := "/runs/" + runs[0].ID
	var r managed.Run
	call("ios", path, nil, false, 200, &r)
	if r.Project != p || r.ID != runs[0].ID || len(r.Knowledge) != 1 || r.Knowledge[0].Text != k.Body {
		t.Fatal(r)
	}
	cmd := managed.Command{Action: "pause", Revision: r.Revision}
	call("android", path, cmd, false, 403, nil)
	call("android", path, cmd, true, 200, &r)
	if r.State != managed.Paused {
		t.Fatal(r.State)
	}
	call("ios", path, cmd, true, 409, nil)
	call("web", path, managed.Command{Revision: r.Revision, Action: "accept"}, true, 409, nil)
	call("ios", path, managed.Command{Revision: r.Revision, Action: "stop"}, true, 200, &r)
	call("web", path, managed.Command{Revision: r.Revision, Action: "resume"}, true, 409, nil)
	call("android", "/runs", q, true, 200, &runs)
	if len(runs) != 1 || runs[0].State != managed.Stopped {
		t.Fatal("replay restarted work")
	}
	call("ios", "", nil, false, 200, &board)
	if board.Manage || len(board.Runs) != 1 || board.Runs[0].State != managed.Stopped {
		t.Fatal(board)
	}
}
