import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { createDrafts } from "../src/packages/composer/drafts.ts";
import { draftStorage } from "../src/packages/phone/draftStorage.ts";
import { phoneDrafts } from "../src/packages/phone/durableDrafts.ts";

const name = "life-agent.drafts.v1", task = "task:original";
const write = (drafts, text) => drafts.replace(task, drafts.read(task), {text,fields:{}});

// Separate put from transaction completion so the tests can interrupt the
// interval in which WebView has accepted a write but not committed it.
function phone(t) {
  const local = new Map(), disk = new Map();
  const controls = { pause:false, abort:false, release:undefined };
  const localStorage = {
    getItem:k=>local.get(k) ?? null, setItem:(k,v)=>local.set(k,v), removeItem:k=>local.delete(k),
  };
  const db = {
    close() {},
    transaction(_, mode, options) {
      assert.equal(mode, "readwrite");
      assert.equal(options.durability, "strict");
      let stopped = false, record;
      const tx = {
        abort() { stopped = true; tx.onabort(); },
        objectStore:() => ({
          put(value) { record = value; },
          get(key) {
            const request = {};
            queueMicrotask(() => {
              request.result = disk.get(key);
              request.onsuccess();
              const finish = () => {
                if (stopped) return;
                if (controls.abort) return tx.abort();
                disk.set(key, record);
                tx.oncomplete();
              };
              if (controls.pause) controls.release = finish;
              else finish();
            });
            return request;
          },
        }),
      };
      return tx;
    },
  };
  const indexedDB = { open() {
    const request = { result:db };
    queueMicrotask(() => request.onsuccess());
    return request;
  }};
  for (const [key,value] of Object.entries({
    window:{ localStorage,indexedDB,LifeAgentPair:{} }, navigator:{userAgent:"LifeAgentAndroid/1 LifeAgentDraft/7"},
  })) {
    const old = Object.getOwnPropertyDescriptor(globalThis, key);
    Object.defineProperty(globalThis, key, {value,configurable:true});
    t.after(() => old ? Object.defineProperty(globalThis,key,old) : delete globalThis[key]);
  }
  const start = async (epoch="7", namespace=name, timeout) => {
    const store = phoneDrafts(namespace,epoch,draftStorage(namespace,epoch),timeout);
    const book = createDrafts({storage:store.storage,namespace,ready:store.ready});
    await book.loaded;
    return {store,book};
  };
  const legacy = () => createDrafts({storage:draftStorage(name,"7"), namespace:name});
  return {local,disk,legacy,start,controls,indexedDB};
}

test("phone upgrade commits before removing v1, force-stop restores the original key even with stale localStorage", async t => {
  const {legacy,start,local,disk,controls} = phone(t);
  let now = 100000;
  t.mock.method(Date,"now",()=>now++);
  write(legacy(),"again");
  const stale = local.get(name);
  controls.pause = true;
  const upgrading = start();
  await new Promise(setImmediate);
  assert.equal(local.get(name),stale);
  controls.pause = false;
  controls.release();
  const {book,store} = await upgrading;
  assert.equal(local.has(name),false);
  const request = book.begin(task,book.read(task),()=>"receipt","input");
  assert.equal(await store.flush(),true);
  request.finish("unknown");
  local.set(name,stale);
  const next = await start();
  assert.equal(next.book.read(task).text,"again");
  assert.equal(next.book.read(task).retryKey,"receipt");
  const replay = next.book.begin(task,next.book.read(task),()=>"wrong","input");
  assert.equal(replay.key,"receipt");
  replay.finish("accepted");
  assert.equal(await next.store.flush(),true);
  assert.equal(disk.get(name).value,null);
  local.set(name,stale);
  assert.equal((await start()).book.read(task).text,"");
  write(legacy(),"after rollback");
  assert.equal((await start()).book.read(task).text,"after rollback");
});

test("paired phone drafts cannot move between workspaces or enrollments, even from a delayed old page", async t => {
  const {start,disk} = phone(t);
  const old = await start();
  write(old.book,"first device");
  assert.equal(await old.store.flush(),true);
  assert.equal((await start("7","other")).book.read(task).text,"");
  const fresh = await start("8");
  assert.equal(fresh.book.read(task).text,"");
  assert.equal(disk.get(name).value,null);
  write(fresh.book,"new device");
  assert.equal(await fresh.store.flush(),true);
  write(old.book,"late callback");
  assert.equal(await old.store.flush(),false);
  assert.equal((await start("8")).book.read(task).text,"new device");
});

