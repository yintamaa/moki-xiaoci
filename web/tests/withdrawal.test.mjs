import { test } from "node:test";
import assert from "node:assert/strict";
import { createDrafts } from "../src/packages/composer/drafts.ts";
import { createWithdrawals, withdrawalKey } from "../src/packages/composer/withdrawal.ts";

const pending = { id:"ticket-X", text:"原文 X", effort:"high" };
const later = { id:"ticket-Z", text:"later Z" };
const original = { text:pending.text, effort:pending.effort };
const lost = Error("lost reply");
const data = text => ({ text, fields:{} });
const write = (book, key, text) => book.replace(key, book.read(key), data(text));
const marker = withdrawalKey("A");

function fixture(overrides = {}) {
  const values = new Map(), events = [], history = [];
  const db = {
    getItem: name => values.get(name) ?? null,
    setItem(name, value) { values.set(name, value); history.push(value); },
    removeItem(name) { values.delete(name); history.push(null); },
  };
  let serial = 0;
  const port = {
    newKey: () => "op-" + ++serial,
    commit() { events.push(["commit"]); return Promise.resolve(true); },
    async withdraw(...args) { events.push(["withdraw", ...args]); throw lost; },
    async receipt(...args) { events.push(["receipt", ...args]); return original; },
    async saved(...args) { events.push(["saved", ...args]); },
    uncertain: e => e === lost,
    ...overrides,
  };
  const open = (namespace = "desk1") => {
    const book = createDrafts({storage: () => db, namespace});
    return { book, op:createWithdrawals(book, port) };
  };
  return { open, events, history, db, port };
}

test("after a lost withdrawal a cold editor checks the first task and key without sending or withdrawing the replacement", async () => {
  const { open, events, history } = fixture();
  const { op, book } = open();
  write(book,"task:A","半句 Y");
  write(book,"task-effort:A",":low");
  assert.equal(await op.start("A",pending,true),"unknown");
  const key = op.current("A");
  assert.equal(key,"op-1");
  assert.doesNotMatch(JSON.stringify(history),/ticket-X|原文 X|high/);
  const cold = open();
  assert.equal(cold.op.current("A"),key);
  assert.equal(open("desk2").op.current("A"),undefined);
  assert.equal(await cold.op.start("A",later,true),"changed");
  assert.equal(await cold.op.check("B",key),"changed");
  assert.deepEqual(events,[["commit"],["withdraw","A",pending.id,key,true]]);
  const writes = history.length;
  assert.equal(await cold.op.check("A",key),"restored");
  assert.equal(history.length,writes+1);
  assert.deepEqual(events.slice(2),[["receipt","A",key],["commit"],["saved","A",key]]);
  assert.equal(cold.op.current("A"),undefined);
  assert.equal(await cold.op.check("A",key),"changed");
  assert.equal(open().book.read("task:A").text,"半句 Y\n原文 X");
  assert.equal(open().book.read("task-effort:A").text,":low");
  assert.equal(open().op.current("A"),undefined);
  assert.doesNotMatch(JSON.stringify(history),/ticket-X|ticket-Z/);
});

test("the current draft survives a delayed check, invalid receipts, two replies, and a late failure to acknowledge", async () => {
  const { open, port, events } = fixture();
  const { op, book } = open();
  await op.start("A",pending,true);
  const id = op.current("A");
  port.receipt = async () => { throw Error("404"); };
  await assert.rejects(op.check("A",id),/404/);
  for (const bad of [undefined,{}, {text:"  "}, {text:"X",effort:1}]) {
    port.receipt = async () => bad;
    assert.equal(await op.check("A",id),"invalid");
  }
  let reply;
  port.receipt = () => new Promise(resolve => { reply = resolve; });
  const late = op.check("A",id);
  port.receipt = async () => original;
  port.saved = async () => { throw Error("disconnected"); };
  write(book,"task:A","new text");
  assert.equal(await op.check("A",id),"restored");
  reply(original);
  assert.equal(await late,"changed");
  assert.equal(open().book.read("task:A").text,"new text\n原文 X");
  assert.equal(events.filter(([name]) => name === "withdraw").length,1);
});

test("a new draft inherits the exact reasoning choice with a single storage write after the response", async () => {
  for (const effort of ["high","",undefined]) {
    const { open, history } = fixture({withdraw:async () => {}});
    const { op, book } = open();
    write(book,"task-effort:A",":low");
    assert.equal(await op.start("A",{...pending,effort},true),"restored");
    assert.equal(history.length,3);
    assert.equal(open().book.read("task-effort:A").text,effort === undefined ? "" : ":"+effort);
    assert.equal(open().book.read("task:A").text,pending.text);
    assert.equal(open().op.current("A"),undefined);
  }
});

test("storage and paired-device failures never remove a message or confirm a lost local save", async () => {
  for (const failure of ["quota","before","after"]) {
    let n = 0;
    const { events, open, db } = fixture({
      commit: async () => ++n !== (failure === "after" ? 2 : 1),
      async withdraw() { events.push("sent"); },
    });
    const { op, book } = open();
    if (failure === "quota") db.setItem = () => { throw Error("quota"); };
    const after = failure === "after";
    assert.equal(await op.start("A",pending,true),after ? "unsaved" : "blocked");
    assert.deepEqual(events,after ? ["sent"] : []);
    assert.equal(book.read("task:A").text,after ? pending.text : "");
    assert.equal(op.current("A"),undefined);
  }
});

