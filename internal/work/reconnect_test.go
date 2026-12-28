package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
)

func awaitInventory(t *testing.T, m *Manager, name string) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		m.remoteMu.Lock()
		link, _ := m.link(name)
		remote, ok := link.(*remoteLink)
		ready := ok && remote.pendingSync == nil
		m.remoteMu.Unlock()
		if ready {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("node inventory timeout")
}

// Run an actual WebSocket client against the manager and stop just the link.
// The node and its durable outbox survive until the end of the test.
func connectProbe(t *testing.T, m *Manager, client *node.Client) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = client.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	awaitInventory(t, m, "remote")
	return func() { cancel(); <-done; waitOnline(t, m, "remote", false) }
}

func TestRemoteTeamCompletesOfflineOnce(t *testing.T) {
	m, leadRT := automationTest(t)
	ctx := t.Context()
	m.Wait()
	m.Presets[2] = Preset{Name: "worker", Node: "remote", Workspace: "repo", Runtime: "claude-code"}
	leadRT.reply = func(spec agent.Spec) string {
		if strings.Contains(spec.Prompt, "## 第 1 轮子任务") {
			return "summary"
		}
		return "```team-plan\n" + `{"subtasks":[{"agent":"worker","title":"read","instruction":"inspect"}]}` + "\n```"
	}
	server := httptest.NewServer(http.HandlerFunc(m.ServeNode))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	n, err := node.New(node.Config{Name: "remote", DataDir: dir, Workspaces: []node.Workspace{{Name: "repo", Path: t.TempDir()}}}, nil, "/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	rt := &scriptRT{reply: func(agent.Spec) string {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return "offline-report"
	}}
	n.RegisterRuntime(rt)
	cl, err := node.NewClient(server.URL, "", n, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	disconnect := connectProbe(t, m, cl)
	roster, err := m.SaveTemplate(ctx, "", store.TemplateSpec{Kind: store.Roster, Name: "remote roster", Agent: "lead", Members: []string{"worker"}})
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := m.SaveTemplate(ctx, "", store.TemplateSpec{Kind: store.Workflow, Name: "remote flow", Steps: []store.Step{{TeamID: roster.ID, Instruction: "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := m.StartWorkflow(ctx, tpl.ID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leadID := run.Steps[0].TaskID
	lead := waitPhase(t, m.store, leadID, store.PhasePlanReady)
	if err := m.StartTeamPlan(ctx, leadID, lead.Team.PlanID); err != nil {
		t.Fatal(err)
	}
	children, err := m.store.ChildTasks(ctx, leadID)
	if err != nil || len(children) != 1 {
		t.Fatal(children, err)
	}
	id := children[0].ID
	waitStatus(t, m.store, id, store.TaskRunning)
	disconnect()
	// First reconnect while the turn is still running.
	disconnect = connectProbe(t, m, cl)
	if child, err := m.store.GetTask(ctx, id); err != nil || child.Status != store.TaskRunning {
		t.Fatal(child, err)
	}
	disconnect()
	// Queue more than one outbox page before the final result.
	for range 205 {
		if err := cl.SessionEvent(ctx, id, agent.Event{Type: agent.EvLog, Text: "progress", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "outbox.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE json_extract(frame,'$.event.text')=?`, node.StateIdle).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("terminal receipt not queued")
		}
		time.Sleep(time.Millisecond * 10)
	}
	m.tickAutomation(ctx, time.Now())
	if current, err := m.store.WorkflowRun(ctx, run.ID); err != nil || current.State != store.RunRunning {
		t.Fatal(current, err)
	}
	disconnect = connectProbe(t, m, cl)
	child := waitStatus(t, m.store, id, store.TaskIdle)
	if child.Result != "offline-report" || child.Error != "" {
		t.Fatal(child)
	}
	waitPhase(t, m.store, leadID, store.PhaseDone)
	disconnect()
	connectProbe(t, m, cl)
	m.Wait()
	m.tickAutomation(ctx, time.Now())
	final, err := m.store.WorkflowRun(ctx, run.ID)
	if err != nil || final.State != store.RunDone || final.Steps[0].Output != "summary" {
		t.Fatal(final, err)
	}
	if got := rt.prompts(id); len(got) != 1 {
		t.Fatalf("remote calls %d", len(got))
	}
	if got := leadRT.prompts(leadID); len(got) != 2 || !strings.Contains(got[1], "offline-report") {
		t.Fatalf("lead calls %d", len(got))
	}
	events, err := m.store.TaskEvents(ctx, id, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Type]++
	}
	if counts[agent.EvLog] != 205 || counts[agent.EvResult] != 1 || counts[node.EvState] != 2 {
		t.Fatal(counts)
	}
}

func TestRemoteDispatchAckLost(t *testing.T) {
	m, _ := automationTest(t)
	ctx := t.Context()
	// Read the published list inside the invalidation, including during
	// handshakes. Neither the private inventory nor its lock is needed here.
	changes := make(chan NodeStatus, 32)
	m.OnNodes = func() {
		for _, status := range m.Nodes(ctx) {
			if status.Name == "remote" {
				changes <- status
			}
		}
	}
	expectChange := func(online, syncing bool) {
		t.Helper()
		select {
		case got := <-changes:
			data, err := json.Marshal(got)
			if err != nil || got.Online != online || got.SyncingTasks != syncing ||
				strings.Contains(string(data), `"syncing_tasks":`) != syncing {
				t.Fatalf("want online=%t syncing=%t, got %s (%v)", online, syncing, data, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("missing node change: online=%t syncing=%t", online, syncing)
		}
	}
	ts := httptest.NewServer(http.HandlerFunc(m.ServeNode))
	defer ts.Close()
	connect := func(modern bool, stream string) (*websocket.Conn, int64) {
		t.Helper()
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		info := &node.Info{Name: "remote", Runtimes: []node.RuntimeInfo{{Name: "claude-code", Version: "fake"}}, Workspaces: []node.WorkspaceInfo{{Name: "repo"}}}
		if err := c.WriteJSON(node.Frame{Type: "hello", Node: "remote", Info: info, Recovery: modern, OutboxID: stream}); err != nil {
			t.Fatal(err)
		}
		var welcome node.Frame
		if err := c.ReadJSON(&welcome); err != nil || welcome.Type != "welcome" {
			t.Fatal(welcome, err)
		}
		return c, welcome.Acked
	}
	syncNow := func(c *websocket.Conn) {
		if err := c.WriteJSON(node.Frame{Type: "synced"}); err != nil {
			t.Fatal(err)
		}
		awaitInventory(t, m, "remote")
	}
	c, _ := connect(true, "original")
	expectChange(true, false) // no old tasks
	syncNow(c)
	type created struct {
		task store.Task
		err  error
	}
	result := make(chan created, 1)
	go func() {
		task, err := m.Create(ctx, CreateReq{Node: "remote", Workspace: "repo", Runtime: "claude-code", Instruction: "once"})
		result <- created{task, err}
	}()
	var req node.Frame
	if err := c.ReadJSON(&req); err != nil || req.Method != "run_turn" {
		t.Fatal(req, err)
	}
	var turn node.TurnReq
	if err := json.Unmarshal(req.Params, &turn); err != nil {
		t.Fatal(err)
	}
	c.Close() // lose the RPC response, even though execution completed
	started := <-result
	if started.err != nil || started.task.ID != turn.TaskID || started.task.Status != store.TaskQueued {
		t.Fatal(started)
	}
	waitOnline(t, m, "remote", false)
	expectChange(false, false)
	c, _ = connect(true, "original")
	expectChange(true, true)
	c.Close() // drop again before the inventory arrives
	expectChange(false, false)
	if task, err := m.store.GetTask(ctx, turn.TaskID); err != nil || task.Status != store.TaskQueued {
		t.Fatal(task, err)
	}
	c, _ = connect(true, "original")
	expectChange(true, true)
	replay := func(seq int64, event agent.Event) {
		t.Helper()
		if err := c.WriteJSON(node.Frame{Type: "event", Kind: "session_event", TaskID: turn.TaskID, Seq: seq, Event: &event}); err != nil {
			t.Fatal(err)
		}
		var ack node.Frame
		if err := c.ReadJSON(&ack); err != nil || ack.Type != "ack" || ack.Seq != seq {
			t.Fatal(ack, err)
		}
	}
	replay(1, agent.Event{Type: agent.EvResult, Text: "durable", At: time.Now()})
	end := agent.Event{Type: node.EvState, Text: node.StateIdle, At: time.Now()}
	replay(2, end)
	// Terminal replay may empty the old task set before the node's inventory.
	for _, status := range m.Nodes(ctx) {
		if status.Name == "remote" && !status.SyncingTasks {
			t.Fatal("replay alone should not end inventory sync")
		}
	}
	syncNow(c)
	expectChange(true, false)
	syncNow(c)     // duplicate inventory must not publish a second change
	replay(2, end) // the ACK also proves the preceding duplicate was read
	if task, err := m.store.GetTask(ctx, turn.TaskID); err != nil || task.Status != store.TaskIdle || task.Error != "" || task.Result != "durable" {
		t.Fatal(task, err)
	}
	c.Close()
	waitOnline(t, m, "remote", false)
	expectChange(false, false)
	for _, name := range []string{"remote", "other"} {
		if err := m.store.CreateTask(ctx, store.Task{ID: "lost-" + name, Node: name, Status: store.TaskWaiting}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.store.CreateApproval(ctx, store.Approval{ID: "pending", TaskID: "lost-remote", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	c, cursor := connect(false, "original")
	expectChange(true, false) // legacy clients never send a usable inventory
	if cursor != 2 {
		t.Fatal(cursor)
	}
	syncNow(c) // ignored without capability
	c.Close()
	waitOnline(t, m, "remote", false)
	expectChange(false, false)
	if task, err := m.store.GetTask(ctx, "lost-remote"); err != nil || task.Status != store.TaskWaiting {
		t.Fatal(task, err)
	}
	c, cursor = connect(true, "new-install")
	expectChange(true, true)
	if cursor != 0 {
		t.Fatal("new outbox inherited old cursor")
	}
	if err := m.store.CreateTask(ctx, store.Task{ID: "new", Node: "remote", Workspace: "repo", Runtime: "claude-code", Status: store.TaskQueued}); err != nil {
		t.Fatal(err)
	}
	syncNow(c)
	expectChange(true, false)
	if task, err := m.store.GetTask(ctx, "lost-remote"); err != nil || task.Status != store.TaskFailed || task.PendingApprovals != 0 ||
		!strings.Contains(task.Error, "无法确认") || !strings.Contains(task.Error, "先核对结果") {
		t.Fatal(task, err)
	}
	for id, status := range map[string]string{"lost-other": store.TaskWaiting, "new": store.TaskQueued} {
		if task, err := m.store.GetTask(ctx, id); err != nil || task.Status != status {
			t.Fatal(task, err)
		}
	}
	c.Close()
	waitOnline(t, m, "remote", false)
	expectChange(false, false)

	// A short wake may replay a terminal event and disconnect before
	// synced. It is safe to retry the follow-up only if never claimed.
	turn.TaskID = "new"
	end.At = time.Now()
	if err := m.SessionEvent(ctx, turn.TaskID, agent.Event{Type: agent.EvSession, SessionID: "native-original", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := m.TaskAction(ctx, turn.TaskID, TaskAction{Mode: "queue", Text: "follow-up"}); err != nil {
		t.Fatal(err)
	}
	task, err := m.store.GetTask(ctx, turn.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	pending := m.TaskControls(ctx, task).Pending
	if pending == nil {
		t.Fatal("missing queued input")
	}
	c, _ = connect(true, "new-install")
	expectChange(true, true)
	func() {
		// Release the callback after the transport has failed but before
		// detachment. No run_turn can have reached the node in this gap.
		m.inputMu.Lock()
		defer m.inputMu.Unlock()
		replay(1, end)
		link, _ := m.link("remote")
		link.(*remoteLink).failPending()
	}()
	m.Wait()
	c.Close()
	expectChange(false, false)
	if got := m.TaskControls(ctx, task).Pending; got == nil || got.ID != pending.ID || got.Text != pending.Text || got.Error != "" {
		t.Fatalf("claimed an input during replay: %+v", got)
	}

	// The task is now idle: this connection has no busy-task indicator,
	// but it must still finish its own inventory before claiming the input.
	c, cursor = connect(true, "new-install")
	expectChange(true, false)
	if cursor != 1 {
		t.Fatal(cursor)
	}
	link, _ := m.link("remote")
	link.(*remoteLink).failPending()
	m.finishInput(task.ID, pending, node.StateIdle)
	c.Close()
	expectChange(false, false)
	if got := m.TaskControls(ctx, task).Pending; got == nil || got.ID != pending.ID || got.Error != "" {
		t.Fatal("late callback claimed the input on a new connection")
	}

	c, _ = connect(true, "new-install")
	expectChange(true, false)
	syncNow(c)
	var follow node.Frame
	if err := c.ReadJSON(&follow); err != nil || follow.Method != "run_turn" {
		t.Fatal(follow, err)
	}
	var sent node.TurnReq
	if err := json.Unmarshal(follow.Params, &sent); err != nil || sent.TaskID != task.ID || sent.Workspace != "repo" || sent.SessionID != "native-original" || sent.Prompt != pending.Text {
		t.Fatal("wrong follow-up target", err)
	}
	if err := c.WriteJSON(node.Frame{Type: "res", ID: follow.ID, OK: true}); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	syncNow(c)
	replay(1, end)
	if current, err := m.store.GetTask(ctx, task.ID); err != nil || current.Status != store.TaskQueued || m.TaskControls(ctx, current).Pending != nil {
		t.Fatal("lost or duplicated queued input", err)
	}
	c.Close()
	expectChange(false, false)
}
