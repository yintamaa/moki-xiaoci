package memory

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	// Keep these as questions addressed to the PA. "What is a PA?" and
	// "Explain how preferences work" should stay ordinary questions.
	aboutMe         = regexp.MustCompile(`(?i)(?:你|小刺|\bpa\b|^最近)\s*(?:觉得|认为|自己|现在|最近|目前|这几天|还|更|真的|比以前|比之前|变得|又|到底|有){0,5}(?:对我.{0,6}了解|了解我(?:什么|多少|哪些|吗|了没)|懂我(?:了|吗|么|没|多少)|对我的(?:认识|了解)有(?:哪些|什么)变化|进化了?(?:没|吗|如何|到哪|多少))|what (?:have you (?:learned|learnt)|do you (?:know|remember)) about me\b`)
	myHabits        = regexp.MustCompile(`(?i)(?:记住|记得|学到|发现|总结|归纳|了解|掌握|回顾|列出|说说|盘点|讲讲)[^，,。！？?\n]{0,9}我(?:的|哪些|什么|最近|多少|个人|平时|工作|答复|回复){0,4}(?:偏好|习惯|喜好)|我(?:的|有)(?:哪些|什么|多少)(?:个人)?(?:偏好|习惯|喜好)|(?:what are|summarize) my preferences\b`)
	profileIndirect = regexp.MustCompile(`(?i)示例|例如|比如|例句|转述|翻译|[他她][说问]|别人|对方|原文|引用|假设|如果|台词|转发|代发|发给|发送|发布|代写|替我写|代码|产品方案|写一(?:篇|份|封)|\b(example|translate|quote|publish|send|suppose|pretend)\b`)
	// 不用 can itself mean “do not use”. Do not require another verb as
	// in 不用参考, or match the positive question 能不能用我的偏好.
	skipContext = regexp.MustCompile(`(?i)(?:(?:不(?:要|用|必|需|许|想)?|别|请勿|无需|禁止)(?:再|去|主动|自动)?(?:查|读取|用|参考|引入|带上|带入|带|使用|依赖|应用|沿用|考虑|查看|套用|看|搜|按照?|根据)|忽略|跳过|抛开|撇开)\s*` +
		`(?:我的|任何|已有|以前的|之前的|以往的|过去的|之前|个人|我?平时的|我?平常的|长期|已保存的|保存的|默认|旧|自动){0,3}(?:偏好|记忆|喜好|习惯)|` +
		`\b(?:ignore|skip|without|(?:do not|don't|don’t) (?:use|apply|recall)) (?:my |any |saved |personal )*(?:preferences?|memories|memory|habits?)\b`)
)

// Requests a one-turn hold on memory retrieval. Never delete anything
// and never claim to have erased the native conversation or its history.
func SkipContext(text string) bool { return skipContext.MatchString(text) }

// Asking if a saved preference was used is an audit, even when the user
// does not ask to list preferences. Require the whole question so an
// instruction like "use my preferences to write..." stays an ordinary task.
const (
	personalObject = `我(?:的|哪些)(?:工作|个人|回复|答复)?(?:偏好|习惯|喜好)`
	// "我的偏好生效了吗" vs. "你用过我的偏好吗". Keep both bounded and
	// end the match before any new action ("按我的喜好推荐午餐").
	preferenceStatus = `(?:我怎么(?:知道|确认|看出))?(?:我的|我说过的|之前存的|已保存的)(?:工作|个人)?偏好` +
		`(?:到底|真的|还|在|已经|有没有|有|被){0,3}(?:生效|有效|起作用|用上|用到)`
	preferenceUse = `你?(?:平时|都|到底|现在|真的|最近|有|有没有|实际|还|在|是怎么|怎么|如何|会){0,4}(?:` +
		`(?:用|参考|采用|应用|使用)(?:到|过|到过|了)?` + personalObject + `的?|` +
		`(?:按|按照)` + personalObject + `(?:回答|回复|做)(?:过|什么)?|知道我喜欢什么)`
)

var usageQuestion = regexp.MustCompile(`^(?:(?:小刺|(?:我的)?pa)[，,]?)?(?:请问[，,]?)?(?:` +
	preferenceStatus + `|` + preferenceUse + `)了?(?:吗|么|没|没有|呢|啊|呀)?[?？!！。]*(?:举个例子|有例子吗)?[?？!！。]*$`)

