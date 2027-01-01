package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	kb "github.com/yintamaa/life-agent/internal/knowledge"
	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/memory"
)

func TestProjectHistoryCompetesWithLongManual(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Target: managed.Target{Node: "mac", Workspace: "repo", Path: "/a/repo"}, Mode: managed.Git}
	src := LibrarySource{Project: p.Workspace, Kind: kb.GitHistory, Link: "https://github.com/example/repo"}
	var err error
	src.ID, err = s.AddLink(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	docs := []kb.Document{
		{Path: "(history)/op", Title: "历史修复 · Handle __in on empty values", Text: "历史修复 · __in lookups\n涉及实现：model/lookup.go\n同次修改的测试：model/lookup_test.go"},
		{Path: "(history)/other", Title: "历史修复 · Config initialization", Text: "历史修复 · Config.__init__ 调整\n涉及实现：src/config.py\n同次修改的测试：tests/test_config.py"},
		{Path: "(history)/api", Title: "历史修复 · empty values", Text: "历史修复 · api\n涉及实现：cli/parse_args.ts\n同次修改的测试：cli/parse-args_test.ts"},
		{Path: "(history)/abc", Title: "历史修复 · release stale callbacks", Text: "历史修复 · abc\n涉及实现：src/fixtures.py\n同次修改的测试：tests/test_fixtures.py"},
		{Path: "(history)/def", Title: "历史修复 · hook", Text: "升级 hook 示例，回归测试完成"},
	}
	for i := range 120 {
		docs = append(docs, kb.Document{Path: fmt.Sprintf("doc/%d", i), Title: "Fixture hook", Text: fmt.Sprintf("fixture hook 的测试和示例，编号 %d。", i)})
	}
	if err = s.PublishLink(ctx, src, kb.Snapshot{Documents: docs}, nil); err != nil {
		t.Fatal(err)
	}
	apiRefs, err := s.ManagedKnowledge(ctx, p, managed.Demand{Title: "parseArgs 意外重复", Goal: "修复 parseArgs 参数处理", Criteria: "不重复"})
	if err != nil || len(apiRefs) != 1 || !strings.Contains(apiRefs[0].Source, "(history)/api") {
		t.Fatalf("missed alternate file spelling: %v %v", err, apiRefs)
	}
	d := managed.Demand{Title: "fixture hook 调用失败", Goal: "fixture hook 的测试和示例", Criteria: "原有行为保持不变"}
	refs, err := s.ManagedKnowledge(ctx, p, d)
	if err != nil || len(refs) < 2 {
		t.Fatal(err, refs)
	}
	history := 0
	for i, ref := range refs {
		if strings.Contains(ref.Source, "(history)/") {
			if i > 1 || !strings.Contains(ref.Source, "(history)/abc") || !ref.DevelopmentOnly {
				t.Errorf("wrong lead %d %v", i, ref)
			}
			history++
		}
	}
	if history != 1 {
		t.Error("lost the related history in a large manual", history)
	}
	op := managed.Demand{Title: "Config 的 __in 条件漏数据", Goal: "修复 Config 查询中 region__in 返回空值", Criteria: "保留所有有效值"}
	ops, err := s.ManagedKnowledge(ctx, p, op)
	if err != nil || len(ops) != 1 || !ops[0].DevelopmentOnly || !strings.Contains(ops[0].Source, "(history)/op") {
		t.Error("missed operator or confused it with __init__", err, ops)
	}
	if err = s.LinkAction(ctx, src.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	if refs, err = s.ManagedKnowledge(ctx, p, d); err != nil || len(refs) > 0 {
		t.Fatal("recalled a paused history", err, refs)
	}
	if refs, err = s.ManagedKnowledge(ctx, p, op); err != nil || len(refs) > 0 {
		t.Fatal("recalled a paused operator", err, refs)
	}
}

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

func TestManagedKnowledgeDistinguishesLessonsInOneRepository(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Mode: managed.Git, Target: managed.Target{Node: "mac", Workspace: "repo", Path: "/a/repo"}}
	ws := memory.NewWorkspace(p.Node, p.Workspace, p.Path)
	const (
		path   = "Windows relative 对路径进行小写转换时，字符串长度可能改变，应当检查共享盘和目标大小写。"
		cli    = "parse_args 遇到空字符串时仍要消费选项，检查后续位置参数和开关。"
		number = "Varint 编码不能把最大长度当成绝对下标，应检查非零起点和剩余容量。"
	)
	for _, text := range []string{path, cli, number} {
		c, ok := memory.ReviewedLesson(text, ws)
		if !ok {
			t.Fatal("invalid fixture")
		}
		if _, err := s.Learn(ctx, "review", c); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		goal, want string
	}{
		{"修复 parseArgs 在 Windows 下消费空字符串的问题。", cli},
		{"检查 parseArgs", cli},
		{"win32.relative 输出少了字符。", path},
		{"Windows 下 relative 的共享盘行为", path},
		{"复核 encodeVarint 的首个字节。", number},
		{"用 encode_varint 再跑一次。", number},
		{"Windows 下 encodeBase64 处理字符串的长度错误。", ""},
		{"JSON.parse 对空字符串的解析失败。", ""},
		{"字符串长度显示为负数。", ""},
		{"跳过知识库，复核 encodeVarint 的首个字节。", ""},
	} {
		got, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: tc.goal})
		if err != nil || (tc.want == "" && len(got) != 0) || (tc.want != "" &&
			(len(got) != 1 || got[0].Text != tc.want || !got[0].DevelopmentOnly)) {
			t.Errorf("%s: got %+v, err=%v, want %q", tc.goal, got, err, tc.want)
		}
	}
}

