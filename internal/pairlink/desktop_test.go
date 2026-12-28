package pairlink

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/pkg/pairing"
	"github.com/yintamaa/life-agent/pkg/workbench"
)

type desktopStatusTransport func(*http.Request) (*http.Response, error)

func (fn desktopStatusTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func TestDesktopStatusCompatibility(t *testing.T) {
	f, paths := desktopPaths(t)
	_, _, err := paths.probe(t.Context())
	must(t, err)
	client := newDesktopClient(t.Context(), paths)
	if workbench.AllowedAPI(&url.URL{Path: desktopStatusPath}) {
		t.Fatal("private status path exposed to the browser")
	}
	var reads int
	code, body := 404, ""
	client.transport = desktopStatusTransport(func(r *http.Request) (*http.Response, error) {
		reads++
		if r.Host != "desktop" || r.URL.Path != desktopStatusPath || r.Method != http.MethodGet ||
			r.Body != nil || r.URL.RawQuery != "" {
			t.Fatal("status check was not an internal GET")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	v := workbench.Remote(f.h.id.ID, "saved", false)
	check := func(state string, wantReads int) {
		t.Helper()
		client.check(t.Context(), &v)
		if v.State != state || reads != wantReads {
			t.Fatalf("status %q after %d reads, want %q after %d", v.State, reads, state, wantReads)
		}
	}
	// Only a genuine older Hub response falls back to the existing probe.
	check(workbench.Ready, 1)
	code = 403
	check(workbench.NeedsAccess, 2)
	code = 503
	check(workbench.Offline, 3)
	code, body = 200, `{"Workbench":true}`
	check(workbench.Offline, 4)
	body = `{"Workbench":true,"WorkbenchStatus":true,"WorkbenchCapable":true}` + strings.Repeat(" ", 2048)
	check(workbench.Offline, 5)
	v.TasksOnly = true
	check(workbench.Ready, 5)
	v.TasksOnly = false
	paths.target.desktopStatus = false
	check(workbench.Ready, 5)
	must(t, f.h.act(Action{Op: "workbench", ID: f.n.id.ID, Workbench: false}))
	check(workbench.NeedsAccess, 5)
}

func TestDesktopSendsCompleteLastResponseOnce(t *testing.T) {
	f, paths := desktopPaths(t)
	var writes atomic.Int32
	// The HTTP server closes the pipe after a multi-frame response.
	// An incomplete reply must never be repaired by repeating the POST.
	payload := strings.Repeat("reply", 7000)
	f.h.ConfigureDesktop(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/tasks" {
			t.Error("unexpected desktop request")
		}
		_, _ = io.Copy(io.Discard, r.Body)
		writes.Add(1)
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, payload)
	}), nil)
	client := newDesktopClient(t.Context(), paths)
	for i := int32(1); i <= 12; i++ {
		rec := httptest.NewRecorder()
		client.proxy.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader("{}")))
		if rec.Code != http.StatusCreated || rec.Body.String() != payload || writes.Load() != i {
			t.Fatalf("request %d: HTTP %d, got %d bytes, accepted %d", i, rec.Code, rec.Body.Len(), writes.Load())
		}
	}
}

