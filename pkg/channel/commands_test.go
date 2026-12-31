package channel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestShortcutParsing(t *testing.T) {
	cfg := CommandConfig{Chats: []string{"chat"}, Direct: true, Mention: true, Revision: 2, Binding: "bound", Placement: UnderQuote}
	mention, bare := "再解释一下", ""
	for _, test := range []struct {
		text, prefix string
		mention      *string
		rich         bool
		parent, want string
	}{
		{"/AI：概括", "", nil, false, "", "概括"},
		{"/AGENT\n继续", "", nil, false, "", "继续"},
		{"/ai", "", nil, false, "", "请根据引用或当前会话的前文回答，缺少背景时先询问。"},
		{"/ai", "", nil, false, "quoted", "请根据引用或当前会话的前文回答，缺少背景时先询问。"},
		{"/ai 旧前缀", "/问", nil, false, "", ""},
		{"/问:  翻译", "/问", nil, false, "", "翻译"},
		{"/WritE   摘要", "/write", nil, false, "", "摘要"},
		{"/aim 误触", "", nil, false, "", ""},
		{"@我 /ai 误触", "", nil, false, "", ""},
		{"@我 再解释一下", "", &mention, false, "", "再解释一下"},
		{"@我", "", &bare, false, "", "请根据引用或当前会话的前文回答，缺少背景时先询问。"},
		{"[富文本] 标题\n/ai 总结", "", nil, true, "", "总结"},
		{"[富文本] 标题\n/ai 总结", "", nil, false, "", ""},
		{"/ai x\n" + AIReplySuffix, "", nil, false, "", ""},
		{"/ai " + strings.Repeat("x", 4001), "", nil, false, "", ""},
		{"/stop", "", nil, false, "", ""},
	} {
		m := Message{Source: "demo", SenderID: "me", Type: TypeText, IsSelf: true, Text: test.text, SentAt: time.Now(), RichText: test.rich}
		cfg.Prefix = test.prefix
		cfg.AttachLive(&m, "chat", time.Time{}, CommandEvent{Parent: test.parent, Mention: test.mention, Proof: "proof"})
		if test.want == "" && m.Command != nil || test.want != "" && (m.Command == nil || m.Command.Request != test.want || !m.Command.Direct || m.Command.Proof != "proof") {
			t.Errorf("%q: %#v", test.text, m.Command)
		}
	}
	for _, prefix := range []string{"//host", "/", "/go now", "/go:", "/go：", "/a\n", "/a\u202e", "/sTop", "/new", "/" + strings.Repeat("a", 32)} {
		if ValidPrefix(prefix) {
			t.Error(prefix)
		}
	}
	if !ValidPrefix("/" + strings.Repeat("问", 31)) {
		t.Error("valid 32-rune prefix")
	}
}

func TestShortcutProofAndPreferenceMigration(t *testing.T) {
	old, err := DecodeCommands(`{"Agent":"assistant","Since":"2026-12-01T00:00:00Z"}`, "chat")
	if err != nil || old.Direct || old.Mention || old.Agent != "assistant" || old.Since.IsZero() {
		t.Fatal(old, err)
	}
	if _, err := DecodeCommands(`{"Direct":true,"Revision":1}`, "chat"); err == nil {
		t.Fatal("unbound direct mode")
	}
	cfg := CommandConfig{Chats: []string{"chat"}, Direct: true, Revision: 3, Placement: UnderRequest, Binding: "private"}
	m := Message{Source: "feishu", ID: "id", SenderID: "me", Type: TypeText, Text: "/ai 指令", IsSelf: true, SentAt: time.Now()}
	cfg.Attach(&m, "chat", time.Time{}, "", "")
	if m.Command != nil {
		t.Fatal("legacy archive authorized")
	}
	mention := "普通内容"
	m.Text = "@我 普通内容"
	cfg.AttachLive(&m, "chat", time.Time{}, CommandEvent{Mention: &mention})
	if m.Command != nil {
		t.Fatal("mention disabled")
	}
	for _, v := range []string{"/stop", "/ai /stop"} {
		m.Text = v
		cfg.AttachLive(&m, "chat", time.Time{}, CommandEvent{Parent: "target"})
		if m.Command == nil || !m.Command.Stop || m.Command.ParentID != "feishu:target" {
			t.Fatal(m.Command)
		}
		m.Command = nil
	}
	m.Text = "/ai /new 新话题"
	cfg.AttachLive(&m, "chat", time.Time{}, CommandEvent{Root: "root", Proof: "private"})
	if m.Command == nil || !m.Command.Reset || m.Command.RootID != "feishu:root" || m.Command.Request != "新话题" {
		t.Fatal(m.Command)
	}
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "private") {
		t.Fatal(string(b))
	}
}

func TestShortcutClosing(t *testing.T) {
	if CommandSuffix("") != AIReplySuffix || !ValidClosing("") || !ValidClosing(strings.Repeat("问", 100)) {
		t.Fatal("blank default or 100 character note")
	}
	for _, note := range []string{"好", " AI 默认", "AI 代答", "参考\n即可", "请@全体", "https://example.invalid", "a\u202ebcd", strings.Repeat("问", 101)} {
		if ValidClosing(note) {
			t.Errorf("allowed invalid closing %q", note)
		}
	}
	cfg := CommandConfig{Chats: []string{"chat"}, Direct: true, Closing: "由小刺整理"}
	m := Message{Source: "demo", SenderID: "me", Type: TypeText, IsSelf: true, Text: "/ai 总结", SentAt: time.Now()}
	cfg.AttachLive(&m, "chat", time.Time{}, CommandEvent{Proof: "live"})
	if m.Command == nil || CommandSuffix(m.Command.Closing) != "🤖 AI 代答，由小刺整理" {
		t.Fatal(m.Command)
	}
	m.Command, m.Text = nil, "/ai 总结\n"+CommandSuffix(cfg.Closing)
	cfg.AttachLive(&m, "chat", time.Time{}, CommandEvent{Proof: "live"})
	if m.Command != nil {
		t.Fatal("treated marked answer as a command")
	}
}
