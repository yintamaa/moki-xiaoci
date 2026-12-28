import { createContext, useContext, useRef, useState, useSyncExternalStore } from "react";
import { ArrowRight, Check, ChevronDown, ExternalLink, Laptop, Monitor, Plus, X } from "lucide-react";
import { tr } from "@life-agent/language/locale";
import { shortcuts, webOrigin, workspaceNote, workspaceNoteKey, type Shortcut } from "./links";
import { localComputer, localDesk, type DesktopWorkspace } from "./desktop";
import "./switch.css";

type Current = {
  name: string; native?: string; scope?: string; desktop?: DesktopWorkspace; shared?: boolean;
  receivesElsewhere?: boolean; sharedWorkspaceName?: string;
};
export const Workspace = createContext<Current | undefined>(undefined);

// A phone can still run tasks on a secondary workbench. Choosing an
// executor there does not move the new conversation to the shared one.
export function phoneSessionLocation(current?: Current) {
  if (!current?.native || !current.receivesElsewhere) return;
  const other = current.sharedWorkspaceName;
  return {
    name: current.name, href: current.native,
    hint: other && other !== current.name
      ? tr("新会话将保存在「{0}」。共同会话在「{1}」。", current.name, other)
      : tr("新会话将保存在「{0}」。共同会话在另一个工作台。", current.name),
  };
}

// A secondary computer can still have projects of its own. Its projects
// do not tell a phone where the shared sessions are saved.
export function homeConnection(current?: Current, nodes: readonly {
  online: boolean; this_computer?: boolean; workspace_host?: boolean; local?: boolean;
}[] = [], pair?: string) {
  if (current?.native) return current.receivesElsewhere ? workspaceRecovery(current) : undefined;
  if (!current?.desktop || current.shared) return;
  if (current.desktop.state !== "local") return workspaceRecovery(current);
  const host = (node: typeof nodes[number]) => node.this_computer || node.workspace_host || node.local;
  const other = nodes.some(n => n.online && !host(n)) && (nodes.some(host) || nodes.filter(n => n.online).length > 1);
  if (current.desktop.hostsDesktops || other) return pair
    ? { href:pair, label:tr("连接新设备"), hint:tr("连接手机或另一台电脑") }
    : undefined;
  return { href:localComputer, label:tr("加入工作台"), hint:tr("在其他电脑用过小刺？连接保存会话的电脑，就能继续工作。") };
}

// When a computer joins a different workspace, an already open tab stays
// on its original data. Offer the other workspace without moving its draft.
export function workspaceRecovery(current?: Current, pair?: string) {
  if (current?.native) {
    const other = current.sharedWorkspaceName;
    return {
      href: current.native, label: tr("切换工作台"),
      hint: !current.receivesElsewhere ? tr("如果电脑已加入其他工作台，请切到保存会话的工作台。")
        : other && other !== current.name
        ? tr("手机当前连接的是「{0}」。这台电脑在给「{1}」接任务。请切到「{1}」查看共同会话。", current.name, other)
        : tr("手机当前连接的是「{0}」。这台电脑在给另一个工作台接任务。请切到保存会话的工作台。", current.name),
    };
  }
  const remote = current?.desktop;
  if (current?.shared) return {
    href: localComputer, label: tr("本机连接设置"),
    hint: tr("请确认本机是否为「{0}」接任务。", current.name),
  };
  if (remote?.href) return {
    href: remote.href, label: tr("打开「{0}」", remote.name),
    hint: tr("本机为「{0}」接任务。打开它的工作台，查看会话、选择电脑和项目。", remote.name),
  };
  if (pair) return {
    href: pair, label: tr("连接电脑"),
    hint: tr("当前工作台还没连接电脑。请连接一台电脑，再选择它的项目。"),
  };
}
declare global { interface Window { LifeAgentWorkspaceNote?: string } }
const noteEvent = "lifeagent:workspace-note";
function subscribe(onChange: () => void) {
  window.addEventListener("storage", onChange);
  window.addEventListener(noteEvent, onChange);
  return () => {
    window.removeEventListener("storage", onChange);
    window.removeEventListener(noteEvent, onChange);
  };
}

