package pairlink

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/yintamaa/life-agent/pkg/pairing"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

var errWorkbenchAccess = errors.New("这台电脑还没有访问工作台的权限")

var (
	errNoDesktopAccess  = errors.New("选中的电脑还未允许访问工作台。请在那台电脑的已配对设备中允许访问工作台，再回来加入。只想接任务可在高级与详情中选择只接任务。")
	errNoDesktopSupport = errors.New("选中的电脑还不支持共享工作台。请先在那台电脑上更新小刺。")
	errSecondary        = errors.New("这台电脑已经加入其他工作台。请让新电脑直接加入保存会话的电脑。")
	errTargetSecondary  = errors.New("选中的电脑已经加入其他工作台。请直接选择保存会话的电脑。")
	errDesktopHost      = errors.New("其他电脑已获准访问本机工作台。请让新电脑加入这里。如需更换主电脑，请先在已配对设备关闭其他电脑的工作台访问。")
	errHostUnknown      = errors.New("暂时无法核对工作台，请稍后重试。")
)

// Never hold the Hub mutex across the local process boundary.
func (h *Hub) checkDesktopHost() error {
	h.Lock()
	check := h.usesShared
	h.Unlock()
	if check == nil {
		return nil
	}
	secondary, err := check(h.ctx)
	if err != nil {
		return errHostUnknown
	}
	if secondary {
		return errSecondary
	}
	return nil
}

// HostsDesktops includes sleeping personal computers. A shared computer
// remains their workspace until the owner changes its grant.
func (h *Hub) HostsDesktops() bool {
	h.Lock()
	defer h.Unlock()
	for _, p := range h.data.Peers {
		if p.Workbench && !p.Mobile {
			return true
		}
	}
	return false
}

// WatchComputers returns only registered execution names. The client must
// never learn phone names, pairing IDs, routes or grants from this list.
// The invalidation callback runs under the Hub lock and must not block.
func (h *Hub) WatchComputers(changed func()) func() []string {
	h.Lock()
	h.computersChanged = changed
	h.Unlock()
	return func() []string {
		h.Lock()
		defer h.Unlock()
		names := make([]string, 0, len(h.data.Peers))
		for _, peer := range h.data.Peers {
			if !peer.Mobile && peer.Name != "" && peer.Name != h.localName {
				names = append(names, peer.Name)
			}
		}
		return names
	}
}

// ComputerLabel looks up an existing registration, including this Hub's
// reserved local executor while offline. Labels never select an executor.
func (h *Hub) ComputerLabel(name string) (label string, host bool) {
	h.Lock()
	defer h.Unlock()
	if name != "" && name == h.localName {
		return pairing.ComputerLabel(name, h.data.Display, h.name), true
	}
	for id, label := range h.computers {
		if peer, paired := h.data.Peers[id]; paired && !peer.Mobile && peer.Name == name {
			return label, false
		}
	}
	return "", false
}

// Read the host's current public label only for an authenticated task link
// or network check. The independent local Hub remains the sole writer.
func (n *Node) publicComputer() string {
	if n.labelFile == "" {
		return ""
	}
	f, err := os.Open(n.labelFile)
	if err != nil {
		return ""
	}
	defer f.Close()
	var v struct {
		Display string
		Hidden  bool
	}
	if json.NewDecoder(io.LimitReader(f, 4<<20)).Decode(&v) != nil || v.Hidden {
		return ""
	}
	name, _ := os.Hostname()
	return pairing.ComputerLabel(n.name, v.Display, name)
}

// Joining another primary must not strand a paired computer, even when
// that computer is asleep. Read only grants, never copy them across Hubs.
func (n *Node) checkDesktopDependents() error {
	if n.labelFile == "" {
		return nil
	}
	f, err := os.Open(n.labelFile)
	if err != nil {
		return errHostUnknown
	}
	defer f.Close()
	var status struct {
		Peers map[string]struct{ Workbench, Mobile bool }
	}
	if json.NewDecoder(io.LimitReader(f, 4<<20)).Decode(&status) != nil || status.Peers == nil {
		return errHostUnknown
	}
	for _, p := range status.Peers {
		if !p.Mobile && p.Workbench {
			return errDesktopHost
		}
	}
	return nil
}

