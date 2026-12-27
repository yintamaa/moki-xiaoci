package memory

import (
	"regexp"
	"strings"
)

// Keep the question out of receipts. A scene narrows background suggestions
// only. Explicit references, workspace bindings and ordinary response styles
// keep their original semantics.
type focus uint8

const (
	delivery focus = 1 << iota
	product
	allFocus = delivery | product
)

// A pair of characters in a title, or "记忆", "版本" and "入口" on
// their own, are weak evidence. Check for a task or interface plus a
// corresponding action. For subject-free follow-ups, match a whole clause.
var (
	aboutMemory = regexp.MustCompile(`(?i)^(?:偏好|习惯|喜好|个人偏好|记忆)$|我(?:们)?(?:的|说过的|提过的|平[时常]的?)(?:个人|回复|答复|工作|使用|产品)?(?:偏好|习惯|喜好)|(?:你|小刺).{0,6}(?:记得我什么|记住了我哪些|对我的了解)|按我(?:的习惯|平时)|\bmy (?:preferences?|habits?)\b`)

	aboutDelivery = regexp.MustCompile(`(?i)交付|进展|项目进度|[周日月]报|汇报|同步(?:一下)?(?:进度|进展|结果|工作)|上线|验收|实测|补测|待测|测完|验过|联调|热更|部署|发版|合入|` +
		`(?:测试|验证)(?:结果|情况|范围|通过|报告)|(?:哪|各|两|三).?端.{0,5}(?:跑|测|验证)|(?:能|可以)(?:不能)?(?:马上|直接|现在|立刻)[用试](?:了|没|不|吗|么|[？?]|$)|` +
		`\b(status update|progress (?:report|update)|delivery (?:status|report)|rollout|release status)\b`)
	deliveryContext  = regexp.MustCompile(`(?i)项目|工作台|新版|版本|修[复补]|改动|修改|调整|更新|升级|工作区|电脑|桌面端|手机端|移动端|客户端|网页端|安卓|安装包|入口|接口|程序|应用|服务端|功能|软件|代码|\b(?:ios|android|web|app|api)\b`)
	deliveryQuestion = regexp.MustCompile(`进度|到哪|报告|总结|完成|完事|[做改]完|好了[没吗么]|测试|验证|发布|安装|生效|可用|(?:能|可以)(?:直接)?[用试]|试得|试一[下试]|跑[了过]`)
	shortDelivery    = regexp.MustCompile(`^(?:所以|那|现在|这[回次]|刚[才刚]|已经|到底|真[的正]?|都|还|我|能不能|可以|直接|请问|小刺|给我|帮我|说说|同步|看看)*` +
		`(?:[改做搞修写装弄]好|[做改写搞弄]完|完成|搞定|修复|生效|合上去|跑[过完]|装上|测过|发布|进度|总结|报告|到哪(?:一?步|儿|里)?|好[了没]|(?:能|可|直接|能直接)[用试]|[试用]了)(?:了|过|没有|一下|怎么样|如何|多少|[不没吗么嘛呢啊呀吧啦])*$`)

	aboutProduct = regexp.MustCompile(`(?i)工作台|产品|交互|界面|页面|文案|按钮|导航栏|侧栏|选项卡|(?:用户|使用|操作)体验|用户流程|易用|上手|弹窗|提示[语框]|配对|第一次用|新手|顺手|` +
		`[点按](?:击|过|一下)?了?没有?反应|(?:每[次回]|总是|切换|换个|怎么).{0,12}(?:重(?:来|选|新选|新设|新填)|[点按关]一遍|关掉|再[点选按]|确认)|\b(?:ui|ux|product|usability|onboarding)\b`)
	productContext  = regexp.MustCompile(`设置|入口|菜单|提示|默认|选项|电脑|手机|标题|机器名|名称|名字|设备|导航|[左右]上角|顶[上部]|底部|布局|操作|工具栏|软件|功能|头像|开关|流程|下一步|普通人|新用户`)
	productQuestion = regexp.MustCompile(`看(?:不|得)[懂清]|理解|明白|表达|说法|用词|名字|设计|体验|好看|好用|难用|[遮挡]住|挤|重叠|截断|太长|复杂|直观|难懂|麻烦|很绕|有点绕|懵|简化|点击|打开|选中|找不到|显示|(?:点|选)哪|怎么(?:改|选|放|用|摆|排)`)
	shortProduct    = regexp.MustCompile(`^(?:这个|这|这样|这么|这里|到底|很|太|真|挺|你觉得|感觉|不|有点)*(?:好看|好用|难用|好不好用|好不好看|看不懂|谁看得懂|怎么操作|直观)(?:[吗么嘛吧啊呀了呢]|怎么样|如何)*$`)
	clauses         = regexp.MustCompile(`[\n，,。！!？?；;]`)

	deliveryPref = regexp.MustCompile(`^(?:项目进[展度]|交付|汇报|每?[周日月]报|进[展度]汇报|工作汇报|发布报告|验收报告)`)
	productPref  = regexp.MustCompile(`^(?:(?:讨论|设计|做|评审|看)?产品(?:体验|设计|交互|时|的时候|评审)|界面设计|交互设计|用户体验|工作台(?:的)?(?:标题|左上角|列表|导航|详情|只显示|显示))`)
)

func questionFocus(text string) focus {
	text = strings.TrimSpace(text)
	// A phrase about preferences inside a translation or a quote does not
	// justify adding unrelated product and delivery instructions.
	if text == "" || IsPersonalReview(text) ||
		(aboutMemory.MatchString(strings.Trim(text, "，。？?！! \t")) && directReview(text)) {
		return allFocus
	}
	var f focus
	if aboutDelivery.MatchString(text) || deliveryContext.MatchString(text) && deliveryQuestion.MatchString(text) {
		f |= delivery
	}
	if aboutProduct.MatchString(text) || productContext.MatchString(text) && productQuestion.MatchString(text) {
		f |= product
	}
	for _, part := range clauses.Split(text, 12) {
		part = strings.TrimSpace(part)
		if shortDelivery.MatchString(part) {
			f |= delivery
		}
		if shortProduct.MatchString(part) {
			f |= product
		}
	}
	return f
}

// Match keeps full title references, project notes and ordinary retrieval.
// A shared fragment such as “直接” in a title must not on its own revive
// an unrelated background preference.
func (q Query) Match(h Hit, exact, partial bool) bool {
	if exact || !partial {
		return exact
	}
	scope := preferenceFocus(h)
	return scope == 0 || q.focus&scope != 0
}

func preferenceFocus(h Hit) focus {
	if h.Kind != "偏好" || h.Project != "" || h.State != "active" {
		return 0
	}
	var f focus
	for _, field := range []string{h.Title, h.Body} {
		s := unprefix(field)
		if deliveryPref.MatchString(s) {
			f |= delivery
		}
		if productPref.MatchString(s) {
			f |= product
		}
	}
	return f
}

// Match reasons are coarse, non-sensitive labels. They never authorize an
// action, change the scope or assert that a model adopted the suggestion.
func (q Query) reason(h Hit) (string, bool) {
	switch {
	case h.Project != "":
		return "project", true
	case h.Relevant:
		return "match", true
	}
	f := preferenceFocus(h)
	switch {
	case f == 0 || q.focus == allFocus:
		return "default", true
	case f&q.focus&delivery != 0:
		return "delivery", true
	case f&q.focus&product != 0:
		return "product", true
	default:
		return "", false
	}
}
