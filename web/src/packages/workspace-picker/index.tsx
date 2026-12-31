import { isEnglish, tr } from "@life-agent/language/locale";
import { useRef, useState, type ComponentType, type ReactNode, type RefObject } from "react";
import { FolderOpen, Plus, RefreshCw, X } from "lucide-react";
import { compactPath, projectName, thisComputer, type Computer, type Project, type WorkspaceChoice, type FolderPage, type ProjectChange } from "./choices";
import { ComputerSelect, FolderBrowser, projectHint } from "./FolderBrowser";
import { computerNames } from "./computer";
import "./picker.css";

export * from "./choices";
export * from "./computer";
export * from "./progress";

export type DialogComponent = ComponentType<{
  title: string; busy: boolean; className: string; onDismiss: () => void; children: ReactNode;
}>;
type MenuComponent = ComponentType<{
  className: string; label: string; value: string; buttonRef: RefObject<HTMLButtonElement>;
  icon: ReactNode; prefix?: string; summary: string; badge?: string; title?: string;
  accessibleName: string; disabled: boolean; searchLabel?: string; emptyLabel: string;
  choices: Array<{value: string; label: string; detail: string; description: string; title: string}>;
  beforeList?: (clearSearch: () => void) => ReactNode;
  onChange: (key: string) => void; footer: (close: () => void) => ReactNode;
}>;

export type FolderActions<T = unknown> = {
  browse: (node: string, path: string, after: string, signal: AbortSignal, here: boolean, disk?: boolean) => Promise<FolderPage>;
  register: (node: string, change: ProjectChange) => Promise<{ project: Project; status: T }>;
  pick: (node: string) => Promise<{path: string}>;
  inspect: (node: string, path: string, worktree: boolean) => Promise<Project>;
  add: (node: string, project: Project, afterRestart: boolean) => Promise<T>;
};

function mode(ws: Project) {
  return ws.worktree ? tr("独立副本") : tr("原目录");
}

