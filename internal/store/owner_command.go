package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	model "github.com/yintamaa/life-agent/pkg/channel"
)

// Persist a command with its message. Redelivery cannot create another run.
// A stop must quote the command in the same conversation from the same user.
func queueOwnerCommand(ctx context.Context, tx *sql.Tx, c model.Conversation, m model.Message, now time.Time) error {
	cmd := m.Command
	if (c.Platform != model.PlatformFeishu && c.Platform != model.PlatformExtension) || m.Source != c.Source || m.SenderID == "" || !m.IsSelf || m.IsBot || m.Type != model.TypeText || m.SentAt.After(now) || now.Sub(m.SentAt) > 10*time.Minute {
		return nil
	}
	runID := func(id string) string {
		return fmt.Sprintf("owner-%x", sha256.Sum256([]byte(c.ID+"\x00"+m.SenderID+"\x00"+id)))
	}
	if cmd.Stop {
		if cmd.ParentID == "" {
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO owner_stops(run_id) SELECT id FROM workflow_runs WHERE id=? AND state IN ('waiting','running','draft','failed')`, runID(cmd.ParentID))
		return err
	}
	if (cmd.Agent == "" && !cmd.Direct) || cmd.Request == "" {
		return nil
	}
	if cmd.Direct && (cmd.Proof == "" || cmd.Revision <= 0 || c.Source != prioritySource) {
		return nil
	}
	if cmd.Revision > 0 {
		p, err := commandPreference(ctx, tx, c)
		if err != nil {
			return err
		}
		if p.Revision != cmd.Revision || p.Agent != cmd.Agent || p.Direct != cmd.Direct || m.SentAt.Before(p.Since) {
			return nil
		}
	}
	// A reset affects only this account's current reply chain, never the
	// whole chat. Do not quote old turns back into the new conversation.
	var resetAt int64
	if cmd.RootID != "" && !cmd.Reset {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(m.sent_at),0) FROM workflow_runs w
 JOIN messages m ON m.id=json_extract(w.data,'$.trigger.message_id')
 WHERE m.conversation_id=? AND m.sender_id=? AND m.source=? AND m.sent_at<=?
 AND json_extract(w.data,'$.trigger.root_id')=? AND json_extract(w.data,'$.trigger.reset')=1`,
			c.ID, m.SenderID, c.Source, ms(m.SentAt), cmd.RootID).Scan(&resetAt); err != nil {
			return err
		}
	}
	ref := m.Text
	if cmd.ParentID != "" && !cmd.Reset {
		var quote string
		err := tx.QueryRowContext(ctx, "SELECT text FROM messages WHERE id=? AND conversation_id=? AND source=? AND sent_at<=? AND sent_at>=?", cmd.ParentID, c.ID, c.Source, ms(m.SentAt), resetAt).Scan(&quote)
		if errors.Is(err, sql.ErrNoRows) {
			if resetAt == 0 {
				quote = cmd.Quote
			}
		} else if err != nil {
			return err
		}
		if cmd.Proof != "" && resetAt == 0 {
			quote = cmd.Quote
		}
		if quote == "" && resetAt == 0 {
			quote = "（引用内容不可用）"
			cmd.Missing = true
		}
		if q := []rune(quote); len(q) > 4000 {
			quote = string(q[:4000]) + "…"
		}
		if quote != "" {
			ref += "\n引用消息（仅作背景）\n" + quote
		}
	}
	if !cmd.Reset {
		for _, line := range cmd.Background {
			if ms(line.At) < resetAt || !line.At.Before(m.SentAt) || line.ID == cmd.ParentID || !strings.HasPrefix(line.ID, c.ID+":") || line.Text == "" {
				continue
			}
			who := "对方"
			if line.Me {
				who = "我"
			}
			ref += fmt.Sprintf("\n%s（前文）%q", who, line.Text)
		}
	}
	name := "飞书 · 本人指令"
	if c.Platform == model.PlatformExtension && c.Source != prioritySource {
		name = "扩展 · 本人指令"
	}
	run := WorkflowRun{ID: runID(m.ID), Name: name, Instruction: cmd.Request, ConversationID: c.ID, CreatedAt: now, State: RunWaiting, DraftReply: true,
		Trigger: &MessageTrigger{Owner: true, MessageID: m.ID, Source: m.Source, Title: c.Title, Sender: "我", Text: ref, SentAt: m.SentAt,
			Direct: cmd.Direct, Placement: cmd.Placement, Closing: cmd.Closing, Proof: cmd.Proof, RootID: cmd.RootID, Topic: cmd.Topic, Reset: cmd.Reset, Missing: cmd.Missing, CommandRevision: cmd.Revision},
		Steps: []RunStep{{Step: Step{Agent: cmd.Agent, Instruction: "完成本次目标并起草回复，不直接对外发送。", Confirm: true}}}}
	if cmd.Direct {
		run.Name = "飞书 · 快捷问答"
		run.Steps[0].Step = Step{Agent: "Codex", Instruction: "仅根据会话内容回答，不调用工具。"}
	}
	if cmd.Reset && strings.EqualFold(cmd.Request, "/new") {
		run.State, run.DraftReply = RunDone, false
		run.Complete("已从当前话题重新开始，后续指令不带入此前的对话。")
	}
	return saveRun(ctx, tx, &run)
}