func TestPersonalWorkbenchRequiresConfirmedChoice(t *testing.T) {
	for _, test := range []struct {
		name                 string
		embedded, join, want bool
	}{
		{"standalone", false, true, false},
		{"executor only", true, false, false},
		{"connected computer", true, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var home *Hub
			if test.embedded {
				var err error
				home, err = NewHub(t.Context(), t.TempDir(), "laptop", nil)
				must(t, err)
			}
			f := personalClientFixture(t, home)
			f.h.ConfigureDesktop(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.RemoteAddr, "paired-desktop-") || r.Host != "workbench" || r.UserAgent() != "" {
					t.Error("incorrect client boundary")
				}
				_, _ = w.Write([]byte("one-writable-workbench"))
			}), nil)
			n, h := f.n, f.h
			action := f.action()
			action.Workbench = test.join
			data, err := json.Marshal(action)
			must(t, err)
			r := httptest.NewRequest("POST", "/api/this-node", bytes.NewReader(data))
			r.Header.Set("X-Lifeagent-Admin", "1")
			rec := httptest.NewRecorder()
			n.Panel()(rec, r)
			if rec.Code != http.StatusOK {
				t.Fatalf("pairing failed: %d %s", rec.Code, rec.Body)
			}
			var result View
			must(t, json.Unmarshal(rec.Body.Bytes(), &result))
			if result.SavedPeerID != h.id.ID || n.view().SavedPeerID != "" || result.WorkbenchCapable != test.embedded || result.DesktopScope != "" {
				t.Fatal("unexpected capability, early switch or stale saved ID")
			}
			if got := h.view().Peers[0]; got.Workbench != test.want || got.Mobile || got.Manage {
				t.Fatalf("wrong grant for %s", test.name)
			}
			target := n.selected(h.id.ID)
			probe := func(want bool) {
				t.Helper()
				ch, reply, err := n.connect(t.Context(), target, "probe", "")
				must(t, err)
				ch.Close()
				if reply.WorkbenchCapable != test.embedded || reply.Workbench != want {
					t.Fatal("incorrect grant announcement")
				}
				ch, _, err = n.connect(t.Context(), target, "workbench", "")
				if !want {
					if !errors.Is(err, errWorkbenchAccess) {
						t.Fatalf("unexpected access: %v", err)
					}
					return
				}
				must(t, err)
				defer ch.Close()
				must(t, ch.SetDeadline(time.Now().Add(4*time.Second)))
				req, err := http.NewRequest("GET", "http://desktop/api/tasks", nil)
				must(t, err)
				must(t, req.Write(ch))
				replyHTTP, err := http.ReadResponse(bufio.NewReader(ch), req)
				must(t, err)
				body, err := io.ReadAll(replyHTTP.Body)
				must(t, err)
				replyHTTP.Body.Close()
				if replyHTTP.StatusCode != 200 || string(body) != "one-writable-workbench" {
					t.Fatal("could not use workbench after joining")
				}
			}
			probe(test.want)
			if h.HostsDesktops() != test.want {
				t.Fatal("incorrect workspace role")
			}
			if test.embedded {
				must(t, h.act(Action{Op: "workbench", ID: n.id.ID, Workbench: true}))
				probe(true)
				must(t, h.act(Action{Op: "workbench", ID: n.id.ID, Workbench: false}))
				probe(false)
				must(t, n.probe(target))
			}
			// A second authorized device keeps the private listener active.
			// Revoking the last one deliberately closes that listener.
			if test.embedded {
				h.Lock()
				h.data.Peers["phone"] = Peer{ID: "phone", Mobile: true, LAN: true}
				h.Unlock()
				if h.act(Action{Op: "workbench", ID: "phone", Workbench: true}) == nil {
					t.Error("phone received a desktop grant")
				}
			}
			must(t, h.act(Action{Op: "revoke", ID: n.id.ID}))
			if err := n.probe(target); err == nil || test.embedded && !errors.Is(err, pairing.ErrRevoked) {
				t.Errorf("unexpected result after revocation: %v", err)
			}
		})
	}
}

func TestPersonalRetryDoesNotRestoreWorkbench(t *testing.T) {
	home, err := NewHub(t.Context(), t.TempDir(), "laptop", nil)
	must(t, err)
	f := personalClientFixture(t, home)
	n, h := f.n, f.h
	h.ConfigureDesktop(http.NotFoundHandler(), nil)
	join := f.action()
	join.Workbench = true
	file := n.file
	n.file = t.TempDir() + "/not-created/pairing.json"
	if err := n.act(join); err == nil || !h.view().Peers[0].Workbench {
		t.Fatal("expected failed client save after joining")
	}
	must(t, h.act(Action{Op: "workbench", ID: n.id.ID, Workbench: false}))
	n.file = file
	h.Lock()
	h.last = time.Time{}
	h.Unlock()
	must(t, n.act(join))
	if h.view().Peers[0].Workbench {
		t.Fatal("retry restored revoked access")
	}
	if n.view().Active != "local" {
		t.Fatal("retry changed where tasks run")
	}
}

