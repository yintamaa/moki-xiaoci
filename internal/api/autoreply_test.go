package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/extension"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/channel"
)

type replyLoopback struct {
	*fakeConn
	binding     string
	readonly    bool
	deliveryErr error
	before      func()
	sends       []string
}

func (f *replyLoopback) PrepareDelegation(_ context.Context, chat, kind string) (string, bool, error) {
	if chat != "demo" || kind != "p2p" && kind != "group" {
		return "", false, channel.ErrSendUnsupported
	}
	return f.binding, !f.readonly, nil
}
func (f *replyLoopback) SendDelegated(_ context.Context, chat, text, key, binding string, claim func() error) (string, error) {
	if f.before != nil {
		f.before()
	}
	if chat != "demo" || binding != f.binding || !strings.HasPrefix(key, "auto-reply/") || f.readonly {
		return "", channel.ErrSendUnsupported
	}
	if err := claim(); err != nil {
		return "", err
	}
	f.sends = append(f.sends, text)
	return "ref", f.deliveryErr
}

type replyFixture struct {
	*testing.T
	*Server
	conn    *replyLoopback
	ctx     context.Context
	chat    channel.Conversation
	prompts []string
	lastMsg int64
}

func replies(t *testing.T, kind string) *replyFixture {
	t.Helper()
	s, st, fc := setup(t)
	f := &replyFixture{T: t, Server: s, conn: &replyLoopback{fakeConn: fc, binding: "account-a"}, ctx: t.Context(),
		chat: channel.Conversation{ID: extension.LarkxSource + ":ZGVtbw", NativeID: "demo", Source: extension.LarkxSource, Platform: "feishu", Kind: kind, Title: "测试会话"}}
	s.Connectors[extension.LarkxSource] = f.conn
	if err := st.UpsertConversation(t.Context(), f.chat); err != nil {
		t.Fatal(err)
	}
	s.replies.model = func(_ context.Context, in string) (string, error) {
		f.prompts = append(f.prompts, in)
		if strings.Contains(in, "独立审查") {
			return `{"verdict":"allow"}`, nil
		}
		return `{"kind":"courtesy","text":"早上好呀！"}`, nil
	}
	return f
}
func (f *replyFixture) state() store.ReplySettings {
	p, err := f.Store.ReplySettings(f.ctx, f.chat.ID)
	if err != nil {
		f.Fatal(err)
	}
	return p
}
func (f *replyFixture) msg(id, text string, me bool) channel.Message {
	// Most tests exercise strictly ordered live messages. Set SentAt
	// explicitly in the test for an ambiguous, one-second archive timestamp.
	if next := time.UnixMilli(f.lastMsg + 1); time.Now().Before(next) {
		time.Sleep(time.Until(next))
	}
	f.lastMsg = time.Now().UnixMilli()
	return channel.Message{ID: id, Source: f.chat.Source, SenderID: "sender", Text: text, ConversationID: f.chat.ID, IsSelf: me, Type: "text", SentAt: time.UnixMilli(f.lastMsg)}
}
func (f *replyFixture) ingest(m channel.Message) {
	if err := f.Store.IngestMessages(f.ctx, []channel.Message{m}); err != nil {
		f.Fatal(err)
	}
}
func (f *replyFixture) request(raw string, want int) string {
	f.Helper()
	method := "POST"
	if raw == "" {
		method = "GET"
	}
	r := httptest.NewRequest(method, "http://localhost/api/conversations/"+f.chat.ID+"/auto-reply", strings.NewReader(raw))
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Lifeagent-Admin", "1")
	w := httptest.NewRecorder()
	f.Handler().ServeHTTP(w, r)
	if w.Code != want {
		f.Fatalf("got %d want %d: %s %s", w.Code, want, w.Body.String(), raw)
	}
	return w.Body.String()
}
func (f *replyFixture) configure(mode string) {
	f.Helper()
	f.request(fmt.Sprintf(`{"action":"configure","revision":%d,"binding":"account-a","mode":"%s","confirm_auto":true}`, f.state().Revision, mode), 204)
	f.lastMsg = f.state().Since
}
func (f *replyFixture) command(action string) string {
	p := f.state()
	cmd := replyCommand{Action: action, Binding: f.conn.binding, Revision: &p.Revision, Text: "早呀"}
	if p.Current != nil {
		cmd.Message = p.Current.ID
	}
	data, _ := json.Marshal(cmd)
	return string(data)
}

