package workbench

import (
	"bytes"
	"io"
	"net/http"
	"sync"
)

// Join only overlapping list reads on the same desktop proxy. LocalPanel
// still checks each tab. A scoped URI includes the selected Hub and the
// exact base cursor. Neither a completed read nor a write is cached.
type listTransport struct {
	http.RoundTripper
	mu     sync.Mutex
	active map[string]*listRead
}

type listRead struct {
	done     chan struct{}
	response *http.Response
	body     []byte
}

func (tr *listTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	_, p, scoped := Parse(r.URL)
	if !scoped || r.Method != http.MethodGet || r.Body != nil || r.URL.Query().Get("sync") != "1" ||
		(p != "/api/task-feed" && p != "/api/outside" && p != "/api/nodes") {
		return tr.RoundTripper.RoundTrip(r)
	}
	// Run after Rewrite, so the set of forwarded headers is known.
	for name := range r.Header {
		if name != "Accept" && name != "User-Agent" {
			return tr.RoundTripper.RoundTrip(r)
		}
	}
	key := r.URL.RequestURI() + "\n" + r.Header.Get("Accept") + "\n" + r.Header.Get("User-Agent")
	tr.mu.Lock()
	if f := tr.active[key]; f != nil {
		tr.mu.Unlock()
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-f.done:
			if f.response == nil {
				// The other tab left, or its response could not be shared.
				return tr.RoundTripper.RoundTrip(r)
			}
			copy := *f.response
			copy.Request = r
			copy.Header = f.response.Header.Clone()
			copy.Body = io.NopCloser(bytes.NewReader(f.body))
			return &copy, nil
		}
	}
	f := &listRead{done: make(chan struct{})}
	if tr.active == nil {
		tr.active = make(map[string]*listRead)
	}
	tr.active[key] = f
	tr.mu.Unlock()
	defer func() {
		tr.mu.Lock()
		delete(tr.active, key)
		close(f.done)
		tr.mu.Unlock()
	}()
	resp, err := tr.RoundTripper.RoundTrip(r)
	const limit = 4 << 20
	if err != nil || (resp.StatusCode != 200 && resp.StatusCode != 204) || resp.ContentLength > limit {
		return resp, err
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		resp.Body.Close()
		return nil, err
	}
	if len(b) > limit {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(b), resp.Body), resp.Body}
		return resp, nil
	}
	resp.Body.Close()
	saved := *resp
	saved.Header = resp.Header.Clone()
	f.response = &saved
	f.body = b
	resp.Body = io.NopCloser(bytes.NewReader(b))
	return resp, nil
}
