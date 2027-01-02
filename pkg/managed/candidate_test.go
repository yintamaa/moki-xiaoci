package managed

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestControlDisclosureDoesNotExcuseOmissions(t *testing.T) {
	const proof = "三份同名文件各自保留了原始字节。"
	const scope = "旧版实际对照按节点分工由后续步骤执行，本轮未运行旧版。"
	const assigned = "旧版执行由独立步骤验证，本轮未运行旧版。"
	const deferred = "旧版实测留给指定对照步骤，本轮未运行旧版。"
	const reserved = "未运行旧版，不推测其结果。"
	const answer = proof + scope
	r := comparison(t)
	if r.coverage(Test, answer) == nil || r.coverage(Test, proof+reserved) == nil {
		t.Fatal("missing machine observation")
	}
	r.Step().Observation = sample(false)
	for _, bad := range []string{
		scope, "1. " + scope, reserved, "1. " + reserved,
		proof + "未运行旧版及候选，不推测其结果。",
		proof + "未运行旧版，不推断本版结果。",
		proof + "未运行旧版，不推测其结果，候选未通过。",
		proof + reserved + "关键用例未执行。",
		assigned, deferred, "1. " + deferred, "全部通过。" + scope,
		"未修改交付文件，未执行旧版对照。", "未执行旧版对照，未修改项目文件。",
		proof + "本轮未运行旧版兼容测试。",
		proof + "旧版执行由独立步骤验证，本轮未运行候选。",
		proof + "旧版执行由独立步骤验证，本轮未运行旧版或本版。",
		proof + assigned + "缺少测试。",
		proof + deferred + "候选未通过。",
		proof + "旧版实测留给指定对照步骤，本轮未运行候选。",
		proof + "未修改交付文件，未执行候选测试。",
		proof + "未运行旧版对照及新增用例。",
		proof + "未执行旧版对照，尚未验证本版。",
		proof + "未执行旧版对照。测试仍然失败。",
		proof + "未修改交付文件，未实际执行基线对照。关键测试跳过。",
		proof + "本轮未运行候选。" + scope, proof + scope + "必测用例未执行。",
		proof + "测试失败，" + scope, proof + "旧版对照由后续步骤执行，本轮未运行旧版和本版。",
		proof + "本轮未运行旧版。候选未通过。", proof + "未执行测试，未运行旧版。",
	} {
		if r.coverage(Test, bad) == nil {
			t.Error("omission passed", bad)
		}
	}
	for _, valid := range []string{
		answer, proof + assigned, proof + deferred, proof + reserved,
		proof + "本轮未运行旧版，不推测其结果。",
		proof + "未执行基线对照，不推断基线会失败。",
		proof + "未修改交付文件，未执行旧版对照。",
		proof + "未运行旧版对照，未修改项目文件。",
		proof + "未实际执行基线对照。",
		proof + "本节点未执行基线对照。",
		proof + "本次未实际运行旧版。",
	} {
		if err := r.coverage(Test, valid); err != nil {
			t.Error(valid, err)
		}
	}
	if r.coverage(Review, answer) == nil || r.coverage(Review, proof+reserved) == nil {
		t.Error("overrode independent review")
	}
	q := r
	q.TestOnlyFiles = q.ControlFiles
	q.ControlFiles = nil
	if q.coverage(Test, answer) == nil || q.coverage(Test, proof+reserved) == nil {
		t.Error("no comparison scheduled")
	}
	q = r
	q.Project.Check = "remote"
	if q.coverage(Test, answer) == nil {
		t.Error("external run")
	}
	q = r
	q.Criteria = "核对原件\n核对副本"
	if q.coverage(Test, "1. "+answer+"\n2. 副本逐字节与原文件一致。") != nil || q.coverage(Test, "1. "+answer+"\n2. "+scope) == nil {
		t.Error("item boundary")
	}
	result(&r, fmt.Sprintf(`{"status":"pass","version":"candidate","evidence":%q}`, answer))
	if r.Step().Kind != ControlTest || r.Evidence() == nil || r.Previous(Test).Output != answer {
		t.Fatal("control required, original receipt retained", r.Problem)
	}
	r.Step().Observation = sample(true)
	result(&r, `{"status":"reproduced","version":"candidate","evidence":"旧实现覆盖了原有文件"}`)
	result(&r, firstReview)
	result(&r, compatibilityReview)
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	r.Previous(ControlTest).Observation = nil
	if r.Evidence() == nil {
		t.Fatal("missing control proof")
	}
}

