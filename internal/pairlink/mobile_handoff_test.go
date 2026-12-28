//go:build mobiletest

package pairlink

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/api"
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/triage"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

// Keep the second computer's local data separate from the shared workbench.
func newHandoffDesktop(t *testing.T, web string) (*Hub, *api.Server) {
	t.Helper()
	dir := t.TempDir()
	filter, err := triage.New(triage.Config{})
	must(t, err)
	db, err := store.Open(filepath.Join(dir, "local.db"), filter)
	must(t, err)
	t.Cleanup(func() { db.Close() })
	must(t, db.CreateTask(t.Context(), store.Task{ID: "studio-private", Title: "本机任务", Node: "studio",
		Workspace: "sample", Runtime: "t3", Status: store.TaskFailed}))
	desktop := api.NewServer(db, nil, nil, os.DirFS(web))
	t.Cleanup(desktop.Close)
	desktop.Auth = api.NewAuthenticator(api.AuthConfig{})
	desktop.Work = work.New(db)
	t.Cleanup(desktop.Work.Wait)
	home, err := NewHub(t.Context(), dir, "studio-local", desktop.Work.ServePairedNode)
	must(t, err)
	home.Lock()
	next := home.data
	next.Display = "笔记本"
	err = home.save(next)
	home.Unlock()
	must(t, err)
	desktop.WorkspaceName = home.WorkspaceName
	desktop.ComputerLabel = home.ComputerLabel
	return home, desktop
}

// In-memory replacement for the private socket, not the network connection.
// Node.Desktop opens the normal authenticated channel to the other computer.
type mobilePanel struct{ node atomic.Pointer[Node] }

func (p *mobilePanel) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	if computer := p.node.Load(); computer != nil {
		computer.Desktop(w, r)
	} else {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	return w.Result(), nil
}

// A phone paired only to the second computer cannot borrow its permission
// to use the shared workbench, even if it knows the exact URL and task ID.
func checkLocalPhone(t *testing.T, desktop *api.Server, prefix, input string) {
	t.Helper()
	phone := desktop.PhoneHandler()
	for _, manager := range []bool{false, true} {
		call := func(method, path string, want int) []byte {
			t.Helper()
			w := httptest.NewRecorder()
			r := httptest.NewRequest(method, path, strings.NewReader(`{"text":"unrelated"}`))
			phone(manager, w, r)
			if w.Code != want {
				t.Fatalf("phone manager=%t %s %s: %d, expected %d", manager, method, path, w.Code, want)
			}
			return w.Body.Bytes()
		}
		var info map[string]any
		must(t, json.Unmarshal(call(http.MethodGet, "/api/device/info", 200), &info))
		if info["workspace"] != "笔记本" || info["receivesElsewhere"] != true ||
			info["sharedWorkspaceName"] != "书房电脑" || info["workspaceScope"] != nil {
			t.Fatalf("local phone got the wrong hint for the shared workbench: %+v", info)
		}
		var tasks []store.Task
		must(t, json.Unmarshal(call(http.MethodGet, "/api/tasks", 200), &tasks))
		if len(tasks) != 1 || tasks[0].ID != "studio-private" {
			t.Fatal("a local phone should see only its own workbench")
		}
		var computers []work.NodeStatus
		must(t, json.Unmarshal(call(http.MethodGet, "/api/nodes", 200), &computers))
		if len(computers) != 0 {
			t.Fatal("the phone should not inherit access to the other workbench's computers")
		}
		call(http.MethodGet, prefix+"/api/tasks", 404)
		call(http.MethodPost, prefix+input, 404)
		call(http.MethodGet, strings.TrimSuffix(input, "/input"), 404)
	}
}

type mobileTurn struct{ path, key, body string }

// Lose the first continuation's response after the actual workbench has
// accepted it. The phone receives an error, but the other computer can
// already continue the thread. A new operation ID here would run it twice.
type mobileReconnect struct {
	lost                          atomic.Pointer[mobileTurn]
	interrupt, restarted, retried atomic.Bool
}

