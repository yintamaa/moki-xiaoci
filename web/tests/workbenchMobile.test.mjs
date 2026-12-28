import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { phoneTransport } from "../src/packages/phone/index.ts";
import { confirmedResult, needsTurnNotice, unconfirmedTurn } from "../src/packages/session-sync/index.ts";

async function server(t) {
  const v = await createServer({configFile:false,envFile:false,server:{middlewareMode:true,hmr:false,watch:null},
    optimizeDeps:{noDiscovery:true}, esbuild:{jsx:"automatic"}, appType:"custom"});
  t.after(() => v.close());
  return v;
}

test("待发和撤回的文字预先提供状态区，操作按钮独立供手机访问", async t => {
  const v = await server(t);
  const { DeliveryNotice } = await v.ssrLoadModule("/src/packages/composer/DeliveryNotice.tsx");
  const render = message => renderToStaticMarkup(createElement(DeliveryNotice, {message}, createElement("button",null,"核对撤回")));
  const empty = render(undefined);
  assert.match(empty, /role="status" aria-atomic="true"><\/span>/);
  assert.doesNotMatch(empty, /<button/);
  assert.match(render("撤回未确认"), /role="status" aria-atomic="true">撤回未确认<\/span><button>核对撤回<\/button>/);
});

test("发送和停止共用一个主按钮，停止不提交表单，也不继承空草稿的禁用状态", async t => {
  const v = await server(t);
  const { TurnButton } = await v.ssrLoadModule("/src/packages/composer/TurnStop.tsx");
  const render = props => renderToStaticMarkup(createElement(TurnButton, props));
  assert.match(render({}), /type="submit".*aria-label="发送"/);
  assert.match(render({ onSend() {} }), /type="button".*aria-label="发送"/);
  for (const [kind, name] of Object.entries({turn:"停止本轮", queue:"取消排队", wait:"停止等待", request:"请求停止"})) {
    const stop = { kind, onStop() {} };
    const html = render({ stop, disabled: true });
    assert.equal(html.match(/<button/g)?.length, 1);
    assert.match(html, /type="button"/);
    assert.ok(html.includes(`aria-label="${name}"`));
    assert.doesNotMatch(html, /发送|disabled|type="submit"/);
    assert.match(html, /aria-keyshortcuts="Escape"/);
    if (kind !== "turn") assert.ok(html.includes(">" + name + "<"));
    const waiting = render({ stop: { ...stop, disabled: true, shortcut: false } });
    assert.match(waiting, /disabled=""/);
    assert.doesNotMatch(waiting, /Escape|Esc/);
  }
});

test("停止失败区分明确拒绝和回执未知，保留服务端给出的恢复方式", async t => {
  const v = await server(t);
  const { ApiError, stopFailure } = await v.ssrLoadModule("/src/api.ts");
  const conflict = new ApiError(409, "轮次已变化，请刷新");
  assert.equal(stopFailure(conflict), conflict);
  assert.match(stopFailure(new ApiError(401, "401")).message, /重新连接/);
  assert.match(stopFailure(new ApiError(403, "403")).message, /无权停止/);
  for (const failure of [new TypeError("Failed to fetch"), new Error("network offline"), new ApiError(502, "502")]) {
    assert.match(stopFailure(failure).message, /未确认.*查看本轮状态/);
  }
});

test("旧会话链接需要核对工作台，短暂离线仍可保留已加载的会话", async t => {
  const v = await server(t);
  const { ApiError, taskReadIssue } = await v.ssrLoadModule("/src/api.ts");
  const issue = taskReadIssue(new ApiError(404, "not found"));
  assert.equal(issue.hide, true);
  assert.match(issue.message, /核对工作台.*已移除/);
  for (const status of [401, 403]) {
    const denied = taskReadIssue(new ApiError(status, "private error"));
    assert.equal(denied.hide, true);
    assert.doesNotMatch(denied.message, /private error/);
  }
  assert.equal(taskReadIssue(new TypeError("Failed to fetch")).hide, false);
  const offline = taskReadIssue(new ApiError(503, "503"));
  assert.equal(offline.hide, false);
  assert.match(offline.message, /检查工作台连接/);
});

test("执行电脑重连未确认完成时，新旧记录都给出完整的核对提示和原电脑", async t => {
  const v = await server(t);
  const { EventView } = await v.ssrLoadModule("/src/components/TaskDetail.tsx");
  const task = { node:"书房", workspace:"同名项目", runtime:"codex" };
  const render = (text, input) => renderToStaticMarkup(createElement(EventView, {
    task, ev:{ type:"state", at:"2026-12-28T00:00:00Z", payload:{ text, input } },
  }));
  for (const detail of [
    "节点重连后未找到运行中的任务，也没有收到结束回执，请检查已有产物后决定是否重试",
    "执行电脑已重连，无法确认这轮任务是否完成。请先核对结果，再决定是否重试。",
  ]) {
    assert.equal(unconfirmedTurn("failed", detail), true);
    const body = render("failed", detail);
    assert.match(body, /role="status".*结果待核对.*书房 · 同名项目 · Codex.*先核对结果，再决定是否重试/s);
    assert.match(body, /执行电脑的项目目录.*对应平台/);
    assert.doesNotMatch(body, /tl-state-label|节点|<button|<a /);
    assert.doesNotMatch(render("running", detail), /结果待核对/);
  }
  assert.match(render("failed", "磁盘空间不足"), /运行失败.*磁盘空间不足/);
  assert.doesNotMatch(render("failed", "磁盘空间不足"), /结果待核对/);
});

