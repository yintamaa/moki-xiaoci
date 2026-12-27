package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/memory"
)

func TestMemoryActivityCountsOnlyVisibleCurrentVersions(t *testing.T) {
	ctx, s := t.Context(), newStore(t)
	now := time.Now()
	active := Knowledge{ID: "live", Updated: 15, State: "active"}
	moved := Knowledge{ID: "old", Updated: 14, State: "archive"}
	appendReceipt := func(task, kind string, at time.Time, ref memory.Reference) {
		t.Helper()
		if _, err := s.AppendTaskEvent(ctx, task, kind, map[string]any{"included": []memory.Reference{ref, ref, {ID: "other", Updated: 15}, {ID: moved.ID, Updated: moved.Updated}}}, at); err != nil {
			t.Fatal(err)
		}
	}
	ref := memory.Reference{ID: active.ID, Updated: active.Updated}
	appendReceipt("expired", "memory_context", now.AddDate(0, 0, -7), ref)
	appendReceipt("newer", "memory_context", now.Add(-time.Minute), ref)
	appendReceipt("older", "memory_context", now.Add(-2*time.Minute), ref)
	appendReceipt("future", "memory_context", now.Add(time.Hour), ref)
	appendReceipt("not-a-receipt", "user", now, ref)
	appendReceipt("changed", "memory_context", now, memory.Reference{ID: active.ID, Updated: active.Updated - 1})
	got, err := s.RecentMemory(ctx, []Knowledge{active, moved}, now)
	if err != nil || len(got) != 1 || got[active.ID] != (MemoryActivity{Updated: active.Updated, Task: "newer", Count: 2, At: now.Add(-time.Minute).UnixMilli()}) {
		t.Fatal(got, err)
	}
	active.Updated++
	if got, err = s.RecentMemory(ctx, []Knowledge{active}, now); err != nil || len(got) > 0 {
		t.Fatal(got, err)
	}
}

func TestMemoryActivityOnlyLinksTheMatchingAnswer(t *testing.T) {
	ctx, s, now := t.Context(), newStore(t), time.Now()
	item := Knowledge{ID: "mem", State: "active", Updated: 44}
	ref := memory.Reference{ID: item.ID, Updated: item.Updated, Reason: "delivery"}
	for _, tc := range []struct {
		name, boundary, answer string
		want                   bool
	}{
		{"assistant", "state", "第一份答复", true},
		{"tool", "tool", "请看附件", true},
		{"error", "error", "其他答复", false},
		{"superseded", "memory_context", "其他答复", false},
		{"another", "user", "其他答复", false},
		{"cancelled", "cancelled", "其他答复", false},
		{"empty", "state", "   \n", false},
		{"control", "state", "```xiaoci\n{}\n```", false},
		{"failed", "state", "a runtime error", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now = now.Add(time.Second)
			push := func(kind string, data any) int64 {
				t.Helper()
				seq, err := s.AppendTaskEvent(ctx, tc.name, kind, data, now)
				if err != nil {
					t.Fatal(err)
				}
				return seq
			}
			push("memory_context", map[string]any{"included": []memory.Reference{ref}})
			push(tc.boundary, map[string]string{"text": "something else"})
			first := push("result", map[string]any{"text": tc.answer, "is_error": tc.name == "failed"})
			push("user", map[string]string{"text": "next"})
			push("result", map[string]string{"text": "unrelated"})
			got, err := s.RecentMemory(ctx, []Knowledge{item}, now)
			if err != nil {
				t.Fatal(err)
			}
			a := got[item.ID]
			if a.Task != tc.name || a.Reason != "delivery" || (tc.want && a.Reply != first) || (!tc.want && a.Reply != 0) {
				t.Fatal(a)
			}
		})
	}
}

