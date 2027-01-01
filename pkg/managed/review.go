package managed

import (
	"fmt"
	"strings"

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
