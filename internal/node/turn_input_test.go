package node

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yintamaa/life-agent/pkg/agent"
)

func TestTurnInputCapabilities(t *testing.T) {
	for _, rt := range []string{"codex", "claude-code", "agy", "t3", "traecli", "unknown"} {
		live := rt == "codex" || rt == "claude-code"
		if agent.SupportsLiveInput(rt) != live {
			t.Fatal(rt)
		}
		for _, req := range []TurnReq{{Interactive: true}, {Main: true}} {
			req.Runtime = rt
			if req.SupportsTurnInput() != live {
				t.Fatal(req)
			}
		}
	}
	for _, req := range []TurnReq{{}, {Interactive: true, ReadOnly: true}, {Main: true, ReadOnly: true},
		{Interactive: true, ForkFrom: "other"}, {Interactive: true, DeliveryDir: "delivery"}} {
		req.Runtime = "codex"
		if req.SupportsTurnInput() {
			t.Fatal(req)
		}
	}
}

type heldRuntime struct{ permissionRuntime }

func (r *heldRuntime) Run(ctx context.Context, spec agent.Spec, emit func(agent.Event)) error {
	r.turns <- spec
	<-ctx.Done()
	return ctx.Err()
}

func inputFrame(method string, value any) Frame {
	params, _ := json.Marshal(value)
	return Frame{Method: method, Params: params}
}

