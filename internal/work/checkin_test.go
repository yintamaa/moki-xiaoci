package work

import (
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/priority"
	"github.com/yintamaa/life-agent/pkg/todo"
	"strings"
	"testing"
)

func TestCheckInScopeAcrossRuntimes(t *testing.T) {
	m, st, _ := assistantRig(t, func(agent.Spec) string { return "" })
	ctx := t.Context()
	const q = "我回来了，现在最该先看什么？"
	if err := st.SavePersonal(ctx, todo.Change{ID: "test-private-item", Title: "不应出现在提示里"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "claude-code", "agy", "t3", "traecli"} {
		for _, session := range []string{"", "existing"} {
			main := store.Task{ID: "check-in", Team: &store.Team{Role: store.TeamMain, InFlightInbox: []string{q}}, SessionID: session, Runtime: name}
			req := node.TurnReq{Main: true, Runtime: name, Prompt: q}
			m.prepareAssistant(ctx, main, &req)
			prompts := []string{req.Prompt}
			if req.Chat != nil {
				prompts = append(prompts, req.Chat.Instructions+req.Chat.Prompt)
			}
			for _, prompt := range prompts {
				if !strings.Contains(prompt, "未设日期1") || strings.Contains(prompt, "不应出现") || strings.Contains(prompt, "test-private-item") {
					t.Errorf("bad %s prompt: %s", name, prompt)
				}
			}
		}
	}
	for _, change := range []func(*store.Task){
		func(t *store.Task) { t.Automatic = true }, func(t *store.Task) { t.ParentID = "x" },
		func(t *store.Task) { t.ConversationID = "c" }, func(t *store.Task) { t.Team.Role = store.TeamLead },
		func(t *store.Task) { t.Team.InFlightInbox = []string{q, q} }, func(t *store.Task) { t.Team.InFlightSignals = []string{"work"} },
		func(t *store.Task) { t.Team.Priorities.Active = &priority.Ref{ID: "draft"} },
	} {
		task := store.Task{Team: &store.Team{Role: store.TeamMain, InFlightInbox: []string{q}}}
		change(&task)
		if isCheckIn(task) {
			t.Errorf("unexpected check-in %+v", task)
		}
	}
}

func TestCheckInReplyCannotDispatch(t *testing.T) {
	m, st, _ := assistantRig(t, func(agent.Spec) string { return "先看今天\n```xiaoci\n[{\"op\":\"ask\",\"text\":\"never\"}]\n```" })
	ctx := t.Context()
	first, err := m.Ask(ctx, "我回来了，先做什么？")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "check-in", func() bool { main, _ := m.Main(ctx); return !main.Team.Awaiting && main.Status == store.TaskIdle })
	main, _ := m.Main(ctx)
	if len(main.Team.Questions) > 0 {
		t.Fatal("action applied")
	}
	ev, err := st.TaskEvents(ctx, first.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range ev {
		if e.Type == "today_context" {
			count++
		}
		if e.Type == EvActions {
			t.Fatal("dispatched an action")
		}
	}
	if count != 1 {
		t.Errorf("check-in receipts: %d", count)
	}
}
