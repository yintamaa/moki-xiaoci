export type Mode = "off" | "shadow" | "confirm" | "auto";
export interface Chat { id: string; title: string; kind: string }
export interface Summary extends Chat { mode: Mode; status: string; revision: number }
export interface Turn {
  id: string; at: number; incoming: string; draft?: string; actual?: string; status: string;
  reason?: string; replay?: boolean; automatic?: boolean; sent_at?: number;
}
export interface View {
  available: boolean; writable: boolean; binding: string; changed: boolean; style: string; suffix: string;
  state: { revision: number; mode: Mode; tone: string; current?: Turn; recent?: Turn[]; habits: { Edits: number } };
}
export type Change =
  | { action: "configure"; mode: Mode; tone: string; confirm_auto: boolean }
  | { action: "send"; message: string; text: string }
  | { action: "stop" | "dismiss" | "retry" | "checked" | "forget" | "rehearse" };
export type Command = Change & { revision: number; binding: string };
export interface Client {
  list(): Promise<Summary[]>;
  read(id: string): Promise<View>;
  change(id: string, cmd: Command): Promise<void>;
}

export function reviewRequired(t?: Pick<Turn, "status">) {
  return !!t && ["pending", "failed", "unknown", "sending"].includes(t.status);
}

export function canApprove(view: View, draft: string) {
  const { mode, current } = view.state;
  return !!view.binding && view.writable && !view.changed && (mode === "confirm" || mode === "auto") &&
    current?.status === "pending" && !current.replay && !!draft.trim() && [...draft.trim()].length <= 600 &&
    !draft.trim().startsWith("/") && !draft.includes("AI 代答");
}
