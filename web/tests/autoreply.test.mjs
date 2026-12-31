import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { canApprove, reviewRequired } from "../src/packages/autoreply/types.ts";

const pending = { id: "m1", status: "pending", at: 1, draft: "你好", incoming: "早安 <img src=x>" };
const view = { binding: "demo", writable: true, available: true, suffix: "🤖 AI 代答，仅供参考",
  state: { mode: "confirm", revision: 1, tone: "", current: pending } };

test("approvals require the current live target and a non-rehearsal draft", () => {
  assert.ok(canApprove(view, "你好"));
  for (const mode of ["off", "shadow"]) assert.equal(canApprove({ ...view, state: { ...view.state, mode } }, "你好"), false);
  for (const changed of [{ changed: true }, { writable: false }, { binding: "" }]) {
    assert.equal(canApprove({ ...view, ...changed }, "你好"), false);
  }
  for (const text of ["   ", "/agent do", "x".repeat(601), "AI 代答"]) assert.equal(canApprove(view, text), false);
  for (const change of [{ replay: true }, { status: "unknown" }, { status: "sent" }, { status: "superseded" }]) {
    assert.equal(canApprove({ ...view, state: { ...view.state, current: { ...pending, ...change } } }, "你好"), false);
  }
  assert.ok(reviewRequired({ status: "unknown" }));
  assert.equal(reviewRequired({ status: "sent" }), false);
});

test("observation and uncertain delivery expose no send action, show the real destination before approval", async t => {
  const server = await createServer({configFile:false,server:{middlewareMode:true,hmr:false,watch:null},appType:"custom",
    optimizeDeps:{noDiscovery:true},esbuild:{jsx:"automatic"}});
  t.after(() => server.close());
  const { ReplyDialog, ReplyEditor, ReplyLink } = await server.ssrLoadModule("/src/packages/autoreply/index.tsx");
  const list = loaded => renderToStaticMarkup(createElement(ReplyDialog, {rows:[], loaded, channels() {}}));
  assert.doesNotMatch(list(false), /还没有托管的聊天/);
  assert.match(list(false), /class="reply-scroll" role="region"/);
  assert.match(list(true), /还没有托管的聊天.*打开渠道管理/s);
  assert.doesNotMatch(renderToStaticMarkup(createElement(ReplyLink, {known:false})), /关闭/);
  function render(mode, current, rest = {}) {
    return renderToStaticMarkup(createElement(ReplyEditor, { chat:{ id:"demo", kind:"group",title:"设计讨论" },
      view:{ ...view,...rest,state:{ ...view.state,mode,current } }, disabled:false }));
  }
  const off=render("off", undefined);
  assert.match(off,/只对这个聊天生效/);
  assert.match(off,/开启观察学习/);
  assert.match(off,/不含 @所有人/);
  const review=render("auto", pending);
  assert.match(review,/确认发送/);
  assert.match(review,/设计讨论/);
  assert.match(review,/AI 代答/);
  assert.doesNotMatch(review,/<img src=x>/);
  const observation=render("shadow",{...pending,status:"observed",actual:"早呀"});
  assert.match(observation,/早呀/);
  assert.match(observation,/试拟最近一次回复/);
  assert.doesNotMatch(observation,/确认发送/);
  const unknown=render("confirm",{...pending,status:"unknown"});
  assert.doesNotMatch(unknown,/确认发送|重新起草/);
  assert.match(unknown,/已核对，不重发/);
  const lost=render("auto",undefined,{binding:""});
  assert.match(lost,/停止托管/);
  assert.match(lost,/渠道管理/);
});