export function WorkspacePicker({ Menu, Dialog, nodes, options, selected, missing, unconfirmed, busy, error, loading, buttonRef, onSelect, onRefresh, actions, recovery, workspaceLink }: {
  Menu: MenuComponent;
  Dialog: DialogComponent;
  nodes: readonly Computer[];
  options: WorkspaceChoice[];
  selected?: WorkspaceChoice;
  missing: boolean;
  unconfirmed?: boolean;
  busy: boolean;
  error: string;
  loading: boolean;
  buttonRef: RefObject<HTMLButtonElement>;
  onSelect: (node: string, project: Project) => void;
  onRefresh: () => void;
  actions: FolderActions;
  recovery?: { href: string; label: string; hint: string };
  workspaceLink?: { href: string; name: string };
}) {
  const [adding, open] = useState<string>();
  const [filtered, filter] = useState("");
  const [changing, confirm] = useState<{node: string; ws: Project}>();
  const online = nodes.filter(n => n.online);
  // Keep a disconnected computer selected while it is still listed. A
  // revoked registration must not hide other choices or retarget a draft.
  const here = thisComputer(online);
  const computer = nodes.find(n => n.name === filtered)?.name ?? (online.length > 1 ? here?.name : undefined) ?? "";
  const active = computer ? online.find(n => n.name === computer) : online.length === 1 ? online[0] : undefined;
  const visible = computer ? options.filter(item => item.node.name === computer) : options;
  const name = computerNames(nodes);
  const offline = nodes.filter(n => !n.online && !n.paired).map(n => name(n.name));
  const disconnected = nodes.filter(n => !n.online && n.paired);
  const waitingHere = disconnected.some(n => n.this_computer);
  const waitingElsewhere = disconnected.filter(n => !n.this_computer);
  const separator = isEnglish() ? ", " : "、";
  const current = !missing ? selected : undefined;
  const duplicate = current && options.some(o => o.ws.name === current.ws.name && o.node.name !== current.node.name);
  const computerLabel = current && name(current.node.name);
  const summary = current && duplicate ? computerLabel + " / " + current.ws.name
    : current ? current.ws.name + (computerLabel !== "local" || options.some(o => o.node.name !== current.node.name) ? " / " + computerLabel : "")
    : missing ? tr("重选工作区") : loading ? tr("正在读取…") : tr("选择工作区");
  const recover = !loading && !error && !online.length ? recovery : undefined;
  const source = !loading && !error && online.length ? workspaceLink : undefined;
  const waiting = computer ? disconnected.some(n => n.name === computer) : !online.length && !offline.length;
  const empty = !nodes.length ? tr("这个工作台还没有连接电脑")
    : waiting ? tr("等待电脑连接")
    : !online.length || computer && !active ? tr("电脑已离线")
    : active ? tr("「{0}」已连接，还没有可用项目", name(active.name))
    : tr("已连接的电脑还没有可用项目");
  const label = tr("执行电脑 / 工作区");
  function close() {
    open(undefined);
    confirm(undefined);
    buttonRef.current?.focus({ preventScroll: true });
  }
  function choose(node: string, ws: Project) {
    if (unconfirmed) confirm({node, ws});
    else onSelect(node, ws);
  }
  return <>
    <Menu className="workspace-picker" label={label} buttonRef={buttonRef}
      value={current?.key ?? ""} icon={<FolderOpen size={16} aria-hidden/>}
      prefix={current ? tr("工作区") + " · " : undefined} summary={summary}
      badge={current?.pending ? tr("待重启") : current ? mode(current.ws) : undefined}
      title={current && [computerLabel, current.ws.path, mode(current.ws)].join(" · ")}
      accessibleName={current ? tr("执行电脑 / 工作区，{0} / {1}", computerLabel, current.ws.name) + " · " + (current.pending ? tr("待重启") : mode(current.ws)) : label + (isEnglish() ? ", " : "，") + summary}
      beforeList={online.length > 1 || computer ? clear => <ComputerSelect nodes={nodes} value={computer} all onChange={name => { clear(); filter(name); }}/> : undefined}
      disabled={busy} searchLabel={visible.length > 3 ? tr("搜索项目、电脑或路径") : undefined}
      emptyLabel={loading ? tr("正在读取…") : error || empty}
      choices={visible.map(({key, node, ws, pending}) => ({ value: key, label: ws.name, detail: name(node.name),
        title: ws.path, description: [pending && tr("待重启"), mode(ws), compactPath(ws.path)].filter(Boolean).join(" · ") }))}
      onChange={key => {
        const item = options.find(o => o.key === key);
        if (item) choose(item.node.name, item.ws);
      }}
      footer={dismiss => <footer className="workspace-actions">
        {error && options.length > 0 && <p role="alert">{error}</p>}
        {offline.length > 0 && <p>{tr("已离线 · {0}", offline.join(separator))}</p>}
        {!loading && !error && waitingHere && <p role="status">{options.some(o => o.node.workspace_host && !o.pending)
          ? tr("本机暂时不能接任务。可以选择主电脑的项目，或稍后刷新列表。")
          : tr("本机暂时不能接任务，请稍后刷新列表。")}</p>}
        {!loading && !error && waitingElsewhere.length > 0 && <>
          <p>{tr("已配对，未连接 · {0}", waitingElsewhere.map(n => name(n.name)).join(separator))}</p>
          <p>{tr("请在对应电脑上打开小刺，再刷新列表。")}</p>
        </>}
        {source && <div className="workspace-source">
          <p>{tr("当前工作台 · {0}", source.name)}</p>
          <a href={source.href} onClick={dismiss}>{tr("切换工作台")}</a>
        </div>}
        {!source && !loading && !error && options.length === 1 && nodes.length === 1 && <p>{tr("当前只接入了这一个工作区。")}</p>}
        {active?.workspace_restart && <p>{tr("新添加的工作区要等电脑工作台完整重启后才能发送。")}</p>}
        {active && !loading && !error && projectHint(active) && <p>{projectHint(active)}</p>}
        {active?.project_access === "ready" && !visible.length && !loading && !error &&
          <p>{tr("点「添加工作区」，选择已有文件夹或新建项目。")}</p>}
        {recover && <p>{recover.hint}</p>}
        <div>
          {recover && <a href={recover.href} onClick={dismiss}>{recover.label}</a>}
          {!!online.length && <button type="button" disabled={loading || !!error || !!computer && !active ||
            !!active && active.project_access !== "ready" && (!active.workspace_access || active.workspace_access === "restart")}
            onClick={() => { dismiss(); open(active?.name ?? current?.node.name ?? ""); }}><Plus size={16}/>{tr("添加工作区")}</button>}
          <button type="button" disabled={loading} onClick={onRefresh}>
            <RefreshCw size={15}/>{loading ? tr("正在刷新…") : tr("刷新列表")}
          </button>
        </div>
      </footer>}/>
    {adding !== undefined && <WorkspaceSetup Dialog={Dialog} nodes={nodes} initial={adding} actions={actions} onClose={close}
      onAdded={(node, p) => { close(); filter(here ? node : ""); choose(node, p); }}/>}
    {changing && <Dialog className="workspace-add" title={tr("更换工作区")} busy={false} onDismiss={close}>
      <h3>{tr("上次发送还未确认")}</h3>
      <p>{tr("请先核对会话列表。更换工作区后再发送，可能会重复执行。")}</p>
      <p className="workspace-path">{name(changing.node)} / {changing.ws.name} · {mode(changing.ws)} · {changing.ws.path}</p>
      <footer>
        <button type="button" data-initial-focus className="btn btn-quiet" onClick={close}>{tr("取消")}</button>
        <button type="button" className="btn btn-primary" onClick={() => {
          onSelect(changing.node, changing.ws); close();
        }}>{tr("更换工作区")}</button>
      </footer>
    </Dialog>}
  </>;
}

