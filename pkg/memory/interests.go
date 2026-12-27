package memory

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Repeated product questions are evidence of attention, not standing orders.
// A closed vocabulary lets the owner inspect broad trends without copying
// project content into the PA or extending the reach of a saved project rule.
type area struct {
	key, label string
	words      *regexp.Regexp
}

var areas = []area{
	{"experience", "交互和文案", regexp.MustCompile(`(?i)交互|使用体验|用户体验|操作体验|界面|页面布局|好不好用|好用吗|不好用|易用|看不懂|好看吗|不好看|文案|按钮|太复杂|不直观|表达方式|\b(?:ui|ux|usability)\b`)},
	{"mobile", "手机端体验", regexp.MustCompile(`(?i)手机端?|移动端|安卓|三端|跨端|\b(?:ios|android|iphone|mobile)\b`)},
	{"delivery", "交付和验证", regexp.MustCompile(`(?i)热更新|热更|生效了吗|实际用|能用了|能用吗|可用了吗|验证|验收|实测|交付|上线了吗|覆盖升级|测试结果|\b(?:verified|rollout|acceptance test)\b`)},
	{"defaults", "默认行为和自动化", regexp.MustCompile(`(?i)默认|自动化|自动(?:切换|同步|接入|更新|保存|识别|分拣|执行|运行|启动|退出|学习|记住|选择|恢复|发现|生成|处理)|静默|免打扰|\b(?:automate|defaults?|automatically)\b`)},
	{"alternatives", "参考同类实现", regexp.MustCompile(`(?i)对标|参考(?:一下|下|其他|优秀|同类|现有|别人|它|他|类似|[a-z])|借鉴|对齐.{0,8}(?:能力|体验|实现|功能)|\b(?:compare with|take inspiration)\b`)},
	{"continuity", "切换和恢复", regexp.MustCompile(`(?i)切换(?:工作台|节点|电脑|项目|会话|工作区|hub|node)|断线|续聊|恢复(?:对话|会话|现场|草稿|工作区)|保留草稿|接着上次|重启后|\b(?:reconnect|resume session)\b`)},
	{"personalization", "个人助理和偏好", regexp.MustCompile(`(?i)我的偏好|个人助理|个性化|自动记忆|自迭代|\b(?:pa|personalization)\b`)},
}

var discussed = regexp.MustCompile(`(?i)^(?:转述|引用|翻译|原文|转发|示例|假设|比如|举例|样例|例句|邮件|对方说|[他她]说|模拟|测试用例|工作台刚刚重启)|(?:原话|指令|举例|引用|例句|原文|同事说|用户说|假设|样例|示例|翻译)[：:]|\b(?:example|translate|hypothetical|quoted)\b`)
var recentRequests = regexp.MustCompile(`(?i)(?:我(?:这几天|近[几一7七]天|这周|最近|这阵子)|(?:这几天|这周|最近|近[几一7七]天)我).{0,10}(?:关注|提过|提了|提的|在提|说过|在意|关心|反馈|强调|抱怨|要求|反复|在聊|在催|常问|最常|常提).{0,14}(?:什么|啥|哪些|哪几|多少|吗|没|[?？])|(?:总结|盘点|回顾|归纳|列出).{0,4}我(?:这周|最近|这几天).{0,6}(?:关注点|反馈|改进|优化|重点|常提的事)|\bwhat (?:have|did) i\b.{0,15}\b(?:ask|request|care|focus|mention)\w*\b.{0,18}\b(?:recently|lately|this week|most)\b`)
var skipHistory = regexp.MustCompile(`(?i)(?:不(?:要|用|许|必|能)|请勿|无需|别|禁止).{0,12}(?:对话|会话|记录|历史|消息|统计|汇总|算进)|(?:不计入|排除).{0,8}(?:统计|回顾|汇总)|\b(?:without|ignore|don't|do not).{0,24}\b(?:chats?|history|conversations?)\b`)

func AsksAboutInterests(text string) bool {
	return directReview(text) && recentRequests.MatchString(text) && !skipHistory.MatchString(text)
}

