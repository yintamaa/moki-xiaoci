package channel

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type CommandConfig struct {
	Agent  string   `yaml:"agent"`
	Chats  []string `yaml:"chats" json:"-"`
	Prefix string   `yaml:"prefix"`
	// Only trusted per-chat preferences may enable these options.
	Mention   bool   `yaml:"-"`
	Direct    bool   `yaml:"-"`
	Placement string `yaml:"-"`
	Closing   string `yaml:"-"`
	Binding   string `yaml:"-"`
	Revision  int64  `yaml:"-"`
}

const (
	UnderRequest = "request"
	UnderQuote   = "quoted"
	InChat       = "chat"
)

func (c CommandConfig) Enabled() bool { return c.Agent != "" || c.Direct }

func ValidPrefix(p string) bool {
	if p == "" {
		return true
	}
	n := utf8.RuneCountInString(p)
	return utf8.ValidString(p) && n >= 2 && n <= 32 && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") &&
		!strings.EqualFold(p, "/stop") && !strings.EqualFold(p, "/new") && !strings.ContainsAny(p, ":：") &&
		!strings.ContainsFunc(p, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

// The owner can change the closing note but cannot suppress the disclosure.
func CommandSuffix(note string) string {
	if note == "" {
		return AIReplySuffix
	}
	return "🤖 AI 代答，" + note
}

func ValidClosing(note string) bool {
	if note == "" {
		return true
	}
	n := utf8.RuneCountInString(note)
	lower := strings.ToLower(note)
	return utf8.ValidString(note) && note == strings.TrimSpace(note) && n >= 4 && n <= 100 &&
		!strings.ContainsAny(note, "@＠") && !strings.Contains(lower, "ai 代答") && !strings.Contains(lower, "://") &&
		!strings.Contains(lower, "www.") && !strings.ContainsFunc(note, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)
	})
}

// A connector supplies the verified request with the signed-in account's
// mention spans removed. A non-nil empty string means a real, bare mention.
type CommandEvent struct {
	SentMicros int64   `json:"sent_micros,omitempty"`
	Proof      string  `json:"proof"`
	Mention    *string `json:"mention,omitempty"`
	Parent     string  `json:"parent,omitempty"`
	Root       string  `json:"root,omitempty"`
	Topic      bool    `json:"topic,omitempty"`
}

type CommandLine struct {
	ID   string    `json:"id"`
	Text string    `json:"text"`
	Me   bool      `json:"me,omitempty"`
	At   time.Time `json:"at"`
}

type CommandTarget struct {
	MessageID string
	Placement string
	Proof     string
}

// Attach preserves the confirmation-only legacy connector. It has no live
// event proof, so it can never authorize direct replies or mention triggers.
func (c CommandConfig) Attach(m *Message, chat string, since time.Time, parent, quote string) {
	if c.Direct {
		return
	}
	c.attach(m, chat, since, parent, quote, nil)
}

// AttachLive expects IDs local to the source, already namespaced by chat.
func (c CommandConfig) AttachLive(m *Message, chat string, since time.Time, e CommandEvent) {
	c.attach(m, chat, since, e.Parent, "", &e)
}

