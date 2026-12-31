package agentjson

import "testing"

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
