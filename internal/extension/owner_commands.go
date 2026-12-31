package extension

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/channel"
)

// An explicit feature bit distinguishes live events from imported archive
// rows. Version strings and an ordinary 'mentioned' flag are not evidence.
func (a *Archive) OwnerCommands() bool {
	status := a.status.Load()
	return a.ID() == LarkxSource && status != nil && status.State == "ok" && status.OwnerCommands == 1
}

func validProof(proof string) bool {
	b, err := hex.DecodeString(proof)
	return err == nil && len(b) == 32
}

func (a *Archive) attachCommand(ctx context.Context, cfg channel.CommandConfig, since time.Time, chat string, row ConnectorArchiveMessage, msg *channel.Message) {
	if !a.OwnerCommands() {
		if row.Type == "TEXT" && !row.MentionedAll {
			cfg.Attach(msg, chat, since, "", "")
		}
		return
	}
	if row.OwnerEvent == nil || row.MentionedAll || row.SenderType != "" && row.SenderType != "user" ||
		!validThreadPart(chat) || !validThreadPart(row.ID) || !validProof(row.OwnerEvent.Proof) {
		return
	}
	event := *row.OwnerEvent
	// archive.changes truncates timestamps to a second. Retain subsecond
	// order across a grant, its first command and a rapid /new.
	if at := time.UnixMicro(event.SentMicros); event.SentMicros > 0 && at.Unix() == row.At.Unix() {
		msg.SentAt = at
	}
	encode := func(id string) string {
		if id == "" {
			return ""
		}
		enc := base64.RawURLEncoding.EncodeToString
		return enc([]byte(chat)) + ":" + enc([]byte(id))
	}
	if event.Parent == row.ID || event.Parent != "" && !validThreadPart(event.Parent) || event.Root != "" && !validThreadPart(event.Root) {
		return
	}
	event.Parent, event.Root = encode(event.Parent), encode(event.Root)
	msg.RichText = row.Type == "POST"
	cfg.AttachLive(msg, chat, since, event)
	cmd := msg.Command
	if cmd == nil || cmd.Stop || cmd.Reset {
		return
	}
	// Only query context for an enabled, matched owner request.
	s := a.process.Load()
	if s == nil {
		cmd.Missing = true
		return
	}
	var background struct {
		Missing bool                  `json:"missing"`
		ID      string                `json:"id"`
		Chat    string                `json:"chat"`
		Topic   bool                  `json:"topic"`
		Quote   string                `json:"quote"`
		Lines   []channel.CommandLine `json:"lines"`
	}
	req := map[string]string{"contribution": s.contribution, "chat": chat, "message_id": row.ID, "proof": cmd.Proof}
	if err := s.invoke(ctx, "connector.owner.context", req, &background); err != nil || a.process.Load() != s ||
		background.Chat != chat || background.ID != row.ID || len(background.Lines) > 8 {
		cmd.Missing = true
		return
	}
	cmd.Topic = background.Topic
	cmd.Missing = background.Missing
	if cmd.ParentID != "" {
		cmd.Quote = background.Quote
		cmd.Missing = cmd.Missing || strings.TrimSpace(cmd.Quote) == ""
	}
	for _, line := range background.Lines {
		if line.At.IsZero() || !line.At.Before(msg.SentAt) || row.ID == line.ID || !validThreadPart(line.ID) || len(line.Text) > 4096 {
			continue
		}
		line.ID = channel.ConvID(msg.Source, encode(line.ID))
		cmd.Background = append(cmd.Background, line)
	}
}

// SendCommand authorizes just this signed-in user's original request. The
// connector rechecks the row, owner, chat and topic before its native claim.
func (a *Archive) SendCommand(ctx context.Context, chat string, target channel.CommandTarget, text, key, fingerprint string, claim func() error) (string, error) {
	if !a.OwnerCommands() || claim == nil || fingerprint == "" || !validProof(target.Proof) ||
		(target.Placement != channel.UnderRequest && target.Placement != channel.UnderQuote && target.Placement != channel.InChat) {
		return "", channel.ErrSendUnsupported
	}
	thread, err := replyThread(chat, target.MessageID)
	if err != nil {
		return "", err
	}
	target.MessageID = strings.TrimPrefix(thread, chat+":")
	a.login.mu.Lock()
	defer a.login.mu.Unlock()
	return a.deliver(ctx, chat, text, key, fingerprint, "", claim, &target)
}
