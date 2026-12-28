// Items are a snapshot, newest first. Live arrivals shouldn't move the cursor.
export type Recall = { items: string[]; index: number; caret: number };
export type HistoryKey = "older" | "newer" | "search" | "restore";

type Message = { seq: number; type: string; payload: { mode?: string; text?: string } };

// A delegated task can start with a generated instruction. Priority handoffs
// also contain material assembled by the host rather than typed in this box.
export function sentMessages(events: readonly Message[], skipInitial = false): string[] {
  const messages: string[] = [];
  for (const { seq, type, payload } of events) {
    if (type !== "user" || (skipInitial && seq === 1) || payload.mode === "priority") continue;
    if (typeof payload.text === "string" && payload.text.trim()) messages.push(payload.text);
  }
  return messages;
}

export function recall(current: Recall | undefined, action: HistoryKey, draft: string, caret: number,
  messages: readonly string[]): Recall | undefined {
  if (action === "restore") return;
  if (action === "newer") return current && current.index > 0 ? { ...current, index: current.index - 1 } : undefined;
  if (current) {
    const index = Math.min(current.index + 1, current.items.length - 1);
    return { ...current, index };
  }

  const query = action === "search" ? draft.trim().toLowerCase() : "";
  const items: string[] = [];
  for (let i = messages.length - 1; i >= 0; i--) {
    const text = messages[i].replace(/\r\n?/g, "\n");
    if (!text.trim() || text === items[items.length - 1] || (query && !text.toLowerCase().includes(query))) continue;
    items.push(text);
  }
  if (items.length) return { items, index: 0, caret };
}

export function historyKey(key: string, ctrl: boolean): HistoryKey | undefined {
  if (ctrl) {
    switch (key.toLowerCase()) {
      case "p": return "older";
      case "n": return "newer";
      case "r": return "search";
      case "g": return "restore";
    }
  } else {
    if (key === "ArrowUp") return "older";
    if (key === "ArrowDown") return "newer";
    if (key === "Escape") return "restore";
  }
}

// Use UTF-16 offsets like textarea.selectionStart. Keep browser select-all,
// search, close-tab and redo on systems where Control is the primary modifier.
export function lineEdit(key: string, apple: boolean, text: string, caret: number, killed: string) {
  const start = caret ? text.lastIndexOf("\n", caret - 1) + 1 : 0;
  const next = text.indexOf("\n", caret);
  const end = next < 0 ? text.length : next;
  switch (key.toLowerCase()) {
    case "a": return apple ? { move: start } : undefined;
    case "e": return { move: end };
    case "u": return { from: start, to: caret, insert: "" };
    case "k": return apple ? { from: caret, to: end === caret && next >= 0 ? end + 1 : end, insert: "" } : undefined;
    case "w": {
      if (!apple) return;
      let from = caret;
      while (from > start && /\s/.test(text[from - 1])) from--;
      while (from > start && !/\s/.test(text[from - 1])) from--;
      return { from, to: caret, insert: "" };
    }
    case "y": return apple && killed ? { from: caret, to: caret, insert: killed } : undefined;
  }
}