func areaFor(key string) (area, bool) {
	for _, a := range areas {
		if key == a.key {
			return a, true
		}
	}
	return area{}, false
}

func InterestLabel(key string) string {
	a, _ := areaFor(key)
	return a.label
}

type Occurrence struct {
	Task string `json:"task"`
	Seq  int64  `json:"seq"`
	At   int64  `json:"at"`
}

type Interest struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Count    int          `json:"count"`
	Examples []Occurrence `json:"examples"`
}

type Interests struct {
	Recent []Interest `json:"recent"`
	Hidden []Interest `json:"hidden,omitempty"`
}

// The host supplies direct inputs only, newest first, and a fresh counter
// for each review. No raw text survives Observe.
type InterestCounter struct {
	seen  map[string]map[string]bool
	items map[string]*Interest
}

func (c *InterestCounter) Observe(e Occurrence, text string) {
	text = strings.TrimSpace(text)
	if e.Task == "" || e.Seq <= 0 || e.At <= 0 || utf8.RuneCountInString(text) > 300 ||
		strings.ContainsAny(text, "\n\r\t#@<>{}\\\x60“”「」『』\"‘’") ||
		!EligibleSource(text) || projectCue.MatchString(text) || discussed.MatchString(text) ||
		SkipContext(text) || skipHistory.MatchString(text) || IsPersonalReview(text) || AsksAboutInterests(text) {
		return
	}
	if c.seen == nil {
		c.seen = make(map[string]map[string]bool)
		c.items = make(map[string]*Interest)
	}
	for _, a := range areas {
		if !a.words.MatchString(text) || c.seen[a.key][e.Task] {
			continue
		}
		if c.items[a.key] == nil {
			c.items[a.key] = &Interest{Key: a.key, Label: a.label}
			c.seen[a.key] = make(map[string]bool)
		}
		c.seen[a.key][e.Task] = true
		i := c.items[a.key]
		i.Count++
		if len(i.Examples) < 3 {
			i.Examples = append(i.Examples, e)
		}
	}
}

// Release aggregate categories only after three distinct conversations.
// Links stay on the workbench. No event identifier reaches the model.
func (c InterestCounter) Summary(hidden map[string]bool) Interests {
	out := Interests{Recent: []Interest{}}
	for _, a := range areas {
		if hidden[a.key] {
			out.Hidden = append(out.Hidden, Interest{Key: a.key, Label: a.label})
			continue
		}
		if i := c.items[a.key]; i != nil && i.Count >= 3 {
			out.Recent = append(out.Recent, *i)
		}
	}
	slices.SortStableFunc(out.Recent, func(a, b Interest) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return cmp.Compare(b.Examples[0].At, a.Examples[0].At)
	})
	return out
}

// Frequency contains no links, workspace identifiers or original input.
type Frequency struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

func (r Interests) Top() []Frequency {
	top := make([]Frequency, 0, 3)
	for _, v := range r.Recent {
		label := InterestLabel(v.Key)
		if label != "" && v.Count >= 3 {
			top = append(top, Frequency{Label: label, Count: v.Count})
		}
		if len(top) == 3 {
			break
		}
	}
	return top
}

func (r Interests) Guidance() (string, int) {
	var counts []string
	for _, topic := range r.Top() {
		counts = append(counts, fmt.Sprintf("%s（%d 个会话）", topic.Label, topic.Count))
	}
	if len(counts) == 0 {
		return "\n本轮没有可核对的近期高频话题。只说证据不足，不要猜测、遍历会话或把既有偏好当作统计。\n", 0
	}
	return "\n近 7 天普通会话中反复提到：" + strings.Join(counts, "、") + "。只问最近常提什么时，直接用一句话回答方向和会话数，到此结束。还问个人偏好或变化时，另用一两句说明已知偏好的来源和实际例子。没有自动归纳证据就直说。未追问时省去统计方法、操作提示和免责声明。\n" +
		"判断边界（不复述）：按最近至多 500 条短消息分会话计数，类别可重叠，可在「我的偏好」查原话。提得多不代表喜欢，不推断具体做法、长期偏好、学习成果或授权，不虚构项目和原话。\n", len(counts)
}
