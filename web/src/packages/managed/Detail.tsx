import { useRef, useState } from "react";
import { ArrowLeft, ArrowRight, Check, Circle, CircleCheck, CircleX, ExternalLink, FileDiff, Pause, Play, RotateCcw, Square } from "lucide-react";
import { tr } from "@life-agent/language/locale";
import { deliverables, needsRetest, verification, type Run, type Source, type Step } from "./model";
import { chip, stamp } from "./Board";
import { ProjectInfo, type Names } from "./Projects";
import { Knowledge } from "./Knowledge";

const stepLabel = (s: Step) => ({
  pending:tr("未开始"), running:tr("进行中"), passed:tr("已通过"), rejected:tr("已退回"),
  invalid:tr("格式未通过"), failed:tr("受阻"), stopped:tr("已停止"),
} as Record<string,string>)[s.state] || s.state;

function Patch({r, source}: {r: Run; source: Source}) {
  const [diff, set] = useState("");
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const load = async () => {
    lock(true);fail("");
    try { set((await source.diff(r.id,r.revision,r.head!)).diff); }
    catch(e){fail((e as Error).message);}
    finally{lock(false);}
  };
  return <>
    <button className="mg-link" disabled={busy} onClick={() => diff ? set("") : load()}>
      <FileDiff size={15}/>{diff ? tr("收起差异") : busy ? tr("正在读取…") : tr("查看代码差异")}</button>
    {error && <p role="alert">{error}</p>}
    {diff && <pre className="mg-diff" tabIndex={0}>{diff.split("\n").map((line, i) =>
      <span key={i} className={line.startsWith("+") ? "mg-added" : line.startsWith("-") ? "mg-removed" : ""}>{line + "\n"}</span>)}</pre>}
  </>;
}

function Evidence({r, source, canManage}: {r: Run; source: Source; canManage: boolean}) {
  const report = r.project.mode==="report";
  const results = deliverables(r);
  const evidence = verification(r);
  if (!r.head && !r.directory && !results.length) return null;
  return <section className="mg-result">
    <h3>{report ? tr("报告正文") : tr("本地候选")}</h3>
    {!report && <>
      <p className="mg-hint">{tr("隔离副本保留在执行电脑上。验收不会合入或推送。")}</p>
      <dl>
        <dt>{tr("目录")}</dt><dd><code>{r.directory}</code></dd>
        <dt>{tr("分支")}</dt><dd><code>{r.branch}</code></dd>
        <dt>{tr("基线")}</dt><dd><code>{r.base}</code></dd>
      </dl>
    </>}
    {r.head && <dl><dt>{report ? tr("报告摘要值") : tr("候选提交")}</dt><dd><code>{r.head}</code></dd></dl>}
    {r.head && !report && <>
      <pre className="mg-stat">{r.changes}</pre>
      {canManage && <Patch key={r.head} r={r} source={source}/>}
    </>}
    {results.map((s, i) => <details key={i} open={report || i===results.length-1}>
      <summary>{s.title}</summary><div className="mg-prose">{s.output}</div>
    </details>)}
    {r.head && evidence.map((s,i) => <details key={s.kind+i} open={s.state!=="passed" || r.state==="ready"}>
      <summary>{s.kind==="review" ? tr(s.title || "独立只读复核") : s.kind==="receipt" ? tr("平台回执") : s.kind==="control" ? tr("旧版回归对照") : tr("Agent 测试记录")} · {stepLabel(s)}</summary>
      {s.kind==="receipt" && <code>{r.project.check} · {s.operation}</code>}
      {s.observation && <p className="mg-hint">
        {s.observation.suite ? tr("{0} · 执行 {1} 例 · 失败 {2} · 退出码 {3}", s.observation.suite, s.observation.total, s.observation.failed, s.observation.exit) : tr("未识别完整测试摘要 · 退出码 {0}", s.observation.exit)}
        {!!s.observation.skipped && tr(" · 跳过或预期失败 {0}",s.observation.skipped)}
        {s.observation.suite==="go" && s.observation.test_scope==="matched" && tr(" · 已核对包名和改动的顶层测试函数")}
        {s.observation.test_scope==="missing" && tr(" · 有改动的测试文件或用例未执行")}
        {s.observation.test_scope==="unnamed" && tr(" · 缺少用例明细")}
        {s.observation.test_scope==="unrelated" && tr(" · 失败只出现在其他测试中")}
      </p>}
      {s.kind==="control" && s.state==="passed" && s.observation && <p className="mg-hint">
        {s.observation.test_scope==="matched" ? tr("同一命令在旧版失败，本次改动的测试文件中至少有一例失败。") : tr("同一命令在旧版出现预期失败。")}{" "}
        {s.observation.case_set ? tr("已核对用例名和跳过项。") : tr("已核对数量，未逐个核对用例名。")}{" "}
        {s.observation.runtime_id && tr("程序路径和已记录的测试设置一致。")}
      </p>}
      {!!s.observation?.environment?.length && <p className="mg-hint">
        {tr("测试环境")} · <code>{s.observation.environment.join(", ")}</code>
      </p>}
      <div className="mg-prose">{s.output}</div>
      {s.kind==="review" && s.lesson && s.state==="passed" && s===evidence[evidence.length-1] && <>
        <h4>{tr("项目经验")}</h4>
        <p className="mg-prose">{s.lesson}</p>
        {r.state==="ready" && <p className="mg-hint">{tr("验收时若已开启自动记忆，将按项目保存这条经验。")}</p>}
      </>}
    </details>)}
  </section>;
}

