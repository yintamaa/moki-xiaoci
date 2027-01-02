package managed

import (
	"strings"
	"testing"
)

// An unsupported field cannot authorize anything. It also cannot turn
// an explicit contradiction into a second opportunity to approve.
func TestMalformedReviewDoesNotLoseUnexpectedFindings(t *testing.T) {
	for _, tc := range []struct {
		field, value string
		block        bool
	}{
		{"conclusion", `"当前版本仍能复现原问题"`, true},
		{"findings", `[{"description":"候选与预期不符，文件被覆盖"}]`, true},
		{"details", `{"answer":"the candidate still fails"}`, true},
		{"comment", `"旧版仍失败，但本版导入正常"`, false},
		{"extra", `true`, false},
		{"details", `{"reason":"找不到指定文件，需核对输入"}`, false},
	} {
		r := reviewed(t)
		text := strings.TrimSuffix(compatibilityReview, "}") + `,"` + tc.field + `":` + tc.value + "}"
		result(&r, text)
		if tc.block {
			if r.State != Blocked || r.FormatRetries != 0 {
				if r.State == Running {
					result(&r, compatibilityReview)
				}
				t.Errorf("lost objection in %s: %s; acceptable=%v", tc.field, r.State, r.Evidence() == nil)
			}
		} else if r.FormatRetries != 1 || r.State != Running {
			t.Errorf("lost format retry for %s", tc.field)
		}
	}
}

func TestReviewConflictRetryExcludesOnlyDesignatedInputs(t *testing.T) {
	add := func(receipt string) string { return strings.Replace(receipt, `"checks":`, `"extra":1,"checks":`, 1) }
	for _, replacement := range []struct {
		from, to string
		block    bool
	}{
		{`"item":1`, `"item":1,"finding":"候选仍能复现原问题"`, true},
		{`"item":1`, `"item":1,"details":{"probe":"候选仍能复现原问题"}`, true},
		{`"item":1`, `"item":1,"warnings":["the cand\u0069date still fails"]`, true},
		{`"input":"导入一张同名同内容原图，比较文件数"`, `"input":2,"finding":{"status":" REWORK "}`, true},
		{`"before":1,"after":1`, `"before":9007199254740992,"after":9007199254740993`, true},
		{`"before":1,"after":1`, `"before":1e400,"after":1e401`, true},
		{`"input":"导入一张同名同内容原图，比较文件数","before":1`, `"input":3,"before":2`, true},
		{`一个原图重复导入两次`, `排查候选仍能复现原问题的可能性`, false},
		{`导入一张同名同内容原图，比较文件数`, `输入字符串 the candidate still fails，比较其字节数`, false},
		{`"observed"`, `"extra":1,"observed"`, false},
	} {
		r := reviewed(t)
		text := strings.Replace(compatibilityReview, replacement.from, replacement.to, 1)
		if text == compatibilityReview {
			t.Fatal("wrong fixture")
		}
		result(&r, add(text))
		if replacement.block {
			if r.State != Blocked || r.FormatRetries != 0 {
				t.Errorf("lost conflict %s", replacement.to)
			}
		} else if r.State != Running || r.FormatRetries != 1 {
			t.Errorf("unexpected objection %s", replacement.to)
		}
	}
}
