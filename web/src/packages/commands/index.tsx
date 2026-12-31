import { useCallback, useEffect, useRef, useState } from "react";
import { ChevronRight, X } from "lucide-react";
import { tr } from "@life-agent/language/locale";
import { commandSuffix, directReady, initial, prepare, validClosing, validPrefix, type Chat, type Client, type Placement, type Summary, type Update, type View } from "./types";
import "./commands.css";
export type { Chat, Client, Summary, Update, View } from "./types";
export { commandSuffix } from "./types";

export function useCommandChats(client: Client, enabled: boolean, version: number) {
  const [rows, setRows] = useState<Summary[]>([]);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const generation = useRef(0);
  const refresh = useCallback(() => setTick(n => n + 1), []);
  const saved = useCallback((chat: Chat, view: View) => {
    generation.current++;
    setRows(current => {
      const others = current.filter(item => item.id !== chat.id);
      if (!view.direct && !view.agent) return others;
      return [{ id: chat.id, title: chat.title, kind: chat.kind, direct: view.direct, prefix: view.prefix, revision: view.revision }, ...others];
    });
  }, []);
  useEffect(() => {
    if (!enabled) { setRows([]); setError(""); return; }
    const request = ++generation.current;
    client.list().then(list => { if (request === generation.current) { setRows(list); setError(""); } })
      .catch(e => { if (request === generation.current) { setRows([]); setError(e.message || tr("无法读取本人指令")); } });
    return () => { generation.current++; };
  }, [client, enabled, version, tick]);
  return { rows, error, refresh, saved };
}

export function placementText(placement?: string, topic?: boolean) {
  if (topic) return tr("在原话题内回复");
  if (placement === "chat") return tr("在主聊天引用我的指令");
  if (placement === "quoted") return tr("在被引用的消息下回复");
  return tr("在我的指令下回复");
}

export function CommandList({ rows, error, refresh, choose }: ReturnType<typeof useCommandChats> & { choose(c: Chat): void }) {
  return <section className="command-list">
    <strong>{tr("AI 快捷指令")}</strong>
    {error ? <div role="alert">{error} <button onClick={refresh}>{tr("重试")}</button></div> :
      rows.map(c => <button key={c.id} className="reply-entry" onClick={() => choose(c)}>
        <span>{c.title}<small>{c.prefix || "/ai · /agent"} · {c.direct ? tr("直接回答") : tr("逐条确认")}</small></span>
        <ChevronRight size={16} />
      </button>)}
    <p>{tr("打开飞书聊天，点顶部「快捷指令」。设置后，在飞书发 /ai 或引用一条消息提问。")}</p>
  </section>;
}

export function CommandLink({ row, open }: { row?: Summary; open(): void }) {
  return <button className="command-link" onClick={open} aria-haspopup="dialog">
    <code>{row?.prefix || "/ai"}</code><span>{tr("快捷指令")}</span>
    {row && <small>{row.direct ? tr("直接回答") : tr("逐条确认")}</small>}
  </button>;
}

