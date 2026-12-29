import { useState } from "react";
import { Activity, ArrowRight, BadgeCheck, BookOpen, ChevronRight, CircleCheck, Clock3, FolderGit2, PauseCircle, Plus, ShieldAlert, Square, X } from "lucide-react";
import { tr, locale } from "@life-agent/language/locale";
import { groups, lane, samples, type Card, type Dashboard, type Lane, type Metric, type Project, type Run } from "./model";

export function stamp(time?: number) {
  return time ? new Date(time).toLocaleString(locale(), {month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit"}) : "—";
}
export function status(row: Card | Run) {
  if (row.needs_approval) return tr("待审批");
  switch (row.state) {
    case "ready": return tr("待验收");
    case "accepted": return tr("已验收");
    case "stopped": return tr("已停止");
    case "paused": return tr("已暂停");
    case "blocked": return tr("需要处理");
    default: return row.waiting ? tr("等待条件") : tr("自动推进中");
  }
}
export const modeLabel = (p: Project) => p.mode === "git" ? tr("隔离开发") : tr("只读报告");
export const chip = (r: Run) => <span className={"mg-chip mg-" + lane(r)}>{status(r)}</span>;

const laneLabel = (k: Lane) => ({
  action: tr("需要我"), ready: tr("待验收"), running: tr("自动推进"), waiting: tr("等待条件"),
  paused: tr("已暂停"), accepted: tr("已验收"), stopped: tr("已停止"),
})[k];
const laneIcon = {action: ShieldAlert, ready: BadgeCheck, running: Activity, waiting: Clock3, paused: PauseCircle, accepted: CircleCheck, stopped: Square};
const metricLabel = (key: Metric) => ({
  total: tr("提交需求"), done: tr("执行完成"), reviewed: tr("复核通过"), accepted: tr("本人验收"),
  automatic: tr("验收前无需介入"), repairs: tr("自动返工"), intervention: tr("需人介入"), blocked: tr("仍受阻"),
})[key];

function nextText(c: Card) {
  if (c.problem) return c.problem;
  if (c.waiting) return tr(c.waiting);
  if (c.state === "ready") return tr("核对成果和测试依据");
  if (c.schedule_paused && c.state === "accepted") return tr("已暂停下次执行");
  if (c.next_at) return tr("下次 {0}", stamp(c.next_at));
  if (c.state === "accepted") return tr("验收于 {0}", stamp(c.accepted_at));
  if (c.state === "stopped") return tr("保留已有记录");
  if (c.state === "paused") return tr("暂停在「{0}」", c.current ?? "");
  if (c.following) return tr("{0}，接下来{1}", c.current ?? "", c.following);
  return c.current;
}

export function Board({ data, selected, select, start, open, projects, manage }: {
  data: Dashboard; selected: string; select: (id: string) => void;
  start: (p: Project) => void; open: (id: string) => void; projects: () => void; manage: (p: Project) => void;
}) {
  const [days, setDays] = useState<7 | 30>(7);
  const [filter, setFilter] = useState<Metric>();
  const [history, showHistory] = useState(false);
  const [search, setSearch] = useState("");
  const active = data.projects.filter(p => !p.archived);
  const project = data.projects.find(p => p.id === selected);
  const rows = data.runs.filter(r => !selected || r.project_id === selected);
  const stats = samples(rows, data.as_of, days);
  const scoped = filter ? stats[filter] : rows;
  const query = search.trim().toLocaleLowerCase();
  const visible = groups(scoped.filter(c => !query || [c.title, c.project_name, c.current].join(" ").toLocaleLowerCase().includes(query)), history || !!filter || !!query);
  const metric = (key: Metric) => <button type="button" key={key} aria-pressed={filter === key}
    onClick={() => setFilter(filter === key ? undefined : key)}>
    <span>{metricLabel(key)}</span>
    <b>{key === "automatic" ? (stats.accepted.length ? stats.automatic.length + "/" + stats.accepted.length : "—") : stats[key].length}</b>
  </button>;
  if (!active.length && !data.runs.length) return <Welcome onAdd={projects} allowed={data.can_manage} memory={false}/>;
  return <>
    <div className="mg-top">
      <div className="mg-inline">
        <h2>{tr("托管作业")}</h2>
        {data.projects.length > 0 && <select aria-label={tr("按项目筛选")} value={selected} onChange={e => {select(e.target.value); setFilter(undefined);setSearch("");}}>
          <option value="">{tr("全部项目")}</option>
          {data.projects.map(p => <option key={p.id} value={p.id}>{p.name}{p.archived && tr("（已归档）")}</option>)}
        </select>}
      </div>
      <div className="mg-inline">
        <button className="btn btn-quiet" onClick={projects}><BookOpen size={15}/>{tr("项目记忆")}</button>
        {data.can_manage && active.length > 0 && (!selected || !!project) && !project?.archived && <button className="btn btn-primary"
          onClick={() => start(project || active[0])}><Plus size={16}/>{tr("挂需求")}</button>}
      </div>
    </div>
    {selected && !project && <p role="alert">{tr("找不到所选项目。")}
      <button className="mg-link" onClick={()=>select("")}>{tr("全部项目")}</button></p>}
    {project && <div className="mg-inline mg-hint">
      <span>{modeLabel(project)} · {project.workspace}</span>
      <button className="mg-link" onClick={() => manage(project)}>{tr("查看项目约定")}</button>
    </div>}
    {!!rows.length && <section className="mg-metrics" aria-label={tr("成果统计")}>
      <div className="mg-top">
        <h3>{tr("成果统计")}</h3>
        <div className="mg-period">{([7, 30] as const).map(d => <button key={d} aria-pressed={days === d} onClick={() => setDays(d)}>{tr("近 {0} 天", d)}</button>)}</div>
      </div>
      <div className="mg-counts">{(["total", "done", "reviewed", "accepted"] as const).map(metric)}</div>
      <div className="mg-extra">{(["automatic", "repairs", "intervention", "blocked"] as const).map(metric)}</div>
      <details className="mg-note"><summary>{tr("这些数字怎么算")}</summary>
        <p>{tr("按提交时间统计这一段内的需求。每次定期执行单独算一次，拆分、重试和返工不增加总数。点数字可看对应记录。")}</p>
        <p>{tr("执行完成只表示分工已经交回。复核通过还要求同一版本通过测试和只读复核，退回后重新计算。本人验收只统计你已确认的成果。")}</p>
        <p>{tr("验收前无需介入按已验收作业计算，排除出现工具审批或人工操作的作业。自动返工不算人工介入。没有验收样本时显示横线。")}</p>
      </details>
    </section>}
    {rows.length > 0 && <div className="mg-top mg-filters">
      {filter ? <button className="mg-reset" onClick={() => setFilter(undefined)}>
        {tr("近 {0} 天", days)} · {metricLabel(filter)} · {scoped.length}<X size={15} aria-label={tr("清除筛选")}/>
      </button> : <strong>{tr("流程看板")}</strong>}
      {rows.length > 5 && <input type="search" aria-label={tr("搜索作业")} placeholder={tr("搜索作业")} value={search} onChange={e => setSearch(e.target.value)}/>}
      {!filter && rows.some(r => r.superseded) && <label className="mg-toggle"><input type="checkbox" checked={history} onChange={e => showHistory(e.target.checked)}/>{tr("包括历史轮次")}</label>}
    </div>}
    {!visible.length && <div className="mg-empty">
      {rows.length ? tr("没有符合条件的作业") : tr("还没有需求。写下想要的结果和验收标准，团队会安排接下来的步骤。")}
      {(filter || query) && <button className="mg-link" onClick={() => {setSearch("");setFilter(undefined);}}>{tr("清除筛选")}</button>}
    </div>}
    {visible.map(([k, cards]) => {
      const Icon = laneIcon[k];
      return <section key={k} className={"mg-group mg-" + k}>
        <h3><Icon size={16} aria-hidden/>{laneLabel(k)} <span>{cards.length}</span></h3>
        {cards.map(c => <button key={c.id} className="mg-row" onClick={() => open(c.id)}>
          <span><strong>{c.title}</strong>
            <small>{!selected && c.project_name}{!selected && " · "}{stamp(c.updated)}
              {c.repairs > 0 && tr(" · 自动返工 {0} 次", c.repairs)}
              {c.returns > 0 && tr(" · 退回 {0} 次", c.returns)}</small>
          </span>
          <span className="mg-next">{nextText(c)}</span><ChevronRight size={16} aria-hidden/>
        </button>)}
      </section>;
    })}
  </>;
}

export function Welcome({onAdd, allowed, memory}: {onAdd: () => void; allowed: boolean; memory: boolean}) {
  return <section className="mg-welcome">
    <span className="mg-emblem"><FolderGit2 size={24}/></span>
    <h2>{memory ? tr("让 Agent 记住项目的做法") : tr("把一条需求交给 Agent 团队")}</h2>
    <p>{tr("选好项目，写下目标和验收标准。团队会拆分任务、执行、测试并独立复核。需要你决定或可以验收时，来这里查看。")}</p>
    {allowed && <button className="btn btn-primary" onClick={onAdd}>{memory ? tr("添加项目") : tr("去添加项目")}<ArrowRight size={16}/></button>}
  </section>;
}
