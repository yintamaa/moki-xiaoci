package work

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/checkout"
	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/memory"
	"github.com/yintamaa/life-agent/pkg/workspace"
)

// Runtime choices come from the same workspace grants as ordinary turns.
// Read-only roles must be enforced by both the runtime and the executor.
type ManagedTarget struct {
	managed.Target
	KnowledgeUnavailable bool           `json:"knowledge_unavailable,omitempty"`
	Workers              []string       `json:"workers"`
	Reviewers            []string       `json:"reviewers"`
	Checks               []ManagedCheck `json:"checks"`
}

func managedRoles(info node.Info, workspace string) (workers, reviewers []string) {
	workers, reviewers = []string{}, []string{}
	for _, rt := range info.Runtimes {
		if !rt.Available(workspace) {
			continue
		}
		workers = append(workers, rt.Name)
		if info.ReadOnlyTurns && supportsReadOnly(rt.Name) {
			reviewers = append(reviewers, rt.Name)
		}
	}
	return
}

func (m *Manager) ManagedTargets(ctx context.Context) []ManagedTarget {
	out := []ManagedTarget{}
	for _, n := range m.Nodes(ctx) {
		if !n.Online || n.Info == nil || n.Info.ProjectDisabled || (!n.Local && (!n.Paired || n.ProjectAccess != "ready")) {
			continue
		}
		for _, ws := range n.Info.Workspaces {
			if ws.Path == "" {
				continue
			}
			t := ManagedTarget{Target: managed.Target{Node: n.Name, Workspace: ws.Name, Path: ws.Path, Worktree: ws.Worktree}}
			t.KnowledgeUnavailable = memory.NewWorkspace(n.Name, ws.Name, ws.Path).Key == ""
			t.Workers, t.Reviewers = managedRoles(*n.Info, ws.Name)
			t.Checks = m.managedChecks(t.Target)
			out = append(out, t)
		}
	}
	return out
}

var errManagedOffline = errors.New("等待执行电脑重新上线")
var errManagedSync = errors.New("等待电脑同步原任务")

func (m *Manager) managedLink(ctx context.Context, t managed.Target) (NodeLink, error) {
	l, err := m.link(t.Node)
	if err != nil {
		return nil, errManagedOffline
	}
	info := l.Info(ctx)
	if remote, ok := l.(*remoteLink); ok && remote.syncingTasks.Load() {
		return nil, errManagedSync
	}
	if _, local := localNode(l); !local && projectAccess(l, info) != "ready" || info.ProjectDisabled {
		return nil, errors.New("该执行电脑未开放项目访问，请核对配对权限和节点版本")
	}
	for _, w := range info.Workspaces {
		if w.Name == t.Workspace && w.Path == t.Path && w.Worktree == t.Worktree {
			return l, nil
		}
	}
	return nil, workspace.ErrMoved
}

func managedRequest(r *managed.Run, action string) node.ManagedRequest {
	q := node.ManagedRequest{Target: r.Project.Target, Mode: r.Project.Mode, Action: action, ID: r.ID, Base: r.Base, Head: r.Head}
	if action == managed.Freeze && r.WantsTestRecord() {
		q.Trial = managed.Test
	}
	if action == "agent" && len(r.RecordFiles()) > 0 {
		switch r.Step().Kind {
		case managed.Test:
			q.Trial = managed.Test
		case managed.ControlTest:
			q.Trial = managed.ControlTest
			if step := r.Previous(managed.Test); step != nil && step.Observation != nil {
				q.Expected = step.Observation.Args
				q.ExpectedRuntime = step.Observation.RuntimeID
			}
		}
		if q.Trial != "" {
			q.TrialFiles = r.RecordFiles()
		}
	}
	return q
}