func TestLocalPanelWillNotDowngradeAJoin(t *testing.T) {
	var old atomic.Bool
	var hosting atomic.Bool
	old.Store(true)
	var writes atomic.Int32
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desktop-target" && old.Load() {
			http.NotFound(w, r)
			return
		}
		if r.Method == "POST" {
			writes.Add(1)
		}
		_, _ = w.Write([]byte(`{"Role":"node","Embedded":true}`))
	}))
	defer panel.Close()
	tr := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, panel.Listener.Addr().String())
	}}
	defer tr.CloseIdleConnections()
	h := LocalNodePanel(&httputil.ReverseProxy{Transport: tr, Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme = "http"
		r.Out.URL.Host = "node"
	}}, hosting.Load)
	send := func(data string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/this-node", strings.NewReader(data))
		req.Header.Set("X-Lifeagent-Admin", "1")
		resp := httptest.NewRecorder()
		h(resp, req)
		if resp.Code != want {
			t.Errorf("got %d, expected %d", resp.Code, want)
		}
	}
	send(`{"Op":"personal","Workbench":true}`, 409)
	send(`{"Op":"switch","TasksOnly":true}`, 409)
	hosting.Store(true)
	// A tab from before the hot upgrade does not know Workbench or TasksOnly.
	send(`{"Op":"switch","ID":"peer"}`, 409)
	send(`{"Op":"switch","ID":"local"}`, 200)
	old.Store(false)
	// A new resident checks both machines, and can return a more precise reason.
	send(`{"Op":"switch","ID":"peer","Workbench":true}`, 200)
	send(`{"Op":"switch","ID":"peer","TasksOnly":true}`, 200)
	hosting.Store(false)
	send(`{"Op":"personal","Workbench":true}`, 200)
	if writes.Load() != 4 {
		t.Errorf("older resident accepted %d writes", writes.Load())
	}
}

func TestPersonalJoinFromHostDoesNotLeaveUnusedGrant(t *testing.T) {
	home, err := NewHub(t.Context(), t.TempDir(), "primary", nil)
	must(t, err)
	f := personalClientFixture(t, home)
	f.h.ConfigureDesktop(http.NotFoundHandler(), nil)
	home.Lock()
	next := home.data
	next.Peers["sleeping"] = Peer{ID: "sleeping", Name: "sleeping", Workbench: true}
	err = home.save(next)
	home.Unlock()
	must(t, err)
	a := f.action()
	a.Workbench = true
	if err := f.n.act(a); !errors.Is(err, errDesktopHost) {
		t.Fatalf("host tried to join another workspace: %v", err)
	}
	if len(f.h.view().Peers) != 0 || len(f.h.view().Requests) != 0 || f.n.view().Active != "local" {
		t.Fatal("failed join created a grant or moved the active target")
	}
	a.Workbench = false
	must(t, f.n.act(a))
	if peers := f.h.view().Peers; len(peers) != 1 || peers[0].Workbench {
		t.Fatal("explicit tasks-only pairing changed access")
	}
}

