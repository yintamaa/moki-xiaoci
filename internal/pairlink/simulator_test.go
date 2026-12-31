//go:build mobiletest

package pairlink

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/api"
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/push"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/triage"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/autoreply"
	"github.com/yintamaa/life-agent/pkg/channel"
	"github.com/yintamaa/life-agent/pkg/memory"
	"github.com/yintamaa/life-agent/pkg/pairing"
	"github.com/yintamaa/life-agent/pkg/priority"
	"github.com/yintamaa/life-agent/pkg/todo"
)

// TestPhoneSimulator runs only in the isolated client test jobs. The paired
// workbench and TLS handshake are real. The desktop confirmation, tasks,
// model catalog and quota are fixtures. Never serve a user's database or shell,
// and never bind this one-use test invitation to a network interface.
func TestPhoneSimulator(t *testing.T) {
	platform := os.Getenv("MOBILE_TEST_PLATFORM")
	host := "127.0.0.1"
	switch platform {
	case "android":
		host = "10.0.2.2" // The Android emulator's alias for the host loopback.
	case "ios":
	default:
		t.Skip("run via scripts/mobile-test.sh")
	}
	const web = "web/dist"
	if _, err := os.Stat(filepath.Join(web, "index.html")); err != nil {
		t.Fatal("build web first")
	}
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir := t.TempDir()
	filter, err := triage.New(triage.Config{})
	must(t, err)
	db, err := store.Open(filepath.Join(dir, "mobile.db"), filter)
	must(t, err)
	defer db.Close()
	const missingTurn = "执行电脑已重连，无法确认这轮任务是否完成。请先核对结果，再决定是否重试。"
	must(t, db.CreateTask(t.Context(), store.Task{
		ID: "simulator", Title: "模拟器会话", Node: "simulator", Workspace: "sample", Runtime: "codex",
		Status: store.TaskFailed, Error: missingTurn, Effort: "high",
	}))
	// Fill one page with non-rendered session events. The text on the next
	// page must survive a dropped response and reopening the same preview.
	for range 500 {
		_, err = db.AppendTaskEvent(ctx, "simulator", "session", struct{}{}, time.Now())
		must(t, err)
	}
	// Only direct user input from three different regular chats contributes
	// to the recent topics view. Leave the live image at sequence 1.
	mention := func(task, text string, ago time.Duration) {
		_, err := db.AppendTaskEvent(ctx, task, "user", map[string]string{"text": text}, time.Now().Add(-ago))
		must(t, err)
	}
	mention("simulator", "界面可以再简洁一点吗？", 3*time.Hour)
	_, err = db.AppendTaskEvent(ctx, "simulator", "text", map[string]string{"text": "已收到第二页进度"}, time.Now())
	must(t, err)
	_, err = db.AppendTaskEvent(ctx, "simulator", "state", map[string]string{"text": "failed", "input": missingTurn}, time.Now())
	must(t, err)
	must(t, db.CreateTask(ctx, store.Task{
		ID: "live", Title: "后台同步样例", Node: "simulator", Workspace: "sample", Runtime: "codex",
		Status: store.TaskRunning,
	}))
	// Both registered projects have the same directory name. The terminal
	// windows below belong to a separate, unregistered third directory.
	preview := filepath.Join(dir, "sample")
	must(t, os.Mkdir(preview, 0700))
	sample, err := os.ReadFile(filepath.Join(web, "icon-192.png"))
	must(t, err)
	must(t, os.WriteFile(filepath.Join(preview, "sample.png"), sample, 0600))
	activity := "检查样例中的图片"
	begin := time.Now().Add(-2 * time.Hour)
	must(t, db.UpdateTask(ctx, "live", store.TaskPatch{Workdir: &preview, Activity: &activity, TurnAt: &begin}))
	_, err = db.AppendTaskEvent(ctx, "live", "text", map[string]string{"text": "已打开运行任务\n![配图](sample.png)"}, time.Now())
	must(t, err)
	mention("live", "把按钮放在右边怎么样？", 2*time.Hour)
	// The session list shows the heading and image name together.
	must(t, db.CreateTask(ctx, store.Task{
		ID: "illustrated", Title: "带图回复", Node: "simulator", Workspace: "sample", Runtime: "codex",
		Status: store.TaskIdle,
	}))
	reply := "### 图标对比\n![小刺头像](sample.png)"
	mention("illustrated", "能把头像旁的文案写得更自然吗？", time.Hour)
	must(t, db.UpdateTask(ctx, "illustrated", store.TaskPatch{Workdir: &preview, Result: &reply}))
	// Capture and undo use the real store against the disposable database.
	_, err = db.SaveKnowledge(ctx, store.Knowledge{
		Title: "小刺单独记住的习惯", Body: "回复尽量简短", Kind: "偏好", State: "active",
	})
	must(t, err)
	ws := memory.NewWorkspace("simulator", "sample", preview)
	change, ok := memory.Capture("以后周报写两段", ws, false)
	if !ok {
		t.Fatal("unable to capture sample preference")
	}
	_, err = db.Learn(ctx, "simulator", change)
	must(t, err)
	selection, err := db.MemoryContext(ctx, "周报", memory.PlanFor("周报", ws, true), 3600)
	must(t, err)
	if len(selection.Included) != 1 || selection.Included[0].Project != "sample" {
		t.Fatal("expected one project preference and no personal preferences")
	}
	_, err = db.AppendTaskEvent(ctx, "illustrated", "memory_context", map[string]any{"included": selection.Included}, time.Now())
	must(t, err)
	_, err = db.AppendTaskEvent(ctx, "illustrated", "result", map[string]string{"text": reply}, time.Now())
	must(t, err)
	app := api.NewServer(db, nil, nil, os.DirFS(web))
	defer app.Close()
	// A real, already finished receipt. The handset can open the exact
	// answer and continue to the current topic without dispatching a job.
	must(t, db.SavePersonal(ctx, todo.Change{ID: "minutes", Title: "核对会议纪要"}))
	active := &priority.Ref{ID: "minutes", Personal: true, Revision: 1}
	tm := store.Team{Role: store.TeamMain, Generation: 1}
	tm.Priorities.Active = active
	const mainID = "demo-main"
	must(t, db.CreatePriorityTask(ctx, store.Task{ID: mainID, Title: "小刺演示话题", Node: "simulator",
		Workspace: "sample", Runtime: "codex", Status: store.TaskIdle, Team: &tm}, map[string]any{"text": "只列纪要要点"}))
	seq, err := db.AppendTaskEvent(ctx, mainID, "result", map[string]string{"text": "纪要草稿已备好"}, time.Now())
	must(t, err)
	tm.Priorities.Active = nil
	tm.AppliedResult = seq
	must(t, db.FinishPriority(ctx, mainID, tm, *active, seq))
	// Resolve the latest check-in against the live local todo, without
	// including the title in either the answer or the check-in receipt.
	must(t, db.SavePersonal(ctx, todo.Change{ID: "overdue", Title: "核对青枫计划的交付范围", Due: time.Now().AddDate(0, 0, -1).Format(time.DateOnly)}))
	snapshot, err := db.CheckIn(ctx, time.Now(), 0, false)
	must(t, err)
	if snapshot.Next != "late" || snapshot.First == nil || snapshot.First.ID != "overdue" {
		t.Fatalf("expected overdue personal item, got %+v", snapshot)
	}
	_, err = db.AppendTaskEvent(ctx, mainID, "user", map[string]string{"text": "我回来了，先看什么？"}, time.Now())
	must(t, err)
	_, err = db.AppendTaskEvent(ctx, mainID, "today_context", map[string]any{"check_in": snapshot}, time.Now())
	must(t, err)
	offline := os.Getenv("MOKI_TEST_SECOND_OFFLINE")
	const replyChat = "extension:larkx:larkx:c2FtcGxl"
	const replyPath = "/api/conversations/" + replyChat + "/auto-reply"
	const commandChat = "extension:larkx:larkx:Y29tbWFuZHM"
	const commandPath = "/api/conversations/" + commandChat + "/commands"
	if offline != "" {
		// Disconnected synthetic conversations. No connector or model is
		// installed. Only revocation of the prepared grants is permitted.
		room := channel.Conversation{ID: commandChat, Source: "extension:larkx:larkx", NativeID: "commands", Kind: "group", Platform: "feishu", Title: "指令样例"}
		must(t, db.UpsertConversation(ctx, room))
		must(t, db.ChangeCommands(ctx, room, channel.CommandConfig{Agent: "demo", Prefix: "/问", Mention: true, Placement: channel.UnderQuote}, 0))
		must(t, db.UpsertConversation(ctx, channel.Conversation{ID: replyChat, Source: "extension:larkx:larkx", NativeID: "sample", Kind: "p2p", Platform: "feishu", Title: "托管样例"}))
		must(t, db.ChangeReply(ctx, replyChat, 0, func(p *store.ReplySettings) error {
			p.Binding = "isolated"
			p.Mode = autoreply.Shadow
			p.Current = &autoreply.Turn{ID: "sample", At: time.Now().UnixMilli(), Incoming: "早安", Draft: "早上好", Actual: "早呀", Status: autoreply.Observed}
			return nil
		}))
		db.OnChange = app.Notify
		// The second device will review this same preference in its next
		// question. Use real event sequence numbers for the example link.
		short := "我回来了，先看什么？"
		used, err := db.MemoryContext(ctx, short, memory.Plan(short), 2200)
		must(t, err)
		if len(used.Included) != 1 || used.Included[0].Project != "" {
			t.Fatal("missing personal preference")
		}
		_, err = db.AppendTaskEvent(ctx, mainID, "memory_context", map[string]any{"included": used.Included}, time.Now())
		must(t, err)
	}
	answer := "先看逾期的那一件，确认是否还需要处理。"
	tm.AppliedResult, err = db.AppendTaskEvent(ctx, mainID, "result", map[string]string{"text": answer}, time.Now())
	must(t, err)
	must(t, db.UpdateTask(ctx, mainID, store.TaskPatch{Result: &answer, Team: &tm}))
	must(t, db.SetCursor(ctx, "assistant", "main", mainID))
	app.Work = work.New(db)
	app.Work.OnNodes = func() { app.Notify("nodes") }
	// No native commands or node service. Only the live example below
	// accepts one controlled input through the regular phone API.
	n, err := node.New(node.Config{Name: "simulator", DataDir: dir, Outside: node.OutsideConfig{Disabled: true},
		Workspaces: []node.Workspace{{Name: "sample", Path: preview}}}, app.Work, "")
	must(t, err)
	var withdrawal mobileWithdrawal
	linkedPhone := platform == "ios" && offline != "" && os.Getenv("MOKI_TEST_LINKED_PHONE") == "1"
	if offline == "" || linkedPhone {
		withdrawal.live.Hub = app.Work
		n.SetHub(&withdrawal.live)
		n.RegisterRuntime(&withdrawal.live)
		defer withdrawal.live.stop(t, n)
		must(t, n.RunTurn(ctx, node.TurnReq{TaskID: "live", Runtime: "codex", Workspace: "sample", Interactive: true}))
		until(t, func() bool { return n.InputTicket("live") != "" })
	}
	link := work.LocalLink{N: n}
	app.Work.Attach(link)
	if offline == "" || linkedPhone {
		managedPhoneSample(t, ctx, db, preview)
	}
	const terminal = "11111111-1111-1111-1111-111111111111"
	const thread = "22222222-2222-2222-2222-222222222222"
	const controlPath = "/api/outside/simulator/codex:" + thread
	started := time.Now()
	showWindows := func(lease string) {
		app.Work.SetOutside("simulator", link, []node.OutsideSession{{
			ID: "agy:" + terminal, SessionID: terminal, Runtime: "agy", Cwd: "/windows", Where: "终端",
			State: node.OutsideIdle, UpdatedAt: started, Title: "未配对终端样例", ControlReason: "unpaired",
		}, {
			ID: "codex:" + thread, SessionID: thread, Runtime: "codex", Cwd: "/windows", Where: "终端",
			State: node.OutsideIdle, UpdatedAt: started, Title: "直连窗口样例",
			Control: &node.Control{Channel: "app-server", Lease: lease, Features: []string{"images"}},
		}})
	}
	showWindows("")
	defer app.Work.Wait()
	// The iOS foreground banner and the Android notification on the
	// shared workbench use only the in-memory feed of this test Hub.
	if platform == "ios" || offline != "" {
		app.Feed = push.NewFeed()
	}
	h, err := NewHub(t.Context(), dir, "测试工作台", app.Work.ServePairedNode)
	must(t, err)
	// Both machines have the same hostname. The public label should
	// match in the native picker and the workbench.
	app.WorkspaceName = h.WorkspaceName
	app.PairedComputers = h.WatchComputers(app.Work.OnNodes)
	var home *Hub
	var desktop *api.Server
	var studio *Node
	var studioConfig node.Config
	var turnLog string
	var reconnect mobileReconnect
	var panel mobilePanel
	phoneTurns := make(chan mobileTurn, 2)
	if offline != "" {
		// Only the second fixture has a pending review. Keep it pending
		// through the workspace switch, without invoking a real agent.
		now := time.Now()
		review, err := db.PersonalReview(ctx, now, 2200)
		must(t, err)
		recent, err := db.RecentInterests(ctx, now)
		must(t, err)
		if len(review.Included) != 1 || len(recent.Top()) != 1 {
			t.Fatal("missing sample review")
		}
		const question = "我最近常提什么？你了解我哪些偏好？"
		tm.InFlightInbox = []string{question}
		running := store.TaskRunning
		must(t, db.UpdateTask(ctx, mainID, store.TaskPatch{Team: &tm, TurnAt: &now, Status: &running}))
		_, err = db.AppendTaskEvent(ctx, mainID, "user", map[string]string{"text": question}, now)
		must(t, err)
		_, err = db.AppendTaskEvent(ctx, mainID, "memory_context", map[string]any{"included": review.Included, "interests": len(recent.Top())}, now)
		must(t, err)
		_, err = db.AppendTaskEvent(ctx, mainID, "state", map[string]string{"text": "running"}, now)
		must(t, err)
		h.Lock()
		h.data.Display = "书房电脑"
		h.Unlock()
		h.ReserveLocal("simulator")
		app.ComputerLabel = h.ComputerLabel
		home, desktop = newHandoffDesktop(t, web)
		desktop.SetDesktopPanel(&panel)
		home.ConfigureDesktop(desktop.DesktopHandler(), desktop.UsesSharedDesktop)
		h.ConfigureDesktop(app.DesktopHandler(), app.UsesSharedDesktop)
		studio, studioConfig, turnLog = projectFixture(t, h, home)
		panel.node.Store(studio)
		defer func() {
			if studio != nil {
				studio.Close()
			}
		}()
		until(t, func() bool {
			for _, target := range app.Work.Nodes(ctx) {
				if target.Name == "studio" && target.ProjectAccess == "ready" {
					return true
				}
			}
			return false
		})
	}
	phone := app.PhoneHandler()
	var quotaReads, undos, restores, saves, topics, retries, initialReads, stops atomic.Uint32
	var draftChecks atomic.Uint32
	var denials atomic.Uint32
	var notificationApproval atomic.Pointer[string]
	quotaAt := time.Now().Add(-5 * time.Minute).UnixMilli()
	const freshQuota = `{"runtime":"codex","status":"ok","windows":[{"minutes":300,"remaining_percent":0},{"minutes":10080,"remaining_percent":73}]}`
	var refreshedAt atomic.Int64
	var listFaultUntil atomic.Int64
	var progressed, imageFailed, interruptedStream, laptopOffline, childReadFailed atomic.Bool
	// The running task and its draft stay on screen while the reported
	// executor disconnects, compares its inventory and resumes reporting.
	if linkedPhone {
		// The Swift bridge test has no UI to drive the reconnect sequence.
		must(t, queueOnDesktop(t, app, "queued121"))
	}
	var progressStage atomic.Uint32
	progressRead := make(chan uint32, 1)
	var restarts, slowLoads atomic.Uint32
	signedAndroid := platform == "android" && os.Getenv("UPGRADE_TO") != ""
	launch := os.Getenv("MOKI_TEST_ANDROID_LAUNCH")
	h.lan.app = func(manager bool, w http.ResponseWriter, r *http.Request) {
		// Keep counts, events and both same-named projects available. Fail
		// only the list read, without a reconnect or a change event.
		if offline != "" && r.Method == http.MethodGet && r.URL.Path == "/api/nodes" {
			_, err := os.Stat(offline + ".list")
			if err == nil || time.Now().UnixMilli() < listFaultUntil.Load() {
				t.Log("Only the computer list returned 503")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":"暂时连不上工作台，请检查电脑和网络后重试。"}`)
				return
			}
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/approvals/") {
			// A preview and a cancelled prompt must still produce zero writes.
			// Enable the separate rejection test only after both have closed.
			if manager && offline != "" && r.URL.Path == "/api/approvals/review-simulator" {
				_, ready := os.Stat(offline + ".denial")
				if (platform == "android" && ready == nil) || (platform == "ios" && laptopOffline.Load()) {
					if attempt := denials.Add(1); attempt <= 2 {
						checkMobileDenial(t, app, db, link, showWindows, "review-simulator", attempt == 1, w, r)
						return
					}
				}
			}
			// Only the remaining laptop approval can be rejected from
			// the Android notification, once, after the two inbox checks.
			if manager && platform == "android" && offline != "" && denials.Load() == 2 {
				if id := notificationApproval.Load(); id != nil && r.URL.Path == "/api/approvals/"+*id &&
					notificationApproval.CompareAndSwap(id, nil) {
					checkMobileDenial(t, app, db, link, showWindows, *id, false, w, r)
					return
				}
			}
			t.Error("a preview or cancelled decision submitted an approval")
			http.Error(w, "unexpected approval", http.StatusForbidden)
			return
		}
		// Only the second isolated Hub has a manager phone and a paired
		// temporary project node. Never grant the general management API.
		if manager && offline != "" {
			if r.Method == http.MethodGet && (r.URL.Path == "/api/auto-replies" || r.URL.Path == replyPath ||
				r.URL.Path == "/api/command-chats" || r.URL.Path == commandPath) {
				phone(true, w, r)
				return
			}
			if r.Method == http.MethodPost && r.URL.Path == commandPath {
				var op struct {
					Agent    *string `json:"agent"`
					Revision int64   `json:"revision"`
					Direct   bool    `json:"direct"`
				}
				if json.NewDecoder(r.Body).Decode(&op) != nil || op.Agent == nil || *op.Agent != "" || op.Direct || op.Revision != 1 {
					http.Error(w, "only revoke the sample shortcut", 403)
					return
				}
				data, _ := json.Marshal(op)
				r.Body = io.NopCloser(bytes.NewReader(data))
				phone(true, w, r)
				return
			}
			if r.Method == http.MethodPost && r.URL.Path == replyPath {
				var op struct {
					Action   string `json:"action"`
					Revision int64  `json:"revision"`
				}
				if json.NewDecoder(r.Body).Decode(&op) != nil || op.Action != "stop" || op.Revision != 1 {
					http.Error(w, "only revoke the sample grant", 403)
					return
				}
				data, _ := json.Marshal(op)
				r.Body = io.NopCloser(bytes.NewReader(data))
				phone(true, w, r)
				return
			}
			// Preserve the approved device's permission on the dashboard.
			// Only the linked Swift test can act on the one prepared job.
			// Project creation and real execution stay disabled here.
			if r.Method == http.MethodGet && r.URL.Path == "/api/managed" ||
				linkedPhone && r.URL.Path == "/api/managed/runs/fixture-job" {
				phone(manager, w, r)
				return
			}
			// Leave the parent on screen while the first attempt to open
			// the child fails. This test may only register the child.
			if r.Method == http.MethodPost && r.URL.Path == "/api/nodes/projects" {
				body, err := io.ReadAll(r.Body)
				r.Body.Close()
				r.Body = io.NopCloser(bytes.NewReader(body))
				var op struct{ Node, Action, Path string }
				if err != nil || json.Unmarshal(body, &op) != nil {
					t.Error("invalid project selection")
					http.Error(w, "invalid selection", http.StatusBadRequest)
					return
				}
				child := op.Node == "studio" && op.Path == filepath.Join(studioConfig.ProjectFolders.Roots[0], "existing")
				if child && op.Action == "browse" && childReadFailed.CompareAndSwap(false, true) {
					t.Log("First open of the selected child folder returned 503")
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusServiceUnavailable)
					fmt.Fprint(w, `{"error":"读取子文件夹失败，请重试。"}`)
					return
				}
				if child && op.Action == "browse" {
					t.Log("Phone retried the selected child folder")
				}
				if op.Action == "bind" && !child {
					t.Error("phone registered the wrong directory")
					http.Error(w, "unexpected selection", http.StatusBadRequest)
					return
				}
			}
			if r.Method == http.MethodGet && r.URL.Path == "/api/nodes" ||
				r.Method == http.MethodPost && (r.URL.Path == "/api/nodes/projects" || r.URL.Path == "/api/nodes/tools" ||
					r.URL.Path == "/api/tasks" || strings.HasPrefix(r.URL.Path, "/api/tasks/") && strings.HasSuffix(r.URL.Path, "/input")) {
				input := strings.HasPrefix(r.URL.Path, "/api/tasks/") && strings.HasSuffix(r.URL.Path, "/input")
				key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
				if (r.URL.Path == "/api/tasks" || input) && key == "" {
					t.Error("native bridge lost the request key")
					http.Error(w, "missing request key", http.StatusBadRequest)
					return
				}
				if input {
					reconnect.forward(t, w, r, phone, phoneTurns)
				} else {
					phone(true, w, r)
				}
				return
			}
			if r.Method == http.MethodGet {
				manager = false
			}
		}
		// The test window can connect and disconnect, never forward input.
		if !manager && r.Method == http.MethodPost && r.URL.Path == controlPath+"/control" {
			var cmd node.ControlRequest
			if json.NewDecoder(r.Body).Decode(&cmd) != nil || (cmd.Action != "attach" && cmd.Action != "detach") {
				http.Error(w, "unsupported test action", http.StatusForbidden)
				return
			}
			if cmd.Action == "attach" {
				showWindows("simulated")
			} else {
				showWindows("")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if (!manager || linkedPhone) && r.Method == http.MethodPost && r.URL.Path == "/api/tasks/live/action" {
			withdrawal.forward(t, app, w, r, phone)
			return
		}
		// Only the disposable live fixture can stop.
		if !manager && r.Method == http.MethodPost && r.URL.Path == "/api/tasks/live/cancel" {
			attempt := stops.Add(1)
			fmt.Println("Simulator stop request", attempt)
			switch attempt {
			case 1:
				progressStage.Store(1)
				app.Notify("nodes")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"error":"模拟停止失败，请重试"}`)
			case 2:
				if progressStage.Load() != 0 {
					t.Error("retried before checking the running task after reconnection")
				}
				status := store.TaskCanceled
				if err := db.UpdateTask(ctx, "live", store.TaskPatch{Status: &status}); err != nil {
					t.Error(err)
					http.Error(w, "update failed", http.StatusInternalServerError)
					return
				}
				app.Notify("tasks")
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Error("duplicate stop")
				http.Error(w, "duplicate stop", http.StatusConflict)
			}
			return
		}
		// Fail the first save, undo and restoration before dispatch to verify explicit retry.
		if !manager && r.Method == http.MethodPost && r.URL.Path == "/api/knowledge/interest" {
			if topics.Add(1) == 1 {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			phone(false, w, r)
			return
		}
		if !manager && r.Method == http.MethodPost && r.URL.Path == "/api/knowledge/save" {
			if saves.Add(1) == 1 {
				http.Error(w, "read only", http.StatusForbidden)
				return
			}
			phone(false, w, r)
			return
		}
		if !manager && r.Method == http.MethodPost && r.URL.Path == "/api/knowledge/undo" {
			if undos.Add(1) == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":"模拟记忆服务中断"}`)
				return
			}
			phone(false, w, r)
			return
		}
		if !manager && r.Method == http.MethodPost && r.URL.Path == "/api/knowledge/restore" {
			if restores.Add(1) == 1 {
				http.Error(w, "read only", http.StatusForbidden)
				return
			}
			phone(false, w, r)
			return
		}
		// Searching task text is a read even though it uses POST to keep
		// the query out of URLs. Use the ordinary phone handler, never
		// the settings panel, and only the isolated test workbench.
		if offline != "" && r.Method == http.MethodPost && r.URL.Path == "/api/tasks/search" {
			phone(false, w, r)
			return
		}
		if manager || r.Method != http.MethodGet {
			http.Error(w, "read only", 403)
			return
		}
		if offline != "" && r.URL.Path == "/api/device/info" {
			if _, err := os.Stat(offline); err == nil {
				http.Error(w, "alternate workspace unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		switch r.URL.Path {
		case "/api/workflow-runs":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"id":"review-demo","reply":"Draft","conversation_id":"review-source","steps":[],"name":"核对回复样例","state":"draft","current":0,"revision":2,"updated_at":"2026-12-21T10:00:00Z"}]`)
		case "/api/conversations/review-source":
			w.Header().Set("Content-Type", "application/json")
			if draftChecks.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":"模拟原会话暂不可用"}`)
				return
			}
			fmt.Fprint(w, `{"id":"review-source","source":"本地示例","title":"设计讨论","can_send":false}`)
		case "/api/outside/simulator/agy:" + terminal + "/events", controlPath + "/events":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[]`)
		case "/api/device/stream":
			if platform == "ios" && interruptedStream.CompareAndSwap(false, true) {
				// Send the real hello, end this connection and publish while
				// disconnected. Only a resumed subscription can show the banner.
				w.Header().Set("Connection", "close")
				ctx, cancel := context.WithCancel(r.Context())
				cancel()
				phone(false, w, r.WithContext(ctx))
				app.Feed.Publish(push.Notification{Title: "模拟器收到了新消息", Kind: "task_done", Body: "前台通知检查",
					URL: "#/todo?t=simulator", Data: map[string]string{"task_id": "simulator"}})
				return
			}
			phone(false, w, r)
		case "/":
			if withdrawal.key.Load() != nil {
				withdrawal.reopened.Store(true)
			}
			// The isolated iOS simulator cannot use the host-side Android
			// marker. Select the same offline fixture on a cold launch.
			if platform == "ios" && offline != "" {
				laptopOffline.Store(r.URL.Query().Get("simulator_case") == "laptop-offline")
				if r.URL.Query().Get("simulator_case") == "list-recovery" {
					listFaultUntil.Store(time.Now().Add(10 * time.Second).UnixMilli())
				} else {
					listFaultUntil.Store(0)
				}
			}
			// The first reload after the lost receipt fails. Retrying may
			// reload the document, never replay a turn.
			if reconnect.interrupt.Swap(false) {
				reconnect.restarted.Store(true)
				http.Error(w, "handoff reconnect", http.StatusServiceUnavailable)
				return
			}
			// Both clients relaunch twice with a draft. Bind the delay and
			// HTTP 503 to the intended launch, independently of automatic
			// WebView reloads or cancelled requests in earlier scenarios.
			if offline == "" {
				scenario := r.URL.Query().Get("simulator_case")
				if platform == "android" {
					data, _ := os.ReadFile(launch)
					scenario = string(data)
				}
				var attempt uint32
				switch scenario {
				case "slow":
					if slowLoads.Add(1) == 1 {
						attempt = 1
					}
				case "failure":
					attempt = restarts.Add(1) + 1
				}
				fmt.Println("Simulator document scenario", attempt)
				delay := 15 * time.Second
				if attempt == 2 {
					delay = 2 * time.Second
				}
				if attempt > 0 && attempt <= 3 {
					select {
					case <-time.After(delay):
					case <-r.Context().Done():
						return
					}
				}
				if attempt == 2 {
					http.Error(w, "test document unavailable", http.StatusServiceUnavailable)
					return
				}
			}
			phone(false, w, r)
		case "/api/usage":
			// Both clients leave the running thread before opening usage.
			if progressed.CompareAndSwap(false, true) {
				if _, err := db.AppendTaskEvent(ctx, "live", "text", map[string]string{"text": "切页期间的新进度"}, time.Now()); err != nil {
					t.Error(err)
				}
				app.Notify("tasks")
			}
			phone(false, w, r)
		case "/api/tasks/live/events/1/image":
			w.Header().Set("Cache-Control", "no-store")
			if imageFailed.CompareAndSwap(false, true) {
				http.Error(w, "temporary failure", http.StatusServiceUnavailable)
				return
			}
			phone(false, w, r)
		case "/api/tasks/live/events":
			// The final quota request closes the window for reading the new
			// event. Reopening the thread must already have it in memory.
			// The accepted live input is event 4. Do not reopen earlier pages.
			after := r.URL.Query().Get("after")
			if !withdrawal.reopened.Load() && quotaReads.Load() >= 2 && after != "3" && !(after == "4" && withdrawal.live.inputs.Load() == 1) {
				http.Error(w, "progress no longer available", http.StatusServiceUnavailable)
				return
			}
			phone(false, w, r)
		case "/api/tasks/simulator/events":
			after := r.URL.Query().Get("after")
			if after == "500" && retries.Add(1) == 1 {
				http.Error(w, "temporary failure", http.StatusServiceUnavailable)
				app.Notify("tasks")
				return
			}
			// Once the first page has been read it is unavailable again.
			// Reopening the preview must not depend on replay from zero.
			if after == "0" && initialReads.Add(1) > 1 {
				http.Error(w, "first page offline", http.StatusServiceUnavailable)
				return
			}
			phone(false, w, r)
		case "/api/usage/quota":
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.RawQuery == "":
				quotaReads.CompareAndSwap(0, 1)
				if at := refreshedAt.Load(); at > 0 {
					fmt.Fprintf(w, `[{"node":"simulator","runtime":"codex","status":"ok","at":%d,"result":%s}]`, at, freshQuota)
				} else {
					fmt.Fprintf(w, `[{"node":"simulator","runtime":"codex","status":"timeout","at":%d,"result":{"runtime":"codex","status":"ok","windows":[{"minutes":300,"remaining_percent":51}]}}]`, quotaAt)
				}
			case r.URL.Query().Get("node") != "simulator" || r.URL.Query().Get("runtime") != "codex":
				http.Error(w, "unknown tool", http.StatusBadRequest)
			case !quotaReads.CompareAndSwap(1, 2):
				http.Error(w, "expected exactly one explicit retry", http.StatusConflict)
			default:
				refreshedAt.Store(time.Now().UnixMilli())
				fmt.Fprint(w, freshQuota)
			}
		case "/api/nodes":
			w.Header().Set("Content-Type", "application/json")
			if stage := progressStage.Load(); stage > 0 {
				if stage == 1 {
					fmt.Fprint(w, `[{"name":"simulator","online":false,"paired":true}]`)
				} else {
					fmt.Fprint(w, `[{"name":"simulator","online":true,"paired":true,"syncing_tasks":true}]`)
				}
				select {
				case progressRead <- stage:
				default:
				}
				return
			}
			fmt.Fprint(w, `[{"name":"simulator","online":true,"info":{"name":"simulator","runtimes":[{"name":"codex","version":"sample"}],
				"workspaces":[{"name":"sample","path":"/sample","worktree":false},{"name":"notes","path":"/notes","worktree":true}]}}]`)
		case "/api/session/models":
			// The other computer supports its own tools. Never give it the
			// local Codex fixture's model or reasoning controls.
			if r.URL.Query().Get("node") == "studio" {
				phone(false, w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"runtime":"codex","can_effort":true,"workspace_effort":"high","default":"example","models":[
				{"id":"example","name":"Example 6.3 Pro · Provider","efforts":["low","high"],"default_effort":"low"},
				{"id":"sample-standard"},{"id":"sample-mini"},{"id":"sample-pro"},{"id":"sample-code"},
				{"id":"sample-reasoning"},{"id":"sample-extended"},
				{"id":"sample-fast","name":"示例快速模型","efforts":["low"],"default_effort":"low"}
			]}`)
		default:
			phone(false, w, r)
		}
	}
	closed := make(chan error, 2)
	if home != nil && (platform == "android" || linkedPhone) {
		// Pair a regular phone directly to the executor's private workbench.
		// This uses the same browser panel as the actual desktop below.
		home.lan.app = desktop.PhoneHandler()
		secondary, invitation := mobileReceiver(t, home, host, false, closed)
		defer secondary.Close()
		fmt.Println("Simulator secondary ready", invitation)
	}
	srv, code := mobileReceiver(t, h, host, offline != "", closed)
	defer srv.Close()
	fmt.Println("Simulator receiver ready", code)
	// Simulate the desktop in the disposable test environment. Go tests
	// separately cover a mismatched code, denial, expiration and revocation.
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	var previous mobileTurn
	var reminderTask, approvalTask string
	var progressTimer <-chan time.Time
	// The signed Android test leaves the app before the desktop replies.
	// Keep the network loop active while the first phone turn is buffered.
	handoffs := phoneTurns
	var background string
	if signedAndroid && offline != "" {
		background = offline + ".background"
		handoffs = nil
	}
	localOffline := false
	for {
		select {
		case err := <-closed:
			t.Fatal(err)
		case stage := <-progressRead:
			// Start only after the handset reads the change. Allow time to
			// compare the detail, activity list and original draft in each state.
			if progressTimer == nil && progressStage.Load() == stage {
				fmt.Println("Phone observed executor transition", stage)
				progressTimer = time.After(12 * time.Second)
			}
		case <-progressTimer:
			progressTimer = nil
			if !progressStage.CompareAndSwap(1, 2) {
				must(t, queueOnDesktop(t, app, "queued121"))
				progressStage.Store(0)
			}
			app.Notify("nodes")
		case input := <-handoffs:
			if previous.path != "" && (previous.path != input.path || previous.key == input.key) {
				t.Fatal("the phone continued a new task or reused the previous turn key")
			}
			task := checkMobileHandoff(t, desktop, &panel, input, turnLog, previous.path == "", background)
			if previous.path != "" {
				seedMobileApprovals(t, db, task)
				reminderTask, approvalTask = task, task
			}
			previous = input
		case <-tick.C:
			if handoffs == nil && len(phoneTurns) != 0 {
				if _, err := os.Stat(background); err == nil {
					handoffs = phoneTurns
				}
			}
			// The user has left the thread. Send one ordinary notification
			// for the actual task established by the four turns above.
			if platform == "android" && reminderTask != "" {
				if _, err := os.Stat(offline + ".reminder"); err == nil && app.Feed.Subscribers() > 0 {
					app.Feed.Publish(push.Notification{Title: "任务完成 · 跨端接力", Kind: "task_done",
						Tag: "task-" + reminderTask, URL: "#/todo?t=" + reminderTask, Data: map[string]string{"task_id": reminderTask}})
					reminderTask = ""
				}
			}
			if platform == "android" && approvalTask != "" && offline != "" && denials.Load() == 2 {
				if _, err := os.Stat(offline + ".approval-reminder"); err == nil && app.Feed.Subscribers() > 0 {
					id := "review-" + approvalTask
					notificationApproval.Store(&id)
					app.Feed.Publish(push.Notification{Title: "需要审批 · 跨端接力", Kind: "approval", Urgent: true,
						Body: "笔记本 · sample", Tag: "approval-" + id, URL: "#/todo?t=" + approvalTask,
						Data:    map[string]string{"task_id": approvalTask, "approval_id": id},
						Actions: []push.Action{{Action: "allow", Title: "允许"}, {Action: "deny", Title: "拒绝"}}})
					approvalTask = ""
				}
			}
			// Drop one or both computers while the phone keeps the project
			// menu open. Keep the workbench and its pairing available.
			if offline != "" {
				_, all := os.Stat(offline + ".all")
				if all == nil && !localOffline {
					app.Work.Detach(link)
					localOffline = true
				} else if os.IsNotExist(all) && localOffline {
					// A different, task-only computer is now available on the
					// laptop's private workbench. Its same-named project must
					// not hide the way back to the shared conversation.
					archive := pairProjectComputer(t, home, nil, node.Config{
						Name: "资料机", DataDir: t.TempDir(), Outside: node.OutsideConfig{Disabled: true},
						T3:         node.RuntimeConfig{Enabled: true, Path: filepath.Join(filepath.Dir(turnLog), "t3")},
						Workspaces: []node.Workspace{{Name: "sample", Path: t.TempDir()}},
					})
					t.Cleanup(archive.Close)
					until(t, func() bool {
						machines := desktop.Work.Nodes(ctx)
						return len(machines) == 1 && machines[0].Online && machines[0].Name == "资料机"
					})
					// The public name changes while the phone uses the other
					// workspace. Do not start discovery in this test fixture.
					h.Lock()
					h.data.Display = "书房工作台"
					h.Unlock()
					app.Work.Attach(link)
					localOffline = false
				}
				_, stat := os.Stat(offline + ".node")
				unavailable := localOffline || stat == nil || laptopOffline.Load()
				if unavailable && studio != nil {
					panel.node.Store(nil)
					studio.Close()
					studio = nil
				} else if !unavailable && os.IsNotExist(stat) && studio == nil {
					studio = projectComputer(t, studioConfig, home)
					panel.node.Store(studio)
				}
			}
			if approveSimulatorPhone(t, h, offline != "") {
				fmt.Println("Simulator test device paired")
			}
			if home != nil && approveSimulatorPhone(t, home, false) {
				fmt.Println("Simulator secondary phone paired")
			}
		case <-ctx.Done():
			return
		}
	}
}

