package work

import (
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/managed"
)

func TestManagedReviewRequiresFreshSessionAtResultAndAcceptance(t *testing.T) {
	ctx := t.Context()
	m, rt, p := managedSetup(t, managed.Git)
	rt.reply = managedScript(t, p.Mode, false)
	r := managedStart(t, m, p, 0)
	for i := 0; i < 32; i++ {
		r = managedTick(t, m, r.ID)
		if s := r.Step(); s != nil && s.Kind == managed.Review && s.Task != "" && s.State == managed.Running {
			break
		}
	}
	if r.Step() == nil || r.Step().Kind != managed.Review || r.Step().Task == "" {
		t.Fatal("no active review", r.State, r.Problem)
	}
	first := r.Step().Task
	earlier, err := m.store.GetTask(ctx, r.Previous(managed.Execute).Task)
	if err != nil || earlier.SessionID == "" {
		t.Fatal("missing execution session", err)
	}
	replace := func(id, session string) {
		t.Helper()
		if err := m.store.UpdateTask(ctx, id, store.TaskPatch{SessionID: &session}); err != nil {
			t.Fatal(err)
		}
	}
	// A distinct read-only task may still resume the editor's native session.
	replace(first, earlier.SessionID)
	r = managedTick(t, m, r.ID)
	if r.State != managed.Blocked || r.Step().Kind != managed.Review || r.Step().Output != r.Problem || r.Step().Lesson != "" || r.Repairs != 0 || !strings.Contains(r.Problem, "会话") || strings.Contains(r.Problem, earlier.SessionID) {
		t.Fatal("reused session counted", r.State, r.Problem)
	}
	retry := func() {
		t.Helper()
		if _, err = m.ManagedAction(ctx, r.ID, managed.Command{Action: "retry", Revision: r.Revision}); err != nil {
			t.Fatal(err)
		}
		r = managedUntil(t, m, r.ID, managed.Ready)
	}
	retry()
	task, err := m.store.GetTask(ctx, r.Previous(managed.Review).Task)
	if err != nil || task.ID == first || task.SessionID == "" || task.SessionID == earlier.SessionID {
		t.Fatal("no fresh retry", err)
	}
	accept := func() (managed.Run, error) {
		return m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Revision: r.Revision, Version: r.Head})
	}
	replace(task.ID, earlier.SessionID)
	r, err = accept()
	if err == nil || r.State != managed.Blocked || r.AcceptedAt != 0 || !strings.Contains(r.Problem, "会话") {
		t.Fatal("accepted a stale session", r.State, err)
	}
	replace(task.ID, task.SessionID)
	retry()
	r, err = accept()
	if err != nil || r.State != managed.Accepted {
		t.Fatal("valid receipt rejected", r.State, err)
	}
}
