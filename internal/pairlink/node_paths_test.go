package pairlink

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/internal/triage"
	"github.com/yintamaa/life-agent/internal/work"
	"github.com/yintamaa/life-agent/pkg/pairing"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

type advertisedListener struct {
	net.Listener
	address *net.TCPAddr
}

func (l advertisedListener) Addr() net.Addr { return l.address }

// Change the address a paired Hub advertises while keeping the entire
// handshake, grant and desktop request on the fixture's loopback listener.
func setFixtureTailAddress(f *personalFixture, ip string) string {
	f.h.Lock()
	defer f.h.Unlock()
	addr := &net.TCPAddr{IP: net.ParseIP(ip), Port: 32160}
	f.h.lan.links[pairing.Tailscale] = advertisedListener{f.h.lan.listener, addr}
	return "https://" + addr.String()
}

func desktopPaths(t *testing.T) (*personalFixture, *nodePaths) {
	t.Helper()
	home, err := NewHub(t.Context(), t.TempDir(), "laptop", nil)
	must(t, err)
	f := personalClientFixture(t, home)
	setFixtureTailAddress(f, f.from.IP.String())
	f.h.ConfigureDesktop(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/nodes" || r.Method != http.MethodGet {
			t.Error("unexpected desktop request")
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	a := f.action()
	a.Workbench = true
	must(t, f.n.act(a))
	peer := f.n.selected(f.h.id.ID)
	if peer.Address != f.row.Address || nodeRoutes(peer).Tailscale != peer.Address {
		t.Fatal("missing original route")
	}
	return f, newNodePaths(f.n, peer)
}

func readDesktop(t *testing.T, m *nodePaths) {
	t.Helper()
	client := newDesktopClient(t.Context(), m)
	v := workbench.Remote(m.target.ID, "test", false)
	client.check(t.Context(), &v)
	if v.State != workbench.Ready {
		t.Fatalf("desktop status %q", v.State)
	}
	rec := httptest.NewRecorder()
	client.proxy.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("desktop project list HTTP %d", rec.Code)
	}
}

func TestDesktopKeepsVerifiedRouteWhenNewAddressIsOffline(t *testing.T) {
	f, m := desktopPaths(t)
	setFixtureTailAddress(f, "100.64.1.4")
	next, checks, err := m.probe(t.Context())
	must(t, err)
	if pairing.Preferred(checks) != pairing.Tailscale || nodeRoutes(next).Tailscale != f.row.Address ||
		nodeRoutes(m.target) != nodeRoutes(next) {
		t.Fatal("first working route was lost after a failed refresh")
	}
	readDesktop(t, m)
}

func TestDesktopChangesTwiceDuringProbe(t *testing.T) {
	f, m := desktopPaths(t)
	replacement := setFixtureTailAddress(f, "100.64.1.4")
	dial := f.n.dial
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		if addr == replacement {
			setFixtureTailAddress(f, "100.64.1.5")
			addr = f.row.Address
		}
		return dial(ctx, addr, path, key, secret, lan)
	}
	next, checks, err := m.probe(t.Context())
	must(t, err)
	if pairing.Preferred(checks) != pairing.Tailscale || nodeRoutes(next).Tailscale != replacement {
		t.Fatal("published checks with an address they never examined")
	}
	readDesktop(t, m)
}

func TestDesktopRecoversOriginalPrivateRoute(t *testing.T) {
	f, m := desktopPaths(t)
	// A previous release saved a stale address book over a valid pairing.
	m.target.Routes.Tailscale = "https://100.64.1.4:32160"
	const backup = "https://10.0.0.7:32160"
	m.target.Routes.LAN = backup
	next, checks, err := m.probe(t.Context())
	must(t, err)
	if nodeRoutes(next).Tailscale != f.row.Address || pairing.Preferred(checks) != pairing.Tailscale {
		t.Fatal("did not recheck original pairing address")
	}
	readDesktop(t, m)
	if next.Routes.LAN != backup || checks[0].Kind != pairing.LAN || checks[0].State != "offline" {
		t.Fatal("recovering one path erased a configured backup")
	}
	// Restart between heartbeats. Now only the other path works.
	dial := f.n.dial
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		if addr != backup {
			return nil, errors.New("private path offline")
		}
		return dial(ctx, f.row.Address, path, key, secret, lan)
	}
	reopened := newNodePaths(f.n, next)
	_, checks, err = reopened.probe(t.Context())
	must(t, err)
	if pairing.Preferred(checks) != pairing.LAN {
		t.Fatal("lost the working path across restart")
	}
	readDesktop(t, reopened)
}