test("本轮记录暂时未到时保留核对提示，补齐后只留原记录，不被前一次中断掩盖", () => {
  const task = {status:"failed",error:"执行电脑已重连，无法确认这轮任务是否完成。请先核对结果，再决定是否重试。"};
  const interrupted = {type:"state",payload:{text:"failed",input:"节点重连后未找到运行中的任务，也没有收到结束回执，请检查已有产物后决定是否重试"}};
  const request = {type:"user",payload:{text:"继续"}};
  assert.equal(needsTurnNotice(task, []), true);
  assert.equal(needsTurnNotice(task, [request, interrupted]), false);
  assert.equal(needsTurnNotice(task, [request, interrupted, request]), true);
  assert.equal(needsTurnNotice(task, [request, interrupted, request, interrupted]), false);
  assert.equal(needsTurnNotice({...task, status:"idle"}, []), false);
  assert.equal(needsTurnNotice({...task, error:"磁盘空间不足"}, []), false);
});

test("本轮断线时不把上轮答复当作当前可发送的回复", () => {
  const event = (type, text) => ({ type, payload:{ text } });
  const old = [event("user","第一轮"),event("result","旧答复"),event("state","idle")];
  const next = [...old, event("user","再来一次")];
  const previous = {status:"idle",result:"旧答复"};
  assert.equal(confirmedResult(previous, old),true);
  for (const status of ["idle","done","failed","cancelled","running","queued","waiting_approval"]) {
    assert.equal(confirmedResult({...previous,status},next),false);
    assert.equal(confirmedResult({...previous,status},[...next,event("state","failed")]),false);
  }
  assert.equal(confirmedResult(previous,[...next,event("result","新答复")]),false);
  assert.equal(confirmedResult(previous,[...next,{type:"result",payload:{text:"旧答复",is_error:true}}]),false);
  assert.equal(confirmedResult({status:"idle",result:"新答复"},[...next,event("result","新答复"),event("state","idle")]),true);
});

test("审批事件本身不能证明仍在等待，只有当前决定列表可以启用操作", async t => {
  const v = await server(t);
  const { ApprovalCard } = await v.ssrLoadModule("/src/components/TaskDetail.tsx");
  const ev = { payload: { id:"one", tool:"Bash", input:"echo example" } };
  const show = approval => renderToStaticMarkup(createElement(ApprovalCard, { ev, approval, onDecided:assert.fail }));
  assert.match(show(), /审批状态未确认/);
  assert.doesNotMatch(show(), /等待审批|btn-allow/);
  const row = { id:"one", task_id:"t1", status:"pending", expires_at:new Date(Date.now() + 90000).toISOString() };
  assert.match(show(row), /等待审批.*btn-allow/s);
  assert.doesNotMatch(show({ ...row, status:"denied" }), /等待审批|btn-allow/);
});

test("两台电脑上同名项目的审批回执分开核对，不把命令和会话预览带进提示", async t => {
  const v = await server(t);
  const { useDecisions } = await v.ssrLoadModule("/src/components/useDecisions.tsx");
  function Inbox() {
    const inbox = useDecisions();
    if (!inbox.checks) {
      for (const node of ["书房电脑", "笔记本"]) {
        inbox.finish({ id:node, task_id:"private-" + node, task_title:"不可展示的标题", node,
          workspace:"sample", status:"pending", tool:"Bash", input:"private-preview" });
      }
    }
    if (inbox.checks) assert.equal(inbox.checks, 2);
    return inbox.notices(assert.fail, assert.fail);
  }
  const html = renderToStaticMarkup(createElement(Inbox));
  assert.match(html, /1\. 书房电脑 · sample · Bash/);
  assert.match(html, /2\. 笔记本 · sample · Bash/);
  assert.equal(html.match(/重新读取/g)?.length, 2);
  assert.equal(html.match(/查看会话/g)?.length, 2);
  assert.doesNotMatch(html, /private-|不可展示|btn-allow/);
});

