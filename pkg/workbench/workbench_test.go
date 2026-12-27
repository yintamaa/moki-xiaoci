package workbench

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestScopeBoundToPeer(t *testing.T) {
	a := Remote("pair-key-1", "Study", false)
	b := Remote("pair-key-1", "Office", true)
	c := Remote("pair-key-2", "Study", false)
	if len(a.Scope) != 32 || a.Scope != b.Scope || a.Href == c.Href || !b.TasksOnly ||
		a.Href != "/desk/"+a.Scope+"/" || strings.Contains(a.Href, "pair-key") {
		t.Fatalf("identity depends on a label or mode: %#v, %#v, %#v", a, b, c)
	}
	for _, test := range []struct {
		target, want string
	}{
		{a.Href, "/"},
		{a.Href + "api/conversations/a%2Fb/messages?limit=1", "/api/conversations/a%2Fb/messages"},
		{"/desk/" + strings.ToUpper(a.Scope) + "/api/tasks", ""},
		{"/desk/" + a.Scope, ""},
		{"/desk/" + a.Scope[:31] + "/", ""},
		{"/desk/" + a.Scope + "a/", ""},
		{"/desk/" + strings.Repeat("z", 32) + "/", ""},
		{"/desk%2F" + a.Scope + "/", ""},
		{"/api/tasks", ""},
	} {
		u, err := url.Parse(test.target)
		if err != nil {
			t.Fatal(err)
		}
		scope, endpoint, ok := Parse(u)
		if ok != (test.want != "") || (ok && scope != a.Scope) || endpoint != test.want {
			t.Errorf("Parse(%s) = %s, %s, %t", test.target, scope, endpoint, ok)
		}
	}
}

func TestAPIPaths(t *testing.T) {
	for _, p := range []string{"/api/nodes", "/api/device/info", "/api/events?after=42",
		"/api/conversations/https%3A%2F%2Fexample.org%2Fa%2Fb/messages", "/api/projects/%2Fvar%2Fsrc",
		"/api/workspaces?path=%2Fvar%2Fsrc", "/api/tasks/special%3Fname"} {
		u, err := url.ParseRequestURI(p)
		if err != nil || !AllowedAPI(u) {
			t.Errorf("valid route unavailable: %q", p)
		}
	}
	for _, p := range []string{"//api/nodes", "/api", "/api/", "/api//tasks", "/api/./tasks", "/api/%2E%2e/pairing",
		"/api/node", "/api/pairing", "/api/pairing/foo", "/api/%70airing", "/api/this-node",
		"/api/desktop-workspace", "/api/device/connect", "/api/device/test", "/api/device/ingest",
		"/api/device/stream", "/api/push/subscribe", "/api/dev/hooks/team/name", "/api/tasks?access_token=value",
		"/api/tasks%00", "/api/tasks%5C", "/api%2ftasks", "/link/phone", "/pairing", "/sw.js"} {
		u, err := url.ParseRequestURI(p)
		if err == nil && AllowedAPI(u) {
			t.Errorf("route should stay local: %q", p)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestForwardOnlyWorkbenchHeaders(t *testing.T) {
	body := []byte{0, 23, 180, 255}
	req := httptest.NewRequest("POST", "/api/projects/study%2Fexample?path=a%2Fb", bytes.NewReader(body))
	for k, v := range map[string]string{
		"Cookie": "local=1", "Authorization": "local", "Origin": "http://localhost", "Referer": "http://localhost/",
		"X-Lifeagent-Admin": "1", "Idempotency-Key": "idem", "X-Outside-Lease": "window", "Last-Event-ID": "event",
		"X-Lifeagent-Fingerprint": "upload", "Content-Type": "application/octet-stream", "Range": "bytes=0-3",
		"X-Forwarded-For": "local",
	} {
		req.Header.Set(k, v)
	}
	tr := transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Host != "desktop" || r.URL.Host != "desktop" || r.URL.Scheme != "http" || r.URL.RequestURI() != req.URL.RequestURI() {
			t.Errorf("unexpected upstream: %s, %s", r.Host, r.URL)
		}
		for _, k := range []string{"Cookie", "Authorization", "Origin", "Referer", "X-Forwarded-For"} {
			if r.Header.Get(k) != "" {
				t.Errorf("%s passed to another computer", k)
			}
		}
		for _, k := range []string{"Idempotency-Key", "Content-Type", "Range", "Last-Event-ID", "X-Lifeagent-Admin", "X-Lifeagent-Fingerprint", "X-Outside-Lease"} {
			if r.Header.Get(k) != req.Header.Get(k) {
				t.Errorf("lost %s", k)
			}
		}
		b, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(b, body) {
			t.Error("upload changed")
		}
		h := make(http.Header)
		h.Set("Set-Cookie", "remote=value")
		h.Set("Location", "/api/pairing")
		h.Set("Content-Range", "bytes 0-3/100")
		h.Set("Content-Disposition", "attachment")
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Etag", "test-etag")
		return &http.Response{StatusCode: 206, Header: h, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	w := httptest.NewRecorder()
	Proxy(tr, nil).ServeHTTP(w, req)
	if w.Code != 206 || !bytes.Equal(w.Body.Bytes(), body) {
		t.Fatalf("download changed: %d", w.Code)
	}
	for _, k := range []string{"Set-Cookie", "Location"} {
		if w.Header().Get(k) != "" {
			t.Errorf("unexpected response header %s", k)
		}
	}
	for _, k := range []string{"Content-Range", "Content-Disposition", "Content-Type", "Etag", "Content-Security-Policy", "X-Content-Type-Options"} {
		if w.Header().Get(k) == "" {
			t.Errorf("lost response header %s", k)
		}
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("browser may cache private data")
	}
}

func TestUnchangedRepresentationAndNoRedirect(t *testing.T) {
	for _, status := range []int{200, 204, 301, 302, 304, 307, 308, 403, 409, 429, 503} {
		tr := transportFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Location": {"/api/pairing"}}, Body: http.NoBody}, nil
		})
		w := httptest.NewRecorder()
		Proxy(tr, func(w http.ResponseWriter, _ *http.Request, err error) {
			WriteError(w, 502, err.Error())
		}).ServeHTTP(w, httptest.NewRequest("GET", "/api/events", nil))
		want := status
		if status/100 == 3 && status != 304 {
			want = 502
		}
		if w.Code != want || w.Header().Get("Location") != "" {
			t.Errorf("status %d => %d, location=%s", status, w.Code, w.Header().Get("Location"))
		}
	}
}
