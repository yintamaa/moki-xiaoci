import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { createServer } from "vite";
import { createElement as h } from "react";
import { renderToStaticMarkup as render } from "react-dom/server";
import { checkDefaultWorkspace, desktopWorkspace, localComputer, workspaceRoute } from "../src/packages/workspaces/desktop.ts";
import { createDrafts } from "../src/packages/composer/drafts.ts";

const scope = "a".repeat(32);
const other = "b".repeat(32);
const path = "/desk/" + scope;
const ready = { state:"ready", scope, name:"Studio", localName:"Home", computerName:"Laptop" };

test("shared health reads wait for the desktop route while direct access keeps its deadline", () => {
  assert.equal(workspaceRoute(path + "/").healthTimeout, 9000);
  assert.equal(workspaceRoute("/").healthTimeout, 6000);
  assert.equal(workspaceRoute("/desk/invalid/").healthTimeout, 6000);
});

test("a page has one destination, even when two workspaces use the same session ID", () => {
  const local = workspaceRoute("/");
  const shared = workspaceRoute(path + "/");
  const another = workspaceRoute("/desk/" + other + "/");
  const url = "/api/tasks/same/events/7/image?ref=%2FVolumes%2Fproject%2F..%2Fimage.png";
  assert.equal(local.api(url), url);
  assert.equal(shared.api(url), path + url);
  assert.equal(another.api(url), "/desk/" + other + url);
  assert.equal(shared.api("/api/nodes"), path + "/api/nodes");
  assert.equal(shared.api("/api/device/info"), path + "/api/device/info");
  for (const url of ["/api/desktop-workspace", "/api/pairing", "/api/this-node?refresh=1",
    "/pairing", "/icon-192.png", "https://example.org/avatar.jpg"]) assert.equal(shared.api(url), url);
  for (const url of ["/api/tasks/../nodes", "/api/this-node/../tasks", "/api/%2e%2E/this-node", "/api/tasks/..\\nodes"]) {
    assert.throws(() => shared.api(url));
  }
  for (const url of ["/desk/", "/desk/other/", "/desk/" + scope.toUpperCase() + "/", path, path + "/other"]) {
    assert.equal(workspaceRoute(url).invalid, true);
    assert.throws(() => workspaceRoute(url).api("/api/tasks"));
  }
});

test("local drafts and retry keys do not move when a computer joins or changes workspaces", () => {
  const db = new Map();
  const storage = () => ({
    getItem:key => db.get(key) ?? null, setItem:(key, value) => db.set(key, value), removeItem:key => db.delete(key),
  });
  const book = url => createDrafts({ storage, namespace:workspaceRoute(url).storageKey("life-agent.drafts.v1") });
  const local = book("/");
  const shared = book(path + "/");
  local.replace("same", local.read("same"), { text:"home", fields:{node:"B"}, retryKey:"local-id" });
  shared.replace("same", shared.read("same"), { text:"studio", fields:{node:"A"}, retryKey:"studio-id" });
  assert.equal(book("/").read("same").text, "home");
  assert.equal(book("/").read("same").retryKey, "local-id");
  assert.equal(book(path + "/").read("same").fields.node, "A");
  assert.equal(book(path + "/").read("same").retryKey, "studio-id");
  assert.equal(book("/desk/" + other + "/").read("same").text, "");
  assert.ok(db.has("life-agent.drafts.v1"));
});

test("only a validated desktop identity provides a shared workspace link", () => {
  assert.equal(checkDefaultWorkspace("/", ""), true);
  assert.equal(checkDefaultWorkspace("/", "?local=1"), false);
  assert.equal(checkDefaultWorkspace("/", "?access_token=example"), false);
  assert.equal(checkDefaultWorkspace(path + "/", ""), false);
  assert.equal(desktopWorkspace(ready).href, path + "/");
  assert.equal(desktopWorkspace({...ready, state:"local"}).href, undefined);
  assert.equal(desktopWorkspace({...ready, tasksOnly:true}).tasksOnly, true);
  assert.equal(desktopWorkspace({...ready, state:"unsupported", restartLocal:true}).restartLocal, true);
  for (const diff of [{ scope:"../" }, { scope:undefined }, { name:5 }, { state:"old" },
    { href:"https://example.org/" }, { href:"/desk/" + other + "/" }]) {
    assert.equal(desktopWorkspace({...ready,...diff}), undefined);
  }
});

async function app(t) {
  const server = await createServer({configFile:false, envFile:false, appType:"custom",
    server:{middlewareMode:true, hmr:false, watch:null}, esbuild:{jsx:"automatic"}, optimizeDeps:{noDiscovery:true}});
  t.after(() => server.close());
  return url => server.ssrLoadModule("/src/" + url);
}