// All three test listeners use loopback; the phone still verifies a
// distinct certificate and must obtain a separate approval for each.
func mobileReceiver(t *testing.T, h *Hub, host string, primary bool, closed chan<- error) (*http.Server, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	der, err := lanCertificate(host, key)
	must(t, err)
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	must(t, err)
	// Use only the two reserved iOS codes. Android decodes the
	// actual port from its invitation, so concurrent jobs can coexist.
	var ln *net.TCPListener
	code := "ZZZZZ0000000"
	last := pairing.FirstPort
	if host == "10.0.2.2" {
		last += pairing.Ports - 1
	} else if primary {
		last++
		code = "ZZZZZ1000000"
	}
	first := pairing.FirstPort
	if host == "127.0.0.1" {
		// A reserved code points to exactly one port.
		first = last
	}
	for port := last; port >= first; port-- {
		ln, err = net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err == nil {
			break
		}
	}
	must(t, err)
	t.Cleanup(func() { ln.Close() })
	if host == "10.0.2.2" {
		ap := netip.AddrPortFrom(netip.MustParseAddr(host), ln.Addr().(*net.TCPAddr).AddrPort().Port())
		code, err = pairing.Invite(ap, "000000000")
		must(t, err)
	}
	h.lan.listener = ln
	h.lan.requests = map[string]map[*http.Request]context.CancelFunc{}
	h.lan.pin = fmt.Sprintf("%x", sha256.Sum256(spki))
	// A cold Xcode runner can spend more than 15 minutes installing its
	// simulator. This lifetime applies only to the loopback test fixture.
	h.lan.code, h.lan.until = code, time.Now().Add(25*time.Minute)
	mux := http.NewServeMux()
	mux.HandleFunc("/link/health", func(w http.ResponseWriter, r *http.Request) {
		h.phoneRequest(w, r, pairing.LAN)
	})
	mux.HandleFunc("/link/phone", traceSimulatorEnrollment(h.enroll, primary, os.Stdout))
	mux.HandleFunc("/", h.workbench)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 8 * time.Second}
	tlsCfg := &tls.Config{GetCertificate: rotatingCertificate(host, key, der, time.Now), MinVersion: tls.VersionTLS12}
	go func() { closed <- srv.Serve(tls.NewListener(ln, tlsCfg)) }()
	return srv, code
}

