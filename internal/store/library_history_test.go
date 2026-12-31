package store

import (
	"testing"
	"time"

	kb "github.com/yintamaa/life-agent/internal/knowledge"
)

func TestHistoryRevocationWinsOverOldFetch(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	id, err := s.AddLink(ctx, LibrarySource{Kind: "git", Link: "https://github.com/example/demo", Project: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	next := func(kind string) LibrarySource {
		t.Helper()
		d, err := s.NextLink(ctx, time.Now())
		if err != nil || d.ID != id || d.Kind != kind {
			t.Fatal(err, d)
		}
		return d
	}
	first := next("git")
	if err = s.SetGitHistory(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	current := next(kb.GitHistory)
	publish := func(d LibrarySource) {
		t.Helper()
		snap := kb.Snapshot{Documents: []kb.Document{{Path: "(history)/abc", Title: "Fixed", Text: "regression evidence"}, {Path: "README.md", Title: "Docs", Text: "ordinary guide"}}}
		if err := s.PublishLink(ctx, d, snap, nil); err != nil {
			t.Fatal(err)
		}
	}
	publish(first)
	current = next(kb.GitHistory)
	publish(current)
	check := func(kind string, parts int) {
		t.Helper()
		got, err := s.Links(ctx)
		if err != nil || len(got) != 1 || got[0].Kind != kind || got[0].Parts != parts {
			t.Fatal(err, got)
		}
	}
	check(kb.GitHistory, 2)
	if err = s.LinkAction(ctx, id, "pause"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetGitHistory(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err = s.SetGitHistory(ctx, id, true); err == nil {
		t.Fatal("silently enabled a paused subscription")
	}
	if err = s.LinkAction(ctx, id, "sync"); err != nil {
		t.Fatal(err)
	}
	publish(current)
	check("git", 1)
	next("git")
	if enabled, err := s.LinkEnabled(ctx, current); err != nil || enabled {
		t.Fatal(err, enabled)
	}
}