func (m *Manager) managedCheckout(ctx context.Context, r *managed.Run, action string) (node.ManagedReceipt, error) {
	var out node.ManagedReceipt
	l, err := m.managedLink(ctx, r.Project.Target)
	if err != nil {
		return out, err
	}
	q := managedRequest(r, action)
	switch link := l.(type) {
	case LocalLink:
		out, err = link.N.ManagedCheckout(ctx, q)
	case *remoteLink:
		var raw json.RawMessage
		raw, err = link.callResult(ctx, "managed_checkout", q)
		if err == nil {
			err = json.Unmarshal(raw, &out)
		}
	default:
		return out, errors.New("当前节点不支持托管作业")
	}
	if err != nil {
		if strings.Contains(err.Error(), "unknown method") {
			return out, errors.New("请先更新执行电脑的节点以支持托管作业")
		}
		if _, e := m.link(r.Project.Node); e != nil {
			return out, errManagedOffline
		}
		return out, err
	}
	if out.ID != r.ID || action != "inspect" && (out.Directory == "" || r.Directory != "" && out.Directory != r.Directory) ||
		r.Project.Mode == managed.Git && (!checkout.Version(out.Base) || r.Base != "" && r.Base != out.Base ||
			action == managed.Freeze && !checkout.Version(out.Head) || (action == managed.Verify || action == "diff") && (out.Head != r.Head || !checkout.Version(out.Head))) {
		return out, errors.New("节点回执与目标、基线或交付版本不一致")
	}
	return out, nil
}

func (m *Manager) validateManaged(ctx context.Context, p *managed.Project, bind bool) (string, error) {
	if p.Archived {
		return "", errors.New("该项目已归档")
	}
	if err := p.Normalize(); err != nil {
		return "", err
	}
	if !ValidModelID(p.WorkerModel) || !ValidModelID(p.ReviewerModel) {
		return "", errors.New("模型 ID 格式不正确")
	}
	if _, err := m.managedLink(ctx, p.Target); err != nil {
		return "", err
	}
	targets := m.ManagedTargets(ctx)
	i := slices.IndexFunc(targets, func(t ManagedTarget) bool { return t.Target == p.Target })
	if i < 0 {
		return "", workspace.ErrMoved
	}
	t := targets[i]
	if !slices.Contains(t.Reviewers, p.Reviewer) {
		return "", errors.New("此项目缺少指定的只读规划和复核工具，请检查工具授权和节点版本")
	}
	if !slices.Contains(t.Workers, p.Worker) || p.Mode == managed.Report && !slices.Contains(t.Reviewers, p.Worker) {
		return "", errors.New("当前项目或执行模式无法使用所选工具")
	}
	if p.Worker == "traecli" {
		catalog, err := m.SessionModels(ctx, p.Node, p.Workspace, p.Worker)
		if err != nil {
			return "", err
		}
		if catalog.VerificationRequired {
			return "", errors.New(catalog.Warning)
		}
	}
	if bind {
		p.Binding = ""
	}
	if p.Check != "" {
		g, err := m.testGrant(*p)
		if err != nil {
			return "", err
		}
		if bind {
			p.Binding = digest(g)
		} else if p.Binding == "" {
			return "", errors.New("请确认测试平台绑定")
		}
	}
	receipt, err := m.managedCheckout(ctx, &managed.Run{ID: managedID(), Project: *p}, "inspect")
	return receipt.Base, err
}
func managedID() string { return "mj-" + strings.ToLower(rand.Text()) }

// CheckManagedProject is a read-only dry run. Neither the submitted text nor
// a project ID is persisted. Saving and starting will both check again.
func (m *Manager) CheckManagedProject(ctx context.Context, p managed.Project) (string, error) {
	p.Archived = false
	return m.validateManaged(ctx, &p, true)
}

func (m *Manager) SaveManagedProject(ctx context.Context, p managed.Project) (managed.Project, error) {
	return m.SaveManagedProjectOnce(ctx, p, "")
}

func (m *Manager) SaveManagedProjectOnce(ctx context.Context, p managed.Project, key string) (managed.Project, error) {
	create := p.ID == "" && p.Revision == 0 && !p.Archived
	if create {
		p.ID = "mp-" + strings.ToLower(rand.Text())
		if key != "" {
			if !managedKey.MatchString(key) {
				return p, errors.New("项目提交编号无效")
			}
			p.ID = "mp-" + digest("project/" + key)[:32]
		}
	} else {
		current, err := m.store.ManagedProject(ctx, p.ID)
		if err != nil {
			return p, err
		}
		if current.Revision != p.Revision {
			return p, store.ErrManagedConflict
		}
		if p.Archived {
			current.Archived = true
			p = current
		} else if p.Target != current.Target {
			return p, errors.New("执行电脑或目录已更换，请另建项目，避免混用记忆和草稿")
		}
	}
	if !p.Archived {
		if _, err := m.validateManaged(ctx, &p, true); err != nil {
			return p, err
		}
	}
	err := m.store.SaveManagedProject(ctx, &p)
	if create && key != "" && errors.Is(err, store.ErrManagedConflict) {
		first, e := m.store.ManagedProject(ctx, p.ID)
		p.Revision = 1
		if e == nil && first == p {
			return first, nil
		}
	}
	return p, err
}

