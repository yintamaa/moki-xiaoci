// A knowledge entry has one place to read it. State and origin are filters,
// never a second mutable copy of the same note.
export type NoteView = "all" | "saved" | "learned" | "linked" | "pending" | "archive";
export type NoteScope = {project: string; topic: string};
export type NoteFilters = {
  view: NoteView; scope?: NoteScope; source?: string; conflicts?: boolean; offset?: number;
};
export const noteViews: Record<NoteView, string> = {
  all: "全部内容", saved: "手动保存", learned: "自动记忆", linked: "外部资料", pending: "建议", archive: "已归档",
};
export function noteFilters(params: URLSearchParams): NoteFilters {
  const tab = params.get("tab") || "";
  const view = Object.prototype.hasOwnProperty.call(noteViews, tab) ? tab as NoteView : "all";
  const project = params.get("project");
  return {view, scope:project && view === "all" ? {project,topic:""} : undefined};
}
export const noteState = (view: NoteView) => view === "archive" || view === "pending" ? view : "active";

export function noteQuery(filters: NoteFilters, q: string, item: string | null, personal: boolean) {
  const {view,scope,source,conflicts,offset} = filters;
  const state = noteState(view);
  const params = new URLSearchParams({state, q:item ? "" : q});
  if (state === "active") {
    params.set("activity","1");
    if (item) params.set("item",item);
    else if (personal) {
      params.set("tab","preferences");
      if (!q) params.set("interests","1");
    } else {
      params.set("catalog",view);
      if (scope) {
        params.set("project",scope.project);
        if (scope.topic) params.set("topic",scope.topic);
        else params.set("project_only","1");
      }
      if (source) params.set("source",source);
      if (conflicts) params.set("conflicts","1");
      if (offset) params.set("offset",String(offset));
    }
  }
  return params;
}

// Do not widen a project filter silently when the final matching note
// disappears. It remains a useful destination for the next contribution.
export function noteScopes(groups: (NoteScope & {count:number})[], selected?: NoteScope) {
  const projects = new Map<string, {count:number; topics: (NoteScope & {count:number})[]}>();
  for (const g of groups) {
    const p = projects.get(g.project) ?? {count:0,topics:[]};
    p.count+=g.count;
    p.topics.push(g);
    projects.set(g.project,p);
  }
  if (selected) {
    const p = projects.get(selected.project) ?? {count:0,topics:[]};
    if (selected.topic && !p.topics.some(g=>g.topic===selected.topic)) p.topics.push({...selected,count:0});
    projects.set(selected.project,p);
  }
  return Array.from(projects).sort(([a],[b])=>a.localeCompare(b));
}

// The same label may be available on multiple machines. Never pick a
// computer on that basis, even if only one of them is online right now.
export function projectTags(names: readonly string[]) {
  return [...new Set(names.filter(s=>/^[\p{L}\p{N}_][\p{L}\p{N}_.-]{0,59}$/u.test(s)))].sort((a,b)=>a.localeCompare(b));
}

export type Repository = {name:string; path:string};
// Git paths are resolved by the Hub. A connected computer may offer
// the same path or label without sharing any of its contents.
export function projectSources(choices: readonly {
  node:{local?:boolean; online:boolean; project_access?:string};
  ws:Repository & {worktree:boolean}; pending:boolean;
}[]) {
  const active = choices.filter(({node,ws,pending})=>node.online && node.project_access==="ready" && ws.path && !pending);
  const tags = projectTags(active.map(({ws})=>ws.name));
  const repositories = active.filter(({node,ws})=>node.local && ws.worktree && tags.includes(ws.name))
    .map(({ws})=>({name:ws.name,path:ws.path})).sort((a,b)=>a.name.localeCompare(b.name));
  return {tags,repositories};
}
