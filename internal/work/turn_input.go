package work

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
)

var (
	ErrSteerUnconfirmed = errors.New("插话结果未确认，请核对原会话，避免重复发送。")
	ErrSteerUnrecorded  = errors.New("已追加，但记录保存失败，请勿重发")
)

// An executor may accept input for its current turn without exposing any
// of the local node's management commands to the paired workbench.
type turnInput interface {
	InputTicket(string) string
	Steer(ctx context.Context, task, ticket, text string) error
}

type pairedInput struct {
	link      *remoteLink
	workspace string
}

func (m *Manager) liveInput(task store.Task) turnInput {
	if task.Team != nil && task.Team.Priorities.Active != nil {
		return nil
	}
	if (!isMain(task) && !ordinaryTask(task)) || task.Status != store.TaskRunning || task.PendingApprovals != 0 {
		return nil
	}
	l, _ := m.link(task.Node)
	if local, ok := localNode(l); ok {
		return local
	}
	remote, ok := l.(*remoteLink)
	if !ok || !remote.paired || remote.syncingTasks.Load() || task.Workspace == "" || !agent.SupportsLiveInput(task.Runtime) {
		return nil
	}
	if !remote.turnInput.Load() && !remote.Info(context.Background()).TurnInput && !remote.recheckInput.Swap(false) {
		return nil
	}
	return pairedInput{remote, task.Workspace}
}

func (m *Manager) InputTicket(task store.Task) string {
	if input := m.liveInput(task); input != nil {
		return input.InputTicket(task.ID)
	}
	return ""
}

// Recheck on the same connection that will receive the message. A reconnect
// between lookup and submission cannot redirect this call to a new owner.
func (m *Manager) inputFor(task store.Task, ticket string) turnInput {
	if ticket == "" {
		return nil
	}
	input := m.liveInput(task)
	if input == nil || input.InputTicket(task.ID) != ticket {
		return nil
	}
	return input
}

func sendTurnInput(ctx context.Context, input turnInput, id, ticket, text string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := input.Steer(ctx, id, ticket, text)
	if errors.Is(err, agent.ErrLiveInputUnconfirmed) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return ErrSteerUnconfirmed
	}
	return err
}

func (p pairedInput) InputTicket(id string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	raw, err := p.link.callResult(ctx, "turn_ticket", node.TurnInputRequest{TaskID: id, Workspace: p.workspace})
	if err != nil {
		// After reconnect an old resident may not advertise its worker.
		// A slow first lookup is inconclusive. Allow the next refresh to
		// check again, but stop on the legacy worker's definitive reply.
		if !p.link.turnInput.Load() && err.Error() != "unknown method turn_ticket" {
			p.link.recheckInput.Store(true)
		}
		return ""
	}
	var ticket *string
	if json.Unmarshal(raw, &ticket) != nil || ticket == nil {
		return ""
	}
	p.link.turnInput.Store(true)
	return *ticket
}

func (p pairedInput) Steer(ctx context.Context, id, ticket, text string) error {
	raw, err := p.link.callResult(ctx, "turn_steer", node.TurnInputRequest{
		TaskID: id, Workspace: p.workspace, Ticket: ticket, Text: text,
	})
	if err != nil {
		return err
	}
	var result node.TurnInputResult
	if json.Unmarshal(raw, &result) != nil || result.Unconfirmed || !result.Accepted {
		return ErrSteerUnconfirmed
	}
	return nil
}
