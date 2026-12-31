import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "@life-agent/language/locale";
import { ChevronRight, MessagesSquare, X } from "lucide-react";
import { canApprove, reviewRequired, type Chat, type Change, type Client, type Mode, type Summary, type Turn, type View } from "./types";
import "./reply.css";
export type { Chat, Client, Command, View, Summary } from "./types";

const modes: Record<Mode, string> = { off: "关闭", shadow: "观察学习", confirm: "逐条确认", auto: "自动回复" };
const descriptions: Record<Mode, string> = {
  off: "停止起草和发送，保留语气与记录。",
  shadow: "只对比草稿和你自己的回复，不发送。",
  confirm: "先看草稿，你可以修改、发送或放弃。",
  auto: "仅自动问候、回谢或表示收悉。其他回复交给你。",
};
const statuses: Record<string, string> = {
  queued: "正在起草…", observed: "观察草稿", pending: "等你确认", skipped: "无需回复", superseded: "已过期",
  failed: "未能起草", sending: "正在核对回执", sent: "已发送", unknown: "回执不明", dismissed: "已结束",
};
const reasons: Record<string, string> = {
  timing: "消息时间相同，无法确认先后顺序，请你决定是否发送。",
  model: "模型没有返回可用草稿，请检查本机 Codex 登录后重试。",
  risk: "涉及判断或承诺，或措辞超出自动回复范围。",
  review: "复核未通过，请你决定是否发送。",
  limit: "已达到自动回复频率上限。", late: "消息已超过 5 分钟。",
  access: "账号、权限或连接有变化。请先核对飞书连接。",
  refused: "插件拒绝了这次发送，请检查渠道状态。", checked: "已由本人核对，不再发送。",
};

function status(t: Pick<Turn, "status" | "automatic">) {
  return t.automatic && t.status === "sent" ? tr("已自动回复") : tr(statuses[t.status] || "查看详情");
}

export function ReplyLink({ row, known, open }: { row?: Summary; known?: boolean; open(): void }) {
  return <button className="reply-link" onClick={open} aria-haspopup="dialog">
    <MessagesSquare size={15}/><strong>{tr("托管回复")}</strong>
    {known && <span>{tr(modes[row?.mode ?? "off"])}</span>}
    {known && row?.status && <span className={reviewRequired(row) ? "needs" : ""}>{status(row)}</span>}
    <ChevronRight size={15}/>
  </button>;
}

// The host supplies its own transport and a refresh signal from the inbox.
export function useReplies(client: Client, version: number, enabled: boolean) {
  const [rows, setRows] = useState<Summary[]>([]);
  const [error, setError] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [tick, setTick] = useState(0);
  const refresh = useCallback(() => setTick(t => t + 1), []);
  useEffect(() => {
    if (!enabled) { setRows([]); setError(""); setLoaded(false); return; }
    let live = true;
    client.list().then(list => { if (live) { setRows(list); setError(""); setLoaded(true); } })
      .catch(e => { if (live) { setRows([]); setError(e.message || tr("读取托管会话失败")); setLoaded(false); } });
    return () => { live = false; };
  }, [client, version, enabled, tick]);
  return { rows, error, loaded, refresh };
}