test("disabled, stuck or aborted database leaves v1 drafts available and reports reduced persistence", async t => {
  const {legacy,start,indexedDB,controls} = phone(t);
  write(legacy(),"before upgrade");
  for (const api of [undefined,{open:()=>({})},indexedDB]) {
    window.indexedDB = api;
    controls.abort = true;
    const {store,book} = await start("7",name,20);
    assert.equal(store.limited(),true);
    assert.equal(book.read(task).text,"before upgrade");
    assert.equal(legacy().read(task).text,"before upgrade");
  }
  controls.abort = false;
  const next = await start();
  assert.equal(next.store.limited(),false);
  assert.equal(next.book.read(task).text,"before upgrade");
});

test("the host waits for phone commit, cancels stale requests and retains a failed retry's original key", async t => {
  const server = await createServer({configFile:false, envFile:false, appType:"custom",
    server:{middlewareMode:true, hmr:false, watch:null}, esbuild:{jsx:"automatic"}, optimizeDeps:{noDiscovery:true}});
  t.after(()=>server.close());
  const {controls,disk} = phone(t);
  const {drafts,draftCommit} = await server.ssrLoadModule("/src/lib/useSessionDraft.ts");
  const {draftRequest} = await server.ssrLoadModule("/src/lib/useTaskDraft.ts");
  await drafts.loaded;
  write(drafts,"first");
  await draftCommit();
  const calls = [];
  const send = () => draftRequest(task,drafts.read(task),async key=>{
    assert.equal(JSON.parse(disk.get(name).value)[0][1].retryKey,key);
    calls.push(key);
    throw Error("disconnected");
  },"input");
  controls.pause = true;
  const first = send();
  await new Promise(setImmediate);
  assert.deepEqual(calls,[]);
  controls.pause = false;
  controls.release();
  await assert.rejects(first,/disconnected/);
  controls.abort = true;
  await assert.rejects(send(),/消息尚未发出/);
  assert.equal(drafts.read(task).retryKey,calls[0]);
  controls.abort = false;
  await assert.rejects(send(),/disconnected/);
  assert.equal(calls.length,2);
  assert.equal(calls[0],calls[1]);
  controls.pause = true;
  const stale = send();
  await new Promise(setImmediate);
  controls.pause = false;
  controls.release();
  write(drafts,"edited");
  await assert.rejects(stale,/草稿已变化/);
  assert.equal(calls.length,2);
  assert.equal(drafts.read(task).text,"edited");
});

test("a paired phone without a working transaction store must not ask the Hub to remove a queued message", async t => {
  const server = await createServer({configFile:false,envFile:false,server:{middlewareMode:true,hmr:false,watch:null},
    optimizeDeps:{noDiscovery:true},appType:"custom"});
  t.after(() => server.close());
  phone(t);
  window.indexedDB = undefined;
  const {drafts,withdrawalCommit} = await server.ssrLoadModule("/src/lib/useSessionDraft.ts");
  const {createWithdrawals} = await server.ssrLoadModule("/src/packages/composer/withdrawal.ts");
  await drafts.loaded;
  write(drafts,"Y");
  const calls = [];
  const op = createWithdrawals(drafts, {
    newKey:() => "key", commit:withdrawalCommit, uncertain:() => false,
    async withdraw() { calls.push("withdraw"); }, async saved() { calls.push("saved"); },
  });
  assert.equal(await op.start("original",{id:"ticket",text:"X"},true),"blocked");
  assert.equal(op.current("original"),undefined);
  assert.equal(drafts.read(task).text,"Y");
  assert.deepEqual(calls,[]);
});

test("when the merge and the next edit both fail to save, keep the phone warning and the last usable receipt", async t => {
  const {start,controls} = phone(t);
  const {store,book} = await start();
  const {createWithdrawals} = await import("../src/packages/composer/withdrawal.ts");
  write(book,"Y");
  assert.equal(await store.flush(),true);
  const acks = [];
  const port = {
    newKey:() => "original-op", uncertain:() => false, commit:store.flush,
    async withdraw() { controls.abort = true; },
    async saved(_,key) { acks.push(key); },
    async receipt() { return {text:"X"}; },
  };
  const first = createWithdrawals(book,port);
  assert.equal(await first.start("original",{id:"ticket",text:"X"},true),"unsaved");
  assert.equal(book.read(task).text,"Y\nX");
  assert.equal(store.limited(),true);
  write(book,"Y\nX\nunsaved");
  assert.equal(await store.flush(),false);
  assert.equal(store.limited(),true);
  assert.deepEqual(acks,[]);
  controls.abort = false;
  const next = await start();
  assert.equal(next.book.read(task).text,"Y");
  const second = createWithdrawals(next.book,{...port,commit:next.store.flush});
  assert.equal(second.current("original"),"original-op");
  assert.equal(await second.check("original","original-op"),"restored");
  assert.equal(next.book.read(task).text,"Y\nX");
  assert.deepEqual(acks,["original-op"]);
});
