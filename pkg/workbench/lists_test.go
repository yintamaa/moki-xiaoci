package workbench

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestSharedListReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		allow := make(chan struct{})
		proxy := Proxy(transportFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			<-allow
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(r.URL.RequestURI()))}, nil
		}), nil)
		a, b := Remote("a", "", false).Href, Remote("b", "", false).Href
		task := a + "api/task-feed?sync=1&cursor=first"
		type request struct{ method, path string }
		var reqs []request
		for _, r := range []request{{"GET", task}, {"GET", a + "api/outside?sync=1"}, {"GET", b + "api/task-feed?sync=1&cursor=first"}, {"GET", task + "2"}, {"GET", a + "api/nodes?sync=1"}} {
			reqs = append(reqs, r, r)
		}
		for _, r := range []request{{"POST", task}, {"GET", a + "api/events"}, {"GET", a + "api/tasks/task?sync=1"}, {"GET", a + "api/outside"}} {
			reqs = append(reqs, r, r)
		}
		done := make(chan bool, len(reqs))
		for _, r := range reqs {
			go func() {
				w := httptest.NewRecorder()
				proxy.ServeHTTP(w, httptest.NewRequest(r.method, r.path, nil))
				done <- w.Code == 200 && w.Body.String() == r.path
			}()
		}
		synctest.Wait()
		if calls.Load() != 13 {
			t.Errorf("got %d calls, want 5 list requests and 8 unshared", calls.Load())
		}
		close(allow)
		for range reqs {
			if !<-done {
				t.Fatal("mixed responses")
			}
		}
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, httptest.NewRequest("GET", task, nil))
		if calls.Load() != 14 || w.Body.String() != task {
			t.Error("completed request was reused")
		}
	})
}

func TestListFollowerCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := Remote("a", "", false).Href + "api/task-feed?sync=1"
		var calls atomic.Int32
		allow := make(chan struct{})
		tr := &listTransport{RoundTripper: transportFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-allow:
				return &http.Response{StatusCode: 204, Header: make(http.Header), Body: http.NoBody}, nil
			}
		})}
		run := func(ctx context.Context) <-chan error {
			result := make(chan error, 1)
			go func() {
				req, _ := http.NewRequestWithContext(ctx, "GET", path, nil)
				res, err := tr.RoundTrip(req)
				if err == nil {
					res.Body.Close()
				}
				result <- err
			}()
			synctest.Wait()
			return result
		}
		ctx, cancel := context.WithCancel(t.Context())
		first := run(ctx)
		other, leave := context.WithCancel(t.Context())
		second := run(other)
		third := run(t.Context())
		leave()
		if err := <-second; err != context.Canceled || calls.Load() != 1 {
			t.Fatal(err, calls.Load())
		}
		cancel()
		if err := <-first; err != context.Canceled {
			t.Fatal(err)
		}
		close(allow)
		if err := <-third; err != nil || calls.Load() != 2 {
			t.Fatal(err, calls.Load())
		}
	})
}
