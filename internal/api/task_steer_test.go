package api

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/work"
)

func TestSteerReceiptAcrossClients(t *testing.T) {
	s, db, _ := setup(t)
	s.Work = work.New(db)
	s.Auth = NewAuthenticator(AuthConfig{})
	web, desk, phone := s.Handler(), s.DesktopHandler(), s.PhoneHandler()
	mobile := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { phone(false, w, r) })
	const lookup = `{"mode":"steer-receipt"}`
	post := func(h http.Handler, task, body, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := do(h, "POST", "/api/tasks/"+task+"/action", body, map[string]string{"Idempotency-Key": key})
		if w.Code != want {
			t.Fatalf("got %d, want %d: %s", w.Code, want, w.Body)
		}
		return w
	}

	// A query before dispatch must not reserve the key or create a task.
	post(mobile, "original", lookup, "early", 404)
	post(web, "original", lookup, "", 400)
	post(desk, "original", `{"mode":"steer-receipt","ticket":"new","text":"again"}`, "early", 400)
	if _, err := db.GetOp(t.Context(), taskActionOp+"|early"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("lookup claimed the operation", err)
	}
	r := httptest.NewRequest("POST", "/api/tasks/original/action", nil)
	r.SetPathValue("id", "original")
	begin := func(key, mode string) string {
		t.Helper()
		r.Header.Set("Idempotency-Key", key)
		action := work.TaskAction{Mode: mode, Text: "correction", Ticket: "original-turn"}
		bound, ok := s.beginTaskOp(httptest.NewRecorder(), r, taskActionOp, action)
		if !ok || bound == "" {
			t.Fatal("initial input not claimed")
		}
		return bound
	}
	s.finishTaskOp(r, begin("queue", "queue"), 204, "")
	post(mobile, "original", lookup, "queue", 404)
	// Old workbenches kept only the digest. A bare 204 from that format
	// cannot show which operation or task was actually accepted.
	legacy := taskActionOp + "|legacy"
	if _, err := db.BeginBoundOp(t.Context(), legacy, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	s.finishTaskOp(r, legacy, 204, "")
	post(mobile, "original", lookup, "legacy", 404)
	key := begin("early", "steer")
	waiting := post(web, "original", lookup, "early", 409)
	if !strings.Contains(waiting.Body.String(), `"unconfirmed":true`) {
		t.Fatal("in-flight operation treated as rejected")
	}
	s.finishTaskOp(r, key, 204, "")
	for _, h := range []http.Handler{web, desk, mobile} {
		w := post(h, "original", lookup, "early", 204)
		if w.Body.Len() != 0 || w.Header().Get("Idempotent-Replayed") != "true" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing private receipt", w.Header(), w.Body)
		}
		post(h, "different", lookup, "early", 404)
		post(h, "original", `{"mode":"steer","text":"correction","ticket":"different-turn"}`, "early", 409)
	}
	s.finishTaskOp(r, begin("expired", "steer"), 409, "expired")
	if w := post(desk, "original", lookup, "expired", 409); strings.Contains(w.Body.String(), "unconfirmed") {
		t.Fatal("an explicit refusal is final")
	}
	key = begin("lost", "steer")
	first := httptest.NewRecorder()
	if !s.unconfirmedSteer(first, r, key, work.ErrSteerUnconfirmed) || first.Code != 504 {
		t.Fatal("lost acknowledgement treated as refused")
	}
	for _, body := range []string{lookup, `{"mode":"steer","text":"correction","ticket":"original-turn"}`} {
		w := post(mobile, "original", body, "lost", 504)
		if w.Body.String() != first.Body.String() || !strings.Contains(w.Body.String(), `"unconfirmed":true`) {
			t.Fatalf("changed uncertain result: %s", w.Body)
		}
	}
}
