package managed

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestItemizedReviewReceipt(t *testing.T) {
	r := comparison(t)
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
