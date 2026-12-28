package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
)

var upgrader = websocket.Upgrader{
	// Nodes are not browsers; refuse cross-site browser upgrades outright.
	CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
}

// ServeNode accepts a node link (GET /api/node, WebSocket). Authentication
// happens before this handler (bearer token or verified Tailscale identity).
func (m *Manager) ServeNode(w http.ResponseWriter, r *http.Request) {
	m.ServePairedNode("", w, r)
}

// ServePairedNode binds the hello to the approved node name. Legacy
// authenticated routes pass an empty name.
func (m *Manager) ServePairedNode(expected string, w http.ResponseWriter, r *http.Request) {
	m.serveNode(expected, false, w, r)
}

func (m *Manager) serveNode(expected string, local bool, w http.ResponseWriter, r *http.Request) {
	raw, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade already wrote the HTTP error
	}
	conn := &rconn{Conn: raw}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var hello node.Frame
	if err := conn.ReadJSON(&hello); err != nil || hello.Type != "hello" || hello.Node == "" || hello.Info == nil {
		_ = conn.close(4002, "expected hello")
		return
	}
	if !local && hello.Node == m.localName || local && !hello.Recovery {
		conn.close(4003, "reserved local identity")
		return
	}
	if expected != "" {
		if hello.Node != expected || hello.Info.Name != expected {
			conn.close(4003, "identity mismatch")
			return
		}
		if current, err := m.link(expected); err == nil {
			if _, remote := current.(*remoteLink); !remote {
				conn.close(4003, "local name reserved")
				return
			}
		}
	}
	ctx := context.Background()
	link := &remoteLink{local: local, paired: !local && expected != "", name: hello.Node, info: *hello.Info, conn: conn, pending: map[string]chan node.Frame{}, recovery: hello.Recovery}
	old, err := m.openRemote(ctx, link, hello)
	if err != nil {
		_ = conn.close(1011, "handshake failed")
		return
	}
	if old != nil {
		_ = old.conn.close(4001, "replaced by a newer connection")
	}
	if !link.recovery {
		m.resumePendingInputs(link.name)
		m.resumeTeams()
	}
	defer m.Detach(link)
	defer link.failPending()

	// Liveness: ping every 20s; 60s silence = dead.
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	conn.SetPingHandler(func(s string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		conn.mu.Lock()
		defer conn.mu.Unlock()
		return conn.WriteControl(websocket.PongMessage, []byte(s), time.Now().Add(5*time.Second))
	})
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				conn.mu.Lock()
				err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
				conn.mu.Unlock()
				if err != nil {
					return
				}
			}
		}
	}()

	for {
		var f node.Frame
		if err := conn.ReadJSON(&f); err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		m.touch(hello.Node)
		switch f.Type {
		case "res":
			link.resolve(f)
		case "preview":
			if local && f.Event != nil && f.TaskID != "" {
				if current, _ := m.link(link.name); current == link {
					m.preview(f.TaskID, f.Event.Text)
				}
			}
		case "info":
			// An executor change preserves the connection identity and receipt cursor.
			if f.Info != nil && f.Info.Name == link.name {
				m.mu.Lock()
				current := m.nodes[link.name] == link
				if current {
					link.mu.Lock()
					link.info = *f.Info
					link.infoRevision++
					link.mu.Unlock()
					m.clearQuotaLocked(link.name)
				}
				m.mu.Unlock()
				if current {
					m.nodesChanged()
				}
			}
		case "outside":
			m.SetOutside(hello.Node, link, f.Outside)
		case "synced", "event":
			if err := m.acceptRemote(ctx, link, f); err != nil {
				slog.Error("node event", "node", hello.Node, "seq", f.Seq, "err", err)
				_ = conn.close(1011, "event failed")
				return
			}
			if f.Type == "event" {
				if err := conn.send(node.Frame{Type: "ack", Seq: f.Seq}); err != nil {
					return
				}
			}
		}
	}
}

func (m *Manager) openRemote(ctx context.Context, link *remoteLink, hello node.Frame) (*remoteLink, error) {
	m.remoteMu.Lock()
	defer m.remoteMu.Unlock()
	link.cursor = "acked"
	if hello.OutboxID != "" {
		link.cursor += ":" + hello.OutboxID
	}
	cur, err := m.store.Cursor(ctx, "node:"+link.name, link.cursor)
	if err != nil {
		return nil, err
	}
	link.acked, _ = strconv.ParseInt(cur, 10, 64)
	if link.recovery {
		link.pendingSync, err = m.store.BusyOnNode(ctx, link.name)
		if err != nil {
			return nil, err
		}
		// Nodes may be read by OnNodes under remoteMu. Publish a separate
		// flag through replay, until the node confirms its inventory.
		link.syncingTasks.Store(len(link.pendingSync) != 0)
	}
	if err := link.conn.send(node.Frame{Type: "welcome", Acked: link.acked}); err != nil {
		return nil, err
	}
	return m.replace(link, hello.LocalQuotas...), nil
}

