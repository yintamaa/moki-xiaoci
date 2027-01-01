import { tr } from "@life-agent/language/locale";
import { ChevronDown } from "lucide-react";
import { useEffect, useState } from "react";
import "./memory.css";
export { ProjectField, ProjectTags } from "./ProjectField";
export { projectTags, projectSources, type Repository } from "./catalog";

export type Receipt = {
  action: "inferred" | "saved" | "replaced" | "unchanged" | "forgotten" | "ambiguous" | "missing" | "paused" | "failed";
  id?: string; updated?: number; project?: string; shared?: boolean; replaced_id?: string; with_question?: boolean;
};
export type Reference = {
  id: string; updated: number; title?: string; project?: string; linked?: boolean;
  personal?: boolean; example?: { task: string; reply: number };
  reason?: "match" | "project" | "default" | "product" | "delivery" | "review";
};
export type Activity = { updated: number; task: string; at: number; count: number; reply?: number; reason?: Reference["reason"] };
type Category = { key: string; label: string };
export type Interests = {
  recent: (Category & { count: number; examples: { at: number; task: string; seq: number }[] })[];
  hidden?: Category[];
};
export type Frequency = { label: string; count: number };

function reasonLabel(reason: Reference["reason"]) {
  const reasons = { project: tr("当前项目"), match: tr("内容相关"), product: tr("产品体验"), delivery: tr("交付进展"), default: tr("常用背景"), review: tr("回顾偏好") };
  return reason && Object.prototype.hasOwnProperty.call(reasons, reason) ? reasons[reason] : "";
}

export function memoryHref(root: string, item?: { id?: string; updated?: number }) {
  if (!item?.id || !item.updated) return root;
  return root + "?" + new URLSearchParams({ item: item.id, v: String(item.updated) });
}

export function PreferenceLink({ count, href }: { count?: number; href: string }) {
  if (!count || count < 1) return null;
  return <a className="memory-personal" href={href} aria-label={tr("我的偏好，共 {0} 条", count)}>
    <span>{tr("我的偏好")}</span><b>{count}</b>
  </a>;
}

export function preferenceTitle(body: string) {
  const chars = Array.from(body.trim());
  return chars.length <= 36 ? body.trim() : chars.slice(0, 35).join("").trimEnd() + "…";
}

// The task and automatic flag are set by the Hub, never a user-editable citation.
export function preferenceOrigin(item: { task?: string; automatic?: boolean; source: string }) {
  if (!item.automatic) return tr("手动整理");
  if (item.task && item.source === "三个话题的相同偏好 · " + item.task) return tr("从 3 个话题学到");
  return tr("你明确提出");
}

export function MemoryActivity({ usage, updated, href, stamp }: {
  usage?: Activity; updated?: number; href: (id: string, seq?: number) => string; stamp: (at: number) => string;
}) {
  if (!updated || updated !== usage?.updated || usage.count < 1 || !usage.task) return null;
  const reply = usage.reply && usage.reply > 0 && Number.isSafeInteger(usage.reply) ? usage.reply : undefined;
  const reason = reasonLabel(usage.reason);
  return <div className="memory-activity">
    <span>{usage.count === 1 ? tr("7 天内附带 1 次") : tr("7 天内附带 {0} 次", usage.count)}</span>
    <a href={href(usage.task, reply)}>{reply ? tr("查看当时的答复") : tr("查看最近的对话")}</a>
    <span>{reason && reason + " · "}{stamp(usage.at)}</span>
  </div>;
}

type MemoryEvent = { payload: {
  memory?: Receipt; memory_changed?: boolean; included?: Reference[];
} };

function hideReference(item: Reference) {
  return { ...item, title: undefined, example: undefined };
}

// Only keep the original receipt when the conversation leaves the screen.
// Resolve labels and example links again on the next authorized read.
export function maskMemoryEvents<T extends MemoryEvent>(events: T[]): T[] {
  if (!events.some(e => e.payload.included?.some(ref => ref.title || ref.example) ||
    (e.payload.memory?.id && !e.payload.memory_changed))) return events;
  return events.map(e => {
    if (!e.payload.included && !e.payload.memory?.id) return e;
    return { ...e, payload: { ...e.payload, memory_changed: true, included: e.payload.included?.map(hideReference) } };
  });
}

