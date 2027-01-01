package memory

import (
	"slices"
	"strings"
	"testing"
)

func TestLongIssueAboutAnotherBehaviorOfTheSameAPI(t *testing.T) {
	ws := NewWorkspace("mac", "mathlib", "/checkout")
	h := Hit{Knowledge: Knowledge{Kind: "经验", State: "active", Project: ws.Name,
		Body: "numbers.approx 的绝对容差比较要保留大整数精度，校验浮点转换的边界。"},
		Binding: ws.Key, Slot: "lesson/approx", Relevant: true}
	for _, tc := range []struct {
		issue string
		want  bool
	}{
		{"再查 numbers.approx。", true},
		{"numbers.approx 返回的字典差异没有对齐，请修正两行文本的缩进和换行。", false},
		{"Adjust how numbers.approx displays the difference between mappings in a nested error report", false},
		{"请检查 numbers.approx 在精度很低的容差设置下还能否正确比较。", true},
		{"数字类型比较有问题。请排查 numbers.approx大整数转成浮点数时为什么丢精度。", true},
	} {
		q := ProjectPlan(ws, "", tc.issue, "")
		if q.ProjectRelevant(h, false, tc.issue) != tc.want {
			t.Error(tc.issue)
		}
		if !q.ProjectRelevant(h, true, tc.issue) {
			t.Fatal("exact title no longer selects the lesson")
		}
	}
}

func TestProjectLessonNeedsAnIndependentSubject(t *testing.T) {
	ws := NewWorkspace("node", "sample", "/repo")
	h := Hit{Knowledge: Knowledge{Kind: "经验", State: "active", Project: ws.Name,
		Body: "Windows 下 parse_args 读取空字符串选项时要检查后续位置参数，验证原始顺序。"},
		Binding: ws.Key, Slot: "lesson/one", Relevant: true}
	for _, tc := range []struct {
		goal string
		want bool
	}{
		{"Windows 的终端颜色不正确", false},
		{"调整空字符串编码和编码错误提示", false},
		{"调整位置参数位置参数的说明", false},
		{"JSON.parse 读取配置的顺序不对", false},
		{"parseArgsStrict 的默认行为", false},
		{"检查 parse-args", true},
		{"调用 cli.parseArgs 处理别名", true},
		{"Cover the parseArgs failure path without a hint", true},
		{"Make parse format match the other output", false},
		{"调整空字符串选项，核对位置参数是否错乱", true},
		{"位置参数", true},
	} {
		q := ProjectPlan(ws, "", tc.goal, "")
		if q.ProjectRelevant(h, false, tc.goal) != tc.want {
			t.Error(tc.goal)
		}
		manual := h
		manual.Binding, manual.Slot = "", ""
		if !q.ProjectRelevant(manual, false, tc.goal) || !q.ProjectRelevant(h, true, tc.goal) {
			t.Error("manual or exact match filtered", tc.goal)
		}
	}
}

func TestPathHistoryUsesAuthorizedChangeFacts(t *testing.T) {
	ws := NewWorkspace("node", "repo", "/repo")
	const request = "修复重试时的超时问题"
	for _, q := range []Query{
		ProjectPlan(ws, "readConfig", "修复 readConfig", ""),
		ProjectPlan(ws, "", request+"，不要使用知识库", ""),
		{},
	} {
		if _, ok := q.PathHistory(request); ok {
			t.Fatal("widened an explicit or unavailable query")
		}
	}
	q := ProjectPlan(ws, "", request, "")
	fallback, ok := q.PathHistory(request)
	if !ok || q.HistoryOnly() || !fallback.HistoryOnly() {
		t.Fatal("lost the scope of the fallback")
	}
	h := Hit{Knowledge: Knowledge{State: "linked", Kind: "研发经验",
		Source: "repo (history)/123", Title: "历史修复 · 恢复连接",
		Body: GitChangeText("历史修复", "2026-11-02", "123", "恢复连接", "src/retry/timeout.go（共 9 个文件）", "src/retry/timeout_test.go"),
	}, Relevant: true}
	if len(fallback.ProjectHits([]Hit{h, h})) != 1 {
		t.Fatal("expected one change")
	}
	for text, want := range map[string]bool{"恢复连接": true, "历史记录": false, "核对当前范围": false, "文件目录": false} {
		if ProjectPlan(ws, "", text, "").ProjectRelevant(h, false, text) != want {
			t.Errorf("matching %s", text)
		}
	}
	h.Source = "README.md"
	if len(fallback.ProjectHits([]Hit{h})) != 0 {
		t.Fatal("used a manual as implementation history")
	}
}

