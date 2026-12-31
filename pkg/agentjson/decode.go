// Package agentjson validates structured agent replies before host actions.
package agentjson

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// encoding/json accepts repeated keys and case-insensitive matches. Reject
// ambiguous decisions before decoding, including keys inside plan items.
func uniqueFields(d *json.Decoder, depth int) bool {
	if depth > 4 {
		return false
	}
	t, err := d.Token()
	if err != nil || t == nil {
		return false
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if err != nil || !ok || seen[key] || strings.ToLower(key) != key || !uniqueFields(d, depth+1) {
				return false
			}
			seen[key] = true
		}
		t, err = d.Token()
		return err == nil && t == json.Delim('}')
	case json.Delim('['):
		for d.More() {
			if !uniqueFields(d, depth+1) {
				return false
			}
		}
		t, err = d.Token()
		return err == nil && t == json.Delim(']')
	}
	switch t.(type) {
	case string, bool:
		return true
	}
	return false
}

// Decode accepts a single object or array, optionally in a JSON fence.
// Fields must be lowercase and unique, and null is never a decision.
func Decode(text string, out any) error {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") && strings.HasSuffix(text, "```") && len(text) >= 6 {
		header, body, ok := strings.Cut(text, "\n")
		header = strings.TrimSpace(header)
		if ok && (header == "```json" || header == "```") {
			text = strings.TrimSpace(strings.TrimSuffix(body, "```"))
		}
	}
	if !utf8.ValidString(text) || !uniqueFields(json.NewDecoder(strings.NewReader(text)), 0) {
		return errors.New("回执缺少明确的 JSON 字段，或包含重复、空值或无效字段")
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("未收到约定的完整 JSON，请检查工具输出或节点说明")
	}
	return nil
}

// BareVerdict detects a verdict repeated in place of observations.
func BareVerdict(text string) bool {
	switch strings.Trim(strings.ToLower(strings.TrimSpace(text)), " .!。！") {
	case "", "ok", "yes", "pass", "passed", "true", "通过", "已通过", "全部通过", "成功", "无问题", "正常":
		return true
	}
	return false
}
