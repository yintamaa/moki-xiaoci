package pairlink

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yintamaa/life-agent/pkg/pairing"
)

const lanTransport = "lan"
const tailTransport = "tailscale"

func nodePath(addr string) pairing.Path {
	switch addr {
	case lanTransport:
		return pairing.LAN
	case "", tailTransport:
		return pairing.Tailscale
	default:
		return pairing.Relay
	}
}

type NodeHandler func(string, http.ResponseWriter, *http.Request)
type relayDialer func(context.Context, string, string, string, string) (*websocket.Conn, error)

type Hub struct {
	dialRelay relayDialer
	lan       localNetwork
	updating  bool
	embedded  bool
	localName string
	*state
	ctx              context.Context
	name             string
	serve            NodeHandler
	desktop          http.Handler
	usesShared       func(context.Context) (bool, error)
	sessions         map[*stream]Peer
	computers        map[string]string // last public labels by pinned peer, never persisted
	computersChanged func()
	reset            context.CancelFunc
	ready            map[string]bool
	problems         map[string]string
	slots            chan struct{}
	last             time.Time
}

// WorkspaceName is a label for local and paired clients, never an identity.
func (h *Hub) WorkspaceName() string {
	h.Lock()
	defer h.Unlock()
	return h.workspaceNameLocked()
}

func (h *Hub) workspaceNameLocked() string {
	if h.data.Display != "" {
		return h.data.Display
	}
	return pairing.WorkspaceLabel(h.name)
}

// WorkspaceScope separates browser-local preferences when a new Hub
// reuses the same loopback address. It is never a credential or a pin.
func (h *Hub) WorkspaceScope() string {
	h.Lock()
	defer h.Unlock()
	sum := sha256.Sum256([]byte("workspace-note-v1:" + h.id.ID))
	return hex.EncodeToString(sum[:16])
}

func NewHub(ctx context.Context, dir, name string, serve NodeHandler) (*Hub, error) {
	return newHub(ctx, dir, name, serve, dial)
}

func newHub(ctx context.Context, dir, name string, serve NodeHandler, dialRelay relayDialer) (*Hub, error) {
	s, err := open(dir, "hub")
	if err != nil {
		return nil, err
	}
	h := &Hub{state: s, ctx: ctx, dialRelay: dialRelay, name: name, serve: serve, sessions: map[*stream]Peer{}, slots: make(chan struct{}, 64)}
	h.Lock()
	h.restart()
	h.Unlock()
	return h, nil
}
func (h *Hub) Panel() http.HandlerFunc { return management(h, true) }
func (h *Hub) view() View {
	h.Lock()
	defer h.Unlock()
	h.prune()
	v := View{Role: "hub", Network: h.networkView(), Embedded: h.embedded, Name: h.name,
		ShortID: h.id.ID[:10], Code: h.data.Code, Address: h.data.Address, Status: h.relayStatus()}
	v.Auto, v.DefaultRelay, v.Managed = h.data.Auto, h.defaultAddress, h.data.Managed
	v.Checks = h.hubChecks(v.Status)
	for _, p := range h.data.Peers {
		p.Path = "" // the pairing transport may no longer be in use
		p.Computer = h.computers[p.ID]
		for _, id := range h.sessions {
			if p.ID == id.ID && !id.Workbench {
				p.Online = true
				p.Path = id.Path
			}
		}
		if p.Mobile {
			last := h.lan.lastUse[p.ID]
			for _, path := range pairing.Paths() {
				if time.Since(last.verified[path]) < 55*time.Second {
					p.Verified = append(p.Verified, path)
				}
			}
			p.Online = len(h.lan.requests[p.ID]) > 0 || time.Since(last.seen) < 55*time.Second
			if last.path != "" {
				p.Path = last.path
			}
		}
		v.Peers = append(v.Peers, p)
	}
	for _, q := range h.pending {
		if q.automatic {
			continue // the phone completes this by checking its request over the same direct path
		}
		if !q.Mobile && q.Personal == "" {
			q.Verify = q.Verify[:6]
		} else {
			q.Verify = ""
		}
		v.Requests = append(v.Requests, q)
	}
	return v
}

