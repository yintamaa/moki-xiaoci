package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/autoreply"
	model "github.com/yintamaa/life-agent/pkg/channel"
)

const replySchema = `
CREATE TABLE IF NOT EXISTS reply_settings (
 chat TEXT PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
 binding TEXT NOT NULL, revision INTEGER NOT NULL, mode TEXT NOT NULL, due INTEGER NOT NULL, state TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS reply_queue ON reply_settings(due) WHERE due>0;
CREATE TABLE IF NOT EXISTS reply_exclusions (message TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS reply_dispatch (chat TEXT NOT NULL, at INTEGER NOT NULL);
`

type ReplySettings struct {
	autoreply.State
	Binding string `json:"-"`
}

type replyReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readReply(ctx context.Context, q replyReader, id string) (ReplySettings, error) {
	var s ReplySettings
	var body string
	err := q.QueryRowContext(ctx, "SELECT binding,state FROM reply_settings WHERE chat=?", id).Scan(&s.Binding, &body)
	if errors.Is(err, sql.ErrNoRows) {
		s.Mode = autoreply.Off
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal([]byte(body), &s.State)
	return s, err
}

func (s *Store) ReplySettings(ctx context.Context, id string) (ReplySettings, error) {
	return readReply(ctx, s.db, id)
}

func saveReply(ctx context.Context, tx *sql.Tx, id string, p ReplySettings) error {
	due := int64(0)
	if t := p.Current; t != nil && t.Status == autoreply.Queued && p.Mode != autoreply.Off {
		due = t.At
	}
	p.Revision++
	data, err := json.Marshal(p.State)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO reply_settings(chat,binding,revision,mode,due,state) VALUES (?,?,?,?,?,?)
 ON CONFLICT(chat) DO UPDATE SET binding=excluded.binding,revision=excluded.revision,mode=excluded.mode,due=excluded.due,state=excluded.state
 WHERE reply_settings.revision=excluded.revision-1`, id, p.Binding, p.Revision, p.Mode, due, string(data))
	if err == nil {
		if n, _ := res.RowsAffected(); n != 1 {
			return autoreply.ErrChanged
		}
	}
	return err
}

// Called in the same transaction as the incoming message. History imports,
// repeated deliveries and out-of-order rows cannot enqueue a reply.
func arriveReply(ctx context.Context, tx *sql.Tx, m model.Message, eligible, tie bool) error {
	p, err := readReply(ctx, tx, m.ConversationID)
	if err != nil || !p.Arrive(m.ID, m.Text, ms(m.SentAt), m.IsSelf, eligible) {
		return err
	}
	if !m.IsSelf && tie && p.Current != nil && p.Current.ID == m.ID {
		p.Current.Ambiguous = true
	}
	return saveReply(ctx, tx, m.ConversationID, p)
}

func dismissReply(ctx context.Context, tx *sql.Tx, id string) error {
	p, err := readReply(ctx, tx, id)
	if err != nil || p.Current == nil || p.Current.Replay {
		return err
	}
	if p.Action("dismiss", time.Now()) != nil {
		return nil
	}
	return saveReply(ctx, tx, id, p)
}

// ChangeReply serializes new arrivals, edits, revocation and the last check
// before dispatch. No external call may run inside change.
func (s *Store) ChangeReply(ctx context.Context, id string, rev int64, change func(*ReplySettings) error) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := readReply(ctx, tx, id)
	if err != nil {
		return err
	}
	if p.Revision != rev {
		return autoreply.ErrChanged
	}
	sending := p.Current != nil && p.Current.Status == autoreply.Sending
	if err = change(&p); err != nil {
		return err
	}
	if t := p.Current; !sending && t != nil && t.Status == autoreply.Sending {
		var latest string
		if err = tx.QueryRowContext(ctx, `SELECT id FROM messages WHERE source=? AND conversation_id=? ORDER BY sent_at DESC,rowid DESC LIMIT 1`, prioritySource, id).Scan(&latest); err != nil || latest != t.ID {
			return autoreply.ErrChanged
		}
		if t.Automatic {
			if _, err = tx.ExecContext(ctx, "DELETE FROM reply_dispatch WHERE at<=?", t.SentAt-3600000); err != nil {
				return err
			}
			var blocked bool
			if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)>=10 OR COUNT(*) FILTER(WHERE chat=?)>0 FROM reply_dispatch`, id).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return ErrReplyLimit
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO reply_dispatch VALUES(?,?)", id, t.SentAt); err != nil {
				return err
			}
		}
	}
	if err = saveReply(ctx, tx, id, p); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE conversations SET change_seq=? WHERE id=? AND source=?", s.nextSeq(), id, prioritySource); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changed(prioritySource)
	}
	return err
}

var ErrReplyLimit = errors.New("自动回复已达频率上限")

