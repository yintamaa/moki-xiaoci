package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
)

// The server committed the action, but the phone went away before the 204.
type lostWithdrawalReply struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w lostWithdrawalReply) WriteHeader(status int) { w.cancel() }

func TestWithdrawalAcrossClients(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	s.Auth = NewAuthenticator(AuthConfig{})
	for _, id := range []string{"thread", "other"} {
		if err := db.CreateTask(t.Context(), store.Task{ID: id, Status: store.TaskQueued, Runtime: "codex"}); err != nil {
			t.Fatal(err)
		}
	}
	var notices int
	db.OnChange = func(source string) {
		if source == "tasks" {
			notices++
		}
	}
	const path = "/api/tasks/thread"
	const check = `{"mode":"withdraw-receipt"}`
	const saved = `{"mode":"withdraw-saved"}`
	web, desktop, phone := s.Handler(), s.DesktopHandler(), s.PhoneHandler()
	paired := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { phone(false, w, r) })
	post := func(h http.Handler, task, body, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := do(h, "POST", task+"/action", body, map[string]string{"Idempotency-Key": key})
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", task, key, w.Code, want, w.Body)
		}
		return w
	}
	pending := func() *work.PendingInput {
		t.Helper()
		w := do(paired, "GET", path, "", nil)
		var detail struct{ Controls work.TaskControls }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil ||
			(detail.Controls.Pending != nil) != detail.Controls.WithdrawReceipt {
			t.Fatalf("wrong withdrawal capability: %s", w.Body)
		}
		return detail.Controls.Pending
	}
	post(web, path, `{"mode":"queue","text":"original X","effort":"high"}`, "queue-X", 204)
	x := pending()
	if x == nil || notices != 1 {
		t.Fatal("missing pending message or change notification")
	}
	withdraw := `{"mode":"withdraw","ticket":"` + x.ID + `","recover":true}`
	for _, body := range []string{check, saved, withdraw} {
		post(paired, path, body, "", 400)
	}
	post(paired, path, `{"mode":"withdraw-receipt","text":"invalid"}`, "X", 400)
	post(paired, path, `{"mode":"withdraw-saved","ticket":"invalid"}`, "X", 400)
	post(paired, path, `{"mode":"queue","text":"invalid","recover":true}`, "X", 400)
	post(paired, path, check, "queue-X", 404)
	post(paired, path, check, "X", 404)
	post(paired, path, saved, "X", 204)
	if _, err := db.GetOp(t.Context(), "task-action|X"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("checking or acknowledging a missing operation reserved the key")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "POST", path+"/action", strings.NewReader(withdraw))
	req.Header.Set("Idempotency-Key", "X")
	phone(false, lostWithdrawalReply{httptest.NewRecorder(), cancel}, req)
	if ctx.Err() == nil || pending() != nil || notices != 2 {
		t.Fatal("expected disconnect after removing X")
	}
	post(desktop, path, `{"mode":"queue","text":"new Z"}`, "queue-Z", 204)
	// A fresh manager must only see Z as sendable after restart.
	s.Work = work.New(db)
	if err := s.Work.RestorePendingInputs(t.Context()); err != nil {
		t.Fatal(err)
	}
	z := pending()
	if z == nil || z.Text != "new Z" || z.ID == x.ID {
		t.Fatal("wrong message after restart")
	}
	for _, body := range []string{check, saved} {
		r := httptest.NewRequest("POST", path+"/action", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", "X")
		w := httptest.NewRecorder()
		web.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthorized request: %d", w.Code)
		}
	}
	post(desktop, "/api/tasks/other", check, "X", 404)
	post(desktop, "/api/tasks/other", saved, "X", 204)
	post(desktop, "/api/tasks/other", withdraw, "X", 409)
	post(desktop, path, strings.Replace(withdraw, x.ID, z.ID, 1), "X", 409)
	post(desktop, path, withdraw, "stale", 409)
	if w := post(web, path, check, "stale", 409); strings.Contains(w.Body.String(), "unconfirmed") {
		t.Fatal("an explicit refusal was reported as in flight")
	}
	for _, h := range []http.Handler{desktop, web, paired} {
		w := post(h, path, check, "X", 200)
		if strings.TrimSpace(w.Body.String()) != `{"text":"original X","effort":"high"}` ||
			w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("receipt returned unrelated fields or was cacheable: %v %s", w.Header(), w.Body)
		}
		if w := post(h, path, withdraw, "X", 204); w.Header().Get("Idempotent-Replayed") != "true" {
			t.Fatal("retried withdrawal executed again")
		}
	}
	for range 2 {
		post(paired, path, saved, "X", 204)
	}
	post(paired, path, check, "X", 404)
	post(desktop, path, withdraw, "X", 204)
	post(paired, path, check, "X", 404)
	if got := pending(); got == nil || *got != *z || notices != 3 {
		t.Fatal("old receipt changed Z or sent a spurious notification")
	}
	// An acknowledgement from the previous editor can arrive well after
	// the next withdrawal in the same thread.
	post(desktop, path, strings.Replace(withdraw, x.ID, z.ID, 1), "Z", 204)
	post(paired, path, saved, "X", 204)
	if w := post(web, path, check, "Z", 200); strings.TrimSpace(w.Body.String()) != `{"text":"new Z"}` {
		t.Fatal("late acknowledgement cleared a newer withdrawal")
	}
	post(web, path, `{"mode":"queue","text":"legacy message"}`, "", 204)
	legacy := `{"mode":"withdraw","ticket":"` + pending().ID + `"}`
	post(web, path, legacy, "legacy", 204)
	post(web, path, check, "legacy", 404)
	post(web, path, strings.Replace(legacy, "}", `,"recover":true}`, 1), "legacy", 409)
	post(desktop, path, check, "Z", 200)
	post(desktop, path, saved, "Z", 204)
	if pending() != nil {
		t.Fatal("legacy withdrawal failed")
	}
}

