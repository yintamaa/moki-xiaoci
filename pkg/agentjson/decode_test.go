package agentjson

import (
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	type check struct {
		Met bool `json:"met"`
	}
	var checks []check
	if err := Decode("```json\r\n[{\"met\":true}]\r\n```", &checks); err != nil || len(checks) != 1 || !checks[0].Met {
		t.Fatal(err)
	}
	for _, bad := range []string{`[{"met":false,"m\u0065t":true}]`, `[{"Met":true}]`, `[{"met":true,"extra":"x"}]`, `[null]`, `[] []`, `null`} {
		if Decode(bad, &checks) == nil {
			t.Error(bad)
		}
	}
}

func TestModelFramingAndAtomicDecode(t *testing.T) {
	type status struct {
		Status string `json:"status"`
	}
	var dst status
	const ok = "\ufeff ```JSON\r\n{\"status\":\"safe\"}\r\n```"
	if err := DecodeReply(ok, &dst); err != nil || dst.Status != "safe" {
		t.Fatal(err, dst)
	}
	if Decode(ok, &dst) == nil {
		t.Fatal("relaxed machine receipt")
	}
	for _, raw := range []string{`{"status":"partial","extra":1}`, `{"status":"partial"} {}`, `{"status":"pass","status":"block"}`, "```json\n{}\n``", `true`, strings.Repeat("[", 20) + strings.Repeat("]", 20)} {
		if DecodeReply(raw, &dst) == nil || dst.Status != "safe" {
			t.Fatal(raw, dst)
		}
	}
}

func TestProtocolKeysCannotAliasViaCaseFolding(t *testing.T) {
	var d struct {
		Status string `json:"status"`
	}
	for _, s := range []string{`{"status":"block","ſtatus":"pass"}`, `{"\u017ftatus":"pass"}`} {
		if DecodeReply(s, &d) == nil {
			t.Fatal(s)
		}
	}
}
