import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { listReader, snapshotReader, watchFeeds } from "../src/packages/session-sync/feeds.ts";

test("task and outside changes reuse only the exact base, in server order", async () => {
  const initial = [{ id: "a" }, { id: "b" }, { id: "c" }];
  const replies = [
    { cursor: "one", items: initial }, undefined,
    { cursor: "two", base: "one", items: [[2,1], {id:"b", status:"done"}, [0,1]] },
    { cursor: "three", base: "two", items: [[1,2]] },
    { cursor: "four", items: [] },
    [{id:"legacy"}], { cursor: "reset", items: initial },
  ];
  const seen = [];
  const read = listReader(async cursor => { seen.push(cursor); return replies.shift(); });
  const first = await read();
  assert.equal(await read(), first);
  const next = await read();
  assert.equal(next[0], initial[2]);
  assert.equal(next[2], initial[0]);
  assert.deepEqual(next[1], {id:"b", status:"done"});
  assert.deepEqual(await read(), next.slice(1));
  assert.deepEqual(await read(), []);
  assert.deepEqual(await read(), [{id:"legacy"}]);
  assert.deepEqual(await read(), initial);
  assert.deepEqual(seen, ["", "one", "one", "two", "three", "four", ""]);
});

test("malformed ranges, absent snapshots and revoked reads discard the cursor", async () => {
  for (const update of [
    { cursor:"x", base:"wrong", items:[[0,1]] }, { cursor:"x", items:[[0,1]] },
    ...[[1,1], [0,0], [0,-1], [-1,1], [0,1.5], [0,1,1], [0,Number.MAX_SAFE_INTEGER], null]
      .map(range => ({ cursor:"x", base:"one", items:[range] })),
    new Error("denied"),
  ]) {
    const queue = [undefined, { cursor:"one", items:[{id:"a"}] }, update, []];
    const seen = [];
    const read = listReader(async cursor => {
      seen.push(cursor);
      const reply = queue.shift();
      if (reply instanceof Error) throw reply;
      return reply;
    });
    await assert.rejects(read());
    await read();
    await assert.rejects(read());
    assert.deepEqual(await read(), []);
    assert.deepEqual(seen, ["", "", "one", ""]);
  }
});

test("an aborted or older read cannot replace a newer task snapshot", async () => {
  const queue = [];
  const read = snapshotReader(cursor => new Promise(resolve => queue.push({cursor, resolve})));
  const one = read(), two = read();
  queue[1].resolve({ cursor:"new", value:{id:2} });
  assert.deepEqual(await two, {id:2});
  queue[0].resolve({ cursor:"old", value:{id:1} });
  await one;
  const controller = new AbortController();
  const three = read(controller.signal);
  controller.abort();
  queue[2].resolve({ cursor:"discard", value:{id:3} });
  await three;
  const final = read();
  assert.equal(queue[3].cursor,"new");
  queue[3].resolve(undefined);
  assert.deepEqual(await final, {id:2});
});

for (const saveData of [false, true]) test("only dirty foreground lists refresh, saveData=" + saveData, t => {
  t.mock.timers.enable({apis:["setTimeout","setInterval"]});
  let notify, visible = true;
  const calls = [];
  const stop = watchFeeds({
    subscribe: cb => { notify=cb; return () => {notify=undefined;}; },
    visible: () => visible, counts: () => calls.push("counts"), tasks: () => calls.push("tasks"),
    outside: () => calls.push("outside"), periodic: () => calls.push("all"), seconds:30, saveData,
  });
  const tick = ms => t.mock.timers.tick(ms);
  for (let i=0;i<100;i++) notify("tasks");
  const delay = saveData ? 2000 : 600;
  tick(delay-1);
  assert.deepEqual(calls,[]);
  tick(1);
  assert.deepEqual(calls.splice(0), ["counts","tasks"]);
  notify("knowledge"); notify("workflows"); tick(delay);
  assert.deepEqual(calls.splice(0),["counts"]);
  notify("outside"); notify("nodes"); tick(delay);
  assert.deepEqual(calls.splice(0),["outside"]);
  notify("outside"); notify("tasks"); tick(delay);
  assert.deepEqual(calls.splice(0),["counts","tasks","outside"]);
  notify("tasks");
  visible=false;
  tick(120000);
  notify("outside"); tick(delay);
  assert.deepEqual(calls,[]);
  visible=true;
  notify(); tick(600);
  assert.deepEqual(calls.splice(0), ["counts","tasks","outside"]);
  tick(30000);
  assert.deepEqual(calls.splice(0),saveData ? [] : ["all"]);
  tick(30000);
  assert.deepEqual(calls.splice(0),["all"]);
  notify("tasks");
  stop();
  tick(60000);
  assert.equal(notify, undefined);
  assert.deepEqual(calls,[]);
});

test("workbench reads use the new feed, respect denial, and retain both origin limits with an older Hub", async t => {
  const server = await createServer({configFile:false, envFile:false,
    server:{middlewareMode:true, hmr:false, watch:null}, optimizeDeps:{noDiscovery:true}});
  t.after(() => server.close());
  const {api} = await server.ssrLoadModule("/src/api.ts");
  let status = 200;
  const paths = [];
  const summaries = [{id:"manual",result_preview:"preview"}];
  t.mock.method(globalThis,"fetch",async path => {
    const url = new URL(path,"http://localhost");
    paths.push(path);
    if (url.pathname==="/api/task-feed") {
      if (status !== 200) return new Response(null, {status});
      return url.searchParams.get("cursor") === "abc" ? new Response(null,{status:204})
        : Response.json({cursor:"abc",items:summaries});
    }
    assert.equal(url.pathname,"/api/tasks");
    assert.equal(url.searchParams.get("children"), "1");
    switch (url.searchParams.get("origin")) {
      case "manual": return Response.json([{id:"manual"}]);
      case "automatic": return Response.json(Array.from({length:100},(_,i)=>({id:"a"+i})));
      case "approvals": return Response.json([{id:"a2"},{id:"old"}]);
    }
    throw Error("unknown request");
  });
  const first = await api.taskFeed();
  assert.deepEqual(first,summaries);
  assert.equal(await api.taskFeed(),first);
  for (status of [403,401,503]) await assert.rejects(api.taskFeed(),{status});
  assert.equal(paths.length,5);
  status = 404;
  const legacy=await api.taskFeed();
  assert.equal(legacy.length,102);
  assert.equal(legacy[101].id,"old");
  assert.equal(paths.length,9);
});
