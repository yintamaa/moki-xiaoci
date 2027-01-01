package memory

import "testing"

func TestAPILessonCrossLanguageType(t *testing.T) {
	ws := NewWorkspace("node", "sample", "/repo")
	for _, tc := range []struct {
		lesson, request string
		want            bool
	}{
		{"numbers.approx 处理整数应先检查其浮点转换是否改变比较。", "检查 numbers.approx 的 abs 容差为自定义 int 子类时，旧版和本版行为是否一致。", true},
		{"numbers.approx 处理整数应先检查其浮点转换是否改变比较。", "numbers.approx 在嵌套字典打印多余键时的错误信息不完整，请修正报错。", false},
		{"解析 parseInput 时检查 str 的分支。", "parse_input 在字符串末尾有空格时会抛异常，其他格式仍正常。", true},
		{"解析 parseInput 时检查 str 的分支。", "printInput 在字符串末尾有空格时会抛异常，其他格式仍正常。", false},
		{"连接端将 int 转换成整数时报错。", "检查输出端对 int 这种类型的处理规则，仔细核对日志行的日期。", false},
		{"不要把布尔参数当作空值，留意 parseArgs 的处理。", "请检查 parseArgs 调用，boolean 和非数字开关都要测试。", true},
		{"不要把布尔参数当作空值，留意 parseArgs 的处理。", "请检查 parseArgs 调用，booleanValue 和非数字开关都要测试。", false},
	} {
		const criteria = "补充对应的回归测试，保留已有行为。"
		q := ProjectPlan(ws, "", tc.request, criteria)
		h := Hit{Knowledge: Knowledge{Kind: "经验", Body: tc.lesson, Project: ws.Name, State: "active"}, Binding: ws.Key, Slot: "lesson/verified", Relevant: true}
		if q.ProjectRelevant(h, false, "\n"+tc.request+"\n"+criteria) != tc.want {
			t.Errorf("unexpected match: %s", tc.request)
		}
	}
}
