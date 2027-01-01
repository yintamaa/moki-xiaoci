package agentjson

import (
	"encoding/json"
	"strings"
	"testing"
)

// Model framing, duplicate keys and adjacent actions have all occurred in
// replies. A broken turn cannot leave a partially decoded action behind.
func FuzzReply(f *testing.F) {
	for _, raw := range []string{
		"通过\n```xiaoci\n[{\"op\":\"accept\"}]\n```",
		"\ufeff ```JSON\r\n{\"status\":\"pass\"}\r\n```",
		"````text\n```xiaoci\n{}\n```\n````",
		`{"status":"block","sta\u0074us":"pass"}`,
		`{"status":"pass","items":[{"n":1},{"n":null}]}`,
		`{"status":"pass","items":[{"n":1}]}`,
		`{"status":"pass"} {}`, `{"status":"`,
	} {
		f.Add(raw)
	}
	type action struct {
		Status string `json:"status"`
		Items  []struct {
			N int `json:"n"`
		} `json:"items,omitempty"`
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 64<<10 {
			t.Skip()
		}
		body, start, end, found, err := Block(raw, "xiaoci")
		if found && err == nil {
			if start < 0 || end > len(raw) || end < start || !strings.HasPrefix(raw[start:end], "```xiaoci") || !strings.Contains(raw[start:end], body) {
				t.Fatal("inconsistent command boundaries")
			}
			if _, _, _, _, err := Block(raw+"\n```xiaoci\n{}\n```", "xiaoci"); end == len(raw) && err == nil {
				t.Fatal("multiple actions accepted")
			}
		}
		dst := action{Status: "unchanged"}
		if err := DecodeReply(raw, &dst); err != nil {
			if dst.Status != "unchanged" || dst.Items != nil {
				t.Fatal("partial mutation")
			}
			return
		}
		// The normalized object must round-trip through the strict codec.
		normalized, err := json.Marshal(dst)
		if err != nil {
			t.Fatal(err)
		}
		var other action
		if err := Decode(string(normalized), &other); err != nil {
			t.Fatal(err)
		}
		if DecodeReply(raw+"\n{}", &other) == nil {
			t.Fatal("trailing object")
		}
	})
}
