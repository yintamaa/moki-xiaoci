import { tr } from "@life-agent/language/locale";
import { ChevronRight, Pin } from "lucide-react";
import { ActivityContent } from "../packages/inbox/activity";
import { richPreview } from "../packages/richtext";
import { activityLine, AGENT_STATE, branchDraftKey, elapsed, outsideDraftKey, outsideKey, taskAgentState, taskExecutor, type AgentState } from "../lib/agents";
import { useComputerProgress } from "../packages/workspace-picker/progress";
import { RUNTIME_LABEL, TEAM_PHASE } from "../lib/task";
import { dirName } from "../lib/sessionList";
import { relTime } from "../lib/time";
import { useNow } from "../lib/useNow";
import { withdrawalKey } from "../packages/composer/withdrawal";
import { useHasDraft } from "../lib/useSessionDraft";
import type { OutsideSession, Task } from "../types";
import { StatusMark } from "./StatusMark";
import { unconfirmedTurn } from "../packages/session-sync";

/** What every agent row needs, whether it comes from a task or a note. */
export interface AgentItem {
  id: string; // task id (what the live panel opens)
  title: string;
  draftKeys?: string[];
  state: AgentState;
  executor?: string;
  activity?: string;
  /** shown under the title when the agent is not live */
  fallback?: string;
  meta?: string; // "Claude Code · mac"
  turnAt?: string;
  /** a turn is running right now (turnAt is this turn's start); false while queued or between turns */
  inTurn?: boolean;
  updatedAt?: string;
}

/** The turn is actually running (queued follow-ups still carry the previous turn's start). */
export const inTurn = (status: string) => status === "running" || status === "waiting_approval";

/** A team lead is judged by its phase: a plan or summary waiting for you is "needs", subtasks running is "working". */
function leadState(t: Task): { state: AgentState; label: string } | null {
  const ph = t.team?.role === "lead" ? t.team.phase : undefined;
  if (!ph || t.status === "failed" || inTurn(t.status)) return null;
  if (ph === "plan_ready" || ph === "summary_pending") return { state: "needs", label: TEAM_PHASE[ph].label };
  if (ph === "running" || ph === "planning" || ph === "summarizing") return { state: "working", label: TEAM_PHASE[ph].label };
  return { state: "done", label: TEAM_PHASE[ph].label };
}

export function taskItem(t: Task, agentTitles: Record<string, string> = {}, computer = t.node): AgentItem {
  const lead = leadState(t);
  return {
    id: t.id, title: t.title, state: lead?.state ?? taskAgentState(t.status, t.pending_approvals),
    activity: lead ? lead.label : t.activity, executor: taskExecutor(t),
    meta: [t.agent ? agentTitles[t.agent] ?? t.agent : "", computer].filter(Boolean).join(" · "),
    turnAt: t.turn_at, inTurn: inTurn(t.status), updatedAt: t.updated_at,
    fallback: lead?.label ?? (unconfirmedTurn(t.status, t.error) ? tr("结果待核对") : t.status === "failed" ? t.error || undefined : undefined),
  };
}

/** A session you run yourself: same row, its "where" and folder as meta. */
export function outsideItem(o: OutsideSession, computer = o.node): AgentItem {
  const live = o.state === "working" || o.state === "needs";
  return {
    id: outsideKey(o), title: o.title || dirName(o.cwd), state: o.state,
    draftKeys: [outsideDraftKey(o), branchDraftKey(o)],
    activity: o.state === "needs" ? tr("等你在{0}里确认{1}", /^[\x00-\x7f]+$/.test(o.where) ? ` ${o.where} ` : o.where, o.activity ? `：${o.activity}` : "") : o.activity,
    fallback: o.state === "stopped" ? [RUNTIME_LABEL[o.runtime], dirName(o.cwd)].join(" · ")
      : o.last_text ? richPreview(o.last_text) ?? o.last_text : undefined,
    meta: [...new Set([RUNTIME_LABEL[o.runtime] ?? o.runtime, o.where, dirName(o.cwd), computer].filter(Boolean))].join(" · "),
    turnAt: live ? o.turn_at : undefined, inTurn: live && !!o.turn_at, updatedAt: o.updated_at,
  };
}

/**
 * One agent: status mark, title, what it is doing right now, and how long
 * this turn has been running (ticking) — or when it last changed.
 */
export function AgentRow({ a, onOpen, selected, compact, dense, subtitle, project, feed }: {
  project?: string; subtitle?: string; a: AgentItem; onOpen: (id: string) => void; selected?: boolean; compact?: boolean;
  dense?: boolean;
  feed?: { source: string; pinned: boolean; reply?: string };
}) {
  const wait = useComputerProgress()(a.executor);
  const delayed = wait && a.state !== "needs";
  const state = delayed ? "queued" : a.state;
  const mark = <StatusMark state={state} label={delayed ? wait.label : undefined}/>;
  const timing = !wait && !!(a.inTurn && a.turnAt);
  const checking = useHasDraft(withdrawalKey(a.id));
  const hasDraft = useHasDraft(...(a.draftKeys ?? ["task:" + a.id]));
  const now = useNow(timing);
  const line = wait ? a.state === "needs" ? tr("等待审批 · {0}", wait.line) : wait.line : activityLine(a.state, a.activity, a.fallback);
  const time = timing ? elapsed(a.turnAt, now) : relTime(a.updatedAt);
  const title = <span className="agent-row-title">{(checking || hasDraft) && <span className="draft-tag">{checking ? tr("撤回待核对") : tr("草稿")}</span>}{a.title}</span>;
  const button = {
    className: `agent-row is-${state}${selected ? " is-selected" : ""}${compact ? " is-compact" : ""}`,
    title: a.title + (a.meta ? "\n" + a.meta : ""), onClick: () => onOpen(a.id), "aria-current": selected || undefined,
  };
  if (feed) {
    const reply = feed.reply?.trim();
    const summary = reply ? richPreview(reply) ?? reply : line === AGENT_STATE[a.state].label ? undefined : line;
    const label = delayed ? wait.label : a.state === "working" ? tr("进行中") : a.state === "done" ? tr("已完成") : AGENT_STATE[a.state].label;
    return <button {...button} className={button.className + (wait ? " activity-item with-delay" : " activity-item")}>
      <ActivityContent
        status={<span className="activity-kind" data-kind={state}>
          <span aria-hidden>{mark}</span>{label}
        </span>}
        title={<>{feed.pinned && <Pin size={13} aria-label={tr("已置顶")}/>}{title}</>}
        summary={wait ? line : summary?.slice(0, 160)} source={feed.source}
        time={<span className="agent-row-time">{time}</span>}/>
    </button>;
  }
  return (
    <button {...button}>
      <span className="agent-row-mark">{mark}</span>
      <span className="agent-row-main">
        {title}
        <span className={wait ? "agent-row-sub with-delay" : "agent-row-sub"}>{subtitle || line}</span>
        {project && <span className="agent-row-meta">{project}</span>}
        {!compact && a.meta && <span className="agent-row-meta">{a.meta}</span>}
      </span>
      <span className="agent-row-time">{dense && wait ? wait.label : time}</span>
      {!compact && <ChevronRight size={14} className="agent-row-chev" aria-hidden />}
    </button>
  );
}
