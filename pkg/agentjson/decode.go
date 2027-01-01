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
	// An actions wrapper containing review checks already needs five levels.
	if depth > 12 {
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
			if err != nil || !ok || seen[key] || !protocolKey(key) || !uniqueFields(d, depth+1) {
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
	case string, bool, json.Number:
		return true
	}
	return false
}

// Protocol field names are ASCII. Unicode simple folding in encoding/json
// would otherwise treat e.g. a long s as a second spelling of "status".
func protocolKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// Decode accepts a single object or array, optionally in a JSON fence.
// Fields must be lowercase and unique, and null is never a decision.
func Decode[T any](text string, out *T) error {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") && strings.HasSuffix(text, "```") && len(text) >= 6 {
		header, body, ok := strings.Cut(text, "\n")
		header = strings.TrimSpace(header)
		if ok && strings.HasSuffix(body, "\n```") && (header == "```json" || header == "```") {
			text = strings.TrimSpace(strings.TrimSuffix(body, "```"))
		}
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	if text == "" || text[0] != '{' && text[0] != '[' || !utf8.ValidString(text) || !uniqueFields(d, 0) {
		return errors.New("回执缺少明确的 JSON 字段，或包含重复、空值或无效字段")
	}
	d = json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	var decoded T
	if out == nil || d.Decode(&decoded) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("未收到约定的完整 JSON，请检查工具输出或节点说明")
	}
	*out = decoded
	return nil
}

// DecodeReply tolerates common presentation differences in an agent response.
// Machine receipts and message automation keep using the narrower Decode.
func DecodeReply[T any](text string, out *T) error {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "\ufeff"))
	if header, body, ok := strings.Cut(text, "\n"); ok && strings.EqualFold(strings.TrimSpace(header), "```json") {
		text = "```json\n" + body
	}
	return Decode(text, out)
}

// BareVerdict detects a verdict repeated in place of observations.
func BareVerdict(text string) bool {
	switch strings.Trim(strings.ToLower(strings.TrimSpace(text)), " .!。！") {
	case "", "ok", "yes", "pass", "passed", "true", "通过", "已通过", "全部通过", "成功", "无问题", "正常":
		return true
	}
	return false
}
