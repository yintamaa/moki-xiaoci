type LineEvent = { type: string; payload: { text?: string; tool?: string; call_id?: string } };
const tools: Record<string, string> = {
  commandExecution: "正在执行命令", webSearch: "正在查阅网页", fileChange: "正在修改文件",
  mcpToolCall: "正在调用工具", Bash: "正在执行命令", Read: "正在读取文件",
};

// Only assistant output is displayable. Never echo raw tool arguments or
// reasoning, and never carry a previous turn across the running boundary.
export function turnProgress(events: readonly LineEvent[], preview = "") {
  let text = "", tool = "", count = 0;
  const finished = new Set<string>();
  let thinking = false, unmatched = false;
  for (let i = events.length - 1; i >= 0; i--) {
    const { type, payload } = events[i];
    if (type === "state" || type === "result") break;
    if (type === "thinking" && !count && !finished.size && !unmatched) thinking = true;
    if (type === "tool_result") {
      if (payload.call_id) finished.add(payload.call_id);
      else unmatched = true;
    }
    if (type === "tool") {
      count++;
      // An unlabelled result makes older tool activity ambiguous. Still
      // count the calls, but don't imply any particular one is pending.
      if (unmatched || (payload.call_id ? finished.has(payload.call_id) : finished.size > 0)) continue;
      if (!tool && !text) tool = tools[payload.tool ?? ""] ?? "正在调用工具";
    }
    if (type === "text" && !text) text = payload.text?.split("```xiaoci")[0].trim() ?? "";
  }
  const idle = thinking ? "正在思考" : "等待回复";
  return { text: preview || text, label: preview ? "正在回答" : tool || (text ? "正在处理" : idle), count };
}