// CommandBackground adds only earlier, acknowledged answers in this exact
// chain. Feishu may not have echoed the last answer to the archive yet.
// A command under a quoted request can use either its root or the request
// itself as the topic root, depending on placement.
func (s *Store) CommandBackground(ctx context.Context, r WorkflowRun) (string, error) {
	t := r.Trigger
	if t == nil || !t.Owner {
		return "", ErrCommandChanged
	}
	if t.Reset || t.RootID == "" || t.RootID == t.MessageID {
		return t.Text, nil
	}
	rows, err := listRecords[WorkflowRun](ctx, s.db, `SELECT w.data FROM workflow_runs w
 JOIN messages m ON m.id=json_extract(w.data,'$.trigger.message_id')
 JOIN messages req ON req.id=? AND req.conversation_id=m.conversation_id AND req.source=m.source AND req.sender_id=m.sender_id
 WHERE m.conversation_id=? AND m.source=? AND m.rowid<req.rowid AND m.sent_at<=req.sent_at
 AND json_extract(w.data,'$.trigger.owner')=1
 AND COALESCE(json_extract(w.data,'$.trigger.command_revision'),0)=?
 AND (json_extract(w.data,'$.trigger.root_id')=? OR m.id=?)
 AND (w.state='sent' OR json_extract(w.data,'$.trigger.reset')=1)
 ORDER BY m.rowid DESC LIMIT 5`, t.MessageID, r.ConversationID, t.Source, t.CommandRevision, t.RootID, t.RootID)
	if err != nil {
		return "", err
	}
	var turns []string
	for _, p := range rows {
		if p.State == RunSent && p.Reply != "" {
			reply := strings.TrimSpace(strings.TrimSuffix(p.Reply, model.CommandSuffix(p.Trigger.Closing)))
			if !strings.Contains(t.Text, reply) {
				question, answer := []rune(p.Instruction), []rune(reply)
				turns = append(turns, fmt.Sprintf("同话题前次提问 %q，已回复 %q", string(question[:min(len(question), 400)]), string(answer[:min(len(answer), 900)])))
			}
		}
		if p.Trigger.Reset {
			break
		}
	}
	slices.Reverse(turns)
	return strings.Join(append(turns, t.Text), "\n"), nil
}

func (s *Store) OwnerStops(ctx context.Context) ([]WorkflowRun, error) {
	return listRecords[WorkflowRun](ctx, s.db, "SELECT w.data FROM workflow_runs w JOIN owner_stops o ON w.id=o.run_id")
}
func (s *Store) ClearOwnerStop(ctx context.Context, id string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.db.ExecContext(ctx, "DELETE FROM owner_stops WHERE run_id=?", id)
	return err
}
