package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForkCommands(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "cli")
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
echo "$@" > args
case "$1" in
exec) echo '{"type":"thread.started","thread_id":"child"}'
      echo '{"type":"item.completed","item":{"type":"agent_message","text":"ok"}}'
      echo '{"type":"turn.completed"}' ;;
*) echo '{"type":"system","subtype":"init","session_id":"child"}';echo '{"type":"result","result":"ok"}' ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	for rt, expected := range map[Runtime]string{&ClaudeCode{Path: bin}: "--resume parent --fork-session", &Codex{Path: bin}: "fork parent -- next"} {
		var session, result string
		err := rt.Run(context.Background(), Spec{Workdir: dir, ForkFrom: "parent", Prompt: "next"}, func(e Event) {
			if e.Type == EvSession {
				session = e.SessionID
			}
			if e.Type == EvResult {
				result = e.Text
			}
		})
		b, _ := os.ReadFile(filepath.Join(dir, "args"))
		if err != nil || session != "child" || result != "ok" || !strings.Contains(string(b), expected) {
			t.Fatalf("%s %s %v", b, session, err)
		}
	}
}