export function WorkspaceSetup({ Dialog, nodes, initial = "", actions, onClose, onAdded }: {
  Dialog: DialogComponent; nodes: readonly Computer[]; initial?: string; actions: FolderActions; onClose: () => void;
  onAdded: (node: string, project: Project) => void;
}) {
  const [selected, setName] = useState(() => initial || thisComputer(nodes)?.name || (nodes.filter(n => n.online).length === 1 ? nodes.find(n => n.online)!.name : ""));
  const name = nodes.find(n => n.name === selected)?.name ?? "";
  const [native, useNative] = useState(false);
  const [disks, showDisks] = useState(false);
  const computer = nodes.find(n => n.online && n.name === name);
  const legacy = computer?.workspace_access && computer.workspace_access !== "restart" && computer.project_access !== "ready";
  if (computer && (native || legacy)) {
    return <AddWorkspace Dialog={Dialog} computer={computer} label={computerNames(nodes)(name)} actions={actions} onClose={onClose} onAdded={p => onAdded(name, p)}/>;
  }
  const disk = disks && !!computer?.project_disks;
  return <FolderBrowser key={JSON.stringify([name, disk])} disk={disk} onDisk={showDisks} Dialog={Dialog} nodes={nodes} computer={computer} value={name} onChange={setName}
    actions={actions} onClose={onClose} onNative={() => useNative(true)} onAdded={p => onAdded(name, p)}/>;
}

