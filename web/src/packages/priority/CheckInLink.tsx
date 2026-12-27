import { tr } from "@life-agent/language/locale";
import { useEffect, useMemo, useState } from "react";
import { checkInHref, currentItem, type CheckIn } from "./checkIn";
import type { Brief, Handoff, Item } from "./index";
import "./priority.css";

function action(next: CheckIn["next"]) {
  switch (next) {
    case "approval": return tr("查看待审批操作");
    case "plan": return tr("查看待确认计划");
    case "decision": return tr("查看等我决定的事");
    case "decide_item": return tr("需要你决定");
    case "workflow": return tr("运行记录");
    case "running": return tr("运行概览");
    case "late": return tr("已逾期");
    case "today": return tr("今天截止");
    case "urgent": return tr("优先处理");
    case "undated": return tr("待办");
    case "reply": return tr("查看小刺答复");
    case "check": return tr("核对委托进度");
    case "unavailable": return tr("去今天重新核对");
    default: return tr("查看今天");
  }
}

// Only the latest check-in can expand an item. Resolve its title in the
// client from the current workspace; it isn't a part of the model input.
export function CheckInLink({ snapshot, latest, load, receipt }: {
  snapshot: CheckIn; latest: boolean; load: () => Promise<Brief>; receipt: (h: Handoff) => string;
}) {
  const [result, setResult] = useState<{ snapshot: CheckIn; item?: Item; failed?: boolean }>();
  const [retry, setRetry] = useState(0);
  const { next, first } = snapshot;
  const target = useMemo(() => ({ next, first }), [next, first?.id, first?.personal, first?.revision]);
  const expand = !!(latest && target.first);
  useEffect(() => {
    if (!expand) return;
    let current = true, sequence = 0;
    const refresh = async () => {
      const token = ++sequence;
      try {
        const { items, today, now } = await load();
        const row = currentItem(target, items, today, now);
        if (current && token === sequence) setResult({ snapshot: target, item: row });
      } catch {
        if (current && token === sequence) setResult({ snapshot: target, failed: true });
      }
    };
    void refresh();
    const resume = () => { if (!document.hidden) void refresh(); };
    document.addEventListener("visibilitychange", resume);
    return () => { current = false; document.removeEventListener("visibilitychange", resume); };
  }, [target, expand, retry, load]);
  if (expand && result?.snapshot !== target)
    return <span className="check-in" role="status">{tr("正在核对今日重点…")}</span>;
  if (expand && result?.failed) return <div className="check-in" role="alert">
    {tr("暂时无法核对原事项")}
    <button type="button" onClick={() => { setResult(undefined); setRetry(n => n + 1); }}>{tr("重试")}</button>
  </div>;
  const item = expand ? result?.item : undefined;
  const label = !latest ? tr("查看今天") : expand && !item ? tr("事项已变化，查看今天") : action(snapshot.next);
  return <a className="check-in" href={latest ? checkInHref(snapshot, item, receipt) : "#/today"}>
    <span>{label}</span>{item && <strong>{item.title}</strong>}<span aria-hidden="true">›</span>
  </a>;
}
