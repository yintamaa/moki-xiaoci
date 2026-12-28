import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

for (const mode of ["development", "test", "production"]) test(mode + " preserves errors and never acknowledges a failed write", async t => {
  const server = await createServer({ configFile: false, envFile: false, mode,
    server: { middlewareMode: true, hmr: false, watch: null }, optimizeDeps: { noDiscovery: true } });
  try {
    const { api } = await server.ssrLoadModule("/src/api.ts");
    const transport = t.mock.method(globalThis, "fetch", async () => new Response("", { status: 500 }));
    await assert.rejects(api.counts(), { status: 500 });
    transport.mock.mockImplementation(async () => { throw new TypeError("offline"); });
    await assert.rejects(api.ask("test"), /offline/);
    transport.mock.mockImplementation(async () => Response.json({ approvals: 7 }));
    assert.deepEqual(await api.counts(), { approvals: 7 });
    assert.equal(transport.mock.callCount(), 3);
  } finally {
    await server.close();
  }
});

test("only the requested approval's terminal state can confirm a decision", async t => {
  const server = await createServer({ configFile: false, envFile:false,
    server:{ middlewareMode:true, hmr:false, watch:null }, optimizeDeps:{ noDiscovery:true } });
  t.after(() => server.close());
  const { api, decisionText } = await server.ssrLoadModule("/src/api.ts");
  const transport = t.mock.method(globalThis, "fetch");
  const denied = { id:"one", status:"denied" };
  for (const [status, body, label] of [
    [200, denied, /已拒绝/],
    [409, { approval:denied }, /已在其他设备处理.*拒绝/],
    [409, { approval:{ ...denied, status:"expired" } }, /不再等待/],
    [410, { error:"no link", approval:{ ...denied, status:"pending" } }, /仍显示待审批.*重新读取/],
    [410, { error:"delivery uncertain", approval:denied }, /已记录「拒绝」.*尚未确认收到/],
    [410, { error:"delivery uncertain", approval:{ ...denied, status:"allowed" } }, /已记录「允许」.*尚未确认收到/],
  ]) {
    transport.mock.mockImplementation(async () => Response.json(body, { status }));
    assert.match(decisionText(await api.decide("one", false)), label);
  }
  for (const [status, body] of [[200, { ...denied, id:"different" }], [200, { ...denied, status:"pending" }],
    [409, { approval:{ ...denied, id:"different" } }], [410, { approval:{ id:"one" } }],
    [200, denied], [410, { error:"legacy", approval:{ ...denied, status:"expired" } }],
    [410, { approval:denied }], [410, { error:"", approval:denied }],
    [410, { error:"no link", approval:{ id:"other", status:"pending" } }]]) {
    transport.mock.mockImplementation(async () => Response.json(body, { status }));
    await assert.rejects(api.decide("one", true), /审批结果未确认/);
  }
  assert.equal(transport.mock.callCount(), 15);
});

