package managed

import (
	"strings"
	"testing"
)

func TestOnlyRequirementsCanEnterPlans(t *testing.T) {
	req := "1. 保留 3.14；2. 处理异常；分支不变\n\n3. 新增断言"
	for _, bad := range []string{
		`{"items":[{"criteria":[1,2]}]}`,
		`{"items":[{"criteria":[1,2,2,3]}]}`,
		`{"items":[{"criteria":[1,2,4]}]}`,
		`{"items":[{"criteria":[]},{"criteria":[1,2,3]}]}`,
		`{"items":[{"criteria":[1,2,3],"instruction":"必须改这一处"}]}`,
		`{"items":[{"criteria":[1,2,3],"title":"推测的原因"}]}`,
		`{"items":[{"criteria":[1,2,3.0]}]}`,
		`{"items":[{"criteria":[1,2,3]}],"blocked":"已有结论"}`,
		single,
	} {
		if _, _, err := groups(bad, req); err == nil {
			t.Fatalf("unsafe plan %s", bad)
		}
	}
	steps, blocked, err := groups(`{"items":[{"criteria":[1,3]},{"criteria":[2]}]}`, req)
	if err != nil || blocked != "" || len(steps) != 2 || steps[0].Instruction != "1. 保留 3.14\n3. 新增断言" || steps[1].Instruction != "2. 处理异常；分支不变" {
		t.Fatal(steps, blocked, err)
	}
	if _, blocked, err = groups(`{"blocked":"缺少需求"}`, req); err != nil || blocked != "缺少需求" {
		t.Fatal(err)
	}
}

func TestBlindGitReviewAndAcceptanceRecheck(t *testing.T) {
	r := demand(t, Git)
	r.Begin(start, "")
	r.Complete("clone", start)
	r.Feedback = "前序观点"
	result(&r, grouped)
	result(&r, "自评通过")
	seal(&r)
	r.Changes = "过期的人工描述"
	blind := func() {
		t.Helper()
		p := r.Prompt()
		for _, cue := range []string{"自评通过", "前序观点", "过期的人工描述", "测试者结论", "已有产出"} {
			if strings.Contains(p, cue) {
				t.Fatalf("leaked %s to %s", cue, r.Step().Kind)
			}
		}
		if !strings.Contains(p, r.Head) || !strings.Contains(p, r.Criteria) {
			t.Fatal("artifact missing")
		}
	}
	blind()
	result(&r, strings.ReplaceAll(decision(&r, "pass"), "三份文件内容均已核对", "测试者结论，文件列表已比对"))
	blind()
	result(&r, decision(&r, "pass"))
	if err := r.Evidence(); err != nil {
		t.Fatal(err)
	}
	r.Previous(Test).Output = "缺少证据"
	if r.Evidence() == nil {
		t.Fatal("accepted contradictory result")
	}
}

func TestReportVerificationHidesOpinions(t *testing.T) {
	r := demand(t, Report)
	result(&r, single)
	result(&r, "正式报告正文")
	seal(&r)
	result(&r, decision(&r, "pass"))
	r.Feedback = "上一轮判断"
	p := r.Prompt()
	if !strings.Contains(p, "正式报告正文") || strings.Contains(p, "三份文件内容均已核对") || strings.Contains(p, "上一轮判断") {
		t.Fatal(p)
	}
}
