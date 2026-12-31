package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/yintamaa/life-agent/pkg/listsync"
)

// Only finite workbench JSON reads use this path. Keep event streams,
// range responses, downloads and writes on their original transports.
func acceptsGzip(h http.Header) bool {
	wildcard := false
	for _, line := range h.Values("Accept-Encoding") {
		for part := range strings.SplitSeq(line, ",") {
			coding, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil {
				continue
			}
			allowed := true
			if raw, ok := params["q"]; ok {
				q, err := strconv.ParseFloat(raw, 64)
				allowed = err == nil && q > 0 && q <= 1
			}
			switch coding {
			case "gzip":
				return allowed
			case "*":
				wildcard = allowed
			}
		}
	}
	return wildcard
}

func writeReadBody(w http.ResponseWriter, r *http.Request, b []byte) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if len(b) >= 1024 && acceptsGzip(r.Header) {
		var compressed bytes.Buffer
		z := gzip.NewWriter(&compressed)
		_, _ = z.Write(b)
		_ = z.Close()
		if compressed.Len() < len(b) {
			w.Header().Set("Content-Encoding", "gzip")
			b = compressed.Bytes()
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func writeReadJSON(w http.ResponseWriter, r *http.Request, value any) {
	b, err := json.Marshal(value)
	if err != nil {
		writeErr(w, 500, "无法读取工作台数据")
		return
	}
	writeReadBody(w, r, append(b, '\n'))
}

// The phone bridges expose the body and status but not ETag/304. Authorize
// and build the view (including live controls) before comparing its cursor.
func writeSnapshot(w http.ResponseWriter, r *http.Request, value any) {
	q := r.URL.Query()
	if q.Get("sync") != "1" {
		writeReadJSON(w, r, value)
		return
	}
	b, err := json.Marshal(value)
	if err != nil {
		writeErr(w, 500, "无法读取工作台数据")
		return
	}
	sum := sha256.Sum256(b)
	cursor := base64.RawURLEncoding.EncodeToString(sum[:])
	if q.Get("cursor") == cursor {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeReadJSON(w, r, struct {
		Cursor string          `json:"cursor"`
		Value  json.RawMessage `json:"value"`
	}{cursor, b})
}

func writeList[T any](w http.ResponseWriter, r *http.Request, h *listsync.History, rows []T) {
	delta, err := listsync.Diff(h, r.URL.Query().Get("cursor"), rows)
	if err != nil {
		writeErr(w, 500, "无法读取会话列表")
		return
	}
	if delta == nil {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeReadJSON(w, r, delta)
}

func (s *Server) taskFeed(w http.ResponseWriter, r *http.Request) {
	if !s.workOK(w) {
		return
	}
	rows, err := s.Store.TaskFeed(r.Context())
	if err != nil {
		writeErr(w, 500, "读取会话失败，请刷新会话")
		return
	}
	writeList(w, r, &s.tasksHistory, rows)
}