func (m *mobileReconnect) forward(t *testing.T, w http.ResponseWriter, r *http.Request,
	phone func(bool, http.ResponseWriter, *http.Request), turns chan<- mobileTurn) {
	t.Helper()
	var body strings.Builder
	defer r.Body.Close()
	r.Body = io.NopCloser(io.TeeReader(r.Body, &body))
	reply := httptest.NewRecorder()
	phone(true, reply, r)
	turn := mobileTurn{path: r.URL.Path, key: r.Header.Get("Idempotency-Key"), body: body.String()}
	if reply.Code != http.StatusNoContent {
		t.Errorf("phone continuation failed with HTTP %d", reply.Code)
		w.WriteHeader(reply.Code)
		return
	}
	if reply.Header().Get("Idempotent-Replayed") == "true" {
		old := m.lost.Load()
		if old == nil || old.key != turn.key || old.path != turn.path || !m.restarted.Load() || m.retried.Swap(true) {
			t.Error("unexpected replay of a phone turn")
		}
		fmt.Println("Simulator restarted phone reused the missing receipt")
		w.Header().Set("Idempotent-Replayed", "true")
		w.WriteHeader(reply.Code)
		return
	}
	if m.lost.CompareAndSwap(nil, &turn) {
		// Arm the one failed reload before either client can observe the
		// desktop reply and start a cold launch.
		m.interrupt.Store(true)
		workbench.WriteUnconfirmed(w, http.StatusBadGateway, "未收到工作台回执，请先核对原会话，避免重复提交。")
	} else {
		if !m.retried.Load() {
			t.Error("phone sent a new turn before recovering the original receipt")
		}
		w.WriteHeader(reply.Code)
	}
	select {
	case turns <- turn:
	default:
		t.Error("unexpected repeated phone input")
	}
}

// The phone must discover the paired computer's third turn through its
// ordinary task feed. Only the disposable T3 process supplies canned replies.
func checkMobileHandoff(t *testing.T, desktop *api.Server, panel *mobilePanel, input mobileTurn, log string, first bool, background string) string {
	t.Helper()
	if panel.node.Load() == nil || desktop == nil {
		t.Fatal("the paired computer was not connected")
	}
	handler := desktop.Browser(panel)
	var prefix string
	call := func(path, body, key string, out any) bool {
		t.Helper()
		method, want := http.MethodGet, http.StatusOK
		if body != "" {
			method, want = http.MethodPost, http.StatusNoContent
		}
		req := httptest.NewRequest(method, "http://localhost:7788"+prefix+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:10001"
		req.Header.Set("Origin", "http://localhost:7788")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Referer", "http://localhost:7788"+prefix+"/")
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("desktop %s %s: %d, expected %d", method, path, w.Code, want)
		}
		if out != nil {
			must(t, json.Unmarshal(w.Body.Bytes(), out))
		}
		return w.Header().Get("Idempotent-Replayed") == "true"
	}
	var destination workbench.Destination
	call("/api/desktop-workspace", "", "", &destination)
	if destination.State != workbench.Ready || destination.Name != "书房电脑" || destination.Href == "" || destination.TasksOnly {
		t.Fatalf("desktop has not joined the selected workbench: %+v", destination)
	}
	entry := httptest.NewRequest("GET", "http://localhost:7788/", nil)
	entry.RemoteAddr = "127.0.0.1:10001"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, entry)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != destination.Href+"#/today" {
		t.Fatal("the desktop did not open the shared workbench by default")
	}
	prefix = strings.TrimSuffix(destination.Href, "/")
	checkLocalPhone(t, desktop, prefix, input.path)
	var task store.Task
	until(t, func() bool {
		var rows []store.Task
		call("/api/tasks", "", "", &rows)
		remote := 0
		for _, row := range rows {
			if row.Node == "studio" {
				remote++
				task = row
			}
		}
		if remote != 1 || "/api/tasks/"+task.ID+"/input" != input.path {
			t.Fatalf("desktop found %d remote sessions or different task", remote)
		}
		return task.Status == store.TaskIdle
	})
	if task.SessionID != "original" || task.PendingApprovals != 0 || task.Workdir == "" || task.Runtime != "t3" || task.Workspace != "sample" {
		t.Fatal("unexpected execution computer, project or thread")
	}
	// The home computer has a project with this same name. Verify the
	// working directory on both machines through the desktop API.
	var computers []work.NodeStatus
	call("/api/nodes", "", "", &computers)
	paths := map[string]string{}
	for _, computer := range computers {
		if computer.Info == nil || !computer.Online {
			continue
		}
		for _, project := range computer.Info.Workspaces {
			if project.Name == task.Workspace {
				paths[computer.Name] = project.Path
			}
		}
	}
	if paths["simulator"] == "" || paths["simulator"] == task.Workdir || paths["studio"] != task.Workdir {
		t.Fatal("the selected computer and project directory do not match")
	}
	var events []store.TaskEvent
	call("/api/tasks/"+task.ID+"/events", "", "", &events)
	var messages []string
	for _, event := range events {
		if event.Type == "user" {
			var user struct{ Text string }
			must(t, json.Unmarshal(event.Payload, &user))
			messages = append(messages, user.Text)
		}
	}
	want, reply := []string{"hello182", "again182"}, "continued"
	if !first {
		want, reply = append(want, "desktop186", "back186"), "phone-replied"
	}
	if !slices.Equal(messages, want) || task.Result != reply {
		t.Fatalf("unexpected conversation: %q → %q", messages, task.Result)
	}
	turns, err := os.ReadFile(log)
	must(t, err)
	if string(turns) != "start "+task.Workdir+"\n"+strings.Repeat("send "+task.Workdir+"\n", len(want)-1) {
		t.Fatal("wrong working directory or duplicate execution")
	}
	// Deliberately replay a mobile request on the computer as if the
	// response was lost. The shared workbench must return its prior receipt.
	if !call(input.path, input.body, input.key, nil) {
		t.Fatal("paired computer did not see the phone's receipt")
	}
	if first {
		fmt.Println("Simulator paired computer joined; its local phones stayed on their own workbench")
		const desktopBody = `{"text":"desktop186"}`
		if call(input.path, desktopBody, "desktop186", nil) || !call(input.path, desktopBody, "desktop186", nil) {
			t.Fatal("desktop retry did not return the original receipt")
		}
	} else {
		fmt.Println("Simulator mobile and desktop retries returned the original receipts")
		fmt.Println("Simulator desktop and phone shared four turns")
	}
	if first && background != "" {
		// Only the signed Android test waits on this marker. The other
		// clients may have continued the thread by the time we next read it.
		var follow store.Task
		until(t, func() bool {
			call("/api/tasks/"+task.ID, "", "", &follow)
			return follow.Status == store.TaskIdle && follow.Result == "desktop-replied"
		})
		if follow.Node != task.Node || follow.SessionID != task.SessionID || follow.Workdir != task.Workdir {
			t.Fatal("desktop reply changed computer, session or directory")
		}
		must(t, os.Remove(background))
		fmt.Println("Simulator desktop replied while the signed app was in the background")
	}
	return task.ID
}

