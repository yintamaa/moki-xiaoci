package projectfiles

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestHistoryHintsNeedDistinctCuesOnOneSource(t *testing.T) {
	for _, q := range []string{"讨论路由与缓存", "修复路由", "修复序列化问题", "修复中文字符"} {
		if HistoryFor(q) != nil {
			t.Errorf("not enough distinct path cues: %s", q)
		}
	}
	h := HistoryFor("修复路由缓存异常")
	if h == nil || !slices.Equal(h.Terms(), []string{"cache", "route", "router"}) {
		t.Fatal(h)
	}
	for name, want := range map[string]bool{
		"src/router/cache.go": true, "src/route-cache.ts": true,
		"src/router/route.ts": false, "src/router/cache/unrelated.ts": false,
		"route/cache/route/cache/route/cache/route/cache/other.ts": false,
		"tests/router/test_cache.py":                               false, "src/cache/router_test.go": false,
		"vendor/cache/router.go": false, "src/cache/reroute.py": false,
	} {
		if got := h.Match(name); got != want {
			t.Errorf("%s match %t", name, got)
		}
	}
}

func TestIssueInChineseWithoutSourceIdentifiers(t *testing.T) {
	files := []string{"cmd/index.go", "vendor/router.go", "modules/cache/lru.go",
		"pkg/cache/cache_key.go", "pkg/cache/key_test.go", "cache/README.md",
		"src/parser/parse_text.py", "src/router.ts", "testing/test_parser.py", "testing/test_config.py"}
	for _, tc := range []struct{ issue, source, test string }{
		{"修复 #13，缓存键相同时被覆盖", "pkg/cache/cache_key.go", "pkg/cache/key_test.go"},
		{"修复 #8，解析文本时多出一行", "src/parser/parse_text.py", "testing/test_parser.py"},
	} {
		called := false
		paths := Locate(tc.issue, "repo", files, func(_, _ []string) []string { called = true; return nil })
		if called || !slices.Contains(paths, tc.source) || !slices.Contains(paths, tc.test) {
			t.Errorf("expected implementation and test names without an index scan for %s, got %v", tc.issue, paths)
		}
	}
	if got := Suggest("帮我把说明文本放到缓存目录", files); len(got) != 0 {
		t.Fatal("non-coding request", got)
	}
	if got := Suggest("修改 src/router.ts 的缓存目录，补回归测试", files); len(got) != 1 || got[0] != "src/router.ts" {
		t.Fatal("a literal file must take precedence", got)
	}
}

func TestNarrowComparisonHintsInLargeDirectories(t *testing.T) {
	files := []string{"src/compare/_compare_set.py", "src/compare/_compare_any.py", "src/compare/_compare_map.py", "src/compare/_compare_bytes.py", "src/compare/compare_text.py", "src/compare/compare_sequence.py", "tests/test_assertion.py"}
	for _, q := range []struct{ goal, file string }{
		{"修复中文字符比较时标记偏移", "src/compare/compare_text.py"},
		{"相等断言比较 [1,2] 与 [1,3,2]，补回归测试", "src/compare/compare_sequence.py"},
	} {
		if got := Suggest(q.goal, files); !slices.Contains(got, q.file) {
			t.Errorf("missing %s: %v", q.file, got)
		}
	}
}

func TestClassCoversModuleAndImplementationVariants(t *testing.T) {
	for _, ext := range []string{"cjs", "mts", "cts", "cc", "cxx", "hpp", "mm", "m", "sql"} {
		if Class("lib/cache."+ext) != "source" || Class("tests/cache."+ext) != "test" || Class("vendor/cache."+ext) != "" {
			t.Error("unsupported source or test", ext)
		}
	}
}

func TestTargetAndTestsFromLargeTrees(t *testing.T) {
	var files []string
	for i := 0; i < 350; i++ {
		files = append(files, fmt.Sprintf("cmd/module%d/config.py", i))
	}
	files = append(files, "src/_pytest/approx.py", "src/_pytest/raises.py", "testing/python/approx.py", "testing/python/raises_group.py", "django/utils/timesince.py", "tests/utils_tests/test_timesince.py", "src/_pytest/fixtures.py", "testing/python/fixtures.py", "tests/foo.test.ts", "foo/bar.ts")
	for _, tc := range []struct{ q, source, test string }{
		{"修复 #15605 pytest.approx 溢出", "src/_pytest/approx.py", "testing/python/approx.py"},
		{"pytest.RaisesGroup 收到错误的异常", "src/_pytest/raises.py", "testing/python/raises_group.py"},
		{"#14800 pytest_fixture_setup 钩子影响参数", "src/_pytest/fixtures.py", "testing/python/fixtures.py"},
		{"timesince 与 timeuntil 遇到闰年多一天", "django/utils/timesince.py", "tests/utils_tests/test_timesince.py"},
	} {
		got := Suggest(tc.q, files)
		if !slices.Equal(got, []string{tc.source, tc.test}) {
			t.Errorf("%s: %v", tc.q, got)
		}
	}
	if got := Suggest("帮忙看一下这段逻辑", files); len(got) > 0 {
		t.Fatal(got)
	}
}

