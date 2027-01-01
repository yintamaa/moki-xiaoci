import { tr } from "@life-agent/language/locale";
import { noteScopes, noteState, noteViews, type NoteFilters, type NoteView } from "../packages/memory/catalog";
import { ProjectField, type Repository } from "../packages/memory";
import { Md } from "../lib/md";
import { useState } from "react";
import { FileText, GitBranch, Link2, SlidersHorizontal } from "lucide-react";
import { postJSON } from "../api";
import { admin, Contribute, stamp, StudioDialog } from "./Knowledge";

type Inventory = { members?: { title:string; link:string }[]; skipped:number };
type Source = { members?:Source[]; pending?:number; failed?:number; title?:string; id:string; link:string; project:string; kind:string; checked:number; disabled:boolean; due:number; revision:string; problem:string; parts:number; files:number; skipped:number };
type Report = { id:string; state:string; task:string; result?:string };
type Group = { topic:string; project:string; count:number; duplicates:number; conflicts:number; reports?:Report[] };
export type Ref = { title:string; link:string; file:string };
export type Catalogue = { sources:Source[]; groups:Group[]; total:number; auto:boolean; pending?:number };
const change = (action:string, value:object) => postJSON("/api/library/" + action, value, admin);
const groupName = (g:Pick<Group,"project"|"topic">) => (g.project ? "#" + g.project : tr("全局")) + " · " + tr(g.topic);
const groupKey = (g:Pick<Group,"project"|"topic">) => JSON.stringify([g.project, g.topic]);

const repositoryKey = (r:Repository)=>JSON.stringify([r.name,r.path]);

