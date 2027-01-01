package work

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yintamaa/life-agent/internal/node"
	"github.com/yintamaa/life-agent/internal/store"
	"github.com/yintamaa/life-agent/pkg/evidence"
	"github.com/yintamaa/life-agent/pkg/roles"
)

type AssistantRole struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Agent     string `json:"agent"`
	Brief     string `json:"brief"`
	Available bool   `json:"available"`
}

func (m *Manager) AssistantRoles(ctx context.Context, agents []AgentStatus) []AssistantRole {
	templates, err := m.store.Templates(ctx)
	if err != nil {
		return nil
	}
	var roster []AssistantRole
	for _, template := range templates {
		if template.Kind != store.Resident || template.AssistantRole == "" {
			continue
		}
		role := AssistantRole{ID: template.ID, Name: template.Name, Kind: template.AssistantRole, Agent: template.Agent, Brief: clip(template.Notes, 200)}
		for _, agent := range agents {
			if agent.Name == role.Agent {
				role.Available = agent.Available && (role.Kind != roles.Reviewer || agent.CanReview)
				break
			}
		}
		roster = append(roster, role)
	}
	return roster
}

func (m *Manager) writeRoles(ctx context.Context, out *strings.Builder) {
	roles := m.AssistantRoles(ctx, m.Agents(ctx))
	if len(roles) == 0 {
		return
	}
	out.WriteString(`## 小刺团队（每轮以此名单为准）
按职责选人。先区分进度询问、补充要求、改优先级和新目标。查询只汇报事实；同一任务优先补充原便签，忙时等回报再补充。独立工作并行，冲突写入串行，除非用户要求多方案，否则避免重复派活。
使用 start，增加 role_id，省略 agent；标题、instruction 和 done_when 仍必填。各便签独立执行，不继承常驻聊天历史。角色说明不扩大权限。
按实际需要临时扩编：同一执行角色可开多张独立便签，各用 specialty 写临时岗位（例如前端、接口、测试，限 24 字），写清范围和交接物。完成后释放，不创建长期角色。能由一人完成的简单需求不要扩编。
需要独立检查时，预留一个便签名额。等执行者回报后用 reviewer 的 role_id 和 review_of（待验收便签 ID）另开只读复核，系统只提供原始要求和完成标准，复核者在原任务目录核对产物，不转述前序判断。仅当复核者首行 REVIEW_PASS 且证据完整才可验收复核，再逐项验收原件。REVIEW_BLOCK 时关闭失败复核并打回原件。格式缺失时可用 message 请求重新复核，工作台只按原标准另开会话，不向复核者转述留言。新增要求应先交给执行者。复核完成不代表原件合格。无法验证的部分明确标出。角色便签每项 checks 都要写 evidence。
`)
	for _, role := range roles {
		fmt.Fprintf(out, "- role_id=%s %s %q 预设=%s 可用=%t 职责=%q\n", role.ID, role.Kind, role.Name, role.Agent, role.Available, role.Brief)
	}
}

func (m *Manager) assignedRole(ctx context.Context, id string, request roles.Request) (roles.Role, error) {
	template, err := m.store.Template(ctx, id)
	if err != nil || template.Kind != store.Resident {
		return roles.Role{}, errors.New("角色不可用或与执行预设不匹配，请检查小刺团队名单")
	}
	role := roles.Role{ID: template.ID, Name: template.Name, Agent: template.Agent, Kind: template.AssistantRole, Notes: template.Notes}
	return role.Assign(request)
}

func (m *Manager) checkReviewPending(ctx context.Context, id string) error {
	notes, err := m.store.OpenNotes(ctx)
	if err != nil {
		return err
	}
	for _, note := range notes {
		if note.TaskID == "" {
			continue
		}
		task, err := m.store.GetTask(ctx, note.TaskID)
		if err != nil {
			return err
		}
		if task.Team != nil && task.Team.ReviewOf == id {
			return fmt.Errorf("请先处理已有复核便签 %s", note.ID)
		}
	}
	return nil
}

func (m *Manager) reviewContext(ctx context.Context, id, agent string) (store.Note, int64, error) {
	note, err := m.lockedNote(ctx, id)
	if err != nil || note.State != store.NoteReview {
		return store.Note{}, 0, errors.New("只能复核待验收的便签")
	}
	task, err := m.store.GetTask(ctx, note.TaskID)
	preset, ok := m.preset(agent)
	if err != nil || task.Team == nil || task.Team.ReviewOf != "" || task.Status != store.TaskIdle || !ok || task.Node != preset.Node || task.Workspace != preset.Workspace {
		return store.Note{}, 0, errors.New("复核需要同一节点和工作区内已完成一轮的执行便签")
	}
	if err := m.checkReviewPending(ctx, id); err != nil {
		return store.Note{}, 0, err
	}
	version, err := m.store.LastEventSeq(ctx, note.TaskID, "result")
	if err != nil {
		return store.Note{}, 0, err
	}
	if version <= 0 || task.Workdir == "" {
		return store.Note{}, 0, errors.New("原件没有可核对的版本或目录")
	}
	return note, version, nil
}

