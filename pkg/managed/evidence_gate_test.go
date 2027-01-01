package managed

import (
	"encoding/json"
	"strings"
	"testing"
)

// The runner summary describes the full suite, including platform-specific
// tests. It must not be mistaken for a missing required assertion.
func TestRecordedUnittestSkips(t *testing.T) {
	const first = "1. 字典加空值时，筛选和排除返回互补的行。\n"
	const body = "2. 只传数组时筛选保留目标行，空条件筛选为空。"
	const reported = "最终 Ran 251 tests in 6.967s，OK (skipped=11)，记录器确认实际执行 240 项、失败 0 项、退出码 0。11 项跳过均为其他数据库特性条件，未跳过新增回归。"
	newRun := func() Run {
		r := comparison(t)
		r.Criteria = "含空值和字典时筛选与排除正确。\n原有查询行为不变，运行新增及相关测试。"
		o := sample(false)
		o.Total, o.Skipped, o.Suite, o.CaseSet = 240, 11, "unittest", strings.Repeat("e", 64)
		r.Step().Observation = o
		return r
	}
	t.Run("matches named observation", func(t *testing.T) {
		r := newRun()
		evidence := first + body + reported
		b, _ := json.Marshal(Decision{Status: "pass", Version: r.Head, Evidence: evidence})
		result(&r, string(b))
		if r.State != Running || r.Step().Kind != ControlTest || r.Previous(Test).Output != evidence {
			t.Fatalf("lost matching summary or failed to require the control: %s", r.Problem)
		}
	})
	for _, tc := range []struct {
		name, text string
		change     func(*Run)
	}{
		{"claim outside runner", body + reported, func(r *Run) { r.Step().Observation = nil }},
		{"missing names", body + reported, func(r *Run) { r.Step().Observation.CaseSet = "" }},
		{"interrupted", body + reported, func(r *Run) { r.Step().Observation.Interrupted = true }},
		{"different runner", body + reported, func(r *Run) { r.Step().Observation.Suite = "pytest" }},
		{"different skip count", body + strings.Replace(reported, "=11", "=1", 1), nil},
		{"different suite size", body + strings.Replace(reported, "251", "250", 1), nil},
		{"required all", body + reported, func(r *Run) { r.Criteria += "禁止跳过任何用例。" }},
		{"missing summary", body + "skipped=11", nil},
		{"critical missing", body + reported + "但新增回归被跳过。", nil},
		{"critical unverified", body + reported + "新断言未执行。", nil},
		{"another failure", body + reported + " 本版仍失败。", nil},
		{"second skipped", body + reported + " required scenario skipped", nil},
		{"summary only", "2. OK (skipped=11)", nil},
		{"hidden skipped", "2. 关键用例因平台不同而跳过。", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRun()
			if tc.change != nil {
				tc.change(&r)
			}
			if err := r.coverage(Test, first+tc.text); err == nil {
				t.Fatal("contradiction authorized pass")
			}
		})
	}
}

func TestIndependentReviewChangesBothProbeAndObservation(t *testing.T) {
	for _, tc := range []struct{ name, old, next string }{
		{"new conclusion on the same input", "一个原图重复导入两次", "  同名文件的内容不同  "},
		{"new labels on the same conclusion", "核对已有路径和写入逻辑，两版都只保留原始内容", "能依次读取三个文件的字节"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reviewed(t)
			result(&r, strings.Replace(compatibilityReview, tc.old, tc.next, 1))
			if r.FormatRetries != 1 || r.Evidence() == nil || strings.Contains(r.Prompt(), "三个文件的字节") || strings.Contains(r.Prompt(), "同名文件的内容不同") {
				t.Fatal("duplicate evidence, or opinion leaked to retry")
			}
			result(&r, compatibilityReview)
			if err := r.Evidence(); err != nil {
				t.Fatal(err)
			}
			s := r.Previous(Review)
			s.Proof.Checks[0].Probe = "同名文件的内容不同"
			var err error
			s.Output, err = r.renderReview(s.Proof)
			if err != nil {
				t.Fatal(err)
			}
			if r.Evidence() == nil {
				t.Fatal("accepted a repeated probe on recheck")
			}
		})
	}
}
