package work

import (
	"context"
	"time"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/dialog"
	"github.com/yintamaa/life-agent/pkg/priority"
)

// An answer to a standalone check-in must not apply commands. Leave mixed
// batches, supervised work and active goals on their usual execution path.
func isCheckIn(t store.Task) bool {
	tm := t.Team
	return isMain(t) && !t.Automatic && t.ConversationID == "" && t.ParentID == "" &&
		tm.Priorities.Active == nil && !tm.Goal.Open() && tm.Briefing == "" &&
		len(tm.InFlightSignals) == 0 && len(tm.InFlightInbox) == 1 &&
		priority.AsksForCheckIn(tm.InFlightInbox[0])
}

func (m *Manager) prepareCheckIn(ctx context.Context, t store.Task, turn *node.TurnReq) {
	now := time.Now()
	snapshot, err := m.store.CheckIn(ctx, now, len(t.Team.Questions), priority.OnlyDecisions(t.Team.InFlightInbox[0]))
	guidance := "当前无法核对工作台。只回答暂时无法核对，请到「今天」刷新或稍后再问。不要把缺少数据说成没有待办。不要使用工具，不输出 xiaoci 动作。"
	if err != nil {
		snapshot = priority.CheckIn{Next: "unavailable"}
	} else {
		guidance = snapshot.Guidance()
	}
	_, _ = m.store.AppendTaskEvent(ctx, t.ID, "today_context", map[string]any{"check_in": snapshot}, now)
	turn.Prompt += "\n" + guidance
	if turn.Chat != nil {
		turn.Chat.Instructions += "\n" + guidance
		turn.Chat.Prompt = dialog.Prompt(t.Team.InFlightInbox[0], "", "")
	}
}
