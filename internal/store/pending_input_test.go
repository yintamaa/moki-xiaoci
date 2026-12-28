package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/triage"
)

func TestWithdrawalAtomicAndExpiring(t *testing.T) {
	ctx := t.Context()
	tri, err := triage.New(triage.Config{})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "withdraw.db")
	open := func() *Store {
		t.Helper()
		s, err := Open(path, tri)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	if err := s.CreateTask(ctx, Task{ID: "t", Status: TaskRunning}); err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	reserve := func(key, payload string) {
		t.Helper()
		if err := s.SavePendingInput(ctx, "t", []byte(payload)); err != nil {
			t.Fatal(err)
		}
		if op, err := s.BeginBoundOp(ctx, key, WithdrawalScope("t")+"hash"); err != nil || op != nil {
			t.Fatalf("reserve %s: %v %v", key, op, err)
		}
	}
	count := func(want int) {
		t.Helper()
		var got int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM task_withdrawals").Scan(&got); err != nil || got != want {
			t.Fatalf("%d retained rows, want %d: %v", got, want, err)
		}
	}
	const payload = `{"id":"ticket","text":"two\nlines","effort":"","error":"private","Inherited":"high"}`
	const key = "task-action|original"
	reserve(key, payload)
	// A mismatched durable ticket or a late failure while saving the
	// receipt must roll back both the removal and the temporary copy.
	if err := s.WithdrawPendingInput(ctx, "t", "wrong", key); err == nil {
		t.Fatal("accepted stale ticket")
	}
	exec(`CREATE TRIGGER block_receipt BEFORE UPDATE ON client_ops
 BEGIN SELECT RAISE(ABORT,'simulated receipt failure'); END`)
	if err := s.WithdrawPendingInput(ctx, "t", "ticket", key); err == nil {
		t.Fatal("expected receipt failure")
	}
	count(0)
	if rows, err := s.PendingInputs(ctx); err != nil || string(rows["t"]) != payload {
		t.Fatal("pending message lost during rollback", err)
	}
	if _, status, err := s.GetWithdrawal(ctx, "t", key); err != nil || status != 0 {
		t.Fatalf("partial commit: %d %v", status, err)
	}
	exec("DROP TRIGGER block_receipt")
	minExpiry := time.Now().Add(24 * time.Hour).UnixMilli()
	if err := s.WithdrawPendingInput(ctx, "t", "ticket", key); err != nil {
		t.Fatal(err)
	}
	var expires int64
	if err := s.db.QueryRowContext(ctx, "SELECT expires_at FROM task_withdrawals").Scan(&expires); err != nil ||
		expires < minExpiry || expires > time.Now().Add(24*time.Hour).UnixMilli() {
		t.Fatalf("wrong expiration: %d %v", expires, err)
	}
	s.Close()
	s = open()
	if rows, err := s.PendingInputs(ctx); err != nil || len(rows) != 0 {
		t.Fatal("withdrawn message is sendable after restart", err)
	}
	if item, status, err := s.GetWithdrawal(ctx, "t", key); err != nil || status != 204 ||
		item.Text != "two\nlines" || item.Effort == nil || *item.Effort != "" {
		t.Fatal("lost explicit empty effort or original text", err)
	}
	// An overdue row is unreadable even before physical cleanup.
	exec("UPDATE task_withdrawals SET expires_at=0")
	if _, _, err := s.GetWithdrawal(ctx, "t", key); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("expired text returned", err)
	}
	count(1)
	reserve("task-action|new", `{"id":"new","text":"Z"}`)
	if err := s.WithdrawPendingInput(ctx, "t", "new", "task-action|new"); err != nil {
		t.Fatal(err)
	}
	count(1)
	if item, _, err := s.GetWithdrawal(ctx, "t", "task-action|new"); err != nil || item.Text != "Z" || item.Effort != nil {
		t.Fatal("new withdrawal mixed with expired record", err)
	}
	exec("UPDATE task_withdrawals SET expires_at=0")
	s.Close()
	s = open()
	count(0)
	if op, err := s.GetOp(ctx, key); err != nil || op.Status != 204 || op.Body != "" {
		t.Fatalf("receipt was changed, dropped or contains the draft: %v %v", op, err)
	}
}
