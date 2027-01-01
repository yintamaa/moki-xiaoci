package managed

import (
	"errors"
	"strings"
)

// SessionIdentity is transient host evidence. It belongs neither to the
// run snapshot nor to the prompts sent to other agents.
type SessionIdentity struct {
	Node, Runtime, ID string
	ReadOnly          bool
}

// CheckReviewSessions is called before consuming a review and again
// before accepting the delivery. Check the current round against all past
// turns, including failed attempts. A fresh retry may supersede a failure.
func (r *Run) CheckReviewSessions(sessions map[string]SessionIdentity) error {
	for i := min(len(r.Steps)-1, r.Current); i >= 0; i-- {
		s := r.Steps[i]
		if s.Kind == Test || s.Kind == Execute || s.Kind == Freeze {
			break
		}
		if s.Kind != Review || s.State != "passed" && s.State != Running {
			continue
		}
		recovery := "请重试复核，使用独立的新会话"
		if s.State != Running {
			recovery = "请核对原记录。无法恢复时退回作业，重新复核"
		}
		current := sessions[s.Task]
		if !current.ReadOnly || strings.TrimSpace(current.ID) == "" || current.Node != r.Project.Node || current.Runtime != r.Project.Reviewer || current.Runtime != s.Runtime {
			return errors.New("缺少对应执行电脑和复核工具的只读会话记录。" + recovery)
		}
		for _, prev := range r.Steps[:i] {
			if !prev.Agent() || prev.Task == "" {
				continue
			}
			other := sessions[prev.Task]
			if other.ID == current.ID && other.Runtime == current.Runtime && other.Node == current.Node {
				return errors.New("复核沿用了此前步骤的会话，已忽略本次意见。" + recovery)
			}
		}
	}
	return nil
}
