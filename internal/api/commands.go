package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/internal/extension"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
)

type commandTransport interface {
	OwnerCommands() bool
	SendCommand(context.Context, string, channel.CommandTarget, string, string, string, func() error) (string, error)
}

func (s *Server) commandTransport(c channel.Conversation) commandTransport {
	ext, ok := s.replyTransport(c).(commandTransport)
	if !ok || !ext.OwnerCommands() {
		return nil
	}
	return ext
}

type commandUpdate struct {
	Agent     *string `json:"agent"`
	Prefix    string  `json:"prefix"`
	Mention   bool    `json:"mention"`
	Direct    bool    `json:"direct"`
	Placement string  `json:"placement"`
	Closing   string  `json:"closing"`
	Binding   string  `json:"binding"`
	Consent   bool    `json:"consent"`
	Revision  *int64  `json:"revision"`
}

func (s *Server) commandChats(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.CommandChats(r.Context())
	if err != nil {
		writeErr(w, 500, "无法读取本人指令")
		return
	}
	writeJSON(w, rows)
}

func (s *Server) commands(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := s.Store.GetConversation(ctx, r.PathValue("id"))
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	source, ok := s.Connectors[c.Source].(interface{ CommandDefaults() channel.CommandConfig })
	if (!ok && c.Source != extension.LarkxSource) || c.NativeID == "" {
		writeErr(w, 404, "此会话不支持本人指令")
		return
	}
	agents := []string{}
	var defaults channel.CommandConfig
	var presets []work.AgentStatus
	if ok {
		defaults = source.CommandDefaults()
	}
	if ok && s.Work != nil {
		presets = s.Work.Agents(ctx)
	}
	defaultAgent := ""
	runtimes := map[string]string{}
	for _, p := range presets {
		agents = append(agents, p.Name)
		runtimes[p.Name] = p.Runtime
		if defaultAgent == "" && p.Runtime == work.DefaultRuntime {
			defaultAgent = p.Name
		}
	}
	cfg, _, err := defaults.CommandsFor(ctx, s.Store, c.Source, c.NativeID)
	if err != nil {
		writeErr(w, 500, "无法读取本人指令")
		return
	}
	live := s.commandTransport(c) != nil
	var binding string
	var writable bool
	if live {
		binding, writable = s.replyAccess(ctx, c)
	}
	if r.Method == "POST" {
		var body commandUpdate
		if !decodeAutomation(w, r, &body) {
			return
		}
		if body.Agent == nil || *body.Agent != "" && (!slices.Contains(agents, *body.Agent) || body.Direct) {
			writeErr(w, 400, "请选择可用的 Agent")
			return
		}
		// Older clients can still switch the review-only setting on and off.
		if body.Revision != nil && *body.Revision != cfg.Revision || body.Revision == nil && (body.advanced() || cfg.Direct && *body.Agent != "") {
			writeErr(w, 409, store.ErrCommandChanged.Error())
			return
		}
		prefix := strings.TrimSpace(body.Prefix)
		if !channel.ValidPrefix(prefix) {
			writeErr(w, 400, "前缀须以单个 / 开头，共 2 至 32 字，不含空格或冒号，不能用 /stop 或 /new")
			return
		}
		body.Closing = strings.TrimSpace(body.Closing)
		if !channel.ValidClosing(body.Closing) {
			writeErr(w, 400, "回复末尾请填写 4 至 100 字的单行文字，不含提及、链接或重复的 AI 标识")
			return
		}
		if body.Placement == "" {
			body.Placement = channel.UnderRequest
		}
		if !slices.Contains([]string{channel.UnderRequest, channel.UnderQuote, channel.InChat}, body.Placement) {
			writeErr(w, 400, "请选择回复位置")
			return
		}
		next := channel.CommandConfig{Agent: *body.Agent, Prefix: prefix, Direct: body.Direct, Mention: body.Mention, Placement: body.Placement, Closing: body.Closing}
		if next.Enabled() {
			if (body.Mention || body.Closing != "" || body.Placement != channel.UnderRequest || body.Direct) && !live {
				writeErr(w, 409, "请检查飞书连接和插件的快捷指令支持")
				return
			}
			if body.Direct && (!body.Consent || !writable || binding == "" || s.replies.model == nil || s.Work == nil || body.Binding != binding) {
				writeErr(w, 409, "请核对当前飞书账号、发送权限和本机 Codex，再确认允许直接回答")
				return
			}
			if body.Binding != "" && binding != body.Binding || cfg.Binding != "" && binding != cfg.Binding {
				writeErr(w, 409, "飞书账号已变化，请刷新后确认")
				return
			}
			next.Binding = binding
		}
		if err = s.Store.ChangeCommands(ctx, c, next, cfg.Revision); err != nil {
			if errors.Is(err, store.ErrCommandChanged) {
				writeErr(w, 409, err.Error())
			} else {
				writeErr(w, 500, "无法保存本人指令")
			}
			return
		}
		cfg, _, err = defaults.CommandsFor(ctx, s.Store, c.Source, c.NativeID)
		if err != nil {
			writeErr(w, 500, "无法读取本人指令")
			return
		}
	}
	placement := cfg.Placement
	if placement == "" {
		placement = channel.UnderRequest
	}
	writeJSON(w, map[string]any{"agent": cfg.Agent, "agents": agents, "prefix": cfg.Prefix,
		"default_agent": defaultAgent, "runtime": runtimes[cfg.Agent], "runtimes": runtimes, "mention": cfg.Mention,
		"direct": cfg.Direct, "placement": placement, "revision": cfg.Revision, "binding": binding, "writable": writable,
		"live": live, "changed": cfg.Binding != "" && binding != "" && cfg.Binding != binding,
		"available": s.replies.model != nil, "suffix": channel.CommandSuffix(cfg.Closing), "closing": cfg.Closing})
}