export function CommandDialog({ chat, client, labels, history, close, saved }: {
  chat: Chat; client: Client; labels: Record<string,string>; history: string; close(): void; saved(chat: Chat, view: View): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const region = useRef<HTMLDivElement>(null);
  const [cfg, setCfg] = useState<View>();
  const [edit, setEdit] = useState<Update>();
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, retry] = useState(0);
  const apply = (v: View) => { setCfg(v); setEdit(initial(v)); };
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  useEffect(() => {
    let live = true;
    setError(""); setNotice(""); setCfg(undefined); setEdit(undefined);
    client.read(chat.id).then(v => { if (live) apply(v); })
      .catch(e => { if (live) setError(e.message || tr("无法读取本人指令")); });
    return () => { live = false; };
  }, [chat.id, client, attempt]);

  const enabled = !!(cfg?.agent || cfg?.direct);
  const save = async (stop = false) => {
    if (busy || !edit || !cfg) return;
    const update = prepare(cfg, edit, stop);
    if (!update) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const current = await client.save(chat.id, update);
      apply(current);
      saved(chat, current);
      setNotice(stop ? tr("已关闭快捷指令。") : tr("已保存。从下一条新指令生效。"));
    } catch (e) {
      setError((e as Error).message || tr("无法保存本人指令"));
      setEdit({ ...edit, consent: false });
    } finally { setBusy(false); if (region.current) region.current.scrollTop = 0; }
  };
  const update = (changes: Partial<Update>) => {
    if (!edit) return;
    setEdit({ ...edit, consent: false, ...changes }); setNotice("");
  };
  const example = edit?.prefix.trim() || "/ai";
  const retryButton = <button type="button" disabled={busy} onClick={() => retry(n => n + 1)}>{tr("重新检查")}</button>;
  return <dialog ref={dialog} className="command-dialog" aria-label={tr("AI 快捷指令")}
    onCancel={e => { e.preventDefault(); if (!busy) close(); }}>
    <header><div><strong>{tr("AI 快捷指令")}</strong>
      <small>{chat.title} · {tr(chat.kind === "group" ? "群聊" : "私聊")}</small></div>
      <button type="button" disabled={busy} aria-label={tr("关闭快捷指令设置")} onClick={close}><X size={18}/></button>
    </header>
    <div ref={region} className="command-body" role="region" aria-label={chat.title} tabIndex={0}>
      {error && <div role="alert">{error} {retryButton}</div>}
      {notice && <div role="status">{notice}</div>}
      {!cfg && !error && <span role="status">{tr("正在核对…")}</span>}
      {cfg && edit && <>
        <div className="command-line">
          <strong>{enabled ? (cfg.direct ? tr("当前 · 直接回答") : tr("当前 · 逐条确认")) : tr("当前 · 关闭")}</strong>
          {enabled && <button type="button" disabled={busy} onClick={() => save(true)}>{tr("关闭快捷指令")}</button>}
          <a href={history} onClick={close}>{tr("查看本会话运行记录")}</a>
        </div>
        {cfg.changed ? <div role="alert">{tr("飞书账号已变更。请先关闭快捷指令，再用当前账号重新设置。")}</div>
          : !cfg.live ? <div className="command-info">{tr("请核对飞书登录和插件版本。未连接时可关闭，旧插件仅支持前缀提问和逐条确认。")} {retryButton}</div>
          : !cfg.writable || !cfg.available ? <div className="command-info">{tr("直接回答需要本机 Codex 和此聊天的发送权限。")} {retryButton}</div> : null}
        <p>{tr("只处理你本人新发的指令。提问和回复对当前聊天成员可见，普通来信的托管设置保持不变。")}</p>
        <fieldset disabled={busy || cfg.changed}>
          <label>{tr("指令前缀")}<input type="text" autoCapitalize="off" autoComplete="off" spellCheck={false}
            value={edit.prefix} placeholder="/ai · /agent" aria-invalid={!validPrefix(edit.prefix)}
            onChange={e => update({ prefix: e.target.value })}/></label>
          {!validPrefix(edit.prefix) ? <small role="alert">{tr("前缀须以单个 / 开头，共 2 至 32 字，不含空格或冒号，不能用 /stop 或 /new")}</small> :
            <small>{tr("留空同时支持 /ai 和 /agent。填写后只用新前缀。")}</small>}
          <label className="command-check"><input type="checkbox" checked={edit.mention} disabled={!cfg.live}
            onChange={e => update({ mention: e.target.checked })}/><span>{tr("在飞书 @自己 也能提问")}<small>{tr("从提及列表选本人。手打名字和他人提及都不会触发。")}</small></span></label>
          <label>{tr("处理方式")}<select value={edit.direct ? "direct" : "review"} onChange={e => update({ direct: e.target.value === "direct" })}>
            <option value="review">{tr("逐条确认")}</option>
            <option value="direct" disabled={!directReady(cfg)}>{tr("直接回答")}</option>
          </select></label>
          {edit.direct ? <small>{tr("本机 Codex 只做问答、总结和改写，不调用工具。需你判断的回答会留在运行记录。")}</small> :
            <>{!!cfg.agents.length ? <label>{tr("处理指令的 Agent")}
              <select value={edit.agent} onChange={e => update({ agent: e.target.value })}>
                {cfg.agents.map(a => <option key={a} value={a}>{a} · {labels[cfg.runtimes[a]] || cfg.runtimes[a]}</option>)}
              </select></label> : <small>{tr("尚未配置可用的 Agent。")}</small>}
              <small>{tr("到运行记录确认 Agent 执行，再核对草稿并决定是否发送。")}</small></>}
          {cfg.live && <>
            <label>{tr("回复位置")}<select value={edit.placement} onChange={e => update({ placement: e.target.value as Placement })}>
              {(["request","quoted","chat"] as const).map(p => <option key={p} value={p}>{placementText(p)}</option>)}
            </select></label>
            <small>{tr("话题内始终在原话题回复。没有引用时回复到指令下。")}</small>
            <label>{tr("回复末尾")}<input type="text" value={edit.closing || ""} placeholder={tr("仅供参考")}
              aria-invalid={!validClosing(edit.closing)} onChange={e => update({ closing: e.target.value })}/></label>
            {validClosing(edit.closing)
              ? <small>{tr("沿用此聊天的语气和本人发言习惯，发送时附加「{0}」。", commandSuffix(edit.closing))}</small>
              : <small role="alert">{tr("回复末尾请填写 4 至 100 字的单行文字，不含提及、链接或重复的 AI 标识")}</small>}
          </>}
          <div className="command-example">
            <strong>{tr("在飞书试试")}</strong>
            <code>{example} {tr("用一句话总结")}</code>
            {cfg.live && <small>{tr("可以先引用原消息。话题内发 {0} /new 重新开始，引用指令发 /stop 停止。", example)}</small>}
          </div>
          {enabled && <small>{tr("更改或关闭设置将停止尚未发出的旧指令。已经交给飞书的回复无法撤回。")}</small>}
          {edit.direct && <label className="command-check command-consent">
            <input type="checkbox" checked={edit.consent} onChange={e => update({ consent: e.target.checked })}/>
            <span>{tr("允许以我的飞书账号向「{0}」直接发送通过复核的指令回答，直到我关闭。", chat.title)}</span>
          </label>}
        </fieldset>
      </>}
    </div>
    {cfg && edit && <footer><button type="button" disabled={busy} onClick={close}>{tr("完成")}</button>
      <button type="button" className="command-save" disabled={busy || !prepare(cfg, edit)} onClick={() => save()}>
        {busy ? tr("保存中…") : enabled ? tr("保存设置") : tr("开启快捷指令")}</button>
    </footer>}
  </dialog>;
}