test("丢失回执后只统计原会话待核对的审批，其他待办单独显示", async t => {
  const v = await server(t);
  const { useDecisions, decisionAttention } = await v.ssrLoadModule("/src/components/useDecisions.tsx");
  assert.equal(decisionAttention(0, 1), "");
  function Inbox() {
    const inbox = useDecisions("current");
    if (!inbox.checks) {
      const one = { id:"one", task_id:"current", tool:"Bash" };
      inbox.finish(one, { conflict:"pending" });
      inbox.finish({ ...one, id:"two", task_id:"other" });
      inbox.finish(one);
    }
    return decisionAttention(inbox.checks, 2);
  }
  assert.equal(renderToStaticMarkup(createElement(Inbox)), "1 项审批待核对，另有 2 件待处理");
  assert.equal(decisionAttention(1, 0), "1 项审批待核对");
});

test("五个工具入口的草稿都能从普通入口找回，列表不暴露正文或本机目录", async t => {
  const v = await server(t);
  const { drafts } = await v.ssrLoadModule("/src/lib/useSessionDraft.ts");
  const { newDraftKey, useNewDrafts } = await v.ssrLoadModule("/src/lib/useTaskDraft.ts");
  const { RUNTIME_LABEL } = await v.ssrLoadModule("/src/lib/task.ts");
  const tools = Object.keys(RUNTIME_LABEL);
  for (const runtime of tools) {
    const key = newDraftKey(runtime);
    drafts.replace(key, drafts.read(key), { text:"private", fields:{runtime, target:"node\0project", path:"/hidden"} });
  }
  let list;
  function Picker() { list = useNewDrafts(); return null; }
  renderToStaticMarkup(createElement(Picker));
  assert.deepEqual(list.map(item => item.href), [...tools].reverse().map(tool => "#/new?tool=" + tool));
  assert.doesNotMatch(JSON.stringify(list), /private|hidden/);
  assert(list.every(item => item.label.includes("project")));
});

test("发送未确认时复用操作号，明确拒绝或更改目标后换号，只在成功后清稿", async t => {
  const v = await server(t);
  const { ApiError } = await v.ssrLoadModule("/src/api.ts");
  const { useTaskDraft } = await v.ssrLoadModule("/src/lib/useTaskDraft.ts");
  let current;
  function Form() { current = useTaskDraft("new:"); return null; }
  function open() {
    renderToStaticMarkup(createElement(Form));
    return current;
  }
  open().edit("sample", { model:"one" });
  const keys = [];
  const reject = async status => {
    await open().send(async key => { keys.push(key); throw new ApiError(status, String(status)); }, assert.fail);
    assert.equal(open().text, "sample");
  };
  await reject(502);
  assert.match(open().error, /会话可能已创建/);
  await reject(408);
  await reject(409);
  await reject(403);
  assert.equal(new Set(keys).size, 1);
  await reject(502);
  assert.notEqual(keys[4], keys[0]);
  open().edit("sample", { model:"two" });
  await open().send(async key => { keys.push(key); return "created"; }, result => assert.equal(result, "created"));
  assert.notEqual(keys[4], keys[5]);
  assert.equal(open().text, "");
  assert.equal(open().error, "");
});

test("模型目录控制等级，切换后不会把原模型的档位当作受支持", async t => {
  const v = await server(t);
  const { effortOptions, effortName, EffortPicker, catalogForRuntime } = await v.ssrLoadModule("/src/packages/model-picker/index.tsx");
  const catalog = {runtime:"codex", default:"one", can_effort:true, effort:"high",
    models:[{id:"one",efforts:["low","high","ultra","persistent","high"]},{id:"two",efforts:["low"]}]};
  assert.deepEqual(effortOptions(catalog).levels,["low","high","ultra","persistent"]);
  assert.deepEqual(effortOptions(catalog,"two"),{levels:["low"],defaultLevel:""});
  const fallback = { ...catalog, effort: "unavailable", models: [{...catalog.models[0], default_effort:"low"}] };
  assert.equal(effortOptions(fallback).defaultLevel,"low");
  assert.equal(effortOptions({...fallback,effort:"high"}).defaultLevel,"high");
  assert.equal(effortName("persistent"),"持续");
  assert.equal(effortName("future"),"future");
  const html = renderToStaticMarkup(createElement(EffortPicker,{catalog,model:"two",value:"ultra",onChange(){}}));
  assert.match(html,/aria-label="思考等级，超高（请重选）"/);
  const pick = value => renderToStaticMarkup(createElement(EffortPicker,{catalog,value,onChange(){}}));
  assert.match(pick("low"), /aria-label="思考等级，低"/);
  assert.match(pick(""), /aria-label="思考等级，默认（高）"/);
  assert.match(pick(""), /aria-haspopup="dialog"/);
  assert.doesNotMatch(pick("low"), /<select|low/);
  assert.match(html,/请重选/);
  assert.doesNotMatch(html,/persistent/);
  assert.equal(catalogForRuntime("codex", catalog), catalog);
  assert.equal(catalogForRuntime("claude-code", catalog), undefined);
  for (const runtime of ["t3","traecli"]) {
    assert.equal(catalogForRuntime(runtime, catalog), undefined);
    const legacy = catalogForRuntime(runtime, {...catalog, runtime:undefined, workspace_effort:"high"});
    assert.deepEqual(effortOptions(legacy).levels, []);
    const text = renderToStaticMarkup(createElement(EffortPicker,{catalog:legacy,value:"high",onChange(){}}));
    assert.match(text,/原工具管理/);
    assert.doesNotMatch(text,/<select|aria-haspopup|工作台默认|思考 ·/);
  }
});