func TestDesktopOnlyHealthyPathGetsTimeToConnect(t *testing.T) {
	f, m := desktopPaths(t)
	m.target.Routes.Relay = "https://relay.example.org"
	m.active = pairing.Tailscale
	m.checks = []pairing.Check{{Kind: pairing.Tailscale, State: "online"}, {Kind: pairing.Relay, State: "offline"}}
	minimum := 2 * time.Second
	dial := f.n.dial
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		if addr != f.row.Address {
			return nil, errors.New("alternate path offline")
		}
		// A two-second connection is fine for the task link but an old
		// desktop always cut it off at 1.7 seconds when a backup existed.
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < minimum {
			return nil, context.DeadlineExceeded
		}
		return dial(ctx, addr, path, key, secret, lan)
	}
	readDesktop(t, m)
	// A recent slower probe must leave room for normal variation, even
	// when a configured but offline backup would previously cap it at 4s.
	m.checks[0].LatencyMS = 3641
	minimum = 5300 * time.Millisecond
	readDesktop(t, m)
	// The probe itself can miss its deadline on a working cellular route.
	// Still validate the real workbench connection, without marking it up.
	m.checks[0] = pairing.Check{Kind: pairing.Tailscale, State: "offline"}
	readDesktop(t, m)
	if pairing.Preferred(m.checks) != "" {
		t.Fatal("desktop access changed the probe result")
	}
	m.checks[0].State = "online"
	minimum = 2 * time.Second
	// A second healthy but even slower path is not a reason to give the
	// first one less time than its last successful handshake required.
	m.checks[0].LatencyMS = 2170
	m.checks[1] = pairing.Check{Kind: pairing.Relay, State: "online", LatencyMS: 3500}
	readDesktop(t, m)
}

func TestDesktopStatusAndProjectListShareLiveConnection(t *testing.T) {
	f, m := desktopPaths(t)
	_, _, err := m.probe(t.Context())
	must(t, err)
	// After the normal route check, one new connection succeeds. Further
	// handshakes stall, but the first workbench connection stays healthy.
	var dials atomic.Int32
	var interrupted atomic.Bool
	dial := f.n.dial
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		dials.Add(1)
		if interrupted.Load() {
			return nil, context.DeadlineExceeded
		}
		return dial(ctx, addr, path, key, secret, lan)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	client := newDesktopClient(ctx, m)
	check := func(want, shared string) {
		t.Helper()
		v := workbench.Remote(m.target.ID, "saved", false)
		client.check(t.Context(), &v)
		if v.State != want || v.SharedName != shared {
			t.Fatalf("status %q, label %q, want %q / %q", v.State, v.SharedName, want, shared)
		}
	}
	list := func(want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		client.proxy.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
		if rec.Code != want {
			t.Fatalf("GET nodes returned %d, want %d (dials %d)", rec.Code, want, dials.Load())
		}
	}
	display := func(name string, hidden bool) {
		f.h.Lock()
		f.h.data.Display, f.h.data.Hidden = name, hidden
		f.h.Unlock()
	}
	display("书房电脑", false)
	check(workbench.Ready, "书房电脑")
	interrupted.Store(true)
	list(204)
	display("书房主机", false)
	check(workbench.Ready, "书房主机")
	display("书房主机", true)
	check(workbench.Ready, "")
	list(204)
	if dials.Load() != 1 {
		t.Fatalf("status and project reads opened %d connections", dials.Load())
	}
	// Withdrawal closes the live connection. A prior successful status
	// must never be reused as authorization or as a new reachability check.
	must(t, f.h.act(Action{Op: "workbench", ID: f.n.id.ID, Workbench: false}))
	check(workbench.Offline, "")
	interrupted.Store(false)
	check(workbench.NeedsAccess, "")
	list(403)
	must(t, f.h.act(Action{Op: "workbench", ID: f.n.id.ID, Workbench: true}))
	check(workbench.Ready, "")
	list(204)
	stop()
	check(workbench.Offline, "")
}

func TestDesktopStopsOnRevocationDuringRefresh(t *testing.T) {
	f, m := desktopPaths(t)
	// Keep the fixture listener open after removing its only peer, so
	// the next pinned handshake can return the explicit revocation.
	f.h.Lock()
	f.h.lan.code, f.h.lan.until = "G008B03NQK8N", time.Now().Add(time.Minute)
	f.h.Unlock()
	replacement := setFixtureTailAddress(f, "100.64.1.4")
	dial := f.n.dial
	var attempts atomic.Int32
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		attempts.Add(1)
		if addr == replacement {
			if err := f.h.act(Action{Op: "revoke", ID: f.n.id.ID}); err != nil {
				t.Error(err)
			}
			addr = f.row.Address
		}
		return dial(ctx, addr, path, key, secret, lan)
	}
	before := nodeRoutes(m.target)
	_, checks, err := m.probe(t.Context())
	if !errors.Is(err, pairing.ErrRevoked) || pairing.Preferred(checks) != "" || nodeRoutes(m.target) != before {
		t.Fatalf("revoked during refresh: %v, %v", checks, err)
	}
	client := newDesktopClient(t.Context(), m)
	if _, _, err := client.open(t.Context(), "workbench"); !errors.Is(err, pairing.ErrRevoked) || attempts.Load() != 2 {
		t.Fatalf("retried a revoked pairing: %v, attempts %d", err, attempts.Load())
	}
}