func (c CommandConfig) attach(m *Message, chat string, since time.Time, parent, quote string, event *CommandEvent) {
	age := time.Since(m.SentAt)
	if !c.Enabled() || !slices.Contains(c.Chats, chat) || !m.IsSelf || m.IsBot || m.SenderID == "" ||
		m.Type != TypeText || m.SentAt.Before(since) || age < 0 || age > 10*time.Minute || !ValidPrefix(c.Prefix) {
		return
	}
	text := strings.TrimSpace(m.Text)
	if strings.HasSuffix(text, "🤖") || strings.Contains(text, "🤖 AI 代答") || text == "" {
		return
	}
	if event == nil {
		for strings.HasPrefix(text, "@") {
			i := strings.IndexFunc(text, unicode.IsSpace)
			if i < 0 {
				return
			}
			text = strings.TrimSpace(text[i:])
		}
	} else if event.Mention != nil && c.Mention {
		text = strings.TrimSpace(*event.Mention)
	}
	// Only LarkAgentX POST bodies carry this connector-generated first line.
	if event != nil && m.RichText {
		if title, body, ok := strings.Cut(text, "\n"); ok && (title == "[富文本]" || strings.HasPrefix(title, "[富文本] ")) {
			text = strings.TrimSpace(body)
		}
	}
	word, rest := text, ""
	if i := strings.IndexFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == ':' || r == '：' }); i >= 0 {
		word, rest = text[:i], strings.TrimLeftFunc(text[i:], func(r rune) bool { return unicode.IsSpace(r) || r == ':' || r == '：' })
	}
	match := c.Prefix != "" && strings.EqualFold(word, c.Prefix) ||
		c.Prefix == "" && (strings.EqualFold(word, "/ai") || strings.EqualFold(word, "/agent"))
	stop := strings.EqualFold(text, "/stop") || event != nil && match && strings.EqualFold(rest, "/stop")
	if stop {
		if parent == "" {
			return
		}
	} else {
		if !match {
			if event == nil || event.Mention == nil || !c.Mention {
				return
			}
			rest = text
		}
		if rest == "" {
			if event == nil && parent == "" {
				return
			}
			rest = "请根据引用消息起草回复。"
			if event != nil {
				rest = "请根据引用或当前会话的前文回答，缺少背景时先询问。"
			}
		}
		if utf8.RuneCountInString(rest) > 4000 || strings.ContainsRune(rest, 0) {
			return
		}
	}
	cmd := &OwnerCommand{Agent: c.Agent, Request: rest, Stop: stop, Quote: quote, Revision: c.Revision}
	if parent != "" {
		cmd.ParentID = ConvID(m.Source, parent)
	}
	if event != nil {
		cmd.Direct, cmd.Placement, cmd.Topic = c.Direct, c.Placement, event.Topic
		cmd.Closing = c.Closing
		cmd.Proof = event.Proof
		if cmd.Placement == "" {
			cmd.Placement = UnderRequest
		}
		cmd.RootID = m.ID
		if event.Root != "" {
			cmd.RootID = ConvID(m.Source, event.Root)
		}
		if strings.EqualFold(rest, "/new") {
			cmd.Reset = true
		} else if strings.HasPrefix(strings.ToLower(rest), "/new ") || strings.HasPrefix(strings.ToLower(rest), "/new\n") {
			cmd.Reset, cmd.Request = true, strings.TrimSpace(rest[4:])
		}
	}
	m.Command = cmd
}

// CommandPreference is stored in the source's private sync state. Its
// flattened fields also decode the original {Agent,Since} preference.
type CommandPreference struct {
	CommandConfig
	Since time.Time
}

func DecodeCommands(raw, chat string) (CommandPreference, error) {
	var p CommandPreference
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return p, err
		}
		if !ValidPrefix(p.Prefix) || !ValidClosing(p.Closing) || p.Direct && (p.Binding == "" || p.Revision <= 0 || p.Agent != "") ||
			p.Placement != "" && p.Placement != UnderRequest && p.Placement != UnderQuote && p.Placement != InChat {
			return CommandPreference{}, errors.New("指令配置无效")
		}
	}
	p.Chats = []string{chat}
	return p, nil
}

func SetCommands(ctx context.Context, sink Sink, source, chat, agent string) error {
	data, err := json.Marshal(CommandPreference{CommandConfig: CommandConfig{Agent: agent}, Since: time.Now()})
	if err != nil {
		return err
	}
	return sink.SetCursor(ctx, source, "command:"+chat, string(data))
}

func (c CommandConfig) CommandsFor(ctx context.Context, sink Sink, source, chat string) (CommandConfig, time.Time, error) {
	raw, err := sink.Cursor(ctx, source, "command:"+chat)
	if err != nil {
		return CommandConfig{}, time.Time{}, err
	}
	if raw == "" {
		if slices.Contains(c.Chats, chat) {
			return c, time.Time{}, nil
		}
		return CommandConfig{}, time.Time{}, nil
	}
	p, err := DecodeCommands(raw, chat)
	return p.CommandConfig, p.Since, err
}
