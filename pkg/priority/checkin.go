package priority

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Only a direct check-in should open the personal agenda. Do not recognize
// quoted questions, examples, or a request followed by a separate instruction.
const (
	returnCue   = `(?:我(?:刚刚?|现在)?(?:回来(?:了|啦)?|上线了|到家了))`
	checkInTime = `(?:今天|现在|目前|这会儿|接下来|早上|今早)`
	firstStep   = `(?:最)?(?:应该|该|需要|要)?先(?:看|做|处理|关注|跟进|忙)(?:哪(?:一)?件(?:事)?|什么(?:事)?|啥)`
	waitingVerb = `(?:看|做|处理|确认|决定|拍板|跟进|关注|管)`
)

var (
	agendaCue       = regexp.MustCompile(`回来|到家|上线|今天|今早|现在|这会儿|目前|待办|重点|需要|等我|等着我|要我`)
	checkInQuestion = regexp.MustCompile(`^(?:小刺)?` + returnCue + `?(?:帮我看看|帮我看下|帮我梳理一下|说说|麻烦看下)?(?:我)?` + checkInTime + `?(?:我)?(?:` +
		firstStep + `|(?:还)?有(?:什么|啥|哪些)(?:事|事情|事项)?(?:在)?(?:需要|要|等着|等)?我(?:来)?` + waitingVerb + `(?:的(?:事项|事情|事|吗)?)?` +
		`|(?:还)?(?:有哪些|有什么|有啥|看看)(?:重要|紧急|逾期|优先)?(?:待办|待办事项|要紧事|重点)` +
		`|(?:还有)?(?:什么|哪些)(?:事|事项)?(?:在)?(?:等|需要)我(?:来)?` + waitingVerb + `|(?:待办|今日重点|今天的重点)(?:有|是)(?:什么|啥|哪些)` +
		`|(?:还)?有(?:没有)?(?:需要|等)(?:我)?` + waitingVerb + `的(?:事|事项)?吗)(?:呢|呀|啊|吧)?$`)
	checkInEnglish = regexp.MustCompile(`(?i)^(?:moki[ ,]+)?(?:i['’]m back[ ,.!]+)?(?:what should i (?:do|check|look at|focus on) first(?: today)?|what(?:'s| is) waiting (?:on|for) me|what needs my (?:attention|decision)(?: today)?|what(?:'s| is) on my (?:plate|to-do list)(?: today)?)$`)
)

func AsksForCheckIn(message string) bool {
	s := strings.TrimSpace(message)
	if utf8.RuneCountInString(s) > 100 || strings.ContainsAny(s, "\n\r") {
		return false
	}
	s = strings.TrimSpace(strings.TrimRight(s, "。？！?.!"))
	if checkInEnglish.MatchString(s) {
		return true
	}
	s = strings.NewReplacer("，", "", ",", "", " ", "", "。", "").Replace(s)
	return agendaCue.MatchString(s) && checkInQuestion.MatchString(s)
}

// CheckIn only carries counts and one versioned navigation target. A title,
// message, approval payload or workspace must never enter the model prompt.
type CheckIn struct {
	DecisionsOnly bool `json:"-"`
	Approvals     int  `json:"approvals,omitempty"`
	Plans         int  `json:"plans,omitempty"`
	Questions     int  `json:"questions,omitempty"`
	Decisions     int  `json:"decisions,omitempty"`
	Workflows     int  `json:"workflows,omitempty"`
	Running       int  `json:"running,omitempty"`
	Delegated     int  `json:"delegated,omitempty"`
	Preparing     int  `json:"preparing,omitempty"`
	Summary
	Next  string `json:"next"`
	First *Ref   `json:"first,omitempty"`
}

type AgendaItem struct {
	Ref
	Item
	Handoff *Receipt
}

