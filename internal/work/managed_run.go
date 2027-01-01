package work

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/memory"
	"github.com/yintamaa/life-agent/pkg/regression"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

// The scheduler owns dispatch, never the lifecycle of a browser page. A
// revision is the write fence between the executor, other devices and stop.
func (m *Manager) tickManaged(ctx context.Context, now time.Time) {
	runs, err := m.store.DueManaged(ctx, now)
	if err != nil {
		slog.Warn("list managed runs", "err", err)
		return
	}
	for _, r := range runs {
		if ctx.Err() != nil {
			return
		}
		m.automationMu.Lock()
		if m.managedActive == nil {
			m.managedActive = map[string]context.CancelFunc{}
		}
		if m.updating || m.managedActive[r.ID] != nil {
			m.automationMu.Unlock()
			continue
		}
		step, cancel := context.WithTimeout(ctx, 90*time.Second)
		m.managedActive[r.ID] = cancel
		m.bg.Add(1)
		m.automationMu.Unlock()
		go func() {
			defer m.bg.Done()
			defer cancel()
			defer func() { m.automationMu.Lock(); delete(m.managedActive, r.ID); m.automationMu.Unlock() }()
			if err := m.advanceManaged(step, r.ID, r.Revision, now); err != nil && !errors.Is(err, store.ErrManagedConflict) && !errors.Is(err, context.Canceled) {
				slog.Warn("advance managed run", "id", r.ID, "err", err)
			}
		}()
	}
}

func (m *Manager) advanceManaged(ctx context.Context, id string, revision int, now time.Time) error {
	r, err := m.store.ManagedRun(ctx, id)
	if err != nil || r.Revision != revision || r.Due() == 0 || r.Due() > now.UnixMilli() {
		return err
	}
	before := digest(r)
	switch {
	case r.CancelTask != "":
		err = m.finishManagedStop(ctx, &r)
		if err != nil {
			return err
		}
	case r.State == managed.Accepted:
		return m.repeatManaged(ctx, &r, now)
	case r.Step() == nil:
		r.Block("找不到待执行的步骤，请查看历史记录", now)
	case now.UnixMilli() >= r.Deadline:
		if s := r.Step(); s.Task != "" && s.State == managed.Running {
			r.CancelTask = s.Task
		}
		r.Block("已到本轮时限，请核对已有结果后决定是否继续", now)
		if r.CancelTask != "" {
			r.Waiting = "等待确认原任务停止"
		}
	default:
		if r.Step().State == "pending" {
			if r.State != managed.Running {
				return nil
			}
			// Persist the identity before touching a model, the filesystem or an
			// adapter. A missing task row is safe: Create always inserts before RPC.
			r.Begin(now, "managed-"+strings.ToLower(rand.Text()))
			if err = m.store.SaveManaged(ctx, &r); err != nil {
				return err
			}
			before = digest(r)
		}
		if r.Step().State != managed.Running {
			return errors.New("托管步骤状态不一致")
		}
		deadline, cancel := context.WithDeadline(ctx, time.UnixMilli(r.Deadline))
		err = m.runManagedStep(deadline, &r)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case errors.Is(err, errManagedOffline) || errors.Is(err, errManagedSync):
			r.Waiting = err.Error()
		case err != nil:
			if errors.Is(err, context.DeadlineExceeded) {
				err = errors.New("步骤已到时限，请核对执行记录后重试")
				if s := r.Step(); s != nil && s.State == managed.Running && s.Task != "" {
					r.CancelTask = s.Task
				}
			}
			r.Block(err.Error(), time.Now())
		}
	}
	if digest(r) == before {
		return nil
	}
	return m.store.SaveManaged(ctx, &r)
}

