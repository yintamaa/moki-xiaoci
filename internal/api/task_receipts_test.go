package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
)

func TestTaskReceiptAfterDisconnect(t *testing.T) {
	s, db, _ := setup(t)
	if err := db.CreateTask(t.Context(), store.Task{ID: "original", Status: store.TaskIdle}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind   string
		status int
		body   string
	}{
		{"task", 201, "original"}, {"task-input", 204, ""}, {"assistant-message", 200, "original"},
		{"task-action", 409, "rejected"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/tasks", nil)
		r.Header.Set("Idempotency-Key", "same-user-intent")
		r.SetPathValue("id", "original")
		record := func(value string, first bool) (*httptest.ResponseRecorder, string) {
			t.Helper()
			w := httptest.NewRecorder()
			key, proceed := s.beginTaskOp(w, r, tc.kind, value)
			if first != proceed {
				t.Fatalf("%s: unexpectedly allowed dispatch: %t", tc.kind, proceed)
			}
			return w, key
		}
		_, key := record("hello", true)
		if key == "" {
			t.Fatal("receipt not reserved")
		}
		pending, _ := record("hello", false)
		if pending.Code != 409 || !strings.Contains(pending.Body.String(), `"unconfirmed":true`) {
			t.Error("pending receipt lost")
		}
		ctx, cancel := context.WithCancel(r.Context())
		cancel()
		s.finishTaskOp(r.WithContext(ctx), key, tc.status, tc.body)
		replay, _ := record("hello", false)
		if replay.Code != tc.status || replay.Header().Get("Idempotent-Replayed") != "true" ||
			!strings.Contains(replay.Body.String(), tc.body) || strings.Contains(replay.Body.String(), "unconfirmed") {
			t.Errorf("%+v => %d %s", tc, replay.Code, replay.Body)
		}
		changed, _ := record("other", false)
		r.SetPathValue("id", "other")
		moved, _ := record("hello", false)
		for _, w := range []*httptest.ResponseRecorder{changed, moved} {
			if w.Code != 409 || w.Header().Get("Idempotent-Replayed") != "" || strings.Contains(w.Body.String(), "unconfirmed") {
				t.Error("changed intent incorrectly matched a receipt")
			}
		}
	}
}

func TestTaskRetriesFromOtherDevices(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	task := store.Task{ID: "queued", Status: store.TaskQueued, Runtime: "codex"}
	if err := db.CreateTask(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	desktop, phone := s.DesktopHandler(), s.PhoneHandler()
	post := func(client, path, body, key string, want int, replay bool) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		switch client {
		case "Web":
			s.Handler().ServeHTTP(w, r)
		case "paired":
			desktop.ServeHTTP(w, r)
		default:
			r.Header.Set("User-Agent", client)
			phone(false, w, r)
		}
		if w.Code != want || (w.Header().Get("Idempotent-Replayed") == "true") != replay {
			t.Errorf("%s %s => %d %s", client, path, w.Code, w.Body)
		}
	}
	path := "tasks/queued/action"
	body := `{"mode":"queue","text":"reply"}`
	post("paired", path, body, "new", 204, false)
	post("Web", path, `{ "text":"reply", "mode":"queue" }`, "new", 204, true)
	post("LifeAgentIOS/1", path, `{"mode":"queue","text":"edit"}`, "new", 409, false)
	pending := s.Work.TaskControls(t.Context(), task).Pending
	if pending == nil || pending.Text != "reply" {
		t.Fatal("original message replaced")
	}
	undo, _ := json.Marshal(map[string]string{"mode": "withdraw", "ticket": pending.ID})
	post("LifeAgentAndroid/1", path, string(undo), "undo", 204, false)
	post("paired", path, string(undo), "undo", 204, true)
	post("LifeAgentIOS/1", path, body, "new", 204, true)
	if s.Work.TaskControls(t.Context(), task).Pending != nil {
		t.Fatal("old queue was submitted again")
	}
	for i, client := range []string{"LifeAgentIOS/1", "Web", "paired", "LifeAgentAndroid/1"} {
		post(client, "tasks/missing/input", `{"text":"reply"}`, "followup", 404, i != 0)
		post(client, "assistant/messages", `{"text":"no agent"}`, "main", 400, i != 0)
	}
	post("Web", "tasks/missing/input", `{"text":"reply","effort":"high"}`, "followup", 409, false)
	post("Web", "tasks/missing/input", `{"text":"reply"}`, "", 404, false)
}

func TestAssistantReceiptAfterMainChanged(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	const receipt = `{"mode":"receipt"}`
	post := func(body, key string, status int, replay bool) *httptest.ResponseRecorder {
		t.Helper()
		w := do(s.Handler(), "POST", "/api/assistant/messages", body, map[string]string{"Idempotency-Key": key})
		if w.Code != status || (w.Header().Get("Idempotent-Replayed") == "true") != replay {
			t.Fatalf("receipt = %d (%v), %s", w.Code, w.Header(), w.Body)
		}
		return w
	}
	post(receipt, "", 400, false)
	post(`{"mode":"receipt","text":"not a send"}`, "unknown", 400, false)
	post(`{"mode":"receipt","main_id":"switched"}`, "unknown", 400, false)
	for _, id := range []string{"original", "switched"} {
		if err := db.CreateTask(t.Context(), store.Task{ID: id, Status: store.TaskIdle}); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"task", assistantMessageOp} {
		post(receipt, "same", 404, false)
		key := kind + "|same"
		if op, err := db.BeginBoundOp(t.Context(), key, "original-body"); op != nil || err != nil {
			t.Fatalf("receipt query reserved write: %v %v", op, err)
		}
		id := "switched"
		if kind == assistantMessageOp {
			w := post(receipt, "same", 409, true)
			if !strings.Contains(w.Body.String(), `"unconfirmed":true`) {
				t.Fatal("missing in-progress marker")
			}
			id = "original"
		}
		if err := db.FinishOp(t.Context(), key, 200, id); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		w := post(receipt, "same", 200, true)
		var task store.Task
		if json.Unmarshal(w.Body.Bytes(), &task) != nil || task.ID != "original" {
			t.Fatal("receipt followed newer topic", w.Body)
		}
	}
	post(`{"text":"different prompt"}`, "same", 409, false)
	w := post(`{"text":"unconfigured"}`, "failed", 400, false)
	if prior := post(receipt, "failed", 400, true); prior.Body.String() != w.Body.String() {
		t.Fatal("original rejection lost")
	}
}
