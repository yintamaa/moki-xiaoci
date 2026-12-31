package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	kb "github.com/yintamaa/life-agent/internal/knowledge"
	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/memory"
)

func TestManagedKnowledgeScopeAndSource(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{ID: "demo", Name: "display", Target: managed.Target{Node: "mac", Workspace: "repo", Path: "/a/repo"}}
	if err := s.SaveManagedProject(ctx, &p); err != nil {
		t.Fatal(err)
	}
	ws := memory.NewWorkspace("mac", "repo", "/a/repo")
	learn(t, s, "#repo 以后周报写两段", ws, true)
	learn(t, s, "#repo 以后周报写三段", memory.NewWorkspace("mac", "repo", "/b/repo"), true)
	learn(t, s, "#repo 以后周报写四段", memory.NewWorkspace("other", "repo", "/a/repo"), true)
	learn(t, s, "#repo 以后周报写五段", memory.NewWorkspace("mac", "other", "/a/other"), true)
	for _, k := range []Knowledge{
		{Project: "repo", Title: "周报口径", Body: "注明来源", Kind: "知识", State: "active"},
		{Project: "repo", Title: "周报细节", Body: "同名私人偏好", Kind: "偏好", State: "active"},
		{Project: "repo", Title: "周报日期", Body: "过期", Kind: "知识", State: "archive"},
		{Project: "display", Title: "周报规则", Body: "仅显示名", Kind: "知识", State: "active"},
		{Project: "repo", Title: "配置", Body: "无关条目", Kind: "知识", State: "active"},
		{Title: "周报规则", Body: "全局", Kind: "知识", State: "active"},
	} {
		if _, err := s.SaveKnowledge(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	src := LibrarySource{Project: "repo", Link: "https://example.org/guide"}
	id, err := s.AddLink(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	src.ID = id
	if err := s.PublishLink(ctx, src, kb.Snapshot{Documents: []kb.Document{{Title: "规范", Text: "周报示例，仅作参考"}}}, nil); err != nil {
		t.Fatal(err)
	}
	d := managed.Demand{Goal: "编写周报", Criteria: "核对来源"}
	get := func(d managed.Demand) []managed.Reference {
		t.Helper()
		got, err := s.ManagedKnowledge(ctx, p, d)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	refs := get(d)
	if len(refs) != 3 || refs[0].Origin != "workspace" || !strings.Contains(refs[0].Text, "两段") {
		t.Fatalf("wrong scope %+v", refs)
	}
	origins := map[string]managed.Reference{}
	for _, ref := range refs {
		origins[ref.Origin] = ref
	}
	if origins["saved"].Text != "注明来源" || !strings.Contains(origins["linked"].Source, src.Link) {
		t.Fatal(refs)
	}
	for _, goal := range []string{"#other 编写周报", "编写周报，本次不用记忆", "编写周报，不要参考知识库"} {
		if hits := get(managed.Demand{Goal: goal}); len(hits) != 0 {
			t.Fatal(goal, hits)
		}
	}
	if err := s.LinkAction(ctx, id, "pause"); err != nil {
		t.Fatal(err)
	}
	if hits := get(d); len(hits) != 2 {
		t.Fatal(hits)
	}
	r := managed.New("job", p, d, time.Now())
	r.Knowledge = refs
	if _, err := s.StartManaged(ctx, "key", "hash", []managed.Run{r}, nil); !errors.Is(err, managed.ErrKnowledgeChanged) {
		t.Fatalf("paused before commit %v", err)
	}
	if err := s.LinkAction(ctx, id, "sync"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartManaged(ctx, "key", "hash", []managed.Run{r}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkAction(ctx, id, "remove"); err != nil || len(get(d)) != 2 {
		t.Fatal(err)
	}
}

func TestManagedKnowledgeLongCriteriaAndTail(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Target: managed.Target{Node: "node", Workspace: "repo", Path: "/path"}}
	k := Knowledge{Project: "repo", Kind: "知识", Title: "长文档", Body: strings.Repeat("白", 2100) + "孔雀只保留原件", State: "active"}
	if _, err := s.SaveKnowledge(ctx, k); err != nil {
		t.Fatal(err)
	}
	got, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: strings.Repeat("蓝", 300), Criteria: "核对孔雀"})
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Text, "只保留原件") {
		t.Fatal(got, err)
	}
}
