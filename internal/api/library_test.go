package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	kb "github.com/yintamaa/life-agent/internal/knowledge"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/memory"
)

func TestLibraryAPI(t *testing.T) {
	s, db, _ := setup(t)
	h := s.Handler()
	add := func(ip string, admin bool) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/library/add", strings.NewReader(`{"link":"https://example.org/design.md","project":"Test"}`))
		r.RemoteAddr = ip + ":1234"
		if admin {
			r.Header.Set("X-Lifeagent-Admin", "1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if add("192.0.2.1", true) != 403 || add("127.0.0.1", false) != 403 || add("127.0.0.1", true) != 200 {
		t.Fatal("local management gate")
	}
	ctx := context.Background()
	links, err := db.Links(ctx)
	if err != nil || len(links) != 1 {
		t.Fatal(err)
	}
	if err = db.PublishLink(ctx, links[0], kb.Snapshot{Documents: []kb.Document{{Text: "# Details\nalpha\n# Rules\nbeta"}}}, nil); err != nil {
		t.Fatal(err)
	}
	w := do(h, "GET", "/api/library?q=beta", "", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "alpha") || !strings.Contains(w.Body.String(), `"total":1`) {
		t.Fatal(w.Code, w.Body)
	}
}

func TestCataloguePendingCountAfterLastAdoption(t *testing.T) {
	s, db, _ := setup(t)
	h, ctx := s.Handler(), t.Context()
	now := time.Now()
	task := store.Task{ID: "local", Status: store.TaskIdle, Team: &store.Team{Role: store.TeamMain}}
	if err := db.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AppendTaskEvent(ctx, task.ID, "user", map[string]string{"text": "请整理插图中的颜色使用规则"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReserveDigest(ctx, "review", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDigest(ctx, "review", `[{"kind":"经验","title":"插图颜色","body":"橙色只用于需要提醒的标记"}]`, true); err != nil {
		t.Fatal(err)
	}
	check := func(pending, active int) {
		t.Helper()
		r := do(h, "GET", "/api/knowledge?state=active&catalog=all", "", nil)
		var result struct {
			Catalog struct {
				Pending *int `json:"pending"`
			} `json:"catalog"`
			Items []store.Article `json:"items"`
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || result.Catalog.Pending == nil ||
			*result.Catalog.Pending != pending || len(result.Items) != active {
			t.Fatal(r.Code, r.Body)
		}
	}
	check(1, 0)
	rows, err := db.Knowledge(ctx, "pending", "")
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	rows[0].State = "active"
	if _, err = db.SaveKnowledge(ctx, rows[0]); err != nil {
		t.Fatal(err)
	}
	check(0, 1)
}

func TestKnowledgeCatalogueIsNotAnAICollection(t *testing.T) {
	s, db, _ := setup(t)
	h, ctx := s.Handler(), t.Context()
	note := store.Knowledge{Title: "First", Project: "docs", Kind: "知识", State: "active", Body: "identical body", Source: "edition one"}
	a, err := db.SaveKnowledge(ctx, note)
	if err != nil {
		t.Fatal(err)
	}
	note.Title, note.Source = "Second", "edition two"
	b, err := db.SaveKnowledge(ctx, note)
	if err != nil {
		t.Fatal(err)
	}
	d := store.LibrarySource{Project: "docs", Link: "https://example.org/guide"}
	d.ID, err = db.AddLink(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.PublishLink(ctx, d, kb.Snapshot{Documents: []kb.Document{{Title: "Rules", Text: "external note"}}}, nil); err != nil {
		t.Fatal(err)
	}
	learn, ok := memory.Capture("以后周报写两段", memory.Workspace{}, true)
	if !ok {
		t.Fatal("fixture")
	}
	r, err := db.Learn(ctx, "local", learn)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, want int) []store.Article {
		t.Helper()
		res := do(h, "GET", path, "", nil)
		var page struct {
			Items []store.Article `json:"items"`
		}
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Items) != want {
			t.Fatal(path, res.Code, res.Body.String())
		}
		return page.Items
	}
	saved := get("/api/knowledge?state=active&catalog=saved", 2)
	if saved[0].ID == saved[1].ID || saved[0].ID != a.ID && saved[0].ID != b.ID {
		t.Fatal(saved)
	}
	get("/api/knowledge?catalog=all", 4)
	get("/api/knowledge?catalog=all&project=docs&project_only=1", 3)
	get("/api/knowledge?catalog=all&project_only=1", 1)
	get("/api/knowledge?catalog=all&q=example.org", 1)
	if got := get("/api/knowledge?catalog=saved&q=edition+two", 1); got[0].ID != b.ID {
		t.Fatal(got)
	}
	get("/api/knowledge?catalog=all&source="+d.ID, 1)
	get("/api/knowledge?catalog=linked", 1)
	if got := get("/api/knowledge?catalog=learned", 1)[0]; got.ID != r.ID || !got.Automatic {
		t.Fatal(got)
	}
	get("/api/knowledge?catalog=all&tab=preferences", 1)
	get("/api/knowledge?catalog=all&item="+a.ID, 1)
	get("/api/knowledge?catalog=all&state=archive", 0)
	get("/api/knowledge", 3)
	get("/api/library", 2)
	groups, err := db.Collections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		for _, batch := range g.Batches() {
			if strings.Contains(batch.Input, "周报") {
				t.Fatal("learned rule reached AI summary")
			}
		}
	}
}
