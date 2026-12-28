package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

type desktopTransport func(*http.Request) (*http.Response, error)

func TestSleepingComputerIsVisibleButHasNoExecutionAccess(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	s.PairedComputers = func() []string { return []string{"second"} }
	// The shared page can reconnect before this computer's executor. Its
	// identity is still known on that desktop, never inferred on a phone.
	for _, client := range []string{"other", "second", "android", "ios"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://localhost/api/nodes", nil)
		switch client {
		case "android", "ios":
			s.PhoneHandler()(client == "ios", w, r)
		default:
			s.DesktopHandler().ServeHTTP(w, r.WithContext(workbench.WithComputer(r.Context(), client)))
		}
		var nodes []map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &nodes) != nil || len(nodes) != 1 {
			t.Fatalf("unexpected list: %d %s", w.Code, w.Body)
		}
		row := nodes[0]
		if row["name"] != "second" || row["online"] != false || row["paired"] != true {
			t.Fatal(row)
		}
		if here, ok := row["this_computer"]; ok != (client == "second") || ok && here != true {
			t.Fatalf("wrong computer on %s: %v", client, row)
		}
		for _, key := range []string{"last_seen", "info", "workspace_access", "project_access", "project_tools", "workspace_host"} {
			if _, ok := row[key]; ok {
				t.Fatalf("invented %s on a registration: %v", key, row)
			}
		}
	}
	if len(s.Work.Nodes(t.Context())) != 0 {
		t.Fatal("display-only registration became a dispatch target")
	}
	live := []work.NodeStatus{
		{Name: "connected", Online: true, Paired: true},
		{Name: "disconnected", Paired: true, LastSeen: time.Now()},
		{Name: "legacy"},
		{Name: "local", Online: true, Local: true},
		{Name: "revoked", Paired: true},
	}
	out := withPairedComputers(live, []string{"connected", "disconnected", "absent", "absent", ""})
	if len(out) != 5 || out[0].Name != "absent" || !out[0].Paired || !out[1].Online ||
		out[2].LastSeen.IsZero() || out[3].Paired || !out[4].Local {
		t.Fatalf("new, stale or duplicate registration: %+v", out)
	}
}