func TestPairedTurnInput(t *testing.T) {
	for _, test := range []struct {
		name, runtime       string
		paired, optIn, main bool
	}{
		{"ordinary", "codex", true, true, false},
		{"main", "claude-code", true, true, true},
		{"old hub", "codex", true, false, false},
		{"old main", "codex", true, false, true},
		{"legacy link", "codex", false, true, false},
		{"unsupported", "t3", true, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cfg := Config{Name: "second", DataDir: t.TempDir(), Workspaces: []Workspace{
				{Name: "repo", Path: t.TempDir()}, {Name: "other", Path: t.TempDir()},
			}}
			for _, runtime := range runtimes(&cfg) {
				runtime.disabled = true
			}
			if test.paired {
				cfg = cfg.ForPairedHub("first")
			}
			hub := &recHub{approvals: make(chan ApprovalReq, 1)}
			n, err := New(cfg, hub, "")
			if err != nil {
				t.Fatal(err)
			}
			c := &Client{node: n}
			r := &heldRuntime{permissionRuntime{name: test.runtime, turns: make(chan agent.Spec, 1)}}
			n.RegisterRuntime(r)
			if n.Info(ctx).TurnInput != test.paired {
				t.Fatal("wrong attachment capabilities")
			}
			turn := PairedTurn{TurnReq: TurnReq{TaskID: "task", Workspace: "repo", Runtime: test.runtime, Main: test.main}, TurnInput: test.optIn}
			reply, err := c.handle(ctx, inputFrame("run_turn", turn))
			if err != nil {
				t.Fatal(err)
			}
			defer n.Cancel(turn.TaskID)
			var spec agent.Spec
			select {
			case spec = <-r.turns:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			q := TurnInputRequest{TaskID: turn.TaskID, Workspace: turn.Workspace}
			ticket := func() string {
				result, _ := c.handle(ctx, inputFrame("turn_ticket", q))
				token, _ := result.(string)
				return token
			}
			if ticket() != "" {
				t.Fatal("ticket available before native input")
			}
			calls := 0
			send := func(ctx context.Context, text string) error {
				calls++
				if text != "adjust" {
					t.Errorf("unexpected input %q", text)
				}
				return nil
			}
			if !test.paired || !test.optIn || test.runtime == "t3" {
				if reply != nil || (spec.PublishInput != nil) != test.main {
					t.Fatal("legacy behavior changed")
				}
				if spec.PublishInput != nil {
					spec.PublishInput(send)
					if ticket() != "" || n.InputTicket(q.TaskID) == "" {
						t.Fatal("legacy main exposed its private ticket")
					}
				}
				return
			}
			if reply != (TurnInputSupport{TurnInput: true}) || spec.PublishInput == nil || spec.Approve == nil {
				t.Fatal("input support or approval missing", reply)
			}
			spec.PublishInput(send)
			steer := q
			steer.Ticket, steer.Text = ticket(), "adjust"
			if steer.Ticket == "" {
				t.Fatal("missing live ticket")
			}
			refuse := func(request TurnInputRequest) {
				t.Helper()
				if _, err := c.handle(ctx, inputFrame("turn_steer", request)); !errors.Is(err, ErrTurnInputRejected) || calls != 0 {
					t.Fatal("unexpected delivery", err, calls)
				}
			}
			wrong := steer
			wrong.Workspace = "other"
			refuse(wrong)
			wrong = steer
			wrong.TaskID = "different"
			refuse(wrong)
			wrong = steer
			wrong.Ticket = "expired"
			refuse(wrong)
			c.local = true
			refuse(steer)
			c.local = false
			decision := make(chan bool, 1)
			go func() { decision <- spec.Approve(ctx, "Bash", "pwd", "approval") }()
			select {
			case ask := <-hub.approvals:
				if ticket() != "" {
					t.Fatal("ticket visible during approval")
				}
				refuse(steer)
				if err := n.Decide(ask.ID, false, ""); err != nil || <-decision {
					t.Fatal("denial changed", err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			spec.PublishInput(send)
			refuse(steer)
			steer.Ticket = ticket()
			answer, err := c.handle(ctx, inputFrame("turn_steer", steer))
			if err != nil || answer != (TurnInputResult{Accepted: true}) || calls != 1 {
				t.Fatal(answer, err, calls)
			}
			n.Cancel(q.TaskID)
			if ticket() != "" {
				t.Fatal("cancelled turn still offered input")
			}
		})
	}
}

func TestFleetRoutesPairedTurnInput(t *testing.T) {
	f := testFleet(t)
	original := f.current
	original.turnInput = true
	job, _, err := f.admit(original, TurnReq{TaskID: "task", Runtime: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	f.current = &generation{fleet: f} // rollback to an older worker
	if !f.withTurnInput(Info{}).TurnInput {
		t.Fatal("draining worker lost input during reconnect")
	}
	for _, method := range []string{"turn_ticket", "turn_steer"} {
		if owner, err := f.route(inputFrame(method, TurnInputRequest{TaskID: "task"})); err != nil || owner != original {
			t.Fatal("input not routed to the original worker", method, err)
		}
	}
	f.release("task", job)
	if _, _, err := f.admit(f.current, TurnReq{TaskID: "task", Runtime: "codex"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.route(inputFrame("turn_steer", TurnInputRequest{TaskID: "task"})); err == nil || f.withTurnInput(Info{}).TurnInput {
		t.Fatal("routed input to a legacy worker")
	}
}

func TestPairedTurnInputTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		ws := Workspace{Name: "repo", Path: "/repo"}
		s := &session{token: "current", paired: &pairedInput{ctx: ctx, workspace: ws, runtime: "codex"}}
		n := &Node{cfg: Config{pairBase: "first", Workspaces: []Workspace{ws}}, sessions: map[string]*session{"task": s},
			info: &Info{Runtimes: []RuntimeInfo{{Name: "codex"}}}, runtimes: map[string]agent.Runtime{"codex": &permissionRuntime{name: "codex"}}}
		c := &Client{node: n}
		req := inputFrame("turn_steer", TurnInputRequest{TaskID: "task", Workspace: "repo", Ticket: "current", Text: "edit"})
		for _, fn := range []agent.LiveInput{
			func(context.Context, string) error { return agent.ErrLiveInputUnconfirmed },
			func(ctx context.Context, text string) error { <-ctx.Done(); return ctx.Err() },
		} {
			s.input = fn
			reply, err := c.handle(ctx, req)
			if err != nil || reply != (TurnInputResult{Unconfirmed: true}) {
				t.Fatal("missing acknowledgement was not reported", reply, err)
			}
		}
	})
}
