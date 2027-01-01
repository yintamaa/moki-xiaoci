import { useEffect, useState, type ComponentType } from "react";
import { Archive, ArrowLeft, ArrowRight, BookOpen, ChevronRight, Pencil, Plus, Settings2 } from "lucide-react";
import { tr } from "@life-agent/language/locale";
import { chooseTarget, emptyProject, sameTarget, type Choice, type Dashboard, type Project, type Source, type Target, type Rules } from "./model";
import { Welcome, modeLabel } from "./Board";

export type TargetPicker = ComponentType<{
  value: Target; busy: boolean; onSelect: (target: Target) => void; refresh: () => void;
}>;
export type Names = {computer: (name: string) => string; tool: (id: string) => string};
export const stages = () => ({
  plan: tr("需求拆分"), execute: tr("执行与返工"), test: tr("测试与核查"), review: tr("独立复核"),
});
const stageHints = () => ({
  plan: tr("先找出受影响的入口，为每一步写清楚产出。"),
  execute: tr("保留兼容性，先补回归用例，再修复问题。"),
  test: tr("例如运行 make test，列出失败用例、退出码和报告位置。缺少环境时停下说明。"),
  review: tr("检查重复提交、离线恢复和旧版本兼容，给出反例和依据。"),
});

function TestExamples({mode, fill}: {mode: Project["mode"]; fill: (value: string) => void}) {
  const examples = mode === "report" ? [
    [tr("核对报告来源"), tr("逐条对照原始资料，列出文件位置、日期和计算过程。区分事实、推断和缺失的依据。无法核实就停下说明。")],
  ] : [
    [tr("本地回归"), tr("从项目说明找到本次改动相关的测试命令。在候选目录执行，记录命令、退出码、通过与跳过数量。可复现的问题给出最小反例，依赖缺失时停下说明。")],
    [tr("内部测试平台"), tr("使用项目已授权的测试工具，按测试单号和完整候选提交查询。用本次测试操作编号防重。只在确定尚未提交、明确获准且平台能取到同一版代码时提测。记录单号、版本和结果。状态不明时停下，不重复提交。")],
  ];
  return <div className="mg-inline mg-examples"><small>{tr("填入示例后可修改")}</small>
    {examples.map(([name,value])=><button key={name} className="mg-link" onClick={()=>fill(value)}>{name}</button>)}
  </div>;
}

export function ProjectInfo({p, names}: {p: Project; names: Names}) {
  return <div className="mg-info">
    <strong>{p.name} · {tr("第 {0} 版",p.revision)}</strong>
    <p>{modeLabel(p)} · {names.computer(p.node)} / {p.workspace}</p>
    <code>{p.path}</code>
    <p>{tr("执行与测试")} · {names.tool(p.worker)} {p.worker_model}</p>
    <p>{tr("规划与复核")} · {names.tool(p.reviewer)} {p.reviewer_model}</p>
    {p.check && <p>{tr("平台回执")} · {p.check}</p>}
    {p.memory && <><h4>{tr("项目记忆")}</h4><p className="mg-prose">{p.memory}</p></>}
    {Object.entries(stages()).map(([key, label]) => p.rules[key as keyof Rules] &&
      <div key={key}><h4>{label}</h4><p className="mg-prose">{p.rules[key as keyof Rules]}</p></div>)}
  </div>;
}