test("computer changes coalesce and only paired Android pickers recheck in the foreground", async t => {
  const server = await createServer({ configFile: false, envFile: false,
    server: { middlewareMode: true, hmr: false, watch: null }, optimizeDeps: { noDiscovery: true } });
  let stream;
  try {
    const { watchNodes } = await server.ssrLoadModule("/src/api.ts");
    globalThis.window = new EventTarget();
    globalThis.document = new EventTarget();
    globalThis.EventSource = class extends EventTarget {
      constructor() { super(); stream = this; }
      change(source) { this.dispatchEvent(new MessageEvent("changed", { data: JSON.stringify({source}) })); }
      close() { this.closed = true; }
    };
    const pending = [];
    const stop = watchNodes(() => new Promise(resolve => pending.push(resolve)));
    stream.change("tasks");
    assert.equal(pending.length, 0);
    stream.change("nodes");
    stream.change("nodes");
    stream.change("nodes");
    assert.equal(pending.length, 1);
    pending[0]();
    await Promise.resolve();
    assert.equal(pending.length, 2);
    stream.change("nodes");
    stop();
    pending[1]();
    await Promise.resolve();
    assert.equal(pending.length, 2);
    assert.equal(stream.closed, true);

    // The iOS bridge doesn't label event sources. Do not ignore it.
    window.LifeAgentPair = { ios: true };
    let calls = 0;
    t.mock.timers.enable({apis: ["setTimeout", "setInterval"]});
    const detach = watchNodes(async () => { calls++; });
    window.dispatchEvent(new Event("lifeagent:changed"));
    window.dispatchEvent(new Event("lifeagent:changed"));
    t.mock.timers.tick(1000);
    await Promise.resolve();
    assert.equal(calls, 1);
    window.dispatchEvent(new Event("lifeagent:changed"));
    detach();
    t.mock.timers.tick(1000);
    assert.equal(calls, 1);
    window.LifeAgentPair = {};
    let live = false;
    const closeAndroid = watchNodes(async () => { calls++; }, () => live);
    t.mock.timers.tick(5000);
    assert.equal(calls, 1);
    live = true;
    document.hidden = true;
    t.mock.timers.tick(5000);
    assert.equal(calls, 1);
    document.hidden = false;
    t.mock.timers.tick(5000);
    await Promise.resolve();
    assert.equal(calls, 2);
    live = false;
    t.mock.timers.tick(5000);
    assert.equal(calls, 2);
    closeAndroid();
    t.mock.timers.tick(5000);
    assert.equal(calls, 2);
    t.mock.timers.reset();
  } finally {
    delete globalThis.window;
    delete globalThis.document;
    delete globalThis.EventSource;
    await server.close();
  }
});

test("only a failed computer read opts into foreground recovery when counts and SSE remain healthy", async t => {
  const server = await createServer({configFile:false, envFile:false,
    server:{middlewareMode:true, hmr:false, watch:null}, optimizeDeps:{noDiscovery:true}});
  t.after(() => server.close());
  const { watchNodes, retryNodeRead, ApiError } = await server.ssrLoadModule("/src/api.ts");
  assert.ok(retryNodeRead(new TypeError("offline")));
  assert.ok(retryNodeRead(new ApiError(503, "unreachable")));
  for (const reason of [new ApiError(503, "未启用 Agent"), new ApiError(403, "denied"),
    new ApiError(401, "revoked"), new ApiError(404, "gone")]) assert.equal(retryNodeRead(reason), false);
  globalThis.window = new EventTarget();
  globalThis.document = new EventTarget();
  let stream;
  globalThis.EventSource = class extends EventTarget {
    constructor() { super(); stream = this; }
    close() {}
  };
  t.after(() => { delete globalThis.window; delete globalThis.document; delete globalThis.EventSource; });
  t.mock.timers.enable({apis:["setTimeout","setInterval"]});
  let retry = false, calls = 0, finish;
  const stop = watchNodes(async () => {
    calls++;
    await new Promise(resolve => { finish = resolve; });
    retry = false;
  }, undefined, () => retry);
  t.mock.timers.tick(10000);
  assert.equal(calls, 0);
  retry = true;
  document.hidden = true;
  t.mock.timers.tick(5000);
  assert.equal(calls, 0);
  document.hidden = false;
  t.mock.timers.tick(5000);
  assert.equal(calls, 1);
  t.mock.timers.tick(10000);
  assert.equal(calls, 1); // no overlapping reads
  finish();
  await Promise.resolve();
  await Promise.resolve();
  t.mock.timers.tick(10000);
  assert.equal(calls, 1);
  retry = true;
  stream.dispatchEvent(new MessageEvent("changed", { data: JSON.stringify({source:"nodes"}) }));
  assert.equal(calls, 2);
  finish();
  await Promise.resolve();
  await Promise.resolve();
  t.mock.timers.tick(5000);
  assert.equal(calls, 2); // the event already recovered the failed read
  retry = true;
  stop();
  t.mock.timers.tick(10000);
  assert.equal(calls, 2);
});