func (u commandUpdate) advanced() bool {
	return u.Direct || u.Mention || u.Closing != "" || u.Placement != "" || u.Prefix != "" || u.Binding != "" || u.Consent
}

func (s *Server) commandAccess(ctx context.Context, c channel.Conversation, r store.WorkflowRun) (string, error) {
	t := r.Trigger
	if t == nil || !t.Owner || t.Source != c.Source || r.ConversationID != c.ID || t.Proof == "" || s.commandTransport(c) == nil {
		return "", channel.ErrSendUnsupported
	}
	p, _, err := (channel.CommandConfig{}).CommandsFor(ctx, s.Store, c.Source, c.NativeID)
	if err != nil || !p.Enabled() || p.Revision != t.CommandRevision || p.Direct != t.Direct {
		return "", store.ErrCommandChanged
	}
	binding, writable := s.replyAccess(ctx, c)
	if binding == "" || !writable || p.Binding != "" && p.Binding != binding || t.Direct && p.Binding == "" {
		return "", errors.New("请核对飞书连接、原账号和发送权限")
	}
	return binding, nil
}

// A successful model decision and a human edit converge here. Only the
// durable run supplies destination and placement, never a client field.
func (s *Server) deliverCommand(parent context.Context, c channel.Conversation, r store.WorkflowRun, text string, automatic bool) (store.WorkflowRun, error) {
	binding, err := s.commandAccess(parent, c, r)
	if err != nil {
		return r, err
	}
	ext := s.commandTransport(c)
	if ext == nil || s.Work == nil {
		return r, channel.ErrSendUnsupported
	}
	target, err := s.Store.MessageTarget(parent, c, r.Trigger.MessageID)
	if err != nil || !target.IsSelf || target.SenderID == "" || target.Type != channel.TypeText {
		return r, channel.ErrSendUnsupported
	}
	suffix := channel.CommandSuffix(r.Trigger.Closing)
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), suffix))
	if !autoreply.ValidCommandBody(text) {
		return r, errors.New("请检查回答内容，正文最多 3500 字")
	}
	text += "\n\n" + suffix
	to := channel.CommandTarget{MessageID: target.ID, Proof: r.Trigger.Proof, Placement: r.Trigger.Placement}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	claimed := false
	ack, err := ext.SendCommand(ctx, c.NativeID, to, text, "owner/"+r.ID, binding, func() error {
		if claimed || parent.Err() != nil || s.commandTransport(c) == nil || automatic && (!r.Trigger.Direct || time.Since(r.Trigger.SentAt) > 5*time.Minute || r.Reply != text) {
			return store.ErrCommandChanged
		}
		_, e := s.Work.BeginWorkflowReply(ctx, r.ID, r.Revision, c.ID, text)
		claimed = e == nil
		return e
	})
	if !claimed {
		if err == nil {
			err = channel.ErrSendUnsupported
		}
		return r, err
	}
	if ack == "" {
		err = extension.ErrDeliveryUnknown
	}
	done, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer stop()
	out, saveErr := s.Work.FinishWorkflowReply(done, r.ID, err)
	if saveErr != nil || err != nil {
		return out, extension.ErrDeliveryUnknown
	}
	return out, nil
}
