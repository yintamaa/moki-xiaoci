package work

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/managed"
)

func managedSetup(t *testing.T, mode string) (*Manager, *scriptRT, managed.Project) {
	t.Helper()
	m, rt := automationTest(t)
	targets := m.ManagedTargets(t.Context())
	if len(targets) != 1 || len(targets[0].Reviewers) != 1 {
		t.Fatalf("targets %v", targets)
	}
	p := managed.Project{Name: "demo", Mode: mode, Target: targets[0].Target, Memory: "项目 A 背景", Worker: rt.Name(), Reviewer: rt.Name(), Rules: managed.Rules{Plan: "规则 A", Test: "核对边界"}}
	if mode == managed.Git {
		run := func(args ...string) {
			cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "user.name=Test", "-c", "user.email=moki@localhost"}, args...)...)
			cmd.Dir = p.Path
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s %v", out, err)
			}
		}
		run("init", "-b", "main")
		if err := os.WriteFile(filepath.Join(p.Path, "file.txt"), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
		run("add", "-A")
		run("commit", "-m", "base")
		if err := os.WriteFile(filepath.Join(p.Path, "unsaved"), []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := m.SaveManagedProject(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	return m, rt, p
}

func managedBatch(t *testing.T, m *Manager, p managed.Project, repeat int) ManagedBatch {
	t.Helper()
	q := ManagedBatch{ProjectID: p.ID, Revision: p.Revision, Demands: []managed.Demand{{Goal: "导入文件时保留内容", Criteria: "同名不覆盖", Minutes: 15, Interval: repeat}}}
	if p.Mode == managed.Git {
		q.Demands[0].Criteria += "\n新文件内容与原始相符"
	}
	v, err := m.PreviewManaged(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	q.Fingerprint = v.Fingerprint
	return q
}

const managedFixtureKey = "test-same-action-0001"

func managedStart(t *testing.T, m *Manager, p managed.Project, repeat int) managed.Run {
	t.Helper()
	rows, err := m.StartManaged(t.Context(), managedBatch(t, m, p, repeat), managedFixtureKey)
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.store.ManagedRun(t.Context(), rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func managedTick(t *testing.T, m *Manager, id string) managed.Run {
	t.Helper()
	ctx := t.Context()
	m.tickManaged(ctx, time.Now())
	m.Wait()
	r, err := m.store.ManagedRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if s := r.Step(); s != nil && s.State == managed.Running && s.Task != "" && r.Waiting == "" {
		task, err := m.store.GetTask(ctx, s.Task)
		if err == nil && busyStatus(task.Status) {
			if len(r.ControlFiles) > 0 && (s.Kind == managed.Test || s.Kind == managed.ControlTest) {
				// These turns spawn the recorder, a real test process and
				// (for the control) a separate Git checkout on local disk.
				start := time.Now()
				waitStatusFor(t, m.store, s.Task, store.TaskIdle, time.Minute)
				t.Logf("%s: recorded trial completed in %s", s.Kind, time.Since(start).Round(time.Millisecond))
			} else {
				waitStatus(t, m.store, s.Task, store.TaskIdle)
			}
		}
	}
	return r
}

func managedUntil(t *testing.T, m *Manager, id, state string) managed.Run {
	t.Helper()
	var r managed.Run
	for range 48 {
		r = managedTick(t, m, id)
		if r.State == state {
			return r
		}
		if r.State != managed.Running {
			break
		}
	}
	t.Fatalf("expected %s, got %+v %+v", state, r.Card(), r.Step())
	return r
}

var versionRE = regexp.MustCompile(`"交付版本":"([0-9a-f]{40,64})"`)

func managedScript(t *testing.T, mode string, rejectFirst bool) func(agent.Spec) string {
	t.Helper()
	var reviews, executions atomic.Int32
	return func(s agent.Spec) string {
		if !strings.Contains(s.Prompt, "项目 A 背景") || strings.Contains(s.Prompt, "项目 B 背景") || !strings.Contains(s.Prompt, "同名不覆盖") || s.SessionID != "" {
			t.Errorf("wrong snapshot or reused turn: %s", s.TaskID)
		}
		if _, err := os.Stat(filepath.Join(s.Workdir, "unsaved")); !os.IsNotExist(err) {
			t.Error("leaked source file")
		}
		switch {
		case strings.Contains(s.Prompt, "当前节点「拆分需求」"):
			if !s.ReadOnly || !strings.Contains(s.Prompt, "规则 A") {
				t.Error("planner permissions")
			}
			if mode == managed.Git {
				return `{"items":[{"criteria":[1]},{"criteria":[2]}]}`
			}
			return `{"items":[{"title":"复现","instruction":"找出原因"},{"title":"修复","instruction":"写入成果"}]}`
		case strings.Contains(s.Prompt, "当前节点「独立只读复核」") || strings.Contains(s.Prompt, "当前节点「测试与验收检查」") || strings.Contains(s.Prompt, "当前节点「核查报告依据」"):
			reviewing := strings.Contains(s.Prompt, "当前节点「独立只读复核」")
			if s.ReadOnly != (reviewing || mode == managed.Report) {
				t.Error("role permissions")
			}
			if !reviewing && !strings.Contains(s.Prompt, "核对边界") {
				t.Error("missing test instructions")
			}
			matches := versionRE.FindStringSubmatch(s.Prompt)
			if len(matches) < 2 {
				t.Errorf("no version in task %s", s.TaskID)
				return "invalid"
			}
			status := "pass"
			if reviewing && reviews.Add(1) == 1 && rejectFirst {
				status = "rework"
			}
			evidence := "检查第三个同名文件"
			if mode == managed.Git {
				evidence = "1. " + evidence + "\n2. 新文件逐字节比较一致"
			}
			return fmt.Sprintf(`{"status":%q,"version":%q,"evidence":%q}`, status, matches[1], evidence)
		default:
			if s.ReadOnly != (mode == managed.Report) {
				t.Error("execution permissions")
			}
			i := executions.Add(1)
			if rejectFirst && i == 3 && !strings.Contains(s.Prompt, "检查第三个同名文件") {
				t.Error("lost review evidence")
			}
			text := fmt.Sprintf("result %d", i)
			if mode == managed.Git {
				if err := os.WriteFile(filepath.Join(s.Workdir, "file.txt"), []byte(text), 0600); err != nil {
					t.Error(err)
				}
			}
			return text
		}
	}
}

func TestManagedGitReviewReworkAndDrift(t *testing.T) {
	m, rt, p := managedSetup(t, managed.Git)
	ctx := t.Context()
	rt.reply = managedScript(t, p.Mode, true)
	first := managedStart(t, m, p, 0)
	p.Memory = "项目 B 背景"
	if _, err := m.SaveManagedProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	r := managedUntil(t, m, first.ID, managed.Ready)
	if r.Repairs != 1 || r.Returns != 0 || r.Interventions != 0 || !r.Card().Reviewed || !r.Card().AgentDone || r.Approvals != 0 {
		t.Fatalf("bad summary %+v", r.Card())
	}
	if n, err := m.store.WaitingManaged(ctx); err != nil || n != 1 {
		t.Fatal("attention count", n, err)
	}
	if orig, _ := os.ReadFile(filepath.Join(p.Path, "file.txt")); string(orig) != "old" {
		t.Fatal("changed original")
	}
	if diff, err := m.ManagedDiff(ctx, r.ID, r.Revision, r.Head); err != nil || !strings.Contains(diff, "+result 3") || strings.Contains(diff, "private") {
		t.Fatal("patch", diff, err)
	}
	if _, err := m.ManagedDiff(ctx, r.ID, r.Revision, r.Base); err == nil {
		t.Fatal("old diff")
	}
	if _, err := m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Revision: first.Revision, Version: r.Head}); err == nil {
		t.Fatal("old confirmation")
	}
	task := r.Previous(managed.Execute).Task
	if err := m.Close(ctx, task); err == nil {
		t.Fatal("step can be closed")
	}
	if err := os.WriteFile(filepath.Join(r.Directory, "tamper"), []byte("v2"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Revision: r.Revision, Version: r.Head}); err == nil {
		t.Fatal("drift accepted")
	}
	blocked, _ := m.store.ManagedRun(ctx, r.ID)
	if blocked.Card().Reviewed || blocked.State != managed.Blocked || blocked.Step().Kind != managed.Verify {
		t.Fatal(blocked.Card())
	}
	if err := os.Remove(filepath.Join(r.Directory, "tamper")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ManagedAction(ctx, r.ID, managed.Command{Action: "retry", Revision: blocked.Revision}); err != nil {
		t.Fatal(err)
	}
	r = managedUntil(t, m, r.ID, managed.Ready)
	if _, err := m.ManagedAction(ctx, r.ID, managed.Command{Action: "return", Feedback: "补一个反例", Revision: r.Revision}); err != nil {
		t.Fatal(err)
	}
	next := managedUntil(t, m, r.ID, managed.Ready)
	if next.Head == r.Head || next.Returns != 1 {
		t.Fatal("stale repair")
	}
	if _, err := m.ManagedAction(ctx, next.ID, managed.Command{Action: "accept", Revision: next.Revision, Version: next.Head}); err != nil {
		t.Fatal(err)
	}
	cards, err := m.store.ManagedCards(ctx)
	if err != nil || len(cards) != 1 || cards[0].AcceptedAt == 0 || cards[0].Repairs != 1 || cards[0].Interventions != 2 {
		t.Fatal(cards, err)
	}
	if n, _ := m.store.WaitingManaged(ctx); n != 0 {
		t.Fatal(n)
	}
}

func TestManagedBatchReplayAndSchedule(t *testing.T) {
	ctx := t.Context()
	m, rt, p := managedSetup(t, managed.Report)
	rt.reply = managedScript(t, p.Mode, false)
	q := managedBatch(t, m, p, 30)
	q.Demands = append(q.Demands, managed.Demand{Goal: "other", Criteria: "同名不覆盖"})
	if _, err := m.StartManaged(ctx, q, managedFixtureKey); err == nil {
		t.Fatal("reused preview")
	}
	v, err := m.PreviewManaged(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.Fingerprint = v.Fingerprint
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			created, err := m.StartManaged(ctx, q, managedFixtureKey)
			if err != nil || len(created) != 2 {
				t.Errorf("start %v %v", created, err)
			}
		})
	}
	wg.Wait()
	cards, err := m.store.ManagedCards(ctx)
	if err != nil || len(cards) != 2 {
		t.Fatal("duplicate batch", cards, err)
	}
	q.Demands[0].Goal = "changed"
	if _, err := m.StartManaged(ctx, q, managedFixtureKey); err == nil {
		t.Fatal("key reused for changed goal")
	}
	repeating := cards[0]
	if repeating.Series == "" {
		repeating = cards[1]
	}
	r := managedUntil(t, m, repeating.ID, managed.Ready)
	r, err = m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Revision: r.Revision, Version: r.Head})
	if err != nil || r.NextAt == 0 {
		t.Fatal("missing schedule", err)
	}
	now := time.UnixMilli(r.NextAt).Add(time.Minute)
	for range 6 {
		wg.Go(func() { m.tickManaged(ctx, now) })
	}
	wg.Wait()
	m.Wait()
	cards, _ = m.store.ManagedCards(ctx)
	if len(cards) != 3 {
		t.Fatal("overlapping successors", cards)
	}
	old, _ := m.store.ManagedRun(ctx, r.ID)
	next, _ := m.store.ManagedRun(ctx, old.Superseded)
	if next.Series != r.Series || next.Predecessor != r.ID || old.Due() != 0 {
		t.Fatal("wrong series")
	}
	if _, err = m.ManagedAction(ctx, old.ID, managed.Command{Action: "resume_schedule", Revision: old.Revision}); err == nil {
		t.Fatal("old owner rearmed")
	}
	managedUntil(t, m, next.ID, managed.Ready)
}

