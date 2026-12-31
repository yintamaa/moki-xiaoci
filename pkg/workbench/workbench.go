// Package workbench binds each browser document to one paired workspace.
// The host supplies the authorized transport. A scope is only a routing and
// storage key; it must never authorize a connection.
package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"
)

const (
	Local       = "local"
	Ready       = "ready"
	NeedsAccess = "needs_access"
	Offline     = "offline"
	Unsupported = "unsupported"
	Revoked     = "revoked"
)

type Destination struct {
	HostsDesktops bool   `json:"hostsDesktops,omitempty"`
	SharedName    string `json:"sharedWorkspaceName,omitempty"` // optional public label, never an address
	ComputerName  string `json:"computerName,omitempty"`
	RestartLocal  bool   `json:"restartLocal,omitempty"`
	State         string `json:"state"`
	Name          string `json:"name"`
	Scope         string `json:"scope,omitempty"`
	Href          string `json:"href,omitempty"`
	LocalName     string `json:"localName"`
	LocalHref     string `json:"localHref"`
	TasksOnly     bool   `json:"tasksOnly,omitempty"`
}

type computerKey struct{}

// WithComputer identifies the requesting desktop for display only. Its name
// must come from the authenticated peer record, never a request header.
func WithComputer(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, computerKey{}, name)
}

func Computer(ctx context.Context) string {
	name, _ := ctx.Value(computerKey{}).(string)
	return name
}

// Remote returns a stable, non-secret URL. The page keeps the same scope
// while another tab switches to a different computer.
func Remote(peer, name string, tasksOnly bool) Destination {
	sum := sha256.Sum256([]byte("desktop-workspace-v1:" + peer))
	scope := hex.EncodeToString(sum[:16])
	return Destination{State: Offline, Name: name, Scope: scope, Href: "/desk/" + scope + "/", TasksOnly: tasksOnly}
}

// Parse only recognizes canonical prefixes. Do not allow an upstream redirect
// or a normalized path to turn a stale desktop request into a local one.
func Parse(u *url.URL) (scope, endpoint string, ok bool) {
	rest, ok := strings.CutPrefix(u.EscapedPath(), "/desk/")
	if !ok {
		return "", "", false
	}
	scope, rest, ok = strings.Cut(rest, "/")
	if !ok || len(scope) != 32 || strings.ToLower(scope) != scope {
		return "", "", false
	}
	if _, err := hex.DecodeString(scope); err != nil {
		return "", "", false
	}
	return scope, "/" + rest, true
}

// AllowedAPI limits the authenticated duplex channel to workbench APIs.
// Node, pairing, browser notifications and device provisioning remain tied
// to their original computer. API IDs may contain escaped slashes.
func AllowedAPI(u *url.URL) bool {
	p, escaped := u.Path, u.EscapedPath()
	if !strings.HasPrefix(escaped, "/api/") || path.Clean(escaped) != escaped ||
		strings.ContainsAny(p, "\\\000\r\n") || u.Query().Has("access_token") {
		return false
	}
	// A single ID can encode a URL or an absolute file path. Only literal
	// separators split a Go ServeMux route. Check escaped dot segments too.
	for segment := range strings.SplitSeq(escaped, "/") {
		if value, err := url.PathUnescape(segment); err != nil || value == "." || value == ".." {
			return false
		}
	}
	for _, denied := range []string{"/api/node", "/api/this-node", "/api/pairing", "/api/desktop-workspace", "/api/push", "/api/dev/hooks", "/api/device/connect", "/api/device/ingest", "/api/device/stream", "/api/device/test"} {
		if p == denied || strings.HasPrefix(p, denied+"/") {
			return false
		}
	}
	return true
}

func WriteError(w http.ResponseWriter, status int, text string) {
	writeFailure(w, status, text, false)
}

// WriteUnconfirmed keeps retries bound to the original request. An application
// can also return a definitive failure with the same HTTP status code.
func WriteUnconfirmed(w http.ResponseWriter, status int, text string) {
	writeFailure(w, status, text, true)
}

func writeFailure(w http.ResponseWriter, status int, text string, unconfirmed bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error       string `json:"error"`
		Unconfirmed bool   `json:"unconfirmed,omitempty"`
	}{text, unconfirmed})
}

// Proxy uses a host-supplied transport. Its destination is never a URL or
// credential supplied by the browser. Only API headers cross this boundary.
func Proxy(tr http.RoundTripper, onError func(http.ResponseWriter, *http.Request, error)) http.Handler {
	proxy := &httputil.ReverseProxy{
		Transport: &listTransport{RoundTripper: tr},
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "http", "desktop", "desktop"
			p.Out.Header = selectHeaders(p.Out.Header,
				"Accept", "Content-Type", "Range", "If-Range", "If-None-Match", "If-Modified-Since",
				"Idempotency-Key", "Last-Event-ID", "X-Lifeagent-Admin", "X-Lifeagent-Fingerprint", "X-Outside-Lease")
			p.Out.Trailer = nil
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != http.StatusNotModified {
				return errors.New("工作台没有返回所需的内容")
			}
			resp.Header = selectHeaders(resp.Header, "Content-Type", "Content-Length", "Content-Disposition",
				"Accept-Ranges", "Content-Range", "ETag", "Last-Modified", "Retry-After", "Idempotent-Replayed")
			resp.Trailer = nil
			resp.Header.Set("Cache-Control", "no-store")
			resp.Header.Set("X-Content-Type-Options", "nosniff")
			resp.Header.Set("Cross-Origin-Resource-Policy", "same-origin")
			resp.Header.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
			return nil
		},
		ErrorHandler: onError,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A reused connection can stall even when a fresh probe reports
		// offline. Bound short interactive requests on both hops without
		// cutting off streams, downloads or project preparation.
		p := r.URL.EscapedPath()
		if _, endpoint, scoped := Parse(r.URL); scoped {
			p = endpoint
		}
		if p == "/api/nodes" || p == "/api/tasks" || p == "/api/task-feed" || p == "/api/device/info" || p == "/api/assistant/messages" ||
			strings.HasPrefix(p, "/api/approvals/") || (strings.HasPrefix(p, "/api/tasks/") &&
			(strings.HasSuffix(p, "/input") || strings.HasSuffix(p, "/action") || strings.HasSuffix(p, "/cancel"))) {
			ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
			defer cancel()
			r = r.WithContext(ctx)
		}
		proxy.ServeHTTP(w, r)
	})
}

func selectHeaders(headers http.Header, keys ...string) http.Header {
	result := make(http.Header)
	for _, key := range keys {
		if v := headers.Values(key); len(v) != 0 {
			result[http.CanonicalHeaderKey(key)] = v
		}
	}
	return result
}
