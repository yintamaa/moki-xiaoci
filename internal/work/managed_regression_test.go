package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/checkout"
	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/regression/recorder"
)

// Re-enter the same recorder as the foreground CLI from a test process,
// so chdir and exit codes don't affect concurrent node tests.
func TestManagedRecorderChild(t *testing.T) {
	if os.Getenv("MOKI_TEST_RECORDER") != "local" {
		return
	}
	for i, v := range os.Args {
		if v == "--" {
			code, err := recorder.Run(t.Context(), os.Args[i+1:], os.Stdout)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			os.Exit(code)
		}
	}
	t.Fatal("missing arguments")
}

// The first assertion also passes on the baseline. The next catches
// the value error, but comparing 2.0 == 2 still hides a type error.
// Collect both blind objections before sending one repair to the editor.
func TestManagedIneffectiveTestRepairAndLesson(t *testing.T) {
	exerciseManagedRegression(t, false)
}

func TestManagedRetestOriginalSeal(t *testing.T) {
	exerciseManagedRegression(t, true)
}

func exerciseManagedRegression(t *testing.T, drift bool) {
	t.Helper()
	ctx := t.Context()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("local Python unittest unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m, rt, p := managedSetup(t, managed.Git)
	if err = m.store.SetLearning(ctx, true); err != nil {
		t.Fatal(err)
	}
	original := "def value(): return 1\n"
	if err = os.WriteFile(filepath.Join(p.Path, "calc.py"), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = checkout.Git(ctx, p.Path, "add", "calc.py"); err != nil {
		t.Fatal(err)
	}
	if _, err = checkout.Git(ctx, p.Path, "-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "fixture"); err != nil {
		t.Fatal(err)
	}
	var edits, commands atomic.Int32
	const lesson = "calc 判断结果是否正确时，应核对边界值是否符合预期，不能只检查大于零。"
	rt.reply = func(s agent.Spec) string {
		if s.SessionID != "" {
			t.Error("unexpected session reuse")
		}
		hints := strings.Contains(s.Prompt, "当前工作区的相关已跟踪路径")
		if strings.Contains(s.Prompt, "当前节点「拆分需求」") {
			if hints || strings.Contains(s.Prompt, "calc.py") {
				t.Error("the execution node suggested a technical path during planning")
			}
			return `{"items":[{"criteria":[1]}]}`
		}
		if s.ReadOnly {
			if strings.Contains(s.Prompt, "执行者自述") || strings.Contains(s.Prompt, "测试者自述") || strings.Contains(s.Prompt, "旧版观察") || strings.Contains(s.Prompt, "请补充能检出") {
				t.Error("opinion leak")
			}
			version, err := checkout.Root(ctx, s.Workdir)
			if err != nil {
				t.Error(err)
			}
			if strings.Contains(s.Prompt, "漏掉浮点数") || strings.Contains(s.Prompt, "重复调用的整数约定") {
				t.Error("a reviewer saw another reviewer's objection")
			}
			if !drift && edits.Load() == 2 {
				reason := "等值判断漏掉浮点数，第一次返回 2.0"
				if strings.Contains(s.Prompt, "当前节点「兼容性复核」") {
					if !strings.Contains(s.Prompt, `"preserved"`) {
						t.Error("second role lost its independent contract")
					}
					reason = "重复调用的整数约定被破坏，第二次类型为 float"
				}
				return fmt.Sprintf(`{"version":%q,"status":"rework","evidence":%q}`, version, reason)
			}
			if !strings.Contains(s.Prompt, `"checks"`) {
				t.Error("verified local review did not request an independent probe")
			}
			if strings.Contains(s.Prompt, "当前节点「兼容性复核」") {
				if !strings.Contains(s.Prompt, `"preserved"`) || strings.Contains(s.Prompt, "断言严格等于") {
					t.Error("missing independent preservation check")
				}
				// A valid primary lesson must survive a compatibility
				// reviewer who contributes only a preservation check.
				note := ""
				if drift {
					note = lesson
				}
				return fmt.Sprintf(`{"version":%q,"status":"pass","checks":[{"item":1,"probe":"重复调用时检查返回类型","observed":"两版的返回语句均产生整数，且无累积状态"}],"preserved":{"input":"连续调用两次 value 的类型名","before":["int","int"],"after":["int","int"]},"lesson":%q}`, version, note)
			}
			return fmt.Sprintf(`{"version":%q,"status":"pass","checks":[{"item":1,"probe":"返回值为 1 时能否检出错误","observed":"本版 value 返回 2，断言严格等于 2，会拦住 1"}],"lesson":%q}`, version, lesson)
		}
		if _, raw, ok := strings.Cut(s.Prompt, "命令参数数组为 "); ok {
			var prefix []string
			if err := json.NewDecoder(strings.NewReader(raw)).Decode(&prefix); err != nil || len(prefix) < 4 {
				t.Errorf("bad test args: %v", err)
				return "bad"
			}
			control := strings.Contains(s.Prompt, "当前节点「旧版回归对照」")
			if control != (len(prefix) > 4) {
				t.Error("control args missing")
			}
			if !control {
				prefix = append(prefix, python, "-B", "-m", "unittest", "-v", "test_calc")
			}
			cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestManagedRecorderChild$", "--"}, prefix[2:]...)...)
			cmd.Dir = s.Workdir
			cmd.Env = append(cmd.Environ(), "MOKI_TEST_RECORDER=local", "GORACE=atexit_sleep_ms=0")
			cmd.Env = slices.DeleteFunc(cmd.Env, func(x string) bool { return strings.HasPrefix(x, "PYTHONDONTWRITEBYTECODE=") })
			if drift {
				cmd.Env = append(cmd.Env, "TZ=standard-zone")
			} else if control {
				cmd.Env = append(cmd.Env, "LANG=zh_CN.UTF-8")
			} else {
				cmd.Env = append(cmd.Env, "LANG=C", "PYTHONDONTWRITEBYTECODE=1")
			}
			if drift && commands.Load() == 2 {
				// On the effective assertion, vary only the candidate's environment.
				cmd.Env = append(cmd.Env, "TZ=isolated-candidate-zone")
			}
			out, err := cmd.CombinedOutput()
			wantFailure := control && edits.Load() >= 2
			var exit *exec.ExitError
			if (wantFailure && (!errors.As(err, &exit) || exit.ExitCode() != 1)) || (!wantFailure && err != nil) {
				t.Errorf("control=%t: %v %s", control, err, out)
			}
			commands.Add(1)
			match := versionRE.FindStringSubmatch(s.Prompt)
			if len(match) < 2 {
				t.Error("missing version")
				return "bad"
			}
			if control {
				return fmt.Sprintf(`{"version":%q,"status":"reproduced","evidence":"旧版观察：实际值 1 与期望值 2 不符"}`, match[1])
			}
			return fmt.Sprintf(`{"version":%q,"status":"pass","evidence":"测试者自述，已核对 value 的结果"}`, match[1])
		}
		n := edits.Add(1)
		assertion := "self.assertGreater(value(), 0)"
		if n == 2 {
			if !strings.Contains(s.Prompt, "在旧实现上也通过") {
				t.Error("agent didn't receive the concrete gap")
			}
			assertion = "self.assertEqual(value(), 2)"
		}
		impl := "def value(): return 2\n"
		if !drift {
			if n == 2 {
				impl = "def value(): return 2.0\n"
			}
			if n == 3 {
				if strings.Count(s.Prompt, "漏掉浮点数") != 1 || strings.Count(s.Prompt, "重复调用的整数约定") != 1 {
					t.Error("editor did not get both independent issues once")
				}
				assertion = "self.assertEqual(value(), 2); self.assertIs(type(value()), int)"
			}
			assertion = "self.assertEqual(__import__('os').getenv('LANG'), 'C'); self.assertEqual(__import__('os').getenv('PYTHONDONTWRITEBYTECODE'), '1'); " + assertion
		}
		if !hints || !strings.Contains(s.Prompt, "calc.py") {
			t.Error("lost code location for the execution step")
		}
		test := "from unittest import TestCase\nfrom calc import value\nclass Fix(TestCase):\n    def test_value(self): " + assertion + "\n"
		for path, code := range map[string]string{"calc.py": impl, "test_calc.py": test} {
			if err := os.WriteFile(filepath.Join(s.Workdir, path), []byte(code), 0600); err != nil {
				t.Error(err)
			}
		}
		return "执行者自述：所有要求均完成"
	}
	q := ManagedBatch{ProjectID: p.ID, Revision: p.Revision, WithKnowledge: true, Demands: []managed.Demand{{Goal: "修复 calc", Criteria: "calc 返回 2", Minutes: 15}}}
	preview, err := m.PreviewManaged(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Fingerprint = preview.Fingerprint
	q.Selected = [][]string{{}}
	rows, err := m.StartManaged(ctx, q, managedFixtureKey)
	if err != nil {
		t.Fatal(err)
	}
	wantCommands, wantEdits := int32(4), int32(2)
	if !drift {
		wantCommands, wantEdits = 6, 3
	}
	if drift {
		blocked := managedUntil(t, m, rows[0].ID, managed.Blocked)
		if blocked.Step().Kind != managed.ControlTest || !strings.Contains(blocked.Problem, "环境") || !strings.Contains(blocked.Problem, "TZ") || strings.Contains(blocked.Problem, "isolated-candidate-zone") || commands.Load() != 4 {
			t.Fatal(blocked.Problem)
		}
		deliver := filepath.Join(blocked.Directory, "calc.py")
		write := func(value string) {
			t.Helper()
			if err := os.WriteFile(deliver, []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
		write("def value(): return 3\n")
		if _, err = m.ManagedAction(ctx, blocked.ID, managed.Command{Revision: blocked.Revision, Action: "retest", Version: blocked.Head, Feedback: "统一使用默认测试时区"}); err != nil {
			t.Fatal(err)
		}
		stale := managedUntil(t, m, blocked.ID, managed.Blocked)
		if stale.Step().Kind != managed.Freeze || stale.Head != blocked.Head || commands.Load() != 4 {
			t.Fatal("retest sealed an unrelated edit or ran tests before checking")
		}
		write("def value(): return 2\n")
		if _, err = m.ManagedAction(ctx, stale.ID, managed.Command{Revision: stale.Revision, Action: "retry"}); err != nil {
			t.Fatal(err)
		}
		wantCommands += 2
	}
	r := managedUntil(t, m, rows[0].ID, managed.Ready)
	for _, kind := range []string{managed.Test, managed.ControlTest} {
		if o := r.Previous(kind).Observation; o == nil || o.TestScope != "matched" {
			t.Fatalf("%s missing changed test evidence: %+v", kind, o)
		}
	}
	if r.Repairs != int(wantEdits)-1 || edits.Load() != wantEdits || commands.Load() != wantCommands || r.CheckControl() != nil || drift && r.Previous(managed.Review).Lesson != lesson {
		t.Fatalf("proof repairs=%d edits=%d commands=%d control=%v lesson=%q", r.Repairs, edits.Load(), commands.Load(), r.CheckControl(), r.Previous(managed.Review).Lesson)
	}
	if leftovers, _ := filepath.Glob(r.Directory + "-managed-*"); len(leftovers) > 0 {
		t.Error("temporary checkout leaked")
	}
	if b, err := os.ReadFile(filepath.Join(p.Path, "calc.py")); err != nil || string(b) != original {
		t.Fatal("changed original")
	}
	lookup := func(goal string) int {
		t.Helper()
		view, err := m.PreviewManaged(ctx, ManagedBatch{ProjectID: p.ID, Revision: p.Revision, WithKnowledge: true, Demands: []managed.Demand{{Goal: goal, Criteria: "行为符合预期"}}})
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, v := range view.Knowledge[0] {
			if v.Origin == "workspace" && v.Text == lesson {
				matches++
			}
		}
		return matches
	}
	if lookup("改进 calc") != 0 {
		t.Fatal("lesson saved before acceptance")
	}
	if _, err = m.ManagedAction(ctx, r.ID, managed.Command{Revision: r.Revision, Action: "accept", Version: r.Head}); err != nil {
		t.Fatal(err)
	}
	if related, unrelated := lookup("改进 calc"), lookup("页面配色"); related != 1 || unrelated != 0 {
		t.Fatalf("lesson scope: related=%d unrelated=%d", related, unrelated)
	}
}