// New pairing requests and short-lived codes are intentionally not
// persisted. Keep serving the current Hub while someone is confirming one.
func (h *Hub) PrepareUpgrade() error {
	h.Lock()
	defer h.Unlock()
	h.prune()
	if len(h.pending) != 0 || h.validInvite(h.lan.code) {
		return errors.New("设备正在配对，请先完成或取消配对再试")
	}
	h.updating = true
	return nil
}

var errUpdating = errors.New("工作台正在更新，请稍后重试")

func (b *book) addPeer(q Request) error {
	for id, p := range b.Peers {
		if !q.Mobile && !p.Mobile && id != q.ID && p.Name == q.Name {
			return errors.New("已存在同名节点，请先核实并撤销旧授权")
		}
	}
	if q.Personal != "" {
		b.Personal = b.Personal.Paired(q.ID, q.binding.device)
	}
	b.Peers[q.ID] = q.Peer
	return nil
}

func (h *Hub) act(a Action) error {
	if a.Workbench && (a.Op == "approve" || a.Op == "approve-personal" || a.Op == "workbench") {
		if err := h.checkDesktopHost(); err != nil {
			return err
		}
	}
	var verified personalBinding
	if a.Op == "approve-personal" {
		h.Lock()
		q, ok := h.pending[a.ID]
		h.Unlock()
		if !ok || q.Personal == "" || a.Manage || a.Code != "" || !q.binding.valid(h.ctx, h.lookup) {
			return errPersonal
		}
		verified = q.binding
	}
	h.Lock()
	defer h.Unlock()
	if h.updating {
		return errUpdating
	}
	h.prune()
	next := h.data
	next.Peers = maps.Clone(next.Peers)
	switch a.Op {
	case "invite":
		if a.Relay || a.Address == "" && len(privateIPs()) == 0 && h.data.Address != "" {
			return h.relayInvite()
		}
		if err := h.invite(a.Address, !a.Single); err != nil {
			return err
		}
		h.syncDiscovery()
		return nil
	case "display":
		next.Display = pairing.DisplayName(a.Display)
		if next.Display == "" && strings.TrimSpace(a.Display) != "" {
			return errors.New("请使用 48 个字以内的单行名称")
		}
		if err := h.save(next); err != nil {
			return err
		}
		h.syncDiscovery()
		return nil
	case "show-nearby", "hide-nearby":
		next.Hidden = a.Op == "hide-nearby"
		if err := h.save(next); err != nil {
			return err
		}
		h.syncDiscovery()
		return nil
	case "paths":
		if len(h.data.Peers) == 0 && h.lan.code == "" {
			return errors.New("请先生成配对码")
		}
		if h.lan.code != "" {
			return errors.New("请先完成或取消当前配对")
		}
		return h.listen(a.Address, !a.Single)
	case "check":
		h.checkSoon()
		return nil
	case "cancel-invite":
		h.endInvite()
		return nil
	case "relay":
		if a.UseDefault {
			if h.defaultAddress == "" || a.Address != h.defaultAddress || a.Secret != "" {
				return errors.New("默认中继不可用或地址已变化，请刷新后重试")
			}
		} else if a.Address != "" {
			if _, err := pairing.Endpoint(a.Address); err != nil {
				return err
			}
			if !strings.HasPrefix(a.Address, "http://") && !(pairing.Routes{Relay: a.Address}).Valid() {
				return errors.New("请填写有效的中继 HTTPS 根地址")
			}
			if a.Secret == "" {
				return errors.New("请输入中继注册密钥")
			}
		}
		if a.Address != "" && h.lan.app != nil {
			if a.EnablePaths {
				next.Auto, next.Private = true, true
			}
			if err := h.ensureKey(); err != nil {
				return err
			}
			next.LANKey = h.data.LANKey
		}
		if !a.EnablePaths && !h.hasLANPeer() && (h.lan.code == "" || h.relayOnly()) {
			// A cancelled direct invitation is not permission to open a
			// private listener the next time a relay-only device arrives.
			next.Auto, next.Private = false, false
		}
		next.Address, next.Secret, next.Managed = a.Address, a.Secret, a.UseDefault
	case "rotate":
		next.Code = pairing.Code()
	case "deny":
		delete(h.pending, a.ID)
		return nil
	case "approve", "approve-personal":
		q, ok := h.pending[a.ID]
		if !ok {
			return errors.New("请求已过期")
		}
		if q.Limited && !time.Now().Before(h.lan.until) {
			delete(h.pending, a.ID)
			return errors.New("配对码已过期，请重新生成")
		}
		if q.Personal != "" || a.Op == "approve-personal" {
			if a.Op != "approve-personal" || q.Personal == "" || q.automatic || verified != q.binding ||
				!h.personalVisible(verified) || next.Peers[q.ID].ID != "" {
				return errPersonal
			}
		} else {
			expected := q.Verify
			if !q.Mobile {
				expected = q.Verify[6:]
			}
			if a.Code != expected {
				delete(h.pending, a.ID)
				return errors.New("核对数字不一致，已拒绝")
			}
		}
		if !q.LAN && !h.hasLANPeer() && !next.Private && (h.lan.code == "" || h.relayOnly()) {
			next.Auto = false
		}
		q.Manage = q.Mobile && a.Manage
		if a.Workbench && (q.Mobile || !q.WorkbenchCapable || h.desktop == nil) {
			return errors.New("请先更新两台电脑的小刺，再允许访问工作台")
		}
		q.Workbench = a.Workbench
		if err := next.addPeer(q); err != nil {
			return err
		}
	case "workbench":
		p, ok := next.Peers[a.ID]
		if !ok || p.Mobile || h.desktop == nil {
			return errors.New("未找到可授权的电脑")
		}
		p.Workbench = a.Workbench
		next.Peers[a.ID] = p
	case "manage":
		p, ok := next.Peers[a.ID]
		if !ok || !p.Mobile {
			return errors.New("未找到此手机的配对记录")
		}
		p.Manage = a.Manage
		next.Peers[a.ID] = p
	case "revoke":
		if _, ok := next.Peers[a.ID]; !ok {
			return errors.New("未找到此设备的配对记录")
		}
		next.Personal = next.Personal.Revoke(a.ID)
		delete(next.Peers, a.ID)
		if len(next.Peers) == 0 && (h.lan.code == "" || h.relayOnly()) {
			next.Auto, next.Private = false, false
		}
	default:
		return errors.New("无效操作")
	}
	changed := (a.Op == "approve" || a.Op == "approve-personal") && !h.pending[a.ID].Mobile ||
		a.Op == "revoke" && !h.data.Peers[a.ID].Mobile
	if err := h.save(next); err != nil {
		return err
	}
	if changed && h.computersChanged != nil {
		h.computersChanged()
	}
	switch a.Op {
	case "relay", "rotate":
		if h.relayOnly() {
			h.endInvite()
		}
		if a.Op == "relay" {
			if h.lan.standby && !next.Auto {
				h.closeNetwork()
			}
			for c := range h.lan.relayed {
				delete(h.lan.relayed, c)
				c.Close()
			}
			h.lan.checks = nil
			h.updateQR()
			for c, p := range h.sessions {
				if p.Relay {
					c.Close()
				}
			}
		}
		clear(h.pending)
		h.restart()
		h.checkSoon()
	case "approve", "approve-personal":
		if a.Op == "approve-personal" {
			h.lan.standby = false
		}
		if h.pending[a.ID].Limited {
			h.endInvite()
		}
		h.closeDesktopLocked(h.pending[a.ID].ID)
		delete(h.computers, h.pending[a.ID].ID)
		delete(h.pending, a.ID)
		h.checkSoon()
	case "workbench":
		if !a.Workbench {
			h.closeDesktopLocked(a.ID)
		}
	case "manage":
		h.disconnectPhone(a.ID)
	case "revoke":
		h.disconnectPhone(a.ID)
		delete(h.computers, a.ID)
		delete(h.lan.lastUse, a.ID)
		if !h.hasLANPeer() && (h.lan.code == "" || h.relayOnly()) {
			h.closeNetwork()
		}
		for k, q := range h.pending {
			if q.ID == a.ID || q.automatic && !next.Personal.Allows(q.ID, q.binding.device) {
				delete(h.pending, k)
			}
		}
		for c, id := range h.sessions {
			if id.ID == a.ID {
				c.Close()
			}
		}
	}
	return nil
}
func (h *Hub) restart() {
	if h.reset != nil {
		h.reset()
	}
	ctx, cancel := context.WithCancel(h.ctx)
	h.reset = cancel
	h.ready = map[string]bool{}
	h.problems = map[string]string{}
	if h.data.Address == "" {
		return
	}
	h.waitFor(ctx, h.id.ID, "", false)
	if !h.data.Managed {
		h.waitFor(ctx, h.data.Code, "", false)
	}
	if h.lan.app != nil && h.lan.pin != "" {
		h.waitFor(ctx, h.lan.pin, "", true)
		if !h.data.Managed {
			h.waitFor(ctx, pairing.PhoneRoute(h.data.Code), "", true)
		}
	}
}