type ManagedBatch struct {
	ProjectID   string           `json:"project_id"`
	Revision    int              `json:"revision"`
	Demands     []managed.Demand `json:"demands"`
	Fingerprint string           `json:"fingerprint,omitempty"`
	// Clients that cannot display the preview never opt into knowledge.
	WithKnowledge bool       `json:"with_knowledge,omitempty"`
	Selected      [][]string `json:"selected,omitempty"`
}
type ManagedPreview struct {
	Project     managed.Project       `json:"project"`
	Demands     []managed.Demand      `json:"demands"`
	Base        string                `json:"base"`
	Fingerprint string                `json:"fingerprint"`
	MaxItems    int                   `json:"max_items"`
	MaxRepairs  int                   `json:"max_repairs"`
	Knowledge   [][]managed.Reference `json:"knowledge,omitempty"`
}

func (m *Manager) PreviewManaged(ctx context.Context, q ManagedBatch) (ManagedPreview, error) {
	var v ManagedPreview
	p, err := m.store.ManagedProject(ctx, q.ProjectID)
	if err != nil {
		return v, err
	}
	if p.Revision != q.Revision {
		return v, store.ErrManagedConflict
	}
	if len(q.Demands) < 1 || len(q.Demands) > 8 {
		return v, errors.New("每次可以提交 1 到 8 条需求")
	}
	seen := map[managed.Demand]bool{}
	for i, d := range q.Demands {
		if err = d.Normalize(); err != nil {
			return v, fmt.Errorf("第 %d 条需求，%w", i+1, err)
		}
		if seen[d] {
			return v, errors.New("这批需求里有重复内容，请检查后提交")
		}
		seen[d] = true
		v.Demands = append(v.Demands, d)
	}
	base, err := m.validateManaged(ctx, &p, false)
	if err != nil {
		return v, err
	}
	v.Project, v.Base, v.MaxItems, v.MaxRepairs = p, base, managed.MaxItems, managed.MaxRepairs
	if q.WithKnowledge {
		for _, d := range v.Demands {
			refs, err := m.store.ManagedKnowledge(ctx, p, d)
			if err != nil {
				return v, err
			}
			v.Knowledge = append(v.Knowledge, refs)
		}
	}
	v.Fingerprint = digest(v)
	return v, nil
}

var managedKey = regexp.MustCompile("^[A-Za-z0-9_-]{12,100}$")

func (m *Manager) StartManaged(ctx context.Context, q ManagedBatch, key string) ([]managed.Card, error) {
	if !managedKey.MatchString(key) || q.Fingerprint == "" {
		return nil, errors.New("请先预览需求并提供唯一提交编号")
	}
	key, hash := "manual/"+key, digest(q)
	if previous, err := m.store.ManagedReplay(ctx, key, hash); err != nil || previous != nil {
		return previous, err
	}
	v, err := m.PreviewManaged(ctx, q)
	if err != nil {
		return nil, err
	}
	if q.Fingerprint != v.Fingerprint {
		if q.WithKnowledge {
			return nil, managed.ErrKnowledgeChanged
		}
		return nil, errors.New("需求、项目或基线已变化，请重新预览")
	}
	if len(q.Selected) != len(v.Knowledge) {
		return nil, managed.ErrKnowledgeChanged
	}
	now := time.Now()
	runs := make([]managed.Run, len(v.Demands))
	for i, d := range v.Demands {
		runs[i] = managed.New(managedID(), v.Project, d, now)
		runs[i].Base = v.Base
		if q.WithKnowledge {
			runs[i].Knowledge, err = managed.SelectReferences(v.Knowledge[i], q.Selected[i])
			if err != nil {
				return nil, err
			}
		}
	}
	return m.store.StartManaged(ctx, key, hash, runs, nil)
}

// Request the pinned patch on demand. Never include source in board summaries
// or accept arbitrary paths, Git arguments, hashes or repository URLs.
func (m *Manager) ManagedDiff(ctx context.Context, id string, revision int, version string) (string, error) {
	r, err := m.store.ManagedRun(ctx, id)
	if err != nil {
		return "", err
	}
	if r.Revision != revision || r.Project.Mode != managed.Git || r.Head == "" || r.Head != version {
		return "", store.ErrManagedConflict
	}
	out, err := m.managedCheckout(ctx, &r, "diff")
	if err != nil {
		return "", err
	}
	return out.Changes, nil
}