func (m *Manager) runManagedStep(ctx context.Context, r *managed.Run) error {
	s := r.Step()
	if s.Agent() {
		return m.runManagedAgent(ctx, r)
	}
	now := time.Now
	switch s.Kind {
	case managed.Prepare:
		if r.Base == "" {
			source, err := m.managedCheckout(ctx, r, "inspect")
			if err != nil {
				return err
			}
			if r.Predecessor != "" {
				last, err := m.store.ManagedRun(ctx, r.Predecessor)
				if err != nil {
					return err
				}
				if last.Base == source.Base && last.Head != last.Base {
					return errors.New("上轮候选尚未纳入当前基线，已避免重复修改，请核对后再试")
				}
			}
			r.Base = source.Base
			if err = m.store.SaveManaged(ctx, r); err != nil {
				return err
			}
		}
		out, err := m.managedCheckout(ctx, r, managed.Prepare)
		if err != nil {
			return err
		}
		r.Directory = out.Directory
		s.Version = r.Base
		r.Complete("基线 "+r.Base+"\n"+r.Directory, now())
	case managed.Freeze:
		if r.Project.Mode == managed.Git && r.Head != "" && len(r.ControlFiles) > 0 {
			// A comparison restart is pinned to an already sealed commit.
			// Never seal unreviewed edits made while the run was blocked.
			if _, err := m.managedCheckout(ctx, r, managed.Verify); err != nil {
				return err
			}
		} else if r.Project.Mode == managed.Git {
			out, err := m.managedCheckout(ctx, r, managed.Freeze)
			if err != nil {
				return err
			}
			r.Head, r.Changes = out.Head, out.Changes
			s.Version = r.Head
			if r.WantsTestRecord() {
				if out.Delta == nil {
					return errors.New("执行电脑尚不支持回归对照，请更新节点后重试")
				}
				if !r.SetControl(out.Delta.Source, out.Delta.Tests, now()) {
					return nil
				}
			}
		} else {
			r.Head, r.Changes = r.ReportVersion(), "已记录报告正文摘要"
			s.Version = r.Head
		}
		r.Complete(r.Head+"\n"+r.Changes, now())
	case managed.Receipt:
		if _, err := m.managedCheckout(ctx, r, managed.Verify); err != nil {
			return err
		}
		data, err := m.readManagedTest(ctx, r)
		if err != nil {
			return err
		}
		r.Result(data, now())
	case managed.Verify:
		if err := m.verifyManaged(ctx, r); err != nil {
			return err
		}
		at := now()
		r.Complete("测试与独立复核均对应当前版本，等待本人验收", at)
		r.State, r.ReadyAt = managed.Ready, at.UnixMilli()
	default:
		return errors.New("无法识别托管步骤，已停止")
	}
	return nil
}