test("legacy retry is confined to memory and repeats only the original withdrawal with its original key", async () => {
  const { open, port, history, events } = fixture();
  const { op, book } = open();
  write(book,"task:A","Y");
  assert.equal(await op.start("A",pending,false),"unknown");
  assert.equal(op.legacy("A").text,pending.text);
  assert.equal(open().op.current("A"),undefined);
  assert.doesNotMatch(JSON.stringify(history),/ticket-X|原文 X|op-1/);
  port.withdraw = async (...args) => { events.push(["withdraw",...args]); };
  assert.equal(await op.start("A",later,false),"changed");
  assert.equal(await op.check("A",op.current("A")),"restored");
  assert.deepEqual(events,[["withdraw","A",pending.id,"op-1",false],["withdraw","A",pending.id,"op-1",false],["commit"]]);
  assert.equal(open().book.read("task:A").text,"Y\n原文 X");
});

test("an unrelated send receipt and a new withdrawal cannot be overwritten by old replies or stale dismissal", async () => {
  const { open, events } = fixture();
  const { op, book } = open();
  const hold = () => book.replace("task:A",book.read("task:A"),{...data("Y"),retryKey:"send-op"});
  hold();
  assert.equal(await op.start("A",pending,true),"sending");
  assert.equal(events.length,0);
  write(book,"task:A","edited");
  await op.start("A",pending,true);
  hold();
  assert.equal(await op.check("A","op-1"),"sending");
  assert.equal(book.read("task:A").retryKey,"send-op");
  assert.equal(events.length,2);
  write(book,"task:A","edited");
  op.forget("A","op-1");
  assert.equal(open().op.current("A"),undefined);
  await op.start("A",later,true);
  op.forget("A","op-1");
  assert.equal(await op.check("A","op-1"),"changed");
  assert.equal(open().op.current("A"),"op-2");
  assert.equal(open().book.read("task:A").text,"edited");
});

test("a refused withdrawal releases its slot and stale multi-draft writes are all or nothing", async () => {
  const { open, history } = fixture({withdraw:async () => { throw Error("changed"); }});
  const { op, book } = open();
  await assert.rejects(op.start("A",pending,true),/changed/);
  assert.equal(open().op.current("A"),undefined);
  const a = {key:marker,before:book.read(marker),next:data("new-key")};
  const b = {key:"task:A",before:book.read("task:A"),next:data("old")};
  write(book,"task:A","edited");
  const writes = history.length;
  assert.equal(book.replaceMany([a,b]),false);
  assert.equal(book.replaceMany([a,a]),false);
  assert.equal(history.length,writes);
  assert.equal(book.read(marker).text,"");
  assert.equal(book.read("task:A").text,"edited");
});

test("when storage fills only on the final write, reload keeps the old draft and original recovery ID", async () => {
  const { open, port, db, events } = fixture();
  const { book, op } = open();
  write(book,"task:A","Y");
  write(book,"task:B","separate");
  const save = db.setItem;
  port.withdraw = async () => { db.setItem = () => { throw Error("quota"); }; };
  assert.equal(await op.start("A",pending,true),"unsaved");
  assert.equal(book.read("task:A").text,"Y\n原文 X");
  assert.equal(book.limited(),true);
  assert.equal(events.some(([mode]) => mode === "saved"),false);
  db.setItem = save;
  const cold = open();
  assert.equal(cold.book.read("task:B").text,"separate");
  assert.equal(cold.book.read("task:A").text,"Y");
  assert.equal(cold.op.current("A"),"op-1");
  assert.equal(await cold.op.check("A","op-1"),"restored");
  assert.equal(open().book.read("task:A").text,"Y\n原文 X");
  assert.equal(open().op.current("A"),undefined);
  assert.deepEqual(events.filter(([mode]) => mode === "saved"),[["saved","A","op-1"]]);
});

test("a failed attempt to store a recovery ID leaves earlier committed edits on disk", async () => {
  const { open, db, events } = fixture();
  const { book, op } = open();
  write(book,"task:A","Y");
  db.setItem = () => { throw Error("quota"); };
  assert.equal(await op.start("A",pending,true),"blocked");
  assert.equal(open().book.read("task:A").text,"Y");
  assert.equal(open().op.current("A"),undefined);
  assert.deepEqual(events,[]);
});

test("further edits during a persistent quota error cannot erase the last recoverable snapshot", async () => {
  for (const stage of ["before-check","after-check"]) {
    const { open, db } = fixture();
    const first = open();
    write(first.book,"task:A","Y");
    await first.op.start("A",pending,true);
    const { op, book } = open();
    const save = db.setItem;
    db.setItem = () => { throw Error("quota"); };
    if (stage === "after-check") assert.equal(await op.check("A","op-1"),"unsaved");
    write(book,"task:A",book.read("task:A").text + "!");
    write(book,"task:B","another edit");
    db.setItem = save;
    const cold = open();
    assert.equal(cold.op.current("A"),"op-1");
    assert.equal(cold.book.read("task:A").text,"Y");
    assert.equal(await cold.op.check("A","op-1"),"restored");
    assert.equal(open().book.read("task:A").text,"Y\n原文 X");
  }
});