// Both task records already exist and use the same project name. Neither
// has a waiting tool. Only a test of explicit rejection can submit a reply.
func seedMobileApprovals(t *testing.T, db *store.Store, remote string) {
	t.Helper()
	for _, id := range []string{"simulator", remote} {
		must(t, db.CreateApproval(t.Context(), store.Approval{
			ID: "review-" + id, TaskID: id, Tool: "Bash", Input: "echo sample", Reason: "核对执行电脑",
			ExpiresAt: time.Now().Add(10 * time.Minute),
		}))
	}
}

// Test real 410 responses on the local and remote approval paths. With no
// link the approval stays pending. A connected executor with no waiting
// process must leave the rejection final.
func checkMobileDenial(t *testing.T, app *api.Server, db *store.Store, link work.LocalLink,
	restore func(string), id string, disconnect bool, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	var body struct{ Allow *bool }
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Allow == nil || *body.Allow {
		t.Error("expected one manual rejection per confirmation")
		http.Error(w, "invalid test decision", http.StatusForbidden)
		return
	}
	r.Body = io.NopCloser(bytes.NewBufferString(`{"allow":false}`))
	want := "denied"
	if disconnect {
		want = "pending"
		app.Work.Detach(link)
		defer func() {
			app.Work.Attach(link)
			restore("")
		}()
	}
	reply := httptest.NewRecorder()
	app.PhoneHandler()(true, reply, r)
	row, err := db.GetApproval(r.Context(), id)
	if err != nil || row.Status != want || reply.Code != http.StatusGone {
		t.Errorf("mobile rejection %s: approval %q, HTTP %d, err %v", id, row.Status, reply.Code, err)
	}
	fmt.Println("Phone rejection 410 recorded status", row.Status)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(reply.Code)
	_, _ = w.Write(reply.Body.Bytes())
}

// Hold the seeded task open without running a CLI or changing its original
// activity time and image sequence. The Hub still records the real input.
type mobileLiveInput struct {
	node.Hub
	turns, inputs atomic.Uint32
	key           atomic.Pointer[string]
	checked       atomic.Bool
}

func (*mobileLiveInput) Name() string                           { return "codex" }
func (*mobileLiveInput) Detect(context.Context) (string, error) { return "mobiletest", nil }

func (m *mobileLiveInput) SessionEvent(ctx context.Context, id string, event agent.Event) error {
	if id == "live" && event.Type == node.EvState {
		return nil
	}
	return m.Hub.SessionEvent(ctx, id, event)
}

func (m *mobileLiveInput) Run(ctx context.Context, spec agent.Spec, _ func(agent.Event)) error {
	if m.turns.Add(1) != 1 || spec.TaskID != "live" || spec.PublishInput == nil {
		return fmt.Errorf("unexpected mobile turn")
	}
	spec.PublishInput(func(_ context.Context, text string) error {
		if m.inputs.Add(1) != 1 || text != "steer186" {
			return fmt.Errorf("unexpected mobile input")
		}
		return nil
	})
	defer spec.PublishInput(nil)
	<-ctx.Done()
	return ctx.Err()
}

