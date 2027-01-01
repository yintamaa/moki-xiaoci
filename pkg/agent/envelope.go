package agent

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const jsonSpace = " \t\r\n"

// Native CLIs can add metadata, nulls and arbitrary payloads. Only check
// their event envelopes. A tool's arguments, model names and business data
// are not protocol fields and may legitimately have case-sensitive keys.
func validEvent(data []byte) bool {
	return utf8.Valid(data) && validObject(data, 0)
}

func validObject(data []byte, depth int) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok {
			return false
		}
		// encoding/json matches struct fields case-insensitively, including
		// long s and Kelvin sign. Escaped keys are expanded by Token.
		key := strings.ToLower(strings.ToUpper(name))
		if seen[key] {
			return false
		}
		seen[key] = true
		var raw json.RawMessage
		if d.Decode(&raw) != nil || len(raw) == 0 {
			return false
		}
		switch key {
		case "is_error":
			if !bytes.Equal(raw, []byte("true")) && !bytes.Equal(raw, []byte("false")) {
				return false
			}
		case "result", "params", "request", "step_update", "turn", "thread", "item", "error":
			if depth < 2 && raw[0] == '{' && !validObject(raw, depth+1) {
				return false
			}
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}') && len(bytes.Trim(data[d.InputOffset():], jsonSpace)) == 0
}
