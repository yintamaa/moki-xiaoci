package work

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/managed"
	"github.com/yintamaa/life-agent/pkg/workflow"
)

const managedTestAction = "test.verify@1"

type ManagedCheck struct {
	Provider   string `json:"provider"`
	Project    string `json:"project"`
	Connection string `json:"connection"`
	Worker     string `json:"worker,omitempty"`
}

func testBinding(t managed.Target) string { return "managed/" + t.Node + "/" + t.Workspace }

func (m *Manager) managedChecks(t managed.Target) []ManagedCheck {
	result := []ManagedCheck{}
	for _, g := range m.packs.grants {
		if g.Action == managedTestAction && g.Binding == testBinding(t) && g.Provider != "" {
			c := ManagedCheck{g.Provider, g.Project, g.Connection, g.Actor}
			if !slices.Contains(result, c) {
				result = append(result, c)
			}
		}
	}
	return result
}

func (m *Manager) testGrant(p managed.Project) (PackGrant, error) {
	var grant PackGrant
	if strings.ContainsAny(p.Node+p.Workspace, "/\\") {
		return grant, errors.New("项目名称无法用于插件授权")
	}
	for _, g := range m.packs.grants {
		if g.Action != managedTestAction || g.Binding != testBinding(p.Target) || g.Provider != p.Check || g.Actor != "" && g.Actor != p.Worker {
			continue
		}
		if grant.Provider != "" {
			return grant, errors.New("同一项目下有重复测试插件授权，请核对配置")
		}
		grant = g
	}
	if grant.Provider == "" || grant.Connection == "" || grant.Project == "" || !strings.Contains(grant.Provider, "@") {
		return grant, errors.New("请在工作台配置中明确授权测试插件版本、连接和项目")
	}
	if p.Binding != "" && digest(grant) != p.Binding {
		return grant, errors.New("测试插件授权或版本已变更，请先恢复原绑定或核对后重新挂需求")
	}
	if f, err := os.Stat(grant.Executable); err != nil || !f.Mode().IsRegular() {
		return grant, errors.New("找不到已授权的测试插件文件")
	}
	if _, err := exec.LookPath(grant.Executable); err != nil {
		return grant, errors.New("测试插件不可执行，请核对程序路径和运行权限")
	}
	return grant, checkBinary(grant)
}

func (m *Manager) readManagedTest(ctx context.Context, r *managed.Run) (string, error) {
	grant, err := m.testGrant(r.Project)
	if err != nil {
		return "", err
	}
	if r.Project.Binding == "" || r.Head == "" || r.Step().Operation == "" {
		return "", errors.New("缺少授权、交付版本或测试操作编号")
	}
	invocation := workflow.Invocation{Operation: r.Step().Operation, Action: managedTestAction,
		Target: workflow.Target{Provider: grant.Provider, Connection: grant.Connection, Project: grant.Project}, Actor: grant.Actor,
		Args: map[string]string{"version": r.Head, "base": r.Base, "run_id": r.ID, "reference": r.Reference}}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	data, err := callReadAdapter(ctx, grant, invocation)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", errors.New("测试平台未在 45 秒内返回，请核对原测试状态再查询")
	}
	if err != nil {
		return "", err
	}
	if err = checkBinary(grant); err != nil {
		return "", err
	}
	return string(data), nil
}
