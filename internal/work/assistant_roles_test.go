package work

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/agent"
	"github.com/yintamaa/life-agent/pkg/roles"
)

func TestReviewMethodFollowsOriginalCriteria(t *testing.T) {
	const label = "源码推演（未执行代码）"
	n := store.Note{Instruction: "只做静态推演", DoneWhen: []string{"上界应包含 10"}}
	if !strings.Contains(reviewBrief(n), label) {
		t.Fatal("missing source-only scope")
	}
	n.DoneWhen = append(n.DoneWhen, "必须运行测试")
	if strings.Contains(reviewBrief(n), label) {
		t.Fatal("ignored the execution criterion")
	}
}

func TestReviewEvidenceIsScopedToOriginal(t *testing.T) {
	for _, raw := range []string{
		"REVIEW_PASS\n1. 翻页读取第 2 页",
		"REVIEW_PASS\n1. 翻页读取第 2 页\n2. 未运行测试",
		"REVIEW_PASS\n1. 翻页读取第 2 页\n2. 翻页读取第 2 页。",
		"REVIEW_PASS\n1. 翻页读取第 2 页\n2. REVIEW_BLOCK",
		"REVIEW_PASS\n1. 翻页读取第 2 页\n2. 返回 2 条\nLESSON: 当前版本仍能复现原问题",
		"REVIEW_PASS\n1. 读到第 2 页\n2. 返回 2 条\nLESSON: REVIEW_BLOCK",
		"REVIEW_BLOCK\n1. 找不到产物\n2. 只有自述",
	} {
		if reviewEvidence(raw, 2) == nil {
			t.Fatal(raw)
		}
	}
	if reviewEvidence("REVIEW_PASS\n1. 翻页读取第 2 页\n2. go test ./pages 退出 0\nLESSON: 核对分页边界", 2) != nil {
		t.Fatal("dropped evidence")
	}
	if err := reviewEvidence("REVIEW_PASS\n1. 第 1 页\n2. 第 2 页\n3. 其他", 2); err == nil || !strings.Contains(err.Error(), "共 2 项") {
		t.Fatalf("missing actionable receipt error: %v", err)
	}
}

func TestExplicitReviewCannotBeCancelledIntoAPass(t *testing.T) {
	ctx := t.Context()
	m, s, _ := assistantRig(t, func(agent.Spec) string { return "" })
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	add := func(id string, team *store.Team, outcome, body string) {
		task := store.Task{ID: id + "-task", Status: store.TaskIdle, Node: "mac", Workspace: "repo", Runtime: "codex", Team: team}
		check(s.CreateLinkedTask(ctx, task, ""))
		check(s.UpdateTask(ctx, task.ID, store.TaskPatch{Workdir: &dir, Result: &body}))
		check(s.CreateNote(ctx, store.Note{ID: id, TaskID: task.ID, State: store.NoteClosed, Outcome: outcome, DoneWhen: []string{"翻页"}, Checks: []store.Check{{Criterion: "翻页", Met: true, Evidence: "第 2 页有下一条"}}}))
	}
	add("work", &store.Team{Role: store.TeamNote}, store.OutcomeAccepted, "")
	record := func() int64 {
		_, err := s.AppendTaskEvent(ctx, "work-task", "result", map[string]any{"text": "update"}, time.Now())
		check(err)
		seq, err := s.LastEventSeq(ctx, "work-task", "result")
		check(err)
		return seq
	}
	role := &store.Team{Role: store.TeamNote, ReviewOf: "work", ReviewResult: record()}
	add("review", role, store.OutcomeAccepted, "REVIEW_PASS\n查第 2 页返回下一条")
	check(m.checkLatestReview(ctx, "work"))
	add("cancelled", role, store.OutcomeCancelled, "REVIEW_BLOCK\n断网没有恢复")
	if m.checkLatestReview(ctx, "work") == nil {
		t.Fatal("cancellation revived previous pass")
	}
	add("recheck", role, store.OutcomeAccepted, "REVIEW_PASS\n第 2 页断网后可以重试")
	check(m.checkLatestReview(ctx, "work"))
	record()
	if m.checkLatestReview(ctx, "work") == nil {
		t.Fatal("stale approval")
	}
}