export function ReplyDialog({ client, chat, rows, error, loaded, refresh, choose, close, channels, extra }: {
  extra?: React.ReactNode;
  client: Client; chat?: Chat; rows: Summary[]; error: string;
  loaded?: boolean; refresh(): void; choose(chat: Chat): void; close(): void; channels?(): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  const title = chat ? tr("托管回复") : tr("飞书消息托管");
  const row = rows.find(r => r.id === chat?.id);
  return <dialog className="reply-dialog" ref={dialog} aria-label={title}
    onCancel={e => { e.preventDefault(); close(); }}>
    <header><div><strong>{title}</strong>{chat && <div className="reply-dest">{chat.title} · {tr(chat.kind === "group" ? "群聊" : "私聊")}</div>}</div>
      <button className="reply-close" aria-label={tr("关闭托管回复")} onClick={close}><X size={18}/></button>
    </header>
    {/* Keep the scroll region mounted across list, loading and detail. Some
        Android WebViews otherwise expose only the header to screen readers. */}
    <div className="reply-scroll" role="region" aria-label={chat ? chat.title : tr("托管")} tabIndex={0}>
      {chat ? <Editor key={chat.id} chat={chat} client={client} latest={row?.revision ?? (loaded ? 0 : undefined)} refresh={refresh}/> : <>
        {error && <div role="alert">{error} <button onClick={refresh}>{tr("重试")}</button></div>}
        {rows.map(r => <button key={r.id} className="reply-entry" onClick={() => choose(r)}>
          <span><strong>{r.title}</strong><small>{tr(modes[r.mode])}{r.status ? " · " + status(r) : ""}</small></span><ChevronRight size={16}/>
        </button>)}
        {!rows.length && !error && <strong role="status">{loaded ? tr("还没有托管的聊天") : tr("正在核对…")}</strong>}
        <p>{tr("先在电脑接入 LarkAgentX 并登录飞书。打开想托管的聊天，点「托管回复」，可以先观察效果。")}</p>
        {extra}
        {channels && <button onClick={() => { close(); channels(); }}>{tr("打开渠道管理")}</button>}
      </>}
    </div>
  </dialog>;
}

function Editor({ client, chat, latest, refresh }: { client: Client; chat: Chat; latest?: number; refresh(): void }) {
  const [view, setView] = useState<View>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [uncertain, setUncertain] = useState(false);
  const [dirty, setDirty] = useState(false);
  const lock = useRef(false);
  const seq = useRef(0);
  const load = useCallback(async () => {
    const key = ++seq.current;
    setBusy(true);
    try {
      const next = await client.read(chat.id);
      if (seq.current === key) {
        setView(next); setError(""); setDirty(false); setUncertain(false);
      }
    } catch (e) {
      if (seq.current === key) setError((e as Error).message || tr("读取托管设置失败"));
    } finally { if (seq.current === key) setBusy(false); }
  }, [chat.id, client]);
  useEffect(() => { void load(); return () => { seq.current++; }; }, [load]);
  // A different device can remove this chat from the active list by stopping
  // or clearing it. Do not silently keep an old, sendable draft on screen.
  const listed = useRef(0);
  useEffect(() => { if (latest) listed.current = latest; }, [latest]);
  const stale = !!view && (latest ? latest > view.state.revision : latest === 0 && listed.current >= view.state.revision && listed.current > 0);
  useEffect(() => { if (!busy && stale && !dirty && !error) void load(); }, [busy, stale, dirty, error, load]);
  async function act(change: Change) {
    if (!view || busy || lock.current || uncertain || stale) return;
    lock.current = true;
    setBusy(true); setError("");
    try {
      await client.change(chat.id, { ...change, revision: view.state.revision, binding: view.binding });
      setUncertain(true);
      refresh();
      await load();
    } catch (e) {
      const err = e as Error & { status?: number };
      setError(err.message || tr("操作未确认，请重新核对"));
      setUncertain(!err.status || err.status >= 500 || err.status === 409);
      refresh();
    } finally { setBusy(false); lock.current = false; }
  }
  return <>
    {(error || stale && dirty || uncertain && !busy) && <div className="reply-warning" role="alert">
      {error || tr("消息或设置有变化，请先核对。刷新将替换未保存的修改。")}
      <button disabled={busy} onClick={() => void load()}>{tr("刷新核对")}</button>
    </div>}
    <small role="status">{busy ? tr("正在核对…") : ""}</small>
    {view && <ReplyEditor key={view.state.revision} view={view} chat={chat} disabled={busy || stale || uncertain}
      act={act} edit={() => setDirty(true)} reload={() => void load()}/>}
  </>;
}

function Comparison({ turn, draft = true }: { turn: Turn; draft?: boolean }) {
  return <>
    <small>{turn.replay ? tr("历史回放") : tr("收到的消息")} · {new Date(turn.at).toLocaleString()}</small>
    <div className="reply-text">{turn.incoming}</div>
    {draft && turn.draft && <><small>{tr("小刺草稿")}</small><div className="reply-text">{turn.draft}</div></>}
    {turn.actual && <><small>{tr(turn.sent_at ? "提交正文" : "你的回复")}</small><div className="reply-text actual">{turn.actual}</div></>}
  </>;
}

export function ReplyEditor({ chat, view, disabled, act, edit, reload }: {
  chat: Chat; view: View; disabled: boolean; act(change: Change): void; edit(): void; reload(): void;
}) {
  const p = view.state, t = p.current;
  const [mode, choose] = useState<Mode>(p.mode === "off" ? "shadow" : p.mode);
  const [tone, setTone] = useState(p.tone);
  const [allow, authorize] = useState(false);
  const [body, setBody] = useState(t?.draft ?? "");
  const [forget, setForget] = useState(false);
  const [settings, setSettings] = useState(p.mode === "off");
  const unresolved = t?.status === "unknown" || t?.status === "sending";
  const connected = !!view.binding && !view.changed;
  const reviewing = t?.status === "pending" && !t.replay && (p.mode === "confirm" || p.mode === "auto");
  const canSave = connected && view.available && (mode === "shadow" || view.writable) &&
    (mode !== "auto" || allow) && (mode !== p.mode || tone.trim() !== p.tone);
  return <>
    <div className="reply-line"><strong>{tr("当前")} · {tr(modes[p.mode])}</strong>
      {p.mode !== "off" && <button disabled={disabled} onClick={() => act({ action: "stop" })}>{tr("停止托管")}</button>}
    </div>
    {(!connected || !view.available || !view.writable) && <div className="reply-warning">
      {view.changed ? tr("飞书账号或会话已变化。请切回原账号，或清除旧授权和学习记录。")
        : !connected ? tr("请在渠道管理核对飞书登录和插件发送能力。仍可停止托管。")
        : !view.available ? tr("本机 Codex 不可用。请在电脑检查配置和登录。")
        : tr("当前会话只读，只能观察。")}
      <button disabled={disabled} onClick={reload}>{tr("重新检查")}</button>
    </div>}
    {t && <section className="reply-turn">
      <div className="reply-line"><strong>{status(t)}</strong>
        {t.status === "queued" && <button disabled={disabled} onClick={() => act({ action: "dismiss" })}>{tr("取消起草")}</button>}
      </div>
      {t.reason && reasons[t.reason] && <p>{tr(reasons[t.reason])}</p>}
      <Comparison turn={t} draft={!reviewing}/>
      {reviewing && <><label>{tr("回复正文")}
        <textarea rows={3} maxLength={600} value={body} disabled={disabled} onChange={e => { setBody(e.target.value); edit(); }}/>
      </label>
        <small>{tr("发到「{0}」并附上", chat.title)} {view.suffix}</small>
        <div className="reply-line">
          <button disabled={disabled} onClick={() => act({ action: "dismiss" })}>{tr("放弃草稿")}</button>
          <button className="primary" disabled={disabled || !canApprove(view, body)}
            onClick={() => act({ action: "send", message: t.id, text: body.trim() })}>{tr("确认发送")}</button>
        </div>
      </>}
      {t.status === "failed" && <div className="reply-line">
        <button disabled={disabled} onClick={() => act({ action: "dismiss" })}>{tr("放弃")}</button>
        <button disabled={disabled || !connected || !view.available} onClick={() => act({ action: "retry" })}>
          {p.mode === "auto" ? tr("重试并按授权回复") : tr("重新起草")}</button>
      </div>}
      {unresolved && <div className="reply-warning">
        {tr("先在飞书原会话核对。核对前暂停后续回复，不会自动重发。")}
        <button disabled={disabled} onClick={reload}>{tr("刷新核对")}</button>
        {(t.status === "unknown" || Date.now() - (t.sent_at ?? 0) > 60000) &&
          <button disabled={disabled} onClick={() => act({ action: "checked" })}>{tr("已核对，不重发")}</button>}
      </div>}
    </section>}
    {p.mode === "shadow" && !unresolved && t?.status !== "queued" && (t?.status !== "observed" || t.actual) && <>
      <button disabled={disabled || !connected || !view.available} onClick={() => act({ action: "rehearse" })}>{tr("试拟最近一次回复")}</button>
      <small>{tr("从近 30 天的聊天里选一组问答，先隐藏你的原回复，生成后再对比。")}</small>
    </>}
    {!unresolved && !view.changed && <>
      {p.mode !== "off" && <button aria-expanded={settings} onClick={() => setSettings(!settings)}>
        {settings ? tr("收起设置") : tr("调整方式和语气")}</button>}
      {settings && <fieldset disabled={disabled} className="reply-options">
        <legend>{tr("只对这个聊天生效")}</legend>
        {(["shadow", "confirm", "auto"] as Mode[]).map(option =>
          <label className="reply-choice" key={option}><input type="radio" name="reply-mode" checked={mode === option}
            disabled={option !== "shadow" && !view.writable}
            onChange={() => { choose(option); authorize(false); edit(); }}/>
            <span>{tr(modes[option])}<small>{tr(descriptions[option])}</small></span>
          </label>)}
        {chat.kind === "group" && <p>{tr("群聊仅处理明确 @ 你的新消息，不含 @所有人。回复发到群内，所有成员可见。")}</p>}
        <label>{tr("这个聊天的语气（可选）")}
          <textarea rows={2} value={tone} maxLength={240} placeholder={tr("如：短句，直接说结论，少用表情")}
            onChange={e => { setTone(e.target.value); authorize(false); edit(); }}/>
        </label>
        <small>{tr("填写后优先按你的要求写。留空时参考本会话近 30 天最多 8 条本人发言，并从修改中学习。")}</small>
        <p>{tr("开启后，本机 Codex 会把新消息、最多 6 条上下文、语气和样本交给模型，可能消耗额度。不会上报已读。")}</p>
        {mode !== "shadow" && <p>{tr("发出的回复会附上")} {view.suffix}</p>}
        {t && ["queued", "pending"].includes(t.status) && <p>{tr("更改设置会取消当前草稿。")}</p>}
        {mode === "auto" && <label className="reply-choice consent"><input type="checkbox" checked={allow}
          onChange={e => { authorize(e.target.checked); edit(); }}/>
          <span>{tr("允许以我的飞书账号向「{0}」自动发送通过复核的回复。每小时本会话最多 1 条，全部会话最多 10 条，直到我停止托管。", chat.title)}</span>
        </label>}
        <button className="primary" disabled={!canSave} onClick={() => {
          if (canSave) act({ action: "configure", mode, tone: tone.trim(), confirm_auto: mode === "auto" && allow });
        }}>{p.mode === mode ? tr("保存语气") : tr("开启{0}", tr(modes[mode]))}</button>
      </fieldset>}
    </>}
    {!view.changed && p.revision > 0 && <div className="reply-learned">
      <strong>{tr("学到的语气")}</strong>
      <p>{view.style || tr("同一类修改出现两次后，在这里显示偏好。")}</p>
      {p.tone && <small>{tr("优先使用你指定的语气")} · {p.tone}</small>}
    </div>}
    {!!p.recent?.length && <details>
      <summary>{tr("最近记录")} · {p.recent.length}</summary>
      {p.recent.map((turn, i) => <section key={i} className="reply-turn">
        <strong>{status(turn)}</strong><Comparison turn={turn}/>
      </section>)}
    </details>}
    {!!p.revision && !unresolved && (forget ? <div className="reply-warning">
      <p>{tr("将停止托管，清除语气、样本偏好和托管记录。聊天原文保留，之前的发言不再用作样本。")}</p>
      <div className="reply-line"><button onClick={() => setForget(false)}>{tr("取消")}</button>
        <button disabled={disabled} onClick={() => act({ action: "forget" })}>{tr("停止并清除")}</button></div>
    </div> : <button className="reply-quiet" disabled={disabled} onClick={() => setForget(true)}>{tr("清除托管和学习记录")}</button>)}
  </>;
}