test("模型菜单按名称和 ID 搜索，跟随默认和明确选择相同模型仍可区分", async t => {
  const v = await server(t);
  const { modelOptions, ModelMenu, EffortMenu } = await v.ssrLoadModule("/src/packages/model-picker/index.tsx");
  const { filterChoices } = await v.ssrLoadModule("/src/packages/model-picker/ChoiceMenu.tsx");
  const catalog = { default:"a/v1", models:[
    {id:"a/v1", name:"Long Model · A"}, {id:"b/v2", name:"Long Model · B"}, {id:"other"}
  ]};
  const { choices } = modelOptions(catalog);
  assert.deepEqual(filterChoices(choices, "  LONG  /v2 ").map(item => item.value), ["b/v2"]);
  assert.deepEqual(filterChoices(choices, "a/v1").map(item => item.value), ["a/v1"]);
  assert.deepEqual(filterChoices(choices, "默认").map(item => item.value), [""]);
  assert.equal(filterChoices(choices, "  ").length, 4);
  assert.deepEqual(filterChoices(choices, "unknown"), []);
  const render = (value, manual = false) => renderToStaticMarkup(createElement(ModelMenu, {
    catalog, value, manual, onChange(){}, onCustom(){},
  }));
  assert.match(render(""), /模型，跟随默认，Long Model · A/);
  assert.match(render("a/v1"), />Long Model · A</);
  assert.doesNotMatch(render("a/v1"), /跟随默认|model-badge/);
  assert.match(render("other"), /模型，other/);
  assert.match(render("my-id",true), /模型，my-id/);
  const pending = renderToStaticMarkup(createElement(EffortMenu, {
    pending:true, disabled:true, levels:["low"], value:"low", onChange(){},
  }));
  assert.match(pending, /思考等级，待应用 低/);
  assert.match(pending, /disabled/);
  assert.doesNotMatch(pending, /默认/);
});

test("输入模型 ID 时回车不提交外层消息，保留输入法确认", async t => {
  const v = await server(t);
  const { ModelIdInput } = await v.ssrLoadModule("/src/packages/model-picker/index.tsx");
  const changes = [];
  const input = ModelIdInput({ value: "", onChange: value => changes.push(value) });
  input.props.onChange({ target: { value: "  custom/model  " } });
  assert.deepEqual(changes, ["custom/model"]);
  const prevented = [];
  for (const [key, isComposing] of [["Enter",true], ["Enter",false], ["Tab",false]]) {
    input.props.onKeyDown({ key, nativeEvent: { isComposing }, preventDefault: () => prevented.push([key,isComposing]) });
  }
  assert.deepEqual(prevented, [["Enter",false]]);
});

test("工作台只显示真实动态，待处理优先，手动和自动任务可区分", async t => {
  const v=await server(t);
  const { orderedActivity, filterActivity, ActivityInbox }=await v.ssrLoadModule("/src/packages/inbox/activity.tsx");
  const { workMessages }=await v.ssrLoadModule("/src/lib/workMessages.ts");
  const now="2026-12-20T12:21:23Z", earlier="2026-12-20T12:00:00Z";
  const task={runtime:"codex",status:"idle",updated_at:now};
  const rows=workMessages([{...task,id:"empty"},{...task,id:"ok",result:"real reply"},
    {...task,id:"err",status:"failed",error:"stopped",automatic:true,updated_at:earlier},
    {...task,id:"pending",pending_approvals:1}],[
      {state:"stopped",id:"hidden",node:"old",last_text:"ignore",runtime:"agy"},
      {state:"needs",id:"q",node:"dev",title:"Question",runtime:"codex",updated_at:now}]);
  const list=orderedActivity([...rows,...rows]);
  assert.equal(list.length,4);
  assert.equal(list.at(-1).id,"ok");
  assert.equal(filterActivity(list,"action","",new Set()).length,3);
  assert.deepEqual(filterActivity(list,"automatic","",new Set()).map(x=>x.id),["err"]);
  assert.equal(filterActivity(list,"all","question",new Set())[0].id,"x:dev:q");
  assert.equal(filterActivity(list,"new","",new Set([JSON.stringify(["ok","reply",now])])).length,3);
  const render=(items,state="ok")=>renderToStaticMarkup(createElement(ActivityInbox,{items,state,onOpen(){},onRefresh(){},onCreate(){}}));
  assert.match(render([]),/新建会话/);
  assert.match(render(rows,"error"),/重试/);
  assert.match(render(rows,"error"),/real reply/);
  assert.doesNotMatch(render(rows),/ignore/);
});

