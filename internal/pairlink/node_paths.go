package pairlink

import (
	"context"
	"errors"
	"maps"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/yintamaa/life-agent/pkg/pairing"
)

// The first verified address is also the migration path for old pairings.
// Only accept additional addresses from a successful pinned probe.
func nodeRoutes(p Peer) pairing.Routes {
	r := p.Routes
	if !r.Valid() {
		r = pairing.Routes{}
	}
	// Serve names are local, manually entered locations. They must not
	// weaken the checks on routes delivered by another computer.
	if !p.LAN && !p.Relay && r.Tailscale == "" {
		r.Tailscale = p.Address
	}
	if r == (pairing.Routes{}) {
		switch {
		case p.Relay:
			r.Relay = p.Address
		case pairing.PrivatePath(p.Address) == pairing.LAN:
			r.LAN = p.Address
		default:
			r.Tailscale = p.Address
		}
	}
	return r
}

func via(p Peer, kind pairing.Path, addr string) Peer {
	p.Address = addr
	p.Relay = kind == pairing.Relay
	p.LAN = !p.Relay && pairing.PrivatePath(addr) != ""
	return p
}

func (n *Node) probeRoutes(parent context.Context, p Peer) (Peer, []pairing.Check, error) {
	next, checks, err := n.probeRouteSet(parent, p)
	if parent.Err() != nil {
		return p, checks, parent.Err()
	}
	if err != nil {
		// An older client may have cached a replacement that never worked.
		// Only recheck the pinned private origin for the same configured
		// path. Do not resurrect a removed path, relay or Serve name.
		kind := pairing.PrivatePath(p.Address)
		current := nodeRoutes(p).Address(kind)
		if routeDenied(err) || p.ID == "" || !p.LAN || p.Relay || current == "" || current == p.Address {
			return p, checks, err
		}
		original := p
		original.Routes = pairing.Routes{}
		recovered, verified, retryErr := n.probeRouteSet(parent, original)
		if parent.Err() != nil {
			return p, checks, parent.Err()
		}
		if retryErr != nil {
			if routeDenied(retryErr) {
				return p, verified, retryErr
			}
			return p, checks, err
		}
		// Keep the other paths and their checks. They can be the only
		// way back after a restart on another network.
		recovered.Routes = p.Routes
		recovered.Routes.Set(kind, p.Address)
		for i, c := range verified {
			if c.Kind == kind {
				checks[i] = c
			}
		}
		return recovered, checks, nil
	}
	if nodeRoutes(next) == nodeRoutes(p) {
		return next, checks, nil
	}
	// An authenticated advertisement is a hint, not a connectivity
	// check. Never label a third address with the second one's result.
	verified, updated, refreshErr := n.probeRouteSet(parent, next)
	if parent.Err() != nil {
		return p, checks, parent.Err()
	}
	if refreshErr == nil {
		verified.Routes = next.Routes
		return verified, updated, nil
	}
	if routeDenied(refreshErr) {
		return p, updated, refreshErr
	}
	next.Routes = p.Routes
	return next, checks, nil
}

func routeDenied(err error) bool {
	return errors.Is(err, pairing.ErrRevoked) || errors.Is(err, errWorkbenchAccess) || errors.Is(err, errTargetSecondary)
}

