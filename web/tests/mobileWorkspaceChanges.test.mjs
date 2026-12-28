import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

const flush = () => new Promise(resolve => setImmediate(resolve));

async function workspace(t) {
  const server = await createServer({ configFile:false, envFile:false, appType:"custom",
    server:{ middlewareMode:true, hmr:false, watch:null }, esbuild:{ jsx:"automatic" }, optimizeDeps:{ noDiscovery:true } });
  t.after(() => {
    t.mock.timers.reset();
    for (const key of ["location", "window", "document", "EventSource"]) delete globalThis[key];
    return server.close();
  });
  globalThis.location = new URL("https://phone.invalid/");
  const { watchWorkspaceIdentity } = await server.ssrLoadModule("/src/App.tsx");
  globalThis.window = new EventTarget();
  globalThis.document = new EventTarget();
  t.mock.timers.enable({ apis:["setTimeout", "setInterval"] });
  return watchWorkspaceIdentity;
}

test("an open Android page follows joining, renaming and leaving without switching the paired phone", async t => {
  const watch = await workspace(t);
  window.LifeAgentPair = {};
  let stream;
  globalThis.EventSource = class extends EventTarget {
    constructor() { super(); stream = this; }
    change(source) { this.dispatchEvent(new MessageEvent("changed", { data:JSON.stringify({source}) })); }
    close() { this.closed = true; }
  };
  const requests = [], updates = [];
  t.mock.method(globalThis, "fetch", (url, init) => new Promise(resolve => {
    requests.push({url, signal:init.signal, reply:info => resolve(Response.json(info))});
  }));
  const stop = watch(30, info => updates.push(info));
  stream.change("nodes");
  stream.change("nodes");
  assert.equal(requests.length, 1);
  const local = {workspace:"笔记本"};
  const joined = {...local, receivesElsewhere:true, sharedWorkspaceName:"书房"};
  requests[0].reply(local);
  await flush();
  assert.equal(requests.length, 2);
  requests[1].reply(joined);
  await flush();
  assert.deepEqual(updates.at(-1), joined);
  stream.change("tasks");
  assert.equal(requests.length, 2);
  // The paired WebView may not deliver an isolated change over SSE.
  t.mock.timers.tick(5000);
  requests[2].reply({...joined, sharedWorkspaceName:"客厅"});
  await flush();
  assert.equal(updates.at(-1).sharedWorkspaceName, "客厅");
  document.hidden = true;
  document.dispatchEvent(new Event("visibilitychange"));
  t.mock.timers.tick(10000);
  assert.equal(requests.length, 3);
  document.hidden = false;
  document.dispatchEvent(new Event("visibilitychange"));
  t.mock.timers.tick(1000);
  requests[3].reply(local);
  await flush();
  assert.deepEqual(updates.at(-1), local);
  stream.change("nodes");
  stop();
  requests[4].reply(joined);
  await flush();
  t.mock.timers.tick(60000);
  assert.equal(requests[4].signal.aborted, true);
  assert.equal(stream.closed, true);
  assert.deepEqual(updates.at(-1), local);
  assert.deepEqual(requests.map(r => r.url), Array(5).fill("/api/device/info"));
});

for (const ios of [false, true]) test((ios ? "iOS" : "Android") + " drops outdated workspace names until a successful refresh", async t => {
  const watch = await workspace(t);
  let status = 200;
  const updates = [];
  const local = {workspace:"Laptop"};
  const joined = {...local,receivesElsewhere:true,sharedWorkspaceName:"Studio"};
  let info = joined;
  if (ios) {
    window.LifeAgentPair = {ios:true, postMessage(raw) {
      const {id} = JSON.parse(raw);
      this.onmessage({data:JSON.stringify({id, status, body:JSON.stringify(info)})});
    }};
  } else {
    globalThis.EventSource = class extends EventTarget { close() {} };
    window.LifeAgentPair = {};
    t.mock.method(globalThis, "fetch", async () => Response.json(info, {status}));
  }
  const stop = watch(30, value => updates.push(value));
  await flush();
  for (const code of [403, 503, 401]) {
    assert.deepEqual(updates.at(-1),joined);
    status = code;
    window.dispatchEvent(new Event("lifeagent:tools"));
    await flush();
    assert.deepEqual(updates.at(-1),{});
    status = 200;
    if (code === 401) info = local;
    t.mock.timers.tick(10000);
    await flush();
    assert.deepEqual(updates.at(-1), info);
  }
  stop();
});

test("iOS coalesces bridge bursts and rechecks quiet changes, without polling desktop pages", async t => {
  const watch = await workspace(t);
  const requests = [], updates = [];
  window.LifeAgentPair = {ios:true, postMessage(raw) {
    const request = JSON.parse(raw);
    requests.push(request.path);
    this.onmessage({data:JSON.stringify({id:request.id, status:200, body:JSON.stringify({workspace:"台式机"})})});
  }};
  const stop = watch(30, info => updates.push(info));
  await flush();
  for (let i = 0; i < 8; i++) window.dispatchEvent(new Event("lifeagent:changed"));
  t.mock.timers.tick(1000);
  await flush();
  assert.equal(updates.length, 2);
  t.mock.timers.tick(29999);
  assert.equal(requests.length, 2);
  t.mock.timers.tick(1);
  await flush();
  assert.deepEqual(requests, Array(3).fill("/api/device/info"));
  stop();
  window.dispatchEvent(new Event("online"));
  t.mock.timers.tick(60000);
  assert.equal(requests.length, 3);

  delete window.LifeAgentPair;
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json({pairing:true}));
  const close = watch(undefined, info => updates.push(info));
  await flush();
  t.mock.timers.tick(60000);
  close();
  assert.equal(fetch.mock.callCount(), 1);
  assert.deepEqual(updates.at(-1), {pairing:true});
});
