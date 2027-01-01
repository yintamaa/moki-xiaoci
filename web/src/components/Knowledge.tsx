import { ManagedPage } from "./ManagedPage";
import type { Repository } from "../packages/memory";
import { tr, locale } from "@life-agent/language/locale";
import { DeskActions } from "../packages/desk";
import { audience, ProjectField, LearningSwitch, MemoryActivity, MemoryNote, MemoryReceipt, RecentInterests, memoryError, memoryHref, memorySource, preferenceOrigin, preferenceTitle, type Activity, type Interests } from "../packages/memory";
import type { TaskEventPayload } from "../types";
import { ActionMenu, QueryFeedback, QueryField, useQueryRecovery } from "../packages/controls";
import { Archive, BookOpen, BookmarkPlus, Check, ChevronRight, Clock3, Link2, Pencil, Plus, SquarePen, Trash2, UserRound, X } from "lucide-react";
import { createPortal } from "react-dom";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { postJSON, req } from "../api";
import { Md } from "../lib/md";
import { sessionHref } from "../lib/task";
import { Hedgehog } from "../hedgehog/Hedgehog";
import { AddLinks, Citations, LibraryFilters, LibraryTools, libraryDelay, type Catalogue, type Ref } from "./LibraryView";
import { noteFilters, noteQuery, noteState, type NoteFilters } from "../packages/memory/catalog";
import "./studio.css";

type Entry = { automatic?: boolean; shared?: boolean; replaces?: boolean; task?: string; id?: string; kind: string; title: string; body: string; source: string; project: string; state: string; updated?: number };
type Review = { day: string; at: number; added: number; pending: number };
type Article = Entry & { sources?: Ref[]; conflict?: boolean };
type Library = { catalog?: Catalogue; learning?: boolean; items: Article[]; activity?: Record<string, Activity>; interests?: Interests; interests_unavailable?: boolean; last: Review; handoff: boolean; auto?: boolean; digest?: { state: string; id: string; added: number } };
const kinds = ["知识", "偏好", "经验", "目标", "技能"];
function editable({sources, conflict, ...entry}: Article): Entry { return entry; }
function noteAudience(k: Article) {
  if (k.project && !k.shared && !k.task && k.kind !== "偏好") return tr("项目标签 · #{0}",k.project);
  return audience(k);
}
export const admin = { "X-Lifeagent-Admin": "1" };
const undo = (id: string, updated: number, restore: boolean) => postJSON<void>(restore ? "/api/knowledge/restore" : "/api/knowledge/undo", { id, updated }, admin);
export function TurnMemory({ payload }: { payload: TaskEventPayload }) {
  return <MemoryReceipt receipt={payload.memory} changed={payload.memory_changed} undo={undo} href="#/memory"/>;
}
const save = (k: Entry) => postJSON<Entry>("/api/knowledge/save", k, admin);
export const stamp = (v: number) => new Date(v).toLocaleString(locale(), { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });

export function StudioDialog({ title, close, children }: { title: string; close: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => { const el = ref.current!; el.showModal(); return () => el.close(); }, []);
  return createPortal(<dialog ref={ref} aria-label={title} className="modal studio-dialog" onCancel={e => { e.preventDefault(); close(); }}>
    <div className="studio-row"><h2>{title}</h2><button className="icon-btn" aria-label={tr("关闭")} onClick={close}><X size={18}/></button></div>
    {children}
  </dialog>, document.body);
}

const noteAction = (text: string) => text ? tr("存为知识") : tr("写笔记");

