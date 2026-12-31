// Use the same line boundaries as agentjson.Block. Ambiguous or unclosed
// blocks stay visible so the original reply can be inspected and corrected.
export function stripActions(text: string) {
  let fence = "", offset = 0, start = -1, end = -1;
  for (const raw of text.split("\n")) {
    const line = raw.replace(/[ \t\r]+$/, "");
    if (fence) {
      if (line === fence) {
        if (start >= 0 && end < 0) end = offset + raw.length;
        fence = "";
      }
    } else if (line === "```xiaoci") {
      if (start >= 0) return text.trim();
      start = offset;
      fence = "```";
    } else {
      fence = /^(`{3,}|~{3,})/.exec(line)?.[0] ?? "";
    }
    offset += raw.length + 1;
  }
  if (end >= 0) text = text.slice(0, start) + text.slice(end);
  return text.replace(/\n{3,}/g, "\n\n").trim();
}
