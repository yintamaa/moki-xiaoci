//go:build unix

package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeEnvironmentAcrossNewAndResumedTurns(t *testing.T) {
	const id = "12345678-1234-1234-1234-123456789012"
	t.Setenv("MOKI_CASE", "parent")
	t.Setenv("MOKI_TOOLCHAIN", "from-node")
	// Each CLI checks both environment and the checkout from inside the child.
	const script = `#!/bin/sh
test "$MOKI_TOOLCHAIN" = from-node && test "$MOKI_CASE" = "$LIFEAGENT_TASK_ID" && test -n "$MOKI_CASE" && test "$PWD" -ef . || exit 17
printf '%s\n' "$MOKI_CASE" >> seen
case "$1" in
project) exit 0;;
thread)
  if [ "$2" = list ]; then echo '[{"threadId":"` + id + `","status":"completed"}]';exit 0;fi
  echo '{"threadId":"` + id + `","runId":"round","status":"completed","reply":"ok"}';;
-p) echo '{"type":"result","result":"ok"}';;
--disable-slash-commands)
  test "$ANTIGRAVITY_CLI_CONFIG_DIR" = agy-state || exit 18
  echo '{"event":"result","result":{"conversation_id":"` + id + `","status":"SUCCESS","response":"ok"}}';;
*)
  echo '{"type":"thread.started","thread_id":"` + id + `"}'
  echo '{"type":"item.completed","item":{"type":"agent_message","text":"ok"}}'
  echo '{"type":"turn.completed"}';;
esac
`
	bin := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, rt := range []Runtime{&Codex{Path: bin}, &ClaudeCode{Path: bin}, &Agy{Path: bin, ConfigDir: "agy-state"}, &Trae{Path: bin}, &T3{Path: bin}} {
		t.Run(rt.Name(), func(t *testing.T) {
			dir := t.TempDir()
			for n, tag := range []string{"case one", "case=two"} {
				s := Spec{Prompt: "test", Workdir: dir, Env: []string{"LIFEAGENT_TASK_ID=" + tag, "MOKI_CASE=" + tag}}
				if n > 0 {
					s.SessionID = id
				}
				var got Event
				err := rt.Run(t.Context(), s, func(e Event) {
					if e.Type == EvResult {
						got = e
					}
				})
				if err != nil || got.Text != "ok" || got.IsError {
					t.Fatalf("turn %d: %v %v", n, err, got)
				}
			}
			data, err := os.ReadFile(filepath.Join(dir, "seen"))
			n := 1
			if rt.Name() == "t3" {
				n = 2
			}
			if err != nil || string(data) != strings.Repeat("case one\n", n)+strings.Repeat("case=two\n", n) {
				t.Fatal(string(data), err)
			}
		})
	}
	if os.Getenv("MOKI_CASE") != "parent" {
		t.Fatal("mutated node environment")
	}
}

func TestTerminalReceiptOverridesPartialText(t *testing.T) {
	for _, tc := range []struct {
		name, stream string
		ok           bool
	}{
		{"whitespace", "\xef\xbb\xbf  {\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"done\"}}\r\n  {\"type\":\"turn.completed\"}\r\n", true},
		{"no-terminal", "{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"done\"}}\n", false},
		{"failed", "{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"done\"}}\n{\"type\":\"turn.failed\",\"error\":{\"message\":\"interrupted\"}}\n", false},
		{"truncated", "{\"type\":\"turn.completed\"}\n{\"type\":", false},
		{"late-message", "{\"type\":\"turn.completed\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"done\"}}\n", false},
		{"empty-codex", "{\"type\":\"turn.completed\"}\n", false},
		{"codex-duplicate", `{"type":"item.completed","item":{"type":"agent_message","text":"done"}}
{"type":"turn.failed","t\u0079pe":"turn.completed"}`, false},
		{"codex-ambiguous", `{"type":"item.completed","item":{"type":"agent_message","text":"unfinished","text":"done"}}
{"type":"turn.completed"}`, false},
		{"claude-ambiguous", `{"type":"result","is_error":true,"IS_ERROR":false,"result":"done"}`, false},
		{"claude-malformed", `{"type":"result","is_error":"true","result":"error"}
{"type":"result","result":"done"}`, false},
		{"claude-null", `{"type":"result","is_error":null,"result":"done"}`, false},
		{"agy-missing-status", `{"event":"result","result":{"conversation_id":"12345678-1234-1234-1234-123456789012","response":"error"}}
{"event":"result","result":{"conversation_id":"12345678-1234-1234-1234-123456789012","status":"SUCCESS","response":"done"}}`, false},
		{"agy-duplicate", `{"event":"result","result":{"conversation_id":"12345678-1234-1234-1234-123456789012","status":"FAILED","ſtatus":"SUCCESS","response":"done"}}`, false},
		{"agy-wrong-session", `{"event":"result","conversation_id":"12345678-1234-1234-1234-123456789012","result":{"conversation_id":"12345678-1234-1234-1234-123456789013","status":"SUCCESS","response":"done"}}`, false},
		{"claude-empty", "{\"type\":\"result\",\"result\":\"\"}\n", false},
		{"claude-double", "{\"type\":\"result\",\"is_error\":true,\"result\":\"error\"}\n{\"type\":\"result\",\"result\":\"done\"}\n", false},
		{"claude-incomplete", "{\"type\":\"assistant\"}\n", false},
		{"claude-failed", "{\"type\":\"result\",\"subtype\":\"error_max_turns\",\"result\":\"done\"}\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "data"), []byte(tc.stream), 0600); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(dir, "tool")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat data\n"), 0700); err != nil {
				t.Fatal(err)
			}
			var rt Runtime = &Codex{Path: bin}
			if strings.HasPrefix(tc.name, "claude") {
				rt = &ClaudeCode{Path: bin}
			} else if strings.HasPrefix(tc.name, "agy") {
				rt = &Agy{Path: bin}
			}
			var result Event
			err := rt.Run(t.Context(), Spec{Workdir: dir, Prompt: "test"}, func(e Event) {
				if e.Type == EvResult {
					result = e
				}
			})
			if (err == nil) != tc.ok || result.IsError == tc.ok || tc.ok && result.Text != "done" || !tc.ok && result.Text == "done" {
				t.Fatalf("err=%v result=%+v", err, result)
			}
		})
	}
}