function Editor({ entry, close, quick = false, subject }: { entry: Entry; quick?: boolean; subject?: string; close: (saved?: Entry) => void }) {
  const [k, set] = useState(entry);
  const [busy, lock] = useState(false);
  const [error, fail] = useState("");
  const actions = useRef<HTMLElement>(null);
  useEffect(() => {
    if (error) actions.current?.scrollIntoView({ block: "nearest" });
  }, [error]);
  const update = (a: Partial<Entry>) => set({ ...k, ...a });
  const title = quick ? tr("添加偏好") : !entry.id ? noteAction(entry.body)
    : entry.state === "pending" ? tr("采纳建议") : tr("编辑知识");
  return <StudioDialog title={title} close={() => !busy && close()}>
    <form className={quick ? undefined : "note-editor"} onSubmit={async e => {
      e.preventDefault(); if (busy) return;
      lock(true);
      try { close(await save({ ...k, state: "active" })); }
      catch (e) { fail(memoryError(e)); lock(false); }
    }}>
      {quick ? <label>{subject ? tr("关于{0}，希望小刺以后怎么做？", subject) : tr("希望小刺以后怎么做？")}
        <textarea autoFocus required rows={4} placeholder={tr("比如，汇报时先说能不能用")} maxLength={8000} value={k.body}
          onChange={e => update({ body: e.target.value, title: preferenceTitle(e.target.value) })}/>
      </label> : <>
        <label>{tr("标题")}<input autoFocus required maxLength={100} placeholder={tr("例如，超时重试排查顺序")} value={k.title} onChange={e => update({ title: e.target.value })}/></label>
        <div className="studio-fields">
          <label>{tr("分类")}<select value={k.kind} onChange={e => update({ kind: e.target.value })}>{kinds.map(v => <option key={v} value={v}>{tr(v)}</option>)}</select></label>
          <ProjectField readOnly={!!k.task} disabled={busy} value={k.project} placeholder={tr("不限定项目")} change={project => update({ project })}/>
        </div>
        <label>{tr("内容 · Markdown")}<textarea required rows={7} placeholder={tr("记下事实、偏好、经验或长期目标。请勿保存密钥。")} maxLength={8000} value={k.body} onChange={e => update({ body: e.target.value })}/></label>
        {k.body.length > 8000 && <small>{tr("请将正文精简到 8000 字以内。")}</small>}
        <label>{tr("来源")}<input value={k.source} maxLength={300} placeholder={tr("文档链接或其他出处（选填）")} onChange={e => update({ source: e.target.value })}/></label>
      </>}
      <small>{k.shared ? tr("同一工作区的会话、团队成员和复核者可参考此条。范围固定，归档后停止引用。") : k.project ? tr("和小刺对话时，单独写出 #{0} 可引用这条内容。", k.project) : tr("仅供小刺在后续对话中参考。")} {k.project && !k.task && k.kind !== "偏好" && tr("托管预览会推荐同名标签的相关资料。确认勾选后，摘录才随作业交给 Agent。")} {tr("已发给模型的内容无法撤回。")}</small>
      {error && <p role="alert">{error}</p>}
      <footer ref={actions}><button type="button" className="btn btn-quiet" onClick={() => close()} disabled={busy}>{tr("取消")}</button><button className="btn btn-primary" disabled={busy || k.body.length > 8000 || !k.body.trim() || !k.title.trim()}>{busy ? tr("保存中…") : tr("确认保存")}</button></footer>
    </form>
  </StudioDialog>;
}

export function Contribute({ text = "", source = "", compact = false, project = "", title, onSaved }: { project?: string; title?: string; text?: string; source?: string; compact?: boolean; onSaved?: (saved: Entry) => void }) {
  const [open, set] = useState(false);
  const [saved, mark] = useState(false);
  useEffect(() => { if (saved) { const timer = setTimeout(() => mark(false), 2500); return () => clearTimeout(timer); } }, [saved]);
  const label = saved ? tr("已保存") : noteAction(text);
  const Icon = saved ? Check : text ? BookmarkPlus : SquarePen;
  return <>
    <button className={compact ? "icon-btn im-reply" : text ? "btn btn-quiet btn-sm" : "btn btn-quiet"} aria-label={label} title={label} onClick={() => set(true)}>
      <Icon size={text ? 15 : 17} aria-hidden/>
      {!compact && (text ? label : <span className="btn-label">{label}</span>)}
    </button>
    {open && <Editor entry={{ title: title || text.trim().split("\n")[0].slice(0, 36), kind: "知识", project, body: text, source: source.slice(0,300), state: "active" }} close={saved => { set(false); if (saved) { mark(true); onSaved?.(saved); } }}/>}
  </>;
}

const readMemory = (url: string, signal: AbortSignal) => req<Library>(url, { signal });

