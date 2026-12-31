package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/triage"
	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
)

func TestReplyRestartAndRollingLimits(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "replies.db")
	rules, err := triage.New(triage.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(path, rules)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	now := time.Now()
	for i := 0; i <= 10; i++ {
		name := fmt.Sprint(i)
		c := conv(name, "p2p", "测试")
		c.Source = prioritySource
		if err := db.UpsertConversation(ctx, c); err != nil {
			t.Fatal(err)
		}
		if err := db.ChangeReply(ctx, c.ID, 0, func(q *ReplySettings) error {
			q.Binding = "account"
			return q.Configure(autoreply.Auto, "", true, now.Add(-time.Minute))
		}); err != nil {
			t.Fatal(err)
		}
		m := msg(name, name, false, "早呀", now.Add(-time.Second))
		m.Source, m.SenderID = c.Source, "human"
		if err := db.IngestMessages(ctx, []channel.Message{m}); err != nil {
			t.Fatal(err)
		}
		if err := db.ChangeReply(ctx, c.ID, 2, func(q *ReplySettings) error {
			return q.Complete(autoreply.Result{Draft: "早安", Allow: true}, false)
		}); err != nil {
			t.Fatal(err)
		}
		claim := func(q *ReplySettings) error { return q.Claim(m.ID, "早安", true, now) }
		err = db.ChangeReply(ctx, c.ID, 3, claim)
		if i == 10 {
			if !errors.Is(err, ErrReplyLimit) {
				t.Fatalf("overall limit: %v", err)
			}
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// A restart between the durable claim and the transport receipt.
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = Open(path, rules)
			if err != nil {
				t.Fatal(err)
			}
			p, err := db.ReplySettings(ctx, c.ID)
			if err != nil || !p.Unresolved() || p.Binding != "account" || p.Current.Actual != "早安" {
				t.Fatal(p, err)
			}
			if ids, e := db.ReplyQueue(ctx); e != nil || len(ids) != 0 {
				t.Fatal(ids, e)
			}
			if e := db.ChangeReply(ctx, c.ID, p.Revision, claim); !errors.Is(e, autoreply.ErrChanged) {
				t.Fatal("repeat claim", e)
			}
			if p.Action("checked", now.Add(59*time.Second)) == nil || p.Action("checked", now.Add(time.Minute)) != nil {
				t.Fatal("manual reconciliation grace period")
			}
			continue
		}
		if err := db.ChangeReply(ctx, c.ID, 4, func(q *ReplySettings) error { return q.Finish(m.ID, "ok", false, false) }); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReplySamplesRespectTargetAndClearBoundary(t *testing.T) {
	db, ctx := newStore(t), t.Context()
	c, other := conv("this", "p2p", "本会话"), conv("other", "p2p", "别处")
	c.Source, other.Source = prioritySource, prioritySource
	for _, chat := range []channel.Conversation{c, other} {
		if err := db.UpsertConversation(ctx, chat); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Truncate(time.Second)
	var lines []channel.Message
	for i, text := range []string{"清除以前", "隔壁会话", "代答内容" + channel.AIReplySuffix, "机器人", "图片说明", "好的呀", "同秒的本人回复", "未来的本人回复"} {
		m := msg(fmt.Sprint(i), "this", true, text, now.Add(time.Duration(i-6)*time.Minute))
		m.SenderID, m.Source = "self", prioritySource
		switch i {
		case 1:
			m.ConversationID = other.ID
		case 3:
			m.IsBot = true
		case 4:
			m.NoReply = true
		}
		lines = append(lines, m)
	}
	if err := db.CacheHistory(ctx, lines); err != nil {
		t.Fatal(err)
	}
	p := ReplySettings{State: autoreply.State{Mode: autoreply.Shadow, ForgetBefore: now.Add(-6 * time.Minute).UnixMilli(),
		Current: &autoreply.Turn{ID: "incoming", Incoming: "新问题", At: now.UnixMilli(), Status: autoreply.Queued}}}
	in, err := db.ReplyInput(ctx, c, p)
	if err != nil || !slices.Equal(in.Samples, []string{"好的呀"}) || !slices.Equal(in.Context, []autoreply.Line{{Text: "好的呀", Me: true}}) {
		t.Fatal(in, err)
	}
}