function Timeline({r, names, peek}: {r: Run; names: Names; peek: (id: string) => void}) {
  return <section className="mg-timeline">
    <h3>{tr("执行过程")}</h3>
    <ol>{r.steps.map((s,i) => {
      const now = i===r.current;
      const Icon = s.state==="passed" ? CircleCheck : ["failed","rejected","invalid"].includes(s.state) ? CircleX : Circle;
      return <li key={i} className={"mg-step " + s.state} aria-current={now ? "step" : undefined}>
        <Icon size={16} aria-hidden/>
        <div>
          <div className="mg-top">
            <strong>{s.kind==="review" ? tr(s.title) : s.title}</strong>
            <span className="mg-hint">{stepLabel(s)}</span>
          </div>
          <div className="mg-inline mg-hint">
            {s.runtime && <span>{names.tool(s.runtime)}</span>}
            {s.started && <span>{stamp(s.started)}{s.ended ? " – " + stamp(s.ended) : ""}</span>}
            {s.version && <code title={s.version}>{s.version.slice(0,10)}</code>}
            {s.task && <button className="mg-link" onClick={() => peek(s.task!)}>{now && r.needs_approval ? tr("处理审批") : tr("原任务")}<ExternalLink size={13}/></button>}
          </div>
          {(s.output || s.instruction || s.operation) && <details open={now || s.state==="rejected"}>
            <summary>{s.kind==="receipt" ? tr("核对回执") : tr("分工与结果")}</summary>
            {s.instruction && <p className="mg-prose">{s.instruction}</p>}
            {s.operation && <code>{s.operation}</code>}
            {s.output && <p className="mg-prose">{s.output}</p>}
          </details>}
        </div>
      </li>;
    })}</ol>
  </section>;
}