export function Projects({data, names, edit, board, start, knowledgeHref}: {
  knowledgeHref?:(workspace:string)=>string;
  data: Dashboard; names: Names; edit: (p: Project) => void; board: (id?: string) => void; start: (p: Project) => void;
}) {
  const add = () => edit(data.targets.length === 1 ? chooseTarget(emptyProject(), data.targets[0], data.targets) : emptyProject());
  if (!data.projects.length) return <Welcome memory allowed={data.can_manage} onAdd={add}/>;
  const list = data.projects.map(p => {
    const rows = data.runs.filter(r => r.project_id === p.id && !r.superseded);
    const attention = rows.filter(r => r.needs_approval || ["blocked","ready"].includes(r.state));
    const available = data.targets.find(t => sameTarget(t, p));
    return <article className="mg-project" key={p.id}>
      <div className="mg-top"><h3><BookOpen size={17}/>{p.name}</h3>
        {data.can_manage && <button className="btn btn-quiet" onClick={() => edit(p)}>
          <Pencil size={14}/>{p.archived ? tr("恢复项目") : tr("编辑约定")}</button>}
      </div>
      <div className="mg-hint">{modeLabel(p)} · {names.computer(p.node)} / {p.workspace} · {names.tool(p.worker)}
        {!available && !p.archived && <span className="mg-alert"> · {tr("请核对电脑连接或项目位置")}</span>}
      </div>
      {p.memory && <p className="mg-sample">{p.memory}</p>}
      <details><summary>{tr("项目与节点配置")}</summary><ProjectInfo p={p} names={names}/></details>
      <div className="mg-top">
        <div className="mg-inline">
        {knowledgeHref && data.knowledge_preview && !available?.knowledge_unavailable && <a className="mg-link" href={knowledgeHref(p.workspace)}>{tr("查看项目知识")}<ChevronRight size={15}/></a>}
        <button className="mg-link" onClick={() => board(p.id)}>{tr("查看 {0} 条作业", rows.length)}
          {attention.length > 0 && tr(" · {0} 条等我处理",attention.length)}<ChevronRight size={15}/></button>
        </div>
        {data.can_manage && !p.archived && <button className="btn btn-primary" onClick={() => start(p)}><Plus size={15}/>{tr("挂需求")}</button>}
      </div>
    </article>;
  });
  return <>
    <div className="mg-top"><h2>{tr("项目记忆")}</h2><div className="mg-inline">
      <button className="btn btn-quiet" onClick={() => board()}>{tr("流程看板")}<ArrowRight size={15}/></button>
      {data.can_manage && <button className="btn btn-ghost" onClick={add}><Plus size={15}/>{tr("添加项目")}</button>}
    </div></div>
    <p className="mg-hint">{tr("每个项目保存自己的背景、工具和测试方法。修改只影响以后提交的需求。")}</p>
    {list.filter((_, i) => !data.projects[i].archived)}
    {data.projects.some(p => p.archived) && <details><summary>{tr("已归档的项目")}</summary>{list.filter((_, i) => data.projects[i].archived)}</details>}
  </>;
}

function ImportMemory({source, project, append}: {source: Source; project: string; append: (text: string) => void}) {
  const [entries, setEntries] = useState<{title: string; body: string}[]>();
  const [loading, setLoading] = useState(false);
  const [error, fail] = useState("");
  return <div className="mg-note">
    <button className="mg-link" disabled={loading} onClick={async () => {
      if (entries) { setEntries(undefined);return; }
      fail("");setLoading(true);
      try {setEntries(await source.memories(project));}
      catch(e){fail((e as Error).message);}
      finally {setLoading(false);}
    }}>{entries ? tr("收起记忆") : tr("从同名项目记忆中选取")}</button>
    {error && <span role="alert">{error}</span>}
    {entries && (!entries.length ? <p>{tr("没有找到限定在「{0}」的手动记忆。也可以直接填写项目背景。",project)}</p> :
      <><p>{tr("只复制你选中的文字，之后的修改不会互相同步。")}</p>
        {entries.map((m,i) => <details key={i}><summary>{m.title}</summary><p className="mg-prose">{m.body}</p>
          <button className="btn btn-ghost" onClick={() => {append(m.title + "\n" + m.body);setEntries(undefined);}}>{tr("加入项目记忆")}</button></details>)}</>)}
  </div>;
}

