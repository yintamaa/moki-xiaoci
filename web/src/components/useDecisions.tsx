import { useCallback, useEffect, useState } from "react";
import { tr } from "@life-agent/language/locale";
import { decisionText, type api } from "../api";
import { createDecisionReads } from "../packages/session-sync";
import { useComputerName } from "../packages/workspace-picker/computer";
import type { Approval } from "../types";

export type Decision = Awaited<ReturnType<typeof api.decide>>;
type Receipt = { id: string; task: string; source: string; text: string; uncertain: boolean };

// Keep unresolved receipts visible when other computers update this list.
// Only a fresh read can make a pending action available after a lost reply.
export function useDecisions(task?: string) {
  const [reads] = useState(createDecisionReads);
  const computerName = useComputerName();
  const [receipts, setReceipts] = useState<Receipt[]>([]);
  useEffect(() => () => reads.invalidate(), [reads]);
  // A failed recheck must leave the warning and its retry button in place.
  const verified = useCallback(() => {
    setReceipts(previous => {
      const keep = previous.filter(r => !r.uncertain || reads.awaitingCheck(r.id));
      return keep.length === previous.length ? previous : keep;
    });
  }, [reads]);

  function finish(a: Approval, reply?: Decision) {
    const uncertain = !reply || reply.conflict === "pending";
    reads.submitted(a.id, !uncertain);
    // Several computers can ask for the same tool. Keep the displayed
    // source without caching command arguments, paths or a chat preview.
    const source = [a.node && computerName(a.node, a, true), a.workspace, a.tool].filter(Boolean).join(" · ");
    const text = reply ? decisionText(reply) : tr("未收到可靠的审批回执，请在原会话核对。不会自动重发。");
    setReceipts(previous => [
      ...previous.filter(r => r.id !== a.id && r.uncertain),
      { id: a.id, task: a.task_id, source, text, uncertain },
    ]);
  }

  function notices(reload: () => void, open?: (task: string) => void, onlyUncertain = false) {
    const visible = receipts.filter(r => !onlyUncertain || r.uncertain);
    if (!visible.length) return null;
    return <div className="decision-notices">{visible.map((r, index) => (
      <div key={r.id} className="notice home-note" role={r.uncertain ? "alert" : "status"}>
        <span>{(r.source || visible.length > 1) && <strong dir="auto">{visible.length > 1 && `${index + 1}. `}{r.source}</strong>}{r.text}</span>
        {open && r.task && <button type="button" className="btn btn-quiet" onClick={() => open(r.task)}>{tr("查看会话")}</button>}
        <button type="button" className="btn btn-quiet" onClick={() => {
          if (r.uncertain) { reads.recheck(r.id); reload(); }
          else setReceipts(previous => previous.filter(item => item !== r));
        }}>{r.uncertain ? tr("重新读取") : tr("知道了")}</button>
      </div>
    ))}</div>;
  }
  // A held card is not actionable, but it still needs attention. Only
  // include this topic's receipts in the assistant's live status.
  const checks = receipts.filter(r => r.uncertain && (!task || r.task === task)).length;
  return { reads, finish, notices, verified, checks };
}

export function decisionAttention(checks: number, other: number) {
  if (!checks) return "";
  return other ? tr("{0} 项审批待核对，另有 {1} 件待处理", checks, other) : tr("{0} 项审批待核对", checks);
}
