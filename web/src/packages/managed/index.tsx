import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { tr } from "@life-agent/language/locale";
import { Board } from "./Board";
import { ProjectEditor, Projects, type Names, type TargetPicker } from "./Projects";
import { Compose, type Drafts } from "./Compose";
import { Detail } from "./Detail";
import { sameTarget, type Card, type Dashboard, type Project, type Run, type Source } from "./model";
import "./managed.css";
export type { Names, TargetPicker } from "./Projects";
export type { Draft, Drafts } from "./Compose";
export type * from "./model";
export type Destination = {view: "projects" | "board"; project?: string; job?: string; compose?: string};

// A workbench supplies storage, navigation and the authenticated transport.
// Keep the board mounted while inspecting a run so returning does not reset
// filters or scroll position. Never reuse a detail across two run IDs.
export function Managed({source, route, navigate, names, picker, drafts, peek, knowledgeHref}: {
  source: Source; route: Destination; navigate: (target: Destination) => void;
  names: Names; picker: TargetPicker; drafts: Drafts; peek: (id: string) => void; knowledgeHref?:(workspace:string)=>string;
}) {
  const [data, set] = useState<Dashboard>();
  const [error, fail] = useState("");
  const [detailError, detailFail] = useState("");
  const [run, receive] = useState<Run>();
  const [editing, edit] = useState<Project>();
  const [note, say] = useState("");
  const [read, reread] = useState(0);
  const seq = useRef(0);
  const scroll = useRef<HTMLDivElement>(null);
  const listTop = useRef(0);
  const page = route.job || route.compose || (editing ? "edit" : "");
  const job = route.job;
  const selected = route.project ?? "";
  const version = data?.runs.find(c=>c.id===job)?.revision;
  const load = useCallback(async () => {
    const ticket = ++seq.current;
    try {
      const result = await source.list();
      if (ticket===seq.current) {set(result);fail("");}
    } catch(e){ if (ticket===seq.current) fail((e as Error).message); }
  },[source]);
  const refresh = useCallback(() => {void load();reread(k=>k+1);}, [load]);
  useEffect(()=>{
    load();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const unsubscribe=source.subscribe(() => {
      if (!timer) timer=setTimeout(()=>{timer=undefined;load();},250);
    });
    return ()=>{++seq.current;unsubscribe();clearTimeout(timer);};
  },[source,load]);
  useEffect(()=>{
    detailFail("");
    if (!job) {receive(undefined);return;}
    let live=true;
    source.read(job).then(v=>{
      if (live) receive(old=>old?.id===v.id && old.revision>v.revision ? old : v);
    }).catch(e=>{if(live)detailFail(e.message);});
    return ()=>{live=false;};
  }, [source,job,version,read]);
  useLayoutEffect(()=>{
    if (scroll.current) scroll.current.scrollTop=page?0:listTop.current;
  },[page]);
  function go(dest: Destination) {
    if (!page) listTop.current=scroll.current?.scrollTop ?? 0;
    navigate(dest);
  }
  const board = (project?: string) => go({view:"board",project});
  const open = (id: string) => go({view:"board",job:id,project:selected});
  const projects = () => go({view:"projects"});
  const start = (p: Project) => go({view:"board",compose:p.id,project:p.id});
  const changed = (r: Run) => {receive(r);load();};
  const sent = (cards: Card[]) => {
    load();
    if (cards.length===1) open(cards[0].id);
    else {say(tr("已提交 {0} 条需求，每条都有自己的运行记录。",cards.length));board(cards[0].project_id);}
  };
  const options = data?.projects.filter(p=>!p.archived) ?? [];
  const current = options.find(p=>p.id===route.compose);
  const reuse = options.find(p=>p.id===run?.project.id);
  function retryAsNew() {
    if (!reuse || !run) return;
    if (!drafts.load(reuse.id)) drafts.save(reuse.id,{demands:[{goal:run.goal,criteria:run.criteria,minutes:run.minutes,reference:run.reference}]});
    else say(tr("已保留这个项目的原草稿，请核对后再提交。"));
    start(reuse);
  }
  const writable = !!data?.can_manage && !error;
  return <div className="mg-scroll" ref={scroll}>
    <div className="mg">
      {(error || detailError) && <div role="alert">{error || detailError}
        <button className="btn btn-quiet" onClick={refresh}>{tr("刷新")}</button></div>}
      {!error && !data && <p role="status">{tr("加载中…")}</p>}
      {data && <>
        {!data.can_manage && <details className="mg-policy">
          <summary>{tr("当前设备仅可查看作业")}</summary>
          <p>{tr("要创建或验收，请在主电脑的设备配对中允许管理。")}</p>
        </details>}
        {note && (!page || route.compose) && <div role="status" className="mg-top mg-info">{note}<button className="mg-link" onClick={()=>say("")}>{tr("知道了")}</button></div>}
        {route.view==="projects" ? (editing && data.can_manage ?
          <ProjectEditor initial={editing} data={data} picker={picker} refresh={load} names={names} source={source} offline={!!error}
            close={()=>edit(undefined)} saved={p=>{edit(undefined);load();say(p.archived?tr("项目已归档"):tr("已保存「{0}」，现在可以挂需求了。",p.name));}}/> :
          <Projects data={data} names={names} board={board} start={start} edit={edit} knowledgeHref={knowledgeHref}/>) :
          <>
            <div hidden={!!page}>
              <Board data={data} selected={selected} select={id=>board(id)} start={start} manage={projects}
                open={open} projects={projects}/>
            </div>
            {route.compose && !job && (current && data.can_manage ?
              <Compose key={current.id} project={current} options={options} source={source} names={names} drafts={drafts} knowledge={data.knowledge_preview}
                knowledgeHref={knowledgeHref} unavailable={data.targets.find(t=>sameTarget(t,current))?.knowledge_unavailable}
                close={()=>board(selected)} change={start} sent={sent}/> :
              <div className="mg-info">{tr("项目已归档、找不到或当前无权提交。")} <button className="mg-link" onClick={projects}>{tr("查看项目")}</button></div>)}
            {job && (run?.id===job ?
              <Detail key={job} run={run} source={source} names={names} canManage={writable && !detailError} refresh={refresh}
                changed={changed} peek={peek} open={open} back={()=>board(selected)} retryAsNew={reuse?retryAsNew:undefined}/> :
              <div className="mg-inline"><button className="mg-link" onClick={()=>board(selected)}>{tr("返回看板")}</button>{!detailError && tr("正在读取…")}</div>)}
          </>}
      </>}
    </div>
  </div>;
}
