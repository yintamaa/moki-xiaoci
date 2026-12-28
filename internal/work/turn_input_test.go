package work

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
)

func TestPairedAssistantInput(t *testing.T) {
	ctx := t.Context()
	rt := &inputMain{&scriptRT{reply: func(agent.Spec) string { return "done" }}, make(chan string, 2), make(chan struct{})}
	r := newLinkRig(t, rt, true)
	defer func() {
		select {
		case <-rt.release:
		default:
			close(rt.release)
		}
	}()
	m := r.m
	m.Presets = []Preset{{Name: "xiaoci", Node: "desktop", Workspace: "repo", Runtime: "claude-code"}}
	m.Assistant.Agent = "xiaoci"
	task, err := m.Ask(ctx, "hold-test")
	if err != nil {
		t.Fatal(err)
	}
	in := AssistantInput{Text: "revise", Mode: "steer", MainID: task.ID, Runtime: task.Runtime}
	waitFor(t, "live assistant", func() bool {
		current, _ := m.Main(ctx)
		in.Ticket = m.InputTicket(current)
		return in.Ticket != ""
	})
	if err := m.TaskAction(ctx, task.ID, TaskAction{Mode: "steer", Ticket: in.Ticket, Text: in.Text}); err == nil {
		t.Fatal("a main turn cannot receive ordinary task input")
	}
	if _, err := m.AssistantMessage(ctx, in); err != nil {
		t.Fatal(err)
	}
	if len(rt.input) != 1 || <-rt.input != in.Text {
		t.Fatal("input did not reach the original assistant exactly once")
	}
	close(rt.release)
	waitStatus(t, m.store, task.ID, store.TaskIdle)
	if _, err := m.AssistantMessage(ctx, in); err == nil || len(rt.input) != 0 {
		t.Fatal("stale assistant input accepted")
	}
}

func TestPairedInputEligibility(t *testing.T) {
	m := New(nil)
	link := &remoteLink{name: "second", info: node.Info{TurnInput: true}}
	m.nodes[link.name] = link
	task := store.Task{ID: "test", Node: link.name, Workspace: "repo", Runtime: "codex", Status: store.TaskRunning}
	check := func(want bool) {
		t.Helper()
		if got := m.liveInput(task) != nil; got != want {
			t.Fatalf("input availability = %v, want %v", got, want)
		}
	}
	check(false) // advertising the capability on an unpaired connection is insufficient
	link.paired = true
	check(true)
	link.syncingTasks.Store(true)
	check(false)
	link.syncingTasks.Store(false)
	link.info.TurnInput = false
	check(false) // old executor
	link.turnInput.Store(true)
	check(true) // old resident acknowledged the new executor's result
	task.PendingApprovals = 1
	check(false)
	task.PendingApprovals = 0
	task.Automatic = true
	check(false)
	task.Automatic = false
	for _, runtime := range []string{"agy", "t3", "traecli"} {
		task.Runtime = runtime
		check(false)
	}
}

// A resident which drops the new Info field can still relay a worker reply.
// Reconnecting to an active turn allows one read-only capability check.
func TestPairedInputNegotiation(t *testing.T) {
	m, _ := automationTest(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	task := store.Task{ID: "survivor", Node: "second", Workspace: "repo", Runtime: "codex", Status: store.TaskRunning}
	if err := m.store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.ServePairedNode("second", w, r)
	}))
	defer ts.Close()
	c, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(6 * time.Second))
	if err := c.WriteJSON(node.Frame{Type: "hello", Node: "second", Info: &node.Info{Name: "second"}, Recovery: true}); err != nil {
		t.Fatal(err)
	}
	var welcome node.Frame
	if err := c.ReadJSON(&welcome); err != nil || welcome.Type != "welcome" {
		t.Fatal(welcome.Type, err)
	}
	var link *remoteLink
	waitFor(t, "attached", func() bool {
		l, _ := m.link("second")
		link, _ = l.(*remoteLink)
		return link != nil
	})
	if !link.syncingTasks.Load() || m.liveInput(task) != nil {
		t.Fatal("queried a worker before it confirmed the surviving turn")
	}
	if err := c.WriteJSON(node.Frame{Type: "synced", Active: []string{task.ID}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "inventory", func() bool { return !link.syncingTasks.Load() })
	call := func(method string, invoke func() error, reply string) error {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- invoke() }()
		var req node.Frame
		if err := c.ReadJSON(&req); err != nil || req.Method != method {
			t.Fatal(req.Method, err)
		}
		if method == "run_turn" {
			var turn node.PairedTurn
			if err := json.Unmarshal(req.Params, &turn); err != nil || !turn.TurnInput || turn.Interactive || turn.DeliveryDir != "" {
				t.Fatal("unexpected paired turn", err)
			}
		}
		switch reply {
		case "":
			c.Close()
		case "timeout": // leave this request unanswered
		case "EOF", "unknown method turn_ticket", node.ErrTurnInputRejected.Error():
			if err := c.WriteJSON(node.Frame{Type: "res", ID: req.ID, Error: reply}); err != nil {
				t.Fatal(err)
			}
		default:
			if err := c.WriteJSON(node.Frame{Type: "res", ID: req.ID, OK: true, Result: json.RawMessage(reply)}); err != nil {
				t.Fatal(err)
			}
		}
		return <-done
	}
	unavailable := func() error {
		if m.InputTicket(task) != "" {
			return errors.New("ticket returned without a worker acknowledgement")
		}
		return nil
	}
	if err := call("turn_ticket", unavailable, "timeout"); err != nil || !link.recheckInput.Load() {
		t.Fatal("a slow read permanently blocked a surviving turn", err)
	}
	query := func() error {
		if m.InputTicket(task) != "original" {
			return errors.New("lost surviving turn")
		}
		return nil
	}
	if err := call("turn_ticket", query, `"original"`); err != nil || !link.turnInput.Load() || link.recheckInput.Load() {
		t.Fatal("missing worker capability after reconnect", err)
	}
	link.turnInput.Store(false)
	link.recheckInput.Store(true)
	if err := call("turn_ticket", unavailable, "unknown method turn_ticket"); err != nil || link.recheckInput.Load() {
		t.Fatal("a legacy worker must not be polled for unsupported input", err)
	}
	run := func() error {
		return link.RunTurn(ctx, node.TurnReq{TaskID: "example", Workspace: "repo", Runtime: "codex", Interactive: true})
	}
	if err := call("run_turn", run, "null"); err != nil || m.liveInput(task) != nil {
		t.Fatal("legacy turn", err)
	}
	if err := call("run_turn", run, `{"turn_input":true}`); err != nil || !link.turnInput.Load() {
		t.Fatal("new executor", err)
	}
	steer := func() error { return (pairedInput{link, "repo"}).Steer(ctx, "example", "this-turn", "revise") }
	if err := call("turn_steer", steer, node.ErrTurnInputRejected.Error()); !errors.Is(err, node.ErrTurnInputRejected) {
		t.Fatal("lost definitive refusal", err)
	}
	for _, reply := range []string{"null", "{}", `{"unconfirmed":true}`, "EOF", ""} {
		if err := call("turn_steer", steer, reply); !errors.Is(err, ErrSteerUnconfirmed) {
			t.Fatalf("missing acknowledgement %q: %v", reply, err)
		}
	}
}