func TestManagedReconnectAndStop(t *testing.T) {
	ctx := t.Context()
	m, rt, p := managedSetup(t, managed.Report)
	rt.reply = managedScript(t, p.Mode, false)
	r := managedStart(t, m, p, 0)
	link, _ := m.link(p.Node)
	m.Detach(link)
	r = managedTick(t, m, r.ID)
	if r.Waiting == "" || r.Step().Task == "" || r.State != managed.Running {
		t.Fatal(r.Card())
	}
	planned := r.Step().Task
	waiting := managedTick(t, m, r.ID)
	if waiting.Revision != r.Revision {
		t.Fatal("idle poll wrote another revision")
	}
	paused, err := m.ManagedAction(ctx, r.ID, managed.Command{Action: "pause", Revision: r.Revision})
	if err != nil {
		t.Fatal(err)
	}
	m.Attach(link)
	r = managedTick(t, m, r.ID)
	if r.Revision != paused.Revision || len(rt.prompts(planned)) != 0 {
		t.Fatal("started while paused")
	}
	if _, err = m.ManagedAction(ctx, r.ID, managed.Command{Action: "resume", Revision: r.Revision}); err != nil {
		t.Fatal(err)
	}
	r = managedTick(t, m, r.ID)
	waitStatus(t, m.store, planned, store.TaskIdle)
	// A new scheduler sees a final task row, not a request for another plan.
	m2 := New(m.store)
	m2.Attach(link)
	t.Cleanup(m2.Wait)
	r = managedTick(t, m2, r.ID)
	if r.Step().Kind != managed.Execute || len(rt.prompts(planned)) != 1 {
		t.Fatal("duplicate plan after restart", r.Card())
	}
	r, err = m2.ManagedAction(ctx, r.ID, managed.Command{Action: "stop", Revision: r.Revision})
	if err != nil || r.State != managed.Stopped {
		t.Fatal("stop", err)
	}
	m2.tickManaged(ctx, time.Now())
	m2.Wait()
	if _, err = m2.ManagedAction(ctx, r.ID, managed.Command{Action: "retry", Revision: r.Revision}); err == nil {
		t.Fatal("stopped job resumed")
	}
}