func (m *Manager) verifyManaged(ctx context.Context, r *managed.Run) error {
	if err := r.Evidence(); err != nil {
		return err
	}
	if err := m.store.CheckManagedReviews(ctx, r); err != nil {
		return err
	}
	if r.Project.Mode == managed.Git {
		if _, err := m.managedCheckout(ctx, r, managed.Verify); err != nil {
			return err
		}
	}
	if r.Project.Check != "" {
		if _, err := m.testGrant(r.Project); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) runManagedAgent(ctx context.Context, r *managed.Run) error {
	s, p := r.Step(), r.Project
	t, err := m.store.GetTask(ctx, s.Task)
	if errors.Is(err, sql.ErrNoRows) {
		if r.State == managed.Paused {
			return nil
		}
		if _, err = m.managedLink(ctx, p.Target); err != nil {
			return err
		}
		// A scheduled job and a retry must not start a test against a
		// changed or withdrawn binding, even if the old receipt is cached.
		if p.Check != "" {
			if _, err := m.testGrant(p); err != nil {
				return err
			}
		}
		runtime, read := r.Role()
		if read {
			if err = m.store.ReserveReadOnlyTask(ctx, s.Task); err != nil {
				return err
			}
		}
		req := managedRequest(r, "agent")
		latest, err := m.store.ManagedRun(ctx, r.ID)
		if err != nil {
			return err
		}
		if latest.Revision != r.Revision || latest.State != managed.Running {
			return store.ErrManagedConflict
		}
		var query string
		// Planning only groups requirements. The execution node prepends
		// repository hints after the stored instruction has been built.
		if p.Mode == managed.Git && (s.Kind == managed.Execute || s.Kind == managed.Test || s.Kind == managed.Review) {
			query = r.Title + "\n" + r.Goal + "\n" + r.Criteria
		}
		t, err = m.Create(ctx, CreateReq{Node: p.Node, Runtime: runtime, Model: r.Model(), Workspace: p.Workspace, codeQuery: query, WorkspaceTarget: &workspace.Location{Path: p.Path, Worktree: p.Worktree},
			Title: clip(p.Name+" · "+r.Title+" · "+s.Title, 150), Instruction: r.Prompt(), Automatic: true, managed: &req, reservedID: s.Task, readOnly: read})
		if err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	if t.Node != p.Node || t.Workspace != p.Workspace || t.Runtime != s.Runtime || t.Model != r.Model() || !t.Automatic || t.WorkspaceTarget == nil || !t.WorkspaceTarget.Matches(p.Path, p.Worktree) {
		return errors.New("原任务执行目标与委托不一致，请检查任务")
	}
	count, pending, denied, err := m.store.ManagedApprovals(ctx, s.Task)
	if err != nil {
		return err
	}
	r.Approvals += count - s.Approvals
	s.Approvals = count
	r.NeedsApproval = pending || t.Status == store.TaskWaiting
	r.Waiting = ""
	if busyStatus(t.Status) {
		if r.NeedsApproval {
			r.Waiting = "等待你处理工具审批"
			return nil
		}
		if _, err := m.managedLink(ctx, p.Target); err != nil {
			if errors.Is(err, errManagedSync) || errors.Is(err, errManagedOffline) {
				return err
			}
			r.CancelTask = s.Task
			return err
		}
		if t.Status == store.TaskQueued {
			r.Waiting = "等待执行电脑调度"
		}
		return nil
	}
	if denied || pending {
		return errors.New("工具审批被拒绝、过期或未确认，请先核对原任务")
	}
	if t.Status != store.TaskIdle {
		reason := t.Error
		if reason == "" {
			reason = "执行被取消或没有成功结束，已保留记录"
		}
		return errors.New(reason)
	}
	wantDir := r.Directory
	if p.Mode == managed.Report {
		wantDir = p.Path
	} else if s.Kind == managed.ControlTest {
		wantDir = strings.ReplaceAll(wantDir, "\\", "/") + "-" + s.Task + "/checkout"
		t.Workdir = strings.ReplaceAll(t.Workdir, "\\", "/")
	}
	if wantDir == "" || t.Workdir != wantDir {
		return errors.New("实际工作目录与本次约定不符，未采纳结果")
	}
	if len(r.RecordFiles()) > 0 && (s.Kind == managed.Test || s.Kind == managed.ControlTest) {
		s.Observation, err = m.trialObservation(ctx, s.Task)
		if err != nil {
			return err
		}
	}
	if s.Kind == managed.Review {
		if err := m.store.CheckManagedReviews(ctx, r); err != nil {
			return err
		}
	}
	paused := r.State == managed.Paused
	if paused {
		r.State = managed.Running
	}
	r.Result(t.Result, time.Now())
	if s.Kind == managed.Review && s.State == "passed" && r.Project.Mode == managed.Git {
		ws := m.memoryWorkspace(ctx, t)
		// A generic test-file hint from a second review must not
		// displace an actual lesson from the primary reviewer.
		if s.Lesson == "" && (s.Proof == nil || s.Proof.Preserved == nil) && len(r.ControlFiles) > 0 && r.CheckControl() == nil {
			s.Lesson = memory.RegressionNote(ws, r.Title, r.Goal, r.Criteria, r.ControlFiles)
		}
		if _, ok := memory.ReviewedLesson(s.Lesson, ws); !ok || !memory.AllowsProjectLesson(r.Title, r.Goal, r.Criteria) {
			s.Lesson = ""
		}
	}
	if paused && r.State == managed.Running {
		r.State = managed.Paused
	}
	return nil
}

func (m *Manager) trialObservation(ctx context.Context, task string) (*regression.Observation, error) {
	seq, err := m.store.LastEventSeq(ctx, task, node.EvRegression)
	if err != nil || seq == 0 {
		return nil, err
	}
	events, err := m.store.TaskEvents(ctx, task, seq-1, 1)
	if err != nil {
		return nil, err
	}
	var ev agent.Event
	if len(events) != 1 || events[0].Type != node.EvRegression || json.Unmarshal(events[0].Payload, &ev) != nil {
		return nil, errors.New("缺少执行节点的本次回归记录")
	}
	o, err := regression.ReadObservation([]byte(ev.Input))
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (m *Manager) finishManagedStop(ctx context.Context, r *managed.Run) error {
	t, err := m.store.GetTask(ctx, r.CancelTask)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if busyStatus(t.Status) {
		r.Waiting = "等待执行电脑确认停止"
		if _, err := m.link(t.Node); err == nil {
			_ = m.Cancel(ctx, t.ID)
		}
		return nil
	}
	r.CancelTask, r.Waiting = "", ""
	return nil
}

// Repeats are opt-in and only the latest accepted instance can trigger the
// next one. Changing or archiving the project suspends its old delegation.
func (m *Manager) repeatManaged(ctx context.Context, r *managed.Run, now time.Time) error {
	p, err := m.store.ManagedProject(ctx, r.Project.ID)
	if err != nil {
		return err
	}
	if p != r.Project || p.Archived {
		r.SchedulePaused = true
		r.Problem = "项目记忆或授权已变更，后续作业已暂停，请按最新项目重新挂需求"
		return m.store.SaveManaged(ctx, r)
	}
	next := managed.New(managedID(), p, r.Demand, now)
	next.Knowledge = r.Knowledge
	next.Series, next.Predecessor = r.Series, r.ID
	_, err = m.store.StartManaged(ctx, "repeat/"+r.ID, digest(r.Demand), []managed.Run{next}, r)
	if errors.Is(err, managed.ErrKnowledgeChanged) {
		r.SchedulePaused = true
		r.Problem = "已确认的项目知识已变化，后续作业已暂停，请重新挂需求并核对引用"
		return m.store.SaveManaged(ctx, r)
	}
	return err
}

func (m *Manager) ManagedAction(ctx context.Context, id string, q managed.Command) (managed.Run, error) {
	r, err := m.store.ManagedRun(ctx, id)
	if err != nil {
		return r, err
	}
	if r.CancelTask != "" {
		return r, errors.New("正在确认上一步已停止，请稍后再操作")
	}
	if q.Revision != r.Revision {
		return r, store.ErrManagedConflict
	}
	if q.Action == "accept" && r.State == managed.Ready {
		if q.Version != r.Head {
			return r, store.ErrManagedConflict
		}
		if err = m.verifyManaged(ctx, &r); err != nil {
			if !errors.Is(err, errManagedOffline) && !errors.Is(err, errManagedSync) {
				// Invalidate the old ready state, retain the receipts and let the
				// user re-run the verification or return the candidate for repair.
				r.Current--
				r.Step().State = managed.Running
				r.ReadyAt = 0
				r.Block(err.Error(), time.Now())
				if e := m.store.SaveManaged(ctx, &r); e != nil {
					return r, e
				}
			}
			return r, err
		}
	}
	if q.Action == "resume_schedule" {
		p, err := m.store.ManagedProject(ctx, r.Project.ID)
		if err != nil {
			return r, err
		}
		if p != r.Project || p.Archived {
			return r, store.ErrManagedConflict
		}
	}
	if err = r.Control(q, time.Now()); err != nil {
		return r, err
	}
	if q.Action == "stop" {
		if s := r.Step(); s != nil && s.State == managed.Stopped && s.Task != "" {
			r.CancelTask, r.Waiting = s.Task, "等待确认原任务停止"
		}
	}
	if err = m.store.SaveManaged(ctx, &r); err != nil {
		return r, err
	}
	if q.Action == "accept" {
		m.learnManaged(ctx, &r)
	}
	if q.Action == "stop" {
		m.automationMu.Lock()
		if cancel := m.managedActive[id]; cancel != nil {
			cancel()
		}
		m.automationMu.Unlock()
		if r.CancelTask != "" {
			_ = m.Cancel(ctx, r.CancelTask)
		}
	}
	return r, nil
}