type simulatorEnrollmentResponse struct {
	http.ResponseWriter
	status int
}

func (w *simulatorEnrollmentResponse) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Both the initial request and confirmation checks use /link/phone. Trace
// transport progress only, without logging invitations, identities or bodies.
func traceSimulatorEnrollment(enroll http.HandlerFunc, primary bool, log io.Writer) http.HandlerFunc {
	var requests atomic.Uint32
	return func(w http.ResponseWriter, r *http.Request) {
		id := requests.Add(1)
		fmt.Fprintf(log, "Simulator /link/phone primary=%t request=%d received\n", primary, id)
		out := &simulatorEnrollmentResponse{ResponseWriter: w, status: http.StatusOK}
		enroll(out, r)
		fmt.Fprintf(log, "Simulator /link/phone primary=%t request=%d HTTP %d\n", primary, id, out.status)
	}
}

func approveSimulatorPhone(t *testing.T, h *Hub, manage bool) bool {
	t.Helper()
	h.Lock()
	var pending Request
	for _, q := range h.pending {
		pending = q
		break
	}
	h.Unlock()
	if pending.Mobile && pending.Key != "" {
		must(t, h.act(Action{Op: "approve", ID: pending.Key, Code: pending.Verify, Manage: manage}))
		return true
	}
	return false
}
