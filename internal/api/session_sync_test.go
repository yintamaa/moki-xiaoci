package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

type testUpdate struct {
	Cursor string            `json:"cursor"`
	Base   string            `json:"base"`
	Items  []json.RawMessage `json:"items"`
}

func readUpdate(t *testing.T, h http.Handler, path string) testUpdate {
	t.Helper()
	w := do(h, "GET", path, "", nil)
	var r testUpdate
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.Cursor == "" || r.Items == nil || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	return r
}

func TestTaskFeedDetailsAndDelta(t *testing.T) {
	srv, db, _ := setup(t)
	srv.Work = work.New(db)
	h := srv.Handler()
	ctx := t.Context()
	body := strings.Repeat("正文🐋", 2000)
	plan := &store.Team{Role: store.TeamLead, Phase: store.PhasePlanReady, Round: 2, Plan: &store.TeamPlan{Summary: "plan-only"}}
	for _, task := range []store.Task{
		{ID: "lead", Title: "manual", Status: store.TaskIdle, Instruction: "instruction-only", Team: plan},
		{ID: "child", Title: "auto", ParentID: "lead", Status: store.TaskRunning, Instruction: body},
		{ID: "automatic", Title: "schedule", Automatic: true, Status: store.TaskIdle},
	} {
		if err := db.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpdateTask(ctx, "lead", store.TaskPatch{Result: &body}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/task-feed?sync=1"
	first := readUpdate(t, h, path)
	if len(first.Items) != 3 || first.Base != "" {
		t.Fatal("bad initial list")
	}
	var lead store.TaskSummary
	if err := json.Unmarshal(first.Items[0], &lead); err != nil || lead.ID != "lead" || lead.Team.Phase != store.PhasePlanReady ||
		len([]rune(lead.Preview)) != 160 || !strings.HasPrefix(body, lead.Preview) || len(lead.Children) != 1 {
		t.Fatal(lead, err)
	}
	for _, row := range first.Items {
		for _, forbidden := range []string{`"instruction":`, `"result":`, "plan-only", "instruction-only", `"controls":`} {
			if bytes.Contains(row, []byte(forbidden)) {
				t.Fatal("body in list:", forbidden)
			}
		}
	}
	since := path + "&cursor=" + first.Cursor
	if w := do(h, "GET", since, "", nil); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body.Len())
	}
	// An event with no change to the list must not invalidate the feed.
	if _, err := db.AppendTaskEvent(ctx, "child", "text", map[string]string{"text": "event"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if w := do(h, "GET", since, "", nil); w.Code != 204 {
		t.Fatal(w.Code)
	}
	// Approvals change a child and the parent summary without touching updated_at.
	if err := db.CreateApproval(ctx, store.Approval{ID: "ask", TaskID: "child", Tool: "edit", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	change := readUpdate(t, h, since)
	b, _ := json.Marshal(change.Items)
	if change.Base != first.Cursor || bytes.Contains(b, []byte("schedule")) || bytes.Count(b, []byte(`"pending_approvals":1`)) != 2 {
		t.Fatal(string(b))
	}
	closed := store.TaskDone
	if err := db.UpdateTask(ctx, "automatic", store.TaskPatch{Status: &closed}); err != nil {
		t.Fatal(err)
	}
	reduced := readUpdate(t, h, path+"&cursor="+change.Cursor)
	b, _ = json.Marshal(reduced.Items)
	if reduced.Base != change.Cursor || string(b) != "[[0,2]]" {
		t.Fatal(string(b))
	}
	full := readUpdate(t, h, path+"&cursor=forgotten")
	if full.Base != "" || len(full.Items) != 2 || full.Cursor != reduced.Cursor {
		t.Fatal("stale cursor must return a snapshot")
	}
	for _, url := range []string{"/api/tasks?status=active&origin=manual&children=1", "/api/tasks/lead", "/api/tasks/lead?sync=1"} {
		w := do(h, "GET", url, "", nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), body) || !strings.Contains(w.Body.String(), "instruction-only") || !strings.Contains(w.Body.String(), "plan-only") {
			t.Fatal("incomplete detail or legacy list", url)
		}
	}
}

func TestOutsideListDeltaAndDisconnect(t *testing.T) {
	srv, db, _ := setup(t)
	srv.Work = work.New(db)
	l := &testOutsideLink{}
	srv.Work.Attach(l)
	h := srv.Handler()
	const path = "/api/outside?sync=1"
	items := []node.OutsideSession{{ID: "codex:deaddead", SessionID: "deaddead", Runtime: "codex", Title: "retained"}, {ID: "codex:feedfeed", SessionID: "feedfeed", Runtime: "codex", Title: "old"}}
	srv.Work.SetOutside(l.Name(), l, items)
	first := readUpdate(t, h, path)
	if len(first.Items) != 2 {
		t.Fatal(len(first.Items))
	}
	if w := do(h, "GET", path+"&cursor="+first.Cursor, "", nil); w.Code != 204 {
		t.Fatal(w.Code)
	}
	items[1].Title = "new"
	srv.Work.SetOutside(l.Name(), l, items)
	next := readUpdate(t, h, path+"&cursor="+first.Cursor)
	b, _ := json.Marshal(next.Items)
	if next.Base != first.Cursor || strings.Contains(string(b), "retained") || !strings.Contains(string(b), "new") {
		t.Fatal(string(b))
	}
	srv.Work.SetOutside(l.Name(), l, nil)
	empty := readUpdate(t, h, path+"&cursor="+next.Cursor)
	if len(empty.Items) != 0 {
		t.Fatal("must remove stale rows")
	}
	// A client with an old cursor never bypasses the authorization check.
	srv.Auth = NewAuthenticator(AuthConfig{Tokens: []string{"test-credential"}})
	req := httptest.NewRequest("GET", path+"&cursor="+empty.Cursor, nil)
	req.RemoteAddr = "192.0.2.1:80"
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}

func TestSessionReadCompression(t *testing.T) {
	text := strings.Repeat("compressed text", 1000)
	for accept, want := range map[string]bool{"": false, "br": false, "br, GZip; q=0.2": true, "*": true, "gzip;q=0, *": false, "gzip;q=invalid": false, "gzip": true, "xgzip": false} {
		r := httptest.NewRequest("GET", "/api/tasks", nil)
		r.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		writeReadJSON(w, r, text)
		if (w.Header().Get("Content-Encoding") == "gzip") != want || w.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatal(accept, w.Header())
		}
		data := w.Body.Bytes()
		if want {
			if len(data) >= len(text) {
				t.Fatal("response not smaller")
			}
			z, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			data, err = io.ReadAll(z)
			if err != nil {
				t.Fatal(err)
			}
			z.Close()
		}
		var got string
		if err := json.Unmarshal(data, &got); err != nil || got != text {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest("GET", "/api/tasks", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	writeReadJSON(w, r, []string{})
	if w.Header().Get("Content-Encoding") != "" || w.Body.String() != "[]\n" {
		t.Fatal(w.Header(), w.Body)
	}
}

// The shared desktop strips browser encoding headers. The desktop client's
// HTTP transport negotiates gzip on its own and decodes it for the local UI.
func TestDesktopListCompression(t *testing.T) {
	body := strings.Repeat("workbench", 3000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "gzip" {
			t.Error("missing compression on the paired hop")
		}
		writeReadJSON(w, r, body)
		size, err := strconv.Atoi(w.Header().Get("Content-Length"))
		if err != nil || size >= len(body) || w.Header().Get("Content-Encoding") != "gzip" {
			t.Error("uncompressed remote response")
		}
	}))
	defer server.Close()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
		},
	}
	defer transport.CloseIdleConnections()
	proxy := workbench.Proxy(transport, nil)
	for _, path := range []string{"/api/tasks?origin=automatic", "/api/task-feed?sync=1", "/api/outside?sync=1"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "br")
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, req)
		var data string
		if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || json.Unmarshal(w.Body.Bytes(), &data) != nil || data != body {
			t.Fatal("incorrect local response", path, w.Code)
		}
	}
}