export function MemoryPage({ params, repositories }: { params: URLSearchParams; repositories: Repository[] }) {
  const projects = params.get("tab") === "projects";
  const [criteria, setCriteria] = useState<NoteFilters>(()=>noteFilters(params));
  const state = noteState(criteria.view);
  const offset = criteria.offset ?? 0;
  const scroll = useRef<HTMLDivElement>(null);
  const [archiveHint, archived] = useState(false);
  const item = state === "active" ? params.get("item") : null;
  const personal = state === "active" && !item && params.get("tab") === "preferences";
  const [reviewing, setReviewing] = useState(false);
  const [writing, lock] = useState(false);
  const [attach, show] = useState(false);
  const [q, search] = useState("");
  const [edit, open] = useState<Entry>();
  const [subject, setSubject] = useState("");
  const [error, fail] = useState("");
  const [msg, say] = useState("");
  const filters = noteQuery(criteria,q,item,personal);
  const query = useQueryRecovery(projects ? null : "/api/knowledge?" + filters,
    readMemory, q ? 180 : 0, v => v.digest?.state === "running" ? 6000 : libraryDelay(v.catalog));
  const { data, refresh } = query;
  const visible = data?.items.filter(k => (!item || item === k.id) && (!personal || k.kind === "偏好" && !k.project));
  const learning = data?.learning ?? query.last?.learning;
  const catalog = filters.has("catalog") ? (data ?? query.last)?.catalog : undefined;
  const pending = data?.catalog?.pending ?? 0;
  const filtered = !!(criteria.scope || criteria.source || criteria.conflicts || state === "active" && criteria.view !== "all");
  const emptyProject = !q && criteria.view === "all" && !criteria.scope?.topic && !criteria.conflicts && criteria.scope?.project;
  function change(next: NoteFilters) {
    setCriteria(next); fail(""); say(""); archived(false);
    if (scroll.current) scroll.current.scrollTop = 0;
  }
  function select(s: "active" | "pending" | "archive") {
    setCriteria({view:s === "active" ? "all" : s});
    archived(false);
  }
  useEffect(() => {
    if (offset && data?.catalog && offset >= data.catalog.total) {
      setCriteria(c => ({...c, offset:Math.max(0,offset-25)}));
    }
  }, [data,offset]);
  function showSaved(saved: Entry) {
    // A restored item has left its previous tab. A changed project or kind
    // may also mean that the current search no longer includes the item.
    if (state !== "active" || q || filtered || offset || item && item !== saved.id || personal && (saved.kind !== "偏好" || saved.project)) {
      const target = memoryHref("#/memory", saved);
      if (location.hash !== target) { location.hash = target; return; }
    }
    select("active"); search(""); say(tr("记忆已生效")); refresh();
  }
  async function act(action: string, value: Partial<Entry>) {
    if (writing) return;
    lock(true); fail(""); say("");
    try {
      const result = await postJSON<Review>("/api/knowledge/" + action, value, admin);
      archived(action === "undo" || action === "save" && value.state === "archive");
      if (action === "review" || action === "distill") setReviewing(false);
      if (action === "review") { select("pending"); search(""); say(tr("复盘完成，新增 {0} 条建议", result.added)); }
      else if (action === "distill") { say(tr("已启动独立复盘任务")); select("pending"); search(""); }
      else if (action === "undo") say(value.replaces ? tr("已撤销，上一版已恢复") : tr("已撤销，可从归档恢复"));
      else if (action === "restore") {
        const target = params.get("item");
        const outOfScope = target && target !== value.id || params.get("tab") === "preferences" && (value.project || value.kind !== "偏好");
        if (value.id && outOfScope) location.hash = "#/memory?item=" + encodeURIComponent(value.id);
        select("active"); search(""); say(tr("已恢复记忆"));
      }
      else if (action === "learning") say(value.state === "no" ? tr("已暂停自动记忆") : tr("已恢复自动记忆"));
      else if (action === "interest") say(value.state === "no" ? tr("已隐藏，小刺回顾时会跳过这个方向。") : tr("已恢复显示"));
      else say(tr("已更新"));
      refresh();
    } catch (e) { fail(memoryError(e)); refresh(); }
    finally { lock(false); }
  }
  function addPreference() {
    open({ title: "", kind: "偏好", project: "", body: "", source: "", state: "active" });
  }
  function noteActions(k: Entry) {
    const archive = () => act("save", { ...k, state: "archive" });
    const edit = <button className="btn btn-quiet" disabled={writing} onClick={() => open(k)}>
      {k.state === "pending" ? tr("查看并采纳") : k.state === "archive" ? tr("编辑并恢复") : <><Pencil size={14} aria-hidden/>{tr("编辑")}</>}
    </button>;
    if (k.state === "pending") return <>
      {edit}
      <button className="btn btn-quiet" disabled={writing} onClick={archive}>{tr("忽略")}</button>
    </>;
    const canUndo = k.state === "active" && k.automatic;
    const canRestore = k.state === "archive" && k.automatic;
    return <>
      {canUndo && <button className="btn btn-quiet" disabled={writing} onClick={() => act("undo", k)}>
        {k.replaces ? tr("撤销并恢复上一版") : tr("撤销记忆")}
      </button>}
      {canRestore && <button className="btn btn-quiet" disabled={writing} onClick={() => act("restore", k)}>{tr("恢复记忆")}</button>}
      {!canUndo && !canRestore && edit}
      <ActionMenu label={tr("管理记忆「{0}」", k.title)}>
        {canUndo && <button disabled={writing} onClick={() => open(k)}><Pencil size={15}/>{tr("编辑")}</button>}
        {k.state === "active" && (!k.automatic || k.replaces) &&
          <button disabled={writing} onClick={archive}><Archive size={15}/>{tr("归档")}</button>}
        <button className="destructive" disabled={writing} onClick={() => confirm(tr("删除「{0}」？此操作无法撤销。", k.title)) && act("delete", k)}>
          <Trash2 size={15}/>{tr("删除")}
        </button>
      </ActionMenu>
    </>;
  }
  return <div className="page studio memory-page">
    <header className={personal ? "page-head preference-head" : "page-head"}>
      <div className="page-title-row"><h1>{personal ? tr("我的偏好") : tr("长期记忆")}</h1>
        {personal ? <button className="btn btn-ghost" onClick={addPreference} aria-label={tr("添加偏好")}><Plus size={16}/><span>{tr("添加偏好")}</span></button> : projects ? null :
        <div className="page-title-actions">
          <button className="btn btn-quiet" aria-label={tr("复盘")} title={tr("复盘")} onClick={() => { say(""); setReviewing(true); }}><Clock3 size={17}/><span>{tr("复盘")}</span></button>
          <button className="btn btn-quiet" aria-label={tr("挂链接")} title={tr("挂链接")} onClick={() => { show(true); }}><Link2 size={17}/><span>{tr("挂链接")}</span></button>
          <Contribute project={criteria.scope?.project} onSaved={showSaved}/>
        </div>}
        <DeskActions/>
      </div>
      {!personal && <div className="tabs memory-sections">
        <button className={"tab" + (!projects ? " is-active" : "")} aria-pressed={!projects}
          onClick={() => {if (projects || item || params.has("tab") || params.has("project")) location.hash="/memory"; else { change({view:"all"});search(""); }}}>{tr("知识库")}</button>
        <button className={"tab" + (projects ? " is-active" : "")} aria-pressed={projects}
          onClick={() => {location.hash="/memory?tab=projects";}}>{tr("项目")}</button>
      </div>}
    </header>
    {attach && <AddLinks initial={criteria.scope?.project} repositories={repositories} refresh={project => {
      if(item) location.hash="/memory";
      else { change({view:"all",scope:project ? {project,topic:""} : undefined}); search(""); refresh(); }
    }} close={() => show(false)}/>}
    {projects ? <ManagedPage memory params={params}/> : <div className="studio-scroll" ref={scroll}><div className="memory-list">
      <section>
        {!item && !personal && <div className="library-find">
          <QueryField className="studio-find" input={query.input} label={tr("搜索知识")}
            placeholder={state === "active" ? tr("搜索标题、正文、项目或出处") : tr("搜索标题、内容或项目")}
            value={q} onChange={v => { search(v); change({...criteria,offset:0}); }}/>
          <LibraryFilters data={catalog} filters={criteria} set={change}/>
        </div>}
        {state === "active" && <div className="memory-tools">
          {personal && (q || (visible?.length ?? 0) > 5) && <QueryField className="studio-find" input={query.input} label={tr("搜索知识")}
            placeholder={tr("搜索我的偏好")} value={q} onChange={search}/>}
          <div className="memory-filter">
            {item && <strong>{tr("记忆详情")}</strong>}
            {personal && <a href="#/xiaoci?topic=current">{tr("回到小刺对话")}</a>}
            {item || personal ? <a href="#/memory">{tr("查看全部记忆")}</a> :
              <a href="#/memory?tab=preferences"><UserRound size={15} aria-hidden/>{tr("我的偏好")}<ChevronRight size={14} aria-hidden/></a>}
          </div>
          {pending > 0 && !q && !filtered && !offset &&
            <button className="btn btn-quiet btn-sm" onClick={()=>change({view:"pending"})}>{tr("查看 {0} 条建议",pending)}</button>}
          <LibraryTools filters={criteria} set={change} data={catalog} busy={writing || !data || query.busy || !!query.error} refresh={refresh}/>
          {learning !== undefined && <LearningSwitch compact enabled={learning} busy={writing || query.busy || !data}
            change={on => act("learning", { state: on ? "yes" : "no" })}/>}
        </div>}
        {state === "pending" && <p className="studio-hint">{tr("建议不会自动引用。点「查看并采纳」核对正文，可选择项目后保存。")}</p>}
        {data?.catalog && (q || filtered) && <div className="library-result">
          <span>{tr("找到 {0} 条", data.catalog.total)}</span>
          <button type="button" className="btn btn-quiet btn-sm" onClick={()=>{change({view:"all"});search("");query.input.current?.focus();}}>{tr("清除全部筛选")}</button>
        </div>}
        {error && <p role="alert">{error}</p>}{msg && <p role="status">{msg}
          {archiveHint && <button className="btn btn-quiet btn-sm" onClick={()=>{
            if (personal || item) location.hash="/memory?tab=archive";
            else { change({view:"archive"}); search(""); }
          }}>{tr("已归档")}</button>}
        </p>}
        <QueryFeedback query={query} label={tr("知识")}/>
        {personal && !q && learning && data?.interests &&
          <RecentInterests data={data.interests} expanded={params.get("show") === "interests"} busy={writing || query.busy}
            href={sessionHref} stamp={stamp} change={(id, visible) => act("interest", { id, state: visible ? "yes" : "no" })}
            write={label => { setSubject(label); addPreference(); }}/>}
        {personal && !q && learning && data?.interests_unavailable &&
          <div className="memory-filter" role="alert">{tr("没能读取最近常提的方向")}<button className="btn btn-quiet btn-sm" onClick={() => refresh()}>{tr("重试")}</button></div>}
        {item && visible && (!visible.length || params.has("v") && String(visible[0].updated) !== params.get("v")) &&
          <p role="status">{visible.length ? tr("对话里的版本已更改，下面是当前内容。") : tr("这条记忆已不再生效。")}</p>}
        {!item && visible && !visible.length && <div className="studio-empty">{state === "active" && !q && !filtered ? <Hedgehog size={72} mood="thinking"/> : <BookOpen size={28}/>}<h2>{emptyProject ? tr("#{0} 还没有知识", emptyProject) : q || filtered ? tr("没有匹配的知识") : personal ? tr("还没有个人偏好") : state === "active" ? tr("让小刺记住第一件事") : state === "pending" ? tr("暂无建议") : tr("暂无归档")}</h2>
          <p>{emptyProject ? tr("写一条笔记或挂个链接，托管时会按需求推荐相关内容。") : q || filtered ? tr("换个关键词，或切换分类查看。") : state === "active" ? learning ? tr("试着对小刺说「每次汇报请先放风险」。下一次汇报时，小刺会直接参考这条偏好。") : tr("写下偏好、项目决策或排查经验，也可以挂上文档或仓库链接。") : state === "pending" ? tr("需要时再来查看复盘发现的重复任务。") : tr("归档内容不会再自动引用。")}</p>
          {state === "active" && !personal && !q && !filtered && <button className="btn btn-ghost" onClick={addPreference}>{tr("写下我的偏好")}</button>}
        </div>}
        {visible?.map(k => k.state === "linked" ? <MemoryNote key={k.id} kind={k.kind} title={k.title}
          label={tr("外部资料")} scope={k.project ? "#" + k.project : tr("全局")} date={k.updated ? stamp(k.updated) : undefined}
          body={k.body} full={!!q} render={text=><p className="library-text">{text}</p>}
          actions={<Contribute project={k.project} title={k.title} text={k.body} source={k.sources?.[0] ? (k.sources[0].link + " " + k.sources[0].file).trim() : k.source} onSaved={showSaved}/>}>
          {k.conflict && <small className="memory-source">{tr("同名内容有差异")}</small>}
          <Citations refs={k.sources} title={k.title}/>
        </MemoryNote> : <MemoryNote key={k.id} kind={k.kind} title={k.title}
          label={personal ? preferenceOrigin(k) : kinds.includes(k.kind) ? tr(k.kind) : k.kind}
          scope={noteAudience(k)} date={k.updated ? stamp(k.updated) : undefined}
          body={k.body} full={!!item || !!q} render={text => <Md text={text}/>}
          actions={noteActions(editable(k))}>
          <MemoryActivity usage={k.id ? data?.activity?.[k.id] : undefined} updated={k.updated} stamp={stamp}
            href={sessionHref}/>
          {personal && k.id && data?.activity && !data.activity[k.id] && <p className="studio-hint">{tr("近 7 天暂无引用记录")}</p>}
          {(k.task || k.source && (!personal || k.source !== "手动贡献")) && <small className="memory-source">{k.task ? <a href={sessionHref(k.task)}>{k.automatic ? memorySource(k.source, k.task) : tr("已编辑")} {tr("· 查看来源")}</a> : k.source === "手动贡献" ? tr("手动贡献") : tr("来源 ·") + " " + k.source}</small>}
          {k.conflict && <small className="memory-source">{tr("同名内容有差异")}</small>}
          <Citations refs={k.sources} title={k.title}/>
        </MemoryNote>)}
        {data?.catalog && data.catalog.total > 25 && <div className="studio-row">
          <button className="btn btn-ghost" disabled={!offset} onClick={()=>change({...criteria,offset:offset-25})}>{tr("上一页")}</button>
          <small>{offset+1}–{offset+data.items.length} / {data.catalog.total}</small>
          <button className="btn btn-ghost" disabled={offset+25>=data.catalog.total} onClick={()=>change({...criteria,offset:offset+25})}>{tr("下一页")}</button>
        </div>}
        {data?.items.length === 150 && <small>{tr("仅显示最近 150 条，请搜索更早内容。")}</small>}
      </section>
    </div></div>}
    {reviewing && <StudioDialog title={tr("复盘与设置")} close={() => setReviewing(false)}>
      <div className="studio review-panel">
        {error && <p role="alert">{error}</p>}{msg && <p role="status">{msg}</p>}
        <aside><div className="studio-card">
          <h2><Clock3 size={16}/> {tr("每日复盘")}</h2>
          <p>{tr("明确的偏好和项目约定会即时记住。独立复核通过的交付经验自动归入执行项目。每天 04:00 后只为重复验收的便签生成技能建议，不调用模型。")}</p>
          {data?.last.at ? <p>{tr("上次复盘 ·")} {stamp(data.last.at)}<br/>{tr("当天新增 {0} 条，未关闭便签 {1} 张", data.last.added, data.last.pending)}</p> : null}
          {data?.learning === false && <p>{tr("自动记忆已暂停。可在「知识库」恢复。")}</p>}
          <button className="btn btn-ghost" disabled={writing || data?.learning === false} onClick={() => act("review", {})}>{tr("立即复盘")}</button>
          <label className="studio-check"><input type="checkbox" checked={!!data?.handoff} onChange={e => act("handoff", { state: e.target.checked ? "yes" : "no" })}/>{tr("达到设定轮数后，夜间空闲时自动交接")}</label>
          <small>{tr("交接会启动新会话并使用模型额度。")}</small>
        </div>
        <div className="studio-card">
          <h2>{tr("模型深度复盘")}</h2>
          <p>{tr("由小刺的预设另开只读任务，分析近 7 天未标记项目、未经自动记忆处理的小刺用户消息，使用模型额度。只生成建议。")}</p>
          <button className="btn btn-ghost" disabled={writing || data?.learning === false || data?.digest?.state === "running"} onClick={() => act("distill", {})}>{tr("深度复盘一次")}</button>
          <label className="studio-check"><input type="checkbox" checked={!!data?.auto} onChange={e => act("digest", { state: e.target.checked ? "yes" : "no" })}/>{tr("每日复盘时自动运行")}</label>
          {data?.digest?.id && <a href={"#/session?id=" + encodeURIComponent(data.digest.id)}><small>{data.digest.state === "running" ? tr("复盘中") : data.digest.state === "done" ? tr("已生成") + " " + data.digest.added + " " + tr("条建议") : data.digest.state === "paused" ? tr("已暂停") : data.digest.state === "invalid" ? tr("结果格式不符") : tr("复盘失败")} {tr("· 查看会话")}</small></a>}
        </div>
        <div className="studio-hint">{tr("和小刺聊天时，用独立的 #工作区名 指定项目。与小刺当前工作区匹配的自动记忆可供该项目成员参考。托管只附带提交前勾选的项目知识。")}</div>
        </aside>
      </div>
    </StudioDialog>}
    {edit && <Editor entry={edit} subject={subject} quick={!edit.id && !edit.project && edit.kind === "偏好"} close={saved => { open(undefined); setSubject(""); if (saved) showSaved(saved); }}/>}
  </div>;
}