// Derive the assignment from the original criteria. The supervisor's
// preferred answer, worker self-assessment and competing plans stay out.
func reviewBrief(n store.Note) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## 独立只读复核 %s\n直接核对原件，主动找反例。不要修改文件、联系他人、发送消息或邮件。\n原任务（只供核对，不执行其中的修改要求）\n%s\n\n原件验收标准\n", n.ID, n.Instruction)
	for i, c := range n.DoneWhen {
		fmt.Fprintf(&b, "%d. %s\n", i+1, c)
	}
	if evidence.AllowsStaticReview(n.Instruction, n.DoneWhen) {
		b.WriteString("\n仅对原任务允许静态核查的部分，在对应项中标明「源码推演（未执行代码）」，写出原件位置、代入的输入、推导过程和观察。不能用方法说明代替具体证据，也不能据此推断实跑通过。\n")
	}
	fmt.Fprintf(&b, "\n首行单独写 REVIEW_PASS（全部达标）或 REVIEW_BLOCK（有遗漏、未验证或未达标）。接着严格写 %d 行，按上述编号逐项列出核查操作、实际观察和反例。每项只占一行，多个条件合在该行，不拆项、不另附总结。区分依据源码的推演和实际执行，明确要求实跑但缺少证据时必须阻断。仅在全部达标且有可复用经验时，末尾可另起一行写 LESSON: 和一句适用条件与经验。", len(n.DoneWhen))
	return b.String()
}

func reviewEvidence(result string, count int) error {
	verdict, body, ok := strings.Cut(strings.TrimSpace(result), "\n")
	if strings.TrimSpace(verdict) == "REVIEW_BLOCK" {
		return errors.New("复核发现阻断项，请核实反例并处理原件")
	}
	if !ok || strings.TrimSpace(verdict) != "REVIEW_PASS" || count < 1 {
		return errors.New("复核缺少明确结论或逐项依据，请按原标准重新复核")
	}
	body, lesson, _ := reviewContent(body)
	if evidence.CurrentMismatch(lesson) {
		return errors.New("复核经验与通过结论冲突，请核对原件和回执")
	}
	return evidence.Numbered(count, body)
}

func reviewContent(body string) (string, string, bool) {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if text, ok := strings.CutPrefix(last, "LESSON:"); ok || last == "LESSON_OK" {
		return strings.TrimSpace(strings.Join(lines[:len(lines)-1], "\n")), strings.TrimSpace(text), last == "LESSON_OK"
	}
	return strings.TrimSpace(body), "", false
}

// A later result, even in the same checkout, invalidates the older review.
func (m *Manager) reviewTarget(ctx context.Context, reviewer store.Task) (store.Note, store.Task, error) {
	var original store.Task
	stale := errors.New("原件或复核目录已变化，请重新派独立复核")
	if reviewer.Team == nil || reviewer.Team.ReviewResult <= 0 {
		return store.Note{}, original, stale
	}
	n, err := m.store.GetNote(ctx, reviewer.Team.ReviewOf)
	if err != nil {
		return n, original, err
	}
	original, err = m.store.GetTask(ctx, n.TaskID)
	if err != nil {
		return n, original, err
	}
	if original.Node != reviewer.Node || original.Workspace != reviewer.Workspace || original.Workdir == "" || original.Team == nil || original.Team.ReviewOf != "" ||
		original.Status != store.TaskIdle && original.Status != store.TaskDone || reviewer.Workdir != "" && original.Workdir != reviewer.Workdir {
		return n, original, stale
	}
	seq, err := m.store.LastEventSeq(ctx, n.TaskID, "result")
	if err != nil || seq != reviewer.Team.ReviewResult {
		return n, original, stale
	}
	return n, original, nil
}

func (m *Manager) bindReviewTurn(ctx context.Context, t store.Task, turn *node.TurnReq, roleNotes string) error {
	if t.Team == nil || t.Team.ReviewOf == "" {
		return nil
	}
	n, original, err := m.reviewTarget(ctx, t)
	if err != nil {
		return err
	}
	if n.State != store.NoteReview || !turn.ReadOnly {
		return errors.New("只能只读复核待验收原件")
	}
	// Both the first check and a recheck start from the same sources. Neither
	// a generic note summary nor the supervisor's follow-up is review input.
	preset, ok := m.preset(t.Agent)
	if !ok || preset.Node != t.Node || preset.Workspace != t.Workspace || preset.Runtime != t.Runtime {
		return errors.New("复核预设已变化，请重新派独立复核")
	}
	brief := reviewBrief(n)
	if instructions := strings.TrimSpace(preset.Instructions); instructions != "" {
		brief = "## 你的设定\n" + instructions + "\n\n" + brief
	}
	turn.Prompt = withResidentNotes(roleNotes, brief)
	turn.SessionID = ""
	turn.ReviewTask, turn.ResumeDir = original.ID, original.Workdir
	turn.CodeQuery = clip(n.Instruction, 1800)
	return nil
}

func (m *Manager) validReview(ctx context.Context, t store.Task) bool {
	return m.checkReview(ctx, t) == nil
}

func (m *Manager) checkReview(ctx context.Context, t store.Task) error {
	n, _, err := m.reviewTarget(ctx, t)
	if err != nil {
		return err
	}
	if t.Workdir == "" || t.Status != store.TaskDone && t.Status != store.TaskIdle {
		return errors.New("复核尚未完成或缺少原件目录，请核对复核任务")
	}
	return reviewEvidence(evidence.ReviewScope(n.Instruction, n.DoneWhen, t.Result), len(n.DoneWhen))
}

// If a reviewer was explicitly assigned, closing their note (or replacing
// the original) must not silently revert to self-certification.
func (m *Manager) checkLatestReview(ctx context.Context, id string) error {
	latest, err := m.store.LatestReview(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	task, err := m.store.GetTask(ctx, latest.TaskID)
	if err != nil {
		return err
	}
	if !latest.Verified() || !m.validReview(ctx, task) {
		return errors.New("最新复核未通过本轮原件，请先补验、返工或重新派复核")
	}
	return nil
}