test("会话动态按原电脑区分同名会话，掉线和核对时不把旧进度显示成正在执行", async t => {
  const v = await server(t);
  const { ActivityInbox, filterActivity } = await v.ssrLoadModule("/src/packages/inbox/activity.tsx");
  const { workMessages } = await v.ssrLoadModule("/src/lib/workMessages.ts");
  const { computerNames } = await v.ssrLoadModule("/src/packages/workspace-picker/computer.ts");
  const { computerProgress } = await v.ssrLoadModule("/src/packages/workspace-picker/progress.ts");
  const at = "2026-12-20T10:00:00Z";
  const task = { title:"同一个标题", runtime:"codex", workspace:"sample", updated_at:at, status:"running", activity:"两小时前开始读取" };
  const laptop = { name:"node-7f33beef", paired:true, display_name:"笔记本", online:false };
  const load = (node, extra = []) => {
    const computers = [{ name:"local", workspace_host:true, online:true }, node];
    const name = computerNames(computers);
    return workMessages([{ ...task, id:"a", node:"local" }, { ...task, id:"b", node:node.name }, ...extra],
      [{ state:"working", id:"window", node:node.name, where:"终端", runtime:"agy", updated_at:at, activity:"旧终端活动" }],
      name, computerProgress(computers, name));
  };
  const render = items => renderToStaticMarkup(createElement(ActivityInbox, {items, state:"ok", onOpen(){}, onRefresh(){}, onCreate(){}}));
  const match = (rows, term) => filterActivity(rows,"all",term,new Set()).map(row => row.id);
  const rows = load(laptop);
  const longName = "共享工作台长名称验收用的书房电脑";
  for (const suffix of ["甲", "乙"]) {
    const display_name = longName + suffix;
    const offlineRows = load({ ...laptop, display_name });
    const page = render(offlineRows.slice(1));
    assert.ok(page.includes(display_name + " · Codex · sample"));
    assert.ok(page.includes("「" + display_name + "」未连接"));
    assert.equal(page.match(/class="activity-item with-delay"/g)?.length, 2);
  }
  assert.deepEqual(match(rows,"主电脑"), ["a"]);
  assert.deepEqual(match(rows,"笔记本"), ["b","x:node-7f33beef:window"]);
  assert.deepEqual(match(rows,"进行中"), ["a"]);
  assert.deepEqual(match(rows,"等待连接"), ["b","x:node-7f33beef:window"]);
  assert.match(render(rows.slice(1)), /「笔记本」未连接/);
  assert.doesNotMatch(render(rows.slice(1)), /进行中|旧终端活动|两小时前开始读取|node-7f33beef/);
  const syncing = load({ ...laptop, online:true, syncing_tasks:true });
  assert.match(render(syncing.slice(1)), /核对进度中/);
  assert.match(render(syncing.slice(1)), /activity-item with-delay/);
  assert.doesNotMatch(render(syncing.slice(1)), /进行中|等待连接|旧终端活动/);
  const seen = new Set(rows.map(row => JSON.stringify([row.id,row.kind,row.time])));
  assert.deepEqual(filterActivity(syncing,"new","",seen), []);
  const restored = load({ ...laptop, online:true, display_name:"书房" });
  assert.doesNotMatch(render(restored), /activity-item with-delay/);
  assert.deepEqual(match(restored,"笔记本"), []);
  assert.match(render(restored.slice(1)), /两小时前开始读取/);
  assert.match(render(restored), /旧终端活动/);
  const hidden = load({ ...laptop, display_name:"" });
  assert.match(render(hidden), /电脑 7F33/);
  assert.doesNotMatch(render(hidden), /笔记本/);
  const details = load(laptop, [
    { ...task, id:"approve", node:laptop.name, status:"waiting_approval", pending_approvals:1 },
    { ...task, id:"finished", node:laptop.name, status:"idle", result:"已经完成的答复" },
  ]);
  assert.deepEqual(filterActivity(details,"action","",seen).map(row => row.id), ["approve"]);
  assert.match(render(details.slice(2,3)), /待审批/);
  assert.match(render(details.slice(2,3)), /「笔记本」未连接/);
  assert.match(render(details.slice(2,3)), /activity-item with-delay/);
  assert.match(render(details.slice(3,4)), /已经完成的答复/);
  assert.doesNotMatch(render(details.slice(3,4)), /等待连接|未连接|with-delay/);
  const uncertain = load(laptop, [
    { ...task, id:"unknown", node:laptop.name, status:"failed",
      error:"节点重连后未找到运行中的任务，也没有收到结束回执，请检查已有产物后决定是否重试" },
    { ...task, id:"failure", node:laptop.name, status:"failed", error:"构建未通过" },
  ]).slice(2,4);
  assert.deepEqual(match(uncertain,"结果待核对"), ["unknown"]);
  assert.deepEqual(match(uncertain,"执行失败"), ["failure"]);
  assert.deepEqual(filterActivity(uncertain,"action","",seen).map(row => row.id), ["unknown","failure"]);
  const prior = new Set([JSON.stringify(["unknown","failed",at])]);
  assert.deepEqual(filterActivity(uncertain,"new","",prior).map(row => row.id), ["failure"]);
  assert.match(render(uncertain.slice(0,1)), /请先核对结果，再决定是否重试。/);
  assert.match(render(uncertain.slice(0,1)), /activity-item with-delay/);
  assert.doesNotMatch(render(uncertain.slice(1)), /activity-item with-delay/);
  assert.doesNotMatch(render(uncertain.slice(0,1)), /执行失败|节点重连后未找到/);
});