export function WorkspaceSwitch({ place }: { place: "rail" | "today" | "more" }) {
  const current = useContext(Workspace);
  const noteKey = workspaceNoteKey(current?.scope);
  const note = useSyncExternalStore(subscribe, () => {
    if (current?.native) return workspaceNote(window.LifeAgentWorkspaceNote);
    try { return noteKey ? workspaceNote(localStorage.getItem(noteKey)) : ""; }
    catch { return ""; }
  }, () => "");
  if (!current || (place === "more" && !current.native)) return null;
  const name = note || current.name;
  const label = tr("切换工作台，当前为{0}", name);
  const content = <><bdi>{name}</bdi><ChevronDown size={14} aria-hidden/></>;
  const props = { className: "ws-switch ws-" + place, "aria-label": label, title: label };
  if (current.native) return <a {...props} href={current.native}>{content}</a>;
  return <BrowserSwitch current={current} note={note} noteKey={noteKey} trigger={open =>
    <button type="button" {...props} aria-haspopup="dialog" onClick={open}>{content}</button>}/>;
}

const key = "moki.workspace.links.v1";
function BrowserSwitch({ current, note, noteKey, trigger }: {
  current: Current; note: string; noteKey?: string; trigger: (open: () => void) => React.ReactNode;
}) {
  const { name, shared, desktop } = current;
  const ref = useRef<HTMLDialogElement>(null);
  const [rows, setRows] = useState<Shortcut[]>([]);
  const [mode, setMode] = useState<"list" | "add" | "edit" | "note">("list");
  const [error, setError] = useState("");
  const [advanced, setAdvanced] = useState(false);
  const origin = location.origin;
  const unavailable = tr("浏览器无法保存工作台网址，请检查网站存储权限。");
  function open() {
    setMode("list");
    setAdvanced(false);
    setError("");
    if (desktop) window.dispatchEvent(new Event("lifeagent:desktop-check"));
    try { setRows(shortcuts(localStorage.getItem(key) ?? "[]", origin)); }
    catch { setRows([]); setError(unavailable); }
    ref.current?.showModal();
  }
  function save(next: Shortcut[]) {
    try { localStorage.setItem(key, JSON.stringify(next)); }
    catch { setError(unavailable); return; }
    setRows(next);
    setMode("list");
    setError("");
  }
  return <>
    {trigger(open)}
    <dialog className="ws-dialog" ref={ref} aria-label={tr("切换工作台")}
      onClick={event => { if (event.target === event.currentTarget) ref.current?.close(); }}>
      <div>
        <header><strong>{mode === "note" ? tr("本机备注") : mode === "add" ? tr("添加工作台") : tr("切换工作台")}</strong>
          {(mode === "edit" || mode === "list" && (!desktop || advanced)) && !!rows.length && <button type="button" onClick={() => setMode(mode === "edit" ? "list" : "edit")}>
            {mode === "edit" ? tr("完成") : tr("管理")}</button>}
          <button type="button" aria-label={tr("关闭")} onClick={() => ref.current?.close()}><X size={18}/></button>
        </header>
        {mode === "note" && noteKey ? <form key="note" onInput={() => setError("")} onSubmit={event => {
          event.preventDefault();
          const raw = String(new FormData(event.currentTarget).get("note") ?? "").trim();
          const next = workspaceNote(raw);
          if (raw && !next) return setError(tr("请使用 48 个字以内的单行备注。"));
          try {
            if (next) localStorage.setItem(noteKey, next);
            else localStorage.removeItem(noteKey);
          } catch { return setError(tr("未保存备注。请允许浏览器存储后重试。")); }
          window.dispatchEvent(new Event(noteEvent));
          setError("");
          setMode("list");
        }}>
          <label>{tr("工作台名称")}<input name="note" autoComplete="off" autoFocus placeholder={name} defaultValue={note}/></label>
          <p>{tr("仅在此浏览器显示。留空可恢复为「{0}」。", name)}</p>
          <footer><button type="button" onClick={() => { setError(""); setMode("list"); }}>{tr("取消")}</button>
            <button type="submit">{tr("保存")}</button></footer>
        </form> : mode === "add" ? <form key="add" onInput={() => setError("")} onSubmit={event => {
          event.preventDefault();
          const data = new FormData(event.currentTarget);
          const url = webOrigin(String(data.get("url")));
          if (!url) return setError(tr("请填写工作台的 HTTPS 网址或本机网址，不能使用配对邀请。"));
          if (url === origin || rows.some(row => row.origin === url)) return setError(tr("此工作台已在列表中。"));
          const raw = String(data.get("name") ?? "").trim();
          if (raw && !workspaceNote(raw)) return setError(tr("请使用 48 个字以内的单行备注。"));
          save([...rows, { origin: url, name: raw || new URL(url).host }]);
        }}>
          <label>{tr("工作台网址")}<input autoFocus required autoComplete="off" name="url" inputMode="url"
            placeholder="https://…" maxLength={2048}/></label>
          <label>{tr("名称（可选）")}<input name="name"/></label>
          <p>{tr("只在此浏览器保存网址和名称。新标签页使用目标工作台自己的登录。")}</p>
          <footer><button type="button" onClick={() => { setError(""); setMode("list"); }}>{tr("取消")}</button>
            <button type="submit">{tr("添加")}</button></footer>
        </form> : <>
          <div className="ws-row" aria-current="true">
            <Check size={16} aria-label={tr("当前")}/><span><bdi>{note || name}</bdi>
              <small>{shared ? tr("共享工作台 · 会话保存在「{0}」", name) : desktop ? tr("本机工作台") : origin}</small>
            </span>
            {noteKey ? <button type="button" onClick={() => { setError(""); setMode("note"); }}>{tr("本机备注")}</button> : tr("当前")}
          </div>
          {desktop && mode !== "edit" && <>
            {!shared && desktop.href && <a className="ws-row" href={desktop.href}>
              <Monitor size={16} aria-hidden/><span><bdi>{desktop.name}</bdi>
                <small>{desktop.tasksOnly ? tr("本机只接任务，点此查看会话") : tr("进入共享工作台")}</small>
              </span><ArrowRight size={16} aria-hidden/>
            </a>}
            {desktop.state === "local" && <a className="ws-row" href={localComputer}>
              <Laptop size={16} aria-hidden/><span>{tr("加入工作台")}<small>{tr("连接保存会话的电脑，在本机接着做。")}</small></span><ArrowRight size={16} aria-hidden/>
            </a>}
            {desktop.state !== "local" && <a className="ws-row" href={localComputer}>
              <Laptop size={16} aria-hidden/><span>{tr("本机连接设置")}</span><ArrowRight size={16} aria-hidden/>
            </a>}
            <button type="button" className="ws-add" aria-expanded={advanced} onClick={() => setAdvanced(!advanced)}>
              <ChevronDown size={16} aria-hidden/>{tr("高级 · 其他工作台")}
            </button>
          </>}
          {(!desktop || advanced) && <>
          {shared && mode !== "edit" && <a className="ws-row" href={localDesk}>
            <Laptop size={16} aria-hidden/><span>{tr("查看本机历史")}<small>{tr("本机仍为「{0}」接任务。要恢复本机执行，请在「本机连接设置」点「切回本机」。", name)}</small></span>
            <ArrowRight size={16} aria-hidden/>
          </a>}
          {rows.map(row => {
            const title = <span><bdi>{row.name}</bdi><small>{row.origin}</small></span>;
            return mode === "edit" ? <div key={row.origin} className="ws-row">{title}
              <button type="button" aria-label={tr("移除 {0}", row.name)} onClick={() => save(rows.filter(v => v !== row))}>{tr("移除")}</button>
            </div> : <a key={row.origin} className="ws-row" href={row.origin} target="_blank" rel="noopener noreferrer"
              onClick={() => ref.current?.close()}>{title}<ExternalLink size={15} aria-label={tr("在新标签页打开")}/></a>;
          })}
          {mode === "list" && <button className="ws-add" type="button" onClick={() => { setError(""); setMode("add"); }}>
            <Plus size={16}/>{tr("添加工作台")}</button>}
          </>}
        </>}
        {error && <p role="alert">{error}</p>}
      </div>
    </dialog>
  </>;
}