type relayRoute struct {
	addr, secret, key, alias string
	phone, managed           bool
}

func (h *Hub) waitFor(ctx context.Context, key, alias string, phone bool) {
	route := relayRoute{addr: h.data.Address, secret: h.data.Secret, key: key, alias: alias, phone: phone, managed: h.data.Managed}
	if route.managed {
		route.secret = ""
	} else if alias == "" && (phone && key == h.lan.pin || !phone && key == h.id.ID) {
		// Reserve connections on each permanent route, never invitation codes.
		ctx = context.WithValue(ctx, relayPoolKey{}, true)
	}
	go h.wait(ctx, route, false)
}

func (h *Hub) startSpares(ctx context.Context, route relayRoute) context.CancelFunc {
	group, cancel := context.WithCancel(ctx)
	for i := 1; i < relayPoolSize; i++ {
		go h.wait(group, route, true)
	}
	return cancel
}

func (h *Hub) register(c *websocket.Conn, key, alias string) error {
	deadline := time.Now().Add(8 * time.Second)
	c.SetReadDeadline(deadline)
	c.SetWriteDeadline(deadline)
	typ, b, err := c.ReadMessage()
	if err != nil || typ != websocket.TextMessage || !strings.HasPrefix(string(b), challengePrefix) {
		return errors.New("此服务不支持默认中继登记，请核对版本或选择自建中继")
	}
	h.Lock()
	phoneKey := h.lan.key
	h.Unlock()
	proof, err := h.id.Register(strings.TrimPrefix(string(b), challengePrefix), key, alias, phoneKey)
	if err != nil || c.WriteJSON(proof) != nil {
		return errors.New("默认中继登记失败，请重试")
	}
	return nil
}

