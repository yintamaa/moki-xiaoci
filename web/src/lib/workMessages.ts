import { tr } from "@life-agent/language/locale";
import { outsideKey, taskExecutor } from "./agents";
import { RUNTIME_LABEL } from "./task";
import { richPreview } from "../packages/richtext";
import { isAutomaticSession, type SessionOrigin } from "../packages/origin";
import { unconfirmedTurn } from "../packages/session-sync";
import type { OutsideSession, Task } from "../types";
import type { Activity } from "../packages/inbox/activity";
import { computerNames } from "../packages/workspace-picker/computer";
import type { ProgressLookup } from "../packages/workspace-picker/progress";

// Surface real session updates only. An idle task with no reply, or an
// imported archive, should not fabricate a notification.
export function workMessages(tasks: Task[], outside: (OutsideSession & SessionOrigin)[],
  computerName = computerNames([]), progress?: ProgressLookup): Activity[] {
  const items: Activity[] = [];
  for (const t of tasks) {
    const reply = t.result_preview ?? t.result;
    const kind = t.pending_approvals || t.status === "waiting_approval" ? "approval" :
      unconfirmedTurn(t.status, t.error) ? "unconfirmed" : t.status === "failed" ? "failed" :
      t.team?.phase === "plan_ready" ? "plan" :
      t.status === "queued" || t.status === "running" ? "running" :
      t.status === "idle" && reply?.trim() ? "reply" : null;
    if (!kind || t.team?.retired) continue;
    const wait = kind === "running" || kind === "approval" || kind === "plan" ? progress?.(taskExecutor(t)) : undefined;
    const summary = kind === "unconfirmed" ? tr("执行电脑已重连，无法确认这轮任务是否完成。请先核对结果，再决定是否重试。") :
      kind === "failed" ? t.error : kind === "reply" ? reply : wait?.line ?? t.activity;
    items.push({ id: t.id, source: [t.node && computerName(t.node), t.team?.role === "main" ? tr("小刺") : t.agent,
      RUNTIME_LABEL[t.runtime], t.workspace].filter(Boolean).join(" · "), progressLabel: wait?.label,
      title: t.title || tr("未命名会话"), time: t.updated_at, kind, automatic: isAutomaticSession(t), summary: summary?.slice(0, 160),
      preview: kind === "reply" && summary ? richPreview(summary) : undefined });
  }
  for (const o of outside) {
    if (o.mirrored) continue;
    const kind = o.state === "needs" || o.control?.pending?.length ? "question" : o.state === "working" ? "running" :
      o.state === "idle" && o.last_text?.trim() ? "reply" : null;
    if (!kind) continue;
    const wait = kind === "reply" ? undefined : progress?.(o.node);
    items.push({ id: outsideKey(o), title: o.title || tr("原窗口会话"), time: o.updated_at, kind, automatic: o.automatic,
      summary: (kind === "reply" ? o.last_text : wait?.line ?? o.activity)?.slice(0, 160), progressLabel: wait?.label,
      preview: kind === "reply" && o.last_text ? richPreview(o.last_text) : undefined,
      source: [computerName(o.node), RUNTIME_LABEL[o.runtime], o.where].filter(Boolean).join(" · ") });
  }
  return items;
}
