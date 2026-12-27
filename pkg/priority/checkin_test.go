package priority

import (
	"strings"
	"testing"
	"time"
)

func TestCheckInOnlyForADirectQuestion(t *testing.T) {
	for _, s := range []string{
		"小刺，我回来了，现在最该先看什么？", "我刚回来，今天该先做啥？", "今天有什么需要我处理的？",
		"现在有什么要我管？", "今天还有哪些待办？", "还有什么等我拍板？", "今天的重点是什么？",
		"我有需要处理的事吗？", "What needs my attention today?", "I'm back. What should I do first?",
	} {
		if !AsksForCheckIn(s) {
			t.Errorf("missed %q", s)
		}
	}
	for _, s := range []string{"", "我回来了", "先看什么", "下一步先做什么？", "今天的会我该先看什么？",
		"他问今天有什么待办", "翻译：我回来了，先做什么？", "不要看待办，我回来先干啥？",
		"请发给同事：今天有什么需要我决定的？", "以后每天都告诉我先做什么", "小刺，我回来了，先做什么？请直接执行",
		"现在有什么要我管？\n替我回复", "今天有什么待办？\n示例", "Explain 'What needs my attention?'",
	} {
		if AsksForCheckIn(s) {
			t.Errorf("indirect %q", s)
		}
	}
}

func TestCheckInSeparatesDecisionsAndPreparedWork(t *testing.T) {
	now := time.Date(2026, 12, 25, 22, 10, 0, 0, time.Local)
	row := func(id string, day string, state string) AgendaItem {
		item := AgendaItem{Item: Item{Title: "不转交标题", Day: day}, Ref: Ref{ID: id, Revision: 3, Personal: true}}
		if state != "" {
			item.Handoff = &Receipt{Task: "hidden-session", State: state, Revision: 3}
		}
		return item
	}
	list := []AgendaItem{row("delegated", "2026-12-22", "working"), row("private-id", "2026-12-24", ""), row("due", "2026-12-25", ""), row("open", "", ""), row("later", "2026-12-29", "")}
	c := CheckIn{}.Prioritize(now, list)
	if c.Preparing != 1 || c.Late != 1 || c.Today != 1 || c.Undated != 1 || c.Next != "late" || c.First == nil || *c.First != list[1].Ref {
		t.Fatalf("brief %+v", c)
	}
	for _, secret := range []string{"private-id", "不转交标题", "hidden-session"} {
		if strings.Contains(c.Guidance(), secret) {
			t.Fatal("raw content in prompt")
		}
	}
	for _, tc := range []struct {
		stats CheckIn
		want  string
	}{
		{CheckIn{Approvals: 1, Plans: 1}, "approval"}, {CheckIn{Questions: 1}, "decision"},
		{CheckIn{Decisions: 1}, "decision"}, {CheckIn{Plans: 1}, "plan"},
	} {
		got := tc.stats.Prioritize(now, list)
		if got.Next != tc.want || got.First != nil || got.Late != 1 {
			t.Errorf("got %+v", got)
		}
	}
	if c := c.Prioritize(now, list[:1]); c.Next != "running" || c.Preparing != 1 || c.First != nil {
		t.Errorf("%+v", c)
	}
	if c := c.Prioritize(now, list[4:]); c.Next != "clear" || c.First != nil {
		t.Errorf("%+v", c)
	}
	for _, tc := range []struct {
		state    string
		revision int64
		want     string
	}{
		{"replied", 3, "reply"}, {"replied", 2, "today"}, {"queued", 2, "check"}, {"approval", 3, "check"}, {"check", 3, "check"}, {"working", 3, "running"},
	} {
		item := row("x", "2026-12-25", tc.state)
		item.Handoff.Revision = tc.revision
		if got := c.Prioritize(now, []AgendaItem{item}); got.Next != tc.want {
			t.Errorf("%+v => %+v", tc, got)
		}
	}
	late := row("at", "2026-12-26", "")
	late.Due = now.Add(90 * time.Minute).UnixMilli()
	if got := c.Prioritize(now, []AgendaItem{late}); got.Next != "urgent" || got.Urgent != 1 {
		t.Error(got)
	}
}

func TestCheckInRespondsToDecisionQuestionsWithoutInventingObligations(t *testing.T) {
	now := time.Now()
	items := []AgendaItem{
		{Ref: Ref{ID: "overdue"}, Item: Item{Day: "2010-01-01"}},
		{Ref: Ref{ID: "user"}, Item: Item{Advice: "decide"}},
	}
	c := CheckIn{DecisionsOnly: OnlyDecisions("今天还有什么要我拍板？"), Running: 5}
	got := c.Prioritize(now, items)
	if got.Next != "decide_item" || got.First == nil || got.First.ID != "user" || got.Late != 0 || got.Running != 0 {
		t.Fatalf("%+v", got)
	}
	empty := c.Prioritize(now, items[:1])
	if empty.Next != "no_decision" || empty.First != nil || strings.Contains(empty.Guidance(), "0") {
		t.Fatalf("%+v", empty)
	}
}
