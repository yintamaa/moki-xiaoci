package node

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/agent"
)

// PairedTurn opts one run_turn into live input without exposing any LocalTurn
// fields. Old residents forward the raw parameters and result unchanged.
type PairedTurn struct {
	TurnReq
	TurnInput bool `json:"turn_input,omitempty"`
}

type TurnInputSupport struct {
	TurnInput bool `json:"turn_input,omitempty"`
}

type TurnInputRequest struct {
	TaskID    string `json:"task_id"`
	Workspace string `json:"workspace"`
	Ticket    string `json:"ticket,omitempty"`
	Text      string `json:"text,omitempty"`
}

type TurnInputResult struct {
	Accepted    bool `json:"accepted,omitempty"`
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

func (r TurnReq) SupportsTurnInput() bool {
	return (r.Interactive || r.Main) && !r.ReadOnly && r.ForkFrom == "" && r.DeliveryDir == "" &&
		agent.SupportsLiveInput(r.Runtime)
}

// The scope is captured only after runTurn has checked the original project
// and runtime. A request cannot choose a new working directory or CLI.
type pairedInput struct {
	ctx       context.Context
	workspace Workspace
	runtime   string
	approvals int // guarded by Node.mu
}

// ErrTurnInputRejected is the explicit refusal recognized across a paired link.
var ErrTurnInputRejected = errors.New("本轮已变化或无法插话，请核对后再发送")

func (n *Node) pairedChannel(ctx context.Context, q TurnInputRequest) (string, agent.LiveInput) {
	n.mu.Lock()
	s := n.sessions[q.TaskID]
	n.mu.Unlock()
	if s == nil || s.paired == nil || s.paired.workspace.Name != q.Workspace {
		return "", nil
	}
	// A project grant can be revoked during a turn. Check it outside the
	// session lock and revalidate ownership and the native ticket afterwards.
	p := s.paired
	ws, ok := n.workspace(q.Workspace)
	if !ok || ws.Path != p.workspace.Path || ws.Worktree != p.workspace.Worktree ||
		ws.checkAdded(ctx) != nil || n.runtimeFor(ctx, p.runtime, ws.Name) == nil {
		return "", nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sessions[q.TaskID] != s || n.paused || p.ctx.Err() != nil || p.approvals != 0 ||
		s.readOnly || s.input == nil || s.token == "" || ctx.Err() != nil {
		return "", nil
	}
	return s.token, s.input
}

func (c *Client) turnInput(ctx context.Context, f Frame) (any, error) {
	var q TurnInputRequest
	if c.local || c.node == nil || c.node.cfg.pairBase == "" || json.Unmarshal(f.Params, &q) != nil ||
		!taskIDRe.MatchString(q.TaskID) || q.Workspace == "" {
		return nil, ErrTurnInputRejected
	}
	// The resident hands Worker.Invoke a process lifetime context. Limit the
	// actual native call here even when the Hub has already disconnected.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticket, send := c.node.pairedChannel(ctx, q)
	if f.Method == "turn_ticket" && q.Ticket == "" && q.Text == "" {
		return ticket, nil
	}
	if f.Method != "turn_steer" || send == nil || q.Ticket != ticket || strings.TrimSpace(q.Text) == "" {
		return nil, ErrTurnInputRejected
	}
	if err := send(ctx, q.Text); err != nil {
		if errors.Is(err, agent.ErrLiveInputUnconfirmed) || ctx.Err() != nil {
			return TurnInputResult{Unconfirmed: true}, nil
		}
		return nil, ErrTurnInputRejected
	}
	return TurnInputResult{Accepted: true}, nil
}
