package work

import (
	"strings"
	"testing"
)

func TestDecisionBlocksRejectAmbiguityAndReadRealChecks(t *testing.T) {
	start := "```xiaoci\n"
	end := "\n```"
	review := `{"actions":[{"op":"review","note":"n1","verdict":"accepted","checks":[{"criterion":"console","met":true,"evidence":"CLI returned 0"}]}]}`
	body := strings.Replace(review, "CLI returned 0", "CLI returned ```", 1)
	text := "before\n" + start + body + end + "\nafter"
	acts, found, err := parseActions(strings.ReplaceAll(text, "\n", "\r\n"))
	if !found || err != nil || len(acts) != 1 || len(acts[0].Checks) != 1 || acts[0].Checks[0].Evidence != "CLI returned ```" {
		t.Fatal(acts, found, err)
	}
	if StripActions(text) != "before\n\nafter" {
		t.Fatal(StripActions(text))
	}
	for _, empty := range []string{"[]", `{"actions":[]}`} {
		for _, msg := range []string{"已整理报告。\n" + start + empty + end, start + empty + end + "\n已整理报告。"} {
			if a, found, err := parseActions(msg); err != nil || found || len(a) != 0 || StripActions(msg) != "已整理报告。" {
				t.Fatal("no-op retried a completed chat turn", a, found, err)
			}
		}
	}
	for _, raw := range []string{"[]", `{"actions":[]}`, `[{"op":"cancel","note":"n1"},{"op":"typo"}]`, review + end + "\n" + start + review, review + end + "\n" + start + "["} {
		if a, found, err := parseActions(start + raw + end); !found || err == nil || len(a) > 0 {
			t.Fatal(raw)
		}
	}
	for _, prose := range []string{"引用示例 ```team-plan\n{}\n```", "````md\n```team-plan\n{}\n```\n````"} {
		if _, found, err := parsePlan(prose); found || err != nil {
			t.Fatal("example became plan")
		}
	}
}
