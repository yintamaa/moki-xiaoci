//go:build mobiletest

package pairlink

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/managed"
)

// Only for the temporary phone simulator. Use real persisted transitions but
// no live model, project access, scheduler or management grants.
func managedPhoneSample(t *testing.T, ctx context.Context, db *store.Store, dir string) {
	t.Helper()
	p := managed.Project{ID: "fixture-project", Name: "相册样例", Target: managed.Target{Node: "simulator", Workspace: "sample", Path: dir}, Mode: managed.Report, Worker: "codex", Reviewer: "codex", Memory: "保留原图"}
	must(t, db.SaveManagedProject(ctx, &p))
	now := time.Now()
	d := managed.Demand{Title: "同名照片验收样例", Goal: "记录样例照片", Criteria: "核对文件名和格式", Minutes: 15}
	r := managed.New("fixture-job", p, d, now)
	note, err := db.SaveKnowledge(ctx, store.Knowledge{Title: "照片格式说明", Body: "图片格式以文件头为准", Project: p.Workspace, Kind: "知识", State: "active", Source: "相册规范"})
	must(t, err)
	refs, err := db.ManagedKnowledge(ctx, p, d)
	must(t, err)
	r.Knowledge, err = managed.SelectReferences(refs, []string{note.ID})
	must(t, err)
	r.Begin(now, "")
	r.Result(`{"items":[{"title":"检查样例","instruction":"列出样例文件"}]}`, now)
	r.Begin(now, "")
	r.Result("样例为 sample.png，格式为 PNG。", now)
	r.Begin(now, "")
	r.Head = r.ReportVersion()
	r.Step().Version = r.Head
	r.Complete("报告版本已固定", now)
	for _, e := range []string{"文件格式一致", "已核对样例名和文件头"} {
		r.Begin(now, "")
		r.Result(fmt.Sprintf(`{"status":"pass","version":%q,"evidence":%q}`, r.Head, e), now)
	}
	must(t, r.Evidence())
	r.Begin(now, "")
	r.Complete("检查通过", now)
	r.State, r.ReadyAt = managed.Ready, now.UnixMilli()
	rows, err := db.StartManaged(ctx, "sample", "managed", []managed.Run{r}, nil)
	must(t, err)
	if len(rows) != 1 || !rows[0].Reviewed {
		t.Fatal("managed sample unavailable")
	}
	// A past run keeps its confirmed excerpt even after the note disappears.
	must(t, db.DeleteKnowledge(ctx, note.ID, note.Updated))
}
