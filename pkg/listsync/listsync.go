// Package listsync encodes ordered JSON object lists relative to a previous
// response. The caller must authorize and project the current rows first.
package listsync

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"sync"
)

type digest = [sha256.Size]byte

// History is a bounded, in-memory index of row digests, never row contents.
// Its zero value is ready for use. Old or unknown cursors get a full list.
type History struct {
	mu     sync.Mutex
	recent [16]snapshot
	next   int
}

type snapshot struct {
	cursor string
	rows   []digest
}

// Each item is either a JSON object or [start,count] in the base list.
// Runs keep shifts, reordering, removals and changes at a page boundary
// cheap without assuming stable IDs, timestamps or a complete change log.
type Update struct {
	Cursor string `json:"cursor"`
	Base   string `json:"base,omitempty"`
	Items  []any  `json:"items"`
}

// Diff returns nil for an unchanged list. T must encode as a JSON object.
func Diff[T any](h *History, base string, rows []T) (*Update, error) {
	hashes := make([]digest, len(rows))
	sum := sha256.New()
	for i, row := range rows {
		b, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		hashes[i] = sha256.Sum256(b)
		sum.Write(hashes[i][:])
	}
	cursor := base64.RawURLEncoding.EncodeToString(sum.Sum(nil))
	if cursor == base {
		return nil, nil
	}
	previous := h.record(base, snapshot{cursor, hashes})
	out := &Update{Cursor: cursor, Items: make([]any, 0)}
	index := make(map[digest]int, len(previous))
	for i, key := range previous {
		index[key] = i
	}
	for i := 0; i < len(rows); {
		start, ok := index[hashes[i]]
		if !ok {
			out.Items = append(out.Items, rows[i])
			i++
			continue
		}
		count := 1
		for i+count < len(rows) && start+count < len(previous) && hashes[i+count] == previous[start+count] {
			count++
		}
		out.Base = base
		out.Items = append(out.Items, [2]int{start, count})
		i += count
	}
	return out, nil
}

func (h *History) record(base string, current snapshot) []digest {
	h.mu.Lock()
	defer h.mu.Unlock()
	var previous []digest
	known := false
	for _, s := range h.recent {
		if s.cursor == base {
			previous = s.rows
		}
		known = known || s.cursor == current.cursor
	}
	// At most 4 MiB per history. Larger lists still support unchanged reads.
	if !known && len(current.rows) <= 8192 {
		h.recent[h.next] = current
		h.next = (h.next + 1) % len(h.recent)
	}
	return previous
}
