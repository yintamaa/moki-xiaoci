package managed

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/yintamaa/life-agent/pkg/agentjson"
	"github.com/yintamaa/life-agent/pkg/evidence"
)

// Preserve prose (including decimals and semicolons) unless the next phrase
// has its own explicit item number.
var itemBreak = regexp.MustCompile(`[;；][\t ]*([0-9]{1,3}[.、:：)）])([^0-9]|$)`)

func requirements(criteria string) []string {
	var items []string
	criteria = itemBreak.ReplaceAllString(criteria, "\n$1$2")
	for line := range strings.SplitSeq(criteria, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, line)
		}
	}
	return items
}

func checkCoverage(criteria, observations string) error {
	return evidence.Numbered(len(requirements(criteria)), observations)
}

// Only the user's requirements may enter an implementation instruction.
// The planner may choose which ones belong together and their order.
func groups(text, criteria string) ([]Step, string, error) {
	var p struct {
		Items []struct {
			Criteria []int `json:"criteria"`
		} `json:"items"`
		Blocked string `json:"blocked,omitempty"`
	}
	if err := agentjson.DecodeReply(text, &p); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(p.Blocked) != "" && len(p.Items) == 0 {
		return nil, Short(p.Blocked, 1000), nil
	}
	if len(p.Items) == 0 || len(p.Items) > MaxItems || p.Blocked != "" {
		return nil, "", fmt.Errorf("请把验收项分成 1 到 %d 组，或说明受阻原因", MaxItems)
	}
	req := requirements(criteria)
	seen := make([]bool, len(req))
	steps := make([]Step, 0, len(p.Items))
	for _, g := range p.Items {
		if len(g.Criteria) == 0 {
			return nil, "", errors.New("每组至少包含一项验收标准")
		}
		var lines, ids []string
		for _, n := range g.Criteria {
			if n <= 0 || n > len(req) || seen[n-1] {
				return nil, "", fmt.Errorf("验收项 %d 不存在或已分配", n)
			}
			seen[n-1] = true
			ids = append(ids, fmt.Sprint(n))
			lines = append(lines, req[n-1])
		}
		s := stage(Execute, Short("验收项 "+strings.Join(ids, "、")+" · "+lines[0], 80))
		s.Instruction = strings.Join(lines, "\n")
		steps = append(steps, s)
	}
	for n, ok := range seen {
		if !ok {
			return nil, "", fmt.Errorf("拆分遗漏了验收项 %d", n+1)
		}
	}
	return steps, "", nil
}
