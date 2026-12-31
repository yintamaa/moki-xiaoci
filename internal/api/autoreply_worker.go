package api

import (
	"context"
	"errors"
	"time"

	"github.com/yintamaa/life-agent/internal/extension"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
)

type replyWorker struct {
	wake     chan struct{}
	commands chan struct{}
	model    autoreply.Model
}

func (w *replyWorker) signal() {
	w.signalCommands()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *replyWorker) signalCommands() {
	select {
	case w.commands <- struct{}{}:
	default:
	}
}

// One local, tool-free worker. New messages wake it via the existing store
// change notification; the timer is only a safety net after restarts.
func (s *Server) startReplies(ctx context.Context, call autoreply.Model) {
	s.replies.model = call
	go func() {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		scheduled := true
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.replies.wake:
				// Coalesce a burst without postponing work on a busy inbox.
				if !scheduled {
					timer.Reset(1200 * time.Millisecond)
					scheduled = true
				}
				continue
			case <-timer.C:
			}
			ids, err := s.Store.ReplyQueue(ctx)
			if err == nil {
				for _, id := range ids {
					if ctx.Err() != nil {
						return
					}
					s.makeReply(ctx, id)
				}
			}
			scheduled = false
			timer.Reset(time.Minute)
		}
	}()
}

func (s *Server) makeReply(parent context.Context, id string) {
	p, err := s.Store.ReplySettings(parent, id)
	if err != nil || p.Mode == autoreply.Off || p.Current == nil || p.Current.Status != autoreply.Queued {
		return
	}
	c, err := s.Store.GetConversation(parent, id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	var out autoreply.Result
	var failed bool
	binding, writable := s.replyAccess(ctx, c)
	switch {
	case binding == "" || binding != p.Binding || p.Mode != autoreply.Shadow && !writable:
		failed = true
		out.Reason = "access"
	case !p.Current.Replay && time.Since(time.UnixMilli(p.Current.At)) > 24*time.Hour:
		out.Reason = "skip"
	default:
		in, e := s.Store.ReplyInput(ctx, c, p)
		if e != nil {
			return
		}
		call := func(ctx context.Context, prompt string) (string, error) {
			live, e := s.Store.ReplySettings(ctx, c.ID)
			if e != nil || p.Revision != live.Revision || live.Binding != binding {
				return "", autoreply.ErrChanged
			}
			return s.replies.model(ctx, prompt)
		}
		mode := p.Mode
		if p.Current.Ambiguous && mode == autoreply.Auto {
			mode = autoreply.Confirm
		}
		out, err = autoreply.Compose(ctx, call, in, mode)
		if p.Current.Ambiguous && p.Mode == autoreply.Auto && out.Draft != "" {
			out.Reason = "timing"
		}
		if err != nil {
			failed = true
			out.Reason = "model"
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
	if out.Allow && time.Since(time.UnixMilli(p.Current.At)) > 5*time.Minute {
		out.Allow = false
		out.Reason = "late"
	}
	err = s.Store.ChangeReply(parent, id, p.Revision, func(q *store.ReplySettings) error { return q.Complete(out, failed) })
	if err != nil || !out.Allow {
		return
	}
	p.Revision++
	if err = s.dispatchReply(parent, c, p, out.Draft, true); err != nil {
		// Only a pre-dispatch failure can still be pending at this revision.
		_ = s.Store.ChangeReply(parent, id, p.Revision, func(q *store.ReplySettings) error {
			if q.Current == nil || q.Current.Status != autoreply.Pending {
				return autoreply.ErrChanged
			}
			q.Current.Reason = "access"
			if errors.Is(err, store.ErrReplyLimit) {
				q.Current.Reason = "limit"
			}
			return nil
		})
	}
}

func (s *Server) dispatchReply(parent context.Context, c channel.Conversation, p store.ReplySettings, body string, automatic bool) error {
	ext := s.replyTransport(c)
	if ext == nil || p.Binding == "" || p.Current == nil {
		return channel.ErrSendUnsupported
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	claimed := false
	id := p.Current.ID
	ref, err := ext.SendDelegated(ctx, c.NativeID, body+"\n\n"+channel.AIReplySuffix, "auto-reply/"+id, p.Binding, func() error {
		if claimed || parent.Err() != nil || s.replyTransport(c) == nil {
			return autoreply.ErrChanged
		}
		e := s.Store.ChangeReply(ctx, c.ID, p.Revision, func(q *store.ReplySettings) error {
			if q.Binding != p.Binding {
				return autoreply.ErrChanged
			}
			return q.Claim(id, body, automatic, time.Now())
		})
		claimed = e == nil
		return e
	})
	if !claimed {
		if err == nil {
			return channel.ErrSendUnsupported
		}
		return err
	}
	// Revocation after dispatch must still allow this exact receipt to be saved.
	finishCtx, done := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer done()
	current, e := s.Store.ReplySettings(finishCtx, c.ID)
	if e == nil {
		e = s.Store.ChangeReply(finishCtx, c.ID, current.Revision, func(q *store.ReplySettings) error {
			return q.Finish(id, ref, errors.Is(err, extension.ErrDeliveryUnknown) || err == nil && ref == "", err != nil)
		})
	}
	if e != nil || err == nil && ref == "" {
		return extension.ErrDeliveryUnknown
	}
	if err != nil && !errors.Is(err, extension.ErrDeliveryUnknown) {
		return channel.ErrSendUnsupported
	}
	return err
}
