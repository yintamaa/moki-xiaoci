package managed

import (
	"encoding/json"
	"errors"
	"regexp"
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

// Release notes can contain suggested solutions even when a user has only
// subscribed to the current checkout. Match document names, not prose.
var releasePath = regexp.MustCompile(`(?i)(?:^|[ /\\])(?:` +
	`(?:changes?|changelogs?|newsfragments|releases|release[-_ ]?notes?)[/\\]|` +
	`(?:changes?|changelogs?|history|news|releases|release[-_ ]?notes?|更新日志|版本记录|发布说明|` +
	// Some projects put versioned announcements next to current manuals.
	`(?:release(?:[-_ ]?notes?)?|changelog)[-_ ]v?\d+(?:\.\d+)+(?:[-.]?(?:alpha|beta|rc)[.-]?\d*)?` +
	`)\.(?:mdx?|rst|txt|adoc)(?:$|[\s（#]))`)

func (r Reference) releaseNote() bool {
	return r.Origin == "linked" && (releasePath.MatchString(r.Source) || releasePath.MatchString(r.Title))
}

// Check the provenance as well as the flag for jobs created before the
// development-only distinction was added.
func (r Reference) developmentMaterial() bool {
	return r.DevelopmentOnly || r.Origin == "workspace" && r.Source == "项目经验" ||
		r.Origin == "linked" && (strings.Contains(r.Source, " (history)/") || r.releaseNote())
}

// References applies the project's audience before allocating the excerpt
// budget. Reports can be about the release history itself.
func (p Project) References(candidates []Reference) []Reference {
	return references(p.Memory, candidates, p.Mode == Git)
}

// References limits each demand independently. Prefer the already shared
// copy over a same-tag copy and avoid repeating the fixed project notes.
func References(background string, candidates []Reference) []Reference {
	return references(background, candidates, false)
}

func references(background string, candidates []Reference, git bool) []Reference {
	out := []Reference{}
	compact := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	background = compact(background)
	seen := map[string]bool{}
	hasRelease := false
	budget := 6000 - 2 // JSON array brackets
	for _, item := range candidates {
		if strings.Contains(background, compact(item.Text)) {
			continue
		}
		release := git && item.releaseNote()
		if release && hasRelease {
			continue
		}
		if release {
			item.DevelopmentOnly = true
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
		hasRelease = hasRelease || release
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
