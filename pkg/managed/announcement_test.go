package managed

import (
	"strings"
	"testing"
)

func TestVersionedReleaseNoteIsNotAnInstruction(t *testing.T) {
	regular := Reference{Origin: "linked", Source: "repo docs/reference.rst", Text: "current contract"}
	for _, source := range []string{
		"repo doc/en/announce/release-2.9.1.rst",
		"repo doc/en/announce/release-8.0.0rc2.rst",
		`repo docs\RELEASE-v2.12.md`,
		"repo docs/release-notes-1.3.0-beta.1.txt",
		"CHANGELOG-1.4.2.md（续 2）",
	} {
		old := Reference{Origin: "linked", Source: source, Text: "historical proposal"}
		p := Project{Mode: Git}
		refs := p.References([]Reference{old, {Origin: "linked", Source: "repo CHANGELOG.md", Text: "another historical note"}, regular})
		if len(refs) != 2 || !refs[0].DevelopmentOnly || refs[1] != regular {
			t.Errorf("unexpected preview %s: %#v", source, refs)
		}
		// Old saved previews do not have a development-only flag.
		for _, kind := range []string{Plan, Execute, Test, ControlTest, Review} {
			r := Run{Project: p, Knowledge: []Reference{old, regular}, Steps: []Step{{Kind: kind}}}
			if q := r.Prompt(); strings.Contains(q, old.Text) != (kind != Plan && kind != Review) || !strings.Contains(q, regular.Text) {
				t.Errorf("%s: %s", source, kind)
			}
		}
		old.Title, old.Source = source, "shortened"
		if !old.releaseNote() {
			t.Errorf("truncated source: %s", source)
		}
		old.Origin = "saved"
		if old.releaseNote() {
			t.Error("changed manually chosen references")
		}
	}
	for _, source := range []string{"release-checklist.md", "guide/release-2.1-api.md", "doc/en/announce/sprint2016.rst", "docs/release-approval.md", "repo src/release.go", "myrelease-2.1.md", "release-3.1.md.example"} {
		if (Reference{Origin: "linked", Source: source}).releaseNote() {
			t.Errorf("incorrectly treated %q as release history", source)
		}
	}
}
