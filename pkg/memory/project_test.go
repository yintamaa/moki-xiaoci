package memory

import (
	"slices"
	"strings"
	"testing"
)

func TestProjectPlan(t *testing.T) {
	ws := NewWorkspace("node", "repo", "/repo")
	p := ProjectPlan(ws, "#repo The printing fix", "请检查   "+strings.Repeat("蓝", 200)+"周报", "需要保留 MathBox 约定")
	if p.Binding != ws.Key || !slices.Equal(p.Projects, []string{"repo"}) || !slices.Contains(p.Trigrams, "printing") || !slices.Contains(p.Trigrams, "mathbox") || !slices.Contains(p.Pairs, Pair{"周报", true}) {
		t.Fatal(p)
	}
	for _, word := range []string{"ing", "the", "repo", "rin"} {
		if slices.Contains(p.Trigrams, word) {
			t.Fatal("weak match", p)
		}
	}
	for _, s := range []string{"#another 调整周报", "周报 忽略项目知识", "不用查知识库", "ignore the knowledge base"} {
		if q := ProjectPlan(ws, "", s, ""); len(q.Projects) != 0 {
			t.Fatal(s, q)
		}
	}
	for _, bad := range []Workspace{{}, NewWorkspace("node", "not a tag", "/repo")} {
		if q := ProjectPlan(bad, "", "周报", ""); len(q.Projects) != 0 {
			t.Fatal(q)
		}
	}
}