func TestDesktopDoesNotReviveRemovedPath(t *testing.T) {
	f, m := desktopPaths(t)
	m.target.Routes = pairing.Routes{LAN: "https://10.0.0.9:32160"}
	dial := f.n.dial
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		if addr == f.row.Address {
			t.Error("revisited a removed path")
		}
		return dial(ctx, addr, path, key, secret, lan)
	}
	if _, _, err := m.probe(t.Context()); err == nil {
		t.Fatal("unexpected route recovery")
	}
}

func TestDesktopCancelledChangeKeepsPreviousProbe(t *testing.T) {
	f, m := desktopPaths(t)
	_, _, err := m.probe(t.Context())
	must(t, err)
	before := m.target.Routes
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	replacement := setFixtureTailAddress(f, "100.64.1.4")
	dial := f.n.dial
	f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		if addr == replacement {
			cancel()
			return nil, ctx.Err()
		}
		return dial(ctx, addr, path, key, secret, lan)
	}
	if _, _, err := m.probe(ctx); !errors.Is(err, context.Canceled) || m.target.Routes != before || pairing.Preferred(m.checks) != pairing.Tailscale {
		t.Fatalf("cancelled refresh changed target: %v", err)
	}
}

func TestNodeRoutesKeepExplicitServeAddressSeparate(t *testing.T) {
	p := Peer{Address: "https://home.example.ts.net", Routes: pairing.Routes{LAN: "https://10.0.0.1:32160", Relay: "https://relay.example.org"}}
	r := nodeRoutes(p)
	if r.Tailscale != p.Address || r.LAN == "" || r.Relay == "" || !p.Routes.Valid() {
		t.Fatal(r)
	}
	p.Routes.Tailscale = "https://example.org"
	if r = nodeRoutes(p); r.Tailscale != p.Address || r.LAN != "" || r.Relay != "" {
		t.Fatal("accepted untrusted address book", r)
	}
	p = Peer{Address: "https://100.64.0.1:32160", LAN: true}
	if r = nodeRoutes(p); r.Tailscale != p.Address || r.LAN != "" {
		t.Fatal("legacy Tailscale address lost")
	}
}