// New events arrive incrementally. Retire stale actions and titles even
// when the original item is still mounted on the same timeline.
export function appendMemoryEvents<T extends MemoryEvent>(previous: T[], incoming: T[]): T[] {
  const retired = new Set(incoming.map(e => e.payload.memory?.replaced_id).filter(Boolean));
  const all = [...previous, ...incoming];
  if (!retired.size) return all;
  return all.map(event => {
    const { memory, included } = event.payload;
    if (!retired.has(memory?.id) && !included?.some(item => retired.has(item.id))) return event;
    if (memory?.action === "forgotten" && memory.replaced_id === memory.id) return event;
    return { ...event, payload: { ...event.payload, memory_changed: true,
      included: included?.map(item => retired.has(item.id) ? hideReference(item) : item) } };
  });
}

// Acknowledgements of a handled preference do not need a second save
// action. Preserve it for regular results, tool work and mixed/queued turns.
export function memoryReplies(events: ReadonlyArray<{
  type: string; seq: number; payload: { memory?: Receipt; queued?: boolean; mode?: string; text?: string };
}>) {
  const handled = new Set<number>();
  let preference = false;
  for (const { type, seq, payload } of events) {
    if (type === "user") {
      preference = !payload.mode && !payload.queued && !payload.memory?.with_question &&
        ["saved", "replaced", "forgotten", "inferred", "unchanged"].includes(payload.memory?.action ?? "");
    } else if (type === "result") {
      if (preference && (payload.text?.length ?? 0) <= 160) handled.add(seq);
      preference = false;
    } else if (type === "tool" || type === "error" || type === "approval") {
      preference = false;
    }
  }
  return handled;
}

export function memoryError(e: unknown) {
  const message = e instanceof Error ? e.message : "";
  switch (message) {
    case "403": return tr("当前连接无权修改记忆，原内容未变。请在有权限的工作台重试。");
    case "404": return tr("当前工作台不支持此操作，请更新后重试。");
    case "503": return tr("记忆服务暂不可用，请稍后重试。");
    default: return message || tr("记忆更新失败，请刷新后重试。");
  }
}

export function audience(item: Pick<Receipt, "project" | "shared">) {
  return item.shared ? tr("项目 {0}", item.project) : item.project ? tr("仅小刺 · #{0}", item.project) : tr("仅小刺");
}

// Only the built-in attribution is UI text. Leave custom sources intact.
export function memorySource(source: string, task: string) {
  if (source === "自动记忆 · " + task) return tr("自动记忆");
  if (source === "三个话题的相同偏好 · " + task) return tr("三个话题的相同偏好");
  if (source === "独立复核通过 · " + task) return tr("独立复核通过");
  return source;
}

export function MemoryReceipt({ receipt, changed, undo, href }: {
  receipt?: Receipt; changed?: boolean; undo: (id: string, updated: number, restore: boolean) => Promise<void>; href: string;
}) {
  const [state, set] = useState<"ready" | "working" | "done">("ready");
  const [error, fail] = useState("");
  if (!receipt || receipt.action === "unchanged") return null;
  const { action, id, updated } = receipt;
  const active = action === "inferred" || action === "saved" || action === "replaced";
  const labels = {
    inferred: tr("已从 3 个话题记住偏好"), saved: tr("已记住"), replaced: tr("已更新记忆"), forgotten: tr("已移入归档"), ambiguous: tr("匹配到多条记忆，未改动"),
    missing: tr("没找到匹配的自动记忆"), paused: tr("自动记忆已暂停"), failed: tr("未能保存记忆"),
  };
  const label = state === "done" ? (action === "forgotten" ? tr("已恢复") : tr("已撤销")) : (active || action === "forgotten") && changed ? tr("这条记忆已变更") : labels[action];
  return <div className="memory-receipt">
    <a href={active && !changed && state !== "done" ? memoryHref(href, receipt) : href}>{label}{(active || action === "forgotten") && " · " + audience(receipt)}</a>
    {(active || action === "forgotten") && id && updated && !changed && state !== "done" &&
      <button type="button" disabled={state === "working"} onClick={async () => {
        set("working"); fail("");
        try { await undo(id, updated, action === "forgotten"); set("done"); }
        catch (e) { fail(memoryError(e)); set("ready"); }
      }}>{state === "working" ? tr("撤销中…") : tr("撤销")}</button>}
    {error && <span role="alert">{error}</span>}
  </div>;
}

