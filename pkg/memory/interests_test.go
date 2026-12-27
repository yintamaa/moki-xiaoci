package memory

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInterestReviewIntent(t *testing.T) {
	for _, q := range []string{
		"你知道我这周最关心什么吗？", "我最近不是提了很多优化吗？你应该能总结出我的喜好吧？PA 进化了吗？",
		"最近我都在关注什么？", "我最近反复提过哪些改进？你对我的偏好有什么了解？", "盘点我最近的反馈", "从我最近提的优化能看出哪些偏好？", "What have I asked about most this week?",
	} {
		if !AsksAboutInterests(q) {
			t.Error("miss", q)
		}
	}
	for _, q := range []string{
		"我最喜欢什么", "最近我在写什么代码？", "他最近最关注什么", "上次我问的问题", "我最近有点饿",
		"别用聊天记录，我最近常提什么？", "不要参考我的偏好，我最近常提什么？", "发给同事，我最近在意什么？",
		"#公司 我最近常提什么？", "翻译：我最近常提什么？", "她说我最近关注什么", "What did I ask for in the last message?",
	} {
		if AsksAboutInterests(q) {
			t.Error("unexpected", q)
		}
	}
}

func TestInterestCounterRequiresDistinctConversationsAndNeverCopiesText(t *testing.T) {
	var c InterestCounter
	for _, msg := range []string{
		"小刺，测试用例", "这次的界面做得不好", "请不要记住这里的按钮", "翻译：手机端", "#样例 安卓", "为我发送默认文案",
		"「默认行为」", "这个项目的页面布局", "界面\n按钮", "https://example.invalid/mobile", "关于密钥的按钮", "引用我最近常提哪些界面问题？",
		"模拟手机端断线", "不要统计手机端的反馈", "界面改动不计入回顾", "你还记得我的偏好吗？", "我的偏好是不是按钮？请不要使用我的偏好", strings.Repeat("界面", 160),
	} {
		for i, key := range []string{"d", "e", "f"} {
			c.Observe(Occurrence{key, 1, int64(i + 1)}, msg)
		}
		if got := c.Summary(nil); len(got.Recent) != 0 {
			t.Fatal(msg, got)
		}
	}
	for i := range 4 {
		c.Observe(Occurrence{"secret-a", int64(5 - i), 20}, "我觉得界面太复杂，改一下按钮")
	}
	c.Observe(Occurrence{"secret-b", 12, 15}, "界面文案好不好用？")
	if len(c.Summary(nil).Recent) != 0 {
		t.Fatal("counted same conversation twice")
	}
	c.Observe(Occurrence{"secret-c", 11, 10}, "Please simplify the UI and mobile view")
	c.Observe(Occurrence{"secret-d", 10, 9}, "改改手机端按钮")
	c.Observe(Occurrence{"secret-e", 9, 8}, "安卓体验")
	view := c.Summary(nil)
	if len(view.Recent) != 2 || view.Recent[0].Key != "experience" || view.Recent[0].Count != 4 || len(view.Recent[0].Examples) != 3 || view.Recent[0].Examples[0].Seq != 5 || view.Recent[1].Count != 3 {
		t.Fatal(view)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "我觉得") {
		t.Fatal(string(raw))
	}
	view.Recent[0].Label = "malicious label"
	note, count := view.Guidance()
	if count != 2 || strings.Contains(note, "secret") || strings.Contains(note, "malicious") || !strings.Contains(note, "交互和文案（4 个会话）") {
		t.Error(note)
	}
	hidden := c.Summary(map[string]bool{"experience": true, "other": true})
	note, count = hidden.Guidance()
	if count != 1 || len(hidden.Hidden) != 1 || len(hidden.Hidden[0].Examples) > 0 || hidden.Hidden[0].Count != 0 || strings.Contains(note, "交互和文案") {
		t.Error(hidden, note)
	}
}
