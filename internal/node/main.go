package node

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/toolcmd"
)

// A ticket is issued only after the native runtime can accept input. It
// expires with this turn even when the task and session IDs are reused.
func (n *Node) InputTicket(taskID string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if s := n.sessions[taskID]; s != nil {
		return s.token
	}
	return ""
}

func (n *Node) Steer(ctx context.Context, taskID, ticket, text string) error {
	n.mu.Lock()
	var send agent.LiveInput
	if s := n.sessions[taskID]; s != nil && ticket != "" && ticket == s.token {
		send = s.input
	}
	n.mu.Unlock()
	if send == nil {
		return errors.New("本轮已结束或不支持追加，请刷新后重试")
	}
	return send(ctx, text)
}

type agyCache struct {
	modelCache
	owner *agent.Agy
}

func (n *Node) agyOptions(rows [][2]string) ModelCatalog {
	out := ModelCatalog{Default: n.cfg.Agy.Model}
	for _, model := range rows {
		out.Models = append(out.Models, ModelOption{ID: model[0], Name: model[1]})
	}
	return out
}

// Discovery has already checked the version, login and model list on this
// adapter. Clear its previous snapshot on a failed recheck.
func (n *Node) rememberAgyCheck(cli *agent.Agy, rows [][2]string) {
	cache := &n.agyModels
	cache.Lock()
	defer cache.Unlock()
	cache.owner, cache.result, cache.until = cli, n.agyOptions(rows), time.Time{}
	if len(rows) > 0 {
		cache.until = time.Now().Add(5 * time.Minute)
	}
}

func (n *Node) agyCatalog(ctx context.Context) ModelCatalog {
	// Discovery may update the cache under infoMu. Resolve the active
	// adapter before taking the catalog lock, never the other way round.
	cli, _ := n.activeRuntime("agy").(*agent.Agy)
	cache := &n.agyModels
	cache.Lock()
	defer cache.Unlock()
	if cache.owner == cli && time.Now().Before(cache.until) {
		return cache.result
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	bin := expandHome(n.cfg.Agy.Path)
	if cli != nil {
		bin = cli.Path
	}
	if bin == "" {
		bin = "agy"
	}
	cmd := toolcmd.CommandContext(ctx, bin, "models")
	cmd.Env = append(os.Environ(), "ANTIGRAVITY_CLI_CONFIG_DIR="+n.outside.agyDir)
	cmd.WaitDelay = 500 * time.Millisecond
	raw, err := cmd.CombinedOutput()
	out := ModelCatalog{Default: n.cfg.Agy.Model}
	// Do not surface CLI output on error: account verification URLs may include tokens.
	if err == nil {
		out = n.agyOptions(agent.AgyModels(string(raw)))
	}
	if ctx.Err() != nil {
		out.Warning = "agy 模型检测超时，请检查 agy 登录状态后重试。"
		return out
	}
	cache.until = time.Now().Add(5 * time.Minute)
	if len(out.Models) == 0 {
		cache.until = time.Now().Add(30 * time.Second)
		out.Warning = "未取得 agy 模型列表，可手填模型 ID。"
		if strings.Contains(strings.ToLower(string(raw)), "verify your account") || strings.Contains(string(raw), "Verification Required") {
			cache.until = time.Time{}
			out.VerificationRequired = true
			out.Warning = "agy 需要 Google 账号验证。请先在本机运行 agy login 完成验证。"
		}
	}
	cache.owner, cache.result = cli, out
	return out
}
