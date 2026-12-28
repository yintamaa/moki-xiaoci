import test from "node:test";
import assert from "node:assert/strict";
import { historyKey, lineEdit, recall, sentMessages } from "../src/packages/composer/history.ts";
import { createDrafts, selectedDraft } from "../src/packages/composer/drafts.ts";
import { createOutbox } from "../src/packages/composer/outbox.ts";

test("history excludes tool output, assembled source material and delegated prompts, but keeps direct follow-ups", () => {
  const events = [
    { seq: 1, type: "user", payload: { text: "第一条指令" } },
    { seq: 2, type: "text", payload: { text: "回复" } },
    { seq: 3, type: "tool_result", payload: { text: "工具结果" } },
    { seq: 4, type: "user", payload: { text: "转交材料", mode: "priority" } },
    { seq: 5, type: "user", payload: { text: " " } },
    { seq: 6, type: "user", payload: { text: "  修改要求", mode: "steer" } },
    { seq: 7, type: "user", payload: { text: "继续" } },
  ];
  assert.deepEqual(sentMessages(events), ["第一条指令", "  修改要求", "继续"]);
  assert.deepEqual(sentMessages(events, true), ["  修改要求", "继续"]);
  assert.deepEqual(sentMessages(events.slice(-1), true), ["继续"]);
});

test("Up/Down and Ctrl+P/N browse a stable snapshot and return to the draft caret", () => {
  const messages = ["最早", "  两行\r\n  内容 🐾", "最近", " ", "最近"];
  const draft = "未写完的草稿";
  let cursor;
  const key = (name, ctrl = false) => {
    cursor = recall(cursor, historyKey(name, ctrl), draft, cursor ? 99 : 3, messages);
    return cursor ? cursor.items[cursor.index] : draft;
  };
  assert.equal(key("ArrowDown"), draft);
  assert.equal(key("ArrowUp"), "最近");
  messages.push("另一端新发的");
  assert.equal(key("p", true), "  两行\n  内容 🐾");
  assert.equal(key("ArrowUp"), "最早");
  assert.equal(key("ArrowUp"), "最早");
  assert.equal(key("n", true), "  两行\n  内容 🐾");
  assert.equal(key("ArrowDown"), "最近");
  assert.equal(cursor.caret, 3);
  assert.equal(key("ArrowDown"), draft);
  assert.equal(key("ArrowUp"), "另一端新发的");
  assert.equal(key("Escape"), draft);
  assert.equal(cursor, undefined);
  assert.equal(historyKey("ArrowUp", true), undefined);
  assert.equal(historyKey("p", false), undefined);
});

test("reverse search uses the draft, ignores case, and restores the exact query", () => {
  const messages = ["看 PR 12", "编译", "PR 15", "合并", "  "];
  const first = recall(undefined, "search", " pr ", 4, messages);
  assert.deepEqual(first.items, ["PR 15", "看 PR 12"]);
  const second = recall(first, "search", " pr ", 5, []);
  assert.equal(second.index, 1);
  assert.equal(second.caret, 4);
  assert.equal(recall(second, historyKey("g", true), "", 0, messages), undefined);
  assert.equal(recall(undefined, "search", "not there", 0, messages), undefined);
  assert.equal(recall(undefined, "older", "", 0, ["", "\n"]), undefined);
});

test("line editing stays inside this line and preserves system shortcuts", () => {
  const text = "上句\n前半 👩🏽‍💻  后半\n下一句";
  const caret = text.indexOf("后");
  const end = text.indexOf("\n下一");
  const edit = (key, pos = caret, apple = true) => lineEdit(key, apple, text, pos, "取回");
  assert.deepEqual(edit("a"), { move: 3 });
  assert.deepEqual(edit("e"), { move: end });
  assert.deepEqual(edit("u"), { from: 3, to: caret, insert: "" });
  assert.deepEqual(edit("k"), { from: caret, to: end, insert: "" });
  assert.deepEqual(edit("k", end), { from: end, to: end + 1, insert: "" });
  assert.deepEqual(edit("w"), { from: text.indexOf("👩"), to: caret, insert: "" });
  assert.deepEqual(edit("y"), { from: caret, to: caret, insert: "取回" });
  assert.deepEqual(lineEdit("u", true, "\n空行", 0, ""), { from: 0, to: 0, insert: "" });
  for (const key of ["a", "k", "w", "y"]) assert.equal(edit(key, caret, false), undefined);
  for (const key of ["c", "v", "x", "z"]) assert.equal(edit(key), undefined);
});

test("only sending a recalled line writes it, and a lost receipt stays bound to that line", () => {
  let stored;
  const storage = () => ({
    setItem: (_, data) => { stored = data; }, getItem: () => stored, removeItem: () => { stored = null; },
  });
  const book = createDrafts({ storage });
  const key = "this";
  book.replace(key, book.read(key), { text: "草稿", fields: { model: "example" } });
  const selected = selectedDraft(book.read(key), "上一条");
  assert.equal(book.read(key).text, "草稿");
  assert.equal(createDrafts({ storage }).read(key).text, "草稿");
  assert.equal(stored.includes("上一条"), false);
  const op = book.begin(key, selected, () => "id", "input");
  assert.equal(book.read(key).text, "上一条");
  assert.equal(stored.includes("草稿"), false);
  op.finish("unknown");
  const next = createDrafts({ storage });
  const locked = next.read(key);
  assert.equal(locked.text, "上一条");
  assert.equal(locked.fields.model, "example");
  assert.equal(selectedDraft(locked, "不能替换"), locked);
  const retry = next.begin(key, locked, () => assert.fail("new key"), "input");
  assert.equal(retry.key, "id");
  retry.finish("accepted");
  assert.equal(next.read(key).text, "");
});

test("stale recalls cannot overwrite changes from another editor or a newer send", () => {
  const book = createDrafts();
  const selection = selectedDraft(book.read("a"), "上一句");
  book.replace("a", book.read("a"), { text: "取回的待发", fields: {} });
  assert.equal(book.begin("a", selection, () => "unsafe"), undefined);
  assert.equal(book.read("a").text, "取回的待发");
  const op = book.begin("b", selectedDraft(book.read("b"), "第一句话"), () => "one");
  op.finish("rejected");
  assert.equal(book.read("b").text, "第一句话");
  const next = book.begin("b", book.read("b"), () => "two");
  book.replace("b", book.read("b"), { text: "新草稿", fields: {} });
  next.finish("accepted");
  assert.equal(book.read("b").text, "新草稿");
});

test("a native window sends exactly the previewed text and never reuses a receipt for a different line", () => {
  const box = createOutbox("原稿");
  const op = box.begin("send", () => "id", "thread", "旧消息");
  assert.equal(box.snapshot().text, "旧消息");
  box.finish(op, "unknown");
  assert.equal(box.begin("send", () => "other", "thread", "原稿"), undefined);
  const retry = box.begin("send", () => "other", "thread", "旧消息");
  assert.equal(retry, op);
  box.finish(retry, "ok");
  assert.equal(box.snapshot().text, "");
});
