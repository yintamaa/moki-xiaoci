import { useEffect, useRef, useState } from "react";
import { ArrowLeft, CircleCheck, Plus, Trash2 } from "lucide-react";
import { tr } from "@life-agent/language/locale";
import { emptyDemand, initialSelection, validateBatch, type Card, type Demand, type Preview, type Project, type Source } from "./model";
import { Knowledge } from "./Knowledge";
import { ProjectInfo, type Names } from "./Projects";
import { modeLabel } from "./Board";

export type Draft = {demands: Demand[]; omitted?: string[][]; attempt?: {key: string; fingerprint: string; revision: number; selected?: string[][]}};
export type Drafts = {load: (id: string) => Draft | undefined; save: (id: string, value?: Draft) => void};

export function Compose({project: p, options, names, source, drafts, close, change, sent, knowledge, unavailable, knowledgeHref}: {
  project: Project; options: Project[]; names: Names; source: Source; drafts: Drafts;
  close: () => void; change: (p: Project) => void; sent: (cards: Card[]) => void;
  knowledge?: boolean; unavailable?: boolean; knowledgeHref?:(workspace:string)=>string;
}) {
  const [revision] = useState(p.revision);
  const [draft, set] = useState<Draft>(() => drafts.load(p.id) ?? {demands:[emptyDemand()]});
  const [preview, show] = useState<Preview>();
  const [selected, select] = useState<string[][] | undefined>(draft.attempt?.selected);
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const guard = useRef(false);
  const top = useRef<HTMLDivElement>(null);
  const { demands, attempt } = draft;
  const changed = !options.some(o => o.id === p.id && o.revision === revision);
  function keep(next: Draft) {
    const value = {omitted:draft.omitted, ...next};
    set(value); drafts.save(p.id, value); fail("");
  }
  function choose(index: number, ids: string[]) {
    if (!selected) return;
    const omitted = demands.map((_,i) => draft.omitted?.[i] ?? []);
    omitted[index] = [...omitted[index], ...selected[index]].filter(id=>!ids.includes(id));
    keep({demands, omitted});
    select(selected.map((prev,i)=>i===index ? ids : prev));
  }
  function patch(i: number, edit: Partial<Demand>) {
    keep({demands: demands.map((d,k) => k === i ? {...d, ...edit} : d)});
  }
  useEffect(() => { top.current?.scrollIntoView({block:"start"}); }, [preview]);
  const send = async (start: boolean) => {
    if (guard.current) return;
    const issue = validateBatch(demands);
    if (issue) {
      fail(({goal:tr("请填写每一条需求"),criteria:tr("请给每条需求写明验收标准"),minutes:tr("每轮时限应为 5 到 1440 分钟"),
        interval:tr("重复间隔应为 5 到 43200 分钟"),size:tr("每次可以提交 1 到 8 条需求")})[issue]); return;
    }
    guard.current=true;lock(true);fail("");
    try {
      const batch = {project_id:p.id,revision:p.revision,demands};
      if (!start) {
        const v = await source.preview({...batch, with_knowledge: knowledge || undefined});
        if (knowledge && v.knowledge?.length !== demands.length) throw new Error(tr("未能核对项目知识，请重新预览。"));
        select(initialSelection(v, draft.omitted));
        show(v);
        return;
      }
      // Keep the exact user-confirmed request identity through a reload,
      // even if the response is lost or the project was subsequently edited.
      const op = attempt ?? {key:source.key(), fingerprint:preview!.fingerprint, revision:p.revision, selected};
      keep({demands,attempt:op});
      const cards = await source.start({...batch, revision:op.revision, fingerprint:op.fingerprint,
        with_knowledge: op.selected ? true : undefined, selected:op.selected}, op.key);
      if (cards.length!==demands.length) throw new Error(tr("未收到整批作业的确认，请核对看板。"));
      drafts.save(p.id,undefined);
      sent(cards);
    } catch (e) {
      if (start && source.needsPreview?.(e)) {
        keep({demands});
        show(undefined);
      }
      fail(tr((e as Error).message));
    } finally { guard.current=false;lock(false); }
  };
  return <section className="mg-editor">
    <div className="mg-top" ref={top}>
      <button className="mg-link" disabled={busy} onClick={close}><ArrowLeft size={16}/>{tr("返回")}</button>
      <h2>{preview ? tr("确认托管范围") : tr("挂需求")}</h2>
    </div>
    {changed && <p role="alert">{tr("项目约定已更新。请先核对看板，再用最新项目重新预览。")}</p>}
    {attempt && !busy && <div className="mg-confirm">
      <p>{tr("上次提交的结果还没确认。用原编号重试会取回已有作业，尚未提交的需求会按原预览启动。")}</p>
      <div className="mg-inline">
        <button className="btn btn-primary" onClick={() => send(true)}>{tr("用原编号重试")}</button>
        <button className="btn btn-quiet" onClick={() => {keep({demands});show(undefined);}}>{tr("已核对看板，重新编辑")}</button>
      </div>
    </div>}
    <fieldset disabled={busy || !!attempt}>
      {!preview ? <>
        <label>{tr("选择项目")}<select value={p.id} onChange={e => {const next=options.find(o=>o.id===e.target.value);if(next)change(next);}}>
          {options.map(item => <option key={item.id} value={item.id}>{item.name} · {item.workspace}</option>)}
        </select></label>
        <small>{modeLabel(p)} · {names.computer(p.node)} · {names.tool(p.worker)} / {names.tool(p.reviewer)}</small>
        <small>{unavailable ? tr("工作区名称无法用作知识标签。可将必要的背景写入项目记忆。") :
          knowledge ? tr("预览时，会按每条需求和验收标准查找项目知识。") : tr("当前工作台不支持自动查找知识，仍会使用已保存的项目记忆。")}</small>
        {demands.map((d,i) => <section key={i} className="mg-demand">
          <div className="mg-top"><h3>{tr("需求 {0}",i+1)}</h3>
            {demands.length > 1 && <button className="btn btn-quiet" onClick={() => {
              select(selected?.filter((_,k) => k!==i));
              keep({demands:demands.filter((_,k) => k!==i), omitted:draft.omitted?.filter((_,k) => k!==i)});
            }}><Trash2 size={14}/>{tr("移除")}</button>}
          </div>
          <label>{tr("要完成什么")}<textarea rows={3} maxLength={8000} value={d.goal} onChange={e => patch(i,{goal:e.target.value})}
            placeholder={p.mode==="git" ? tr("例如检查导入同名照片是否会覆盖旧文件，能复现就修复并补回归测试。") : tr("例如梳理这个项目当前的发布步骤，标注尚缺的条件。")}/></label>
          <label>{tr("怎样算通过")}<textarea rows={2} maxLength={4000} value={d.criteria} onChange={e => patch(i,{criteria:e.target.value})}
            placeholder={p.mode==="git" ? tr("例如连续导入三张同名照片都能保留，已有测试全部通过。") : tr("例如每一步附文件位置和依据，无法确定的地方明确列出。")}/></label>
          {p.check && <label>{tr("测试单号（如有）")}<input maxLength={200} value={d.reference||""} onChange={e => patch(i,{reference:e.target.value})}/></label>}
          <details className="mg-more"><summary>{tr("时限 {0} 分钟", d.minutes)} · {d.interval ? tr("验收后每隔 {0} 分钟运行", d.interval) : tr("只执行一次")}</summary>
            <div className="mg-columns">
              <label>{tr("每轮时限（分钟）")}<input type="number" inputMode="numeric" min={5} max={1440} value={d.minutes || ""} onChange={e=>patch(i,{minutes:Number(e.target.value)})}/></label>
              <label>{tr("执行频率")}<select value={d.interval || 0} onChange={e=>patch(i,{interval:Number(e.target.value)})}>
                <option value={0}>{tr("只执行一次")}</option><option value={60}>{tr("验收后 1 小时")}</option>
                <option value={1440}>{tr("验收后 1 天")}</option><option value={10080}>{tr("验收后 1 周")}</option>
              </select></label>
            </div>
            <small>{tr("时限包括排队和等待。重复作业要等你验收后才开始计时，可随时暂停后续执行。")}</small>
          </details>
        </section>)}
        {demands.length < 8 && <button className="mg-link" onClick={() => keep({demands:[...demands,emptyDemand()]})}><Plus size={16}/>{tr("再挂一条需求")}</button>}
      </> : <>
        <ProjectInfo p={preview.project} names={names}/>
        {preview.base && <p>{tr("基线提交")} <code>{preview.base}</code></p>}
        <p>{tr("每条需求独立运行，最多自动拆成 {0} 步，发现问题后最多自动返工 {1} 次。",preview.max_items,preview.max_repairs)}</p>
        {p.mode==="git" && !p.check && <small>{tr("本地修复经复核退回后，重测通过还会单独检查旧版原本正常的行为。")}</small>}
        <small>{p.mode==="git" ? tr("每条需求使用单独的本地副本，不包含未提交的更改。各副本不会自动合并。") : tr("报告只读当前工作区。回答和引用保存在本次作业里。")}</small>
        {p.mode==="git" && <small>{tr("副本隔离代码改动。工具仍沿用执行电脑上的访问权限和审批设置。")}</small>}
        {preview.knowledge?.some(items => items.length) && <small>{tr("勾选的摘录会保存在作业中。重复作业遇到引用变化会暂停。")}</small>}
        {knowledgeHref && !unavailable && preview.knowledge?.every(items => !items.length) &&
          <small><a className="mg-link" href={knowledgeHref(p.workspace)}>{tr("查看项目知识")}</a> · {tr("可给资料加上 #{0} 标签，再重新预览。", p.workspace)}</small>}
        {preview.demands.map((d,i) => <div className="mg-demand" key={i}>
          <h3>{tr("需求 {0}",i+1)}</h3>
          <p className="mg-prose">{d.goal}</p><h4>{tr("验收标准")}</h4><p className="mg-prose">{d.criteria}</p>
          {d.reference && <p>{tr("测试单号")} · {d.reference}</p>}
          {preview.knowledge && selected && <Knowledge items={preview.knowledge[i]} selected={selected[i]} workspace={preview.project.workspace}
            change={ids=>choose(i,ids)}/>}
          <small>{tr("时限 {0} 分钟",d.minutes)} · {d.interval ? tr("验收后每隔 {0} 分钟运行", d.interval) : tr("只执行一次")}</small>
        </div>)}
        <div className="mg-info">{tr("提交后即使离开页面也会继续。请保持 Hub 和执行电脑在线。需要审批时会等待你，全部检查通过后仍由你验收。")}</div>
      </>}
    </fieldset>
    {error && <p role="alert">{error}</p>}
    {(!attempt || busy) && <div className="mg-top mg-foot">
      <button className="btn btn-quiet" disabled={busy} onClick={() => {if(preview){show(undefined);fail("");}else{close();}}}>{preview ? tr("返回修改") : tr("稍后再填")}</button>
      <button className="btn btn-primary" disabled={busy || changed} onClick={() => send(!!preview)}>
        {preview && <CircleCheck size={16}/>}{busy ? tr("正在核对…") : preview ? tr("确认托管 {0} 条需求",demands.length) : tr("预览托管范围")}
      </button>
    </div>}
  </section>;
}
