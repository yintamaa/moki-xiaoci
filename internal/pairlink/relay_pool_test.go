package pairlink

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yintamaa/life-agent/pkg/pairing"
)

// A cold phone loads CSS, scripts, API data and an event stream concurrently.
// Block replenishment to make the one-socket failure independent of host speed.
func TestPrivatePhoneRelayBurst(t *testing.T) {
	srv := httptest.NewServer(Relay("secret"))
	defer srv.Close()
	var waits atomic.Int32
	var nodeKey string
	dialer := func(ctx context.Context, addr, path, key, secret string) (*websocket.Conn, error) {
		if key != nodeKey && ctx.Value(relayPoolKey{}) == true && waits.Add(1) > relayPoolSize {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return dial(ctx, addr, path, key, secret)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h, err := newHub(ctx, t.TempDir(), "test", nil, dialer)
	must(t, err)
	nodeKey = h.id.ID
	h.ConfigureNetwork(func(bool, http.ResponseWriter, *http.Request) { t.Error("health check reached workbench") })
	must(t, h.act(Action{Op: "relay", Address: srv.URL, Secret: "secret"}))
	until(t, func() bool { return waits.Load() >= relayPoolSize && h.view().Status == "中继在线" })
	h.Lock()
	pin := h.lan.pin
	h.Unlock()
	results := make(chan error, relayPoolSize)
	for range relayPoolSize {
		client := relayPhoneClient(t, srv.URL, pin, pin)
		go func() {
			resp, err := client.Get("https://127.0.0.1/link/health")
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode != http.StatusNoContent {
					err = fmt.Errorf("health check returned %d", resp.StatusCode)
				}
			}
			results <- err
		}()
	}
	for range relayPoolSize {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	must(t, h.act(Action{Op: "relay"}))
	if h.view().Status != "未启用中继" {
		t.Fatal("relay remained active")
	}
}

func TestRelayPoolNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name          string
		offer, legacy bool
		key           string
		want          int
	}{
		{"phone", true, false, strings.Repeat("a", 64), relayPoolSize},
		{"old Hub", false, false, strings.Repeat("b", 64), 1},
		{"old proxy or relay", true, true, strings.Repeat("c", 64), 1},
		{"matching code", true, false, "123456789", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := Relay("secret")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.legacy {
					r.Header.Del("Sec-WebSocket-Protocol")
				}
				service.ServeHTTP(w, r)
			}))
			defer srv.Close()
			ctx := context.WithValue(t.Context(), relayPoolKey{}, tc.offer)
			for i := 0; i <= tc.want; i++ {
				c, err := dial(ctx, srv.URL, "/link/wait", tc.key, "secret")
				must(t, err)
				defer c.Close()
				c.SetReadDeadline(time.Now().Add(2 * time.Second))
				_, b, err := c.ReadMessage()
				if i == tc.want {
					if err == nil {
						t.Fatal("accepted excess waiting socket")
					}
					break
				}
				must(t, err)
				if string(b) != "ready" || (c.Subprotocol() == relayPoolProtocol) != (tc.want > 1) {
					t.Fatal("unexpected negotiation")
				}
			}
		})
	}
}

// A phone route derived from a nine-digit invitation is also 64 hex digits.
// The Hub must only request spares on its two permanent routes, release them
// when switching services, and keep using a relay behind an older proxy.
func TestPrivatePhonePoolSwitch(t *testing.T) {
	type service struct {
		active atomic.Int32
		url    string
	}
	start := func(legacy bool) *service {
		s := &service{}
		relay := Relay("secret")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/link/wait" {
				s.active.Add(1)
				defer s.active.Add(-1)
				if legacy {
					r.Header.Del("Sec-WebSocket-Protocol")
				}
			}
			relay.ServeHTTP(w, r)
		}))
		t.Cleanup(srv.Close)
		s.url = srv.URL
		return s
	}
	current, old := start(false), start(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h, err := NewHub(ctx, t.TempDir(), "test", nil)
	must(t, err)
	h.ConfigureNetwork(func(bool, http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, s := range []*service{current, old, current} {
		must(t, h.act(Action{Op: "relay", Address: s.url, Secret: "secret"}))
		until(t, func() bool {
			if h.view().Status != "中继在线" {
				return false
			}
			if s == old {
				return old.active.Load() == 4 && current.active.Load() == 0
			}
			return current.active.Load() == 2+2*relayPoolSize && old.active.Load() == 0
		})
	}
	must(t, h.act(Action{Op: "relay"}))
	until(t, func() bool { return current.active.Load() == 0 && old.active.Load() == 0 })
}

// The task link, probes, event stream and API requests all use the computer
// route. A slow upstream must not serialize the initial desktop connections.
func TestPrivateDesktopRelayBurst(t *testing.T) {
	srv := httptest.NewServer(Relay("secret"))
	defer srv.Close()
	f, m := desktopPaths(t)
	h := f.h
	var waits atomic.Int32
	h.dialRelay = func(ctx context.Context, addr, path, key, secret string) (*websocket.Conn, error) {
		if key == h.id.ID && waits.Add(1) > relayPoolSize {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return dial(ctx, addr, path, key, secret)
	}
	must(t, h.act(Action{Op: "relay", Address: srv.URL, Secret: "secret"}))
	defer func() { must(t, h.act(Action{Op: "relay"})) }()
	until(t, func() bool { return waits.Load() >= relayPoolSize && h.view().Status == "中继在线" })
	f.n.dial = dialTransport
	p := via(m.target, pairing.Relay, srv.URL)
	results := make(chan error, relayPoolSize)
	for range relayPoolSize {
		go func() {
			ch, _, err := f.n.connect(t.Context(), p, "workbench", "")
			if err == nil {
				ch.Close()
			}
			results <- err
		}()
	}
	for range relayPoolSize {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
