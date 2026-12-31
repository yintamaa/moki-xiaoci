package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/internal/extension"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
)

type replyTransport interface {
	PrepareDelegation(context.Context, string, string) (string, bool, error)
	SendDelegated(context.Context, string, string, string, string, func() error) (string, error)
}

// The owner's ordinary composer can beat an asynchronous archive update. Do
// not leave the old draft eligible for dispatch while that write is in flight.
// Observation stays active so the archived owner reply can be compared.
func (s *Server) takeOverReply(ctx context.Context, c channel.Conversation) error {
	if c.Source != extension.LarkxSource {
		return nil
	}
	p, err := s.Store.ReplySettings(ctx, c.ID)
	if err != nil {
		return autoreply.ErrChanged
	}
	if p.Unresolved() {
		return autoreply.ErrUncertain
	}
	if p.Mode == autoreply.Off || p.Mode == autoreply.Shadow || p.Current == nil {
		return nil
	}
	switch p.Current.Status {
	case autoreply.Pending, autoreply.Queued, autoreply.Failed:
		if err := s.Store.ChangeReply(ctx, c.ID, p.Revision, func(q *store.ReplySettings) error {
			return q.Action("dismiss", time.Now())
		}); err != nil {
			return autoreply.ErrChanged
		}
	}
	return nil
}

func (s *Server) replyTransport(c channel.Conversation) replyTransport {
	if c.Source != extension.LarkxSource || (c.Kind != channel.KindP2P && c.Kind != channel.KindGroup) {
		return nil
	}
	if ctl := s.Controls[c.Source]; ctl != nil && !ctl.Running() {
		return nil
	}
	t, _ := s.Connectors[c.Source].(replyTransport)
	return t
}

func (s *Server) replyAccess(ctx context.Context, c channel.Conversation) (string, bool) {
	if ext := s.replyTransport(c); ext != nil {
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		binding, writable, err := ext.PrepareDelegation(ctx, c.NativeID, c.Kind)
		if err == nil && binding != "" {
			return binding, writable
		}
	}
	return "", false
}

func (s *Server) replyList(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.ReplyList(r.Context())
	if err != nil {
		writeErr(w, 500, "读取托管会话失败")
		return
	}
	writeJSON(w, rows)
}

func (s *Server) replyChat(w http.ResponseWriter, r *http.Request) (channel.Conversation, store.ReplySettings, bool) {
	c, err := s.Store.GetConversation(r.Context(), r.PathValue("id"))
	if err != nil || c.Source != extension.LarkxSource || (c.Kind != channel.KindP2P && c.Kind != channel.KindGroup) {
		writeErr(w, 404, "请选择飞书私聊或群聊")
		return c, store.ReplySettings{}, false
	}
	p, err := s.Store.ReplySettings(r.Context(), c.ID)
	if err != nil {
		writeErr(w, 500, "读取托管设置失败")
	}
	return c, p, err == nil
}

func (s *Server) replyView(w http.ResponseWriter, r *http.Request) {
	c, p, ok := s.replyChat(w, r)
	if !ok {
		return
	}
	binding, writable := s.replyAccess(r.Context(), c)
	changed := p.Binding != "" && binding != "" && binding != p.Binding
	if changed {
		// Never show the former account's drafts, examples or learned preferences.
		p.State = autoreply.State{Mode: p.Mode, Revision: p.Revision}
	}
	writeJSON(w, map[string]any{"state": p.State, "binding": binding, "writable": writable, "changed": changed, "available": s.replies.model != nil,
		"style": p.Habits.Summary(), "suffix": channel.AIReplySuffix})
}

type replyCommand struct {
	Action   string `json:"action"`
	Revision *int64 `json:"revision"`
	Binding  string `json:"binding"`
	Mode     string `json:"mode"`
	Tone     string `json:"tone"`
	Confirm  bool   `json:"confirm_auto"`
	Message  string `json:"message"`
	Text     string `json:"text"`
}

func (s *Server) replyAction(w http.ResponseWriter, r *http.Request) {
	var cmd replyCommand
	if !studioBody(w, r, &cmd) {
		return
	}
	c, p, ok := s.replyChat(w, r)
	if !ok {
		return
	}
	if cmd.Revision == nil || *cmd.Revision != p.Revision {
		writeErr(w, 409, autoreply.ErrChanged.Error())
		return
	}
	ctx := r.Context()
	update := func(f func(*store.ReplySettings) error) error { return s.Store.ChangeReply(ctx, c.ID, p.Revision, f) }
	var err error
	switch cmd.Action {
	case "stop":
		// Revocation must work offline and with no model.
		err = update(func(q *store.ReplySettings) error { return q.Configure(autoreply.Off, "", false, time.Now()) })
	case "forget":
		err = update(func(q *store.ReplySettings) error {
			if q.Unresolved() {
				return autoreply.ErrUncertain
			}
			*q = store.ReplySettings{State: autoreply.State{Mode: autoreply.Off, Revision: q.Revision, ForgetBefore: time.Now().UnixMilli()}}
			return nil
		})
	case "dismiss", "checked":
		err = update(func(q *store.ReplySettings) error { return q.Action(cmd.Action, time.Now()) })
	case "configure", "retry", "rehearse", "send":
		binding, writable := s.replyAccess(ctx, c)
		if binding == "" || cmd.Binding != binding || p.Binding != "" && binding != p.Binding {
			writeErr(w, 409, "请重新核对飞书账号和会话权限")
			return
		}
		if cmd.Action != "send" && s.replies.model == nil {
			writeErr(w, 422, "本机 Codex 不可用")
			return
		}
		switch cmd.Action {
		case "configure":
			if cmd.Mode == autoreply.Off || (cmd.Mode != autoreply.Shadow && !writable) {
				writeErr(w, 403, "该会话未开放发送权限")
				return
			}
			err = update(func(q *store.ReplySettings) error {
				q.Binding = binding
				return q.Configure(cmd.Mode, cmd.Tone, cmd.Confirm, time.Now())
			})
		case "retry":
			err = update(func(q *store.ReplySettings) error { return q.Action(cmd.Action, time.Now()) })
		case "rehearse":
			t, e := s.Store.ReplyRehearsal(ctx, c, p)
			if errors.Is(e, sql.ErrNoRows) {
				writeErr(w, 422, "近 30 天未找到可对比的一问一答，收到新消息后会自动观察")
				return
			}
			if e != nil {
				err = e
				break
			}
			err = update(func(q *store.ReplySettings) error { return q.Rehearse(t) })
		case "send":
			if !writable || p.Binding == "" || p.Current == nil || p.Current.ID != cmd.Message || p.Current.Status != autoreply.Pending || !autoreply.ValidBody(cmd.Text) {
				writeErr(w, 409, autoreply.ErrChanged.Error())
				return
			}
			err = s.dispatchReply(ctx, c, p, strings.TrimSpace(cmd.Text), false)
		}
	default:
		writeErr(w, 400, "不支持的托管操作")
		return
	}
	switch {
	case errors.Is(err, autoreply.ErrChanged), errors.Is(err, autoreply.ErrUncertain):
		writeErr(w, 409, err.Error())
	case errors.Is(err, extension.ErrDeliveryUnknown):
		writeErr(w, 504, err.Error())
	case errors.Is(err, channel.ErrSendUnsupported):
		writeErr(w, 409, "未能确认飞书发送选项，请核对连接和账号")
	case err != nil:
		writeErr(w, 422, "托管操作未完成，请刷新并核对原会话")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
