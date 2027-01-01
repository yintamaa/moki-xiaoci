package projectfiles

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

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
	} {
		if got := strings.Join(Focus(tc.q, tc.project), ","); got != tc.want {
			t.Errorf("%s: %s", tc.q, got)
		}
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
			got := Locate(query, tc.project, files, func(ids []string) []string {
				if slices.Contains(ids, "listurls") {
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