var usageQuestionEN = regexp.MustCompile(`(?i)^(?:(?:(?:do|did) you (?:actually )?(?:use|follow|apply)|` +
	`have you (?:(?:ever|actually) )?(?:used|applied|followed)) my preferences|` +
	`are my preferences active|have my preferences been used)[?.!]*$`)

func asksAboutUse(text string) bool {
	if usageQuestionEN.MatchString(strings.TrimSpace(text)) {
		return true
	}
	s := compact(text)
	return usageQuestion.MatchString(s) && (strings.ContainsAny(s, "？?吗么没呢") || strings.Contains(s, "怎么") ||
		strings.Contains(s, "如何") || strings.Contains(s, "哪些") || strings.Contains(s, "什么"))
}

// Use only for an unquoted, direct personal question. A pasted example,
// named project, queued draft or another person's request isn't a review.
func IsPersonalReview(text string) bool {
	return directReview(text) && (aboutMe.MatchString(text) || myHabits.MatchString(text) || asksAboutUse(text))
}

func directReview(text string) bool {
	return utf8.RuneCountInString(text) <= 360 && !strings.ContainsAny(text, "#@<>{}\x60“”「」『』\"‘’") &&
		!projectCue.MatchString(strings.TrimSpace(text)) && !profileIndirect.MatchString(text) && !SkipContext(text)
}

func (k Knowledge) inferred() bool {
	return k.Automatic && k.Task != "" && k.Source == "三个话题的相同偏好 · "+k.Task
}

// ReviewItem contains only a currently active record and its own revision's
// past deliveries. The text of earlier conversations never enters a review.
type ReviewItem struct {
	Knowledge
	Delivered int
	HasAnswer bool
}

// PersonalReview makes the provenance of selected preferences explicit.
// The counts belong to earlier non-review turns only.
func PersonalReview(items []ReviewItem, total, budget int) Context {
	hits := make([]Hit, 0, len(items))
	byID := make(map[string]ReviewItem)
	for _, item := range items {
		if item.State != "active" || item.Project != "" || item.Shared || item.Kind != "偏好" || item.ID == "" {
			continue
		}
		byID[item.ID] = item
		k := item.Knowledge
		if !k.Automatic {
			k.Source = "手动录入或整理"
		} else if !k.inferred() {
			k.Source = ""
		}
		hits = append(hits, Hit{Knowledge: k})
	}
	c := Plan("").Context(hits, budget)
	var note strings.Builder
	fmt.Fprintf(&note, "\n用户在回顾自己的个人偏好。生效的个人偏好共 %d 条。本轮能核对其中 %d 条，按输入顺序列出。区分整理、用户明说和跨话题归纳。未列出的不要猜测。默认先用一句话回答，随后最多举两个具体例子，各一行。用户要求更全时再展开。只报能核对的变化，少说套话。本轮前 7 天当前版本的附带次数不能证明答复做到了。\n", total, len(c.Included))
	if total == 0 {
		note.WriteString("没有已生效的个人偏好，不能据此断定从未聊过。\n")
	} else if len(c.Included) > 0 {
		note.WriteString("若问是否生效或用过，先区分已保存和回答时提供过。用日常说法，例如「过去 7 天，工作台在几次提问时提供了这条要求」。用偏好的短名称和实际次数，各说一遍。零次就说还没有使用记录。别用编号、附带或输入等术语。没有看到原答复，不能举出未经核实的实例。有原答复时可提示去「我的偏好」核对有没有做到。默认合计不超过 120 字。\n")
	}
	for i, ref := range c.Included {
		c.Included[i].Reason = "review"
		item := byID[ref.ID]
		origin := "手动录入或整理"
		if item.inferred() {
			origin = "由三个话题归纳"
		} else if item.Automatic {
			origin = "用户明确要求"
		}
		fmt.Fprintf(&note, "第 %d 条，%s，附带 %d 次", i+1, origin, item.Delivered)
		if item.HasAnswer && item.Delivered > 0 {
			note.WriteString("，有可核对的原答复")
		}
		note.WriteString("。\n")
	}
	c.review = note.String()
	return c
}