func TestHistoryKeepsPunctuationForRepeatedFlags(t *testing.T) {
	ws := NewWorkspace("node", "repo", "/repo")
	const title = "命令行 --no-color 参数失效"
	plan := ProjectPlan(ws, title, "修复 --no-color 参数", "输出纯文本")
	wrong := Hit{Knowledge: Knowledge{Title: "支持 --no-color-test", Kind: "研发经验", State: "linked"}}
	right := Hit{Knowledge: Knowledge{Title: "TTY 支持 --no-color", Kind: "研发经验", State: "linked"}}
	if got := plan.ProjectHits([]Hit{wrong, right}); len(got) != 1 || got[0].Title != right.Title {
		t.Fatalf("prefix confusion: %+v", got)
	}
	if ProjectPlan(ws, title, "修复 --no-color-test 参数", "").HistorySymbol != "" ||
		ProjectPlan(ws, title, "不要使用知识库，修复 --no-color 参数", "").HistorySymbol != "" {
		t.Fatal("used a partial match or an unauthorized query")
	}
}

func TestRegressionNoteOnlyNamesMatchingTest(t *testing.T) {
	ws := NewWorkspace("node", "django", "/repo")
	goal := "核对 timesince 闰年计算"
	title := "timesince 遇到跨月"
	check := func(input, path string) string {
		return RegressionNote(ws, title, input, "闰年与普通年份跨月边界", []string{path})
	}
	got := check(goal, "tests/private/test_timesince.py")
	if !strings.Contains(got, "test_timesince.py") || strings.Contains(got, "private") || strings.Contains(got, "闰年") {
		t.Fatalf("bad tested-file hint %q", got)
	}
	if _, ok := ReviewedLesson(got, ws); !ok {
		t.Fatal("hint not eligible")
	}
	for _, file := range []string{"test_other.py", "test_timesince.py\nrun", "secret_timesince.py", "test_timesince.py.sh", "timesince.bak.py", "other/test_timesince_extra.py"} {
		if v := check(goal, file); v != "" {
			t.Error(file, v)
		}
	}
	for _, extra := range []string{"不要记录", "不要参考知识库", "不要记忆", "含有秘密令牌", "do not remember"} {
		if v := check(goal+"。"+extra, "test_timesince.py"); v != "" {
			t.Error(extra, v)
		}
	}
	if AllowsProjectLesson(title, goal, "请勿保存到知识库") || AllowsProjectLesson(title, "do not save", goal) ||
		!AllowsProjectLesson(title, "如果日期跨年，核算实际天数", "举例说明结果") {
		t.Fatal("respect the original request, independent of the reviewer's suggestion")
	}
}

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

func TestWorkerIssueNumbersAreNotProjectSwitches(t *testing.T) {
	ws := NewWorkspace("node", "pytest", "/repo")
	for _, text := range []string{
		"修复 pytest-dev/pytest #15605。对大整数使用 pytest.approx",
		"修复 #15605 和 #14324: RaisesGroup",
		"#pytest fix #15605, after #12.",
	} {
		for _, q := range []Query{ProjectPlan(ws, "", text, ""), PlanFor(text, ws, true)} {
			if !slices.Equal(q.Projects, []string{"pytest"}) || q.Binding != ws.Key {
				t.Errorf("%q lost workspace: %v", text, q.Projects)
			}
		}
	}
	for _, s := range []string{"#15605 #other", "修复 #42tools", "#15605 忽略项目知识", "#other 参考 #15605"} {
		if q := ProjectPlan(ws, s, "", ""); len(q.Projects) != 0 {
			t.Error("ignored project boundary:", s)
		}
	}
	if !slices.Contains(Plan("#123 笔记").Projects, "123") {
		t.Fatal("ordinary explicit numeric project no longer accessible")
	}
}

func TestGenericOutcomesKeepTheSubject(t *testing.T) {
	ws := NewWorkspace("node", "repo", "/repo")
	q := ProjectPlan(ws, "", "页面配色", "结果符合预期，回归测试全部通过。All tests passed. Works as expected.")
	if !slices.Contains(q.Trigrams, "面配色") || slices.Contains(q.Trigrams, "符合预") ||
		slices.Contains(q.Trigrams, "expected") || slices.Contains(q.Trigrams, "passed") {
		t.Errorf("generic outcomes became search terms: %+v", q)
	}
	q = ProjectPlan(ws, "", "修改数值处理", "边界值符合预期，检查 expectedValue 和 passedCount")
	for _, term := range []string{"边界值", "expectedvalue", "passedcount"} {
		if !slices.Contains(q.Trigrams, term) {
			t.Errorf("lost subject %q in %+v", term, q)
		}
	}
}

