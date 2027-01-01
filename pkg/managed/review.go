package managed

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/agentjson"
)

// ReviewProof holds the reviewer's checks, never the execution records.
// Retain the structured input so acceptance can validate the rendered text.
type ReviewProof struct {
	Checks []ReviewCheck `json:"checks,omitempty"`
}

type ReviewCheck struct {
	Item     int    `json:"item"`
	Probe    string `json:"probe"`
	Observed string `json:"observed"`
}

// Some reviewers attach a single development note to the item it concerns.
// Only the input accepts that placement. Keep optional advice separate from
// the observations that authorize acceptance and from their stored shape.
type reviewReply struct {
	Decision
	Lesson string `json:"lesson,omitempty"`
	Checks []struct {
		ReviewCheck
		Lesson string `json:"lesson,omitempty"`
	} `json:"checks,omitempty"`
}

func (reply reviewReply) proof() (*ReviewProof, string, error) {
	lesson := strings.TrimSpace(reply.Lesson)
	proof := &ReviewProof{}
	for _, item := range reply.Checks {
		if note := strings.TrimSpace(item.Lesson); note != "" {
			if lesson != "" {
				return nil, "", errors.New("回执含多条项目经验，请只在根对象填写一次 lesson")
			}
			lesson = note
		}
		proof.Checks = append(proof.Checks, item.ReviewCheck)
	}
	return proof, lesson, nil
}

// This marker is only a reason to stop. Malformed text never authorizes
// rework or acceptance, even if a later field looks like a valid decision.
var reviewObjection = regexp.MustCompile(`(?i)"status"\s*:\s*"(?:blocked|rework)"|\bREVIEW_BLOCK\b`)

func possibleObjection(text string) bool {
	if reviewObjection.MatchString(text) {
		return true
	}
	// A syntactically valid object may have escaped keys, wrong types or
	// extra fields. This second read is only used to preserve a veto.
	var fields map[string]json.RawMessage
	var verdict string
	return agentjson.DecodeReply(text, &fields) == nil && json.Unmarshal(fields["status"], &verdict) == nil &&
		(verdict == "blocked" || verdict == "rework")
}

func (r *Run) invalidDecision(text string, err error, now time.Time) {
	if r.Step().Kind == Review && possibleObjection(text) {
		r.Block("复核回执含受阻或返工意见，需核对原件和回执后再继续。"+err.Error(), now)
		return
	}
	r.invalid(err, now)
}

func (r *Run) renderReview(proof *ReviewProof) (string, error) {
	req := requirements(r.Criteria)
	if len(proof.Checks) != len(req) || len(req) == 0 {
		return "", fmt.Errorf("须按顺序为全部 %d 项验收标准分别提供反例输入和本版观察", len(req))
	}
	var lines, probes, observations []string
	for i, check := range proof.Checks {
		n := i + 1
		probe, observed := strings.TrimSpace(check.Probe), strings.TrimSpace(check.Observed)
		if n != check.Item || strings.ContainsAny(probe+observed, "\r\n\x00") ||
			agentjson.BareVerdict(probe) || agentjson.BareVerdict(observed) ||
			probe == observed || probe == req[i] || observed == req[i] || probe == "反例输入" || observed == "本版观察" {
			return "", fmt.Errorf("第 %d 项需要独立的反例输入和本版具体观察，不能照抄标准或只给结论", n)
		}
		lines = append(lines, fmt.Sprintf("%d. 反例检查：%s。本版观察：%s", n, probe, observed))
		probes = append(probes, fmt.Sprintf("%d. %s", n, probe))
		observations = append(observations, fmt.Sprintf("%d. %s", n, observed))
	}
	// Changing the input label cannot make a repeated or empty observation
	// into distinct evidence. The caller also checks the entire receipt.
	for _, items := range [][]string{probes, observations} {
		if err := r.coverage(Review, strings.Join(items, "\n")); err != nil {
			return "", err
		}
	}
	return strings.Join(lines, "\n"), nil
}

// compatibilityStep uses only the progress cursor. It does not forward the
// earlier decision, probe, test receipt or repair instructions to the model.
func (r *Run) compatibilityStep() bool {
	if !r.CompareBehavior {
		return false
	}
	for i := r.Current - 1; i >= 0; i-- {
		s := &r.Steps[i]
		if s.Kind != Review {
			break
		}
		if s.State == "passed" {
			return true
		}
	}
	return false
}