func TestComputerNameSurvivesSleepOnlyWhilePaired(t *testing.T) {
	state, err := open(t.TempDir(), "hub")
	must(t, err)
	h := &Hub{state: state, ctx: t.Context(), sessions: map[*stream]Peer{}}
	changes := 0
	h.WatchComputers(func() { changes++ })
	peer := Peer{ID: "paired", Name: "node-laptop"}
	h.data.Peers[peer.ID] = peer
	ch := &pairing.Channel{Peer: peer.ID}
	msg := hello{Op: "link", Name: peer.Name, Computer: "笔记本"}
	link := &stream{}
	must(t, h.authorize(link, ch, msg, lanTransport))
	delete(h.sessions, link) // lost task link while laptop sleeps
	check := func(want string, count int) {
		t.Helper()
		if changes != count {
			t.Fatalf("name %q: got %d notifications, want %d", want, changes, count)
		}
		name, host := h.ComputerLabel(peer.Name)
		if rows := h.view().Peers; len(rows) != 1 || rows[0].Computer != want {
			t.Fatal("authorization panel lost the display name")
		}
		if host || name != want {
			t.Fatalf("computer = %q, host = %t, want %q", name, host, want)
		}
	}
	check("笔记本", 1)
	msg.Op = "probe"
	must(t, h.authorize(nil, ch, msg, lanTransport))
	check("笔记本", 1)
	msg.Computer = "书房"
	must(t, h.authorize(nil, ch, msg, lanTransport))
	check("书房", 2)
	bad := msg
	bad.Name = "other"
	bad.Computer = "other"
	if h.authorize(nil, ch, bad, lanTransport) == nil {
		t.Fatal("unrecognized executor accepted")
	}
	check("书房", 2)
	msg.Computer = ""
	must(t, h.authorize(nil, ch, msg, lanTransport))
	must(t, h.authorize(nil, ch, msg, lanTransport))
	check("", 3)
	msg.Computer = "书房"
	must(t, h.authorize(nil, ch, msg, lanTransport))
	check("书房", 4)
	must(t, h.act(Action{Op: "revoke", ID: peer.ID}))
	h.data.Peers[peer.ID] = peer
	check("", 5)
}