// ConfigureDesktop mounts an authenticated API handler on the existing
// mutually pinned link. This never creates an HTTP listener or a new token.
func (h *Hub) ConfigureDesktop(handler http.Handler, usesShared func(context.Context) (bool, error)) {
	h.Lock()
	defer h.Unlock()
	h.desktop, h.usesShared = handler, usesShared
}

func (h *Hub) closeDesktopLocked(id string) {
	for c, peer := range h.sessions {
		if peer.ID == id && peer.Workbench {
			delete(h.sessions, c)
			c.Close()
		}
	}
}

// Private to the paired workbench transport. It is not a browser API.
const desktopStatusPath = "/desktop-status"

func (h *Hub) describeDesktopLocked(id string, reply *hello) {
	reply.WorkbenchCapable = true
	reply.Workbench = h.data.Peers[id].Workbench
	reply.WorkbenchStatus = reply.Workbench
	reply.Name = h.workspaceNameLocked()
	if !h.data.Hidden {
		reply.Computer = h.data.Display
	}
}

// Keep a small idle pool across pauses when another handshake can take
// several seconds. Retire the client socket before the server's idle limit.
const desktopIdleTimeout = 2 * time.Minute

// Isolate net/http's short read deadlines from the underlying WebSocket.
// The stream lives only as long as the original grant. Recheck on every
// request, including reused connections; revoke also closes long-lived SSE.
func (h *Hub) serveDesktop(c *stream, ch *pairing.Channel) {
	c.SetDeadline(time.Time{})
	srv := phoneServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Lock()
		peer := h.data.Peers[ch.Peer]
		handler := h.desktop
		allowed := h.sessions[c].Workbench && peer.Workbench && !peer.Mobile && handler != nil
		var status hello
		if allowed && r.Method == http.MethodGet && r.RequestURI == desktopStatusPath && r.Header.Get("Upgrade") == "" {
			h.describeDesktopLocked(ch.Peer, &status)
		}
		h.Unlock()
		if !allowed {
			workbench.WriteError(w, http.StatusForbidden, errWorkbenchAccess.Error())
			return
		}
		if status.WorkbenchStatus {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(status)
			return
		}
		if !workbench.AllowedAPI(r.URL) || r.Header.Get("Upgrade") != "" || r.URL.IsAbs() {
			http.NotFound(w, r)
			return
		}
		// Stable per-client event-stream budget; never accept a browser ID.
		r.RemoteAddr = "paired-desktop-" + workbench.Remote(ch.Peer, "", false).Scope
		r.Host = "workbench"
		r.Header.Del("User-Agent")
		handler.ServeHTTP(w, r.WithContext(workbench.WithComputer(r.Context(), peer.Name)))
	}))
	srv.IdleTimeout = desktopIdleTimeout + 15*time.Second
	serveHTTPStream(h.ctx, srv, ch, nil)
}

// A client and its connection pool belong to exactly one running target.
// Stopping it cancels in-flight reads and streams, even if a different
// workspace is selected from a second tab in the same browser.
type desktopClient struct {
	ctx       context.Context
	paths     *nodePaths
	proxy     http.Handler
	transport http.RoundTripper
}

func newDesktopClient(ctx context.Context, paths *nodePaths) *desktopClient {
	d := &desktopClient{ctx: ctx, paths: paths}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			ch, _, err := d.open(ctx, "workbench")
			if err != nil {
				return nil, err
			}
			return ch, nil
		},
		MaxIdleConnsPerHost: 4, MaxConnsPerHost: 14, IdleConnTimeout: desktopIdleTimeout,
		ResponseHeaderTimeout: 130 * time.Second, // remote video downloads may take up to two minutes
	}
	context.AfterFunc(ctx, tr.CloseIdleConnections)
	d.transport = tr
	d.proxy = workbench.Proxy(tr, desktopError)
	return d
}