test("手机消息区分未开启、等待首条、权限不足和状态读取失败", async t => {
  const v = await server(t);
  const { awaitingFirstMessage, ReceiverHelp } = await v.ssrLoadModule("/src/packages/inbox/receiver.tsx");
  const sources = [{id:"sms", platform:"sms", state:"connecting"}, {id:"mail", platform:"mail", state:"ok"}];
  assert.equal(awaitingFirstMessage(sources, []), false);
  assert.equal(awaitingFirstMessage(sources, ["sms"]), true);
  assert.equal(awaitingFirstMessage(sources, ["missing"]), false);
  assert.equal(awaitingFirstMessage([{...sources[0], counts:{all:1}}], []), false);
  const render = (platform, info) => renderToStaticMarkup(createElement(ReceiverHelp,
    { platform, info, settings:"#/settings?section=receiver", phone:"life-agent://phone/settings", retry(){} }));
  assert.match(render("android", {ingest:false}),/电脑未开启/);
  assert.doesNotMatch(render("android", {ingest:false}),/href/);
  for (const info of [{ingest:false, manage:true}, {ingest:false, pairing:true}]) {
    assert.match(render("web", info),/section=receiver/);
  }
  assert.match(render("android", {ingest:true}),/打开手机设置/);
  assert.match(render("ios", {ingest:true}),/iOS 无法读取/);
  assert.doesNotMatch(render("ios", {ingest:true}),/打开手机设置/);
  assert.match(render("android", null),/重试/);
  assert.doesNotMatch(render("android", null),/未开启/);
});

test("iOS 原生请求带租约并区分 GET 与写入，绝不向跨域目标发送", async () => {
  const calls=[];
  const port={ios:true,postMessage(s){ const m=JSON.parse(s);calls.push(m);port.onmessage({data:JSON.stringify({id:m.id,status:200,body:"{}"})}); }};
  const send=phoneTransport(port);
  await send("/api/outside/n/thread/native?effort=1",{method:"GET",headers:{"X-Outside-Lease":"lease"}});
  assert.equal(calls[0].headers["x-outside-lease"],"lease");
  await send("/api/outside/n/thread/control",{method:"POST",body:"{}",headers:{"Idempotency-Key":"move"}});
  assert.equal(calls[1].headers["idempotency-key"],"move");
  for(const path of ["//other/api", "/api/test#frag", "https://untrusted.invalid/api/", "/api/\\x"])
    await assert.rejects(send(path,{method:"GET"}));
  assert.equal(calls.length,2);
});

test("工作台默认只跟随受支持的档位，另选等级时不显示错误的来源", async t => {
  const v = await server(t);
  const { effortOptions, EffortPicker } = await v.ssrLoadModule("/src/packages/model-picker/index.tsx");
  const catalog = { runtime:"codex", default:"one", can_effort:true, effort:"medium", workspace_effort:"high",
    models:[{id:"one",efforts:["medium","high"]}, {id:"two",efforts:["low","high"]},
      {id:"three",efforts:["low"],default_effort:"low"}] };
  const render = (model, value="") => renderToStaticMarkup(createElement(EffortPicker,{catalog, model, value, onChange(){}}));
  assert.equal(effortOptions(catalog).defaultLevel,"high");
  assert.equal(effortOptions(catalog,"two").defaultLevel,"high");
  assert.match(render("one"),/思考等级，工作台默认（高）/);
  assert.match(render("three"),/思考等级，默认（低）/);
  assert.match(render("three"),/当前模型不支持工作台默认/);
  assert.doesNotMatch(render("three","low"),/工作台默认/);
  assert.doesNotMatch(render("unknown"),/工作台默认（高）/);
  assert.equal(effortOptions({...catalog,workspace_effort:""}).defaultLevel,"medium");
  for (const runtime of ["agy","claude-code"]) {
    assert.equal(effortOptions({runtime,can_effort:true,workspace_effort:"max"}).defaultLevel,"max");
  }
});