export function AddWorkspace({Dialog, computer, label, actions, onClose, onAdded}: {
  Dialog: DialogComponent;
  label?: string;
  computer: Computer; actions: FolderActions; onClose: () => void; onAdded: (project: Project) => void;
}) {
  const [path, setPath] = useState("");
  const [worktree, isolate] = useState(true);
  const [project, review] = useState<Project>();
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const running = useRef(false);
  const nameRef = useRef<HTMLInputElement>(null);
  const pathRef = useRef<HTMLInputElement>(null);
  const node = computer.name;
  async function run(action: () => Promise<void>) {
    if (running.current) return;
    running.current = true;
    setPending(true);
    setError("");
    try { await action(); }
    catch (e) { setError(e instanceof Error && !(e instanceof TypeError) ? tr(e.message) : tr("操作未确认，请刷新列表后重试。")); }
    finally { running.current = false; setPending(false); }
  }
  function next() {
    void run(async () => {
      if (project) {
        await actions.add(node, project, !!computer.workspace_restart);
        onAdded(project);
        return;
      }
      const preview = await actions.inspect(node, path, worktree);
      review({ ...preview, name: projectName(preview, [...computer.info?.workspaces ?? [], ...computer.pending_workspaces ?? []]) });
      requestAnimationFrame(() => nameRef.current?.select());
    });
  }
  return <Dialog className="workspace-add" title={tr("添加工作区")} busy={pending} onDismiss={onClose}>
    <header><h3>{tr("添加工作区")}</h3>
      <button type="button" className="btn btn-quiet" disabled={pending} aria-label={tr("关闭")} onClick={onClose}><X size={18}/></button>
    </header>
    <p>{tr("执行电脑 · {0}", label || computerNames([computer])(node))}</p>
    {computer.workspace_restart && <p>{tr("可以先保存工作区和草稿。请等任务、待发和审批结束后完整重启电脑工作台，再刷新列表。")}</p>}
    {project ? <>
      <label>{tr("工作区名称")}
        <input ref={nameRef} value={project.name} readOnly={pending} maxLength={255}
          onChange={e => { review({ ...project, name: e.target.value }); setError(""); }}/>
      </label>
      <p className="workspace-path">{mode(project)} · {project.path}</p>
      {!project.worktree && <p>{tr("工具可以直接修改原文件。电脑全局启用 agy 时，此目录的历史会话也可能在原目录续聊。")}</p>}
      <p>{tr("确认后，已配对设备可以选择此目录。电脑上全局启用的工具可直接使用，其他工具需在此项目单独启用。")}</p>
    </> : <>
      <label>{tr("项目文件夹")}
        <input ref={pathRef} data-initial-focus placeholder={tr("输入或粘贴文件夹的完整路径")} autoComplete="off" spellCheck={false}
          readOnly={pending} value={path} onChange={e => {setPath(e.target.value); setError("");}}
          onKeyDown={e => {if (e.key === "Enter" && path && !e.nativeEvent.isComposing) next();}}/>
      </label>
      {computer.workspace_access === "picker" && <button type="button" className="btn btn-ghost" disabled={pending}
        onClick={() => void run(async () => {
          const chosen = await actions.pick(node);
          if (chosen.path) setPath(chosen.path);
        })}><FolderOpen size={16}/>{tr("选择文件夹…")}</button>}
      <fieldset disabled={pending}><legend>{tr("执行方式")}</legend>
        <label><input type="radio" name="workspace-mode" checked={worktree} onChange={() => {isolate(true); setError("");}}/>
          <span>{tr("独立副本")}<small>{tr("从 Git 项目当前提交创建工作树，不含未提交的改动。")}</small></span></label>
        <label><input type="radio" name="workspace-mode" checked={!worktree} onChange={() => {isolate(false); setError("");}}/>
          <span>{tr("原目录")}<small>{tr("直接在此文件夹工作，能看到未提交的改动。支持非 Git 文件夹。")}</small></span></label>
      </fieldset>
    </>}
    {error && <p role="alert">{error}</p>}
    {pending && <p role="status">{tr("正在处理…")}</p>}
    <footer>
      <button type="button" className="btn btn-quiet" disabled={pending} onClick={() => {
        if (!project) return onClose();
        review(undefined); setError("");
        requestAnimationFrame(() => pathRef.current?.focus());
      }}>{project ? tr("上一步") : tr("取消")}</button>
      <button type="button" className="btn btn-primary" disabled={pending || !(project ? project.name.trim() : path.trim())}
        onClick={next}>{!project ? tr("下一步") : computer.workspace_restart ? tr("保存，重启后生效") : tr("确认添加")}</button>
    </footer>
  </Dialog>;
}
