import { tr } from "@life-agent/language/locale";
import { useEffect, useRef, useState } from "react";
import { ArrowLeft, ChevronRight, Folder, FolderOpen, FolderPlus, HardDrive, Monitor, RefreshCw, X } from "lucide-react";
import { compactPath, diskPath, projectName, thisComputer, type Computer, type FolderPage, type Project } from "./choices";
import type { DialogComponent, FolderActions } from "./index";
import { computerNames } from "./computer";

export function projectHint(node: Computer) {
  if (node.workspace_restart) return "";
  if (node.workspace_access === "restart" || node.project_access === "update")
    return tr("请在执行电脑上更新小刺，等任务结束后完整重启小刺，再刷新列表。");
  if (node.project_access === "pair") return tr("请先将执行电脑与这个工作台配对");
  if (node.project_access === "disabled") return tr("这台电脑未开放项目目录");
  if (node.project_access === "restricted") return tr("要添加项目，请使用已有管理权限的设备。");
  if (!node.workspace_access && !node.project_access) return tr("要添加项目，请在电脑工作台的「新建会话 → 工作区」中添加，再回来刷新。");
  return "";
}

export function ComputerSelect({ nodes, value, onChange, all, disabled }: {
  nodes: readonly Computer[]; value: string; onChange: (name: string) => void; all?: boolean; disabled?: boolean;
}) {
  const online = nodes.filter(n => n.online);
  const name = computerNames(nodes);
  const here = thisComputer(online);
  const remote = online.filter(n => !n.this_computer);
  if (here && remote.length && online.some(n => n.name === value)) {
    const away = value !== here.name;
    const target = remote.find(n => n.name === value) ?? remote[0];
    return <>
      <div role="group" aria-label={tr("执行电脑")} className="workspace-computers workspace-locations">
        <button type="button" disabled={disabled} aria-pressed={!away} aria-label={tr("执行电脑 · {0}", name(here.name))}
          onClick={() => onChange(here.name)}>{tr("本机")}</button>
        <button type="button" disabled={disabled} aria-pressed={away}
          aria-label={remote.length === 1 ? tr("执行电脑 · {0}", name(target.name)) : tr("远程")}
          onClick={() => onChange(target.name)}>{tr("远程")}</button>
      </div>
      {away && remote.length > 1
        ? <ComputerSelect nodes={remote} value={value} onChange={onChange} disabled={disabled}/>
        : <p className="workspace-machine"><Monitor size={16} aria-hidden/>{name(away ? target.name : here.name)}</p>}
    </>;
  }
  if (online.length <= 3 && online.reduce((len, n) => len + name(n.name).length, 0) <= 24 && (!value || online.some(n => n.name === value))) {
    return <div role="group" aria-label={tr("执行电脑")} className="workspace-computers">
      <Monitor size={16} aria-hidden/>
      {all && <button type="button" disabled={disabled} aria-pressed={!value} onClick={() => onChange("")}>{tr("全部电脑")}</button>}
      {online.map(n => <button type="button" key={n.name} disabled={disabled} aria-pressed={n.name === value}
        aria-label={tr("执行电脑 · {0}", name(n.name))} onClick={() => onChange(n.name)}>{name(n.name)}</button>)}
    </div>;
  }
  return <label className="workspace-computer">
    <Monitor size={16} aria-hidden/>{tr("执行电脑")}
    <select aria-label={tr("执行电脑 · {0}", value ? name(value) : (all ? tr("全部电脑") : tr("选择电脑")))} disabled={disabled} value={value} onChange={event => onChange(event.target.value)}>
      {(all || !value) && <option value="" disabled={!all}>{all ? tr("全部电脑") : tr("选择电脑")}</option>}
      {value && !nodes.some(n => n.name === value) && <option disabled value={value}>{tr("已离线 · {0}", value)}</option>}
      {nodes.map(n => <option key={n.name} disabled={!n.online} value={n.name}>
        {n.online ? name(n.name) : n.paired && n.this_computer ? tr("暂时不能接任务 · {0}", name(n.name))
          : n.paired ? tr("已配对，未连接 · {0}", name(n.name)) : tr("已离线 · {0}", name(n.name))}
      </option>)}
    </select>
  </label>;
}

function Location({ path }: {path: string}) {
  return <details className="workspace-location">
    <summary>{tr("查看完整路径")}</summary>
    <small dir="auto">{path}</small>
  </details>;
}

function message(reason: unknown) {
  return reason instanceof Error && !(reason instanceof TypeError) ? tr(reason.message) : tr("操作未确认，请刷新列表后重试。");
}