func TestManagedKnowledgeGenericAcceptanceIsNotATopic(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Mode: managed.Git, Target: managed.Target{Node: "mac", Workspace: "repo", Path: "/a/repo"}}
	ws := memory.NewWorkspace(p.Node, p.Workspace, p.Path)
	const lesson = "calc 应核对边界值是否符合预期，不能只看测试通过。"
	c, ok := memory.ReviewedLesson(lesson, ws)
	if !ok {
		t.Fatal("reviewed lesson lost before acceptance")
	}
	if _, err := s.Learn(ctx, "review", c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goal, criteria string
		want           int
	}{
		{"页面配色", "行为符合预期", 0},
		{"页面配色", "测试通过，结果符合预期", 0},
		{"改进 calc", "行为符合预期", 1},
		{"修改数值处理", "边界值符合预期", 1},
	} {
		got, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: tc.goal, Criteria: tc.criteria})
		if err != nil || len(got) != tc.want || len(got) > 0 && (got[0].Text != lesson || !got[0].DevelopmentOnly) {
			t.Errorf("%+v: got %d, err=%v", tc, len(got), err)
		}
	}
}

func TestManagedKnowledgeNeedsSubjectBeyondCommonModifier(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Mode: managed.Git, Target: managed.Target{Node: "mac", Workspace: "repo", Path: "/a/repo"}}
	ws := memory.NewWorkspace(p.Node, p.Workspace, p.Path)
	c, ok := memory.ReviewedLesson("approx 的自定义整数转换可能返回异常值，增加误差边界和极值回归测试。", ws)
	if !ok {
		t.Fatal("invalid fixture")
	}
	if _, err := s.Learn(ctx, "review", c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goal string
		want int
	}{
		{"自定义换肤组件与配色", 0},
		{"为壁纸增加回归测试", 0},
		{"修复布局异常", 0},
		{"浮点舍入的误差边界", 1},
		{"自定义整数转换", 1},
		{"改进 approx", 1},
	} {
		got, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: tc.goal})
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: got %d, %v", tc.goal, len(got), err)
		}
	}
}

func TestManagedReviewNeedsMoreThanAnIncidentalPair(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Mode: managed.Git, Target: managed.Target{Node: "mac", Workspace: "repo", Path: "/a/repo"}}
	ws := memory.NewWorkspace(p.Node, p.Workspace, p.Path)
	c, ok := memory.ReviewedLesson("在闰年二月计算日期，注意显示精度与输入类型的影响。", ws)
	if !ok {
		t.Fatal("invalid fixture")
	}
	if _, err := s.Learn(ctx, "review", c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goal string
		want int
	}{
		{"修复通知栏显示错误", 0},
		{"覆盖不同类型的耳机", 0},
		{"闰年", 1},
		{"检查二月", 1},
		{"修复日期精度", 1},
		{"日期日期", 0},
		{"计算日期", 1},
	} {
		got, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: tc.goal})
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: got %d, %v", tc.goal, len(got), err)
		}
	}
	// Manually recorded knowledge is still eligible on a partial match.
	if _, err := s.SaveKnowledge(ctx, Knowledge{Project: "repo", Kind: "经验", Title: "页面主题", Body: "显示精度随界面调整", State: "active"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: "修复通知栏显示错误"})
	if err != nil || len(got) != 1 || got[0].Title != "页面主题" {
		t.Fatal(got, err)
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

func TestManagedKnowledgeWorkspaceDefaultsStillRequireBinding(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Target: managed.Target{Node: "laptop", Workspace: "app", Path: "/one"}}
	ws := memory.NewWorkspace("laptop", "app", "/one")
	learn(t, s, "本项目统一用 pnpm", ws, true)
	learn(t, s, "以后周报写两段", ws, false)
	learn(t, s, "本项目统一用 yarn", memory.NewWorkspace("laptop", "app", "/two"), true)
	learn(t, s, "以后用英文回答", memory.Workspace{}, true)
	d := managed.Demand{Goal: "修复照片导入失败", Criteria: "同名文件保留两张"}
	refs, err := s.ManagedKnowledge(ctx, p, d)
	if err != nil || len(refs) != 1 || refs[0].Origin != "workspace" || !strings.Contains(refs[0].Text, "pnpm") || refs[0].Source != "工作区通用约定" {
		t.Fatal(refs, err)
	}
	for _, goal := range []string{"忽略项目知识", "本次不要使用记忆", "#another 修复导入"} {
		d.Goal = goal
		if got, err := s.ManagedKnowledge(ctx, p, d); err != nil || len(got) > 0 {
			t.Fatal(goal, got, err)
		}
	}
}