func (h *Hub) wait(ctx context.Context, route relayRoute, spare bool) {
	key := route.key
	// Only the main waiter reports route health. Losing a spare must not
	// invalidate an otherwise successful end-to-end check.
	var stopSpares context.CancelFunc
	defer func() {
		if stopSpares != nil {
			stopSpares()
		}
	}()
	first := true
	delay := time.Second
	for ctx.Err() == nil {
		c, err := h.dialRelay(ctx, route.addr, "/link/wait", key, route.secret)
		if err == nil {
			pooled := c.Subprotocol() == relayPoolProtocol && ctx.Value(relayPoolKey{}) == true
			if !pooled && spare {
				c.Close()
				return
			}
			if !pooled && stopSpares != nil {
				stopSpares()
				stopSpares = nil
			}
			stop := context.AfterFunc(ctx, func() { c.Close() })
			if route.managed {
				err = h.register(c, key, route.alias)
			}
			c.SetReadDeadline(time.Now().Add(50 * time.Second))
			ping := c.PingHandler()
			c.SetPingHandler(func(s string) error {
				c.SetReadDeadline(time.Now().Add(50 * time.Second))
				return ping(s)
			})
			var b []byte
			e := err
			if e == nil {
				_, b, e = c.ReadMessage()
			}
			if e == nil && string(b) == "conflict" {
				err = errors.New("匹配码冲突，请换一个码")
			}
			if e == nil && string(b) == "ready" {
				delay = time.Second
				if pooled && !spare && stopSpares == nil {
					stopSpares = h.startSpares(ctx, route)
				}
				h.Lock()
				if !spare && ctx.Err() == nil {
					h.ready[key] = true
					if route.phone && key == h.lan.pin && (first || h.problems[key] != "") {
						h.checkSoon()
					}
					first = false
					delete(h.problems, key)
				}
				h.Unlock()
				_, b, e = c.ReadMessage()
				if stop() && e == nil && string(b) == "start" {
					// Rotating the discovery code does not disconnect paired nodes.
					c.SetPingHandler(nil)
					if route.phone {
						go h.acceptPhone(c, route.addr)
					} else {
						go h.accept(c, route.addr)
					}
					continue
				}
			}
			stop()
			c.Close()
		}
		h.Lock()
		if !spare && ctx.Err() == nil {
			if key == h.lan.pin {
				// A previous probe does not prove that a new tunnel works.
				for i := range h.lan.checks {
					if h.lan.checks[i].Kind == pairing.Relay {
						h.lan.checks[i].CheckedAt = 0
					}
				}
			}
			h.ready[key] = false
			h.problems[key] = "中继连接已断开，正在重试"
			if err != nil {
				h.problems[key] = err.Error()
			}
		}
		h.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay + rand.N(delay/4)):
			if route.managed || spare {
				delay = min(delay*2, 15*time.Second)
			}
		}
	}
}