test("scoped requests, SSE, drafts and image downloads keep the document identity after another tab switches", async t => {
  const load = await app(t);
  const calls = [];
  const storage = new Map();
  const store = { getItem:k => storage.get(k) ?? null, setItem:(k,v) => storage.set(k,v), removeItem:k => storage.delete(k) };
  class Stream extends EventTarget {
    constructor(url) { super(); calls.push(url); }
    close() {}
  }
  for (const [key, value] of Object.entries({
    location:{ pathname:path + "/" }, window:Object.assign(new EventTarget(), {sessionStorage:store, localStorage:store}),
    document:new EventTarget(), EventSource:Stream,
  })) {
    const saved = Object.getOwnPropertyDescriptor(globalThis, key);
    Object.defineProperty(globalThis, key, {value, configurable:true});
    t.after(() => saved ? Object.defineProperty(globalThis, key, saved) : delete globalThis[key]);
  }
  const transport = t.mock.method(globalThis, "fetch", async url => { calls.push(url); return Response.json(ready); });
  const { api, subscribe, ApiError, agentsDisabled } = await load("api.ts");
  assert.equal(agentsDisabled(new ApiError(503, "未启用 Agent 协同")), true);
  assert.equal(agentsDisabled(new ApiError(503, "暂时连不上工作台，请检查电脑和网络后重试。")), false);
  const { readDesktop } = await load("lib/desktop.ts");
  const { pushState, enablePush, disablePush } = await load("lib/push.ts");
  const { drafts, lastWorkspace } = await load("lib/useSessionDraft.ts");
  location.pathname = "/desk/" + other + "/";
  await api.counts();
  await api.ask("studio");
  const stop = subscribe(() => {});
  stop();
  assert.equal((await readDesktop()).scope, scope);
  for (const check of [pushState, enablePush, disablePush]) assert.equal(await check(), "shared");
  assert.deepEqual(calls, [path + "/api/counts", path + "/api/assistant/messages", path + "/api/events", "/api/desktop-workspace"]);
  assert.equal(transport.mock.calls[1].arguments[1].method, "POST");
  assert.equal(transport.mock.calls[2].arguments[1].redirect, "error");
  const { folderActions } = await load("api.ts");
  const signal = new AbortController().signal;
  await folderActions.browse("laptop", "", "", signal, true);
  await folderActions.browse("local", "", "", signal, false);
  assert.deepEqual(calls.splice(4), [path + "/api/nodes/projects?local_browse=1", path + "/api/nodes/projects"]);
  await folderActions.browse("laptop", "/data", "", signal, true, true);
  assert.equal(calls.pop(), path + "/api/nodes/projects?local_browse=1");
  assert.deepEqual(JSON.parse(transport.mock.calls.at(-1).arguments[1].body),
    {node:"laptop", action:"browse", path:"/data", after:"", disk:true});
  transport.mock.mockImplementationOnce(async url => { calls.push(url); return Response.json({}, {status:400}); });
  await folderActions.browse("laptop", "/data", "x", signal, true, true);
  assert.deepEqual(calls.splice(4), [path + "/api/nodes/projects?local_browse=1", path + "/api/nodes/projects"]);
  assert.deepEqual(JSON.parse(transport.mock.calls.at(-1).arguments[1].body),
    {node:"laptop", action:"browse", path:"/data", after:"x", disk:true});
  transport.mock.mockImplementationOnce(async () => Response.json({}, {status:403}));
  await assert.rejects(folderActions.browse("laptop", "/data", "", signal, true, true), /403/);
  drafts.replace("new", drafts.read("new"), { text:"draft", fields:{} });
  lastWorkspace.save("node", { name:"app", path:"/app" });
  assert.ok(storage.has(path + "/life-agent.drafts.v1"));
  assert.ok(storage.has(path + "/life-agent.last-workspace.v1"));
  const { Md } = await load("lib/md.tsx");
  const { Avatar } = await load("components/Avatar.tsx");
  assert.ok(render(h(Md, {text:"![image](example.png)", session:"same", seq:7})).includes(path + "/api/tasks/same/events/7/image?ref=example.png"));
  assert.ok(render(h(Avatar, {title:"Alice", src:"/api/images/one", badge:false})).includes(path + "/api/images/one"));
  for (const status of [403, 404]) {
    transport.mock.mockImplementation(async () => new Response(null, {status}));
    assert.equal(await readDesktop(), undefined);
  }
  transport.mock.mockImplementation(async () => new Response(null, {status:503}));
  await assert.rejects(readDesktop(), /unreachable/);
  transport.mock.mockImplementation(async () => Response.json({...ready, scope:"bad"}));
  await assert.rejects(readDesktop(), /not recognized/);
});