func (n *Node) probeRouteSet(parent context.Context, p Peer) (Peer, []pairing.Check, error) {
	if err := parent.Err(); err != nil {
		return p, nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	type result struct {
		err           error
		routes        *pairing.Routes
		computer      string
		joinError     error
		desktopStatus bool
	}
	results := map[pairing.Path]result{}
	var mu sync.Mutex
	checks := pairing.CheckRoutes(ctx, nodeRoutes(p), func(ctx context.Context, kind pairing.Path, addr string) error {
		ch, reply, err := n.connect(ctx, via(p, kind, addr), "probe", "")
		if ch != nil {
			ch.Close()
		}
		var joinError error
		if reply.Secondary {
			joinError = errTargetSecondary
		} else if reply.HostUnknown {
			joinError = errHostUnknown
		} else if !reply.WorkbenchCapable {
			joinError = errNoDesktopSupport
		} else if !reply.Workbench {
			joinError = errNoDesktopAccess
		}
		mu.Lock()
		results[kind] = result{err, reply.Routes, reply.Computer, joinError, reply.WorkbenchStatus && joinError == nil}
		mu.Unlock()
		return err
	})
	best := pairing.Preferred(checks)
	for _, r := range results {
		if errors.Is(r.err, pairing.ErrRevoked) {
			n.desktopNames.Store(p.ID, desktopIdentity{revoked: true})
			return p, checks, pairing.ErrRevoked
		}
	}
	for _, k := range pairing.Paths() {
		if err := results[k].err; routeDenied(err) {
			return p, checks, err
		}
	}
	if best == "" {
		for _, k := range pairing.Paths() {
			if e := results[k].err; e != nil {
				return p, checks, e
			}
		}
		return p, checks, errors.New("没有可用的 Hub 地址，请重新配对")
	}
	n.rememberDesktopName(p.ID, results[best].computer)
	p.joinError = results[best].joinError
	p.desktopStatus = results[best].desktopStatus
	if next := results[best].routes; next != nil && next.Valid() && *next != (pairing.Routes{}) {
		p.Routes = *next
	}
	return p, checks, nil
}

type nodePaths struct {
	n       *Node
	mu      sync.Mutex
	probing sync.Mutex
	target  Peer
	checks  []pairing.Check
	active  pairing.Path
	wake    chan struct{}
}

func newNodePaths(n *Node, p Peer) *nodePaths {
	return &nodePaths{n: n, target: p, wake: make(chan struct{}, 1)}
}
func (m *nodePaths) refresh() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
func (m *nodePaths) view(online bool) []pairing.Check {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := slices.Clone(m.checks)
	if len(status) == 0 {
		for _, p := range pairing.Paths() {
			c := pairing.Check{Kind: p, State: "unconfigured"}
			if nodeRoutes(m.target).Address(p) != "" {
				c.State = "checking"
			}
			status = append(status, c)
		}
	}
	for i := range status {
		status[i].Active = online && status[i].Kind == m.active
	}
	return status
}

func (m *nodePaths) probe(ctx context.Context) (Peer, []pairing.Check, error) {
	m.probing.Lock()
	defer m.probing.Unlock()
	m.mu.Lock()
	p := m.target
	m.mu.Unlock()
	next, checks, err := m.n.probeRoutes(ctx, p)
	if ctx.Err() != nil {
		return p, checks, ctx.Err()
	}
	m.mu.Lock()
	m.target, m.checks = next, checks
	m.mu.Unlock()
	return next, checks, err
}

func (m *nodePaths) dial(ctx context.Context) (net.Conn, error) {
	p, checks, err := m.probe(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range checks {
		if c.State != "online" {
			continue
		}
		addr := nodeRoutes(p).Address(c.Kind)
		if addr == "" {
			continue
		}
		var ch *pairing.Channel
		ch, _, err = m.n.connect(ctx, via(p, c.Kind, addr), "link", "")
		if err == nil {
			m.mu.Lock()
			m.active = c.Kind
			m.mu.Unlock()
			return ch, nil
		}
		if errors.Is(err, pairing.ErrRevoked) || ctx.Err() != nil {
			break
		}
	}
	if err == nil {
		err = errors.New("连接已变化，正在重新探测")
	}
	return nil, err
}

func (m *nodePaths) watch(ctx context.Context, rt *runtime) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	failed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-m.wake:
		}
		p, checks, err := m.probe(ctx)
		if ctx.Err() != nil {
			return
		}
		// The owner can be waiting in stop() while holding its mutex.
		// Skip one cache write instead of blocking a target switch.
		n := m.n
		if err == nil && n.TryLock() {
			if old, ok := n.data.Peers[p.ID]; ok && n.running == rt && old.Routes != p.Routes {
				next := n.data
				next.Peers = maps.Clone(n.data.Peers)
				next.Peers[p.ID] = p
				_ = n.save(next)
			}
			n.Unlock()
		}
		m.mu.Lock()
		active := m.active
		m.mu.Unlock()
		if !rt.Online() {
			if err == nil {
				rt.Reconnect()
			}
			failed = 0
			continue
		}
		ok := slices.ContainsFunc(checks, func(c pairing.Check) bool { return c.Kind == active && c.State == "online" })
		if ok {
			failed = 0
		} else {
			failed++
		}
		// Keep healthy in-flight traffic on its existing connection. Only
		// interrupt a stalled path after repeated independent failures.
		if errors.Is(err, pairing.ErrRevoked) || (failed >= 2 && pairing.Preferred(checks) != "") {
			rt.Reconnect()
			failed = 0
		}
	}
}