func TestPersonalJoinRejectsASecondaryWithoutCreatingGrant(t *testing.T) {
	home, err := NewHub(t.Context(), t.TempDir(), "second", nil)
	must(t, err)
	f := personalClientFixture(t, home)
	h := f.h
	for _, tc := range []struct {
		cause error
		want  error
	}{
		{want: errTargetSecondary}, {cause: errors.New("panel unavailable"), want: errHostUnknown},
	} {
		h.ConfigureDesktop(http.NotFoundHandler(), func(context.Context) (bool, error) {
			// Must not hold the Hub mutex while asking the local selector.
			_ = h.WorkspaceName()
			return true, tc.cause
		})
		h.Lock()
		h.last = time.Time{}
		h.Unlock()
		a := f.action()
		a.Workbench = true
		if err := f.n.act(a); err == nil || err.Error() != tc.want.Error() {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
		if len(h.view().Peers) > 0 || len(h.view().Requests) > 0 || f.n.view().Active != "local" {
			t.Fatal("wrong workspace or new grant stored")
		}
	}
}

func TestDesktopUsesPinnedPublicNameThroughSleepAndRename(t *testing.T) {
	home, err := NewHub(t.Context(), t.TempDir(), "laptop", nil)
	must(t, err)
	must(t, home.act(Action{Op: "display", Display: "笔记本"}))
	f := personalClientFixture(t, home)
	h, n := f.h, f.n
	var changes atomic.Int32
	names := h.WatchComputers(func() { changes.Add(1) })
	if len(names()) != 0 {
		t.Fatal("new installation already advertises a paired computer")
	}
	h.ConfigureDesktop(http.NotFoundHandler(), nil)
	display := func(name string, hidden bool) {
		h.Lock()
		h.data.Display, h.data.Hidden = name, hidden
		h.Unlock()
	}
	display("书房电脑", false)
	a := f.action()
	a.Workbench = true
	must(t, n.act(a))
	// The grant registers the executor. Its first pinned probe then
	// supplies the display name, before any task stream is attached.
	if got := names(); len(got) != 1 || got[0] != n.name || changes.Load() != 2 {
		t.Fatalf("computer not registered: %v, %d", got, changes.Load())
	}
	if label, _ := h.ComputerLabel(n.name); label != "笔记本" {
		t.Fatalf("unexpected computer label %q", label)
	}
	// Read the same authenticated selection with and without a live probe.
	// No additional executor or phone permission is needed for this check.
	n.Lock()
	n.data.Active = h.id.ID
	peer := n.selected(h.id.ID)
	n.Unlock()
	client := newDesktopClient(t.Context(), newNodePaths(n, peer))
	check := func(want string) {
		t.Helper()
		v, _ := n.desktopSelection()
		if v.SharedName != want || (want != "" && v.Name != want) {
			t.Fatalf("offline selection: got %q / %q, want %q", v.Name, v.SharedName, want)
		}
		for _, p := range n.view().Peers {
			if p.ID == peer.ID {
				if p.Computer != want || p.Name != peer.Name {
					t.Fatal("saved peer used a stale label or changed the pairing name")
				}
				return
			}
		}
		t.Fatal("paired computer missing")
	}
	check("书房电脑")
	display("客厅电脑", false)
	v, _ := n.desktopSelection()
	client.check(t.Context(), &v)
	if v.SharedName != "客厅电脑" || v.Name != "客厅电脑" {
		t.Fatal("live selection did not refresh the name")
	}
	check("客厅电脑")
	display("客厅电脑", true)
	client.check(t.Context(), &v)
	check("")
	display("书房电脑", false)
	client.check(t.Context(), &v)
	check("书房电脑")
	// A second paired device keeps the listener alive, so the laptop
	// receives a pinned revocation response instead of a network timeout.
	h.Lock()
	h.data.Peers["phone"] = Peer{ID: "phone", Mobile: true, LAN: true}
	h.Unlock()
	must(t, h.act(Action{Op: "revoke", ID: n.id.ID}))
	if len(names()) != 0 || changes.Load() != 3 {
		t.Fatal("revoked computer or phone still listed")
	}
	client.check(t.Context(), &v)
	after, _ := n.desktopSelection()
	if v.State != workbench.Revoked || after.State != workbench.Revoked || after.Scope == "" || after.Scope != v.Scope {
		t.Fatal("revoked peer returned an offline or local selection")
	}
	check("")
	n.Lock()
	n.data.Active = "local"
	data, err := json.Marshal(n.data)
	n.Unlock()
	must(t, err)
	if bytes.Contains(data, []byte("书房电脑")) || bytes.Contains(data, []byte("客厅电脑")) {
		t.Fatal("cached public label persisted to disk")
	}
	must(t, n.act(Action{Op: "forget", ID: peer.ID}))
	if n.desktopName(peer.ID) != "" {
		t.Fatal("forgotten name retained")
	}
}

func TestDesktopBrowseHere(t *testing.T) {
	f, _ := desktopPaths(t)
	must(t, f.n.act(Action{Op: "switch", ID: f.h.id.ID, Workbench: true}))
	v, _ := f.n.desktopSelection()
	f.h.ConfigureDesktop(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("local browse reached Hub"); w.WriteHeader(503) }), nil)
	for _, tc := range []struct {
		node, action, path string
		code               int
	}{
		{f.n.name, "browse", "", 200},
		{"other", "browse", "", 400},
		{f.n.name, "create", "", 400},
		{f.n.name, "browse", t.TempDir(), 409},
	} {
		body, _ := json.Marshal(map[string]string{"node": tc.node, "action": tc.action, "path": tc.path})
		r := httptest.NewRequest("POST", LocalHub+v.Href+"api/nodes/projects?local_browse=1", bytes.NewReader(body))
		r.RemoteAddr = "127.0.0.1:10001"
		r.Header.Set("Origin", LocalHub)
		r.Header.Set("Referer", LocalHub+v.Href)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("X-Lifeagent-Admin", "1")
		w := httptest.NewRecorder()
		f.n.Desktop(w, r)
		if w.Code != tc.code || tc.code == 200 && !strings.Contains(w.Body.String(), `"folders"`) {
			t.Errorf("%d want %d: %s", w.Code, tc.code, w.Body.String())
		}
	}
}