// Select an already checked path first. Try another route only before
// sending the request. Never replay a send after an ambiguous response.
func (d *desktopClient) open(parent context.Context, op string) (*pairing.Channel, hello, error) {
	m := d.paths
	m.mu.Lock()
	p := m.target
	routes := nodeRoutes(p)
	active := m.active
	order, err := routes.DialOrder(active, m.checks)
	m.mu.Unlock()
	if err != nil {
		return nil, hello{}, err
	}
	// A hotspot can put both Tailscale and the public relay several seconds
	// away. A second verified path must not shorten the first path's budget.
	total := 5 * time.Second
	slow := false
	if len(order) > 0 && order[0].State == "online" {
		observed := time.Duration(order[0].LatencyMS) * time.Millisecond
		slow = observed+observed/2 > total-time.Second
	}
	// A cold probe can time out even while the paired task stream works.
	// With no verified alternative, allow the last cross-network route its
	// full handshake. Never change a check or infer access from that stream.
	retryActive := len(order) > 0 && order[0].State == "offline" && order[0].Kind == active &&
		(active == pairing.Relay || active == pairing.Tailscale)
	if slow || retryActive {
		total = 7 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, total)
	defer cancel()
	stop := context.AfterFunc(d.ctx, cancel)
	defer stop()
	var last error
	if slow && len(order) > 1 && order[1].State == "online" {
		ch, reply, err := d.openSlowPair(ctx, p, routes, order[:2], op)
		if err == nil || routeDenied(err) {
			return ch, reply, err
		}
		last = err
		order = order[2:]
	}
	for i, path := range order {
		if err := d.ctx.Err(); err != nil {
			return nil, hello{}, err
		}
		if err := ctx.Err(); err != nil {
			return nil, hello{}, err
		}
		// A slow but healthy private link should not lose two thirds of
		// its budget to offline backups. Still reserve time for a switch.
		dial := ctx
		var finish context.CancelFunc
		if i+1 < len(order) {
			budget := 1700 * time.Millisecond
			if path.State == "online" || retryActive && path.Kind == active {
				// Allow for normal variation around the last successful
				// handshake, while keeping one second for a backup.
				if order[i+1].State == "online" {
					observed := time.Duration(path.LatencyMS) * time.Millisecond
					budget = min(4*time.Second, max(budget, observed+observed/2))
				} else {
					budget = total - time.Second
				}
			}
			dial, finish = context.WithTimeout(ctx, budget)
		}
		ch, reply, err := m.n.connect(dial, via(p, path.Kind, routes.Address(path.Kind)), op, "")
		if finish != nil {
			finish()
		}
		if err == nil {
			if d.ctx.Err() != nil {
				ch.Close()
				return nil, hello{}, d.ctx.Err()
			}
			return ch, reply, nil
		}
		last = err
		if ctx.Err() != nil || routeDenied(err) {
			break
		}
	}
	if last == nil {
		last = errors.New("工作台没有可用线路")
	}
	return nil, hello{}, last
}

// Only the authenticated handshake overlaps. The HTTP transport receives one
// channel and sends the request once. Cancel or close the unused connection.
func (d *desktopClient) openSlowPair(parent context.Context, p Peer, routes pairing.Routes, paths []pairing.Check, op string) (*pairing.Channel, hello, error) {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	type result struct {
		ch    *pairing.Channel
		reply hello
		err   error
	}
	done := make(chan result)
	for _, path := range paths {
		go func() {
			ch, reply, err := d.paths.n.connect(ctx, via(p, path.Kind, routes.Address(path.Kind)), op, "")
			select {
			case done <- result{ch, reply, err}:
			case <-ctx.Done():
				if ch != nil {
					ch.Close()
				}
			}
		}()
	}
	var last error
	for range paths {
		select {
		case <-ctx.Done():
			return nil, hello{}, ctx.Err()
		case r := <-done:
			if r.err == nil {
				if err := d.ctx.Err(); err != nil {
					r.ch.Close()
					return nil, hello{}, err
				}
				if err := ctx.Err(); err != nil {
					r.ch.Close()
					return nil, hello{}, err
				}
				return r.ch, r.reply, nil
			}
			if routeDenied(r.err) {
				return nil, hello{}, r.err
			}
			last = r.err
		}
	}
	return nil, hello{}, last
}

