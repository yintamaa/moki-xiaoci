package managed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/yintamaa/life-agent/pkg/agentjson"
	"github.com/yintamaa/life-agent/pkg/evidence"
)

// ReviewProof holds the reviewer's checks, never the execution records.
// Retain the structured input so acceptance can validate the rendered text.
type ReviewProof struct {
	Checks    []ReviewCheck  `json:"checks,omitempty"`
	Preserved *BehaviorCheck `json:"preserved,omitempty"`
}

// The host checks overlap after both blind reviews. A new label for
// the same observation, or a new conclusion for the same input, cannot
// supply a second independent check. Do not rewrite quotes or case:
// the probe may describe a case-sensitive value or literal input.
func (p *ReviewProof) independentOf(first *ReviewProof) bool {
	for _, next := range p.Checks {
		unique := true
		for _, previous := range first.Checks {
			if strings.TrimSpace(next.Probe) == strings.TrimSpace(previous.Probe) ||
				strings.TrimSpace(next.Observed) == strings.TrimSpace(previous.Observed) {
				unique = false
				break
			}
		}
		if unique {
			return true
		}
	}
	return false
}

// BehaviorCheck compares one observable on an input outside the intended
// behavior change. These are independent static predictions, not test logs.
type BehaviorCheck struct {
	Input  string          `json:"input"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

var errChangedBehavior = errors.New("兼容性复核声称通过，但同一输入在基线与本版的值、类型或顺序不同，请核对原件后处理")

// Canonicalize JSON whitespace and quoting without rounding integers through
// float64. Use a single observable or an ordered collection of observables.
func behaviorValue(raw json.RawMessage) (string, error) {
	invalid := errors.New("请用简短的 JSON 布尔值、数字、字符串或由它们组成的数组表示两版结果")
	if len(raw) > 2048 {
		return "", invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var v any
	if err := decoder.Decode(&v); err != nil {
		return "", invalid
	}
	values, ok := v.([]any)
	if !ok {
		values = []any{v}
	}
	for _, item := range values {
		switch item.(type) {
		case bool, json.Number, string:
		default:
			return "", invalid
		}
	}
	encoded, err := json.Marshal(v)
	return string(encoded), err
}

func (c *BehaviorCheck) render() (string, error) {
	before, err := behaviorValue(c.Before)
	if err != nil {
		return "", err
	}
	after, err := behaviorValue(c.After)
	if err != nil {
		return "", err
	}
	if before != after {
		return "", errChangedBehavior
	}
	switch strings.ToLower(before) {
	case `"相同"`, `"一致"`, `"无变化"`, `"不变"`, `"same"`, `"unchanged"`, `"same as before"`:
		return "", errors.New("请填写两版实际推演的值。如果结果本身就是表示相同的字符串，请用单元素数组记录原值")
	}
	input := strings.TrimSpace(c.Input)
	if clean(&input, "对照输入", 500, true) != nil || agentjson.BareVerdict(input) || strings.ContainsAny(input, "\r\n") || input == "具体输入和观察量" {
		return "", errors.New("兼容性复核须写明不应受本次修复影响的具体输入和观察量")
	}
	return fmt.Sprintf("。只读推演：%s。基线 %s，本版 %s", input, before, after), nil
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
	Lesson    string         `json:"lesson,omitempty"`
	Preserved *BehaviorCheck `json:"preserved,omitempty"`
	Checks    []struct {
		ReviewCheck
		Lesson string `json:"lesson,omitempty"`
	} `json:"checks,omitempty"`
}

func (reply reviewReply) proof() (*ReviewProof, string, error) {
	lesson := strings.TrimSpace(reply.Lesson)
	proof := &ReviewProof{Preserved: reply.Preserved}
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

// Interpret only explicit objections in an otherwise invalid reply. The
// caller decoded with agentjson so nested values are bounded and unique.
// A misplaced finding may stop a retry, never authorize work or acceptance.
func containsObjection(key string, value any) bool {
	switch v := value.(type) {
	case string:
		return key == "status" && objectionStatus(v) || evidence.CurrentMismatch(v)
	case []any:
		for _, item := range v {
			if containsObjection("", item) {
				return true
			}
		}
	case map[string]any:
		for field, item := range v {
			if containsObjection(field, item) {
				return true
			}
		}
	}
	return false
}

func possibleObjection(text string, fields map[string]json.RawMessage) bool {
	if reviewObjection.MatchString(text) {
		return true
	}
	if fields == nil {
		return evidence.CurrentMismatch(text)
	}
	for key, raw := range fields {
		var value any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if d.Decode(&value) != nil {
			return true
		}
		// Only these two strings describe hypothetical inputs. Omit them
		// from the scratch copy, not from the receipt or the comparison.
		switch key {
		case "checks":
			checks, _ := value.([]any)
			for _, entry := range checks {
				omitInput(entry, "probe")
			}
		case "preserved":
			omitInput(value, "input")
		}
		if containsObjection(key, value) {
			return true
		}
	}
	return false
}

func objectionStatus(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "blocked", "rework":
		return true
	}
	return false
}

func omitInput(entry any, key string) {
	item, _ := entry.(map[string]any)
	if _, ok := item[key].(string); ok {
		delete(item, key)
	}
}

func (r *Run) invalidDecision(text string, err error, now time.Time) {
	if r.Step().Kind == Review {
		// Read the fields independently so an unrelated format error
		// cannot erase an objection. This fallback can never approve.
		var fields map[string]json.RawMessage
		decoded := agentjson.DecodeReply(text, &fields) == nil
		if possibleObjection(text, fields) {
			r.Block("复核回执含受阻、返工或与通过结论冲突的发现，需核对原件和回执后再继续。"+err.Error(), now)
			return
		}
		// Unknown fields or missing item checks must not turn a concrete
		// disagreement into an automatic second chance to approve.
		var measured struct{ Before, After json.RawMessage }
		if decoded && json.Unmarshal(fields["preserved"], &measured) == nil {
			check := BehaviorCheck{Before: measured.Before, After: measured.After}
			if _, conflict := check.render(); errors.Is(conflict, errChangedBehavior) {
				r.Block(conflict.Error(), now)
				return
			}
		}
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
	output := strings.Join(lines, "\n")
	if proof.Preserved != nil {
		note, err := proof.Preserved.render()
		if err != nil {
			return "", err
		}
		output += note
	}
	return output, nil
}

// Keep the first concrete objection with the sealed revision until the
// second read-only role has examined it independently. No editor or new
// repair budget is needed between the two reviews. Blocked, malformed,
// stale and single-review decisions keep their normal failure paths.
func (r *Run) collectObjections(d Decision, now time.Time) bool {
	s := r.Step()
	if !r.CompareBehavior || s.Kind != Review || s.Proof == nil || r.Project.Mode != Git {
		return false
	}
	prior := r.lastAssessment()
	if prior == nil {
		if d.Status != "rework" || r.Repairs >= MaxRepairs || r.Current+1 >= len(r.Steps) || r.Steps[r.Current+1].Kind != Review {
			return false
		}
		r.Complete(d.Evidence, now)
		s.State = "rejected"
		return true
	}
	if prior.State != "rejected" || d.Status == "blocked" {
		return false
	}
	if prior.Version != r.Head || prior.Output == "" || prior.Task == s.Task || prior.Task == "" || s.Task == "" || r.Repairs >= MaxRepairs {
		r.Block("前一份复核已要求返工，请核对两次复核的版本、任务和剩余返工次数", now)
		return true
	}
	if d.Status != "pass" {
		// On a second objection, reject() forwards it and the editor also
		// receives the earlier rejected step.
		return false
	}
	r.Complete(d.Evidence, now)
	r.Repairs++
	r.rework(prior.Output)
	return true
}

// compatibilityStep uses only the progress cursor. It does not forward the
// earlier decision, probe, test receipt or repair instructions to the model.
func (r *Run) compatibilityStep() bool {
	return r.lastAssessment() != nil
}

func (r *Run) lastAssessment() *Step {
	if !r.CompareBehavior {
		return nil
	}
	for i := r.Current - 1; i >= 0; i-- {
		s := &r.Steps[i]
		if s.Kind != Review {
			break
		}
		if s.State == "passed" || s.State == "rejected" {
			return s
		}
	}
	return nil
}