func TestReviewLabelsResolveOnlyEarlierPersonalAnswers(t *testing.T) {
	ctx, s := t.Context(), newStore(t)
	now := time.Now()
	pref, err := s.SaveKnowledge(ctx, Knowledge{State: "active", Kind: "偏好", Title: "顺序", Body: "不回传个人正文"})
	if err != nil {
		t.Fatal(err)
	}
	ref := memory.Reference{ID: pref.ID, Updated: pref.Updated, Reason: "delivery"}
	push := func(kind string, payload any) int64 {
		t.Helper()
		at := now.Add(-time.Minute)
		if kind == "result" {
			at = now.Add(-10 * time.Second)
		}
		seq, err := s.AppendTaskEvent(ctx, "previous", kind, payload, at)
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	push("memory_context", map[string]any{"included": []memory.Reference{ref}})
	answer := push("result", map[string]any{"text": "不回传旧回答"})
	check := func(at time.Time, ref memory.Reference, want bool) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"included": []memory.Reference{ref}})
		events := []TaskEvent{{Type: "memory_context", At: at, Payload: raw}}
		if err := s.LabelMemoryEvents(ctx, events); err != nil {
			t.Fatal(err)
		}
		got := string(events[0].Payload)
		if strings.Contains(got, "不回传") || strings.Contains(got, "previous") != want ||
			strings.Contains(got, `"example"`) != want || strings.Contains(string(raw), "previous") {
			t.Fatal(got)
		}
		if want {
			var rows struct {
				Included []struct{ Example MemoryActivity }
			}
			if err := json.Unmarshal(events[0].Payload, &rows); err != nil || len(rows.Included) != 1 ||
				rows.Included[0].Example.Reply != answer || rows.Included[0].Example.Task != "previous" {
				t.Fatal(got)
			}
		}
	}
	check(now, ref, false)
	ref.Reason = "review"
	check(now, ref, true)
	check(now.Add(-2*time.Minute), ref, false)
	check(now.Add(-30*time.Second), ref, false) // request in flight at review time
	check(now.Add(-10*time.Second), ref, false) // same millisecond is ambiguous
	ref.Project = "workspace"
	check(now, ref, false)
	ref.Project = ""
	ref.Updated--
	check(now, ref, false)
	ref.Updated++
	if err := s.DeleteKnowledge(ctx, pref.ID, pref.Updated); err != nil {
		t.Fatal(err)
	}
	check(now, ref, false)
}

func TestMemoryPreferencesFilterBeforeLimit(t *testing.T) {
	ctx, s := t.Context(), newStore(t)
	entry, err := s.SaveKnowledge(ctx, Knowledge{Title: "语言", Kind: "偏好", Body: "中文", State: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`WITH RECURSIVE nos(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM nos WHERE n<151)
INSERT INTO knowledge SELECT 'p'||n,'语言','中文','偏好','workspace','','active',?+n FROM nos`, entry.Updated); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PersonalPreferenceCount(ctx); err != nil || got != 1 {
		t.Fatal(got, err)
	}
	for _, filter := range []KnowledgeFilter{{State: "active", PersonalPreferences: true}, {State: "active", ID: entry.ID, Query: "语言"}} {
		items, err := s.ListKnowledge(ctx, filter)
		if err != nil || len(items) != 1 || items[0].ID != entry.ID {
			t.Fatal(err, len(items))
		}
	}
}

func TestPersonalReviewKeepsEvidenceSeparateFromItsOwnQuestions(t *testing.T) {
	ctx, s := t.Context(), newStore(t)
	entry, err := s.SaveKnowledge(ctx, Knowledge{Title: "这是整理", Body: "交付时先说进度", Kind: "偏好", State: "active", Source: "三个话题的相同偏好 · other"})
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"one", "two", "three"} {
		if _, err := s.ObserveStyle(ctx, topic, "用英文回答"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SaveKnowledge(ctx, Knowledge{Title: "不要混入", Body: "项目条目", Kind: "偏好", Project: "other", State: "active"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	add := func(kind string, data any) {
		t.Helper()
		if _, err := s.AppendTaskEvent(ctx, "chat", kind, data, now); err != nil {
			t.Fatal(err)
		}
	}
	add("memory_context", map[string]any{"included": []memory.Reference{{ID: entry.ID, Updated: entry.Updated}}})
	add("result", map[string]string{"text": "私人答复根本不需要复制"})
	for range 2 {
		got, err := s.PersonalReview(ctx, now, 2200)
		if err != nil || len(got.Included) != 2 || strings.Contains(got.Text, "不要混入") || strings.Contains(got.Text, "私人答复") {
			t.Fatal(err, got)
		}
		note := got.ResponseInstructions()
		if !strings.Contains(note, "手动录入或整理，附带 1 次，有可核对的原答复") || !strings.Contains(note, "由三个话题归纳，附带 0 次") {
			t.Fatal(note)
		}
		add("memory_context", map[string]any{"included": got.Included})
		add("result", map[string]string{"text": "偏好回顾"})
	}
	entry.Body = "改口后的偏好"
	if _, err = s.SaveKnowledge(ctx, entry); err != nil {
		t.Fatal(err)
	}
	after, err := s.PersonalReview(ctx, now.Add(time.Second), 2200)
	if err != nil || strings.Contains(after.ResponseInstructions(), "附带 1 次") {
		t.Fatal(err, after)
	}
}
