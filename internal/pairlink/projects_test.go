package pairlink

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/api"
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/triage"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

func projectComputer(t *testing.T, cfg node.Config, home *Hub) *Node {
	t.Helper()
	if home == nil {
		n, err := NewNode(t.Context(), cfg, "/bin/true", "", "")
		must(t, err)
		return n
	}
	local, err := node.New(cfg, nil, "/bin/true")
	must(t, err)
	n, err := home.NewEmbedded(cfg, "/bin/true", local, func(bool) {})
	must(t, err)
	return n
}

// Keep the installed tools, home directory and original sessions out of
// both the HTTP tests and the phone's second, disposable workbench.
func projectFixture(t *testing.T, h, home *Hub) (*Node, node.Config, string) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	log := filepath.Join(bin, "turns")
	t.Setenv("TURN_LOG", log)
	must(t, os.WriteFile(filepath.Join(bin, "t3"), []byte(`#!/bin/sh
case "$*" in
  "thread start --help") echo "--json --wait";;
  "--version") echo 't3 v0.1.11';;
  "project add"*) exit 0;;
  "thread list"*) echo '[{"threadId":"original","status":"idle"}]';;
  "thread start"*|"thread send"*)
    echo "$2 $PWD" >> "$TURN_LOG"
    reply=ok
    if [ "$2" = send ]; then reply=continued; fi
    while IFS= read -r line || [ -n "$line" ]; do
      case "$line" in
        *desktop186*) reply=desktop-replied;;
        *back186*) reply=phone-replied;;
      esac
    done
    printf '{"threadId":"original","runId":"turn","status":"completed","reply":"%s"}\n' "$reply";;
  *) exit 1;;
esac
`), 0700))
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	root = filepath.Join(root, "Shared")
	existing := filepath.Join(root, "existing")
	must(t, os.MkdirAll(existing, 0700))
	cfg := node.Config{Name: "studio", DataDir: t.TempDir(), ProjectFolders: node.ProjectFolders{Roots: []string{root}}, Outside: node.OutsideConfig{Disabled: true}}
	return pairProjectComputer(t, h, home, cfg), cfg, log
}

func pairProjectComputer(t *testing.T, h, home *Hub, cfg node.Config) *Node {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(h.Direct))
	t.Cleanup(ts.Close)
	n := projectComputer(t, cfg, home)
	must(t, n.act(Action{Op: "pair", Address: ts.URL, Code: h.view().Code}))
	q := h.view().Requests[0]
	must(t, h.act(Action{Op: "approve", ID: q.Key, Code: n.view().Requests[0].Verify, Workbench: home != nil}))
	must(t, n.act(Action{Op: "confirm", ID: n.view().Requests[0].Key, Code: q.Verify}))
	must(t, n.act(Action{Op: "switch", ID: h.id.ID}))
	return n
}

