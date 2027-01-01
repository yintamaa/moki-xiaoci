package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeEventEnvelopes(t *testing.T) {
	for _, s := range []string{"{}\f", "{}\u00a0", "\v{}", "\ufeff\f{}"} {
		if validEvent(eventLine([]byte(s))) {
			t.Fatalf("discarded an invalid frame delimiter %q", s)
		}
	}
	if !validEvent(eventLine([]byte(" \ufeff\t{}\r\n"))) {
		t.Fatal("valid BOM or whitespace rejected")
	}
	for _, data := range []string{
		`{"type":"item.completed","item":{"type":"mcp_tool_call","arguments":{"Owner":"A","owner":"B","status":null}}}`,
		`{"id":2,"result":{"thread":{"id":"a"},"additional":null}}`,
		`{"event":"step_update","step_update":{"text_delta":"中文 ","step_type":"agent_response"}}`,
		`{"type":"result","subtype":"success","modelUsage":{"Example":{},"example":{}},"result":"{}","is_error":false}`,
	} {
		if !validEvent([]byte(data)) {
			t.Errorf("rejected native metadata %s", data)
		}
	}
	for _, data := range []string{
		`{"params":{"turn":{"status":"failed","ſtatus":"completed"}}}`,
		`{"result":{"thread":{"id":"a","id":"b"}}}`,
		`{"type":"control_request","request":{"subtype":"cancel","Subtype":"approve"}}`,
		`{"type":"result","is_error":[],"result":"done"}`,
		`{"a":1} {"b":2}`, `{"a":1,}`, `{"a":`, `null`, `{}]`, "{\"\xff\":1}",
	} {
		if validEvent([]byte(data)) {
			t.Errorf("accepted ambiguous event %s", data)
		}
	}
}

func FuzzNativeEvent(f *testing.F) {
	for _, s := range []string{`{"type":"result"}`, `{"event":"result","result":{"status":null}}`, `{"params":{"thread":{"id":"1"}}}`, `{"type":null`, `{"is_error":false}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 64<<10 {
			t.Skip()
		}
		if validEvent([]byte(raw)) {
			if !json.Valid([]byte(raw)) || validEvent([]byte(raw+`{}`)) {
				t.Fatal("invalid or multiple events accepted")
			}
		}
		value, _ := json.Marshal(raw)
		d := `{"status":` + string(value) + `,"ſtatu\u0073":"completed"}`
		if validEvent([]byte(d)) || validEvent([]byte(`{"result":`+d+`}`)) {
			t.Fatal("accepted ambiguous terminal status")
		}
		if !validEvent([]byte(`{"type":"result","result":` + strings.TrimSpace(string(value)) + `}`)) {
			t.Fatal("normal string result rejected")
		}
	})
}