func TestManagedPlatformVerification(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("local executable fixture uses a POSIX script")
	}
	ctx := t.Context()
	m, rt, p := managedSetup(t, managed.Git)
	rt.reply = managedScript(t, p.Mode, false)
	path := filepath.Join(t.TempDir(), "adapter")
	script := []byte(`#!/usr/bin/env python3
import json,sys
q=json.load(sys.stdin)
assert q["action"]=="test.verify@1" and q["connection"]=="private" and q["project"]=="sample"
assert set(q["args"])=={"version","base","run_id","reference"}
print(json.dumps(dict(status="pass",operation=q["operation"],version=q["args"]["version"],evidence="suite A · 3/3")))
`)
	if err := os.WriteFile(path, script, 0700); err != nil {
		t.Fatal(err)
	}
	p.Check = "internal@1"
	grant := PackGrant{Action: managedTestAction, Binding: testBinding(p.Target), Provider: p.Check, Project: "sample", Connection: "private", Executable: path, SHA256: fmt.Sprintf("%x", sha256.Sum256(script))}
	if _, err := m.SaveManagedProject(ctx, p); err == nil {
		t.Fatal("ungranted adapter")
	}
	if err := m.ConfigurePacks("", nil, []PackGrant{grant}); err != nil {
		t.Fatal(err)
	}
	p, err := m.SaveManagedProject(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	r := managedStart(t, m, p, 0)
	r = managedUntil(t, m, r.ID, managed.Ready)
	check := r.Previous(managed.Receipt)
	if check == nil || check.Operation == "" || check.Version != r.Head || check.Output != "suite A · 3/3" {
		t.Fatal("receipt", check)
	}
	if err = os.WriteFile(path, []byte("changed"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Version: r.Head, Revision: r.Revision}); err == nil || !strings.Contains(err.Error(), "变更") {
		t.Fatal("adapter change", err)
	}
	if _, err = m.ManagedAction(ctx, r.ID, managed.Command{Action: "accept", Version: r.Head, Revision: r.Revision}); !errors.Is(err, store.ErrManagedConflict) {
		t.Fatal("stale", err)
	}
}