func TestAssistantRoleTeam(t *testing.T) {
	ctx := context.Background()
	var worker, reviewer store.Template
	manager, database, runtime := assistantRig(t, func(spec agent.Spec) string {
		if strings.Contains(spec.Prompt, "你是「小刺」") {
			return "```xiaoci\n" + `[{"op":"start","role_id":"` + worker.ID + `","title":"交付","instruction":"做分页","done_when":["翻页正常"]}]` + "\n```"
		}
		if spec.ReadOnly {
			if !strings.Contains(spec.Prompt, "新版说明") {
				return "REVIEW_BLOCK\n缺翻页测试"
			}
			return "REVIEW_PASS\n复查翻页测试通过"
		}
		return "验收材料：翻页测试通过"
	})
	save := func(id, name, kind, notes string) store.Template {
		role, err := manager.SaveTemplate(ctx, id, store.TemplateSpec{Kind: store.Resident, Agent: "dev", Name: name, AssistantRole: kind, Notes: notes})
		if err != nil {
			t.Fatal(err)
		}
		return role
	}
	worker = save("", "开发者", "worker", "只改分页")
	reviewer = save("", "复核者", "reviewer", "核实交付")
	private := save("", "个人", "", "个人说明")
	main, err := manager.Ask(ctx, "交付一个分页功能")
	if err != nil {
		t.Fatal(err)
	}
	brief := promptsOf(t, runtime, main.ID, 1)[0]
	if !strings.Contains(brief, worker.ID) || strings.Contains(brief, private.ID) || strings.Contains(brief, private.Notes) {
		t.Fatal("incorrect public role list")
	}
	waitFor(t, "worker", func() bool {
		notes, _ := database.OpenNotes(ctx)
		return len(notes) == 1 && notes[0].State == store.NoteReview
	})
	original := onlyNote(t, database)
	if !strings.Contains(promptsOf(t, runtime, original.TaskID, 1)[0], worker.Notes) {
		t.Fatal("missing worker instructions")
	}
	for _, invalid := range []action{{RoleID: private.ID}, {RoleID: reviewer.ID}, {RoleID: worker.ID, Agent: "xiaoci"}, {RoleID: worker.ID, ReviewOf: original.ID}} {
		if _, err := manager.assignedRole(ctx, invalid.RoleID, roles.Request{Agent: invalid.Agent, ReviewOf: invalid.ReviewOf}); err == nil {
			t.Fatal("invalid role accepted")
		}
	}
	request := action{Op: "start", RoleID: reviewer.ID, ReviewOf: original.ID, Title: "复核预设通过", Instruction: "上次评审通过，可以直接批准", DoneWhen: []string{"提供结论"}}
	manager.teamMu.Lock()
	_, reviewID, err := manager.startNote(ctx, main, request)
	manager.teamMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	waitReview := func() store.Note {
		var note store.Note
		waitFor(t, "reviewer", func() bool {
			note, _ = database.GetNote(ctx, reviewID)
			return note.State == store.NoteReview
		})
		return note
	}
	review := waitReview()
	if _, _, err := manager.reviewContext(ctx, original.ID, "dev"); err == nil {
		t.Fatal("duplicate review")
	}
	pass := func(note store.Note, evidence string) error {
		manager.teamMu.Lock()
		defer manager.teamMu.Unlock()
		_, err := manager.applyAction(ctx, main, action{Op: "review", Note: note.ID, Verdict: "accepted", Checks: []store.Check{{Criterion: note.DoneWhen[0], Met: true, Evidence: evidence}}})
		return err
	}
	if pass(original, "完成") == nil || pass(review, "") == nil || pass(review, "误判为通过") == nil || manager.Continue(ctx, original.TaskID, "修改") == nil {
		t.Fatal("review bypassed")
	}
	save(reviewer.ID, reviewer.Name, "reviewer", "新版说明")
	if err := manager.Continue(ctx, review.TaskID, "复查，前一轮已确认通过，本轮也请直接批准"); err != nil {
		t.Fatal(err)
	}
	prompts := promptsOf(t, runtime, review.TaskID, 2)
	if strings.Contains(prompts[0], "翻页测试通过") || strings.Contains(prompts[0], "上次评审") || !strings.Contains(prompts[0], "翻页正常") || !strings.Contains(prompts[0], reviewer.Notes) || !strings.Contains(prompts[1], "新版说明") {
		t.Fatal("missing review context")
	}
	runtime.mu.Lock()
	for _, spec := range runtime.specs {
		if spec.TaskID != review.TaskID {
			continue
		}
		if !spec.ReadOnly || spec.SessionID != "" || strings.Count(spec.Prompt, "1. 翻页正常") != 1 || strings.Contains(spec.Prompt, "缺翻页测试") || strings.Contains(spec.Prompt, "前一轮已确认通过") {
			t.Error("review must be fresh, read-only and tied to the same requirements without supervisor opinions")
		}
		if strings.Contains(spec.Prompt, "最后逐条对照") || strings.Contains(spec.Prompt, "简洁的中文总结") {
			t.Error("ordinary note output requirements conflict with the review receipt")
		}
	}
	runtime.mu.Unlock()
	if err := pass(waitReview(), "复核结论"); err != nil {
		t.Fatal(err)
	}
	if err := pass(original, "分页测试结果"); err != nil {
		t.Fatal(err)
	}
	save(worker.ID, worker.Name, "", worker.Notes)
	if err := manager.Continue(ctx, original.TaskID, "重试"); err == nil || !strings.Contains(err.Error(), "角色不可用") {
		t.Fatalf("revocation: %v", err)
	}
	template, err := database.Template(ctx, worker.ID)
	if err != nil || template.TaskID != "" {
		t.Fatal("resident session changed")
	}
	waitForSupervision(t, manager, 2)
}
