package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/toolcmd"
)

type Codex struct {
	Path    string
	Sandbox string
}

func toolArguments(server, tool string, args any) string {
	if server == "cua_repl" && tool == "js" {
		var action struct{ Title string }
		raw, err := json.Marshal(args)
		if err == nil && json.Unmarshal(raw, &action) == nil && action.Title != "" {
			return clip(action.Title, 200)
		}
		return "操作浏览器或应用"
	}
	return compactJSON(args, 500)
}

func (c *Codex) Name() string { return "codex" }

func (c *Codex) path() string {
	if c.Path == "" {
		return "codex"
	}
	return c.Path
}

func (c *Codex) Detect(ctx context.Context) (string, error) { return version(ctx, c.path()) }

func (c *Codex) args(spec Spec) []string {
	a := []string{"exec", "--json", "--skip-git-repo-check", "-C", spec.Workdir}
	if spec.ReadOnly {
		a = append(a, "--sandbox", "read-only", "-c", `approval_policy="never"`)
	} else if c.Sandbox != "" {
		a = append(a, "--sandbox", c.Sandbox)
	}
	if spec.Model != "" {
		a = append(a, "-m", spec.Model)
	}
	if spec.Effort != "" {
		a = append(a, "-c", fmt.Sprintf("model_reasoning_effort=%q", spec.Effort))
	}
	if spec.ForkFrom != "" {
		a = append(a, "fork", spec.ForkFrom)
	} else if spec.SessionID != "" {
		a = append(a, "resume", spec.SessionID)
	}
	return append(a, "--", spec.Prompt)
}

func workspacePrompt(s Spec) string {
	if s.TaskID == "" || s.Effort != "persistent" || s.Chat != nil || s.ReadOnly {
		return s.Prompt
	}
	return "小刺工作区执行建议（用户明确要求优先）：合并独立检查，复用同一版本仍有效的验证结果。等待长任务优先用完成通知或阻塞等待。只能轮询时，连续两次无变化后逐步延长至 30–60 秒，只读新增日志。失败先定位原因，避免原样重复执行。按要求完成必要验证和持续监控，达标后及时交付。\n\n" + s.Prompt
}

// Run implements Runtime.
func (c *Codex) Run(ctx context.Context, spec Spec, emit func(Event)) error {
	spec.Prompt = workspacePrompt(spec)
	if spec.PublishInput != nil && !spec.ReadOnly {
		return c.runInteractive(ctx, spec, emit)
	}
	cmd := toolcmd.CommandContext(ctx, c.path(), c.args(spec)...)
	spec.configure(cmd)
	inheritChatProxy(ctx, cmd)
	cmd.Stdin = nil
	var last string
	var usage json.RawMessage
	var complete, failed bool
	err := runJSONL(ctx, cmd, func(line []byte) {
		var v codexEvent
		if json.Unmarshal(line, &v) != nil {
			failed = true
			return
		}
		if complete && (v.Type == "turn.completed" || v.Type == "item.completed" || v.Type == "item.started" || v.Type == "turn.started") {
			failed = true
			return
		}
		switch v.Type {
		case "turn.completed":
			complete = true
		case "turn.failed":
			failed = true
		case "turn.started":
			complete = false
			last = ""
		}
		ev, final, u := v.event()
		if final != "" {
			last = final
		}
		if u != nil {
			usage = u
		}
		if ev != nil {
			ev.At = time.Now()
			emit(*ev)
		}
	})
	if err == nil && (failed || !complete || strings.TrimSpace(last) == "") {
		err = errors.New("Codex 未返回本轮成功完成事件，请检查原会话")
	}
	res := Event{Type: EvResult, Text: last, At: time.Now()}
	if usage != nil {
		res.Usage = ParseTokenUsage(usage)
		res.Input = compactJSON(usage, 300)
	}
	if err != nil {
		res.IsError = true
		res.Text = err.Error()
	}
	emit(res)
	return err
}

// parseCodex maps one JSONL line to an Event. It also returns the latest
// agent message (final answer candidate) and turn usage when present.
func parseCodex(line []byte) (ev *Event, final string, usage json.RawMessage) {
	var v codexEvent
	if json.Unmarshal(line, &v) != nil {
		return nil, "", nil
	}
	return v.event()
}

type codexEvent struct {
	Type     string          `json:"type"`
	ThreadID string          `json:"thread_id"`
	Usage    json.RawMessage `json:"usage"`
	Message  string          `json:"message"`
	Error    struct {
		Message string `json:"message"`
	} `json:"error"`
	Item map[string]any `json:"item"`
}

func (v codexEvent) event() (ev *Event, final string, usage json.RawMessage) {
	str := func(k string) string { s, _ := v.Item[k].(string); return s }
	switch v.Type {
	case "thread.started":
		return &Event{Type: EvSession, SessionID: v.ThreadID}, "", nil
	case "turn.completed":
		return nil, "", v.Usage
	case "turn.failed":
		return &Event{Type: EvError, Text: v.Error.Message, IsError: true}, "", nil
	case "error":
		return &Event{Type: EvError, Text: v.Message, IsError: true}, "", nil
	case "item.started", "item.completed":
		done := v.Type == "item.completed"
		switch str("type") {
		case "agent_message":
			if done {
				return &Event{Type: EvText, Text: str("text")}, str("text"), nil
			}
		case "reasoning":
			if done && str("text") != "" {
				return &Event{Type: EvThinking, Text: clip(str("text"), 2000)}, "", nil
			}
		case "command_execution":
			if !done {
				return &Event{Type: EvTool, Tool: "shell", Input: clip(str("command"), 500)}, "", nil
			}
			out := str("aggregated_output")
			if code, ok := v.Item["exit_code"].(float64); ok && code != 0 {
				out = fmt.Sprintf("exit %d\n%s", int(code), out)
			}
			return &Event{Type: EvToolResult, Tool: "shell", Text: clip(out, 2000)}, "", nil
		case "file_change":
			if done {
				return &Event{Type: EvTool, Tool: "edit", Input: compactJSON(v.Item["changes"], 500)}, "", nil
			}
		case "mcp_tool_call":
			if !done {
				return &Event{Type: EvTool, Tool: str("server") + "." + str("tool"), Input: toolArguments(str("server"), str("tool"), v.Item["arguments"])}, "", nil
			}
		case "web_search":
			if !done {
				return &Event{Type: EvTool, Tool: "web_search", Input: clip(str("query"), 300)}, "", nil
			}
		case "error":
			// Codex reports config deprecations etc. as error items; they don't fail the turn.
			return &Event{Type: EvLog, Text: clip(str("message"), 500)}, "", nil
		}
	}
	return nil, "", nil
}