func (m *mobileLiveInput) stop(t *testing.T, n *node.Node) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := n.StopForRestart(ctx, func(node.TurnReq, string) error { return nil }); err != nil ||
		m.turns.Load() != 1 || m.inputs.Load() > 1 {
		t.Errorf("mobile turn shutdown: %v, turns=%d inputs=%d", err, m.turns.Load(), m.inputs.Load())
	}
}

func (m *mobileLiveInput) forward(t *testing.T, w http.ResponseWriter, r *http.Request, action work.TaskAction, key string,
	phone func(bool, http.ResponseWriter, *http.Request)) {
	t.Helper()
	original := m.key.Load()
	submit := action.Mode == "steer" && action.Text == "steer186" && action.Ticket != "" && m.key.CompareAndSwap(nil, &key)
	check := action == (work.TaskAction{Mode: "steer-receipt"}) && original != nil && *original == key && m.checked.CompareAndSwap(false, true)
	if !submit && !check {
		t.Error("unexpected live input, duplicate submission or changed receipt key")
		http.Error(w, "unexpected live input", http.StatusConflict)
		return
	}
	response := httptest.NewRecorder()
	phone(false, response, r)
	if response.Code != http.StatusNoContent || response.Body.Len() != 0 || m.turns.Load() != 1 || m.inputs.Load() != 1 ||
		(response.Header().Get("Idempotent-Replayed") == "true") != check {
		t.Errorf("phone live input: %s HTTP %d, turns=%d inputs=%d", action.Mode, response.Code, m.turns.Load(), m.inputs.Load())
		http.Error(w, "live input failed", http.StatusConflict)
		return
	}
	if submit {
		workbench.WriteUnconfirmed(w, http.StatusBadGateway, "未收到插话回执")
		return
	}
	fmt.Println("Simulator confirmed original live input exactly once")
	w.Header().Set("Idempotent-Replayed", "true")
	w.Header().Set("Cache-Control", response.Header().Get("Cache-Control"))
	w.WriteHeader(response.Code)
}

// The desktop queues a message while the phone is editing a different one.
// After a real withdrawal, lose its response and queue another message before
// the phone reloads. Its original operation ID must survive a cold launch.
type mobileWithdrawal struct {
	live                     mobileLiveInput
	key                      atomic.Pointer[string]
	reopened, checked, saved atomic.Bool
}

func queueOnDesktop(t *testing.T, app *api.Server, text string) error {
	ctx := t.Context()
	task, err := app.Store.GetTask(ctx, "live")
	if err != nil {
		return err
	}
	if err = app.Work.TaskAction(ctx, task.ID, work.TaskAction{Mode: "queue", Text: text, TurnAt: task.TurnAt}); err != nil {
		return err
	}
	app.Notify("tasks")
	return nil
}

func (m *mobileWithdrawal) forward(t *testing.T, app *api.Server, w http.ResponseWriter, r *http.Request,
	phone func(bool, http.ResponseWriter, *http.Request)) {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	var action work.TaskAction
	if key == "" || err != nil || json.Unmarshal(body, &action) != nil {
		t.Error("missing phone withdrawal action or key")
		http.Error(w, "missing withdrawal", http.StatusBadRequest)
		return
	}
	if action.Mode == "steer" || action.Mode == "steer-receipt" {
		m.live.forward(t, w, r, action, key, phone)
		return
	}
	if action.Mode == "withdraw" && action.Recover && m.key.Load() == nil {
		response := httptest.NewRecorder()
		phone(false, response, r)
		if response.Code != http.StatusNoContent || !m.key.CompareAndSwap(nil, &key) {
			t.Errorf("phone failed to withdraw the original pending input: %d", response.Code)
			http.Error(w, "withdrawal failed", http.StatusConflict)
			return
		}
		if err := queueOnDesktop(t, app, "next121"); err != nil {
			t.Errorf("second desktop message: %v", err)
		}
		workbench.WriteUnconfirmed(w, http.StatusBadGateway, "未收到撤回回执")
		return
	}
	if original := m.key.Load(); original != nil && *original == key && m.reopened.Load() {
		if action.Mode == "withdraw-receipt" && m.checked.CompareAndSwap(false, true) {
			phone(false, w, r)
			return
		}
		if action.Mode == "withdraw-saved" && m.checked.Load() && m.saved.CompareAndSwap(false, true) {
			response := httptest.NewRecorder()
			phone(false, response, r)
			pending := app.Work.TaskControls(t.Context(), store.Task{ID: "live"}).Pending
			if response.Code != http.StatusNoContent || pending == nil || pending.Text != "next121" {
				t.Error("saving the recovered text disturbed the new pending message")
			} else {
				fmt.Println("Simulator recovered original withdrawal after restart and kept the next message")
			}
			w.WriteHeader(response.Code)
			return
		}
	}
	t.Error("unexpected retry, new operation or check before restart")
	http.Error(w, "unexpected action", http.StatusConflict)
}
