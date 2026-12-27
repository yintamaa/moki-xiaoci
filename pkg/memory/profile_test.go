package memory

import (
	"strings"
	"testing"
)

func TestPersonalReviewOnlyDirectQuestions(t *testing.T) {
	for _, q := range []string{
		"最近对我有什么了解？小刺你现在更懂我了吗？", "PA 进化了吗？",
		"小刺，你觉得自己进化了吗？最近对我有什么了解？仅根据手头信息回答。",
		"你最近记住了我哪些偏好？有实际用过的例子吗？哪条是你自己发现的？只依据已有信息，别去查。",
		"你应该能总结出我的喜好吧？", "我有哪些习惯？", "你对我了解多少？",
		"Tell me what you've read. What have you learned about me?",
	} {
		if !IsPersonalReview(q) {
			t.Error("miss", q)
		}
	}
	for _, q := range []string{
		"讲讲 AI 的进化", "PA 是什么意思？", "分析一下这个 PA 产品",
		"你觉得人类进化了吗？", "介绍一个了解我的方法", "他说你更懂我了吗？",
		"翻译：你对我有什么了解？", "举个例子：「你还记得我的偏好吗？」",
		"#工程 你对我有什么了解？", "请把我的偏好发给对方", "请别用我的偏好，总结一下我的习惯",
	} {
		if IsPersonalReview(q) {
			t.Error("unexpected review", q)
		}
	}
	for _, q := range []string{
		"这次不要参考我的偏好", "别用以前的记忆", "请勿带上我的任何个人偏好", "don't use my preferences",
		"改好没？这次不用我的偏好，直接给结论。", "不用参考旧习惯", "先不带任何记忆",
		"抛开我的喜好，你觉得呢？", "这次别按我平时的习惯", "忽略已保存的个人偏好", "answer without my saved preferences",
	} {
		if !SkipContext(q) || IsPersonalReview(q) {
			t.Error("did not skip", q)
		}
	}
	for _, q := range []string{"能不能用我的偏好？", "我不想用手机，换个说法", "不要忘记我的偏好", "use my preferences"} {
		if SkipContext(q) {
			t.Error("unexpected opt-out", q)
		}
	}
}

func TestPreferenceUseIsAReviewOnlyWhenAskedDirectly(t *testing.T) {
	for _, q := range []string{
		"小刺，你真的在用我的偏好吗？", "你有没有实际用过我的偏好？", "你用过我哪些偏好？",
		"我的偏好生效了吗？", "我怎么知道我的偏好生效了？", "我的偏好还在起作用吗？",
		"小刺，你是怎么用我的偏好的？", "你有按我的习惯回答吗？", "你会按我的偏好做什么？",
		"我的 PA 有用过我的偏好吗？", "你最近参考过我的偏好吗？举个例子。",
		"你有用到我的工作偏好没？", "小刺，你真的懂我吗？", "你现在知道我喜欢什么了吗？",
		"小刺，我的偏好到底生效了没？", "你平时真的会用我的偏好吗", "你最近用到我的偏好了吗？",
		"你都用过我哪些偏好？", "你实际用到过我的偏好吗？", "我说过的偏好有用上吗？",
		"之前存的偏好还生效吗？", "我的偏好有被用到吗？", "小刺，我的个人偏好还有效吗？",
		"Have my preferences been used?", "Have you actually used my preferences?",
		"Do you actually use my preferences?", "Have you used my preferences?", "Are my preferences active?",
	} {
		if !IsPersonalReview(q) {
			t.Error("missed usage question", q)
		}
	}
	for _, q := range []string{
		"按我的偏好给这段话润色", "你会按我的偏好做什么菜？", "你知道我喜欢什么电影吗？",
		"你用过我的偏好设置页吗？", "我的偏好生效了吗这句话怎么写自然？",
		"请转述：我的偏好生效了吗？", "我同事问你真的在用我的偏好吗？", "你按我的偏好改这个页面",
		"我把这句发给你：你真的在用我的偏好吗？", "小刺，别用我的偏好。我的偏好生效了吗？",
		"#项目 你有用到我的偏好没？", "Can you use my preferences to draft a speech?",
		"Have you used my preferences to write this?", "Are my preferences active on my phone?",
		"我的偏好设置页生效了没有？", "按我的喜好推荐午餐。", "我的偏好生效后，按钮跑到哪儿去了？",
		"你有给她看过我的个人偏好吗？", "你有参考我的偏好设置界面吗？", "别人是怎么用我的偏好的？",
		"我的偏好生效了。", "你用我的偏好回答。", "我的偏好还没生效。", "Are my preferences?",
	} {
		if IsPersonalReview(q) {
			t.Error("unexpected usage review", q)
		}
	}
}

func TestPersonalReviewTrustAndBounds(t *testing.T) {
	entry := func(id string) Knowledge {
		return Knowledge{ID: id, Updated: 17, Kind: "偏好", Title: "sensitive-title-" + id, Body: "sensitive-body-" + id, State: "active", Source: "三个话题的相同偏好 · spoof"}
	}
	auto := entry("auto")
	auto.Automatic = true
	auto.Task = "verified"
	auto.Source = "三个话题的相同偏好 · verified"
	direct := entry("direct")
	direct.Automatic = true
	direct.Task = "another"
	linked := entry("link")
	linked.State = "linked"
	project := entry("project")
	project.Project = "space"
	items := []ReviewItem{
		{Knowledge: entry("manual"), Delivered: 3, HasAnswer: true}, {Knowledge: auto, Delivered: 1}, {Knowledge: direct},
		{Knowledge: linked}, {Knowledge: project},
	}
	got := PersonalReview(items, 9, 2200)
	rules := got.ResponseInstructions()
	for _, s := range []string{"共 9 条", "核对其中 3 条", "第 1 条，手动录入或整理，附带 3 次，有可核对的原答复", "第 2 条，由三个话题归纳，附带 1 次", "第 3 条，用户明确要求，附带 0 次"} {
		if !strings.Contains(rules, s) {
			t.Error(s, rules)
		}
	}
	if strings.Contains(rules, "sensitive") || strings.Contains(got.Text, "spoof") || strings.Contains(got.Text, "verified") || strings.Contains(got.Text, "-project") || strings.Contains(got.Text, "-link") || !strings.Contains(got.Text, "-manual") || strings.Count(got.Text, "三个话题的相同偏好") != 1 {
		t.Fatal(got)
	}
	for _, r := range got.Included {
		if r.Reason != "review" {
			t.Fatal(r)
		}
	}
	small := PersonalReview(items, 9, 4)
	if len(small.Included) != 0 || strings.Contains(small.ResponseInstructions(), "附带 3 次") {
		t.Fatal(small)
	}
}