// Direct handles only the encrypted pairing protocol. No general API is
// reachable on this transport.
func (h *Hub) Direct(w http.ResponseWriter, r *http.Request) {
	c, err := upgrade.Upgrade(w, r, nil)
	if err == nil {
		h.accept(c, "")
	}
}

type hello struct {
	Secondary             bool   `json:",omitempty"`
	HostUnknown           bool   `json:",omitempty"`
	Computer              string `json:",omitempty"`
	Op, Code, Name, Error string
	WorkbenchCapable      bool            `json:",omitempty"`
	WorkbenchStatus       bool            `json:",omitempty"` // live status over an authorized workbench connection
	Workbench             bool            `json:",omitempty"`
	Automatic             bool            `json:",omitempty"` // personal response only, ignored by older nodes
	Routes                *pairing.Routes `json:",omitempty"`
}

func send(w io.Writer, v hello) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > 2048 {
		return errors.New("message too long")
	}
	if err = binary.Write(w, binary.BigEndian, uint16(len(b))); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
func receive(r io.Reader) (hello, error) {
	var v hello
	var n uint16
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return v, err
	}
	if n > 2048 {
		return v, errors.New("message too long")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return v, err
	}
	err := json.Unmarshal(b, &v)
	return v, err
}
func (h *Hub) authorize(c *stream, ch *pairing.Channel, v hello, addr string) error {
	h.Lock()
	defer h.Unlock()
	path := nodePath(addr)
	if path == pairing.Relay && addr != h.data.Address {
		return errors.New("中继已停用")
	}
	if v.Op == "nearby" {
		return errors.New("请更新电脑工作台并输入目标电脑显示的 12 位配对码")
	}
	if v.Op == "pair" {
		if h.updating {
			return errUpdating
		}
		h.prune()
		if time.Since(h.last) < time.Second || len(h.pending) >= 10 {
			return errors.New("请求频繁，请稍后重试")
		}
		h.last = time.Now()
		lan := addr == lanTransport || addr == tailTransport
		if v.Name == h.localName && h.localName != "" {
			return errors.New("节点与本机同名，请在另一台电脑设置不同的节点名")
		}
		limited := h.validInvite(v.Code) && (lan && !h.relayOnly() || path == pairing.Relay && h.relayOnly())
		legacy := !lan && (path != pairing.Relay || !h.data.Managed) && v.Code == h.data.Code
		if (!limited && !legacy) || v.Name == "" || len(v.Name) > 100 || strings.TrimSpace(v.Name) != v.Name {
			return errors.New("匹配码或节点名无效")
		}
		q := h.request(Peer{ID: ch.Peer, Name: v.Name, Relay: path == pairing.Relay, LAN: lan, Path: path,
			WorkbenchCapable: v.WorkbenchCapable && h.desktop != nil}, ch.Verify)
		if limited {
			h.limitRequest(q)
		}
		return nil
	}
	p, ok := h.data.Peers[ch.Peer]
	if !ok || p.Mobile || p.Name != v.Name {
		return pairing.ErrRevoked
	}
	// Preserve the label while a paired laptop sleeps. The next successful
	// task connection or network probe refreshes it, including a newly hidden
	// computer. Browser requests cannot supply or replace the label.
	if v.Op == "link" || v.Op == "probe" {
		label := pairing.DisplayName(v.Computer)
		previous := h.computers[ch.Peer]
		if label != "" {
			if h.computers == nil {
				h.computers = make(map[string]string)
			}
			h.computers[ch.Peer] = label
		} else {
			delete(h.computers, ch.Peer)
		}
		if previous != label && h.computersChanged != nil {
			h.computersChanged()
		}
	}
	if v.Op == "link" || v.Op == "workbench" {
		desktop := v.Op == "workbench"
		if desktop && (!p.Workbench || h.desktop == nil) {
			return errWorkbenchAccess
		}
		h.sessions[c] = Peer{ID: ch.Peer, Relay: path == pairing.Relay, LAN: addr == lanTransport || addr == tailTransport,
			Path: path, Workbench: desktop}
		return nil
	}
	if v.Op == "probe" {
		return nil
	}
	return errors.New("无效请求")
}
func (h *Hub) accept(ws *websocket.Conn, addr string) {
	defer ws.Close()
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		return
	}
	c := wrap(ws)
	stop := context.AfterFunc(h.ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(12 * time.Second))
	ch, err := h.id.Connect(h.ctx, c, true, "")
	if err != nil {
		return
	}
	v, err := receive(ch)
	if err != nil {
		return
	}
	reply := hello{Name: h.name}
	if v.Op == "personal" {
		reply.Automatic, err = h.personalNode(c, ch.Peer, v, addr)
	} else {
		err = h.authorize(c, ch, v, addr)
	}
	if err != nil {
		send(ch, hello{Error: err.Error()})
		return
	}
	defer func() { h.Lock(); delete(h.sessions, c); h.Unlock() }()
	if v.Op == "probe" || v.Op == "link" {
		h.Lock()
		routes := h.routes()
		if v.WorkbenchCapable && h.desktop != nil {
			h.describeDesktopLocked(ch.Peer, &reply)
		}
		h.Unlock()
		reply.Routes = &routes
		// Only a pinned desktop can learn whether this is a secondary.
		// Never return the upstream identity, address, or credentials.
		if v.Op == "probe" && reply.WorkbenchCapable {
			err := h.checkDesktopHost()
			reply.Secondary = errors.Is(err, errSecondary)
			reply.HostUnknown = err != nil && !reply.Secondary
		}
	}
	if send(ch, reply) != nil {
		return
	}
	if v.Op == "workbench" {
		h.serveDesktop(c, ch)
		return
	}
	if v.Op != "link" {
		return
	}
	c.SetDeadline(time.Time{})
	// Serve only one authenticated upgrade. The outer socket is owned here
	// until ServeNode returns, including after HTTP hijack.
	done := make(chan struct{})
	srv := http.Server{ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 8192, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		if r.Method == "GET" && r.URL.Path == "/api/node" {
			h.serve(v.Name, w, r)
		}
	})}
	srv.SetKeepAlivesEnabled(false)
	srv.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateClosed {
			select {
			case <-done:
			default:
				close(done)
			}
		}
	}
	// net/http interrupts a background read during Hijack by expiring the
	// connection deadline. Isolate that timeout from the outer WebSocket,
	// whose reader cannot be reused after a timeout.
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() { io.Copy(b, ch); b.Close() }()
	go func() { io.Copy(ch, b); c.Close() }()
	srv.Serve(&onceListener{Conn: a})
	<-done
}

type onceListener struct {
	net.Conn
	used bool
}

func (l *onceListener) Accept() (net.Conn, error) {
	if l.used {
		return nil, net.ErrClosed
	}
	l.used = true
	return l.Conn, nil
}
func (l *onceListener) Close() error   { return nil }
func (l *onceListener) Addr() net.Addr { return l.LocalAddr() }
