package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/extension"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/channel"
)

type commandLoopback struct {
	*replyLoopback
	legacy bool
}

func (*commandLoopback) CommandDefaults() channel.CommandConfig { return channel.CommandConfig{} }
func (c *commandLoopback) OwnerCommands() bool                  { return !c.legacy }
func (c *commandLoopback) SendCommand(_ context.Context, chat string, target channel.CommandTarget, text, key, binding string, claim func() error) (string, error) {
	if c.before != nil {
		c.before()
	}
	if c.legacy || c.readonly || c.binding != binding || chat != "demo" || target.MessageID != "ZGVtbw:b25l" ||
		target.Proof != "checksum" || target.Placement != "quoted" || !strings.HasPrefix(key, "owner/owner-") {
		return "", channel.ErrSendUnsupported
	}
	if err := claim(); err != nil {
		return "", err
	}
	c.sends = append(c.sends, text)
	if c.deliveryErr != nil {
		return "", c.deliveryErr
	}
	return "ok", nil
}

type cmdFixture struct {
	*replyFixture
	transport *commandLoopback
}

func shortcuts(t *testing.T) *cmdFixture {
	f := replies(t, "group")
	l := &commandLoopback{replyLoopback: f.conn}
	f.Connectors[f.chat.Source] = l
	f.Work = work.New(f.Store)
	for _, r := range []string{"claude-code", "codex", "t3", "agy", "traecli"} {
		f.Work.Presets = append(f.Work.Presets, work.Preset{Name: "p-" + r, Runtime: r})
	}
	f.replies.model = func(_ context.Context, prompt string) (string, error) {
		f.prompts = append(f.prompts, prompt)
		if strings.HasPrefix(prompt, "独立审查") {
			return `{"verdict":"allow"}`, nil
		}
		return `{"kind":"answer","text":"摘要内容"}`, nil
	}
	return &cmdFixture{f, l}
}
func (f *cmdFixture) call(path, body string, want int) string {
	f.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	if path == "" {
		path = "conversations/" + f.chat.ID + "/commands"
	}
	w := do(f.Handler(), method, "http://localhost/api/"+path, body, map[string]string{"X-Lifeagent-Admin": "1"})
	if w.Code != want {
		f.Fatalf("%s %d: %s", path, w.Code, w.Body.String())
	}
	return w.Body.String()
}

const grant = `{"agent":"","revision":0,"placement":"quoted","direct":true,"binding":"account-a","mention":true,"consent":true}`

func (f *cmdFixture) receive() store.WorkflowRun {
	f.Helper()
	f.call("", grant, 200)
	cfg, since, err := f.transport.CommandDefaults().CommandsFor(f.ctx, f.Store, f.chat.Source, "demo")
	if err != nil {
		f.Fatal(err)
	}
	m := f.msg(f.chat.ID+":b25l", "/ai 总结", true)
	m.SentAt = time.Now()
	cfg.AttachLive(&m, "demo", since, channel.CommandEvent{Proof: "checksum", Parent: "ZGVtbw:cmVm"})
	if m.Command == nil {
		f.Fatal("not attached")
	}
	m.Command.Quote = "原始问题"
	f.ingest(m)
	f.ingest(m)
	queue, err := f.Store.PendingCommands(f.ctx)
	if err != nil || len(queue) != 1 {
		f.Fatal(err, len(queue))
	}
	if n, err := f.Store.WaitingWorkflows(f.ctx); err != nil || n != 0 {
		f.Fatal(n, err)
	}
	return queue[0]
}
func (f *cmdFixture) run(r store.WorkflowRun) store.WorkflowRun {
	f.Helper()
	got, err := f.Store.WorkflowRun(f.ctx, r.ID)
	if err != nil {
		f.Fatal(err)
	}
	return got
}

func TestShortcutConsentAndMigration(t *testing.T) {
	f := shortcuts(t)
	for _, bad := range []string{strings.Replace(grant, "account-a", "account-b", 1), strings.Replace(grant, "consent\":true", "consent\":false", 1), strings.Replace(grant, "\"revision\":0,", "", 1)} {
		f.call("", bad, 409)
	}
	f.call("", strings.Replace(grant, "quoted", "other", 1), 400)
	f.call("", strings.Replace(grant, "{", `{"closing":"@群成员",`, 1), 400)
	f.call("", strings.Replace(grant, "{", `{"chat":"other",`, 1), 400)
	f.conn.readonly = true
	f.call("", grant, 409)
	f.conn.readonly = false
	f.transport.legacy = true
	f.call("", grant, 409)
	f.transport.legacy = false
	for i, r := range []string{"claude-code", "codex", "t3", "agy", "traecli"} {
		body := f.call("", fmt.Sprintf(`{"agent":"p-%s","prefix":"/问","revision":%d}`, r, i), 200)
		if !strings.Contains(body, `"runtime":"`+r+`"`) || !strings.Contains(body, `"prefix":"/问"`) {
			t.Fatal(body)
		}
	}
	f.call("", grant, 409)
	f.conn.binding = "other"
	f.call("", `{"agent":"p-codex","revision":5,"binding":"other"}`, 409)
	f.conn.binding = "account-a"
	if s := f.call("command-chats", "", 200); !strings.Contains(s, "/问") || strings.Contains(s, "account-a") {
		t.Fatal(s)
	}
	delete(f.Connectors, f.chat.Source)
	f.call("", `{"agent":"","revision":5}`, 200)
	if s := strings.TrimSpace(f.call("command-chats", "", 200)); s != "[]" {
		t.Fatal(s)
	}
}