func (f desktopTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func desktopReply(status int, data any) *http.Response {
	w := httptest.NewRecorder()
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
	return w.Result()
}

func TestDesktopBrowserScope(t *testing.T) {
	srv, _, _ := setup(t)
	srv.Static = fstest.MapFS{"index.html": {Data: []byte("local UI")}}
	srv.WorkspaceName = func() string { return "Laptop" }
	active := workbench.Remote("primary", "Studio", false)
	other := workbench.Remote("second", "Study", false)
	forwarded := 0
	front := srv.Browser(desktopTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/desktop-target", "/desktop-status":
			if r.Header.Get("X-Lifeagent-Admin") != "1" {
				t.Fatal("missing local request marker")
			}
			v := active
			if r.URL.Path == "/desktop-status" {
				v.State = workbench.Ready
			}
			return desktopReply(200, v), nil
		case active.Href + "api/device/info", active.Href + "api/tasks":
			forwarded++
			return desktopReply(200, "Studio"), nil
		default:
			t.Fatalf("sent unrelated route to panel: %s", r.URL)
			return nil, nil
		}
	}))
	for _, tc := range []struct {
		method, path, site, origin, ref, contains string
		code                                      int
		forward                                   bool
	}{
		{"GET", "/", "", "", "", "", 307, false},
		{"GET", "/?local=1", "", "", "", "local UI", 200, false},
		{"GET", "/?access_token=local", "", "", "", "local UI", 200, false},
		{"GET", "/api/desktop-workspace", "same-origin", "", active.Href, `"localName":"Laptop"`, 200, false},
		{"GET", "/api/desktop-workspace", "cross-site", "", "", "", 403, false},
		{"GET", active.Href, "none", "", "", "local UI", 200, false},
		{"GET", active.Href + "api/device/info", "same-origin", "", active.Href, "Studio", 200, true},
		{"GET", "/api/device/info", "same-origin", "", "/", "Laptop", 200, false},
		{"GET", "/api/device/info", "same-origin", "", active.Href, "", 409, false},
		{"POST", "/api/tasks", "same-origin", "http://localhost:7788", active.Href, "", 409, false},
		{"POST", active.Href + "api/tasks", "same-origin", "http://localhost:7788", other.Href, "", 409, false},
		{"GET", other.Href, "same-origin", "", active.Href, "local UI", 200, false},
		{"POST", active.Href + "api/tasks", "", "", "", "", 403, false},
		{"POST", active.Href + "api/tasks", "same-origin", "", "", "", 403, false},
		{"POST", active.Href + "api/tasks", "cross-site", "https://example.org", "", "", 403, false},
		{"POST", active.Href + "api/tasks", "same-origin", "http://localhost:7788", active.Href, "Studio", 200, true},
		{"GET", "/desk/old/api/device/info", "", "", "", "", 404, false},
	} {
		before := forwarded
		r := httptest.NewRequest(tc.method, "http://localhost:7788"+tc.path, nil)
		r.RemoteAddr = "127.0.0.1:45000"
		r.Header.Set("Sec-Fetch-Site", tc.site)
		r.Header.Set("Origin", tc.origin)
		if tc.ref != "" {
			r.Header.Set("Referer", "http://localhost:7788"+tc.ref)
		}
		w := httptest.NewRecorder()
		front.ServeHTTP(w, r)
		if w.Code != tc.code || (forwarded > before) != tc.forward || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%+v: code=%d forwarded=%t body=%s", tc, w.Code, forwarded > before, w.Body)
		}
		if tc.code == 307 && w.Header().Get("Location") != active.Href+"#/today" {
			t.Error("wrong default destination")
		}
	}
	active.TasksOnly = true
	req := httptest.NewRequest("GET", "http://localhost:7788/", nil)
	req.RemoteAddr = "127.0.0.1:45000"
	w := httptest.NewRecorder()
	front.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "local UI" {
		t.Error("tasks-only mode should reopen the local workbench")
	}
}

func TestDesktopOldResident(t *testing.T) {
	v := workbench.Remote("saved", "Studio", false)
	old := desktopTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/desktop-status", "/desktop-target":
			return desktopReply(404, nil), nil
		case "/api/this-node":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
				`{"Name":"Laptop","Active":"saved","Peers":[{"ID":"saved","Name":"Studio"}]}`))}, nil
		}
		return nil, errors.New("unexpected panel route")
	})
	for _, check := range []bool{false, true} {
		got, err := desktopTarget(t.Context(), old, check)
		if err != nil || got.State != workbench.Unsupported || !got.RestartLocal || got.Scope != v.Scope ||
			got.ComputerName != "Laptop" || got.Href != v.Href {
			t.Errorf("old resident: %+v, %v", got, err)
		}
	}
	broken := desktopTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("down") })
	if _, err := desktopTarget(t.Context(), broken, true); err == nil {
		t.Fatal("unreachable computer reported as local")
	}
}

func TestDesktopGrantKeepsLocalSettingsPrivate(t *testing.T) {
	srv, _, _ := setup(t)
	srv.WorkspaceName = func() string { return "Studio" }
	srv.WorkspaceScope = func() string { return "local-scope" }
	h := srv.DesktopHandler()
	for _, test := range []struct {
		path, marker string
		code         int
	}{
		{"/api/node", "1", 404}, {"/api/device/connect", "1", 404},
		{"/api/connections", "", 403}, {"/api/connections", "1", 200},
		{"/api/device/info", "", 200},
	} {
		r := httptest.NewRequest("GET", "http://localhost:7788"+test.path, nil)
		r.RemoteAddr = "127.0.0.1:4567"
		r.Header.Set("X-Lifeagent-Admin", test.marker)
		r.Header.Set("User-Agent", "LifeAgentIOS/0.1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.code {
			t.Errorf("GET %s with marker %s => %d", test.path, test.marker, w.Code)
		}
		if test.path == "/api/device/info" {
			body := w.Body.String()
			if !strings.Contains(body, `"user":"desktop"`) || !strings.Contains(body, `"pairing":false`) ||
				!strings.Contains(body, `"manage":true`) || !strings.Contains(body, "Studio") ||
				strings.Contains(body, "local-scope") {
				t.Errorf("unexpected permissions: %s", body)
			}
		}
	}
}