func TestExcludedAndBounded(t *testing.T) {
	for _, f := range []string{"vendor/main.go", "secret/.env", "app/$bad.py", "a\nx.py", "../tmp/file.ts", "/root/result.java", "pkg/../../etc/keys.go", "foo/.cache/a.rs", "node_modules/example/a.js", "out/sdk.min.js", "gen/model.pb.go", "secrets/token.py"} {
		if Class(f) != "" {
			t.Errorf("included %s", f)
		}
	}
	for _, f := range []string{"src/test/KotlinTest.kt", "ios/AppTests.swift", "x/foo_test.go", "e2e/login.spec.ts", "test_routes.py", "tests/public.php", "spec/a_spec.rb"} {
		if Class(f) != "test" {
			t.Error(f)
		}
	}
	got := Suggest("修改 backend/cache.go 的 cache", []string{"old/cache.go", "demo/cache.go", "backend/cache.go", "another/cache.go", "backend/cache_test.go"})
	if len(got) != 4 || got[0] != "backend/cache.go" || got[3] != "backend/cache_test.go" {
		t.Fatal(got)
	}
}

func TestFocusComponent(t *testing.T) {
	for _, tc := range []struct{ q, project, want string }{
		{"listurls 的绑定方法\n修复 #1。listurls 对 admin 的路径", "django", "listurls"},
		{"pytest.approx 比较报 OverflowError\n修复 pytest.approx 的 OverflowError", "pytest", "approx"},
		{"pytest.RaisesGroup 检查\npytest.RaisesGroup(ValueError)", "pytest", "raisesgroup"},
		{"FIX issue with report\nfix issue with xyz", "report", ""},
		{"Windows relative 目录丢字\nWindows relative 截断目录", "std", "relative"},
		{"Windows 文件路径\nWindows 出错", "std", "windows"},
	} {
		if got := strings.Join(Focus(tc.q, tc.project), ","); got != tc.want {
			t.Errorf("%s: %s", tc.q, got)
		}
	}
}

func TestIssueOwnerAndTypeAreNotComponents(t *testing.T) {
	query := "修复 gohugoio/hugo #15499。Hugo 中用 transform.Unmarshal 指定 targetType 为 map，把两列 CSV 解析为 map[string]string。模板 merge 时发生异常。"
	files := []string{"tpl/transform/unmarshal.go", "tpl/transform/unmarshal_test.go", "resources/transform.go", "resources/transform_test.go", "tpl/collections/merge.go", "tpl/collections/merge_test.go", "common/hmaps/maps.go", "common/hmaps/maps_test.go", "tpl/strings/strings.go", "tpl/strings/strings_test.go"}
	for _, dir := range []string{"common/text/", "tpl/transform/", "misc/"} {
		files = append(files, dir+"transform.go", dir+"transform_test.go", dir+"gohugoio.go", dir+"gohugoio_test.go")
	}
	got := Locate(query, "hugo", files, func(ids, candidates []string) []string {
		if slices.Contains(ids, "gohugoio") {
			t.Error("searched for the repository owner")
		}
		return files
	})
	for _, file := range []string{"tpl/collections/merge.go", "tpl/collections/merge_test.go"} {
		if !slices.Contains(got, file) {
			t.Errorf("lost %s in %s", file, got)
		}
	}
	if len(got) != 6 || strings.Contains(strings.Join(got, " "), "gohugoio") {
		t.Fatalf("redundant names crowded out issue components: %s", got)
	}
}

func TestSubjectOutranksInputsAndCoincidentalFileNames(t *testing.T) {
	files := []string{
		"src/_pytest/raises.py", "testing/python/raises_group.py",
		"testing/examples/test_foo.py", "testing/other/test_foo.py", "testing/foo.py",
		"src/_pytest/fixtures.py", "testing/python/fixtures.py",
		"testing/logging/test_fixture.py", "testing/unittest/test_setup_skip.py", "testing/test_skip.py",
		"django/core/management/commands/listurls.py", "tests/admin_scripts/tests.py",
		"django/contrib/admin/sites.py", "django/contrib/sites/admin.py", "django/contrib/auth/admin.py",
		"tests/admin_default_site/sites.py", "tests/gis_tests/admin.py", "tests/timezones/admin.py",
	}
	for _, tc := range []struct{ project, text, source, test string }{
		{"pytest", "pytest.RaisesGroup 回调参数不对\n修复 pytest #14324 pytest.RaisesGroup(ValueError) 处理 ValueError('foo')", files[0], files[1]},
		{"pytest", "参数化 fixture 在 setup hook 跳过后影响后续参数\n修复 pytest #14800 调用 pytest_fixture_setup 后 fixture skip", files[5], files[6]},
		{"django", "listurls 绑定方法\n修复 Django ticket #37604 的 listurls 输出 admin 路径 django.contrib.admin.sites.index", files[10], files[11]},
	} {
		for _, query := range []string{tc.text, strings.Split(tc.text, "\n")[1]} {
			got := Locate(query, tc.project, files, func(ids, candidates []string) []string {
				if slices.Contains(ids, "listurls") {
					if slices.Contains(candidates, tc.source) || !slices.Contains(candidates, tc.test) {
						t.Fatalf("lookup should only search tests: %v", candidates)
					}
					return []string{"untracked.py", files[11], ".env"}
				}
				return nil
			})
			if !slices.Contains(got, tc.source) || !slices.Contains(got, tc.test) || len(got) > 6 || slices.Contains(got, "untracked.py") || slices.Contains(got, ".env") {
				t.Error(query, got)
			}
		}
	}
}
