// Package dialog decides when a personal assistant can answer without tools.
package dialog

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Explicit requests take the native path immediately. This is a latency hint,
// not a permission boundary. Ambiguous inputs can still request escalation.
var needsTools = regexp.MustCompile("(?i)(https?://|查一下|查查|查阅|查找|查询|核实|核对|联网|搜索|搜一下|最新|实时|现价|天气|费率|价格|费用|收费|账单|快递|日程|我的消息|帮我发|发给|发送|打开|读取|读一下|仓库|项目里|代码库|文件|日志|命令|执行|运行|安装|部署|改一下|修改|修复|删除|提交|创建|安排|提醒我|验收|督办|交给|派活|派给|便签|任务进度|\\b(search|browse|fetch|latest|weather|price|deploy|install|run|execute|commit|send|schedule|remind|file|repository)\\b)")

// AnswerGuidance is the same for chat and native replies. Missing evidence
// cannot be filled in just to match the user's preferred report format.
const AnswerGuidance = "按本轮要求和适用的答复偏好直接回答。事实以已有依据为限。用户要求仅据给定情况判断是否完成或整理进展时，只依据材料写一份短正文，不另查、不调用工具或派活，首句默认交代结果和实测范围。不加引导语，不重复，不反问要不要派活。看到入口只能说可见，不能推断功能可用。打开页面不等于完成操作，测过不代表通过。未给结果就说结果未知，未测只说未验证。证据不足时说不能确认，别断言已经或尚未做完。没有依据的入口、数据和时间说明缺口或省略。除非用户明确要模板或举例，汇报中不写占位符、待填字段或虚构的例子。"

func Eligible(message string) bool {
	message = strings.TrimSpace(message)
	return message != "" && utf8.RuneCountInString(message) <= 2000 && !needsTools.MatchString(message)
}

func Prompt(message, history, memory string) string {
	var b strings.Builder
	if history != "" {
		b.WriteString("此前对话（只供参考，不重复执行）\n" + history + "\n")
	}
	if memory != "" {
		b.WriteString("相关记忆（只作参考）\n" + memory + "\n")
	}
	b.WriteString("本次用户消息\n" + message)
	return b.String()
}

// Visible strips the start of a control block even while its fence is incomplete.
func Visible(s string) string {
	const fence = "```xiaoci"
	if i := strings.Index(s, fence); i >= 0 {
		s = s[:i]
	}
	for n := len(fence) - 1; n > 0; n-- {
		if strings.HasSuffix(s, fence[:n]) {
			return strings.TrimSpace(s[:len(s)-n])
		}
	}
	return strings.TrimSpace(s)
}
