import assert from "node:assert/strict";
import test from "node:test";
import { createServer } from "vite";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { chooseTarget, deliverables, needsRetest, verification, emptyDemand, emptyProject, groups, initialSelection, lane, sameTarget, samples, validateBatch } from "../src/packages/managed/model.ts";

const day = 86400000;
const now = Date.UTC(2026,11,30);
const row = (id,days,state,extra) => ({id,created:now-days*day,state,...extra});
const ids = cards => cards.map(c=>c.id);

test("managed previews select only bound notes unless a project explicitly opts into its label", () => {
  const project = { ...emptyProject(), node:"one", workspace:"photos", path:"/photos" };
  const knowledge = [[{origin:"saved",id:"note"}, {origin:"workspace",id:"shared"}], [{origin:"linked",id:"doc"}], []];
  assert.deepEqual(initialSelection({project,knowledge}),[["shared"],[],[]]);
  project.select_library=true;
  assert.deepEqual(initialSelection({project,knowledge}),[["note","shared"],["doc"],[]]);
  assert.deepEqual(initialSelection({project,knowledge},[["shared"],["doc"]]),[["note"],[],[]]);
  assert.deepEqual(initialSelection({project,knowledge},[[],[]]),[["note","shared"],["doc"],[]]);
  const moved = chooseTarget(project,{node:"two",workspace:"photos",path:"/photos"},[]);
  assert.deepEqual(initialSelection({project:moved,knowledge}),[["shared"],[],[]]);
  assert.equal(initialSelection({project}),undefined);
});

test("a corrected report replaces all earlier sections but leaves the timeline intact",()=>{
  const steps=["A","B","updated"].map(output=>({kind:"execute",state:"passed",output}));
  assert.equal(deliverables({steps}).length,3);
  assert.deepEqual(deliverables({steps,report_from:2}).map(s=>s.output),["updated"]);
  assert.equal(steps[0].output,"A");
});

test("metrics count distinct jobs by submission window and only evidenced personal acceptances", () => {
  const rows = [
    row("done",0,"accepted",{agent_done:true,reviewed:true,accepted_at:now,repairs:2}),
    row("pending",1,"ready",{reviewed:true,agent_done:true}),
    row("old",12,"accepted",{accepted_at:now,approvals:2,superseded:"pending"}),
    row("blocked",3,"blocked",{interventions:3}),
    row("stale",7,"accepted",{accepted_at:now,interventions:1}),
    row("unknown",2,"accepted"),
    row("future",-1,"ready"),row("outside",30,"stopped"),
  ];
  const week=samples(rows,now,7);
  assert.deepEqual(ids(week.total),["done","pending","blocked","unknown"]);
  assert.deepEqual(ids(week.reviewed),["done","pending"]);
  assert.deepEqual(ids(week.done),["done","pending"]);
  assert.deepEqual(ids(week.accepted),["done"]);
  assert.deepEqual(ids(week.repairs),["done"]);
  assert.deepEqual(ids(week.blocked),["blocked"]);
  const month=samples(rows,now,30);
  assert.deepEqual(ids(month.automatic),["done"]);
  assert.deepEqual(ids(month.accepted),["done","old","stale"]);
  assert.deepEqual(ids(month.intervention),["old","blocked","stale"]);
  assert.ok(Object.values(samples([],now,30)).every(x=>!x.length));
});

test("urgent decisions come first and older schedules can be recovered from a metric",()=>{
  const rows=[
    row("past",3,"accepted",{superseded:"queued"}),
    row("queued",1,"running",{waiting:"offline"}),
    row("review",0,"ready"),row("run",1,"running"),
    row("decision",0,"running",{needs_approval:true,waiting:"approval"}),
  ];
  assert.equal(lane(rows[4]),"action");
  assert.deepEqual(groups(rows,false).map(([k,values])=>[k,...ids(values)]),[
    ["action","decision"],["ready","review"],["running","run"],["waiting","queued"],
  ]);
  assert.deepEqual(groups(rows,true).at(-1).map(x=>Array.isArray(x)?ids(x):x),["accepted",["past"]]);
});

test("changing workspace cannot transfer project, credentials, rules or role models",()=>{
  const a={node:"one",workspace:"photos",path:"/photos",worktree:true,workers:["agy","codex"],reviewers:["codex"]};
  const p={...chooseTarget(emptyProject(),a,[a]),id:"id",revision:1,name:"custom",worker:"agy",worker_model:"x",reviewer_model:"y",memory:"private",rules:{test:"proj-a"},check:"ci@1",binding:"old"};
  const report=chooseTarget(p,a,[a],"report");
  assert.equal(report.worker,"codex");
  assert.equal(report.worker_model,undefined);
  assert.equal(report.reviewer_model,"y");
  assert.equal(report.memory,"private");
  assert.equal(report.check,undefined);
  for (const edit of [{node:"two"},{path:"/moved"},{workspace:"renamed"},{worktree:false}]) {
    const b={...a,...edit};
    assert.equal(sameTarget(a,b),false);
    const selected=chooseTarget(p,b,[a,b]);
    assert.equal(selected.id,"");
    assert.equal(selected.revision,0);
    assert.equal(selected.memory,"");
    assert.equal(selected.rules.test,"");
    assert.equal(selected.worker_model,undefined);
    assert.equal(selected.binding,undefined);
    assert.equal(selected.check,undefined);
    assert.equal(selected.name,b.workspace);
  }
});