// Real Hub pairing, WebSocket and workbench handlers. Only the installed T3
// process is a fixture. No approval handler is registered for project changes.
func TestPairedProjectsAcrossClients(t *testing.T) {
	ctx := t.Context()
	tri, _ := triage.New(triage.Config{})
	db, err := store.Open(filepath.Join(t.TempDir(), "work.db"), tri)
	must(t, err)
	defer db.Close()
	m := work.New(db)
	defer m.Wait()
	h, err := NewHub(ctx, t.TempDir(), "hub", m.ServePairedNode)
	must(t, err)
	n, cfg, log := projectFixture(t, h, nil)
	defer func() { n.Close() }()
	root := cfg.ProjectFolders.Roots[0]
	existing := filepath.Join(root, "existing")
	ready := func() bool {
		nodes := m.Nodes(ctx)
		return len(nodes) == 1 && nodes[0].Online && !nodes[0].Local && nodes[0].ProjectAccess == "ready"
	}
	until(t, ready)
	app := api.NewServer(db, nil, nil, nil)
	defer app.Close()
	app.Auth = api.NewAuthenticator(api.AuthConfig{Tokens: []string{"fixture"}})
	app.Work = m
	web, phone := app.Handler(), app.PhoneHandler()
	call := func(client, endpoint string, body any, want int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		must(t, err)
		method := "POST"
		if body == nil {
			method = "GET"
		}
		r := httptest.NewRequest(method, "http://localhost:7788/api/"+endpoint, bytes.NewReader(data))
		r.RemoteAddr = "127.0.0.1:10001"
		r.Header.Set("X-Lifeagent-Admin", "1")
		r.Header.Set("Origin", "http://localhost:7788")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		switch client {
		case "phone", "ios", "android":
			r.Header.Del("Origin")
			r.Header.Del("Sec-Fetch-Site")
			if client == "ios" {
				r.Header.Set("User-Agent", "LifeAgentIOS/0.4")
			}
			phone(client != "phone", w, r)
		default:
			if client == "remote" {
				r.RemoteAddr = "192.0.2.1:10001"
				r.Header.Set("Authorization", "Bearer fixture")
			}
			if client == "cross" {
				r.Header.Set("Origin", "https://invalid.example")
			}
			if client == "no-header" {
				r.Header.Del("X-Lifeagent-Admin")
			}
			web.ServeHTTP(w, r)
		}
		if w.Code != want {
			t.Fatalf("%s %s status %d want %d %s", client, endpoint, w.Code, want, w.Body.String())
		}
		if out != nil {
			must(t, json.Unmarshal(w.Body.Bytes(), out))
		}
	}
	type fields = map[string]any
	const projects = "nodes/projects"
	browse := fields{"node": "studio", "action": "browse"}
	var page workspace.Page
	for _, client := range []string{"cross", "no-header", "phone"} {
		call(client, projects, browse, 403, nil)
	}
	for _, client := range []string{"web", "remote", "android", "ios"} {
		call(client, projects, browse, 200, &page)
		if len(page.Folders) != 2 || page.Folders[1].Path != root {
			t.Fatal(client, page)
		}
	}
	disk := fields{"node": "studio", "action": "browse", "disk": true}
	for _, client := range []string{"cross", "no-header", "phone", "remote"} {
		call(client, projects, disk, 403, nil)
	}
	for _, client := range []string{"web", "android", "ios"} {
		var locations workspace.Page
		call(client, projects, disk, 200, &locations)
		if !locations.Disk || len(locations.Folders) != 1 || locations.Folders[0].Path != root {
			t.Fatal("ignored disk scope or explicit roots", locations)
		}
	}
	disk["path"] = filepath.Dir(root)
	call("ios", projects, disk, 409, nil)
	managed := page.Folders[0].Path
	browse["path"] = filepath.Dir(root)
	call("ios", projects, browse, 409, nil)
	browse["path"] = root
	call("android", projects, browse, 200, &page)
	if len(page.Folders) != 1 || page.Folders[0].Path != existing {
		t.Fatal(page)
	}
	var status work.NodeStatus
	bind := fields{"node": "studio", "action": "bind", "disk": true, "name": "old", "path": existing}
	call("phone", projects, bind, 403, nil)
	call("remote", projects, bind, 403, nil)
	call("ios", projects, bind, 200, &status)
	if status.Local || len(status.Info.Workspaces) != 1 || status.Info.Workspaces[0].Path != existing {
		t.Fatal(status)
	}
	create := fields{"node": "studio", "action": "create", "name": "new", "path": managed}
	call("phone", projects, create, 403, nil)
	for _, client := range []string{"android", "web"} {
		call(client, projects, create, 200, &status)
		if len(status.Info.Workspaces) != 2 || status.WorkspaceAccess != "" {
			t.Fatal("unexpected registration", status)
		}
	}
	create["path"] = root
	call("web", projects, create, 409, nil)
	if _, err = os.Stat(filepath.Join(root, "new")); !os.IsNotExist(err) {
		t.Fatal("created directory before detecting name collision")
	}
	folder := filepath.Join(managed, "new")
	var key string
	for _, tool := range status.Info.Tools {
		if tool.Name == "t3" {
			key = tool.Keys["new"]
		}
	}
	if key == "" {
		t.Fatal("no project-bound tool", status.Info.Tools)
	}
	activate := fields{"node": "studio", "workspace": "new", "runtime": "t3", "key": key, "action": "enable"}
	call("phone", "nodes/tools", activate, 403, nil)
	activate["workspace"] = "old"
	call("android", "nodes/tools", activate, 409, nil)
	activate["workspace"] = "new"
	var info node.Info
	call("remote", "nodes/tools", activate, 200, &info)
	if len(info.Runtimes) != 1 || !info.Runtimes[0].Available("new") || info.Runtimes[0].Available("old") {
		t.Fatal(info)
	}
	if _, err = m.SessionModels(ctx, "studio", "new", "t3"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("tool selection started a session")
	}
	first := work.CreateReq{Node: "studio", Workspace: "new", Runtime: "t3", Instruction: "hello", WorkspaceTarget: &workspace.Location{Path: folder}}
	var task store.Task
	call("ios", "tasks", first, 201, &task)
	expect := "ok"
	idle := func() bool {
		s, err := db.GetTask(ctx, task.ID)
		must(t, err)
		if s.Status == store.TaskFailed || s.PendingApprovals > 0 {
			t.Fatal("unexpected turn outcome", s)
		}
		return s.Status == store.TaskIdle && s.SessionID == "original" && s.Result == expect
	}
	until(t, idle)
	n.Close()
	until(t, func() bool { return !ready() })
	call("web", projects, browse, 409, nil)
	n, err = NewNode(ctx, cfg, "/bin/true", "", "")
	must(t, err)
	until(t, ready)
	expect = "continued"
	call("android", "tasks/"+task.ID+"/input", fields{"text": "again"}, 204, nil)
	until(t, idle)
	// A normally paired phone can continue the shared session without the
	// project or tool management rights denied to this client above.
	expect = "phone-replied"
	call("phone", "tasks/"+task.ID+"/input", fields{"text": "back186"}, 204, nil)
	until(t, idle)
	data, err := os.ReadFile(log)
	must(t, err)
	if string(data) != "start "+folder+"\n"+strings.Repeat("send "+folder+"\n", 2) {
		t.Fatal("wrong working directory or thread", string(data))
	}
	if len(h.view().Requests) != 0 || len(n.view().Requests) != 0 {
		t.Fatal("another device approval was requested")
	}
}