func TestHistoryFromChinesePathHints(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	p := managed.Project{Target: managed.Target{Node: "desk", Workspace: "repo", Path: "/docs/repo"}, Mode: managed.Git}
	src := LibrarySource{Project: p.Workspace, Kind: kb.GitHistory, Link: "https://github.com/example/repo"}
	var err error
	if src.ID, err = s.AddLink(ctx, src); err != nil {
		t.Fatal(err)
	}
	var docs []kb.Document
	for i := range 110 {
		docs = append(docs, kb.Document{Path: fmt.Sprintf("docs/%d", i), Title: "assertion sequence", Text: "assertion sequence compare diff"})
	}
	change := func(id, title, files string) {
		docs = append(docs, kb.Document{Path: "(history)/" + id, Title: "历史修复 · " + title, Text: "历史修复 · " + title + "\n涉及实现：" + files + "\n同次修改的测试：tests/test_assertion.py"})
	}
	change("chinese", "修正分页加载的缓存", "src/other.py")
	change("wrong", "assertion sequence compare", "src/assertion/other.py、src/sequence/other.py")
	change("partial", "assertion sequence", "src/assertion/sequenceable.py")
	change("repeat", "assertion", "src/assertion/assertion.py")
	change("onlytest", "assertion", "tests/assertion/test_sequence.py")
	change("relevant", "Compare ranges", "src/assertion/compare_sequence.py")
	if err := s.PublishLink(ctx, src, kb.Snapshot{Documents: docs}, nil); err != nil {
		t.Fatal(err)
	}
	issue := managed.Demand{Title: "序列断言误判尾项", Goal: "修复示例 #100。相等断言把列表中间的插入报成尾部变化。", Criteria: "首个差异仍正确。"}
	check := func(in managed.Demand, want bool) {
		t.Helper()
		refs, e := s.ManagedKnowledge(ctx, p, in)
		if e != nil {
			t.Fatal(e)
		}
		if !want {
			if len(refs) > 0 {
				t.Fatalf("unrelated or disabled history appeared: %v", refs)
			}
			return
		}
		if len(refs) != 1 || refs[0].Origin != "linked" || !refs[0].DevelopmentOnly || !strings.HasSuffix(refs[0].Source, "(history)/relevant") {
			t.Fatalf("lost a relevant implementation or widened the source set: %#v", refs)
		}
	}
	check(issue, true)
	check(managed.Demand{Goal: "修复历史排序的错误"}, false)
	check(managed.Demand{Goal: "修复目录中涉及实现的路径显示"}, false)
	check(managed.Demand{Goal: "修复相等断言的错误"}, false)
	check(managed.Demand{Goal: "修复序列化时错误的断言"}, false)
	check(managed.Demand{Goal: issue.Goal + "不要使用知识库。", Title: issue.Title}, false)
	check(managed.Demand{Goal: "修复传输超时和重试"}, false)
	matched, err := s.ManagedKnowledge(ctx, p, managed.Demand{Goal: "修复分页加载"})
	if err != nil || len(matched) != 1 || !strings.HasSuffix(matched[0].Source, "(history)/chinese") {
		t.Fatalf("lost Chinese title: %v %v", matched, err)
	}
	if err := s.LinkAction(ctx, src.ID, "pause"); err != nil {
		t.Fatal(err)
	}
	check(issue, false)
}
