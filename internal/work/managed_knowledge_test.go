package work

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/managed"
)

func TestManagedKnowledgePreviewCommitAndRepeat(t *testing.T) {
	ctx := t.Context()
	m, rt, p := managedSetup(t, managed.Report)
	save := func(k store.Knowledge) store.Knowledge {
		t.Helper()
		got, err := m.store.SaveKnowledge(ctx, k)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	a := save(store.Knowledge{Project: p.Workspace, Kind: "知识", State: "active", Title: "导入文件", Body: "代号青竹"})
	b := save(store.Knowledge{Project: p.Workspace, Kind: "经验", State: "active", Title: "导入文件冲突", Body: "不要附带这一条"})
	c := save(store.Knowledge{Project: p.Workspace, Kind: "知识", State: "active", Title: "发布门槛", Body: "代号玉兰"})
	q := managedBatch(t, m, p, 30)
	q.Demands = append(q.Demands, managed.Demand{Goal: "整理发布门槛", Criteria: "文档同名不覆盖"})
	preview := func() ManagedPreview {
		v, err := m.PreviewManaged(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if preview().Knowledge != nil {
		t.Fatal("legacy clients must opt in")
	}
	q.WithKnowledge = true
	v := preview()
	if len(v.Knowledge) != 2 || len(v.Knowledge[0]) != 2 || len(v.Knowledge[1]) != 1 || v.Knowledge[1][0].ID != c.ID {
		t.Fatalf("demand isolation %v", v.Knowledge)
	}
	q.Fingerprint = v.Fingerprint
	for _, selection := range [][][]string{nil, {{a.ID}}, {{c.ID}, {}}, {{a.ID, a.ID}, {}}, {{}, {b.ID}}} {
		q.Selected = selection
		if _, err := m.StartManaged(ctx, q, managedFixtureKey); !errors.Is(err, managed.ErrKnowledgeChanged) {
			t.Fatal("invalid selection", selection, err)
		}
	}
	q.Selected = [][]string{{a.ID}, {}}
	a.Body = "新版代号松柏"
	a = save(a)
	if _, err := m.StartManaged(ctx, q, managedFixtureKey); err == nil || !strings.Contains(err.Error(), "重新预览") {
		t.Fatal("stale knowledge", err)
	}
	q.Fingerprint = preview().Fingerprint
	cards, err := m.StartManaged(ctx, q, managedFixtureKey)
	if err != nil || len(cards) != 2 {
		t.Fatal(err)
	}
	job, err := m.store.ManagedRun(ctx, cards[1].ID)
	if err != nil || len(job.Knowledge) != 0 {
		t.Fatal("explicitly empty selection", err, job.Knowledge)
	}
	a.State = "archive"
	save(a)
	replay, err := m.StartManaged(ctx, q, managedFixtureKey)
	if err != nil || replay[0].ID != cards[0].ID {
		t.Fatal("replayed after source changed", err)
	}
	base := managedScript(t, p.Mode, false)
	rt.reply = func(s agent.Spec) string {
		selected := !strings.Contains(s.Prompt, "整理发布门槛")
		if strings.Contains(s.Prompt, "新版代号松柏") != selected || strings.Contains(s.Prompt, b.Body) || strings.Contains(s.Prompt, c.Body) {
			t.Errorf("wrong frozen context at %s", s.TaskID)
		}
		return base(s)
	}
	r := managedUntil(t, m, cards[0].ID, managed.Ready)
	if len(r.Knowledge) != 1 || r.Knowledge[0].Updated != a.Updated {
		t.Fatal(r.Knowledge)
	}
	r, err = m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Revision: r.Revision, Version: r.Head})
	if err != nil || r.NextAt == 0 {
		t.Fatal(err)
	}
	if err := m.repeatManaged(ctx, &r, time.UnixMilli(r.NextAt)); err != nil || !r.SchedulePaused || r.Superseded != "" {
		t.Fatal("archived knowledge re-used", r.Problem, err)
	}
}