func (m *Manager) acceptRemote(ctx context.Context, link *remoteLink, f node.Frame) error {
	m.remoteMu.Lock()
	defer m.remoteMu.Unlock()
	if current, _ := m.link(link.name); current != link {
		return errors.New("connection replaced")
	}
	if f.Type == "synced" {
		if link.pendingSync == nil {
			return nil
		}
		for _, id := range f.Active {
			delete(link.pendingSync, id)
		}
		var interrupted []store.Task
		for id := range link.pendingSync {
			t, err := m.store.GetTask(ctx, id)
			if err != nil {
				return err
			}
			if t.Node != link.name || !busyStatus(t.Status) {
				continue
			}
			if link.local {
				interrupted = append(interrupted, t)
			} else if err := m.missingTurn(ctx, id); err != nil {
				return err
			}
		}

		// Older residents retain active jobs but drop new Info fields. After
		// reconnect, allow one read-only ticket lookup for a surviving job.
		if link.paired && len(f.Active) > 0 {
			link.recheckInput.Store(true)
		}
		link.pendingSync = nil
		link.synced.Store(true)
		if link.syncingTasks.Swap(false) {
			m.nodesChanged()
		}
		if link.local {
			m.localSynced(link, interrupted)
		} else {
			m.resumePendingInputs(link.name)
			m.resumeTeams()
		}
		return nil
	}
	if f.Seq <= link.acked {
		return nil
	}
	cursor := store.NodeCursor{Node: link.name, Key: link.cursor, Seq: f.Seq}
	if f.Kind == "local_restart" && link.local {
		if err := m.stoppedReceipt(ctx, f, cursor); err != nil {
			return err
		}
	} else if err := m.applyEvent(ctx, f, cursor); err != nil {
		return err
	}
	if f.Kind == "session_event" && f.Event.Type == node.EvState && f.Event.Text != node.StateRunning {
		// A later turn on the same task is outside this handshake.
		delete(link.pendingSync, f.TaskID)
	}
	link.acked = f.Seq
	return nil
}

func (m *Manager) missingTurn(ctx context.Context, id string) error {
	reason := "执行电脑已重连，无法确认这轮任务是否完成。请先核对结果，再决定是否重试。"
	return m.SessionEvent(ctx, id, agent.Event{Type: node.EvState, Text: node.StateFailed, Input: reason, IsError: true, At: time.Now()})
}

func (m *Manager) applyEvent(ctx context.Context, f node.Frame, cursor store.NodeCursor) error {
	switch f.Kind {
	case "session_event":
		if f.Event == nil || f.TaskID == "" {
			return errors.New("bad session_event")
		}
		return m.sessionReceipt(ctx, f.TaskID, *f.Event, &cursor)
	case "approval_request":
		if f.Approval == nil || f.Approval.TaskID != f.TaskID {
			return errors.New("bad approval_request")
		}
		return m.approvalReceipt(ctx, *f.Approval, &cursor)
	}
	// Unknown kinds from newer nodes are ignored and acknowledged.
	return m.store.SetCursor(ctx, "node:"+cursor.Node, cursor.Key, strconv.FormatInt(cursor.Seq, 10))
}

// replace attaches l and returns the link it displaced, if any.
func (m *Manager) replace(l NodeLink, readings ...agent.QuotaReading) *remoteLink {
	m.mu.Lock()
	old, _ := m.nodes[l.Name()].(*remoteLink)
	m.clearQuotaLocked(l.Name())
	// Do not carry readings over by node name or trust a network hello.
	// An older local executor has no readings and gets a normal first check.
	if link, ok := l.(*remoteLink); ok && link.local {
		now := time.Now()
		for _, q := range readings {
			if q.At > 0 && q.At <= now.UnixMilli() && link.info.QuotaStatus(q.Runtime) == "ready" {
				m.saveQuotaLocked(link.name, q.Quota.Checked(now), q.At)
			}
		}
	}
	m.nodes[l.Name()] = l
	delete(m.outside, l.Name()) // the old connection's report; the new one sends its own
	m.markSeenLocked(l)
	m.mu.Unlock()
	slog.Info("node attached", "node", l.Name())
	m.nodesChanged()
	return old
}

func (m *Manager) touch(name string) {
	m.mu.Lock()
	if current := m.nodes[name]; current != nil {
		m.markSeenLocked(current)
	}
	m.mu.Unlock()
}

type rconn struct {
	*websocket.Conn
	mu sync.Mutex
}

func (c *rconn) send(f node.Frame) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return c.WriteJSON(f)
}

func (c *rconn) close(code int, reason string) error {
	c.mu.Lock()
	_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
	c.mu.Unlock()
	return c.Conn.Close()
}