// Only the pending direct review can expand, and only until the first output.
// A later question, pending input or tool call must not borrow older facts.
export function waitingReview<T extends { type: string; payload: { text?: string; interests?: number; included?: Reference[]; queued?: boolean; mode?: string } }>(events: T[]): T | undefined {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.type === "state" && e.payload.text === "running" || e.type === "session" || e.type === "usage" || e.type === "thinking") continue;
    const request = events[i - 1];
    if (e.type !== "memory_context" || request?.type !== "user" || request.payload.queued || request.payload.mode) return;
    const { included, interests } = e.payload;
    if (included?.some(r => r.reason !== "review" || r.project || r.linked)) return;
    if (interests !== undefined && (!Number.isSafeInteger(interests) || interests < 0)) return;
    return included?.length || (interests ?? 0) > 0 ? e : undefined;
  }
}

export type WatchTopics = (show: (topics: Frequency[]) => void) => () => void;
type AnswerHref = (task: string, seq: number) => string;

function exampleLink(ref: Reference, href?: AnswerHref) {
  const ex = ref.example;
  if (href && ref.reason === "review" && ref.personal && !ref.project && !ref.linked && ref.title &&
    ex?.task && Number.isSafeInteger(ex.reply) && ex.reply > 0) return href(ex.task, ex.reply);
}

// This panel is a live view of the workbench, never a generated response.
// Keep only the most recent read in memory and fall back to the link.
function PendingReview({ items, count, root, watch, answerHref }: {
  items?: Reference[]; count: number; root: string; watch: WatchTopics; answerHref?: AnswerHref;
}) {
  const [topics, set] = useState<Frequency[]>([]);
  useEffect(() => count ? watch(set) : undefined, [count, watch]);
  const visible = items?.filter((item): item is Reference & { title: string } => !!item.title).slice(0, 2);
  const preferences = root + "?tab=preferences";
  return <div className="memory-wait">
    {count > 0 && <a href={preferences + "&show=interests"}>
      <span>{tr("近 7 天常提")}</span>
      {topics.slice(0, Math.min(count, 3)).map(topic =>
        <span key={topic.label}><strong>{tr(topic.label)}</strong>{tr("{0} 个会话", topic.count)}</span>)}
      {!topics.length && <span>{tr("核对近期关注的 {0} 个方向", count)}</span>}
    </a>}
    {!!items?.length && <div className="memory-wait-saved">
      <a href={preferences}>
        <span>{tr("已保存的偏好")}</span>
        {!visible?.length && <span>{tr("原版本已变更或移除")}</span>}
      </a>
      {visible?.map(item => {
        const example = exampleLink(item, answerHref);
        return <div key={item.id}>
          <a href={memoryHref(root, item)}><strong>{preferenceTitle(item.title)}</strong></a>
          {example && <a className="memory-wait-link" href={example} aria-label={tr("查看「{0}」对应的答复", item.title)}>{tr("看原答复")}</a>}
        </div>;
      })}
    </div>}
  </div>;
}

// Only the immediately preceding direct review can supply examples for
// the final visible answer. Previous turns must never label a new reply.
export function ReviewAnswers({ turns, href }: {
  turns: { type: string; payload: { is_error?: boolean; queued?: boolean; mode?: string; included?: Reference[] } }[];
  href: AnswerHref;
}) {
  const [user, review, answer] = turns.slice(-3);
  if (user?.type !== "user" || user.payload.queued || user.payload.mode || review?.type !== "memory_context" ||
    answer?.type !== "result" || answer.payload.is_error) return null;
  const links = new Map<string, string>();
  for (const ref of review.payload.included ?? []) {
    if (ref.reason !== "review" || ref.project || ref.linked) return null;
    const link = exampleLink(ref, href);
    if (link && ref.title && !links.has(link) && links.size < 2) links.set(link, ref.title);
  }
  if (!links.size) return null;
  return <div className="memory-answers">
    <span>{tr("对照当时的答复")}</span>
    {[...links].map(([link, title]) => <a key={link} href={link} aria-label={tr("查看「{0}」对应的答复", title)}>
      <span>{preferenceTitle(title)}</span><span aria-hidden="true">›</span>
    </a>)}
  </div>;
}