export function Detail({run:r, source, names, canManage, back, peek, open, refresh, changed, retryAsNew}: {
  run: Run; source: Source; names: Names; canManage: boolean; back: () => void;
  peek: (id: string) => void; open: (id: string) => void; refresh: () => void;
  changed: (r: Run) => void; retryAsNew?: () => void;
}) {
  const [busy, lock] = useState(false);
  const [error, fail] = useState("");
  const [feedback, update] = useState("");
  const [confirm, ask] = useState<{action:string;revision:number}>();
  const guard = useRef(false);
  const step = r.steps[r.current];
  const ready = r.state==="ready", blocked = r.state==="blocked", active = r.state==="running", paused=r.state==="paused";
  const canReturn = ready || (blocked && step?.kind!=="execute" && r.steps.some(s=>s.kind==="execute" && s.state==="passed"));
  const canStop = active || paused || blocked || ready;
  const retest = needsRetest(r);
  const command = async (action: string) => {
    if (guard.current) return;
    if (confirm && r.revision!==confirm.revision) {ask(undefined);fail(tr("作业已变化，请刷新后再操作"));refresh();return;}
    guard.current=true;lock(true);fail("");
    try {
      const next=await source.act(r.id, {action,revision:r.revision,version:r.head,feedback:["return","retry","retest"].includes(action)?feedback.trim():undefined});
      changed(next);ask(undefined);update("");
    } catch(e){fail((e as Error).message); refresh();}
    finally{guard.current=false;lock(false);}
  };
  const confirmLabel = confirm?.action==="stop" ? tr("确认停止") : confirm?.action==="return" ? tr("退回并重验") :
    confirm?.action==="retest" ? tr("重测候选和旧版") : tr("从此步重试");
  return <article className="mg-detail">
    <div className="mg-top"><button className="mg-link" onClick={back}><ArrowLeft size={15}/>{tr("返回看板")}</button>{chip(r)}</div>
    <h2>{r.title}</h2>
    <div className="mg-inline mg-hint"><span>{r.project.name} · {names.computer(r.project.node)}</span>
      <span>{tr("提交于 {0}",stamp(r.created))}</span>{r.accepted_at && <span>{tr("验收于 {0}",stamp(r.accepted_at))}</span>}
    </div>
    <div className="mg-brief">
      {r.title !== r.goal && <p className="mg-prose">{r.goal}</p>}
      <h4>{tr("验收标准")}</h4><p className="mg-prose">{r.criteria}</p>
      {r.reference && <p>{tr("测试单号")} · {r.reference}</p>}
      {!!r.knowledge?.length && <Knowledge items={r.knowledge} workspace={r.project.workspace}/>}
      <details><summary>{tr("本次使用的项目约定")} · {tr("第 {0} 版",r.project.revision)}</summary>
        <ProjectInfo p={r.project} names={names}/>
      </details>
    </div>
    {(active || paused || blocked || r.problem || r.waiting) && <section className="mg-info">
      {step && <strong>{step.title}</strong>}
      {r.problem && <p role="alert">{r.problem}</p>}
      {r.waiting && <p>{tr(r.waiting)}</p>}
      {r.needs_approval && step?.task && <button className="btn btn-primary" onClick={() => peek(step.task!)}>{canManage ? tr("查看原任务并处理审批") : tr("原任务")}</button>}
      {active && <p>{tr("等待或执行到 {0}",stamp(r.deadline))}{r.steps[r.current+1] && tr(" · 接下来{0}",r.steps[r.current+1].title)}</p>}
      {paused && <p>{tr("已发出的任务会继续，后面的步骤暂停。恢复后重新计算时限。")}</p>}
      {step?.next && active && <small>{tr("下次核对 {0}",stamp(step.next))}</small>}
    </section>}
    <div className="mg-inline mg-hint">
      <span>{tr("自动返工 {0} 次",r.repairs)}</span><span>{tr("人工退回 {0} 次",r.returns)}</span>
      <span>{tr("重试 {0} 次",r.retries)}</span><span>{tr("工具审批 {0} 次",r.approvals)}</span>
    </div>
    <Evidence r={r} source={source} canManage={canManage}/>
    {ready && <p className="mg-success"><CircleCheck size={16}/>{tr("同一版本已完成测试和独立复核，请核对后验收。")}</p>}
    {error && <p role="alert">{error}</p>}
    {canManage && !r.cancel_task && canStop && <div className="mg-actions">
      {confirm ? <div className="mg-confirm">
        {confirm.action==="stop" ? <p>{tr("停止本轮和后续执行，保留已发生的修改。停止请求不撤销外部操作，T3 还需在原线程确认。")}</p> :
          <label>{confirm.action==="return" ? tr("还需要改什么") : tr("核对原任务后补充说明")}
            <textarea autoFocus rows={3} maxLength={2000} value={feedback} onChange={e => update(e.target.value)}
              placeholder={confirm.action==="retest" ? tr("说明两边应使用的本地测试环境，请勿填写凭据") :
                confirm.action==="retry" ? tr("已完成了什么？怎样继续才不会重复操作？") : tr("写明反例或仍未达标的地方")}/>
          </label>}
        {confirm.action==="retry" && <p>{tr("请先排除原任务仍在执行。重试会从受阻步骤继续，并重新计算时限。")}</p>}
        {confirm.action==="retest" && <p>{tr("请先确认原测试已结束。小刺会核对当前提交，再按同一份说明重测候选和旧版。原记录保留，时限重新计算。")}</p>}
        <div className="mg-inline">
          <button className="btn btn-quiet" disabled={busy} onClick={() => ask(undefined)}>{tr("取消")}</button>
          <button className={confirm.action==="stop" ? "btn btn-danger" : "btn btn-primary"} disabled={busy || (confirm.action==="return" || confirm.action==="retest" || confirm.action==="retry" && !!step?.task && (step.kind==="execute" || step.kind==="control" || step.kind==="test" && r.project.mode==="git")) && !feedback.trim()}
            onClick={()=>command(confirm.action)}>{confirmLabel}</button>
        </div>
      </div> : <div className="mg-inline">
        {ready && <button className="btn btn-primary" disabled={busy} onClick={()=>command("accept")}><Check size={15}/>{tr("确认验收")}</button>}
        {blocked && <button className="btn btn-primary" disabled={busy} onClick={()=>ask({action:retest?"retest":"retry",revision:r.revision})}>{retest ? tr("重新对照") : tr("核对后重试")}</button>}
        {canReturn && <button className="btn btn-ghost" disabled={busy} onClick={()=>ask({action:"return",revision:r.revision})}><RotateCcw size={14}/>{tr("退回修改")}</button>}
        {active && <button className="btn btn-ghost" disabled={busy} onClick={()=>command("pause")}><Pause size={14}/>{tr("暂停后续步骤")}</button>}
        {paused && <button className="btn btn-primary" disabled={busy} onClick={()=>command("resume")}><Play size={14}/>{tr("继续执行")}</button>}
        <button className="btn btn-quiet" disabled={busy} onClick={()=>ask({action:"stop",revision:r.revision})}><Square size={13}/>{tr("停止作业")}</button>
      </div>}
    </div>}
    {!!r.interval && r.state!=="stopped" && <section className="mg-info">
      <h4>{tr("后续执行")}</h4>
      {r.superseded ? <button className="mg-link" onClick={()=>open(r.superseded!)}>{tr("查看下一轮")}<ArrowRight size={15}/></button> : <>
        <p>{r.schedule_paused ? tr("后续执行已暂停") : r.next_at ? tr("下次 {0}",stamp(r.next_at)) : tr("验收后每隔 {0} 分钟运行",r.interval)}</p>
        {canManage && <button className="mg-link" disabled={busy || !!confirm} onClick={()=>command(r.schedule_paused?"resume_schedule":"pause_schedule")}>
          {r.schedule_paused ? tr("恢复定期执行") : tr("暂停定期执行")}</button>}
      </>}
      {r.predecessor && <button className="mg-link" onClick={()=>open(r.predecessor!)}>{tr("查看上一轮")}</button>}
    </section>}
    {canManage && retryAsNew && (blocked || r.state==="stopped" || !!r.problem) &&
      <button className="mg-link" onClick={retryAsNew}>{tr("用最新项目另挂需求")}</button>}
    <Timeline r={r} names={names} peek={peek}/>
  </article>;
}