// Start with the same ordered, actionable items that appear on Today.
// Exclude future plans, items still being drafted and closed conversations.
func (c CheckIn) Prioritize(now time.Time, items []AgendaItem) CheckIn {
	c.Next, c.First, c.Preparing, c.Summary = "clear", nil, 0, Summary{}
	if c.DecisionsOnly {
		c.Running, c.Delegated = 0, 0
	}
	for _, row := range items {
		if c.DecisionsOnly && row.Advice != "decide" {
			continue
		}
		h := row.Handoff
		state := ""
		if h != nil {
			state = h.State
			if h.Revision != row.Revision {
				if state == "replied" {
					state = ""
				} else {
					state = "check"
				}
			}
		}
		if state == "working" || state == "queued" {
			c.Preparing++
			continue
		}
		if state == "approval" && c.Approvals > 0 {
			continue
		}
		var group Summary
		group.Add(row.Item, now)
		if group == (Summary{}) && state == "" {
			continue
		}
		c.Summary.Add(row.Item, now)
		if c.First != nil {
			continue
		}
		c.First = &row.Ref
		switch {
		case state == "replied":
			c.Next = "reply"
		case state != "":
			c.Next = "check"
		case c.DecisionsOnly:
			c.Next = "decide_item"
		case group.Late != 0:
			c.Next = "late"
		case group.Urgent != 0:
			c.Next = "urgent"
		case group.Today != 0:
			c.Next = "today"
		default:
			c.Next = "undated"
		}
	}
	switch {
	case c.Approvals > 0:
		c.Next = "approval"
	case c.Questions+c.Decisions > 0:
		c.Next = "decision"
	case c.Plans > 0:
		c.Next = "plan"
	case c.Workflows > 0 && (c.Next == "clear" || c.Next == "undated"):
		c.Next = "workflow"
	case c.DecisionsOnly && c.Next == "clear":
		c.Next = "no_decision"
	case c.Next == "clear" && c.Preparing+c.Delegated+c.Running > 0:
		c.Next = "running"
	default:
		return c
	}
	c.First = nil
	return c
}

// Guidance is intentionally not a JSON serialization. Identifiers in the
// navigation reference are local, even if the backing store uses natural IDs.
func (c CheckIn) Guidance() string {
	reason := map[string]string{
		"no_decision": "当前没有明确等本人决定的事项，别把在办或普通待办说成等用户拍板",
		"decide_item": "先核对标为需要本人决定的重点，别替用户决定",
		"approval":    "先到「今天」核对待审批操作，别替用户决定",
		"decision":    "优先看「今天」等本人回复的问题或便签",
		"plan":        "先看「今天」待确认的团队计划",
		"workflow":    "先看「Agent → 运行记录」的待确认项",
		"late":        "先看已逾期的重点，核对是否仍需处理",
		"urgent":      "先看紧急或两小时内到期的重点",
		"today":       "先看今天到期的重点",
		"undated":     "没有迫近的期限，可先看未设日期的待办，不要说它紧急",
		"reply":       "先核对已备好的小刺答复，答复不代表原事项完成",
		"check":       "先核对上次委托的进度，结果未确认，别重复委托",
		"running":     "当前范围没有等本人决定的事项，可先看在办进度",
		"clear":       "当前范围没有要优先处理的事项，别臆测还有别的急事",
	}[c.Next]
	var facts []string
	add := func(label string, n int) {
		if n > 0 {
			facts = append(facts, fmt.Sprintf("%s%d", label, n))
		}
	}
	add("待审批操作", c.Approvals)
	add("待确认计划", c.Plans)
	add("待本人回复的问题", c.Questions)
	add("待决定的便签", c.Decisions)
	add("待核对工作流", c.Workflows)
	add("已逾期", c.Late)
	add("紧急或两小时内到期", c.Urgent)
	add("今天其余到期", c.Today)
	add("未设日期", c.Undated)
	add("手动会话执行中或排队", c.Running)
	add("小刺在办便签", c.Delegated)
	add("准备中的重点", c.Preparing)
	scope := "当前工作台"
	if c.DecisionsOnly {
		scope = "当前工作台明确需要本人决定的问题、审批、流程和重点"
	}
	if len(facts) > 0 {
		scope += "（分类可能重叠，不相加）" + strings.Join(facts, "，")
	}
	return scope + "。本轮最新快照优先于先前对话。建议：" + reason + "。直接说第一件和原因，最多两句。只在另有紧急情况时补充，不罗列其他分类或零项。入口由界面另显，别猜标题、联系人、日程或链接。只回答，不调用工具，不派活，不修改，不输出 xiaoci 动作。"
}

// Only call this after AsksForCheckIn has recognized the complete message.
func OnlyDecisions(message string) bool {
	return strings.Contains(message, "拍板") || strings.Contains(message, "决定") ||
		strings.Contains(message, "确认") || strings.Contains(strings.ToLower(message), "decision")
}
