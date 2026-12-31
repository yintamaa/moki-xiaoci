package api

import (
	"context"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
)

// RunOwnerCommands drains the durable queue even when the local model or
// connector is no longer configured after a restart. Leave a recoverable
// error instead of keeping a question in the answering state indefinitely.
func (s *Server) RunOwnerCommands(ctx context.Context) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.replies.commands:
		case <-timer.C:
		}
		pending, err := s.Store.PendingCommands(ctx)
		if err == nil {
			for _, r := range pending {
				if ctx.Err() != nil {
					return
				}
				s.answerCommand(ctx, r)
			}
		}
		// A failed database lookup must not spin on the same full page.
		if err == nil && len(pending) == 24 {
			timer.Reset(time.Second)
		} else {
			timer.Reset(time.Minute)
		}
	}
}

func (s *Server) answerCommand(parent context.Context, r store.WorkflowRun) {
	if r.Trigger == nil || !r.Trigger.Owner || !r.Trigger.Direct || r.State != store.RunWaiting || r.Current != 0 || len(r.Steps) != 1 || s.Work == nil {
		return
	}
	c, err := s.Store.GetConversation(parent, r.ConversationID)
	if err != nil {
		return
	}
	ctx, stop := context.WithTimeout(parent, 100*time.Second)
	defer stop()
	binding, err := s.commandAccess(ctx, c, r)
	var out autoreply.Result
	switch {
	case time.Since(r.Trigger.SentAt) > 10*time.Minute:
		r.State, r.Error = store.RunCancelled, "指令已过期，请在飞书重新发起。"
	case err != nil:
		r.Error = "飞书连接或授权不可用，请核对账号后重试。"
	case s.replies.model == nil:
		r.Error = "本机 Codex 不可用，请在电脑恢复后重试。"
	default:
		background, e := s.Store.CommandBackground(ctx, r)
		if e != nil {
			r.Error = "无法读取话题背景，请稍后重试。"
			break
		}
		voice, err := s.Store.CommandVoice(ctx, c, r.Trigger.SentAt, binding)
		if err != nil {
			r.Error = "无法核实当前会话的语气设置，请检查飞书账号。"
			break
		}
		call := func(ctx context.Context, prompt string) (string, error) {
			active, e := s.Store.WorkflowRun(ctx, r.ID)
			if e != nil || active.Revision != r.Revision || active.State != store.RunWaiting {
				return "", store.ErrCommandChanged
			}
			if _, e = s.commandAccess(ctx, c, r); e != nil {
				return "", e
			}
			return s.replies.model(ctx, prompt)
		}
		out, err = autoreply.AnswerCommand(ctx, call, autoreply.CommandInput{Group: voice.Group, Request: r.Instruction, Background: background,
			Missing: r.Trigger.Missing, Tone: voice.Tone, Examples: voice.Samples})
		if err != nil {
			r.Error = "未能生成回答，请检查本机 Codex 后重试。"
		}
	}
	if parent.Err() != nil {
		return
	}
	s.writes.RLock()
	defer s.writes.RUnlock()
	if s.handingOver {
		return
	}
	if r.Error != "" {
		if r.State != store.RunCancelled {
			r.State = store.RunFailed
		}
		_ = s.Store.SaveRun(parent, &r)
		return
	}
	r.Complete(out.Draft)
	r.State, r.Reply = store.RunDraft, out.Draft+"\n\n"+channel.CommandSuffix(r.Trigger.Closing)
	if !out.Allow {
		r.Error = "这条回答需要你确认，尚未发送。"
	}
	if r.Trigger.Missing {
		r.Error = "未能核实引用或话题内容，请对照飞书原文后再决定。"
	}
	if time.Since(r.Trigger.SentAt) > 5*time.Minute {
		r.Error = "回答生成较晚，请确认后再发送。"
	}
	if err = s.Store.SaveRun(parent, &r); err != nil || r.Error != "" {
		return
	}
	if _, err = s.deliverCommand(parent, c, r, r.Reply, true); err != nil {
		// A stale revision cannot overwrite a concurrent cancellation or a
		// durable sending/uncertain/sent state.
		r.Error = "发送前检查未通过，请核对原会话和授权。"
		_ = s.Store.SaveRun(parent, &r)
	}
}
