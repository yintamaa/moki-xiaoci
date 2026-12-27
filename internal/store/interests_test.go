package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/memory"
)

func TestRecentInterestsDirectOrdinaryOnlyAndPauseBoundary(t *testing.T) {
	ctx, s := t.Context(), newStore(t)
	now := time.Now().Add(-time.Minute)
	put := func(task Task, at time.Time, fields map[string]any) {
		t.Helper()
		if err := s.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if fields == nil {
			fields = map[string]any{}
		}
		fields["text"] = "怎样改善界面？"
		if _, err := s.AppendTaskEvent(ctx, task.ID, "user", fields, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, task := range []Task{
		{ID: "auto", Automatic: true}, {ID: "child", ParentID: "p"}, {ID: "private", Team: &Team{Role: TeamMain}},
		{ID: "team", Team: &Team{Role: TeamLead}}, {ID: "message", ConversationID: "im"},
	} {
		put(task, now, nil)
	}
	put(Task{ID: "expired"}, now.AddDate(0, 0, -7), nil)
	put(Task{ID: "future"}, now.Add(time.Second), nil)
	put(Task{ID: "source"}, now, map[string]any{"mode": "priority"})
	put(Task{ID: "learned"}, now, map[string]any{"memory": MemoryReceipt{Action: "saved"}})
	put(Task{ID: "a"}, now.Add(-time.Minute), nil)
	put(Task{ID: "b"}, now.Add(-2*time.Minute), nil)
	put(Task{ID: "c"}, now, map[string]any{"mode": "steer"})
	for _, typ := range []string{"result", "text", "user"} {
		if _, err := s.AppendTaskEvent(ctx, "a", typ, map[string]string{"text": "交互太复杂"}, now.Add(-time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	read := func(when time.Time, n int) memory.Interests {
		t.Helper()
		r, err := s.RecentInterests(ctx, when)
		if err != nil || len(r.Recent) != n {
			t.Fatal(r, err)
		}
		return r
	}
	view := read(now, 1).Recent[0]
	if view.Count != 3 || view.Examples[0].Task != "c" || view.Examples[1].Task != "a" || view.Examples[1].Seq != 4 {
		t.Fatal(view)
	}
	if err := s.SetCursor(ctx, "knowledge", "interest/experience", "no"); err != nil {
		t.Fatal(err)
	}
	hidden := read(now, 0)
	if len(hidden.Hidden) != 1 || len(hidden.Hidden[0].Examples) > 0 {
		t.Fatal(hidden)
	}
	if err := s.SetCursor(ctx, "knowledge", "interest/experience", "yes"); err != nil {
		t.Fatal(err)
	}
	read(now, 1)
	if err := s.SetLearning(ctx, false); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"l", "m", "n"} {
		put(Task{ID: id}, time.Now(), nil)
	}
	read(time.Now(), 0)
	if err := s.SetLearning(ctx, true); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Second)
	read(later, 0)
	for _, id := range []string{"p", "q", "r"} {
		put(Task{ID: id}, later, nil)
	}
	if fresh := read(later, 1); fresh.Recent[0].Count != 3 {
		t.Fatal(fresh)
	}
}

func TestInterestCountSurvivesCurrentReferenceLookup(t *testing.T) {
	ctx, s := t.Context(), newStore(t)
	k, err := s.SaveKnowledge(ctx, Knowledge{State: "active", Kind: "偏好", Title: "确认过的标题", Body: "正文"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"interests": 2, "included": []memory.Reference{{ID: k.ID, Updated: k.Updated}}})
	events := []TaskEvent{{Type: "memory_context", Payload: raw}}
	if err := s.LabelMemoryEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	if got := string(events[0].Payload); !strings.Contains(got, `"interests":2`) || !strings.Contains(got, "确认过的标题") {
		t.Fatal(got)
	}
}
