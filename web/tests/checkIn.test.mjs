import test from "node:test";
import assert from "node:assert/strict";
import { checkInHref, currentItem, latestCheckIn } from "../src/packages/priority/checkIn.ts";

const home = { personal: true, id: "same/name", revision: 3 };
const snap = { next: "late", first: home };
const item = { ...home, state: "open", day: "2026-12-25", rank: 0, due: 0, title: "准备交付", reason: "个人待办" };
const chat = { ...item, personal: false, title: "只属于聊天" };
const resolve = (c, items) => currentItem(c, items, "2026-12-26", 100);
const receipt = h => "#/session?id=original&event=" + (h.reply || h.request);

test("return to the one item still matching the current date, version and scope", () => {
  assert.equal(resolve(snap, [chat, item]), item);
  assert.equal(checkInHref(snap, item, receipt), "#/personal?item=same%2Fname");
  assert.equal(checkInHref(snap, undefined, receipt), "#/today");
  const source = { ...snap, first: { ...home, personal: false } };
  assert.equal(resolve(source, [item, chat]), chat);
  assert.equal(checkInHref(source, chat, receipt), "#/today?highlight=same%2Fname&revision=3");
  for (const change of [{ state: "waiting" }, { reason: "对方已撤销" }, { revision: 4 },
    { personal: false }, { day: "2026-12-27" }, { handoff: { state: "working", revision: 3 } }]) {
    assert.equal(resolve(snap, [{ ...item, ...change }]), undefined);
  }
  const deadline = { ...item, day: "2026-12-26", due: 150 };
  const urgent = { ...snap, next: "urgent" };
  assert.equal(resolve(urgent, [deadline]), deadline);
  assert.equal(currentItem(urgent, [deadline], "2026-12-26", 151), undefined);
  assert.equal(resolve({ ...snap, next: "decide_item" }, [item]), undefined);
});

test("a finished draft links to that exact reply, never a newer handoff", () => {
  const ready = { next: "reply", first: home };
  const row = { ...item, handoff: { task: "original", revision: 3, state: "replied", reply: 18, request: 15 } };
  assert.equal(resolve(ready, [row]), row);
  assert.equal(checkInHref(ready, row, receipt), "#/session?id=original&event=18");
  for (const h of [{ revision: 4 }, { reply: 0 }, { state: "check" }])
    assert.equal(resolve(ready, [{ ...row, handoff: { ...row.handoff, ...h } }]), undefined);
  assert.equal(checkInHref({ next: "plan" }), "#/today?focus=decisions");
  assert.equal(checkInHref({ next: "running" }), "#/today?focus=activity");
  assert.equal(checkInHref({ next: "workflow" }), "#/agents?tab=runs");
  const marker = { type: "today_context", seq: 4 };
  assert.equal(latestCheckIn([{ ...marker, seq: 2 }, marker, { type: "result" }]), marker);
  assert.equal(latestCheckIn([{ type: "result" }]), undefined);
});
