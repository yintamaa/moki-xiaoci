import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "@life-agent/language/locale";
import { api, ApiError, folderActions, newOpKey, postJSON, req, subscribe } from "../api";
import { desk } from "../lib/desktop";
import { RUNTIME_LABEL } from "../lib/task";
import { ActionDialog } from "../packages/controls";
import { ChoiceMenu } from "../packages/model-picker";
import { Managed, type Destination, type Drafts, type Draft, type TargetPicker, type Source } from "../packages/managed";
import { useComputerName, workspaceChoices, WorkspacePicker } from "../packages/workspace-picker";
import { RuntimeTools, toolTarget } from "./RuntimeTools";
import type { NodeStatus } from "../types";

const admin = { "X-Lifeagent-Admin": "1" };
const runURL = (id: string) => "/api/managed/runs/" + encodeURIComponent(id);
const source: Source = {
  list: () => req("/api/managed"),
  async memories(project) {
    type Item = {title:string; body:string; project:string; state:string; automatic?:boolean; shared?:boolean; task?:string};
    const {items} = await req<{items: Item[]}>("/api/knowledge?state=active&q=" + encodeURIComponent(project));
    return items.filter(k => k.state === "active" && k.project === project && !k.shared && !k.automatic && !k.task);
  },
  check: p => postJSON("/api/managed/projects/check",p,admin),
  save: (p,key) => postJSON("/api/managed/projects",p,{...admin,"Idempotency-Key":key}),
  preview: batch => postJSON("/api/managed/preview",batch,admin),
  start: (batch,key) => postJSON("/api/managed/runs",batch,{...admin,"Idempotency-Key":key}),
  needsPreview: e => e instanceof ApiError && e.status === 409 && (e.body as {repreview?: boolean})?.repreview === true,
  read: id => req(runURL(id)),
  act: (id,command) => postJSON(runURL(id),command,admin),
  diff: (id,revision,version) => postJSON(runURL(id)+"/diff",{revision,version},admin),
  key: newOpKey,
  subscribe: refresh => {
    const off=subscribe(name=>{if (!name || ["workflows","nodes","knowledge"].includes(name)) refresh();});
    const visible=()=>{if (!document.hidden) refresh();};
    document.addEventListener("visibilitychange",visible);
    window.addEventListener("online",visible);
    return ()=>{off();document.removeEventListener("visibilitychange",visible);window.removeEventListener("online",visible);};
  },
};

const local = new Map<string, Draft>();
const draftKey = (id: string) => desk.storageKey("managed-draft-v1/"+id);
const drafts: Drafts = {
  load(id) {
    const key=draftKey(id);
    try {
      const cached=sessionStorage.getItem(key);
      if (cached) {
        const v: Draft=JSON.parse(cached);
        if (Array.isArray(v.demands) && v.demands.length && v.demands.every(d=>typeof d.goal==="string" && typeof d.criteria==="string")) return v;
      }
    } catch { /* In-app storage may be unavailable. */ }
    return local.get(key);
  },
  save(id,value) {
    const key=draftKey(id);
    if (value) local.set(key,value);else local.delete(key);
    try {
      if (value) sessionStorage.setItem(key,JSON.stringify(value));else sessionStorage.removeItem(key);
    } catch { /* Still retained for this tab. */ }
  },
};

const Picker: TargetPicker = ({value, busy, onSelect, refresh}) => {
  const [nodes,set]=useState<NodeStatus[]>([]);
  const [error,fail]=useState("");
  const [loading,load]=useState(true);
  const buttonRef=useRef<HTMLButtonElement>(null);
  const seq=useRef(0);
  const read=useCallback(async () => {
    const ticket=++seq.current;
    load(true);
    try {const rows=await api.nodes();if(ticket===seq.current){set(rows);fail("");}}
    catch(e){if(ticket===seq.current)fail((e as Error).message);}
    finally{if(ticket===seq.current)load(false);}
  },[]);
  useEffect(()=>{read();return ()=>{++seq.current;};},[read]);
  const sync=()=>{read();refresh();};
  const options=workspaceChoices(nodes);
  const selected=options.find(o=>o.node.name===value.node && o.ws.name===value.workspace && o.ws.path===value.path && !!o.ws.worktree===!!value.worktree);
  return <>
    <WorkspacePicker Menu={ChoiceMenu} Dialog={ActionDialog} nodes={nodes} options={options} selected={selected}
      missing={!!value.node && !selected} loading={loading} busy={busy} buttonRef={buttonRef} error={error} actions={folderActions}
      onSelect={(node,ws)=>{onSelect({node,workspace:ws.name,path:ws.path,worktree:!!ws.worktree});sync();}} onRefresh={sync}/>
    {error && <p role="alert">{error}</p>}
    {selected?.pending && <span>{tr("待重启")}</span>}
    {selected && !selected.pending && <details className="mg-tools">
      <summary>{tr("管理此项目可用的工具")}</summary>
      <RuntimeTools key={selected.key} target={toolTarget(selected.node,selected.ws.name)} disabled={busy} manage onUpdate={sync}/>
    </details>}
  </>;
};

function navigate({view, project, job, compose}: Destination) {
  const params = new URLSearchParams({tab:view==="projects"?"projects":"managed"});
  if (project) params.set("project",project);
  if (job) params.set("job",job);
  if (compose) params.set("compose",compose);
  location.hash=(view==="projects"?"/memory?":"/agents?")+params;
}

export function ManagedPage({params, memory, peek}: {params: URLSearchParams; memory?: boolean; peek?: (id: string)=>void}) {
  const computer=useComputerName();
  const route: Destination=memory ? {view:"projects"} : {view:"board",job:params.get("job")||undefined,
    project:params.get("project")||undefined, compose:params.get("compose")||undefined};
  return <Managed source={source} picker={Picker} route={route} navigate={navigate} drafts={drafts}
    knowledgeHref={workspace=>"#/memory?project="+encodeURIComponent(workspace)}
    names={{computer,tool: id=>RUNTIME_LABEL[id] || id}} peek={id=>peek?.(id)}/>;
}
