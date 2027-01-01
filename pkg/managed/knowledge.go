package managed

import (
	"encoding/json"
	"errors"
	"strings"
)

// Reference is the exact excerpt shown in preview and retained with the
// assignment. The host owns retrieval and provenance. Nothing is fetched
// from a URL or expanded from model output during a run.
type Reference struct {
	ID              string `json:"id"`
	Updated         int64  `json:"updated"`
	Origin          string `json:"origin"` // workspace, saved, linked
	DevelopmentOnly bool   `json:"development_only,omitempty"`
	Title           string `json:"title"`
	Source          string `json:"source"`
	Text            string `json:"text"`
}

var ErrKnowledgeChanged = errors.New("需求、项目、知识或基线已变化，请重新预览并确认引用")

// References limits each demand independently. Prefer the already shared
// copy over a same-tag copy and avoid repeating the fixed project notes.
func References(background string, candidates []Reference) []Reference {
	out := []Reference{}
	compact := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	background = compact(background)
	seen := map[string]bool{}
	budget := 6000 - 2 // JSON array brackets
	for _, item := range candidates {
		if strings.Contains(background, compact(item.Text)) {
			continue
		}
		item.Title = Short(item.Title, 100)
		item.Source = Short(item.Source, 300)
		item.Text = Short(item.Text, 650)
		key := compact(item.Text)
		if seen[key] {
			continue
		}
		b, _ := json.Marshal(item)
		if len(b)+1 > budget {
			continue
		}
		budget -= len(b) + 1
		seen[key] = true
		out = append(out, item)
		if len(out) == 5 {
			break
		}
	}
	return out
}

// SelectReferences accepts only IDs from this demand's verified preview.
// Maintain the server's order even when boxes were toggled out of order.
func SelectReferences(offered []Reference, ids []string) ([]Reference, error) {
	want := make(map[string]bool)
	for _, id := range ids {
		want[id] = true
	}
	var out []Reference
	for _, item := range offered {
		if want[item.ID] {
			out = append(out, item)
		}
	}
	if len(out) != len(ids) {
		return nil, ErrKnowledgeChanged
	}
	return out, nil
}