func TestStatusCursorIncludesControlsAndErrors(t *testing.T) {
	srv, db, _ := setup(t)
	srv.Work = work.New(db)
	h := srv.Handler()
	if err := db.CreateTask(t.Context(), store.Task{ID: "open", Status: store.TaskRunning, Instruction: "open"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/tasks/open", "/api/tasks/open/children", "/api/assistant", "/api/nodes"} {
		var response struct {
			Cursor string
			Value  json.RawMessage
		}
		w := do(h, "GET", path+"?sync=1", "", nil)
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Cursor == "" || len(response.Value) == 0 {
			t.Fatal(path, w.Code, err)
		}
		next := path + "?sync=1&cursor=" + response.Cursor
		if w := do(h, "GET", next, "", nil); w.Code != 204 || w.Body.Len() != 0 {
			t.Fatal(next, w.Code)
		}
		if path == "/api/tasks/open" {
			if !bytes.Contains(response.Value, []byte(`"controls"`)) {
				t.Fatal("missing controls")
			}
			if err := db.CreateApproval(t.Context(), store.Approval{TaskID: "open", ID: "new", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			if w := do(h, "GET", next, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"pending_approvals":1`) {
				t.Fatal(w.Code)
			}
			if w := do(h, "GET", strings.Replace(next, "open", "gone", 1), "", nil); w.Code != 404 {
				t.Fatal(w.Code)
			}
		}
	}
}