export function AddLinks({ close, refresh, initial, repositories }: { close:()=>void; refresh:(project:string)=>void; initial?:string; repositories:Repository[] }) {
  const [documents, setDocuments] = useState("");
  const [addresses, setAddresses] = useState("");
  const [source, select] = useState("");
  const [tag, scope] = useState(initial || "");
  const [range, setRange] = useState<"lark"|"lark_dir"|"git">("lark");
  const [history, includeHistory] = useState(false);
  const folder = range === "lark_dir", git = range === "git";
  const local = git && !!source;
  const repo = local ? repositories.find(r=>repositoryKey(r)===source) : undefined;
  const project = repo?.name ?? tag;
  const links = git ? addresses : documents;
  const set = git ? setAddresses : setDocuments;
  const [preview, result] = useState<Inventory>();
  const [checking, check] = useState(false);
  const kind = git && history ? "git_history" : range;
  const clear = () => { result(undefined); fail(""); };
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const list = local ? (repo ? [repo.path] : []) : [...new Set(links.split("\n").map(s => s.trim()).filter(Boolean))];
  async function inspect() {
    check(true); clear();
    try {
      const all: Inventory = { members: [], skipped: 0 };
      for (const link of list) {
        const v = await postJSON<Inventory>("/api/library/preview", { link, kind }, admin);
        all.members!.push(...(v.members ?? [])); all.skipped += v.skipped;
      }
      all.members = Array.from(new Map(all.members!.map(m => [m.link, m])).values());
      result(all);
    } catch (e) { fail((e as Error).message); }
    finally { check(false); }
  }
  return <StudioDialog title={tr("挂链接")} close={() => !busy && close()}>
    <form onSubmit={async e => {
      e.preventDefault();
      if (busy || checking || !list.length) return;
      lock(true);
      const bad:string[] = [], errors = new Set<string>();
      for (const link of list) {
        try { await change("add", { link, project, kind }); }
        catch (e) { bad.push(link); errors.add((e as Error).message); }
      }
      if (bad.length < list.length) refresh(project.trim());
      if (!bad.length) { close(); return; }
      result(undefined); if (!local) set(bad.join("\n")); lock(false);
      fail(tr("已添加") + " " + (list.length - bad.length) + " " + tr("条，以下链接未添加。") + [...errors].join(" · "));
    }}>
      <div className="library-range">
        {(["lark","lark_dir","git"] as const).map(value => <label className="studio-check" key={value}>
          <input type="radio" name="scope" disabled={checking || busy} checked={range === value}
            onChange={() => { setRange(value); includeHistory(false); clear(); }}/>
          {value === "git" ? tr("Git 仓库") : value === "lark_dir" ? tr("当前目录") : tr("当前文档")}
        </label>)}
      </div>
      {git && (repositories.length > 0 || local) && <label>{tr("工作台电脑上的 Git 工作区")}
        <select value={source} disabled={busy} onChange={e=>{select(e.target.value); clear();}}>
          <option value="">{tr("手动填写仓库地址或路径")}</option>
          {local && !repo && <option disabled value={source}>{tr("工作区已变化，请重新选择")}</option>}
          {repositories.map(r=><option key={repositoryKey(r)} value={repositoryKey(r)}>#{r.name} · {r.path}</option>)}
        </select>
      </label>}
      {!local && <label>{git ? tr("仓库地址或工作台电脑上的绝对路径") : folder ? tr("飞书 Wiki 节点或云盘文件夹") : tr("飞书文档链接")} {tr("· 每行一个")}
        <textarea required autoFocus rows={3} disabled={checking || busy} placeholder={git ? "https://github.com/owner/repo" : folder ? "https://example.feishu.cn/wiki/…\nhttps://example.feishu.cn/drive/folder/…" : "https://example.feishu.cn/docx/…"} value={links} onChange={e => { set(e.target.value); clear(); }}/>
      </label>}
      {git ? <>
        <small>{local ? tr("只读已提交的文档、依赖清单和源码路径，按工作区名称限定项目。") : tr("只读已提交的文档、依赖清单和源码路径。不要在地址中填写凭证。给托管使用时，项目名应与工作区同名。")}</small>
        <GitHistory checked={history} disabled={busy} change={includeHistory}/>
      </> : <small>{folder ? tr("使用 lark-cli 递归读取该 Wiki 节点及子节点，或云盘文件夹下的飞书新版文档。跳过快捷方式、表格等其他类型。") : tr("使用 lark-cli 仅读取链接指向的飞书新版文档或 Wiki 单页。")}</small>}
      {preview && <div className="library-preview" role="status">
        <b>{tr("匹配")} {preview.members?.length ?? 0} {tr("篇文档")}{preview.skipped > 0 && " " + tr("· 已跳过") + " " + preview.skipped + " " + tr("项")}</b>
        {preview.members?.map(m => <div key={m.link}>{m.title || m.link}</div>)}
      </div>}
      {!local && <ProjectField disabled={busy} value={project} placeholder={tr("留空为全局")} change={scope}/>}
      <small>{tr("每 24 小时重新检查范围并同步。小刺会在相关对话中引用正文")}{project && tr("，提问时单独写出 #") + project}{tr("。启用自动归纳后会将正文发送给模型。")}</small>
      {project && <small>{tr("托管预览会推荐同名标签的相关资料。确认勾选后，摘录才随作业交给 Agent。")}</small>}
      {error && <div role="alert">{error}</div>}
      <footer><button disabled={busy} type="button" className="btn btn-quiet" onClick={close}>{tr("取消")}</button>
        {folder && <button type="button" disabled={busy || checking || !list.length} className="btn btn-ghost" onClick={inspect}>{checking ? tr("查询中…") : tr("预览范围")}</button>}
        <button className="btn btn-primary" disabled={busy || checking || !list.length}>{busy ? tr("添加中…") : tr("添加并同步")}</button></footer>
    </form>
  </StudioDialog>;
}

function GitHistory({ checked, disabled, change }: {checked:boolean; disabled:boolean; change:(v:boolean)=>void}) {
  return <div>
    <label className="studio-check"><input type="checkbox" checked={checked} disabled={disabled} onChange={e=>change(e.target.checked)}/>{tr("整理近期修复和测试记录")}</label>
    <small>{tr("从最近 100 次非合并提交中收集同时改过实现和测试的标题与路径。关闭会移除这部分知识，已交给作业的摘录保留。")}</small>
  </div>;
}

function Address({ link }: { link:string }) {
  return link.startsWith("https://") ? <a href={link} target="_blank" rel="noreferrer">{link}</a> : <span>{link}</span>;
}

const syncing = (s:Source) => !s.disabled && (s.due <= Date.now() || !!s.pending);
export const libraryDelay = (v?: Catalogue) => !v ? 0 : v.sources.some(syncing) ? 2400 : v.auto ? 12000 : 60000;
export function Citations({refs,title}: {refs?:Ref[]; title:string}) {
  return <>{refs?.filter(c=>c.link).map((c,i)=><small className="memory-source library-source" key={i}>
    <Address link={c.link}/>{c.file && " · " + c.file}{c.title !== title && " · " + c.title}
  </small>)}</>;
}

type Filters = {filters:NoteFilters; set:(filters:NoteFilters)=>void; data?:Catalogue};
export function LibraryFilters({data, filters, set}: Filters) {
  const {scope,view} = filters;
  const groups = data?.groups ?? [];
  const options = noteScopes(groups,scope);
  const projectName = (project:string) => project ? "#" + project : tr("全局");
  return <>
    <select aria-label={tr("筛选内容")} value={view} onChange={e=>{
      const next = e.target.value as NoteView;
      set({view:next, scope:noteState(next) === "active" ? scope : undefined});
    }}>
      {Object.entries(noteViews).map(([value,label])=><option value={value} key={value}>{tr(label)}</option>)}
    </select>
    {!!options.length && <select aria-label={tr("选择项目或主题")} value={scope?groupKey(scope):""}
      onChange={e=>{
        const [project,topic] = e.target.value ? JSON.parse(e.target.value) : [];
        set({...filters,scope:project===undefined?undefined:{project,topic},offset:0});
      }}>
      <option value="">{tr("全部项目和主题")}</option>
      {options.map(([project,p])=><optgroup key={project} label={projectName(project)}>
        <option value={groupKey({project,topic:""})}>{projectName(project)} ({p.count})</option>
        {p.topics.map(g=><option value={groupKey(g)} key={groupKey(g)}>{groupName(g)} ({g.count})</option>)}
      </optgroup>)}
    </select>}
  </>;
}

export function LibraryTools({data,filters,set,busy,refresh}: Filters & {busy:boolean;refresh:()=>void}) {
  const [open,toggle] = useState(false);
  if(!data) return null;
  const issues = data.sources.filter(s=>!s.disabled && (s.problem || s.failed)).length;
  const disputed = data.groups.reduce((n,g)=>n+g.conflicts,0);
  const source = data.sources.find(s=>s.id===filters.source);
  return <>
    <button className="btn btn-quiet btn-sm library-settings" onClick={()=>toggle(true)}>
      <SlidersHorizontal size={15} aria-hidden/>{tr("来源与整理")}{issues ? tr(" · {0} 项异常",issues) : data.sources.some(syncing) ? tr(" · 同步中") : ""}
    </button>
    {(!!disputed || filters.conflicts) && <button className="btn btn-quiet btn-sm" aria-pressed={!!filters.conflicts}
      onClick={()=>set(filters.conflicts?{view:"all"}:{view:"all",conflicts:true})}>
      {filters.conflicts ? tr("取消筛选") : disputed + " " + tr("条同名待核对")}
    </button>}
    {filters.source && <button className="btn btn-quiet btn-sm library-selected" onClick={()=>set({view:"all"})}>
      {tr("已筛选 ·")} {source?.link || tr("来源已移除")} ×
    </button>}
    {open && <SourceDialog data={data} filters={filters} set={set} pending={busy} refresh={refresh} close={()=>toggle(false)}/>}
  </>;
}

function SourceDialog({data,filters,set,pending,refresh,close}: Filters & {data:Catalogue; pending:boolean; refresh:()=>void; close:()=>void}) {
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const locked = busy || pending;
  async function act(action:string, id = "", enabled = false) {
    if (locked) return;
    lock(true); fail("");
    try { await change(action, { id, enabled }); refresh(); }
    catch (e) { fail((e as Error).message); }
    finally { lock(false); }
  }
  const count = data.groups.reduce((n,g)=>n+g.count,0);
  const dup = data.groups.reduce((n,g)=>n+g.duplicates,0);
  return <StudioDialog title={tr("来源与整理")} close={()=>!busy && close()}>
    <div className="studio library-view">
      <p className="studio-meta library-stats">{count} {tr("条知识")} · {data.groups.length} {tr("个主题 · 已合并")} {dup} {tr("处重复")}</p>
      {error && <p role="alert">{error}</p>}
        {data.groups.map(g => g.reports?.length ? <details className="studio-card library-report" key={groupKey(g)} open={!!filters.scope?.topic}>
          <summary>{groupName(g)} {tr("· 已归纳")} {g.reports.filter(r => r.state === "done").length}/{g.reports.length}</summary>
          {g.reports.map((r,i) => <div key={r.id}>
            <small>{tr("第 {0} 批 ·", i + 1)} {({running:tr("整理中"),queued:tr("排队中"),failed:tr("整理失败"),done:tr("模型归纳，请核对原文")} as Record<string,string>)[r.state]} {r.task && <a href={"#/session?id=" + encodeURIComponent(r.task)}>{tr("查看会话")}</a>}</small>
            {r.state === "failed" && data?.auto && <button disabled={locked} className="btn btn-quiet btn-sm" onClick={() => act("retry",r.id)}>{tr("重试")}</button>}
            {r.result && <><div className="studio-body"><Md text={r.result} session={r.task}/></div><Contribute project={g.project} title={g.topic + " " + tr("· 归纳")} text={r.result} source={tr("归纳任务") + " " + r.task} onSaved={refresh}/></>}
          </div>)}
        </details> : null)}
      <aside>
        <div className="studio-card">
          <h2><Link2 size={16}/>{tr("知识来源 ·")} {data?.sources.length ?? 0}</h2>
          <p>{tr("每 24 小时同步，失败后 1 小时重试。暂停会保留已同步的内容。")}</p>
          {data?.sources.map(s => <div className="library-origin" key={s.id}>
            <div className="studio-meta">{s.kind === "git" || s.kind === "git_history" || s.kind === "archived" ? <GitBranch size={15}/> : <FileText size={15}/>}<b>{s.project ? "#" + s.project : tr("全局")}</b>{s.kind === "lark_dir" ? tr("飞书目录") : ""}
              <span>{s.kind === "archived" ? tr("已停止同步") : s.disabled ? tr("已暂停") : syncing(s) ? s.pending ? s.pending + " " + tr("项待同步") : tr("正在同步") : s.problem ? tr("同步失败") : s.failed ? s.failed + " " + tr("项失败") : tr("已同步")}</span></div>
            <Address link={s.link}/>
            {(s.kind === "git" || s.kind === "git_history") && <GitHistory checked={s.kind==="git_history"} disabled={locked || (s.disabled && s.kind==="git")} change={v=>act("history",s.id,v)}/>}
            {(s.kind === "archived" || s.kind === "lark_dir") && !!s.checked && <details>
              <summary>{s.members?.length ?? 0} {s.kind === "archived" ? tr("个仓库") : tr("篇文档")} {tr("· 展开清单")}</summary>
              <div className="library-members">{s.members?.map(m => <div key={m.id}>
                <a target="_blank" rel="noreferrer" href={m.link}>{m.title || m.link}</a>
                <small>{m.problem || (!m.checked || !m.due ? tr("待同步") : m.parts + " " + tr("条 ·") + " " + stamp(m.checked))}</small>
              </div>)}</div>
            </details>}
            {!!s.parts && <button className="btn btn-quiet btn-sm" onClick={() => { set({view:"linked",source:s.id}); close(); }}>{tr("查看此来源知识")}</button>}
            <small>{s.checked ? tr("上次尝试") + " " + stamp(s.checked) : tr("首次读取")}{s.revision && " · " + s.revision.slice(0,9)}{s.files ? " · " + s.files + " " + tr("份资料") : ""}{s.skipped ? " " + tr("· 跳过") + " " + s.skipped + " " + tr("份") : ""}</small>
            {s.kind !== "archived" && !s.disabled && s.due > Date.now() && <small>{tr("下次同步")} {stamp(s.due)}</small>}
            {s.problem && <p role="alert">{s.problem}{s.parts ? tr("。保留上次成功版本。") : ""}</p>}
            <footer>
              {s.kind !== "archived" && <button disabled={locked || syncing(s)} className="btn btn-ghost btn-sm" onClick={() => act("sync",s.id)}>{s.disabled ? tr("恢复同步") : tr("立即同步")}</button>}
              {s.kind !== "archived" && !s.disabled && <button disabled={locked} className="btn btn-quiet btn-sm" onClick={() => act("pause",s.id)}>{tr("暂停")}</button>}
              <button disabled={locked} className="btn btn-quiet btn-sm" onClick={() => confirm(tr("移除此来源及其独有的资料？手动保存的知识和历史任务会保留。")) && act("remove",s.id)}>{tr("移除")}</button>
            </footer>
          </div>)}
        </div>
        <div className="studio-card">
          <h2>{tr("整理方式")}</h2>
          <p>{tr("在本机整理手动保存的知识和外部资料。自动记忆、建议和归档不会发送给归纳模型。")}</p>
          <label className="studio-check"><input type="checkbox" checked={!!data.auto} disabled={locked} onChange={e => act("auto","",e.target.checked)}/>{tr("自动归纳全库")}</label>
          <small>{tr("开启后按项目和主题分批发送全文给小刺的模型，生成有出处的笔记。每 24 小时最多 12 批，内容不变不重复调用。关闭后不再启动新任务，已发送内容无法撤回。")}</small>
        </div>
      </aside>
    </div>
  </StudioDialog>;
}