export function ProjectEditor({initial, data, names, picker: Picker, source, refresh, saved, close, offline}: {
  initial: Project; data: Dashboard; names: Names; picker: TargetPicker; source: Source; offline: boolean;
  refresh: () => void; saved: (p: Project) => void; close: () => void;
}) {
  const [p, set] = useState(initial);
  const [busy, lock] = useState(false);
  const [archive, confirm] = useState(false);
  const [error, fail] = useState("");
  const [pending, switchTo] = useState<Target>();
  const [key, setKey] = useState(() => source.key());
  const [checked, checkedAs] = useState<{project: Project; base: string}>();
  const [checking, checkingNow] = useState(false);
  const update = (patch: Partial<Project>) => { set(prev => ({...prev, ...patch})); fail(""); };
  function choose(t: Target) {
    if (p.path && !sameTarget(p,t)) setKey(source.key());
    set(chooseTarget(p,t,data.targets));
    switchTo(undefined);
    confirm(false);
    fail("");
  }
  const target = data.targets.find(t => sameTarget(t,p));
  const workers = (p.mode === "git" ? target?.workers : target?.reviewers) ?? [];
  const checks = target?.checks.filter(v => !v.worker || v.worker === p.worker) ?? [];
  useEffect(() => {
    if (target && !p.worker && !p.reviewer) set(prev => chooseTarget(prev,target,[target]));
  }, [target,p.worker,p.reviewer]);
  const save = async (archived = false) => {
    if (busy || offline || pending) return;
    fail("");lock(true);
    try { saved(await source.save({...p, archived},key)); }
    catch(e){ fail((e as Error).message); }
    finally{ lock(false); }
  };
  const check = async () => {
    if (busy || offline || pending) return;
    fail("");lock(true);checkingNow(true);checkedAs(undefined);
    try {checkedAs({project:p, ...await source.check(p)});}
    catch(e){fail((e as Error).message);}
    finally {lock(false);checkingNow(false);}
  };
  const ready = !offline && !pending && !!target && workers.includes(p.worker) && target.reviewers.includes(p.reviewer)
    && !!p.name.trim() && (!p.check || checks.some(c => c.provider === p.check));
  return <section className="mg-editor">
    <div className="mg-top"><button className="mg-link" disabled={busy} onClick={close}><ArrowLeft size={15}/>{tr("全部项目")}</button>
      <h2>{p.archived ? tr("恢复项目") : p.id ? tr("编辑项目") : tr("添加项目")}</h2>
    </div>
    <fieldset disabled={busy}>
      <div className="mg-field">
        <strong>{tr("执行电脑与项目目录")}</strong>
        <Picker value={p} busy={busy} onSelect={t => {
          if (p.path && !sameTarget(p,t) && (p.id || p.memory || p.select_library || Object.values(p.rules).some(Boolean) || p.check || p.name!==p.workspace)) switchTo(t);
          else choose(t);
        }} refresh={refresh}/>
        {pending && <div className="mg-confirm">
          <p>{tr("切换目录会新建项目，清空当前表单的记忆和节点规则。已保存的项目和作业不会变化。")}</p>
          <code>{names.computer(pending.node)} · {pending.path}</code>
          <div className="mg-inline">
            <button className="btn btn-quiet" onClick={()=>switchTo(undefined)}>{tr("取消")}</button>
            <button className="btn btn-ghost" onClick={()=>choose(pending)}>{tr("切换并新建")}</button>
          </div>
        </div>}
        {p.path && <code>{names.computer(p.node)} · {p.path}</code>}
        {p.path && !target && <p role="alert">{tr("此目录暂不可用，请刷新或重新选择。")}</p>}
      </div>
      <label>{tr("项目名称")}<input value={p.name} maxLength={80} onChange={e => update({name:e.target.value})} placeholder={tr("例如相册工具")}/></label>
      <label>{tr("项目记忆")}<textarea rows={4} value={p.memory} maxLength={8000} onChange={e => update({memory:e.target.value})}
        placeholder={tr("这个项目解决什么问题？哪些做法需要保留？请勿填写密钥或登录信息。")}/></label>
      {p.workspace && <ImportMemory key={JSON.stringify([p.node,p.workspace,p.path])} source={source} project={p.workspace}
        append={text => update({memory:[p.memory,text].filter(Boolean).join("\n\n")})}/>}
      {target?.knowledge_unavailable && <small>{tr("工作区名称无法用作知识标签。可将必要的背景写入项目记忆。")}</small>}
      {p.workspace && data.knowledge_preview && !target?.knowledge_unavailable && <label className="mg-check">
        <input type="checkbox" checked={!!p.select_library} onChange={e => update({select_library:e.target.checked})}/>
        <span>{tr("预选知识库中 #{0} 的相关资料",p.workspace)}
          <small>{tr("包括同名标签下的手写知识和外部资料。请确认它们属于这个项目。每次提交前都能取消勾选。")}</small>
        </span>
      </label>}
      <div className="mg-field">
        <strong>{tr("交付方式")}</strong>
        <div className="mg-modes">{(["git","report"] as const).map(mode =>
          <button key={mode} aria-pressed={p.mode===mode} onClick={() => set(chooseTarget(p,p,data.targets,mode))}>
            <b>{mode === "git" ? tr("隔离开发") : tr("只读报告")}</b>
            <small>{mode === "git" ? tr("从 Git 最新提交创建独立副本，保留本地候选，不推送。") : tr("阅读当前目录，直接交付报告，所有步骤只读。")}</small>
          </button>)}</div>
      </div>
      {target && <Roles p={p} target={target} workers={workers} update={update} names={names}/>}
      <div className="mg-field">
        <h3><Settings2 size={16}/>{tr("测试流程")}</h3>
        <textarea aria-label={tr("测试流程")} value={p.rules.test} rows={3} maxLength={3000} placeholder={p.mode === "git" ? stageHints().test : tr("报告要核对哪些来源和数值？")}
          onChange={e => update({rules:{...p.rules,test:e.target.value}})}/>
        {!p.rules.test.trim() && <TestExamples mode={p.mode} fill={test=>update({rules:{...p.rules,test}})}/>}
        <small>{tr("留空时由 Agent 按验收标准选择检查方式，必须记录依据。")}</small>
        {p.mode==="git" && !p.check && <small>{tr("修复缺陷时，工作台会用同一组本地测试对照候选和旧实现。平台提测不会重复发起。")}</small>}
        {p.mode === "git" && <label>{tr("额外核对平台回执")}
          <select value={p.check || ""} onChange={e => update({check:e.target.value,binding:undefined})}>
            <option value="">{tr("仅使用 Agent 测试记录")}</option>
            {p.check && !checks.some(g => g.provider === p.check) && <option disabled value={p.check}>{p.check} · {tr("不可用")}</option>}
            {checks.map((g,i) => <option key={i} value={g.provider}>{g.provider} · {g.connection} / {g.project}</option>)}
          </select></label>}
        {p.mode === "git" && <details className="mg-note">
          <summary>{tr("怎样接入内部测试平台")}</summary>
          <p>{tr("先在上方说明测试命令、环境和通过标准。要让平台单独核对结果，可在 Hub 的 workflow_grants 授权 test.verify@1 只读插件。绑定名如下。")}</p>
          {target && <code>managed/{target.node}/{target.workspace}</code>}
          <p>{tr("配置后在这里选择插件。平台只采纳对应操作编号和同一提交的结果。接入示例见仓库 docs/managed-tests.md。")}</p>
          <p>{tr("插件只核对结果。内部系统需要先能取得当前候选提交，不能用主线测试代替。")}</p>
        </details>}
      </div>
      <details className="mg-more"><summary>{tr("定制拆分、执行和复核")}</summary>
        {(["plan","execute","review"] as const).map(k => <label key={k}>{stages()[k]}<textarea rows={3} maxLength={3000} value={p.rules[k]}
          onChange={e => update({rules:{...p.rules,[k]:e.target.value}})} placeholder={stageHints()[k]}/></label>)}
        <small>{tr("节点说明不能替代权限或验收证据。")}</small>
      </details>
    </fieldset>
    {p.id && <p className="mg-hint">{tr("保存后，运行中的需求仍使用原约定。已验收的定期作业不会按新约定自动启动。")}</p>}
    {checked?.project===p && ready && <p className="mg-info" role="status">
      {tr("当前目录、工具授权和所选插件已核对。未启动 Agent 或执行测试。")}
      {checked.base && <> {tr("基线提交")} <code>{checked.base}</code></>}
    </p>}
    {error && <p role="alert">{error}</p>}
    {archive ? <div className="mg-confirm">
      <p>{tr("归档后无法再挂新需求，已有作业保留，正在执行的步骤不会停止。")}</p>
      <button className="btn btn-quiet" onClick={() => confirm(false)}>{tr("取消")}</button>
      <button className="btn btn-danger" disabled={busy || offline || !!pending} onClick={() => save(true)}>{tr("确认归档")}</button>
    </div> : <div className="mg-top mg-foot">
      {p.id && !p.archived && <button className="btn btn-quiet" disabled={busy || offline || !!pending} onClick={() => confirm(true)}><Archive size={15}/>{tr("归档")}</button>}
      <div className="mg-inline">
        <button className="btn btn-ghost" disabled={busy || !ready} onClick={check}>{checking ? tr("正在核对…") : tr("检查配置")}</button>
        <button className="btn btn-primary" disabled={busy || !ready} onClick={() => save()}>{busy && !checking ? tr("保存中…") : tr("保存项目")}</button>
      </div>
    </div>}
  </section>;
}