func TestShortcutOnlySendsToBoundRequest(t *testing.T) {
	f := shortcuts(t)
	for i, line := range []string{"你好呀", "好哒", "收到啦"} {
		m := f.msg(fmt.Sprintf("old%d", i), line, true)
		m.SentAt = time.Now().Add(-time.Hour)
		f.ingest(m)
	}
	r := f.receive()
	if data := f.call("", strings.Replace(grant, `"revision":0`, `"revision":1`, 1), 200); !strings.Contains(data, `"revision":1`) {
		t.Fatal("unchanged save revoked the current request", data)
	}
	if _, err := f.Work.WorkflowAction(f.ctx, r.ID, "confirm", r.Revision); err == nil {
		t.Fatal("dispatched as agent")
	}
	f.answerCommand(f.ctx, r)
	f.answerCommand(f.ctx, r)
	if len(f.conn.sends) != 1 || f.conn.sends[0] != "摘要内容\n\n"+channel.AIReplySuffix || f.run(r).State != store.RunSent {
		t.Fatal(f.conn.sends, f.run(r))
	}
	if len(f.prompts) != 2 || !strings.Contains(f.prompts[0], "你好呀") || !strings.Contains(f.prompts[0], "原始问题") || strings.Contains(f.prompts[1], "你好呀") {
		t.Fatal(f.prompts)
	}
	if f.state().Mode != "off" {
		t.Fatal("modified inbox grant")
	}
}

func TestShortcutInvalidation(t *testing.T) {
	for _, why := range []string{"revoke", "switch", "cancel", "stop", "legacy"} {
		t.Run(why, func(t *testing.T) {
			f := shortcuts(t)
			r := f.receive()
			f.conn.before = func() {
				switch why {
				case "revoke":
					f.call("", `{"agent":"","revision":1}`, 200)
				case "switch":
					f.conn.binding = "account-b"
				case "legacy":
					f.transport.legacy = true
				case "stop":
					m := f.msg(f.chat.ID+":c3RvcA", "/stop", true)
					m.Command = &channel.OwnerCommand{Stop: true, ParentID: r.Trigger.MessageID}
					f.ingest(m)
				case "cancel":
					if _, err := f.Work.WorkflowAction(f.ctx, r.ID, "discard", f.run(r).Revision); err != nil {
						t.Fatal(err)
					}
				}
			}
			f.answerCommand(f.ctx, r)
			if len(f.conn.sends) != 0 || f.run(r).State == store.RunSent {
				t.Fatal(why)
			}
		})
	}
}
func TestShortcutFailedRetryAndUnknown(t *testing.T) {
	f := shortcuts(t)
	r := f.receive()
	call := f.replies.model
	f.replies.model = func(context.Context, string) (string, error) { return "", errors.New("bad") }
	f.answerCommand(f.ctx, r)
	r = f.run(r)
	if r.State != store.RunFailed {
		t.Fatal(r)
	}
	if n, err := f.Store.WaitingWorkflows(f.ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	next, err := f.Work.WorkflowAction(f.ctx, r.ID, "retry", r.Revision)
	if err != nil || next.State != store.RunWaiting || next.Steps[0].TaskID != "" {
		t.Fatal(next, err)
	}
	f.replies.model = call
	f.conn.deliveryErr = extension.ErrDeliveryUnknown
	f.answerCommand(f.ctx, next)
	r = f.run(next)
	if r.State != store.RunUncertain || len(f.conn.sends) != 1 {
		t.Fatal(r)
	}
	f.call("workflow-runs/"+r.ID+"/reply", fmt.Sprintf(`{"revision":%d,"text":"again"}`, r.Revision), 409)
	if _, err = f.Work.WorkflowAction(f.ctx, r.ID, "retry", r.Revision); err == nil || len(f.conn.sends) != 1 {
		t.Fatal(err)
	}
}

func TestShortcutNoModelAfterRestart(t *testing.T) {
	f := shortcuts(t)
	r := f.receive()
	f.replies.model = nil
	ctx, stop := context.WithCancel(f.ctx)
	done := make(chan struct{})
	changed := make(chan struct{}, 1)
	f.Store.OnChange = func(source string) {
		if source == "workflows" {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}
	go func() {
		defer close(done)
		f.RunOwnerCommands(ctx)
	}()
	defer func() { stop(); <-done }()
	f.replies.signalCommands()
	select {
	case <-changed:
		r = f.run(r)
	case <-time.After(4 * time.Second):
		t.Fatal("missing model left a pending question")
	}
	if r.State != store.RunFailed || !strings.Contains(r.Error, "Codex") || len(f.conn.sends) != 0 {
		t.Fatal(r.State, r.Error)
	}
}
