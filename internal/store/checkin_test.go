package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/todo"
)

func TestCheckInUsesRealWorkNotIdleOrAutomatic(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	now := time.Now()
	for _, task := range []Task{
		{ID: "run", Status: TaskRunning}, {ID: "queue", Status: TaskQueued},
		{ID: "auto", Status: TaskRunning, Automatic: true}, {ID: "lead", Status: TaskIdle, Team: &Team{Role: TeamLead, Phase: PhasePlanReady}},
		{ID: "parent", Status: TaskRunning, Team: &Team{Role: TeamMain}},
		{ID: "child", Status: TaskRunning, ParentID: "lead"}, {ID: "idle", Status: TaskIdle}, {ID: "failed", Status: TaskFailed},
	} {
		if err := s.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []Note{{ID: "a", TaskID: "run", State: NoteNeedsUser}, {ID: "b", TaskID: "child", State: NoteReview}, {ID: "closed", TaskID: "idle", State: NoteClosed}} {
		if err := s.CreateNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []todo.Change{{ID: "sample", Title: "不向模型提供的待办名称", Due: now.AddDate(0, 0, -1).Format(time.DateOnly)}, {ID: "done", Title: "已完成", Done: true}} {
		if err := s.SavePersonal(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := s.CheckIn(ctx, now, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Next != "decision" || snapshot.Running != 2 || snapshot.Plans != 1 || snapshot.Questions != 1 || snapshot.Decisions != 1 || snapshot.Delegated != 1 || snapshot.Late != 1 || snapshot.Undated != 0 {
		t.Errorf("%+v", snapshot)
	}
	for _, a := range []Approval{{ID: "active", TaskID: "run", Input: "tool-input", ExpiresAt: now.Add(time.Minute)}, {ID: "expired", TaskID: "queue", ExpiresAt: now.Add(-time.Minute)}} {
		if err := s.CreateApproval(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err = s.CheckIn(ctx, now, 1, false)
	if err != nil || snapshot.Next != "approval" || snapshot.Approvals != 1 {
		t.Fatal(snapshot, err)
	}
	content, _ := json.Marshal(snapshot)
	if strings.Contains(string(content), "待办名称") || strings.Contains(string(content), "tool-input") {
		t.Fatal("raw metadata recorded")
	}
}
