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
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

const assistantMessageOp = "assistant-message"
const taskActionOp = "task-action"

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
	fingerprint := hex.EncodeToString(digest[:])
	if action, ok := value.(work.TaskAction); ok {
		switch {
		case action.Recover:
			fingerprint = store.WithdrawalScope(r.PathValue("id")) + fingerprint
		case action.Mode == "steer":
			fingerprint = store.SteerScope(r.PathValue("id")) + fingerprint
		}
	}
	key = kind + "|" + key
	prev, err := s.Store.BeginBoundOp(r.Context(), key, fingerprint)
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

// A new turn may already be accepting input. Look up the old receipt without
// claiming its key, reading the current ticket, or calling the executor.
func (s *Server) steerReceipt(w http.ResponseWriter, r *http.Request, action work.TaskAction) {
	w.Header().Set("Cache-Control", "no-store")
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || action != (work.TaskAction{Mode: "steer-receipt"}) {
		writeErr(w, http.StatusBadRequest, "请仅提供原插话操作编号。")
		return
	}
	op, err := s.Store.GetSteerOp(r.Context(), r.PathValue("id"), taskActionOp+"|"+key)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "没查到这次插话的回执，请先核对原会话。")
		return
	}
	if err != nil {
		workbench.WriteUnconfirmed(w, http.StatusInternalServerError, work.ErrSteerUnconfirmed.Error())
		return
	}
	s.replayTaskOp(w, r, op)
}

// Once input has been sent towards the native turn, a lost acknowledgement
// cannot be treated as a refusal. Persist the same outcome on both surfaces.
func (s *Server) unconfirmedSteer(w http.ResponseWriter, r *http.Request, key string, err error) bool {
	if !errors.Is(err, work.ErrSteerUnconfirmed) && !errors.Is(err, work.ErrSteerUnrecorded) {
		return false
	}
	s.finishTaskOp(r, key, http.StatusGatewayTimeout, err.Error())
	workbench.WriteUnconfirmed(w, http.StatusGatewayTimeout, err.Error())
	return true
}

// These two modes use the original task-action authorization and key.
// Neither may reserve an operation, replay a write or touch the next ticket.
func (s *Server) withdrawalReceipt(w http.ResponseWriter, r *http.Request, action work.TaskAction) {
	w.Header().Set("Cache-Control", "no-store")
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || action != (work.TaskAction{Mode: action.Mode}) {
		writeErr(w, http.StatusBadRequest, "请仅提供原撤回操作编号。")
		return
	}
	key = taskActionOp + "|" + key
	id := r.PathValue("id")
	if action.Mode == "withdraw-saved" {
		if err := s.Store.ClearWithdrawal(r.Context(), id, key); err != nil {
			writeErr(w, http.StatusInternalServerError, "撤回内容暂时无法清理。")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	item, status, err := s.Store.GetWithdrawal(r.Context(), id, key)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "未查到可恢复的撤回内容，请核对原会话和草稿。")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "暂时无法读取撤回内容，请重试。")
		return
	}
	w.Header().Set("Idempotent-Replayed", "true")
	switch status {
	case 0:
		workbench.WriteUnconfirmed(w, http.StatusConflict, "正在确认撤回结果，请稍后核对。")
	case http.StatusNoContent:
		writeJSON(w, item)
	default:
		writeErr(w, http.StatusConflict, "撤回未成功，请刷新核对原会话的待发消息。")
	}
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
	case http.StatusGatewayTimeout:
		workbench.WriteUnconfirmed(w, prev.Status, prev.Body)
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