func TestBranchCheckBelongsToImplementation(t *testing.T) {
	r := demand(t, Git)
	r.Goal = "修复同名文件丢失"
	r.Begin(start, "")
	r.Complete("clone", start)
	plan := r.Prompt()
	result(&r, grouped)
	prompt := r.Prompt()
	r.Feedback = "在写入新文件后，老文件丢失"
	repair := r.Prompt()
	probe := firstGate(t).Prompt()
	compatibility := reviewed(t).Prompt()
	test := comparison(t).Prompt()
	for _, part := range []string{"每条独立分支", "局部修复", "现有断言", "原本正确", "另一种合法表示", "交叉输入", "哪条断言会失败", "对每条独立路径", "不能用其他分支的测试代替"} {
		if !strings.Contains(prompt, part) || !strings.Contains(repair, part) {
			t.Error("missing implementation check", part)
		}
		for _, p := range []string{plan, test, probe, compatibility} {
			if strings.Contains(p, part) && part != "现有断言" && part != "原本正确" {
				t.Error("implementation leaked", part)
			}
		}
	}
	if !strings.Contains(repair, "适用范围和相反条件") || strings.Contains(prompt, "适用范围和相反条件") {
		t.Error("repair scope")
	}
	for _, review := range []string{probe, compatibility} {
		for _, part := range []string{"本版实际错误和测试缺口", "最小错误改法", "现有断言", "无法核实关键条件"} {
			if !strings.Contains(review, part) || strings.Contains(plan, part) || strings.Contains(test, part) {
				t.Error("review scope", part)
			}
		}
	}
}

func TestTestOnlyScopeRequiresCandidateAndDoesNotClaimControl(t *testing.T) {
	const actual = "新增用例实测每次写入结束位置为 2、4、7，整段缓冲区与预期一致。"
	const scope = "按本节点要求未运行旧版对照，不推断旧实现会失败。"
	r := fixed(t)
	r.Goal = "仅补充测试。为连续调用增加边界覆盖。"
	if !r.SetControl(false, []string{"test_files.py"}, start) {
		t.Fatal(r.Problem)
	}
	r.Complete("frozen", start)
	if r.coverage(Test, actual+scope) == nil {
		t.Fatal("no recorded results")
	}
	r.Step().Observation = sample(false)
	for _, bad := range []string{
		scope, "1. " + scope, "全部通过。" + scope,
		actual + "旧版对照由下一步执行，本轮未运行旧版。",
		actual + "旧版执行由独立步骤验证，本轮未运行旧版。",
		actual + "旧版实测留给指定对照步骤，本轮未运行旧版。",
		actual + "本版未运行。" + scope, actual + scope + "必测用例未通过。",
		actual + "按本节点要求未运行旧版兼容用例。", actual + "本次未执行旧版和候选。",
		actual + "按本节点要求未运行旧版对照，新用例未执行。",
	} {
		if r.coverage(Test, bad) == nil {
			t.Error("ignored a finding", bad)
		}
	}
	if r.coverage(Review, actual+scope) == nil {
		t.Fatal("outside tester scope")
	}
	for _, ok := range []string{scope, "本轮未运行旧版。", "按分工未执行基线对照。"} {
		if err := r.coverage(Test, actual+ok); err != nil {
			t.Error(ok, err)
		}
	}
	data, _ := json.Marshal(Decision{Version: r.Head, Status: "pass", Evidence: actual + scope})
	result(&r, string(data))
	if r.Step().Kind != Review || r.Previous(Test).Output != actual+scope || r.CheckControl() == nil || !strings.Contains(r.Prompt(), "只交付测试") {
		t.Fatal("should advance to test-only review and retain receipt", r.State, r.Problem)
	}
	result(&r, firstReview)
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	r.Previous(Test).Observation = nil
	if r.Evidence() == nil {
		t.Fatal("missing original evidence")
	}
}
