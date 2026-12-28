import type { Draft } from "./drafts";

// The ticket authorizes a single running turn. Never copy it into a draft.
type LiveTask = { status: string; pending_approvals?: number };
export function steerTicket(task: LiveTask | undefined, ticket: string | undefined, stale: boolean) {
  return !stale && task?.status === "running" && !task.pending_approvals ? ticket : undefined;
}

// Ordinary tasks advertise a ticket only when the durable action endpoint
// is available. Never route a stray ticket into the page-local wait path.
export function ordinaryTicket(task: (LiveTask & { controls?: { queue?: boolean; ticket?: string } }) | undefined, stale: boolean) {
  return steerTicket(task, task?.controls?.queue ? task.controls.ticket : undefined, stale);
}

export const steerIntent = (task: string, turn?: string) => JSON.stringify(["steer", turn, task]);

// Older pages saved ["steer", turn_at, null]. For a receipt recorded by
// a new Hub the editor still supplies the task. An unscoped old receipt
// must stay unconfirmed, even if it has the same operation key.
export function steerMarker(intent?: string) {
  if (!intent) return;
  try {
    const row = JSON.parse(intent);
    if (Array.isArray(row) && row[0] === "steer")
      return { task: typeof row[2] === "string" ? row[2] : undefined };
  } catch { /* Other actions can use non-JSON intents. */ }
}

export const steeringUnconfirmed = (value: Draft) => !!value.retryKey && !!steerMarker(value.retryIntent);