test("each connection failure sends the user to the computer where it can be resolved", async t => {
  const load = await app(t);
  const { DesktopAccess, DesktopRecovery } = await load("packages/workspaces/DesktopAccess.tsx");
  const page = (state, diff={}) => render(h(DesktopRecovery, {scope, status:desktopWorkspace({...ready,state,...diff}), retry() {}}));
  assert.match(page("needs_access"), /Studio.*已配对设备.*Laptop.*允许访问工作台/);
  assert.doesNotMatch(page("needs_access"), /Home/);
  assert.match(page("unsupported"), /需要更新.*Studio/);
  assert.match(page("unsupported", {restartLocal:true}), /需要重启本机.*完全退出/);
  assert.match(page("revoked"), /取消.*配对.*切回本机.*重新配对/);
  assert.doesNotMatch(page("revoked"), /允许访问工作台/);
  assert.match(page("offline"), /暂时连不上.*Studio.*切回本机.*重试.*本机连接设置.*查看本机历史/);
  assert.ok(page("ready", {scope:other}).includes("/desk/" + other + "/"));
  assert.ok(page("local").includes(localComputer.replace("&", "&amp;")));
  assert.doesNotMatch(page("local"), /\/desk\//);
  const initial = (scope, start) => render(h(DesktopAccess, {scope, start, read:async () => ready}, () => "workspace-data"));
  assert.doesNotMatch(initial(scope), /workspace-data/);
  assert.doesNotMatch(initial(undefined, () => {}), /workspace-data/);
  assert.match(initial(undefined), /workspace-data/);
});

test("a lost write receipt preserves the key across manual retries and an explicit rejection releases it", async t => {
  const load = await app(t);
  const { api, missingReceipt, ApiError } = await load("api.ts");
  const { draftRequest, manualRequest } = await load("lib/useTaskDraft.ts");
  const { drafts } = await load("lib/useSessionDraft.ts");
  let status = 502, unconfirmed = true;
  const calls = [];
  t.mock.method(globalThis, "fetch", async (url, {headers, body}) => {
    calls.push({ url, key:headers["Idempotency-Key"], payload:JSON.parse(body) });
    return status === 204 ? new Response(null, {status}) : Response.json({error:"response", unconfirmed}, {status});
  });
  const key = "task:one";
  drafts.replace(key, drafts.read(key), {text:"continue",fields:{}});
  const send = () => draftRequest(key, drafts.read(key), id => api.taskInput("one", "continue", "high", id), "input:high");
  await assert.rejects(send(), missingReceipt);
  assert.equal(calls.length, 1);
  status = 409;
  await assert.rejects(send(), missingReceipt);
  unconfirmed = false;
  await assert.rejects(send(), e => e.status === 409 && !missingReceipt(e));
  assert.equal(new Set(calls.map(c => c.key)).size, 1);
  assert.equal(drafts.read(key).text, "continue");
  assert.equal(drafts.read(key).retryKey, undefined);
  status = 204;
  await send();
  assert.notEqual(calls[3].key, calls[0].key);
  assert.equal(drafts.read(key).text, "");
  assert.deepEqual(calls[0].payload, {text:"continue",effort:"high"});
  assert.equal(calls[0].url, "/api/tasks/one/input");
  assert.equal(missingReceipt(new ApiError(502,"rejected",{error:"rejected"})), false);

  const withdraw = ticket => manualRequest("withdraw:one", ticket,
    id => api.taskAction("one", {mode:"withdraw", ticket}, id));
  status = 502; unconfirmed = true;
  await assert.rejects(withdraw("first"), missingReceipt);
  await assert.rejects(withdraw("first"), missingReceipt);
  status = 204;
  await withdraw("different");
  assert.equal(calls[4].key, calls[5].key);
  assert.notEqual(calls[5].key, calls[6].key);
  await api.taskAction("one", {mode:"steer",text:"next",ticket:"turn"}, "steer-key");
  await api.taskAction("one", {mode:"queue",text:"next",turn_at:"time"}, "queue-key");
  await api.ask("next", undefined, "codex", undefined, {main_id:"one"}, "assistant-key");
  assert.deepEqual(calls.slice(-3).map(c => [c.url,c.key]), [
    ["/api/tasks/one/action", "steer-key"], ["/api/tasks/one/action", "queue-key"], ["/api/assistant/messages", "assistant-key"],
  ]);
  assert.ok(calls.every(c => c.key));
});

test("assistant delivery checks survive a change of topic without ever sending the draft again", async t => {
  const load = await app(t);
  const { api } = await load("api.ts");
  const { draftRequest, checkAssistantReceipt } = await load("lib/useTaskDraft.ts");
  const { drafts } = await load("lib/useSessionDraft.ts");
  const calls = [];
  let status = 502;
  t.mock.method(globalThis, "fetch", async (url, {headers,body}) => {
    const payload = JSON.parse(body);
    calls.push({url, id:headers["Idempotency-Key"], payload});
    if (status === 200) return Response.json({id:"accepted"});
    return Response.json({error:"unknown", unconfirmed:status === 409 || status === 502}, {status});
  });
  for (const [key, options] of [
    ["today-ask",{}], ["assistant-current",{main_id:"current"}], ["assistant-new",{main_id:"current",mode:"new_topic"}],
    ["assistant-live",{main_id:"current",mode:"steer",ticket:"temporary-ticket"}],
  ]) {
    status = 502;
    drafts.replace(key, drafts.read(key), {text:"original",fields:{}});
    await assert.rejects(draftRequest(key, drafts.read(key), id=>api.ask("original",undefined,"t3",undefined,options,id)));
    const value = drafts.read(key);
    const marker = calls.at(-1).id;
    assert.ok(marker && value.retryKey === marker);
    assert.equal(value.retryIntent,undefined);
    assert.ok(!JSON.stringify(value).includes("temporary-ticket"));
    const start = calls.length;
    const review = [];
    const query = () => checkAssistantReceipt(key,value,id=>review.push(id));
    status = 409;
    await assert.rejects(query(),/还在处理中/);
    status = 502;
    await assert.rejects(query(),/不会自动重发/);
    assert.deepEqual(review, []);
    for (status of [404,400]) await assert.rejects(query(),/核对|查看原话题/);
    assert.deepEqual(review,[marker,marker]);
    assert.equal(drafts.read(key),value);
    status = 200;
    assert.equal((await query()).id,"accepted");
    assert.equal(drafts.read(key).text,"");
    assert.equal(calls.length,start+5);
    for(const call of calls.slice(start)) {
      assert.equal(call.url,"/api/assistant/messages");
      assert.deepEqual(call.payload,{mode:"receipt"});
      assert.equal(call.id,marker);
    }
    drafts.replace(key,drafts.read(key),{text:"edited",fields:{}});
    await assert.rejects(query(),/草稿已变化/);
    assert.equal(drafts.read(key).text,"edited");
    assert.equal(calls.length,start+5);
  }
});

test("steering checks only the original operation and cannot become a queue or a later turn", async t => {
  const load = await app(t);
  const { api } = await load("api.ts");
  const { draftRequest, checkSteerReceipt } = await load("lib/useTaskDraft.ts");
  const { drafts } = await load("lib/useSessionDraft.ts");
  const { steerIntent, steeringUnconfirmed } = await load("packages/composer/steer.ts");
  const calls = [];
  let response;
  t.mock.method(globalThis, "fetch", async (url, {headers, body}) => {
    calls.push({url, key: headers["Idempotency-Key"], body: JSON.parse(body)});
    return response;
  });
  for (const key of ["task:one", "today-ask", "assistant-one"]) {
    const ordinary = key.startsWith("task:");
    const operation = {mode:"steer", ticket:"temporary-ticket"};
    drafts.replace(key,drafts.read(key),{text:"original",fields:{}});
    response = Response.json({unconfirmed:true},{status:504});
    await assert.rejects(draftRequest(key,drafts.read(key),id => ordinary
      ? api.taskAction("one",{ ...operation,text:"original" },id)
      : api.ask("original",undefined,"codex",undefined,{ ...operation,main_id:"one" },id),steerIntent("one","first")));
    const value = drafts.read(key);
    assert.ok(steeringUnconfirmed(value));
    assert.ok(!JSON.stringify(value).includes(operation.ticket));
    const marker = calls.at(-1).key;
    assert.equal(value.retryKey,marker);
    const start = calls.length;
    for (const intent of [steerIntent("one","next"),'["queue","next"]','["input"]',undefined])
      await assert.rejects(draftRequest(key,value,() => assert.fail("resent"),intent), /核对上次插话/);
    assert.equal(calls.length,start);
    for (const status of [400,404,409,504,503,200]) {
      response = Response.json(status === 200 ? { id:"different" } : {unconfirmed: status === 504}, {status});
      await assert.rejects(checkSteerReceipt(key,value), /核对原会话/);
      assert.equal(drafts.read(key),value);
    }
    response = Response.json({unconfirmed:true},{status:409});
    await assert.rejects(checkSteerReceipt(key,value), /未确认/);
    response = ordinary ? new Response(null,{status:204}) : Response.json({id:"one"});
    await checkSteerReceipt(key,value);
    assert.equal(drafts.read(key).text,"");
    assert.equal(calls.length,start+8);
    for (const call of calls.slice(start)) {
      assert.equal(call.url,ordinary ? "/api/tasks/one/action" : "/api/assistant/messages");
      assert.equal(call.key,marker);
      assert.deepEqual(call.body,{mode:ordinary?"steer-receipt":"receipt"});
    }
  }
});

test("steering preserves an acknowledged input when history failed, and a late check cannot erase another edit", async t => {
  const load = await app(t);
  const { api } = await load("api.ts");
  const { draftRequest, checkSteerReceipt } = await load("lib/useTaskDraft.ts");
  const { drafts } = await load("lib/useSessionDraft.ts");
  const key = "task:live", text = "first";
  const initial = {text,fields:{}};
  drafts.replace(key,drafts.read(key),initial);
  let complete;
  const send = id => api.taskAction("live",{mode:"steer",text,ticket:"first-turn"},id);
  const intent = JSON.stringify(["steer","original-turn",null]);
  const transport = t.mock.method(globalThis,"fetch",async () => Response.json({error:"本轮已变化或无法插话，请核对后再发送"},{status:409}));
  await assert.rejects(draftRequest(key,drafts.read(key),send,intent),/本轮已变化/);
  assert.equal(drafts.read(key).retryKey,undefined);
  assert.equal(drafts.read(key).text,text);
  transport.mock.mockImplementation(async () => Response.json({error:"已追加，但记录保存失败，请勿重发"},{status:409}));
  await assert.rejects(draftRequest(key,drafts.read(key),send,intent),/请勿重发/);
  const old = drafts.read(key);
  assert.ok(old.retryKey);
  await assert.rejects(checkSteerReceipt(key,old), /请勿重发/);
  transport.mock.mockImplementation(async () => Response.json({error:"已追加，但记录保存失败，请勿重发", unconfirmed:true},{status:504}));
  await assert.rejects(checkSteerReceipt(key,old), /请勿重发/);
  assert.equal(drafts.read(key), old);
  transport.mock.mockImplementation(() => new Promise(resolve => { complete = resolve; }));
  const check = checkSteerReceipt(key,old);
  drafts.replace(key,old,{text:"another edit",fields:{}});
  complete(new Response(null,{status:204}));
  await check;
  assert.equal(drafts.read(key).text,"another edit");
  await assert.rejects(checkSteerReceipt(key,old),/草稿已变化/);
  assert.equal(transport.mock.callCount(),5);
});

test("rejected assistant steering refreshes the turn once without resending or erasing the draft", async t => {
  const load = await app(t);
  const { api } = await load("api.ts");
  const { draftRequest } = await load("lib/useTaskDraft.ts");
  const { drafts } = await load("lib/useSessionDraft.ts");
  const { steerIntent } = await load("packages/composer/steer.ts");
  const calls = [];
  let body;
  t.mock.method(globalThis, "fetch", async (url, init) => {
    calls.push([url, init?.method ?? "GET"]);
    return url === "/api/assistant?sync=1" ? Response.json({busy:true}) : Response.json(body,{status:409});
  });
  for (const key of ["today-ask", "assistant-main"]) {
    const operation = {mode:"steer",main_id:"main",ticket:"expired"};
    drafts.replace(key,drafts.read(key),{text:"original",fields:{}});
    const send = () => draftRequest(key,drafts.read(key),id => api.ask("original",undefined,"codex",undefined,operation,id),
      steerIntent("main","turn"), () => void api.assistant());
    calls.length = 0;
    body = {error:"本轮已变化或无法插话，请核对后再发送"};
    await assert.rejects(send(),/本轮已变化/);
    assert.deepEqual(calls,[["/api/assistant/messages","POST"],["/api/assistant?sync=1","GET"]]);
    assert.equal(drafts.read(key).text,"original");
    assert.equal(drafts.read(key).retryKey,undefined);
    calls.length = 0;
    body = {error:"确认中", unconfirmed:true};
    await assert.rejects(send(),/确认中/);
    assert.deepEqual(calls,[["/api/assistant/messages","POST"]]);
    assert.ok(drafts.read(key).retryKey);
  }
});

test("releasing an archived steer makes the original draft available for copying without replacing the current draft", async t => {
  const load = await app(t);
  const { drafts } = await load("lib/useSessionDraft.ts");
  const { previousTopicDrafts } = await load("lib/useTaskDraft.ts");
  const prior = "assistant-previous";
  const other = main => previousTopicDrafts(main,drafts.keys());
  for (const key of ["assistant-new","assistant-current","task:one","today-ask"])
    drafts.replace(key,drafts.read(key),{text:"other",fields:{}});
  const current = drafts.read("assistant-current");
  drafts.replace(prior,drafts.read(prior),{text:"original",fields:{},retryKey:"check-first"});
  assert.deepEqual(other("current"),[]);
  drafts.replace(prior,drafts.read(prior),{text:"original",fields:{}});
  assert.deepEqual(other("current"),[prior]);
  assert.equal(drafts.read(prior).text,"original");
  assert.equal(drafts.read("assistant-current"),current);
  assert.deepEqual(other("previous"),["assistant-current"]);
});

test("home offers joining on a second computer, adding devices on a host, and switching back on a misplaced phone", async t => {
  const load = await app(t);
  const { homeConnection } = await load("packages/workspaces/index.tsx");
  const host = {online:true, workspace_host:true, this_computer:true};
  const worker = {online:true, info:{workspaces:[{name:"sample"}]}};
  const pair = "#/settings?section=pairing";
  const here = {name:"A",desktop:desktopWorkspace({state:"local",localName:"A"})};
  assert.equal(homeConnection(here,[host],pair).href,localComputer);
  assert.equal(homeConnection(here,[host],pair).label,"加入工作台");
  assert.equal(homeConnection(here,[host,worker],pair).label,"连接新设备");
  assert.equal(homeConnection(here,[host,worker],pair).href,pair);
  const granted = {name:"A",desktop:desktopWorkspace({state:"local",localName:"A",hostsDesktops:true})};
  assert.equal(homeConnection(granted,[host,{...worker,online:false}],pair).href,pair);
  assert.equal(homeConnection(granted,[host]),undefined);
  const phone = {native:"life-agent://phone/workspaces",name:"B",receivesElsewhere:true,sharedWorkspaceName:"A"};
  assert.deepEqual(homeConnection(phone,[worker]),homeConnection(phone,[]));
  assert.match(homeConnection(phone,[worker]).hint,/手机当前连接的是「B」.*切到「A」/);
  assert.equal(homeConnection({...phone,receivesElsewhere:false},[worker]),undefined);
  assert.equal(homeConnection({name:"A",shared:true,desktop:desktopWorkspace(ready)},[host,worker]),undefined);
});

test("an empty, offline or projectless workspace gives the correct next step on desktop and phone", async t => {
  const load = await app(t);
  const { WorkspacePicker, workspaceChoices } = await load("packages/workspace-picker/index.tsx");
  const { workspaceRecovery } = await load("packages/workspaces/index.tsx");
  const native = "life-agent://phone/workspaces";
  const desktop = desktopWorkspace(ready);
  const phone = workspaceRecovery({native});
  const remote = workspaceRecovery({desktop});
  assert.equal(remote.href, path + "/");
  const shared = workspaceRecovery({name:"Studio", shared:true, desktop});
  assert.equal(shared.href, localComputer);
  const phoneOnSecondary = {native,name:"Home",receivesElsewhere:true,sharedWorkspaceName:"Studio"};
  const other = workspaceRecovery(phoneOnSecondary);
  assert.match(other.hint, /手机当前连接的是「Home」.*给「Studio」接任务.*切到「Studio」/);
  assert.equal(other.href, native);
  for (const sharedWorkspaceName of ["", "Home", undefined]) {
    assert.match(workspaceRecovery({...phoneOnSecondary, sharedWorkspaceName}).hint, /另一个工作台.*保存会话/);
  }
  assert.equal(workspaceRecovery({}, "#/settings?section=pairing").label, "连接电脑");
  function menu(nodes, recovery, error="", workspaceLink) {
    const options = workspaceChoices(nodes);
    return render(h(WorkspacePicker, { nodes, options, recovery, error, workspaceLink, selected:options[0],
      Menu:({summary, emptyLabel, footer}) => h("div", null, options.length ? summary : emptyLabel, footer(() => {})) }));
  }
  assert.match(menu([], phone), /还没有连接电脑.*保存会话.*life-agent:\/\/phone\/workspaces.*切换工作台/);
  assert.match(menu([], remote), /本机为.*Studio.*接任务.*打开「Studio」/);
  const studio = { name:"studio", online:true, project_access:"ready" };
  const pendingHere = menu([{name:"laptop",online:false,paired:true,this_computer:true}], shared);
  assert.match(pendingHere, /本机暂时不能接任务.*确认.*「Studio」.*本机连接设置/);
  assert.doesNotMatch(pendingHere, /打开小刺|主电脑的项目/);
  assert.match(menu([{...studio, online:false}], phone), /已离线.*studio.*切换工作台/);
  assert.match(menu([studio], phone), /「studio」已连接，还没有可用项目.*添加工作区.*已有文件夹或新建项目/);
  assert.match(menu([studio, {...studio, name:"home"}], phone), /已连接的电脑还没有可用项目.*添加工作区/);
  assert.doesNotMatch(menu([studio], phone), /切换工作台/);
  assert.doesNotMatch(menu([], phone, "forbidden"), /切换工作台/);
  const rows = ["studio","home"].map(name => ({name,online:true,info:{workspaces:[{name:"app",path:"/work"}]}}));
  assert.match(menu(rows, phone), /studio \/ app/);
  const link = {name:phoneOnSecondary.name,href:native};
  const online = menu([rows[0]],other,"",link);
  assert.match(online, /app \/ studio.*当前工作台 · Home.*life-agent:\/\/phone\/workspaces.*切换工作台/);
  assert.doesNotMatch(online, /当前只接入了这一个工作区/);
  assert.match(menu(rows,other,"",link), /studio \/ app.*当前工作台 · Home/);
  assert.doesNotMatch(menu(rows,phone), /当前工作台 ·|切换工作台/);
  assert.doesNotMatch(menu(rows,other,"forbidden",link), /当前工作台 ·|切换工作台/);
  assert.match(menu([studio],other,"",link), /「studio」已连接，还没有可用项目.*当前工作台 · Home.*切换工作台.*添加工作区/);
  const offline = menu([{...studio,online:false}],other,"",link);
  assert.equal(offline.match(/切换工作台/g).length,1);
  assert.doesNotMatch(offline, /当前工作台 ·/);
});

test("a phone on a secondary with runnable projects identifies where a new conversation will stay", async t => {
  const load = await app(t);
  const { phoneSessionLocation } = await load("packages/workspaces/index.tsx");
  const native = "life-agent://phone/workspaces";
  const local = {name:"笔记本",receivesElsewhere:true,sharedWorkspaceName:"书房"};
  assert.equal(phoneSessionLocation(local),undefined);
  assert.equal(phoneSessionLocation({...local,native,receivesElsewhere:false}),undefined);
  const phone = {...local,native};
  assert.deepEqual(phoneSessionLocation(phone), {
    name:"笔记本",href:native,hint:"新会话将保存在「笔记本」。共同会话在「书房」。"
  });
  for (const sharedWorkspaceName of ["笔记本",undefined,""]) {
    assert.equal(phoneSessionLocation({...phone,sharedWorkspaceName}).hint,
      "新会话将保存在「笔记本」。共同会话在另一个工作台。");
  }
  const { initLanguage, selectLanguage } = await load("packages/language/locale.ts");
  initLanguage((await load("i18n/en.ts")).english);
  selectLanguage("en");
  try {
    assert.match(phoneSessionLocation({...phone,sharedWorkspaceName:"Studio"}).hint,/saved in “笔记本”.*Shared conversations are in “Studio”/);
  } finally { selectLanguage("zh-CN"); }
});

test("a paired computer survives a host restart as a named status, never a project or a draft destination", async t => {
  const load = await app(t);
  const { WorkspacePicker, WorkspaceSetup, workspaceChoices, matchesSelection, computerNames } = await load("packages/workspace-picker/index.tsx");
  const { ComputerSelect } = await load("packages/workspace-picker/FolderBrowser.tsx");
  const repo = {name:"repo",path:"/main/repo",worktree:false};
  const host = {name:"local",online:true,display_name:"书房",this_computer:true,workspace_host:true,project_access:"ready",
    info:{workspaces:[repo]}};
  const laptop = {name:"node-a12b34cd",online:false,paired:true};
  const other = {...laptop,name:"node-09fe8888",display_name:"客厅"};
  const temporary = {name:"studio",online:false};
  const key = laptop.name + "\0repo";
  let props, choice;
  function menu(nodes, error="") {
    const options = workspaceChoices(nodes);
    return render(h(WorkspacePicker, {nodes,options,selected:options[0],error,onSelect:(...args)=>{choice=args;},
      Menu:p=>{props=p;return h("div", null, options.length ? p.summary : p.emptyLabel, p.footer(()=>{}));}}));
  }
  assert.match(menu([host]), /当前只接入了这一个工作区/);
  const current = menu([host,laptop,other,temporary]);
  assert.match(current, /repo \/ 书房（本机）.*已离线 · studio.*已配对，未连接 · 电脑 A12B、客厅.*请在对应电脑上打开小刺，再刷新列表/);
  assert.doesNotMatch(current, /当前只接入|node-|休眠/);
  assert.deepEqual(props.choices.map(c=>c.value), ["local\0repo"]);
  props.onChange(key);
  assert.equal(choice, undefined);
  assert.match(menu([laptop]), /等待电脑连接.*已配对，未连接 · 电脑 A12B/);
  assert.equal(props.accessibleName,"执行电脑 / 工作区，选择工作区");
  assert.doesNotMatch(menu([laptop]), /已离线|没有连接电脑|添加工作区/);
  assert.doesNotMatch(menu([host,laptop],"denied"), /已配对，未连接/);
  assert.match(menu([{...host,info:{}},{...host,name:"dev",info:{}},laptop]), /已连接的电脑还没有可用项目/);
  const selected = render(h(ComputerSelect,{nodes:[host,laptop],value:laptop.name,onChange(){}}));
  assert.match(selected,/option disabled="" value="node-a12b34cd" selected="">已配对，未连接 · 电脑 A12B/);
  const setup = nodes => render(h(WorkspaceSetup,{nodes,initial:laptop.name,actions:{},Dialog:({children})=>h("div",null,children)}));
  assert.match(setup([host,laptop]),/已配对，未连接 · 电脑 A12B.*在所选电脑上打开小刺/);
  // The paired laptop has opened the shared page before its executor has
  // reconnected. Only the primary can run this project at this point.
  const primary = {...host,local:true,this_computer:false};
  const waking = {...laptop,this_computer:true,display_name:"笔记本"};
  const reopened = menu([primary,waking]);
  assert.match(reopened,/repo \/ 书房（主电脑）.*本机暂时不能接任务.*主电脑的项目/);
  assert.doesNotMatch(reopened,/打开小刺|还没有连接电脑/);
  assert.deepEqual(props.choices.map(c=>c.value), ["local\0repo"]);
  assert.equal(choice,undefined);
  props.onChange("local\0repo");
  assert.deepEqual(choice,[primary.name,repo]);
  assert.match(setup([primary,waking]),/暂时不能接任务 · 笔记本（本机）.*另选电脑/);
  assert.doesNotMatch(setup([primary,waking]),/打开小刺/);
  assert.doesNotMatch(menu([waking]),/主电脑的项目|打开小刺/);
  const emptyPrimary = {...primary,info:{workspaces:[]}};
  assert.doesNotMatch(menu([emptyPrimary,waking]),/主电脑的项目|打开小刺/);
  assert.doesNotMatch(menu([{...emptyPrimary,workspace_restart:true,pending_workspaces:[repo]},waking]),/主电脑的项目|打开小刺/);
  assert.doesNotMatch(menu([primary,waking],"denied"),/本机暂时不能接任务/);
  assert.match(menu([primary,waking,other]),/本机暂时不能接任务.*已配对，未连接 · 客厅/);
  assert.doesNotMatch(menu([primary,{...waking,online:true}]),/暂时不能接任务/);
  const revoked = setup([host]);
  assert.match(revoked,/先选择项目要放在哪台电脑上/);
  assert.doesNotMatch(revoked,/A12B|node-|已离线|已配对|新建项目/);
  const remote = { ...repo, path:"/laptop/repo" };
  const back = {...laptop,online:true,display_name:"笔记本",info:{workspaces:[remote]}};
  assert.doesNotMatch(menu([host,back]), /已配对，未连接|再刷新列表/);
  assert.deepEqual(props.choices.map(c=>[c.detail,c.value]), [["书房（本机）","local\0repo"]]);
  props.onChange(key);
  assert.deepEqual(choice,[laptop.name,remote]);
  assert.ok(matchesSelection(workspaceChoices([back])[0],remote.path,"false"));
  assert.equal(workspaceChoices([{...back,online:false}]).length,0);
  assert.equal(computerNames([{...laptop,paired:false}])(laptop.name),laptop.name);
  assert.equal(computerNames([{...laptop,display_name:laptop.name}])(laptop.name),"电脑 A12B");
  assert.equal(computerNames([{...laptop,name:"lab"}])("lab"),"lab");
  const twin = {...laptop,name:"node-a12bffff"};
  assert.match(menu([laptop,twin]),/电脑 A12B34CD、电脑 A12BFFFF/);
  const { initLanguage, selectLanguage } = await load("packages/language/locale.ts");
  initLanguage((await load("i18n/en.ts")).english);
  selectLanguage("en");
  try {
    menu([host,back]);
    assert.equal(props.label, "Computer / workspace");
    assert.equal(props.accessibleName, "Computer / workspace, 书房 (this computer) / repo · Original folder");
    assert.equal(props.choices[0].label, "repo");
    assert.equal(props.choices[0].detail, "书房 (this computer)");
    menu([{...host, info:{}}]);
    assert.equal(props.accessibleName, "Computer / workspace, Select workspace");
    assert.match(menu([laptop,other]),/Waiting for a computer to connect.*Paired, not connected · Computer A12B, 客厅.*Open Moki on the paired computer, then refresh the list/);
    assert.match(menu([temporary]), /Offline · studio/);
    assert.match(menu([primary,waking]),/This computer can’t run tasks yet.*primary computer/);
  } finally { selectLanguage("zh-CN"); }
});

test("a waiting draft names its own computer and distinguishes reconnecting from choosing again", async t => {
  const load = await app(t);
  const { unavailableWorkspaceHint: hint, workspaceIdentity, workspaceKey } = await load("packages/workspace-picker/index.tsx");
  const project = {name:"repo",path:"/private/repo",worktree:true};
  const host = {name:"local",online:true,display_name:"书房",workspace_host:true,info:{workspaces:[project]}};
  const laptop = {name:"node-fe123456",online:false,paired:true,display_name:"笔记本"};
  const last = workspaceIdentity(laptop.name,project);
  const key = workspaceKey(laptop.name,project.name);
  const saved = workspaceIdentity(host.name,project);
  const empty = hint([host,laptop],"",last);
  assert.match(empty,/笔记本.*未连接.*repo.*打开小刺.*另选工作区/);
  assert.doesNotMatch(empty,/书房|private|node-/);
  assert.equal(hint([host,laptop],key,saved),empty);
  assert.match(hint([host,{...laptop,this_computer:true}],"",last),/笔记本（本机）.*暂时不能接任务.*repo/);
  assert.doesNotMatch(hint([host,{...laptop,this_computer:true}],key,null),/打开小刺/);
  assert.match(hint([host,{...laptop,paired:false}],"",last),/笔记本.*已离线.*repo/);
  const back = {...laptop,online:true,display_name:"旅行电脑",info:{workspaces:[project]}};
  assert.equal(hint([host,back],"",last),"");
  for (const ws of [{...project,path:"/new"}, {...project,worktree:false}]) {
    const changed = {...back,info:{workspaces:[ws]}};
    for (const [target,previous] of [["",last],[key,saved]]) {
      const moved = hint([host,changed],target,previous);
      assert.match(moved,/旅行电脑 \/ repo.*目录或副本设置已变.*重新选择/);
      assert.doesNotMatch(moved,/等待|恢复|private|new|笔记本/);
    }
  }
  assert.match(hint([host,{...back,info:{}}],"",last),/旅行电脑.*已连接.*找不到项目.*repo/);
  const noProjects = {...host,info:{}};
  for (const nodes of [[laptop],[noProjects,laptop],[{...host,online:false},laptop]]) {
    const waiting = hint(nodes,"",last);
    assert.match(waiting,/笔记本.*未连接.*repo.*打开小刺/);
    assert.doesNotMatch(waiting,/另选|添加工作区/);
    assert.equal(hint(nodes,key,null),waiting);
  }
  const pending = {...back,info:{},workspace_restart:true,pending_workspaces:[project]};
  assert.match(hint([pending],"",last),/旅行电脑 \/ repo.*重启电脑工作台/);
  assert.match(hint([{...host,display_name:"笔记本"},laptop],"",last),/另一台「笔记本」.*repo/);
  assert.match(hint([noProjects,{...back,info:{}}],"",last),/旅行电脑.*找不到项目.*repo/);
  const replaced = {...back,name:"node-ea123456",display_name:"笔记本"};
  const revoked = hint([host,replaced],"",last);
  assert.match(revoked,/找不到原来的执行电脑.*另选工作区/);
  assert.doesNotMatch(hint([noProjects],"",last),/另选|笔记本|repo|node-/);
  assert.doesNotMatch(revoked,/笔记本|repo|private|node-/);
  for (const invalid of ["x","null","{}",'["local","old"]','["local","old","path",1]']) {
    assert.equal(hint([host],"",invalid),"找不到原工作区。请重新选择工作区。");
  }
  const { initLanguage, selectLanguage } = await load("packages/language/locale.ts");
  initLanguage((await load("i18n/en.ts")).english);
  selectLanguage("en");
  try {
    assert.match(hint([host,laptop],"",last),/笔记本 is disconnected.*Open Moki.*repo/);
    assert.match(hint([host,{...laptop,this_computer:true}],key,null),/this computer.*run tasks yet.*repo/);
    assert.match(hint([host],key,null),/no longer listed.*choose another workspace/);
  } finally { selectLanguage("zh-CN"); }
});

test("machine labels follow the viewer and keep original targets for selection and folder actions", async t => {
  const load = await app(t);
  const { WorkspacePicker, workspaceChoices, computerNames, WorkspaceSetup } = await load("packages/workspace-picker/index.tsx");
  const { ComputerSelect } = await load("packages/workspace-picker/FolderBrowser.tsx");
  const projects = { workspaces: [{name:"repo", path:"/work/repo", worktree:false}] };
  const host = {name:"local", display_name:"书房", workspace_host:true, local:true, online:true, info:projects};
  const second = {name:"node-b", display_name:"书房", this_computer:true, online:true, info:projects};
  const nodes = [host,second];
  const label = computerNames(nodes);
  assert.equal(label("local"), "书房（主电脑）");
  assert.equal(label("node-b"), "书房（本机）");
  assert.equal(label("old"), "old");
  assert.equal(computerNames([{...host,this_computer:true}])("local"), "书房（本机）");
  assert.equal(computerNames([{name:"local",local:true}])("local"), "local");
  assert.equal(computerNames([{name:"local",workspace_host:true}])("local"), "主电脑");
  const phone = computerNames([host, {...second,this_computer:false}]);
  assert.equal(phone("local"), "书房（主电脑）");
  assert.equal(phone("node-b"), "书房");
  const twins = computerNames(["node-a","node-b"].map(name=>({name,display_name:"Studio"})));
  assert.equal(twins("node-a"), "Studio · node-a");
  assert.equal(twins("node-b"), "Studio · node-b");
  const controls = render(h(ComputerSelect, {nodes, value:"node-b", onChange(){}}));
  assert.match(controls, />本机<.*>远程</);
  const setup = initial => render(h(WorkspaceSetup,{nodes, initial, actions:{}, Dialog:({children})=>h("div",null,children)}));
  assert.match(setup(""), /aria-pressed="true"[^>]*>本机<.*aria-pressed="false"[^>]*>远程</);
  assert.match(setup("local"), /aria-pressed="false"[^>]*>本机<.*aria-pressed="true"[^>]*>远程</);
  assert.match(controls, /执行电脑 · 书房（主电脑）/);
  assert.match(controls, /aria-pressed="true" aria-label="执行电脑 · 书房（本机）"/);
  let props, submitted;
  const options = workspaceChoices(nodes);
  render(h(WorkspacePicker, {nodes, options, selected:options[1], onSelect:(...args)=>{submitted=args},
    Menu:p=>{props=p;return null;}}));
  assert.equal(props.summary, "书房（本机） / repo");
  assert.equal(props.label, "执行电脑 / 工作区");
  assert.equal(props.accessibleName, "执行电脑 / 工作区，书房（本机） / repo · 原目录");
  assert.deepEqual(props.choices.map(c=>c.detail),["书房（本机）"]);
  assert.deepEqual(props.choices.map(c=>c.value),["node-b\0repo"]);
  props.onChange(props.choices[0].value);
  assert.deepEqual(submitted,["node-b",projects.workspaces[0]]);
  const dialog = ({children})=>h("div",null,children);
  for (const target of [{...host,workspace_access:"picker"},{...host,project_access:"ready"}]) {
    const html=render(h(WorkspaceSetup,{nodes:[target],Dialog:dialog,actions:{}}));
    assert.match(html,/执行电脑 · 书房（主电脑）/);
    assert.doesNotMatch(html,/执行电脑 · local/);
  }
});

test("same-title approvals identify the machine and project and never borrow unrelated task data", async t => {
  const load = await app(t);
  const { ComputerNames, computerNames } = await load("packages/workspace-picker/computer.ts");
  const { ApprovalSource } = await load("components/ApprovalSource.tsx");
  const nodes = [{name:"local",display_name:"书房",workspace_host:true},{name:"node-b",display_name:"卧室",this_computer:true}];
  const task = {id:"first",title:"run",node:"node-b",workspace:"project-B"};
  const show = (approval,source=task,available=nodes) => render(h(ComputerNames.Provider,
    {value:computerNames(available)},h(ApprovalSource,{approval,task:source})));
  assert.match(show({task_id:"first"}),/执行电脑 · 卧室（本机） · node-b.*工作区 · project-B/);
  assert.equal(show({task_id:"second",task_title:"run"}),"");
  const explicit = {task_id:"second",task_title:"run",node:"local",workspace:"project-A",display_name:"书房",workspace_host:true};
  assert.match(show(explicit,null,[]),/执行电脑 · 书房（主电脑） · local.*工作区 · project-A/);
  assert.doesNotMatch(show(explicit),/卧室|project-B/);
  assert.doesNotMatch(show({node:"local",task_id:"first"}),/project-B/);
  assert.doesNotMatch(show({...explicit,node:"studio",display_name:"studio"}),/studio.*studio/);
});

test("a disconnected task never borrows progress from an online namesake", async t => {
  const load = await app(t);
  const { ComputerProgress, computerProgress, computerNames } = await load("packages/workspace-picker/index.tsx");
  const { AgentRow, taskItem } = await load("components/AgentRow.tsx");
  const { noteExecutor } = await load("lib/agents.ts");
  const remote = { name:"node-4567cdef", display_name:"笔记本", online:false, paired:true };
  const other = { ...remote, name:"node-4567cccc", online:true };
  const now = new Date(Date.now() - 2 * 3600 * 1000).toISOString();
  const task = { id:"src", node:remote.name, status:"running", turn_at:now, updated_at:now, activity:"旧工具动作", title:"读书", workspace:"repo" };
  const row = (list, change = {}, feed, dense = false) => {
    const name = computerNames(list ?? []);
    const work = { ...task, ...change };
    return render(h(ComputerProgress.Provider, { value: computerProgress(list, name) },
      h(AgentRow, { a:taskItem(work, {}, name(work.node)), feed, dense, onOpen:assert.fail })));
  };
  const long = [remote, other].map(n => ({...n, display_name:"很长的电脑名称".repeat(8)}));
  assert.match(row(long), /agent-row-sub with-delay">.*node-4567cdef」未连接/);
  const delayedApproval = row(long, {status:"waiting_approval", pending_approvals:1}, {source:"repo", reply:"上轮的旧回复"});
  assert.match(delayedApproval, /activity-item with-delay/);
  assert.match(delayedApproval, /activity-summary">等待审批 · .*node-4567cdef」未连接/);
  assert.doesNotMatch(delayedApproval, /上轮的旧回复/);
  assert.match(row(long, {}, undefined, true), /agent-row-time">等待连接</);
  assert.match(row([{...remote, online:true, syncing_tasks:true}], {}, undefined, true), /agent-row-time">核对进度中</);
  for (const feed of [undefined, { source:"repo", pinned:false }]) {
    const waiting = row([remote, other], {}, feed);
    assert.match(waiting, /笔记本 · node-4567cdef」未连接/);
    assert.doesNotMatch(waiting, /旧工具动作|smark-working|2 小时 0 分|进行中/);
    const syncing = row([{ ...remote,online:true,syncing_tasks:true },other], {}, feed);
    assert.match(syncing, /已连接，正在核对进度/);
    assert.doesNotMatch(syncing, /旧工具动作|smark-working/);
    for (const list of [null, [], [other]]) {
      const missing = row(list, {}, feed);
      assert.match(missing, /暂时无法确认执行电脑的连接/);
      assert.doesNotMatch(missing, /旧工具动作|未连接|笔记本|smark-working/);
    }
    assert.match(row([{ ...remote, online:true }, other], {}, feed), /旧工具动作/);
    assert.match(row([remote, other], { node:other.name }, feed), /旧工具动作/);
    assert.match(row([remote], { status:"queued" }, feed), /笔记本」未连接/);
    assert.match(row([remote], { status:"waiting_approval", pending_approvals:1 }, feed), /等待审批 · 「笔记本」未连接/);
    for (const status of ["idle","done","failed","cancelled"]) {
      assert.doesNotMatch(row([remote], { status }, feed), /旧工具动作|未连接|进度待更新/);
    }
  }
  const self = computerProgress([{ ...remote, this_computer:true }])(remote.name);
  assert.match(self.hint, /本机恢复连接/);
  assert.doesNotMatch(self.hint, /打开小刺/);
  assert.equal(computerNames([])(remote.name), "电脑 4567CDEF");
  const note = { node:remote.name, state:"running", task_status:"running" };
  assert.equal(noteExecutor(note), remote.name);
  for (const state of ["closed","review","needs_user"]) assert.equal(noteExecutor({ ...note, state }), undefined);
});

test("the phone distinguishes a page-only wait from a saved follow-up before tapping", async t => {
  const load = await app(t);
  const { TurnOptions } = await load("packages/composer/TurnStop.tsx");
  const options = pageWait => render(h(TurnOptions, {pageWait, onQueue:assert.fail}));
  assert.match(options(true), /本页等待，离开会取消待发/);
  assert.doesNotMatch(options(true), /排到下一轮/);
  assert.match(options(false), /排到下一轮/);
  assert.doesNotMatch(options(false), /本页等待/);
});

test("project groups retain node IDs and mobile continuation skips closed, hidden and unresumable tasks", async t => {
  const load = await app(t);
  const { recentConversation, sessionProjects } = await load("lib/sessionList.ts");
  const row = {id:"A",node:"local",computer:"书房（主电脑）",workspace:"repo",path:"/work/repo",state:"done",hidden:false};
  const other = {...row,id:"B",node:"node-b",computer:"卧室（本机）"};
  const {choices} = sessionProjects([row,other]);
  assert.equal(choices.length,2);
  assert.match(choices[0].name,/书房（主电脑）/);
  assert.match(choices[1].name,/卧室（本机）/);
  assert.equal(JSON.parse(choices[0].key)[0],"local");
  assert.equal(JSON.parse(choices[1].key)[0],"node-b");
  const session = {id:"A",status:"idle",runtime:"t3",session_id:"thread"};
  assert.equal(recentConversation([row],[session]), row);
  for(const changes of [{status:"done"},{status:"running"},{session_id:""},{parent_id:"p"},{team:{role:"main"}},{pending_approvals:1}]) {
    assert.equal(recentConversation([row],[{...session,...changes}]),undefined);
  }
  assert.equal(recentConversation([{...row,hidden:true},other],[session,{...session,id:"B"}]),other);
  assert.equal(recentConversation([{...row,automatic:true}],[session]),undefined);
});

test("a local notification never focuses a shared session with the same ID", async () => {
  const origin = "http://127.0.0.1:7788";
  const windows = [{ url:origin+path+"/", focus:() => assert.fail("a different workspace must not receive this notification") }];
  const opened = [];
  const self = { registration:{scope:origin+"/"}, addEventListener(){},
    clients:{ matchAll:async () => windows, openWindow:async url => opened.push(url) } };
  const code = readFileSync(new URL("../public/sw.js", import.meta.url), "utf8");
  const click = runInNewContext(code + "\nfocusOrOpen", {self, URL});
  await click("./#/session?id=same");
  assert.deepEqual(opened, [origin + "/?local=1#/session?id=same"]);
  let focused = false;
  windows.push({url:origin+"/", focus:() => { focused = true; }, navigate:url => opened.push(url)});
  await click("./#/today");
  assert.equal(focused, true);
  assert.equal(opened.at(-1), origin + "/?local=1#/today");
  await click("https://other.example/");
  await click(path + "/");
  assert.equal(opened.length, 2);
});

test("disk selection follows management access, including on a shared desktop without native access", async t => {
  const load = await app(t);
  const { WorkspaceSetup } = await load("packages/workspace-picker/index.tsx");
  const { ComputerSelect } = await load("packages/workspace-picker/FolderBrowser.tsx");
  const primary = { name:"local", workspace_host:true, online:true, project_disks:true, project_access:"ready" };
  const laptop = { ...primary, name:"laptop", workspace_host:false, this_computer:true };
  const nodes = [primary, laptop];
  const setup = (nodes,initial) => render(h(WorkspaceSetup,{nodes,initial,Dialog:({children})=>h("div",null,children),actions:{}}));
  for (const target of nodes) {
    const html = setup(nodes,target.name);
    assert.match(html,/从磁盘打开/);
    assert.doesNotMatch(html,/另选本机文件夹/);
    assert.doesNotMatch(setup([{...target,project_disks:false}],target.name),/从磁盘打开/);
    assert.doesNotMatch(setup([{...target,project_access:"restricted"}],target.name),/从磁盘打开/);
  }
  const all = render(h(ComputerSelect, {nodes, value:"", all:true, onChange(){}}));
  assert.match(all,/aria-pressed="true">全部电脑/);
  assert.doesNotMatch(all,/aria-pressed="true"[^>]*>远程/);
});
