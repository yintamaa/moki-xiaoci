package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

const assistantMessageOp = "assistant-message"

// Reserve a single user intent on the workbench that owns the thread. Every
// client sees the same result, including when the first connection was lost.
// A key alone must not make edited text or a different destination look sent.
func (s *Server) beginTaskOp(w http.ResponseWriter, r *http.Request, kind string, value any) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		return "", true // previous clients
	}
	raw, err := json.Marshal(struct {
		ID      string
		Request any
	}{r.PathValue("id"), value})
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法确认发送内容")
		return "", false
	}
	digest := sha256.Sum256(raw)
	key = kind + "|" + key
	prev, err := s.Store.BeginBoundOp(r.Context(), key, hex.EncodeToString(digest[:]))
	if errors.Is(err, store.ErrOpMismatch) {
		writeErr(w, http.StatusConflict, "发送内容或目标已变化，请核对原会话后再提交。")
		return "", false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return "", false
	}
	if prev == nil {
		return key, true
	}
	s.replayTaskOp(w, r, *prev)
	return "", false
}

// Once a different device has opened a new topic, retrying a draft with the
// new main ID could send it to an unintended conversation. Look up the first
// intent on its original workbench without submitting text or reserving a key.
func (s *Server) assistantReceipt(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "缺少原消息的发送凭据。")
		return
	}
	op, err := s.Store.GetOp(r.Context(), assistantMessageOp+"|"+key)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "尚未查到发送结果，请先核对原话题和消息。")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "暂时无法查询发送结果，请重试。")
		return
	}
	s.replayTaskOp(w, r, op)
}

func (s *Server) replayTaskOp(w http.ResponseWriter, r *http.Request, prev store.Op) {
	w.Header().Set("Idempotent-Replayed", "true")
	switch prev.Status {
	case 0:
		workbench.WriteUnconfirmed(w, http.StatusConflict, "正在确认原操作，请先查看会话。")
	case http.StatusNoContent:
		w.WriteHeader(prev.Status)
	case http.StatusOK, http.StatusCreated:
		t, err := s.Store.GetTask(r.Context(), prev.Body)
		if err != nil {
			notFoundOr500(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(prev.Status)
		writeJSON(w, t)
	default:
		writeErr(w, prev.Status, prev.Body)
	}
}

// The connection can close after dispatch but before the user sees the ID.
// Store the receipt even on cancellation, without starting a second turn.
func (s *Server) finishTaskOp(r *http.Request, key string, status int, body string) {
	if key == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	if err := s.Store.FinishOp(ctx, key, status, body); err != nil {
		slog.Warn("task receipt", "err", err)
	}
}