export function MemoryContext({ items, interests, href, watch, answerHref }: {
  items?: Reference[]; interests?: number; href?: string; watch?: WatchTopics; answerHref?: AnswerHref;
}) {
  if (watch && href) return <PendingReview items={items} count={interests ?? 0} root={href} watch={watch} answerHref={answerHref}/>;
  const recent = href && interests && Number.isSafeInteger(interests) && interests > 0 ?
    <a className="memory-recent-link" href={href + "?tab=preferences&show=interests"}>{tr("核对近期关注的 {0} 个方向", interests)}</a> : null;
  if (!items?.length) return recent;
  const review = items.every(item => item.reason === "review");
  const single = answerHref && !review && items.length === 1 && items[0].personal && !items[0].project && !items[0].linked && items[0].title;
  return <><details className="memory-context">
    <summary>{single ? tr("本次参考 · {0}", preferenceTitle(single)) :
      review ? tr("回顾了 {0} 条个人偏好", items.length) : tr("本轮附带 {0} 条记忆", items.length)}</summary>
    <ul>{items.map(item => <li key={item.id}>
      {item.project && <b>#{item.project} · </b>}
      {!item.title ? tr("原版本已变更或移除") : <>
        {href && !item.linked ? <a href={memoryHref(href, item)}>{single ? tr("查看或修改偏好") : item.title}</a> : item.title}
        {!review && !item.project && reasonLabel(item.reason) && <span> · {reasonLabel(item.reason)}</span>}
      </>}
    </li>)}</ul>
    <small>{review ? tr("回顾偏好不计入 7 天内的附带次数。") : tr("列出加入本轮输入的内容。模型可能只采用其中一部分。")}</small>
  </details>{recent}</>;
}

export function RecentInterests({ data, busy, expanded, href, stamp, change, write }: {
  data: Interests; busy: boolean; expanded: boolean; href: (task: string, seq: number) => string;
  stamp: (at: number) => string; change: (key: string, visible: boolean) => void; write: (subject: string) => void;
}) {
  const { recent, hidden = [] } = data;
  if (!recent.length && !hidden.length) return expanded ? <p className="memory-hint">{tr("近 7 天暂无反复提到的方向。")}</p> : null;
  const preview = recent.slice(0, 2).map(row => tr(row.label));
  return <details className="memory-interests" open={expanded || undefined}>
    <summary>
      <strong>{tr("近 7 天常提")}</strong>
      <span>{preview.length > 1 ? tr("{0}、{1}", preview[0], preview[1]) : preview[0] || tr("已隐藏 {0} 项", hidden.length)}{recent.length > 2 && "…"}</span>
    </summary>
    <p>{tr("普通会话里，至少 3 个会话提到才显示，不会自动存成偏好。最多看最近 500 条短消息。点日期看原话。")}</p>
    {recent.map(({ key, label, count, examples }) => <div className="memory-interest" key={key}>
      <div><strong>{tr(label)}</strong><span>{tr("{0} 个会话", count)}</span></div>
      <div className="memory-examples">
        {examples.map(e => e.task && Number.isSafeInteger(e.seq) && e.seq > 0 &&
          <a key={e.task} href={href(e.task, e.seq)} aria-label={tr("查看原话，{0}，{1}", tr(label), stamp(e.at))}>{stamp(e.at)}</a>)}
      </div>
      <div>
        <button type="button" disabled={busy} onClick={() => write(tr(label))}>{tr("写成偏好")}</button>
        <button type="button" disabled={busy} onClick={() => change(key, false)}>{tr("隐藏这类")}</button>
      </div>
    </div>)}
    {hidden.map(({ key, label }) => <div className="memory-interest" key={key}>
      <div><span>{tr(label)}</span><button type="button" disabled={busy} onClick={() => change(key, true)}>{tr("恢复显示")}</button></div>
    </div>)}
  </details>;
}

export function LearningSwitch({ enabled, busy, compact, change }: { enabled: boolean; busy: boolean; compact?: boolean; change: (on: boolean) => void }) {
  const hint = enabled ? tr("明确的偏好会直接记住。7 天内在 3 个不同话题重复的答复习惯也会生效。小刺和各个工作区分开记。") :
    tr("已暂停学习和复盘。原有记忆仍可引用，恢复后跳过暂停期间的消息。");
  return <div className="memory-mode">
    {compact && enabled ? <details><summary><strong>{tr("自动记忆")}</strong><ChevronDown size={14} aria-hidden/></summary><p>{hint}</p></details> :
      <div><strong>{tr("自动记忆")}</strong><p>{hint}</p></div>}
    <button type="button" role="switch" aria-label={tr("自动记忆")}
      aria-checked={enabled} disabled={busy} onClick={() => change(!enabled)}>
      <span aria-hidden="true"/>{enabled ? tr("已开启") : tr("已暂停")}
    </button>
  </div>;
}

export { MemoryNote } from "./MemoryNote";
