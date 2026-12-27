package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/memory"
)

func TestAutomaticMemoryHTTP(t *testing.T) {
	s, db, _ := setup(t)
	h := s.Handler()
	header := map[string]string{"X-Lifeagent-Admin": "1"}
	get := func(on bool) {
		t.Helper()
		w := do(h, "GET", "/api/knowledge", "", nil)
		var result struct {
			Learning *bool `json:"learning"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Learning == nil || *result.Learning != on || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body)
		}
	}
	get(true)
	post := func(action, body string, code int, headers map[string]string) {
		t.Helper()
		w := do(h, "POST", "/api/knowledge/"+action, body, headers)
		if w.Code != code {
			t.Fatal(action, w.Code, w.Body)
		}
	}
	post("learning", `{"state":"no"}`, 403, nil)
	get(true)
	post("learning", `{"state":"off"}`, 400, header)
	post("learning", `{"state":"no"}`, 200, header)
	get(false)
	post("learning", `{"state":"yes"}`, 200, header)
	c, _ := memory.Capture("以后每次汇报先写风险", memory.Workspace{}, true)
	receipt, err := db.Learn(t.Context(), "test", c)
	if err != nil || receipt.ID == "" {
		t.Fatal(receipt, err)
	}
	raw, _ := json.Marshal(receipt)
	post("undo", string(raw), 403, nil)
	post("undo", string(raw), 200, header)
	post("undo", string(raw), 400, header)
	archived, err := db.Knowledge(t.Context(), "archive", "")
	if err != nil || len(archived) != 1 {
		t.Fatal(archived, err)
	}
	restore, _ := json.Marshal(archived[0])
	post("restore", string(restore), 403, nil)
	post("restore", string(restore), 200, header)
	post("restore", string(restore), 400, header)
	active, err := db.Knowledge(t.Context(), "active", "")
	if err != nil || len(active) != 1 || active[0].ID != receipt.ID {
		t.Fatal(active, err)
	}
	if err := db.UndoMemory(t.Context(), active[0].ID, active[0].Updated); err != nil {
		t.Fatal(err)
	}
	// These fields are derived by the host, they cannot be granted by the client.
	post("save", `{"kind":"偏好","state":"active","title":"排版","body":"横向","automatic":true,"shared":true,"task":"not-a-task","project":"repo"}`, 200, header)
	w := do(h, "GET", "/api/knowledge", "", nil)
	if strings.Contains(w.Body.String(), "not-a-task") || strings.Contains(w.Body.String(), "自动记忆") || strings.Contains(w.Body.String(), "shared") {
		t.Fatal(w.Body)
	}
}

func TestMemoryPersonalActivityHTTP(t *testing.T) {
	s, db, _ := setup(t)
	h := s.Handler()
	var id string
	for _, p := range []string{"", "project"} {
		k, err := db.SaveKnowledge(t.Context(), memory.Knowledge{State: "active", Kind: "偏好", Title: "每次汇报", Body: "先说进度", Project: p})
		if err != nil {
			t.Fatal(err)
		}
		if p == "" {
			id = k.ID
		}
		if _, err = db.AppendTaskEvent(t.Context(), "current", "memory_context", map[string]any{"included": []memory.Reference{{ID: k.ID, Updated: k.Updated}}}, time.Now().Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"?tab=preferences&activity=1", "?item=" + id + "&activity=1"} {
		w := do(h, "GET", "/api/knowledge"+query, "", nil)
		var response struct {
			Items    []memory.Knowledge
			Activity map[string]struct {
				Count int
				Task  string
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Items) != 1 || response.Items[0].ID != id || len(response.Activity) != 1 || response.Activity[id].Count != 1 || response.Activity[id].Task != "current" {
			t.Fatal(w.Code, w.Body)
		}
	}
	w := do(h, "GET", "/api/knowledge", "", nil)
	if strings.Contains(w.Body.String(), "activity") {
		t.Fatal("unsolicited activity")
	}
}

func TestMemoryInterestsOnlyVisibleInPersonalView(t *testing.T) {
	s, db, _ := setup(t)
	h := s.Handler()
	ctx := t.Context()
	for _, id := range []string{"t1", "t2", "t3"} {
		if err := db.CreateTask(ctx, store.Task{ID: id}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.AppendTaskEvent(ctx, id, "user", map[string]string{"text": "把这个按钮放在右侧试试"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	const route = "/api/knowledge?tab=preferences&interests=1"
	counts := func(n int) {
		t.Helper()
		w := do(h, "GET", "/api/knowledge/interest", "", nil)
		var recent []map[string]any
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &recent) != nil || recent == nil || len(recent) != n {
			t.Fatal(w.Code, w.Body)
		}
		if n == 1 && (len(recent[0]) != 2 || recent[0]["label"] != "交互和文案" || recent[0]["count"] != float64(3)) {
			t.Fatal("only closed labels and distinct counts are allowed", recent)
		}
	}
	counts(1)
	get := func(path string) *memory.Interests {
		t.Helper()
		w := do(h, "GET", path, "", nil)
		var resp struct{ Interests *memory.Interests }
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &resp) != nil || strings.Contains(w.Body.String(), "放在右侧") {
			t.Fatal(w.Code, w.Body)
		}
		return resp.Interests
	}
	for _, path := range []string{"/api/knowledge?interests=1", "/api/knowledge?tab=preferences", route + "&q=x", route + "&item=abc", route + "&state=archive"} {
		if get(path) != nil {
			t.Fatal("unrequested", path)
		}
	}
	header := map[string]string{"X-Lifeagent-Admin": "1"}
	post := func(headers map[string]string, body string, want int) {
		t.Helper()
		if w := do(h, "POST", "/api/knowledge/interest", body, headers); w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	const hide = `{"id":"experience","state":"no"}`
	post(nil, hide, 403)
	post(header, `{"id":"learning","state":"no"}`, 400)
	post(header, `{"id":"experience","state":"hide"}`, 400)
	if r := get(route); r == nil || len(r.Recent) != 1 || len(r.Recent[0].Examples) != 3 {
		t.Fatal(r)
	}
	post(header, hide, 200)
	counts(0)
	if r := get(route); r == nil || len(r.Recent) != 0 || len(r.Hidden) != 1 {
		t.Fatal(r)
	}
	post(header, `{"id":"experience","state":"yes"}`, 200)
	if r := get(route); r == nil || len(r.Recent) != 1 || len(r.Hidden) > 0 {
		t.Fatal(r)
	}
	if err := db.SetLearning(ctx, false); err != nil {
		t.Fatal(err)
	}
	if get(route) != nil {
		t.Fatal("interests while paused")
	}
	counts(0)
}
