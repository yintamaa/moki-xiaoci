package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// A task can have at most one pending input. Never put it into the transcript
// before dispatch. The payload also carries the inherited effort and any error.
func (s *Store) SavePendingInput(ctx context.Context, id string, payload []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if payload == nil {
		_, err := s.db.ExecContext(ctx, "DELETE FROM task_pending_input WHERE task_id=?", id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO task_pending_input(task_id,payload) VALUES (?,?)
 ON CONFLICT(task_id) DO UPDATE SET payload=excluded.payload`, id, payload)
	return err
}

func (s *Store) PendingInputs(ctx context.Context) (map[string][]byte, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT task_id,payload FROM task_pending_input")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string][]byte)
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		result[id] = data
	}
	return result, rows.Err()
}

// Withdrawal is the only part of a pending input that can return to an
// editor. Never retain its ticket, execution error or inherited settings.
type Withdrawal struct {
	Text   string  `json:"text"`
	Effort *string `json:"effort,omitempty"`
}

const withdrawalPrefix = "withdraw:"

// Scope the fingerprint of opted-in actions without changing the operation
// key. A lookup can identify an in-flight or failed withdrawal for this task
// without the original ticket. Ordinary action fingerprints stay unchanged.
func WithdrawalScope(taskID string) string {
	return fmt.Sprintf("%s%x:", withdrawalPrefix, sha256.Sum256([]byte(taskID)))
}

// SteerScope lets a device check a previous submission without keeping the
// original turn ticket. A queue or withdrawal receipt cannot confirm a steer.
func SteerScope(taskID string) string {
	return fmt.Sprintf("steer:%x:", sha256.Sum256([]byte(taskID)))
}

func (s *Store) GetSteerOp(ctx context.Context, id, key string) (Op, error) {
	var op Op
	err := s.db.QueryRowContext(ctx, `SELECT status, body FROM client_ops
WHERE key=? AND fingerprint GLOB ?`, key, SteerScope(id)+"*").Scan(&op.Status, &op.Body)
	return op, err
}

// RejectInterruptedWithdrawals is only for Hub startup, before accepting
// commands. A committed withdrawal always has a 204 in the same transaction.
// An abandoned reservation therefore cannot have removed the queued message.
func (s *Store) RejectInterruptedWithdrawals(ctx context.Context) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.db.ExecContext(ctx, `UPDATE client_ops SET status=409, body=?
 WHERE status=0 AND fingerprint GLOB ?`, "工作台重启前未完成撤回，请核对待发消息。", withdrawalPrefix+"*")
	return err
}

// WithdrawPendingInput moves exactly one durable ticket into the temporary
// recovery slot and commits its success receipt in the same transaction.
func (s *Store) WithdrawPendingInput(ctx context.Context, id, ticket, key string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var data []byte
	if err := tx.QueryRowContext(ctx, "DELETE FROM task_pending_input WHERE task_id=? RETURNING payload", id).Scan(&data); err != nil {
		return err
	}
	var pending struct {
		ID string `json:"id"`
		Withdrawal
	}
	if err := json.Unmarshal(data, &pending); err != nil || ticket == "" || pending.ID != ticket || pending.Text == "" {
		return ErrOpMismatch
	}
	now := time.Now()
	if _, err := tx.ExecContext(ctx, "DELETE FROM task_withdrawals WHERE expires_at <= ?", now.UnixMilli()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_withdrawals(operation,task_id,text,effort,expires_at)
 VALUES (?,?,?,?,?)`, key, id, pending.Text, pending.Effort, now.Add(24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE client_ops SET status=204, body=''
 WHERE key=? AND status=0 AND fingerprint GLOB ?`, key, WithdrawalScope(id)+"*")
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrOpMismatch
	}
	return tx.Commit()
}

// GetWithdrawal never claims the key or consults the current pending input.
// Expired or acknowledged text is unavailable even if the 204 outlives it.
func (s *Store) GetWithdrawal(ctx context.Context, id, key string) (Withdrawal, int, error) {
	var item Withdrawal
	var status int
	var text sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT o.status, w.text, w.effort FROM client_ops o
 LEFT JOIN task_withdrawals w ON w.operation=o.key AND w.task_id=? AND w.expires_at>?
 WHERE o.key=? AND o.fingerprint GLOB ?`, id, time.Now().UnixMilli(), key, WithdrawalScope(id)+"*").
		Scan(&status, &text, &item.Effort)
	if err == nil && status == 204 && !text.Valid {
		err = sql.ErrNoRows
	}
	item.Text = text.String
	return item, status, err
}

func (s *Store) ClearWithdrawal(ctx context.Context, id, key string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.db.ExecContext(ctx, "DELETE FROM task_withdrawals WHERE task_id=? AND operation=?", id, key)
	return err
}