func TestDesktopUnavailableStaysOutOfLocalData(t *testing.T) {
	s, _, _ := setup(t)
	h := s.Browser(desktopTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("panel unavailable")
	}))
	req := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost:7788"+path, nil)
		r.RemoteAddr = "127.0.0.1:4545"
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Origin", "http://localhost:7788")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := req("GET", "/")
	if w.Code != 503 || !strings.Contains(w.Body.String(), "/?local=1") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("bad recovery: %d %s", w.Code, w.Body)
	}
	s.Static = fstest.MapFS{"index.html": {Data: []byte("recovery capable local UI")}}
	w = req("GET", "/")
	if w.Code != 503 || !strings.Contains(w.Body.String(), "recovery capable") {
		t.Error("missing recovery UI")
	}
	if w := req("GET", "/api/desktop-workspace"); w.Code != 503 {
		t.Errorf("selector returned HTTP %d", w.Code)
	}
	w = req("POST", workbench.Remote("primary", "studio", false).Href+"api/tasks")
	if w.Code != 502 || !strings.Contains(w.Body.String(), `"unconfirmed":true`) {
		t.Errorf("unexpected missing receipt %d %s", w.Code, w.Body)
	}
}

func TestExecutionLabelsAndApprovalsAcrossClients(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	s.ComputerLabel = func(name string) (string, bool) {
		if name == "local" {
			return "Studio", true
		}
		return "Second", false
	}
	for _, machine := range []string{"local", "node-second"} {
		task := store.Task{ID: "task-" + machine, Title: "Review", Status: store.TaskRunning, Runtime: "codex", Node: machine, Workspace: "same-project"}
		if machine == "node-second" {
			task.Team = &store.Team{Role: store.TeamMain}
			if err := db.SetCursor(t.Context(), "assistant", "main", task.ID); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.CreateTask(t.Context(), task); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateApproval(t.Context(), store.Approval{ID: "check-" + machine, TaskID: task.ID, Tool: "Bash", Input: "pwd", ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, client := range []string{"local", "node-second", "android", "ios"} {
		t.Run(client, func(t *testing.T) {
			get := func(path string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("GET", "http://localhost:7788"+path, nil)
				r.Header.Set("X-Lifeagent-Computer", "local") // never trusted
				w := httptest.NewRecorder()
				switch client {
				case "local":
					r.RemoteAddr = "127.0.0.1:4567"
					s.Handler().ServeHTTP(w, r)
				case "node-second":
					s.DesktopHandler().ServeHTTP(w, r.WithContext(workbench.WithComputer(r.Context(), client)))
				default:
					if client == "ios" {
						r.Header.Set("User-Agent", "LifeAgentIOS/0.4")
					}
					s.PhoneHandler()(client == "ios", w, r)
				}
				return w
			}
			type labeledApproval struct {
				store.Approval
				computerView
			}
			var items []labeledApproval
			w := get("/api/approvals?pending=1")
			if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil || len(items) != 2 {
				t.Fatalf("approval origin list: %s %v", w.Body, err)
			}
			var state struct{ Approvals []labeledApproval }
			w = get("/api/assistant")
			if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || len(state.Approvals) != 1 || state.Approvals[0].ID != "check-node-second" {
				t.Fatalf("assistant approval: %d %s %v", w.Code, w.Body, err)
			}
			items = append(items, state.Approvals...)
			for _, a := range items {
				label := "Second"
				if a.Node == "local" {
					label = "Studio"
				}
				if a.TaskTitle != "Review" || a.TaskID != "task-"+a.Node || a.Workspace != "same-project" || a.DisplayName != label ||
					a.ThisComputer != (client == a.Node) || a.WorkspaceHost != (a.Node == "local") {
					t.Errorf("wrong approval target: %+v", a)
				}
			}
		})
	}

	// The target must survive the whole decision, including an offline retry
	// and the conflicting decision of a different device.
	h := s.Handler()
	for _, code := range []int{http.StatusGone, http.StatusOK, http.StatusConflict} {
		if code == http.StatusOK {
			s.Work.Attach(&decisionLink{})
		}
		w := do(h, "POST", "http://localhost:7788/api/approvals/check-local", `{"allow":false}`, nil)
		var answer struct {
			computerView
			Approval computerView `json:"approval"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != code {
			t.Fatalf("decision %d: %d %s %v", code, w.Code, w.Body, err)
		}
		origin := answer.computerView
		if code != http.StatusOK {
			origin = answer.Approval
		}
		if origin.DisplayName != "Studio" || !origin.ThisComputer || !origin.WorkspaceHost {
			t.Errorf("decision %d lost its target: %s", code, w.Body)
		}
	}
}

type decisionLink struct{ work.NodeLink }

func (*decisionLink) Name() string                                       { return "local" }
func (*decisionLink) Decide(context.Context, string, bool, string) error { return nil }

func TestSecondaryPhoneGetsAHintNotTheSharedWorkspace(t *testing.T) {
	s, _, _ := setup(t)
	s.WorkspaceName = func() string { return "Laptop" }
	v := workbench.Remote("primary", "private hostname", false)
	v.SharedName = "Studio"
	calls := 0
	s.SetDesktopPanel(desktopTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/desktop-target" {
			t.Error("phone tried to contact another computer")
		}
		return desktopReply(200, v), nil
	}))
	info := func(attachPhone, manage bool) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://localhost/api/device/info", nil)
		if attachPhone {
			s.PhoneHandler()(manage, w, r)
		} else {
			s.DesktopHandler().ServeHTTP(w, r)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		body := w.Body.String()
		if strings.Contains(body, "private hostname") || strings.Contains(body, "/desk/") || (v.Scope != "" && strings.Contains(body, v.Scope)) {
			t.Error("unexpected information on the paired phone")
		}
		return body
	}
	if strings.Contains(info(false, false), "Elsewhere") || calls != 0 {
		t.Error("shared desktop should not see a second hop")
	}
	for _, manage := range []bool{true, false} {
		body := info(true, manage)
		if !strings.Contains(body, `"receivesElsewhere":true`) || !strings.Contains(body, `"workspace":"Laptop"`) ||
			!strings.Contains(body, `"sharedWorkspaceName":"Studio"`) || (strings.Contains(body, `"manage":true`)) != manage {
			t.Error(body)
		}
	}
	v.SharedName = ""
	if strings.Contains(info(true, true), "sharedWorkspaceName") {
		t.Error("made up another computer's name")
	}
	v.State = workbench.Revoked
	if strings.Contains(info(true, true), "receivesElsewhere") {
		t.Error("phone still claims this computer is taking tasks after revocation")
	}
	v = workbench.Destination{State: workbench.Local}
	if strings.Contains(info(true, false), "receivesElsewhere") {
		t.Error("stale secondary computer hint")
	}
}

func TestSecondaryDesktopCheckStaysLocal(t *testing.T) {
	srv, _, _ := setup(t)
	if shared, err := srv.UsesSharedDesktop(t.Context()); shared || err != nil {
		t.Fatal(shared, err)
	}
	for _, tc := range []struct{ local, only, down bool }{
		{local: true}, {only: true}, {down: true}, {},
	} {
		srv.SetDesktopPanel(desktopTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/desktop-target" {
				t.Fatalf("unexpected remote probe %s", r.URL.Path)
			}
			if tc.down {
				return nil, errors.New("unavailable")
			}
			v := workbench.Remote("workbench", "private-name", tc.only)
			if tc.local {
				v = workbench.Destination{State: workbench.Local}
			}
			return desktopReply(200, v), nil
		}))
		shared, err := srv.UsesSharedDesktop(t.Context())
		if shared != (!tc.local && !tc.only && !tc.down) || (err != nil) != tc.down {
			t.Fatalf("status %+v = %v %v", tc, shared, err)
		}
	}
}