test("batches require explicit goals, acceptance criteria and bounded timing",()=>{
  const demand={...emptyDemand(),goal:"do it",criteria:"verify"};
  assert.equal(validateBatch([emptyDemand()]),"goal");
  assert.equal(validateBatch([{...demand,criteria:"  "}]),"criteria");
  assert.equal(validateBatch([]),"size");
  assert.equal(validateBatch(Array(9).fill(demand)),"size");
  assert.equal(validateBatch(Array(8).fill(demand)),"");
  for (const minutes of [4,1441,5.1,Number.NaN]) assert.equal(validateBatch([{...demand,minutes}]),"minutes");
  for (const interval of [4,43201,-1,Number.NaN]) assert.equal(validateBatch([{...demand,interval}]),"interval");
  for (const interval of [0,5,43200]) assert.equal(validateBatch([{...demand,interval}]),"");
});

test("managed details distinguish file coverage from counts and legacy reports", async context => {
  const server = await createServer({configFile:false,envFile:false,server:{middlewareMode:true,hmr:false,watch:null},
    optimizeDeps:{noDiscovery:true},esbuild:{jsx:"automatic"},appType:"custom"});
  context.after(() => server.close());
  const {Detail} = await server.ssrLoadModule("/src/packages/managed/Detail.tsx");
  const render = (scope, canManage=false, suite="pytest") => {
    const blocked = !!scope && scope!=="matched";
    const step = {kind:"control",title:"旧版回归对照",state:blocked?"failed":"passed",version:"v",output:"结果",
      observation:{suite,args:suite==="go"?["go","test","-v"]:["pytest","-v"],exit:1,total:3,failed:1,case_set:"digest",test_scope:scope}};
    const run = {...emptyDemand(),head:"v",project:emptyProject(),state:blocked?"blocked":"ready",current:1,
      steps:[{kind:"freeze",state:"passed",version:"v"},step],control_files:["test_change.py"]};
    return renderToStaticMarkup(createElement(Detail,{run,names:{computer:String,tool:String},canManage}));
  };
  assert.doesNotMatch(render(),/本次改动的测试文件中/);
  assert.doesNotMatch(render("matched"),/顶层测试函数/);
  assert.doesNotMatch(render(undefined,false,"go"),/顶层测试函数/);
  for (const canManage of [false,true]) {
    assert.match(render("matched",canManage,"go"),/已核对包名和改动的顶层测试函数/);
    assert.doesNotMatch(render("unrelated",canManage,"go"),/顶层测试函数|确认验收|同一命令在旧版/);
  }
  assert.match(render("matched"),/本次改动的测试文件中至少有一例失败/);
  for (const [scope,reason] of [["missing",/测试文件或用例未执行/],["unnamed",/缺少用例明细/],["unrelated",/失败只出现在其他测试中/]]) {
    assert.match(render(scope),reason);
    assert.match(render(scope,true),reason);
    assert.doesNotMatch(render(scope),/确认验收|同一命令在旧版/);
  }
});

test("a blocked local comparison offers a fresh pair only for different environments", () => {
  const test = {kind:"test",state:"passed",version:"v",observation:{runtime_id:"a"}};
  const control = {kind:"control",state:"failed",version:"v",observation:{runtime_id:"b"}};
  const r = {project:emptyProject(),state:"blocked",head:"v",steps:[test,control],current:1,control_files:["case.py"]};
  assert.equal(needsRetest(r),true);
  const detail = {...control,observation:{runtime_id:"b",environment:["TZ"],runtime_delta:["TZ"]}};
  assert.equal(needsRetest({...r,steps:[test,detail]}),true);
  assert.equal(needsRetest({...r,steps:[test,{...detail,observation:{...detail.observation,runtime_id:"a"}}]}),false);
  for (const changed of [{head:"old"},{reference:"existing"},{project:{...emptyProject(),check:"provider"}},
    {steps:[test,{...control,observation:test.observation}]},{current:0},{state:"running"},{control_files:[]}])
    assert.equal(needsRetest({...r,...changed}),false);
});

test("regression and lesson use only the latest frozen generation", () => {
  const step = (kind,output,state="passed") => ({kind,output,version:"v",state});
  const steps = [step("freeze","v"),step("test","stale"),step("control","stale"),step("review","stale"),
    step("execute","fix"),step("freeze","v"),step("test","new"),step("control","red"),
    step("review","retry","invalid"),{...step("review","review"),lesson:"boundary"}];
  assert.deepEqual(verification({head:"v",steps}).map(s=>s.output),["new","red","review"]);
  assert.equal(verification({head:"v",steps}).at(-1).lesson,"boundary");
  steps.push({...step("review","unchanged"),title:"兼容性复核",lesson:"preserve"});
  const repaired = verification({head:"v",steps});
  assert.deepEqual(repaired.map(s=>s.output),["new","red","review","unchanged"]);
  assert.equal(repaired.at(-1).title,"兼容性复核");
  assert.equal(repaired.at(-1).lesson,"preserve");
  assert.deepEqual(verification({head:"changed",steps}),[]);
  steps.push(step("freeze","v","failed"));
  assert.deepEqual(verification({head:"v",steps}),[]);
});