function Roles({p, target, workers, update, names}: {p: Project; target: Choice; workers: string[]; update: (patch: Partial<Project>) => void; names: Names}) {
  return <>
    <div className="mg-columns">
      <label>{tr("执行与测试")}<select value={p.worker} onChange={e => update({worker:e.target.value,worker_model:"",check:undefined})}>
        {!workers.includes(p.worker) && <option value={p.worker}>{p.worker || tr("暂无可用工具")}</option>}
        {workers.map(w => <option key={w} value={w}>{names.tool(w)}</option>)}</select></label>
      <label>{tr("规划与复核")}<select value={p.reviewer} onChange={e => update({reviewer:e.target.value,reviewer_model:""})}>
        {!target.reviewers.includes(p.reviewer) && <option value={p.reviewer}>{p.reviewer || tr("暂无只读工具")}</option>}
        {target.reviewers.map(w => <option key={w} value={w}>{names.tool(w)}</option>)}</select></label>
    </div>
    {(!workers.includes(p.worker) || !target.reviewers.includes(p.reviewer)) ?
      <p role="alert">{tr("工具不可用。请在此电脑的项目设置中启用可执行工具，并至少启用一种支持只读复核的工具。")}</p> :
      <small>{tr("规划和复核在独立的只读会话中进行，可以和执行者使用同一工具。")}</small>}
    <details className="mg-more"><summary>{tr("指定模型（可选）")}</summary>
      <div className="mg-columns">{(["worker_model","reviewer_model"] as const).map(k =>
        <label key={k}>{k==="worker_model"?tr("执行模型 ID"):tr("复核模型 ID")}<input value={p[k] ?? ""} maxLength={128}
        placeholder={tr("沿用节点默认模型")} onChange={e => update({[k]:e.target.value.trim()})}/></label>)}</div>
    </details>
  </>;
}