func (s *Store) ReplyQueue(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT chat FROM reply_settings WHERE due>0 ORDER BY due LIMIT 24")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type ReplySummary struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Mode     string `json:"mode"`
	Status   string `json:"status"`
	Revision int64  `json:"revision"`
}

func (s *Store) ReplyList(ctx context.Context) ([]ReplySummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.title,c.kind,r.mode,COALESCE(json_extract(r.state,'$.current.status'),''),r.revision
 FROM reply_settings r JOIN conversations c ON c.id=r.chat WHERE c.source=? AND (r.mode!='off' OR json_extract(r.state,'$.current.status') IN ('unknown','sending'))
 ORDER BY c.last_message_at DESC`, prioritySource)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplySummary{}
	for rows.Next() {
		var item ReplySummary
		if err = rows.Scan(&item.ID, &item.Title, &item.Kind, &item.Mode, &item.Status, &item.Revision); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// Only use the target chat, strictly before the incoming message, even if the
// owner has already replied. No titles, IDs or sender names go to the model.
func (s *Store) ReplyInput(ctx context.Context, c model.Conversation, p ReplySettings) (autoreply.Input, error) {
	var in autoreply.Input
	t := p.Current
	if c.Source != prioritySource || t == nil || t.Status != autoreply.Queued {
		return in, autoreply.ErrChanged
	}
	in.Group, in.Incoming = c.Kind == model.KindGroup, t.Incoming
	rows, err := s.db.QueryContext(ctx, `SELECT m.text,m.is_self,m.sent_at FROM messages m
 WHERE m.source=? AND m.conversation_id=? AND m.sent_at<? AND m.sent_at>? AND m.type='text'
 AND m.sender_id<>'' AND NOT EXISTS(SELECT 1 FROM reply_exclusions WHERE message=m.id)
 AND NOT EXISTS(SELECT 1 FROM message_images WHERE message_id=m.id)
 ORDER BY m.sent_at DESC,m.rowid DESC LIMIT 160`, prioritySource, c.ID, t.At, max(p.ForgetBefore, t.At-30*24*3600000))
	if err != nil {
		return in, err
	}
	defer rows.Close()
	var samples []string
	for rows.Next() {
		var line autoreply.Line
		var at int64
		if err = rows.Scan(&line.Text, &line.Me, &at); err != nil {
			return in, err
		}
		if strings.Contains(line.Text, "AI 代答") || strings.HasPrefix(strings.TrimSpace(line.Text), "/") || strings.Contains(line.Text, "🤖") {
			continue
		}
		if line.Me {
			samples = append(samples, line.Text)
		}
		if len(in.Context) < 6 && t.At-at < 24*3600000 && autoreply.ValidText(line.Text, 400) {
			in.Context = append(in.Context, line)
		}
	}
	slices.Reverse(in.Context)
	in.Tone, in.Samples = autoreply.Style(p.Tone, p.Habits, samples)
	return in, rows.Err()
}

// A manual rehearsal is read-only even if another mode is enabled later.
func (s *Store) ReplyRehearsal(ctx context.Context, c model.Conversation, p ReplySettings) (*autoreply.Turn, error) {
	if c.Source != prioritySource || p.Mode != autoreply.Shadow {
		return nil, autoreply.ErrChanged
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.text,m.sent_at,m.is_self,m.type,m.mentions_me,m.sender_id<>''
 AND NOT EXISTS(SELECT 1 FROM reply_exclusions WHERE message=m.id) AND NOT EXISTS(SELECT 1 FROM message_images WHERE message_id=m.id)
 FROM messages m WHERE m.source=? AND m.conversation_id=? AND m.sent_at>? ORDER BY m.sent_at DESC,m.rowid DESC LIMIT 120`,
		prioritySource, c.ID, max(p.ForgetBefore, ms(time.Now().Add(-30*24*time.Hour))))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var actual string
	for rows.Next() {
		var t autoreply.Turn
		var me, mention, usable bool
		var kind string
		if err = rows.Scan(&t.ID, &t.Incoming, &t.At, &me, &kind, &mention, &usable); err != nil {
			return nil, err
		}
		if !usable || kind != model.TypeText || strings.Contains(t.Incoming, "AI 代答") || strings.HasPrefix(strings.TrimSpace(t.Incoming), "/") {
			actual = ""
			continue
		}
		if me {
			actual = t.Incoming
			continue
		}
		if actual != "" && (c.Kind == model.KindP2P || mention) && autoreply.ValidText(t.Incoming, 1200) && autoreply.ValidText(actual, 600) {
			t.Replay, t.Actual, t.Status = true, actual, autoreply.Queued
			return &t, nil
		}
		actual = ""
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return nil, sql.ErrNoRows
}