export function FolderBrowser({ Dialog, nodes, computer, value, onChange, actions, onClose, onNative, onAdded, disk, onDisk }: {
  disk: boolean; onDisk: (disk: boolean) => void;
  Dialog: DialogComponent; nodes: readonly Computer[]; computer?: Computer; value: string; onChange: (name: string) => void;
  actions: FolderActions; onClose: () => void; onNative: () => void; onAdded: (project: Project) => void;
}) {
  const [address, setAddress] = useState("");
  const home = useRef("");
  const [page, setPage] = useState<FolderPage>();
  const [retry, setRetry] = useState<{path: string; after: string}>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [worktree, isolate] = useState(false);
  const read = useRef<AbortController>();
  const lock = useRef(false);
  const previousName = useRef("");
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const ready = computer?.project_access === "ready";
  const projects = computer?.info?.workspaces ?? [];
  const parent = page?.path ? page : page?.folders.find(folder => folder.container);
  const existing = page && projects.find(project => project.path === page.path && project.worktree === worktree);
  const mayBind = page?.path && !page.container && !page.browse_only;
  const editing = disk && address !== (page?.path ?? "");
  // If a child folder could not be opened, the last visible page can
  // still be its parent. Never register that directory as a fallback.
  const readingOrFailed = loading || !!retry || editing;

  function suggested(folder: FolderPage, copy = false) {
    return projectName({ name: folder.name, path: folder.path, worktree: copy }, projects);
  }
  async function browse(path: string, after = "") {
    read.current?.abort();
    const request = read.current = new AbortController();
    setError("");
    setRetry(undefined);
    setLoading(true);
    try {
      const result = await actions.browse(value, path, after, request.signal, !!computer?.this_computer, disk);
      if (request.signal.aborted) return;
      if (!!result.disk !== disk) throw Error(tr("请更新所选电脑上的小刺，再从磁盘打开。"));
      if (result.path !== path) throw Error(tr("项目位置已变化，请刷新后重新选择"));
      if (disk && !path) home.current = result.folders.find(folder => folder.home)?.path ?? "";
      setAddress(result.path);
      if (after && page?.path === path) {
        setPage({ ...result, folders: [...page.folders, ...result.folders] });
      } else {
        setPage(result);
        setName(suggested(result));
        isolate(false);
        if (list.current) list.current.scrollTop = 0;
      }
    } catch (e) {
      if (!request.signal.aborted) {
        setRetry({path, after});
        setError(message(e));
      }
    } finally {
      if (!request.signal.aborted) setLoading(false);
    }
  }
  useEffect(() => {
    if (ready) void browse("");
    else { setPage(undefined); setCreating(false); setError(""); setRetry(undefined); setLoading(false); }
    return () => read.current?.abort();
  }, [ready, value]);

  function refresh() {
    void browse(retry?.path ?? page?.path ?? "", retry?.after);
  }

  function go() {
    if (loading || saving) return;
    void browse(diskPath(address, home.current));
  }

  function newProject(start: boolean) {
    setCreating(start);
    setError("");
    if (start) previousName.current = name;
    setName(start ? "" : previousName.current);
    if (start) requestAnimationFrame(() => field.current?.focus());
  }
  async function submit() {
    if (!parent || !ready || readingOrFailed || lock.current || !name.trim() || (!creating && !mayBind)) return;
    lock.current = true;
    setSaving(true);
    setError("");
    try {
      const { project } = await actions.register(value, {
        action: creating ? "create" : "bind", path: parent.path, name, worktree: !creating && worktree, disk: disk || undefined,
      });
      onAdded(project);
    } catch (e) {
      setError(message(e));
    } finally {
      lock.current = false;
      setSaving(false);
    }
  }

  const title = creating ? tr("新建项目") : tr("添加工作区");
  return <Dialog className="workspace-add workspace-browser" title={title} busy={saving}
    onDismiss={() => creating ? newProject(false) : onClose()}>
    <header><h3>{title}</h3>
      <button type="button" className="btn btn-quiet" aria-label={tr("关闭")} disabled={saving} onClick={onClose}><X size={18}/></button>
    </header>
    {nodes.length > 1 || !computer ?
      <ComputerSelect nodes={nodes} value={value} onChange={onChange} disabled={saving}/> :
      <p className="workspace-machine"><Monitor size={16} aria-hidden/>{tr("执行电脑 · {0}", computerNames(nodes)(value))}</p>}
    {!computer && <p>{!value ? tr("先选择项目要放在哪台电脑上。")
      : nodes.some(n => n.name === value && n.paired && n.this_computer) ? tr("本机暂时不能接任务。请稍后重试，或另选电脑。")
      : nodes.some(n => n.name === value && n.paired) ? tr("请在所选电脑上打开小刺，或另选电脑。")
      : tr("电脑已离线，请刷新列表或另选电脑。")}</p>}
    {computer && !ready && <p>{projectHint(computer)}</p>}
    {ready && !creating && <>
      {computer?.project_disks && <div className="workspace-sources" role="group" aria-label={tr("项目位置")}>
        <button type="button" className="btn btn-quiet" aria-pressed={!disk} disabled={saving}
          onClick={() => onDisk(false)}><Folder size={16}/>{tr("项目位置")}</button>
        <button type="button" className="btn btn-quiet" aria-pressed={disk} disabled={saving}
          onClick={() => onDisk(true)}><HardDrive size={16}/>{tr("从磁盘打开")}</button>
      </div>}
      {disk && <div className="workspace-address">
        <input aria-label={tr("文件夹路径")} value={address} placeholder={tr("输入或粘贴文件夹的完整路径")}
          spellCheck={false} autoComplete="off" autoCapitalize="off" readOnly={loading || saving}
          onChange={e => { setAddress(e.target.value); setError(""); }}
          onKeyDown={e => { if (e.key === "Enter" && !e.nativeEvent.isComposing) { e.preventDefault(); go(); } }}/>
        <button type="button" className="btn btn-ghost" onClick={go} disabled={loading || saving}>{tr("前往")}</button>
      </div>}
      <div className="workspace-directory">
        {page?.path ? <button type="button" className="btn btn-quiet" onClick={() => void browse(page.parent)} disabled={loading || saving}
          aria-label={tr("上一级")}><ArrowLeft size={17}/></button> : <span>{disk ? tr("磁盘位置") : tr("项目位置")}</span>}
        {page?.path && <b title={page.path}>{page.container ? tr("工作台项目") : page.home ? tr("个人文件夹") : page.name}</b>}
        <button type="button" className="btn btn-quiet" title={tr("刷新目录")} aria-label={tr("刷新目录")}
          disabled={loading || saving} onClick={refresh}><RefreshCw size={16}/></button>
        {parent && <button type="button" className="btn btn-ghost" disabled={readingOrFailed || saving}
          onClick={() => newProject(true)}><FolderPlus size={16}/>{tr("新建项目")}</button>}
      </div>
      {!disk && page?.path && <Location key={page.path} path={page.path}/>}
      <div className="workspace-folders" ref={list} aria-busy={loading}>
        {page?.folders.map(folder => <button type="button" key={folder.path} disabled={loading || saving}
          onClick={() => void browse(folder.path)}>
          <Folder size={17} aria-hidden/><span>{folder.container ? tr("工作台项目") : folder.home ? tr("个人文件夹") : folder.name}
            {!page.path && <small title={folder.path}>{folder.container ? tr("仅供此工作台使用") : compactPath(folder.path)}</small>}</span><ChevronRight size={16} aria-hidden/>
        </button>)}
        {page?.next && <button type="button" disabled={loading || saving} onClick={() => void browse(page.path, page.next)}>
          {tr("加载更多文件夹")}</button>}
        {loading ? <p role="status">{tr("正在读取…")}</p> : page && !page.folders.length &&
          <p>{tr("这里没有子文件夹")}</p>}
      </div>
      {!page?.path && !disk && computer?.workspace_access && <button type="button" className="btn btn-quiet workspace-native" disabled={saving}
        onClick={onNative}><FolderOpen size={16}/>{tr("另选本机文件夹")}</button>}
      {disk && !page?.path && <small>{tr("浏览所选电脑上的文件夹。选择项目后，文件仍保留在那台电脑上。")}</small>}
      {!disk && !page?.path && <small>{tr("只显示已开放的目录。默认在「工作台项目」新建。")}</small>}
    </>}
    {ready && creating && parent && <div className="workspace-path">
      {tr("创建位置 · {0}", parent.container ? tr("工作台项目") : compactPath(parent.path))}
      <Location path={parent.path}/>
    </div>}
    {ready && (creating || mayBind) && <>
      <label>{creating ? tr("项目名称") : tr("工作区名称")}
        <input ref={field} value={name} readOnly={saving || readingOrFailed || !!existing && !creating} maxLength={255}
          autoComplete="off" spellCheck={false} onChange={event => { setName(event.target.value); setError(""); }}
          onKeyDown={event => { if (event.key === "Enter" && !event.nativeEvent.isComposing) { event.preventDefault(); void submit(); } }}/>
      </label>
      {!creating && <label className="workspace-copy"><input type="checkbox" checked={worktree} disabled={saving || readingOrFailed} onChange={event => {
        isolate(event.target.checked); setError(""); setName(suggested(page!, event.target.checked));
      }}/>{tr("使用独立副本（需 Git 项目）")}</label>}
      <small>{creating ? tr("创建一个空文件夹，并将它用作工作区。") : worktree ?
        tr("从 Git 项目当前提交创建工作树，不含未提交的改动。") : tr("直接在此文件夹工作，能看到未提交的改动。支持非 Git 文件夹。")}</small>
    </>}
    {error && <p role="alert">{error}</p>}
    <footer>
      <button type="button" className="btn btn-quiet" disabled={saving} onClick={() => creating ? newProject(false) : onClose()}>
        {creating ? tr("上一步") : tr("取消")}</button>
      {ready && retry && !editing ? <button type="button" className="btn btn-primary" onClick={refresh}>{tr("重试")}</button>
        : ready && (creating || mayBind) && <button type="button" className="btn btn-primary" disabled={readingOrFailed || saving || !name.trim()} onClick={() => void submit()}>
          {saving ? tr("正在处理…") : creating ? tr("创建并选用") :
            <span className="workspace-bind" title={page?.path}>{tr("使用「{0}」", page?.name ?? "")}</span>}</button>}
    </footer>
  </Dialog>;
}