func TestAutoReplyAuthorization(t *testing.T) {
	f := replies(t, "p2p")
	f.ingest(f.msg("old", "早", false))
	f.makeReply(f.ctx, f.chat.ID)
	if len(f.prompts) > 0 || f.state().Mode != "off" {
		t.Fatal("default must be off")
	}
	for _, path := range []string{"/api/auto-replies", "/api/conversations/" + f.chat.ID + "/auto-reply"} {
		for _, manage := range []bool{false, true} {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("X-Lifeagent-Admin", "1")
			w := httptest.NewRecorder()
			f.PhoneHandler()(manage, w, r)
			if manage && w.Code != 200 || !manage && w.Code != 403 {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
	f.request(`{"action":"configure","revision":0,"binding":"account-a","mode":"auto"}`, 422)
	f.conn.readonly = true
	f.request(`{"action":"configure","revision":0,"binding":"account-a","mode":"auto","confirm_auto":true}`, 403)
	f.configure("shadow")
	f.ingest(f.msg("n", "早安", false))
	f.conn.binding = "account-b"
	f.makeReply(f.ctx, f.chat.ID)
	if len(f.prompts) != 0 || f.state().Current.Reason != "access" || strings.Contains(f.request("", 200), "早安") {
		t.Fatal("account mismatch")
	}
	f.request(f.command("stop"), 204)
	f.request(f.command("forget"), 204)
	if f.state().Binding != "" || len(f.state().Recent) != 0 || f.state().Mode != "off" {
		t.Fatal("forget")
	}
}

func TestAutoReplyShadowAndRehearsal(t *testing.T) {
	f := replies(t, "p2p")
	for i, txt := range []string{"历史口吻", "机器人回复", "生成的草稿\n\n" + channel.AIReplySuffix, "历史问题", "隐藏的本人回复"} {
		m := f.msg(fmt.Sprint(i), txt, i != 3)
		m.IsBot = i == 1
		m.SentAt = time.Now().Add(time.Duration(i-6) * time.Minute)
		f.ingest(m)
	}
	f.configure("shadow")
	f.request(f.command("rehearse"), 204)
	f.makeReply(f.ctx, f.chat.ID)
	got := f.state()
	if len(f.prompts) != 1 || !strings.Contains(f.prompts[0], "历史口吻") || strings.Contains(f.prompts[0], "隐藏的本人回复") || strings.Contains(f.prompts[0], "生成的草稿") || strings.Contains(f.prompts[0], "机器人回复") || got.Current.Status != "observed" || got.Current.Actual != "隐藏的本人回复" {
		t.Fatal(got, f.prompts)
	}
	f.request(f.command("send"), 409)
	f.ingest(f.msg("live", "早", false))
	f.ingest(f.msg("mine", "看不到这个答案", true))
	f.makeReply(f.ctx, f.chat.ID)
	if len(f.prompts) != 2 || strings.Contains(f.prompts[1], "看不到这个答案") || f.state().Current.Actual != "看不到这个答案" || len(f.conn.sends) != 0 {
		t.Fatal(f.state(), f.prompts)
	}
}

func TestAutoReplyApprovalEditOnce(t *testing.T) {
	f := replies(t, "p2p")
	f.configure("confirm")
	for _, key := range []string{"1", "2"} {
		f.ingest(f.msg(key, "早", false))
		f.makeReply(f.ctx, f.chat.ID)
		cmd := f.command("send")
		if f.state().Current.Status != "pending" {
			t.Fatal(f.state())
		}
		f.request(cmd, 204)
		f.request(cmd, 409)
	}
	if len(f.conn.sends) != 2 || !strings.HasSuffix(f.conn.sends[0], channel.AIReplySuffix) || !strings.Contains(f.state().Habits.Summary(), "简短") {
		t.Fatal(f.state(), f.conn.sends)
	}
}

func TestAutoReplyReviewLimitAndUncertain(t *testing.T) {
	f := replies(t, "p2p")
	f.configure("auto")
	m := f.msg("1", "你好", false)
	f.ingest(m)
	f.makeReply(f.ctx, f.chat.ID)
	f.ingest(m)
	f.makeReply(f.ctx, f.chat.ID)
	if len(f.prompts) != 2 || len(f.conn.sends) != 1 || f.state().Current.Status != "sent" {
		t.Fatal(f.prompts, f.conn.sends, f.state())
	}
	f.ingest(f.msg("2", "请批准转账", false))
	f.makeReply(f.ctx, f.chat.ID)
	if f.state().Current.Reason != "risk" || len(f.conn.sends) != 1 {
		t.Fatal(f.state())
	}
	f.ingest(f.msg("3", "早", false))
	f.makeReply(f.ctx, f.chat.ID)
	if f.state().Current.Reason != "limit" || len(f.conn.sends) != 1 {
		t.Fatal(f.state())
	}
	f.conn.deliveryErr = extension.ErrDeliveryUnknown
	f.request(f.command("send"), 504)
	f.ingest(f.msg("4", "早", false))
	f.makeReply(f.ctx, f.chat.ID)
	if len(f.conn.sends) != 2 || f.state().Current.Status != "unknown" {
		t.Fatal(f.state(), f.conn.sends)
	}
	f.request(f.command("send"), 409)
	f.request(f.command("checked"), 204)
	if len(f.conn.sends) != 2 {
		t.Fatal("retransmitted")
	}
}

func TestAutoReplyOwnerComposerWinsBeforeArchive(t *testing.T) {
	f := replies(t, "p2p")
	manual := func(key string, status int) {
		w := do(f.Handler(), "POST", "/api/conversations/"+f.chat.ID+"/send", `{"text":"我来跟进"}`,
			map[string]string{"Idempotency-Key": key})
		if w.Code != status {
			t.Fatalf("unexpected composer result: %d %s", w.Code, w.Body)
		}
	}
	f.configure("auto")
	f.ingest(f.msg("1", "你好", false))
	f.conn.before = func() { manual("mine", 204) }
	f.makeReply(f.ctx, f.chat.ID)
	if f.state().Current.Status != "dismissed" || len(f.conn.sends) != 0 || f.conn.fakeConn.sends.Load() != 1 {
		t.Fatal(f.state(), f.conn.sends)
	}
	f.conn.before = nil
	f.ingest(f.msg("2", "你好", false))
	manual("mine", 204) // idempotent replay must not dismiss a newer turn
	if f.state().Current.Status != "queued" {
		t.Fatal(f.state())
	}
	f.conn.deliveryErr = extension.ErrDeliveryUnknown
	f.makeReply(f.ctx, f.chat.ID)
	manual("wait", 409)
	if f.conn.fakeConn.sends.Load() != 1 || f.state().Current.Status != "unknown" {
		t.Fatal("sent again before checking the receipt")
	}
	f.request(f.command("checked"), 204)
	f.configure("shadow")
	f.ingest(f.msg("3", "你好", false))
	manual("shadow", 204)
	f.ingest(f.msg("4", "我来跟进", true))
	f.makeReply(f.ctx, f.chat.ID)
	if f.state().Current.Actual != "我来跟进" || f.conn.fakeConn.sends.Load() != 2 {
		t.Fatal(f.state())
	}
}

func TestAutoReplyInvalidatedBeforeDispatch(t *testing.T) {
	for _, revocation := range []string{"new", "owner", "disable", "identity"} {
		t.Run(revocation, func(t *testing.T) {
			f := replies(t, "p2p")
			f.configure("auto")
			f.ingest(f.msg("1", "早", false))
			f.conn.before = func() {
				switch revocation {
				case "disable":
					f.request(f.command("stop"), 204)
				case "identity":
					f.conn.binding = "account-b"
				default:
					f.ingest(f.msg("2", "更新", revocation == "owner"))
				}
			}
			f.makeReply(f.ctx, f.chat.ID)
			if len(f.conn.sends) != 0 {
				t.Fatal("stale send")
			}
		})
	}
}

func TestAutoReplyEligibleMessagesAndRetry(t *testing.T) {
	f := replies(t, "group")
	f.configure("auto")
	history := f.msg("history", "历史", false)
	history.MentionsMe = true
	if err := f.Store.CacheHistory(f.ctx, []channel.Message{history}); err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		m := f.msg(fmt.Sprint(i), "早", false)
		m.MentionsMe = i != 0
		switch i {
		case 1:
			m.AlreadyRead = true
		case 2:
			m.IsBot = true
		case 3:
			m.Type = "image"
		case 4:
			m.NoReply = true
		case 5:
			m.SenderID = ""
		case 6:
			m.Text = "代答\n" + channel.AIReplySuffix
		}
		f.ingest(m)
	}
	if f.state().Current != nil {
		t.Fatal("unexpected queue")
	}
	m := f.msg("ok", "早", false)
	m.MentionsMe = true
	f.ingest(m)
	saved := f.replies.model
	f.replies.model = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	f.makeReply(f.ctx, f.chat.ID)
	if f.state().Current.Status != "failed" || len(f.conn.sends) != 0 {
		t.Fatal("model failure")
	}
	f.replies.model = saved
	f.request(f.command("retry"), 204)
	f.makeReply(f.ctx, f.chat.ID)
	if len(f.conn.sends) != 1 {
		t.Fatal(f.state())
	}
}

func TestAutoReplyTiedTimestampAndMarkDone(t *testing.T) {
	f := replies(t, "p2p")
	f.configure("auto")
	mine := f.msg("mine", "今天好", true)
	next := f.msg("next", "早呀", false)
	next.SentAt = mine.SentAt
	f.ingest(mine)
	f.ingest(next)
	f.makeReply(f.ctx, f.chat.ID)
	if turn := f.state().Current; turn == nil || turn.Status != "pending" || turn.Reason != "timing" || len(f.conn.sends) != 0 {
		t.Fatal(turn)
	}
	if err := f.Store.MarkDone(f.ctx, f.chat.ID, next.SentAt); err != nil {
		t.Fatal(err)
	}
	if f.state().Current.Status != "dismissed" {
		t.Fatal("mark done left a sendable reply")
	}
	f.request(f.command("send"), 409)
}
