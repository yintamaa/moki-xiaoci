package agent

import (
	"strings"
	"testing"
)

func TestWorkspacePrompt(t *testing.T) {
	for _, s := range []Spec{{TaskID: "a", Effort: "medium"}, {Effort: "persistent"}, {TaskID: "a", Effort: "persistent", ReadOnly: true}} {
		s.Prompt = "原始输入"
		if workspacePrompt(s) != s.Prompt {
			t.Fatal("changed unrelated input")
		}
	}
	for _, id := range []string{"", "resume"} {
		s := Spec{TaskID: "a", SessionID: id, Effort: "persistent", Prompt: "原始输入"}
		got := workspacePrompt(s)
		if !strings.HasSuffix(got, s.Prompt) || !strings.Contains(got, "阻塞等待") {
			t.Fatal(got)
		}
	}
}
