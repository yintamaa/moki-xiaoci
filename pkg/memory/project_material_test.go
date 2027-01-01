package memory

import "testing"

func TestProjectLessonsDistinguishSupportingMaterial(t *testing.T) {
	ws := NewWorkspace("desktop", "sample", "/checkout")
	const logic = "drawGrid 依据列宽计算居中位置，更换字体后需要重新测量每行的宽度。"
	const manual = "drawGrid 教程页面的示例位置必须与对应段落对齐。"
	const english = "readOptions tracks positions before parsing repeated parameters into groups."
	for _, tc := range []struct {
		body, question string
		want           bool
	}{
		{logic, "drawGrid 教程页面的示例位置太靠下，调整标题和正文间的空白。", false},
		{logic, "drawGrid 的性能报告要调整标题位置，在末尾补充三种机型的版本号。", false},
		{logic, "请核对 drawGrid 的居中位置在更换字体后是否正确，补全使用文档。", true},
		{logic, "为 drawGrid 手册添加如何用列宽决定位置的例子，说明特殊情况。", true},
		{logic, "切换缩放比例以后，drawGrid 的位置有时会落在两条竖线外面。", true},
		{logic, "再查 drawGrid", true},
		{manual, "修复 drawGrid 教程顶部的图标位置，保留已有的静态资源目录。", true},
		{english, "Add a readOptions tutorial with illustrations of repeated parameters and groups.", true},
		{english, "Add a copyright notice to the first page of the readOptions documentation.", false},
	} {
		q := ProjectPlan(ws, "", tc.question, "")
		h := Hit{Knowledge: Knowledge{Kind: "经验", Project: ws.Name, Body: tc.body, State: "active"}, Binding: ws.Key, Slot: "lesson/draw", Relevant: true}
		if got := q.ProjectRelevant(h, false, tc.question); got != tc.want {
			t.Errorf("matched=%t: %s", got, tc.question)
		}
		h.Slot = "manual"
		if !q.ProjectRelevant(h, false, tc.question) {
			t.Errorf("manual entry suppressed: %s", tc.question)
		}
	}
}