func desktopError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, pairing.ErrRevoked):
		workbench.WriteError(w, http.StatusForbidden, "这台电脑的配对已失效，请重新连接工作台。")
	case errors.Is(err, errWorkbenchAccess):
		workbench.WriteError(w, http.StatusForbidden, errWorkbenchAccess.Error())
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		workbench.WriteError(w, http.StatusServiceUnavailable, "暂时连不上工作台，请检查电脑和网络后重试。")
	default:
		workbench.WriteUnconfirmed(w, http.StatusBadGateway, "未收到工作台回执，请先核对原会话，避免重复提交。")
	}
}

type desktopIdentity struct {
	name    string
	revoked bool
}

// Only a successful, pinned probe may supply a name. Losing connectivity
// keeps it; explicit hiding, forgetting and revocation clear it.
func (n *Node) rememberDesktopName(id, raw string) string {
	name := pairing.DisplayName(raw)
	if name == "" {
		n.desktopNames.Delete(id)
	} else {
		n.desktopNames.Store(id, desktopIdentity{name: name})
	}
	return name
}

func (n *Node) desktopIdentity(id string) desktopIdentity {
	value, _ := n.desktopNames.Load(id)
	s, _ := value.(desktopIdentity)
	return s
}

func (n *Node) desktopName(id string) string { return n.desktopIdentity(id).name }

func (n *Node) desktopSelection() (workbench.Destination, *desktopClient) {
	n.Lock()
	defer n.Unlock()
	peer, ok := n.data.Peers[n.data.Active]
	if !ok || n.local == nil {
		return workbench.Destination{State: workbench.Local}, nil
	}
	v := workbench.Remote(peer.ID, pairing.WorkspaceLabel(peer.Name), n.data.TasksOnly)
	v.ComputerName = n.name
	identity := n.desktopIdentity(peer.ID)
	if identity.revoked {
		v.State = workbench.Revoked
	}
	v.SharedName = identity.name
	if v.SharedName != "" {
		v.Name = v.SharedName
	}
	if n.running == nil {
		return v, nil
	}
	return v, n.running.desktop
}

// Check the same live transport the workspace will use, not a cached
// connection flag. A successful check also leaves a connection ready for
// the next project read. Older peers and task-only links keep their probe.
func (d *desktopClient) status(ctx context.Context, shared bool) (hello, error) {
	if shared {
		reply, err := d.readStatus(ctx)
		if !errors.Is(err, errNoDesktopSupport) {
			return reply, err
		}
	}
	ch, reply, err := d.open(ctx, "probe")
	if ch != nil {
		ch.Close()
	}
	return reply, err
}

func (d *desktopClient) readStatus(parent context.Context) (hello, error) {
	ctx, cancel := context.WithTimeout(parent, 7500*time.Millisecond)
	defer cancel()
	stop := context.AfterFunc(d.ctx, cancel)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://desktop"+desktopStatusPath, nil)
	if err != nil {
		return hello{}, err
	}
	res, err := d.transport.RoundTrip(req)
	if err != nil {
		return hello{}, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound:
		return hello{}, errNoDesktopSupport // Hub rolled back since the last route check
	case http.StatusForbidden:
		return hello{}, errWorkbenchAccess
	case http.StatusOK:
		var reply hello
		data, err := io.ReadAll(io.LimitReader(res.Body, 2049))
		if err == nil && len(data) <= 2048 && json.Unmarshal(data, &reply) == nil &&
			reply.WorkbenchStatus && reply.WorkbenchCapable && reply.Workbench && reply.Error == "" {
			return reply, nil
		}
	}
	return hello{}, errHostUnknown
}

