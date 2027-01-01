package node

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yintamaa/life-agent/internal/node/agyacp"
)

// A discovery failure for an unrelated window must not drop a live ACP
// connection. The check before an actual write remains independent.
func TestAgyConnectedDuringUncertainDiscovery(t *testing.T) {
	d := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(d, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE conversation_summaries(conversation_id TEXT,title TEXT,workspace_uris TEXT,last_modified_time TEXT,parent_conversation_id TEXT,nesting_depth INTEGER)"); err != nil {
		t.Fatal(err)
	}
	add := func(id string) {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES(?,'name','["file:///app"]','2026-12-01T00:00:00Z','',0)`, id); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d, "conversations", id+".db"), "")
		writeFile(t, filepath.Join(d, "brain", id, ".system_generated", "logs", "transcript.jsonl"), "{}\n")
	}
	add(sidWork)
	s := outsideScanner{agyDir: d, control: true, sums: map[string]*outsideSum{}}
	done := make(chan struct{})
	observed := map[string]*joinedSession{"agy:" + sidWork: {agy: &agyacp.Client{}, done: done}}
	var probes []string
	unavailable := func(_ context.Context, files []string, pid int) (map[string]int, error) {
		probes = append(probes, files...)
		return nil, context.DeadlineExceeded
	}
	s.held = unavailable
	scan := func(want int) {
		t.Helper()
		probes = nil
		live, stopped := s.scanAgy(t.Context(), map[string]outsideFile{}, observed)
		if len(live) != want || len(stopped) > 0 {
			t.Fatalf("got %d live %d stopped, wanted %d live", len(live), len(stopped), want)
		}
		if want == 1 && (live[0].SessionID != sidWork || live[0].Control == nil || live[0].Control.Channel != agyChannel) {
			t.Fatal("wrong channel")
		}
	}
	scan(1)
	if len(probes) != 0 {
		t.Error("redundant probe for open connection")
	}
	add(sidIdle)
	scan(1)
	if len(probes) != 1 || !strings.HasSuffix(probes[0], sidIdle+".db") {
		t.Error("unknown owners must remain unknown", len(probes))
	}
	s.held = func(_ context.Context, files []string, pid int) (map[string]int, error) {
		close(done)
		return nil, nil
	}
	scan(0)
	s.held = unavailable
	scan(0)
	if len(probes) != 2 {
		t.Error("closed channel reused")
	}
	s.held = func(context.Context, []string, int) (map[string]int, error) {
		return map[string]int{sidIdle + ".db": 123}, nil
	}
	live, _ := s.scanAgy(t.Context(), map[string]outsideFile{}, observed)
	if len(live) != 1 || live[0].SessionID != sidIdle {
		t.Fatal("normal owner check did not resume")
	}
}