func TestWithdrawalUnconfirmedAndLegacyFingerprint(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	if b, err := json.Marshal(work.TaskAction{Mode: "withdraw", Ticket: "old"}); err != nil ||
		string(b) != `{"mode":"withdraw","ticket":"old","turn_at":null,"text":"","effort":null}` {
		t.Fatalf("legacy action fingerprint changed: %s", b)
	}
	if op, err := db.BeginBoundOp(t.Context(), "task-action|key", store.WithdrawalScope("task")+"test"); err != nil || op != nil {
		t.Fatal("reservation failed", err)
	}
	for _, id := range []string{"other", "task"} {
		w := do(s.Handler(), "POST", "/api/tasks/"+id+"/action", `{"mode":"withdraw-receipt"}`, map[string]string{"Idempotency-Key": "key"})
		if id == "task" && (w.Code != 409 || !strings.Contains(w.Body.String(), `"unconfirmed":true`)) ||
			id == "other" && w.Code != 404 {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
}

func TestWithdrawalInterruptedBeforeCommit(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	ctx := t.Context()
	task := store.Task{ID: "thread", Status: store.TaskQueued, Runtime: "codex"}
	if err := db.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	const route = "/api/tasks/thread/action"
	if w := do(s.Handler(), "POST", route, `{"mode":"queue","text":"kept"}`, nil); w.Code != 204 {
		t.Fatal(w.Code)
	}
	ticket := s.Work.TaskControls(ctx, task).Pending.ID
	// Stop between reserving the operation and committing the withdrawal.
	for key, fingerprint := range map[string]string{
		"task-action|lost":  store.WithdrawalScope(task.ID) + "test",
		"task-action|other": "ordinary-action",
	} {
		if op, err := db.BeginBoundOp(ctx, key, fingerprint); err != nil || op != nil {
			t.Fatal("reservation failed", err)
		}
	}
	s.Work = work.New(db)
	if err := s.Work.RestorePendingInputs(ctx); err != nil {
		t.Fatal(err)
	}
	w := do(s.Handler(), "POST", route, `{"mode":"withdraw-receipt"}`, map[string]string{"Idempotency-Key": "lost"})
	if w.Code != 409 || strings.Contains(w.Body.String(), "unconfirmed") {
		t.Fatalf("restarted Hub left the original operation in progress: %d %s", w.Code, w.Body)
	}
	if op, err := db.GetOp(ctx, "task-action|other"); err != nil || op.Status != 0 {
		t.Fatal("changed a non-withdrawal operation")
	}
	if item := s.Work.TaskControls(ctx, task).Pending; item == nil || item.ID != ticket || item.Text != "kept" {
		t.Fatal("lost original pending input")
	}
	body := `{"mode":"withdraw","recover":true,"ticket":"` + ticket + `"}`
	if w := do(s.Handler(), "POST", route, body, map[string]string{"Idempotency-Key": "new"}); w.Code != 204 {
		t.Fatal("new explicit withdrawal failed", w.Code)
	}
}

func TestWithdrawalCompetingDevices(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	task := store.Task{ID: "thread", Status: store.TaskQueued, Runtime: "codex"}
	if err := db.CreateTask(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	const path = "/api/tasks/thread/action"
	desktop, web := s.DesktopHandler(), s.Handler()
	if w := do(web, "POST", path, `{"mode":"queue","text":"only once"}`, nil); w.Code != 204 {
		t.Fatal(w.Code)
	}
	ticket := s.Work.TaskControls(t.Context(), task).Pending.ID
	body := `{"mode":"withdraw","recover":true,"ticket":"` + ticket + `"}`
	type result struct {
		key    string
		status int
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for key, h := range map[string]http.Handler{"A": web, "B": desktop} {
		go func() {
			<-start
			w := do(h, "POST", path, body, map[string]string{"Idempotency-Key": key})
			results <- result{key, w.Code}
		}()
	}
	close(start)
	wins := 0
	for range 2 {
		got := <-results
		w := do(web, "POST", path, `{"mode":"withdraw-receipt"}`, map[string]string{"Idempotency-Key": got.key})
		switch got.status {
		case 204:
			wins++
			if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"text":"only once"}` {
				t.Errorf("winner lost receipt: %d %s", w.Code, w.Body)
			}
		case 409:
			if w.Code != 409 || strings.Contains(w.Body.String(), "only once") {
				t.Errorf("second operation received draft: %d %s", w.Code, w.Body)
			}
		default:
			t.Errorf("unexpected withdrawal status: %d", got.status)
		}
	}
	if wins != 1 || s.Work.TaskControls(t.Context(), task).Pending != nil {
		t.Fatal("ticket must be withdrawn exactly once")
	}
}
