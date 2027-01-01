package managed

import (
	"fmt"
	"strings"
	"testing"
)

func TestControlDisclosureDoesNotExcuseOmissions(t *testing.T) {
	const proof = "三份同名文件各自保留了原始字节。"
	const scope = "旧版实际对照按节点分工由后续步骤执行，本轮未运行旧版。"
	const answer = proof + scope
	r := comparison(t)
	if r.coverage(Test, answer) == nil {
		t.Fatal("missing machine observation")
	}
	r.Step().Observation = sample(false)
	for _, bad := range []string{
		scope, "1. " + scope, "全部通过。" + scope, proof + "本轮未运行旧版兼容测试。",
		proof + "本轮未运行候选。" + scope, proof + scope + "必测用例未执行。",
		proof + "测试失败，" + scope, proof + "旧版对照由后续步骤执行，本轮未运行旧版和本版。",
		proof + "本轮未运行旧版。候选未通过。", proof + "未执行测试，未运行旧版。",
	} {
		if r.coverage(Test, bad) == nil {
			t.Error("omission passed", bad)
		}
	}
	for _, valid := range []string{answer, proof + "本节点未执行基线对照。", proof + "本次未实际运行旧版。"} {
		if err := r.coverage(Test, valid); err != nil {
			t.Error(valid, err)
		}
	}
	if r.coverage(Review, answer) == nil {
		t.Error("overrode independent review")
	}
	q := r
	q.TestOnlyFiles = q.ControlFiles
	q.ControlFiles = nil
	if q.coverage(Test, answer) == nil {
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
	if strings.Contains(r.Prompt(), "局部修复") {
		t.Fatal("optimization leaked to planning")
	}
	result(&r, grouped)
	prompt := r.Prompt()
	for _, part := range []string{"每条独立分支", "局部修复", "现有断言", "原本正确"} {
		if !strings.Contains(prompt, part) {
			t.Error(part)
		}
	}
	if strings.Contains(comparison(t).Prompt(), "每条独立分支") || strings.Contains(firstGate(t).Prompt(), "每条独立分支") {
		t.Error("scope")
	}
}