test("工作台设置的表单可清除显式默认值，提交不包含其他分组", async t => {
  const v=await server(t);
  const { ConfigForm, changes }=await v.ssrLoadModule("/src/packages/preferences/index.tsx");
  const fields=[{key:"reasoning.codex", group:"reasoning", kind:"choice", label:"Codex", value:"high", options:["","high"]},
    {key:"triage.vip", group:"triage", kind:"list",label:"联系人",value:""}];
  const snapshot={version:"1",fields}, draft={"reasoning.codex":"", "triage.vip":"未提交"};
  const html=renderToStaticMarkup(createElement(ConfigForm,{
    editor:{snapshot,draft,review:[]},
    groups:[{id:"reasoning",title:"默认思考等级",hint:"",optionLabel:v=>v || "跟随工具默认"}]}));
  assert.match(html,/<select/);
  assert.match(html,/<option value="" selected="">跟随工具默认/);
  assert.match(html,/1 项未保存/);
  assert.doesNotMatch(html,/待重启|联系人|未提交/);
  assert.deepEqual(changes(snapshot,draft,"reasoning"),{version:"1", values:{"reasoning.codex":""}});
});

test("两端写入默认等级时保留版本、管理标记和清空请求", async () => {
  for (const ios of [true,false]) {
    const calls=[];
    const port={ios,postMessage(raw){const msg=JSON.parse(raw);calls.push(msg);port.onmessage({data:JSON.stringify({id:msg.id,status:200,body:"{}"})});}};
    const send=phoneTransport(port);
    const body=JSON.stringify({version:"v1",values:{"reasoning.codex":""}});
    await send("/api/settings",{method:"POST",body,headers:{"X-Lifeagent-Admin":"1"}});
    assert.equal(calls[0].headers["x-lifeagent-admin"],"1");
    assert.equal(calls[0].body,body);
  }
});

test("手机会话首屏直接浏览，按当前状态展示动态摘要，不展开搜索和筛选", async t => {
  const v = await server(t);
  const { SearchModal } = await v.ssrLoadModule("/src/components/SearchModal.tsx");
  const { useSessions } = await v.ssrLoadModule("/src/components/useSessions.ts");
  const { RUNTIME_LABEL } = await v.ssrLoadModule("/src/lib/task.ts");
  const updated_at = new Date().toISOString();
  const tasks = Object.keys(RUNTIME_LABEL).map((runtime, i) => ({
    runtime, updated_at, node: "dev", workspace: "site", id: runtime, session_id: runtime, title: "任务-" + i,
    status: ["running", "waiting_approval", "failed", "idle", "idle"][i], activity: "当前进度-" + i,
    result: i === 3 ? "最新回复" : i === 4 ? "" : "上一轮回复", error: i === 2 ? "本轮出错" : "",
  }));
  function Picker({ position, compactSessions }) {
    const sessions = useSessions(tasks, [], {}, [], { value: { groupSize: 8, compactSessions } });
    return createElement(SearchModal, { sessions, inline: true, mode: "最近", position });
  }
  const render = props => renderToStaticMarkup(createElement(Picker, props));
  const page = render({});
  assert.match(page, /aria-label="会话动态"/);
  assert.match(page, /aria-label="新建会话"/);
  assert.match(page, /aria-label="搜索会话" aria-expanded="false"/);
  assert.match(page, /aria-label="筛选会话" aria-haspopup="dialog" aria-expanded="false"/);
  assert.doesNotMatch(page, /type="search"|session-display-panel|session-filters|session-target|上一轮回复/);
  assert.equal(page.match(/class="activity-kind"/g)?.length, tasks.length);
  assert.equal(page.match(/class="activity-summary"/g)?.length, 4);
  for (const text of ["当前进度-0", "当前进度-1", "本轮出错", "最新回复", ...Object.values(RUNTIME_LABEL)]) {
    assert.ok(page.includes(text), text);
  }
  const dense = render({ compactSessions: true });
  assert.doesNotMatch(dense, /activity-summary|最新回复/);
  assert.equal(dense.match(/session-row dense/g)?.length, tasks.length);
  const restored = render({ position: { query: "任务-3", filter: "最近" } });
  assert.match(restored, /type="search".*value="任务-3"/);
  assert.match(restored, /搜正文.*搜索消息/);
  assert.match(restored, /最新回复/);
  assert.doesNotMatch(restored, /autoFocus|autofocus|本轮出错/);
  const empty = render({ position: { filter: "已隐藏", searching: true } });
  assert.match(empty, /已隐藏 · 清除筛选条件/);
  assert.match(empty, /没有匹配的会话/);
  assert.doesNotMatch(empty, /没有可选会话/);
});