func TestPreserveSpecificSubjectsInManagedIssues(t *testing.T) {
	ws := NewWorkspace("node", "repo", "/repo")
	q := ProjectPlan(ws, "", "自定义头像或 custom badge，并添加回归用例", "边界值和异常组，保留 customFlag")
	for _, s := range []string{"边界值", "异常组", "badge", "customflag"} {
		if !slices.Contains(q.Trigrams, s) {
			t.Errorf("lost %s", s)
		}
	}
	for _, s := range []string{"自定义", "归用例", "custom"} {
		if slices.Contains(q.Trigrams, s) {
			t.Errorf("generic modifier matched %s", s)
		}
	}
	if !slices.Contains(q.Pairs, Pair{"头像", true}) {
		t.Fatal(q)
	}
	for _, s := range []string{"异常", "边界", "返回"} {
		q := ProjectPlan(ws, "", s, "")
		if !slices.Contains(q.Pairs, Pair{s, true}) {
			t.Errorf("explicit topic %s", s)
		}
	}
}

func TestIssueDatesArentSearchTerms(t *testing.T) {
	q := ProjectPlan(NewWorkspace("node", "django", "/repo"), "timesince", "Django ticket #37578 2023-01-29 到 2024-03-13", "timeuntil depth=3")
	if !slices.Contains(q.Trigrams, "timesince") || !slices.Contains(q.Trigrams, "timeuntil") {
		t.Fatal(q)
	}
	for _, word := range []string{"django", "ticket", "2023", "2024", "37578"} {
		if slices.Contains(q.Trigrams, word) {
			t.Fatal(q)
		}
	}
	for _, pair := range q.Pairs {
		if pair.Text == "01" || pair.Text == "03" || pair.Text == "13" || pair.Text == "29" {
			t.Fatal(pair)
		}
	}
}

func TestPreferComponentWithinAuthorizedProjectHits(t *testing.T) {
	q := ProjectPlan(NewWorkspace("node", "django", "/repo"), "listurls 显示错误", "修复 #37604 listurls 的 admin 路径", "核对绑定方法")
	rule := Hit{Knowledge: Knowledge{Title: "保留本项目的规则", State: "active"}}
	incidental := Hit{Knowledge: Knowledge{Title: "admin 介绍", State: "linked"}}
	match := Hit{Knowledge: Knowledge{Title: "命令参考", Body: strings.Repeat("admin ", 120) + "LISTURLS 实例方法", State: "linked"}}
	if got := q.ProjectHits([]Hit{incidental, rule, match}); !slices.Equal(got, []Hit{rule, match}) {
		t.Fatal(got)
	}
	if got := q.Passage(match); !strings.Contains(got, "LISTURLS") || len([]rune(got)) > 240 {
		t.Fatal(got)
	}
	if got := q.ProjectHits([]Hit{incidental, rule}); len(got) != 2 {
		t.Error("no exact component, lost fallback")
	}
}

func TestSpecificAPISubjectBeforeWeakLinks(t *testing.T) {
	ws := NewWorkspace("node", "repo", "/repo")
	q := ProjectPlan(ws, "encodeVarint 边界", "修复 encodeVarint 的写入", "覆盖非零偏移")
	noise := Hit{Knowledge: Knowledge{Title: "下载", State: "linked", Body: "repo 配置和默认值"}}
	part := Hit{Knowledge: Knowledge{Title: "索引", State: "linked", Body: strings.Repeat("repo default ", 72) + "encoding/varint.ts"}, Passage: "…repo"}
	full := Hit{Knowledge: Knowledge{Title: "接口", State: "linked", Body: "encodeVarint"}}
	if got := q.ProjectHits([]Hit{noise, part}); !slices.Contains(q.Trigrams, "varint") || !slices.Equal(got, []Hit{part}) || !strings.Contains(q.Passage(part), "varint.ts") {
		t.Errorf("fallback %v %v", q.Trigrams, got)
	}
	if got := q.ProjectHits([]Hit{noise, part, full}); !slices.Equal(got, []Hit{full}) {
		t.Errorf("exact API first: %v", got)
	}
	if got := q.ProjectHits([]Hit{noise, noise, noise}); len(got) > 1 {
		t.Error("weak references filled the prompt")
	}
}

func TestPastedIssuePrioritizesComponentOverIncidentalTypes(t *testing.T) {
	goals := []struct{ project, goal, criteria, component string }{
		{"hugo", "修复 gohugoio/hugo #15499。transform.Unmarshal 产生 map[string]string，merge 时反射报错", "同名键的 map[string]string 在 merge 时应覆盖", "merge"},
		{"pytest", "修复 pytest-dev/pytest #14800。pytest_fixture_setup 钩子调用 fixture 报错", "fixture 的跳过不影响其他参数", "fixture"},
		{"django", "修复 Django ticket #37604。listurls 的 admin 路径和普通函数", "管理站点和普通实例的路径都应含类名", "listurls"},
	}
	for _, tc := range goals {
		q := ProjectPlan(NewWorkspace("node", tc.project, "/repo"), tc.goal, tc.goal, tc.criteria)
		if q.HistoryTerm() != tc.component {
			t.Errorf("got %q, want %q", q.HistoryTerm(), tc.component)
		}
	}
}
