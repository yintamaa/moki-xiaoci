import type { Handoff, ItemRef } from "./handoff";

export type CheckIn = {
  next: "decision" | "approval" | "plan" | "workflow" | "running" | "late" | "today" |
    "urgent" | "undated" | "reply" | "check" | "clear" | "unavailable" | "decide_item" | "no_decision";
  first?: ItemRef;
};

type Row = ItemRef & { title: string; state: string; reason: string; handoff?: Handoff;
  advice?: string; rank: number; day?: string; due: number };

export function latestCheckIn<T extends { type: string }>(events: T[]) {
  for (let i = events.length - 1; i >= 0; --i)
    if (events[i].type === "today_context") return events[i];
}

// Never reconstruct an old answer from another item, even one with the
// same name. A handoff can change without an edit to the underlying todo.
export function currentItem<T extends Row>(snapshot: CheckIn, items: T[], today?: string, now = Date.now()) {
  const ref = snapshot.first;
  if (!ref?.id || !(ref.revision > 0)) return;
  const item = items.find(row => row.id === ref.id && !!row.personal === !!ref.personal);
  if (!item || item.revision !== ref.revision || item.state !== "open" || item.reason === "对方已撤销") return;
  const h = item.handoff;
  if (snapshot.next === "reply")
    return h?.revision === item.revision && h.state === "replied" && h.reply ? item : undefined;
  if (snapshot.next === "check")
    return h && h.state !== "replied" && (h.revision !== item.revision || h.state === "check" || h.state === "approval") ? item : undefined;
  if (h && !(h.state === "replied" && h.revision !== item.revision)) return;
  if (snapshot.next === "decide_item") return item.advice === "decide" ? item : undefined;
  const late = item.due > 0 ? item.due <= now : today && item.day && item.day < today;
  const timing = late ? "late" : item.rank < 2 ? "urgent" : !item.day && !item.due ? "undated"
    : item.day === today ? "today" : undefined;
  return snapshot.next === timing ? item : undefined;
}

export function checkInHref({ next }: CheckIn, item: Row | undefined, receipt: (h: Handoff) => string) {
  if (next === "workflow") return "#/agents?tab=runs";
  if (next === "running") return "#/today?focus=activity";
  if (["decision", "approval", "plan"].includes(next)) return "#/today?focus=decisions";
  if (!item) return "#/today";
  if ((next === "reply" || next === "check") && item.handoff) return receipt(item.handoff);
  const id = encodeURIComponent(item.id);
  return item.personal ? "#/personal?item=" + id : "#/today?highlight=" + id + "&revision=" + item.revision;
}