func (d *desktopClient) check(ctx context.Context, v *workbench.Destination) {
	d.paths.mu.Lock()
	peer := d.paths.target
	d.paths.mu.Unlock()
	if v.State != workbench.Revoked {
		v.State = workbench.Offline
	}
	if d.ctx.Err() != nil || ctx.Err() != nil {
		return
	}
	reply, err := d.status(ctx, peer.desktopStatus && !v.TasksOnly && v.State != workbench.Revoked)
	if d.ctx.Err() != nil || ctx.Err() != nil {
		return
	}
	if err != nil {
		if errors.Is(err, pairing.ErrRevoked) {
			d.paths.n.desktopNames.Store(peer.ID, desktopIdentity{revoked: true})
			v.SharedName, v.Name = "", pairing.WorkspaceLabel(peer.Name)
			v.State = workbench.Revoked
		} else if errors.Is(err, errWorkbenchAccess) {
			v.State = workbench.NeedsAccess
		}
		return
	}
	v.SharedName = d.paths.n.rememberDesktopName(peer.ID, reply.Computer)
	v.Name = pairing.WorkspaceLabel(peer.Name)
	switch {
	case !reply.WorkbenchCapable:
		v.State = workbench.Unsupported
	case !reply.Workbench:
		v.State = workbench.NeedsAccess
	default:
		v.State = workbench.Ready
	}
	if reply.WorkbenchCapable && pairing.DisplayName(reply.Name) != "" {
		v.Name = pairing.DisplayName(reply.Name)
	}
}

// Desktop is mounted only on the private panel socket. The browser can
// select a pinned peer via the pairing UI but cannot supply its address.
func (n *Node) Desktop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	v, client := n.desktopSelection()
	if r.Method == http.MethodGet && (r.URL.Path == "/desktop-target" || r.URL.Path == "/desktop-status") {
		if client != nil && r.URL.Path == "/desktop-status" {
			client.check(r.Context(), &v)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
		return
	}
	scope, endpoint, ok := workbench.Parse(r.URL)
	if !ok || scope != v.Scope || client == nil {
		workbench.WriteError(w, http.StatusConflict, "本机已切换工作台，请重新打开。原页面的操作未提交。")
		return
	}
	upstream, err := url.ParseRequestURI(endpoint)
	if err == nil {
		upstream.RawQuery = r.URL.RawQuery
	}
	if err != nil || !workbench.AllowedAPI(upstream) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(client.ctx, cancel)
	defer stop()
	next := r.WithContext(ctx)
	next.URL = upstream
	if upstream.Path == "/api/nodes/projects" && upstream.Query().Get("local_browse") == "1" {
		n.browseHere(w, next, client, v)
		return
	}
	client.proxy.ServeHTTP(w, next)
}

// Only a read on this desktop can stay local. Registration still goes
// through the Hub so all clients see the same confirmed inventory.
func (n *Node) browseHere(w http.ResponseWriter, r *http.Request, client *desktopClient, v workbench.Destination) {
	if r.Method != http.MethodPost || r.Header.Get("X-Lifeagent-Admin") != "1" || v.State == workbench.Revoked || v.TasksOnly {
		workbench.WriteError(w, 403, "请从本机工作台操作。")
		return
	}
	var q struct {
		Node, Action, Path, After string
		Disk                      bool
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || q.Node != n.name || q.Action != "browse" {
		workbench.WriteError(w, 400, "工作区请求无效")
		return
	}
	n.Lock()
	rt := n.running
	n.Unlock()
	if rt == nil || rt.desktop != client || rt.Client == nil || client.ctx.Err() != nil {
		workbench.WriteError(w, 409, "本机已切换工作台，请重新打开。原页面的操作未提交。")
		return
	}
	page, err := rt.Client.BrowsePairedProjects(r.Context(), q.Path, q.After, q.Disk)
	if err != nil {
		workbench.WriteError(w, 409, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(page)
}
