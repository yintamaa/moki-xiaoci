package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
)

var ErrCommandChanged = errors.New("指令设置或任务已变化，请刷新后核对")

type CommandChat struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Prefix   string `json:"prefix"`
	Direct   bool   `json:"direct"`
	Revision int64  `json:"revision"`
}

// Remain reachable for revocation even if the connector is disconnected.
func (s *Store) CommandChats(ctx context.Context) ([]CommandChat, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.title,c.kind,k.value FROM conversations c JOIN cursors k
 ON c.source=k.source AND k.key='command:'||c.native_id WHERE c.source=? ORDER BY c.last_message_at DESC`, prioritySource)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CommandChat{}
	for rows.Next() {
		var item CommandChat
		var raw string
		if err = rows.Scan(&item.ID, &item.Title, &item.Kind, &raw); err != nil {
			return nil, err
		}
		p, err := channel.DecodeCommands(raw, "")
		if err != nil {
			return nil, err
		}
		if p.Enabled() {
			item.Direct, item.Prefix, item.Revision = p.Direct, p.Prefix, p.Revision
			out = append(out, item)
		}
	}
	return out, rows.Err()
}

func commandPreference(ctx context.Context, q replyReader, c channel.Conversation) (channel.CommandPreference, error) {
	var raw string
	err := q.QueryRowContext(ctx, "SELECT value FROM cursors WHERE source=? AND key=?", c.Source, "command:"+c.NativeID).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return channel.CommandPreference{}, err
	}
	return channel.DecodeCommands(raw, c.NativeID)
}

// ChangeCommands serializes a new per-chat grant with command ingestion,
// cancellation and the final send reservation. Never resume old requests
// under a new binding, even if both settings look identical.
func (s *Store) ChangeCommands(ctx context.Context, c channel.Conversation, cfg channel.CommandConfig, revision int64) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old, err := commandPreference(ctx, tx, c)
	if err != nil {
		return err
	}
	if old.Revision != revision {
		return ErrCommandChanged
	}
	// A second save without a change is not a revocation. This also protects
	// existing drafts when a client resubmits its current settings.
	if old.Revision > 0 && old.Agent == cfg.Agent && old.Direct == cfg.Direct &&
		old.Mention == cfg.Mention && old.Prefix == cfg.Prefix && old.Closing == cfg.Closing &&
		old.Binding == cfg.Binding && old.Placement == cfg.Placement {
		return nil
	}
	cfg.Revision = old.Revision + 1
	if !cfg.Enabled() {
		cfg = channel.CommandConfig{Revision: cfg.Revision}
	}
	data, err := json.Marshal(channel.CommandPreference{CommandConfig: cfg, Since: time.Now()})
	if err != nil {
		return err
	}
	if _, err = channel.DecodeCommands(string(data), c.NativeID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cursors(source,key,value) VALUES(?,?,?)
 ON CONFLICT(source,key) DO UPDATE SET value=excluded.value`, c.Source, "command:"+c.NativeID, string(data))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO owner_stops(run_id)
 SELECT id FROM workflow_runs WHERE state IN ('waiting','running','draft','failed')
 AND json_extract(data,'$.conversation_id')=? AND json_extract(data,'$.trigger.owner')=1`, c.ID)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changed("workflows")
	}
	return err
}

func (s *Store) PendingCommands(ctx context.Context) ([]WorkflowRun, error) {
	return listRecords[WorkflowRun](ctx, s.db, `SELECT data FROM workflow_runs w
 WHERE state='waiting' AND json_extract(data,'$.trigger.direct')=1
 AND NOT EXISTS(SELECT 1 FROM owner_stops o WHERE o.run_id=w.id) ORDER BY rowid LIMIT 24`)
}

// Never take a stale model result or let reviewed and direct replies race.
// Called with the same writer lock used by ChangeCommands and /stop.
func (s *Store) checkOwnerRun(ctx context.Context, r *WorkflowRun) error {
	var revision int
	var stopped bool
	if err := s.db.QueryRowContext(ctx, `SELECT json_extract(data,'$.revision'),
 EXISTS(SELECT 1 FROM owner_stops WHERE run_id=?) FROM workflow_runs WHERE id=?`, r.ID, r.ID).Scan(&revision, &stopped); err != nil {
		// Legacy confirmation-only adapters may initialize a run via SaveRun.
		// A live command is always inserted atomically with the source message.
		if errors.Is(err, sql.ErrNoRows) && r.Revision == 0 && r.Trigger.CommandRevision == 0 && !r.Trigger.Direct && r.Trigger.Proof == "" {
			return nil
		}
		return err
	}
	if revision != r.Revision {
		return ErrCommandChanged
	}
	if r.State == RunCancelled || r.State == RunDone || r.State == RunSent || r.State == RunUncertain {
		return nil
	}
	if stopped {
		return ErrCommandChanged
	}
	if r.Trigger.CommandRevision > 0 {
		c, err := s.GetConversation(ctx, r.ConversationID)
		if err != nil {
			return err
		}
		p, err := commandPreference(ctx, s.db, c)
		if err != nil || !p.Enabled() || p.Revision != r.Trigger.CommandRevision || p.Direct != r.Trigger.Direct {
			return ErrCommandChanged
		}
	}
	return nil
}

// CommandVoice shares the existing human-only style selection. Detailed
// examples stay out of workflow history, including after a style reset.
func (s *Store) CommandVoice(ctx context.Context, c channel.Conversation, at time.Time, binding string) (autoreply.Input, error) {
	p, err := s.ReplySettings(ctx, c.ID)
	if err != nil {
		return autoreply.Input{}, err
	}
	if binding == "" || p.Binding != "" && p.Binding != binding {
		return autoreply.Input{}, ErrCommandChanged
	}
	p.Current = &autoreply.Turn{At: ms(at), Status: autoreply.Queued}
	in, err := s.ReplyInput(ctx, c, p)
	in.Context = nil
	return in, err
}