// Run the real pairing, peer authentication, Node WebSocket and Hub API over
// loopback. Only the dial targets stand in for two private interfaces and
// the rendezvous. The real rendezvous is exercised separately in TestSwitch.
func TestNodeRoamsWithoutSwitchingHub(t *testing.T) {
	ctx := t.Context()
	filter, err := triage.New(triage.Config{})
	must(t, err)
	db, err := store.Open(filepath.Join(t.TempDir(), "trial.db"), filter)
	must(t, err)
	defer db.Close()
	h, err := NewHub(ctx, t.TempDir(), "test", work.New(db).ServePairedNode)
	must(t, err)
	cfg := node.Config{Name: "paired", DataDir: t.TempDir(), Outside: node.OutsideConfig{Disabled: true}}
	n, err := NewNode(ctx, cfg, "/bin/true", "", "")
	must(t, err)
	defer n.Close()
	const relay = "https://relay.example.org"
	h.data.Address = relay
	h.lan.links = map[pairing.Path]net.Listener{}
	h.lan.code, h.lan.until = "G008B03NQK8N", time.Now().Add(3*time.Minute)
	type endpoint struct {
		server *httptest.Server
		down   atomic.Bool
	}
	paths := map[pairing.Path]*endpoint{}
	for _, path := range pairing.Paths() {
		label := string(path)
		if path == pairing.Relay {
			label = relay
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, e := upgrade.Upgrade(w, r, nil)
			if e == nil {
				h.accept(ws, label)
			}
		}))
		defer server.Close()
		paths[path] = &endpoint{server: server}
		if path != pairing.Relay {
			ip := "192.168.1.11"
			if path == pairing.Tailscale {
				ip = "100.64.12.1"
			}
			h.lan.links[path] = advertisedListener{server.Listener, &net.TCPAddr{IP: net.ParseIP(ip), Port: 32160}}
		}
	}
	routes := h.routes()
	n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
		kind := pairing.PrivatePath(addr)
		if addr == relay {
			kind = pairing.Relay
		}
		if kind == "" || routes.Address(kind) != addr || (kind == pairing.Relay) == lan || secret != "" ||
			(lan && (path != "/link/direct" || key != "")) || (!lan && (path != "/link/join" || key != h.id.ID)) {
			t.Error("unexpected transport")
			return nil, errors.New("invalid route")
		}
		if paths[kind].down.Load() {
			return nil, errors.New("simulated cable loss")
		}
		return dial(ctx, paths[kind].server.URL, path, key, "")
	}
	must(t, n.act(Action{Op: "pair", Code: h.lan.code}))
	req, reverse := h.view().Requests[0], n.view().Requests[0]
	must(t, h.act(Action{Op: "approve", ID: req.Key, Code: reverse.Verify}))
	must(t, n.act(Action{Op: "confirm", ID: reverse.Key, Code: req.Verify}))
	if n.selected(h.id.ID).Routes != routes {
		t.Fatal("authorized discovery not persisted")
	}
	must(t, n.act(Action{Op: "switch", ID: h.id.ID}))
	original := n.running
	active := func(kind pairing.Path) bool {
		v := n.view()
		if v.Active != h.id.ID || v.Status != "已连接" || len(v.Checks) != 3 {
			return false
		}
		for _, c := range v.Checks {
			if c.Active && c.Kind == kind && c.State == "online" {
				return h.view().Peers[0].Path == kind
			}
		}
		return false
	}
	until(t, func() bool { return active(pairing.LAN) })
	for i, kind := range []pairing.Path{pairing.LAN, pairing.Tailscale} {
		paths[kind].down.Store(true)
		must(t, n.act(Action{Op: "check"}))
		until(t, func() bool { return n.view().Checks[i].State == "offline" })
		// One failed check alone must not interrupt live work.
		if n.view().Status != "已连接" {
			t.Fatal("premature reconnect")
		}
		must(t, n.act(Action{Op: "check"}))
		until(t, func() bool { return active(pairing.Paths()[i+1]) })
		if original != n.running {
			t.Fatal("roaming replaced the task runner or outbox")
		}
	}
	paths[pairing.LAN].down.Store(false)
	paths[pairing.Relay].down.Store(true)
	n.running.Reconnect()
	until(t, func() bool { return active(pairing.LAN) })
	paths[pairing.Relay].down.Store(false)
	must(t, h.act(Action{Op: "revoke", ID: req.ID}))
	until(t, func() bool { return n.view().Status != "已连接" })
	if err = n.probe(n.selected(h.id.ID)); !errors.Is(err, pairing.ErrRevoked) {
		t.Fatal("revocation failed", err)
	}
}

// A hotspot can leave both probes green even though neither handshake fits
// into a sequential 4s + 1s split. Hold one path until the other has won.
func TestDesktopTwoSlowPathsSendOnce(t *testing.T) {
	for _, winner := range []pairing.Path{pairing.Tailscale, pairing.Relay} {
		t.Run(string(winner), func(t *testing.T) {
			f, m := desktopPaths(t)
			m.active = pairing.Tailscale
			m.target.Routes.Relay = "https://relay.example.org"
			m.checks = []pairing.Check{{Kind: pairing.Tailscale, State: "online", LatencyMS: 5200}, {Kind: pairing.Relay, State: "online", LatencyMS: 4500}}
			var writes atomic.Int32
			f.h.ConfigureDesktop(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/tasks" {
					t.Error("unexpected request")
				}
				writes.Add(1)
				w.WriteHeader(http.StatusCreated)
			}), nil)
			waiting, stopped := make(chan struct{}), make(chan struct{})
			orig := f.n.dial
			f.n.dial = func(ctx context.Context, addr, path, key, secret string, lan bool) (*websocket.Conn, error) {
				if addr != nodeRoutes(m.target).Address(winner) {
					close(waiting)
					<-ctx.Done()
					close(stopped)
					return nil, ctx.Err()
				}
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) < 5500*time.Millisecond {
					return nil, context.DeadlineExceeded
				}
				select {
				case <-waiting:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return orig(ctx, f.row.Address, "/link/direct", "", "", true)
			}
			client := newDesktopClient(t.Context(), m)
			rec := httptest.NewRecorder()
			client.proxy.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/tasks", nil))
			if rec.Code != http.StatusCreated || writes.Load() != 1 {
				t.Fatalf("HTTP %d, writes %d", rec.Code, writes.Load())
			}
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("unused handshake was not cancelled")
			}
		})
	}
}