// remoteLink drives a node over its WebSocket.
type remoteLink struct {
	local        bool
	paired       bool
	changeMu     sync.Mutex
	recovery     bool
	cursor       string
	acked        int64
	pendingSync  map[string]bool
	syncingTasks atomic.Bool
	synced       atomic.Bool // First synced received, even if no tasks were busy at hello.
	turnInput    atomic.Bool // learned from run_turn through an older resident
	recheckInput atomic.Bool
	name         string
	info         node.Info
	infoRevision uint64
	conn         *rconn
	seq          atomic.Int64

	mu      sync.Mutex
	pending map[string]chan node.Frame
	closed  bool
}

func (l *remoteLink) Name() string                   { return l.name }
func (l *remoteLink) Info(context.Context) node.Info { l.mu.Lock(); defer l.mu.Unlock(); return l.info }

func (l *remoteLink) call(ctx context.Context, method string, params any) error {
	_, err := l.callResult(ctx, method, params)
	return err
}

// callResult sends a request and returns the node's result payload.
func (l *remoteLink) callResult(ctx context.Context, method string, params any) (json.RawMessage, error) {
	b, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(l.seq.Add(1), 10)
	ch := make(chan node.Frame, 1)
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, fmt.Errorf("节点 %s 已断开", l.name)
	}
	l.pending[id] = ch
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.pending, id)
		l.mu.Unlock()
	}()
	// After sending run_turn, transport failure is ambiguous. A capable
	// node will reconcile either outcome on reconnect. Keep the task
	// queued and never issue another turn until that evidence arrives.
	uncertain := func(err error) (json.RawMessage, error) {
		if method == "turn_steer" || method == "local_steer" {
			return nil, ErrSteerUnconfirmed
		}
		if method == "run_turn" && l.recovery {
			_ = l.conn.Close()
			slog.Warn("awaiting turn reconciliation", "node", l.name, "err", err)
			return nil, nil
		}
		return nil, err
	}
	if err := l.conn.send(node.Frame{Type: "req", ID: id, Method: method, Params: b}); err != nil {
		return uncertain(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return uncertain(fmt.Errorf("节点 %s 未响应 %s：%w", l.name, method, ctx.Err()))
	case res, ok := <-ch:
		if !ok {
			return uncertain(fmt.Errorf("节点 %s 已断开", l.name))
		}
		if !res.OK {
			switch method {
			case "turn_steer":
				// Older residents relay pipe failures as plain RPC errors.
				// Only the worker's explicit refusal is definitive.
				if res.Error != node.ErrTurnInputRejected.Error() {
					return nil, ErrSteerUnconfirmed
				}
				return nil, node.ErrTurnInputRejected
			case "local_steer":
				switch res.Error {
				case agent.ErrLiveInputUnconfirmed.Error(), "未收到追加回执", "EOF", "unexpected EOF", context.DeadlineExceeded.Error():
					return nil, ErrSteerUnconfirmed
				}
			}
			return nil, errors.New(res.Error)
		}
		return res.Result, nil
	}
}

func (l *remoteLink) resolve(f node.Frame) {
	l.mu.Lock()
	ch := l.pending[f.ID]
	l.mu.Unlock()
	if ch != nil {
		ch <- f
	}
}

func (l *remoteLink) failPending() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	for id, ch := range l.pending {
		close(ch)
		delete(l.pending, id)
	}
}

func (l *remoteLink) RunTurn(ctx context.Context, r node.TurnReq) error {
	if l.local {
		return l.call(ctx, "run_turn", node.LocalTurn{TurnReq: r, Interactive: r.Interactive, DeliveryDir: r.DeliveryDir, Preview: r.Preview != nil})
	}
	if l.paired && r.SupportsTurnInput() {
		// An older resident may omit new Info fields. It forwards the worker's
		// raw result, however. Missing support never means the turn failed.
		raw, err := l.callResult(ctx, "run_turn", node.PairedTurn{TurnReq: r, TurnInput: true})
		var support node.TurnInputSupport
		if err == nil && json.Unmarshal(raw, &support) == nil && support.TurnInput {
			l.turnInput.Store(true)
		}
		return err
	}
	return l.call(ctx, "run_turn", r)
}

func (l *remoteLink) Cancel(ctx context.Context, taskID string) error {
	return l.call(ctx, "cancel", node.CancelParams{TaskID: taskID})
}

func (l *remoteLink) Decide(ctx context.Context, id string, allow bool, reason string) error {
	return l.call(ctx, "decide", node.DecideParams{ID: id, Allow: allow, Reason: reason})
}

func (l *remoteLink) OutsideEvents(ctx context.Context, id string, after int64) ([]node.OutsideEvent, error) {
	raw, err := l.callResult(ctx, "outside_events", node.OutsideEventsParams{ID: id, After: after})
	if err != nil {
		if strings.HasPrefix(err.Error(), "unknown method") {
			return nil, fmt.Errorf("节点 %s 版本较旧，升级后才能查看外部会话", l.name)
		}
		return nil, err
	}
	var evs []node.OutsideEvent
	if err := json.Unmarshal(raw, &evs); err != nil {
		return nil, err
	}
	return evs, nil
}
