package managed

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestItemizedReviewReceipt(t *testing.T) {
	r := comparison(t)
	// Simulate a single-review job frozen before the two-review rollout.
	r.CompareBehavior = false
	r.Steps = append(r.Steps[:len(r.Steps)-2], r.Steps[len(r.Steps)-1])
	r.Criteria = "首参数发生 skip 不能影响第二个值\n异常后测试正常运行"
	r.Step().Observation = sample(false)
	result(&r, `{"status":"pass","version":"candidate","evidence":"1. 模拟跳过后第二值正确\n2. 模拟异常后逐项执行"}`)
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧实现的第二值抛出断言错误"}`)
	r.Begin(start, "review")
	if r.Step().Proof == nil || !strings.Contains(r.Prompt(), `"checks"`) || strings.Contains(r.Prompt(), "模拟跳过后第二值正确") {
		t.Fatal("missing isolated probe request")
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() Run {
		var other Run
		if err := json.Unmarshal(data, &other); err != nil || other.Step().Proof == nil {
			t.Fatal("lost review contract on restart", err)
		}
		return other
	}
	const valid = `{"status":"pass","version":"candidate","checks":[{"item":1,"probe":"首参 fixture:skipped，后两项使用不同值","observed":"回调清理后两个正常参数均能返回各自的值"},{"item":2,"probe":"首参改为 ValueError","observed":"触发异常后执行下一项的断言"}]}`
	const lesson = "调用方抛错后应确认下一项仍能按自己的参数取值"
	nested := strings.Replace(valid, `"}]}`, `","lesson":"`+lesson+`"}]}`, 1)
	for _, reply := range []string{
		nested,
		strings.Replace(valid, `"checks":`, `"lesson":"`+lesson+`","checks":`, 1),
		strings.Replace(nested, "触发异常后执行下一项的断言", "推演：触发异常后执行下一项的断言。未实际运行。", 1),
	} {
		check := restore()
		check.Result(reply, start)
		if err := check.Evidence(); err != nil || check.Previous(Review).Lesson != lesson ||
			strings.Contains(check.Previous(Review).Output, lesson) {
			t.Errorf("lost review or mixed lesson with proof: %v", err)
		}
	}
	for _, bad := range []string{
		strings.Replace(nested, `"checks":`, `"lesson":"另一项","checks":`, 1),
		strings.Replace(nested, `"item":1`, `"item":1,"lesson":"另一项"`, 1),
		strings.Replace(nested, `"lesson"`, `"extra"`, 1),
		strings.Replace(valid, "触发异常后执行下一项的断言", "推演：触发异常后执行下一项的断言。外层测试未实际运行。", 1),
		decision(&r, "pass"),
		strings.Replace(valid, `"checks"`, `"evidence":"直接验收","checks"`, 1),
		strings.Replace(valid, `"item":2`, `"item":1`, 1),
		strings.Replace(valid, `"probe"`, `"probe":"另一个","probe"`, 1),
		strings.Replace(valid, "首参改为 ValueError", "异常后测试正常运行", 1),
		strings.Replace(valid, "首参改为 ValueError", "通过", 1),
		strings.Replace(valid, "首参改为 ValueError", "n/a", 1),
		strings.Replace(valid, "首参改为 ValueError", "首参 fixture:skipped，后两项使用不同值", 1),
		strings.Replace(valid, "触发异常后执行下一项的断言", "回调清理后两个正常参数均能返回各自的值", 1),
		strings.Replace(valid, "触发异常后执行下一项的断言", "第二项未验证", 1),
		strings.Replace(valid, "触发异常后执行下一项的断言", "通过", 1),
		strings.Replace(valid, "触发异常后执行下一项的断言", `结果\n3. 新的一项`, 1),
		strings.Replace(valid, "candidate", "other", 1),
	} {
		check := restore()
		check.Result(bad, start)
		if check.Step().Kind != Review || check.FormatRetries != 1 || check.Evidence() == nil {
			t.Fatalf("accepted invalid checks: %s", bad)
		}
	}
	got := restore()
	got.Result(valid, start)
	if err := got.Evidence(); err != nil || !strings.Contains(got.Previous(Review).Output, "首参改为 ValueError") {
		t.Fatal("missing checks", err)
	}
	got.Previous(Review).Proof.Checks[1].Observed = "修改了观察"
	if got.Evidence() == nil {
		t.Fatal("accepted changed evidence")
	}
	for _, verdict := range []string{"blocked", "rework"} {
		for _, malformed := range []string{
			`{"status":"` + verdict + `","unexpected":"有反例"}`,
			`{"\u0073tatus":"` + verdict + `","unexpected":"有反例"}`,
			`{"status":"` + verdict + `","status":"pass","evidence":"混合"}`,
			`{"status":"` + verdict + `","evidence":"未收全`,
			`{"status":"` + verdict + `","version":"other","evidence":"发现异常"}`,
		} {
			check := restore()
			check.Result(malformed, start)
			if check.State != Blocked || check.Repairs != 0 || check.FormatRetries != 0 {
				t.Errorf("discarded a potential objection on an automatic retry: %s", malformed)
			}
		}
		mixed := restore()
		mixed.Result(strings.Replace(valid, "pass", verdict, 1), start)
		if mixed.State != Blocked || mixed.FormatRetries != 0 {
			t.Fatalf("retried explicit %s with contradictory checks", verdict)
		}
		got := restore()
		got.Result(decision(&got, verdict), start)
		if verdict == "blocked" && got.State != Blocked || verdict == "rework" && got.Repairs != 1 {
			t.Fatalf("lost %s", verdict)
		}
	}
}

func TestReviewMismatchIsNotAFormatRetry(t *testing.T) {
	const finding = "候选仍能复现原问题，文件名相同会覆盖原件"
	contradiction := strings.Replace(compatibilityReview, "核对已有路径和写入逻辑，两版都只保留原始内容", finding, 1)
	for _, v := range []string{
		contradiction,
		strings.Replace(contradiction, `"checks"`, `"extra":true,"checks"`, 1),
		strings.Replace(contradiction, "候选", `\u5019\u9009`, 1),
		strings.Replace(contradiction, finding, "the candidate still fails on a second import", 1),
		strings.Replace(compatibilityReview, `"checks"`, `"lesson":"本版仍会抛出未处理异常","checks"`, 1),
		strings.Replace(compatibilityReview, `"item":1`, `"item":1,"lesson":"实际检查中当前版本未修复原问题"`, 1),
		`{"status":"pass","version":"candidate","evidence":"当前版本与预期不符"}`,
	} {
		r := reviewed(t)
		result(&r, v)
		if r.State != Blocked || r.Step().State != "failed" || r.FormatRetries != 0 ||
			r.Step().Task == "" || r.Step().Lesson != "" || r.Evidence() == nil {
			t.Errorf("lost contrary finding: %s", v)
		}
	}
	// An input describing a hypothetical error is not itself an observation.
	// The malformed receipt still needs a fresh review before it can pass.
	r := reviewed(t)
	result(&r, `{"status":"pass","checks":[{"probe":"如果当前版本与预期不符会怎样"}]}`)
	if r.State != Running || r.FormatRetries != 1 || r.Evidence() == nil || strings.Contains(r.Prompt(), "会怎样") {
		t.Fatal("a hypothetical probe became a verdict or leaked into retry")
	}
	result(&r, compatibilityReview)
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	// Acceptance must recheck both reviews, including records from older hubs.
	r.Previous(Review).Lesson = finding
	if r.Evidence() == nil {
		t.Fatal("contradictory lesson survived final verification")
	}
}

func TestReworkGetsIndependentCompatibilityReview(t *testing.T) {
	r := comparison(t)
	runTests := func() {
		r.Step().Observation = sample(false)
		result(&r, decision(&r, "pass"))
		r.Step().Observation = sample(true)
		result(&r, strings.Replace(`{"status":"reproduced","version":"VERSION","evidence":"旧实现覆盖了原有文件"}`, "VERSION", r.Head, 1))
	}
	runTests()
	result(&r, `{"status":"rework","version":"candidate","evidence":"前一轮的具体建议"}`)
	result(&r, compatibilityReview)
	if r.Step().Kind != Execute || !strings.Contains(r.Prompt(), "前一轮的具体建议") {
		t.Fatal("lost objections")
	}
	result(&r, "根据建议重新交付")
	r.Begin(start, "freeze")
	r.Head = "repaired"
	r.Step().Version = r.Head
	if !r.SetControl(true, []string{"test_files.py"}, start) {
		t.Fatal(r.Problem)
	}
	r.Complete("frozen", start)
	runTests()
	first := `{"status":"pass","version":"repaired","checks":[{"item":1,"probe":"相同文件名下写入两段数据","observed":"旧数据保留并成功读取新文件"}]}`
	second := `{"status":"pass","version":"repaired","checks":[{"item":1,"probe":"同一输入发送两次，中间取消写入","observed":"核对基线与本版的回滚和读取分支，原始内容都保留"}],"preserved":{"input":"中途取消后读取文件内容","before":["原始内容"],"after":["原始内容"]}}`
	result(&r, first)
	if r.Step().Kind != Review || r.Evidence() == nil {
		t.Fatal("missing second review gate")
	}
	keep, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	copyRun := func() Run {
		var c Run
		if err := json.Unmarshal(keep, &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, bad := range []string{"前一轮的具体建议", "旧数据保留并成功读取新文件", "根据建议重新交付", "相同文件名下写入两段数据"} {
		if strings.Contains(r.Prompt(), bad) {
			t.Fatal("prior judgement in prompt", bad)
		}
	}
	if worker, read := r.Role(); worker != r.Project.Reviewer || !read || !strings.Contains(r.Prompt(), "基线原本正确") {
		t.Fatal("expected a separate read-only comparison")
	}
	for _, variant := range []string{"task", "duplicate", "invalid", "stale", "missing", "retry", "conflict", "rework", "blocked"} {
		t.Run(variant, func(t *testing.T) {
			v := copyRun()
			original := v.Current - 1
			if variant == "retry" {
				result(&v, "invalid")
				if v.Step().Kind != Review || !strings.Contains(v.Prompt(), "基线原本正确") {
					t.Fatal("retry lost role")
				}
			}
			if variant == "rework" || variant == "blocked" {
				result(&v, strings.Replace(`{"status":"VERDICT","version":"repaired","evidence":"本版在取消写入时丢失旧文件"}`, "VERDICT", variant, 1))
				if v.Evidence() == nil || variant == "blocked" && v.State != Blocked || variant == "rework" && (v.Repairs != 2 || v.Step().Kind != Execute) {
					t.Fatal("lost counterexample", variant)
				}
				return
			}
			if variant == "duplicate" {
				result(&v, first)
			} else {
				result(&v, second)
			}
			switch variant {
			case "task":
				v.Steps[original].Task = v.Previous(Review).Task
			case "invalid":
				v.Steps[original].State = "invalid"
			case "stale":
				v.Steps[original].Version = "original"
			case "missing":
				v.Steps[original].Proof = nil
			case "conflict":
				v.Steps[original].Proof.Checks[0].Observed = "本版未验证"
			case "retry":
				if err := v.Evidence(); err != nil {
					t.Fatal(err)
				}
				return
			}
			if v.Evidence() == nil {
				t.Fatal("accepted invalid second opinion", variant)
			}
		})
	}
	result(&r, second)
	if err := r.Evidence(); err != nil || r.Step().Kind != Verify {
		t.Fatal("valid comparison", err)
	}
}