test("手机会话共用项目菜单，收起时不展示其他目录或唤起键盘", async t => {
  const v = await server(t);
  const { SearchModal } = await v.ssrLoadModule("/src/components/SearchModal.tsx");
  const { useSessions } = await v.ssrLoadModule("/src/components/useSessions.ts");
  const tasks = ["小刺", "文档", "官网"].map((workspace, i) => ({
    workspace, runtime: "codex", node: "dev", id: String(i), session_id: String(i), title: "会话 " + i,
    status: "idle", updated_at: new Date(Date.now() - i * 60000).toISOString(),
  }));
  function Picker({ count, filter }) {
    const sessions = useSessions(tasks.slice(0, count), [], {}, [], { value: { groupSize: 8 } });
    return createElement(SearchModal, { sessions, inline: true, mode: filter });
  }
  const render = (count, filter = "最近") => renderToStaticMarkup(createElement(Picker, { count, filter }));
  assert.doesNotMatch(render(1), /按项目筛选/);
  assert.doesNotMatch(render(2), /aria-label="选择项目"/);
  const page = render(3);
  assert.match(page, /按项目筛选.*全部项目.*小刺.*文档.*aria-label="选择项目"[^>]*aria-haspopup="dialog" aria-expanded="false".*session-results/);
  assert.doesNotMatch(page, /<select|type="search"|工作区 官网/);
  assert.doesNotMatch(render(3, "历史"), /按项目筛选|选择项目/);
});

test("任务与审批按实际节点能力显示生效状态和恢复入口", async t => {
  const v=await server(t);
  const { ConfigForm }=await v.ssrLoadModule("/src/packages/preferences/index.tsx");
  const render=(live,pending)=>{
    const field={key:"node.max_concurrent", group:"node", kind:"limit", label:"同时运行的任务数", value:"2",live,pending};
    return renderToStaticMarkup(createElement(ConfigForm,{
      editor:{snapshot:{version:"1",fields:[field]},draft:{},review:[]},
      groups:[{id:"node",title:"任务与审批",hint:""}]}));
  };
  assert.doesNotMatch(render(true,false),/待重启|待应用|重新读取/);
  const pending=render(true,true);
  assert.match(pending,/待应用/);
  assert.match(pending,/节点尚未确认生效/);
  assert.match(pending,/重新读取/);
  assert.doesNotMatch(pending,/重启/);
  const legacy=render(undefined,true);
  assert.match(legacy,/待重启/);
  assert.doesNotMatch(legacy,/待应用/);
});

test("两端保存节点设置均使用工作台管理接口，不暴露本机升级命令",async()=>{
  for(const ios of [true,false]) {
    const calls=[];
    const port={ios,postMessage(raw){const m=JSON.parse(raw);calls.push(m);
      port.onmessage({data:JSON.stringify({id:m.id,status:200,body:"{}"})});}};
    const send=phoneTransport(port);
    const body=JSON.stringify({version:"v1",values:{"node.max_concurrent":"2","node.approval.timeout":"5m"}});
    await send("/api/settings",{method:"POST",body,headers:{"X-Lifeagent-Admin":"1"}});
    assert.equal(calls.length,1);
    assert.equal(calls[0].headers["x-lifeagent-admin"],"1");
    assert.equal(calls[0].body,body);
  }
});

test("原终端未配对、控制已关闭和旧节点分开提示，续聊命令只使用可信格式的原编号", async t => {
  const v = await server(t);
  const { readOnlyHint, agyRecoveryCommand, supports } = await v.ssrLoadModule("/src/lib/outsideControl.ts");
  const id = "11111111-1111-1111-1111-111111111111";
  const live = { runtime: "agy", state: "idle", session_id: id, cwd: "/app" };
  assert.match(readOnlyHint(live), /当前只读/);
  assert.doesNotMatch(readOnlyHint(live), /开启|关闭|未配对/);
  assert.match(readOnlyHint(live, "agy-terminal"), /连接已断开.*核对.*重复发送/);
  assert.equal(readOnlyHint(live, "agy-acp"), readOnlyHint(live));
  assert.match(readOnlyHint({ ...live, state: "needs" }, "agy-terminal"), /确认请求/);
  const unpaired = { ...live, control_reason: "unpaired" };
  assert.match(readOnlyHint(unpaired), /控制已开启.*未配对/);
  for (const row of [live, unpaired]) assert.equal(agyRecoveryCommand(row), "agy --conversation " + id);
  for (const [reason, text] of [["disabled", /已关闭/], ["workspace", /工作目录/], ["occupied", /其他进程/]]) {
    const row = { ...live, control_reason: reason };
    assert.match(readOnlyHint(row), text);
    assert.match(readOnlyHint(row, "agy-terminal"), text);
    assert.equal(agyRecoveryCommand(row), undefined);
  }
  const paired = { ...live, control: { channel: "agy-terminal", features: ["terminal"] } };
  assert.equal(supports(paired.control, "terminal"), true);
  assert.equal(supports(paired.control, "queue"), false);
  assert.equal(readOnlyHint(paired), undefined);
  for (const change of [{ state: "stopped" }, { state: "needs" }, { runtime: "codex" }, { runtime: "claude-code" },
    { cwd: "" }, { session_id: "-c" }, { session_id: id + " && echo" }, { control: { channel: "agy-acp" } }, paired]) {
    assert.equal(agyRecoveryCommand({ ...unpaired, ...change }), undefined);
  }
});
