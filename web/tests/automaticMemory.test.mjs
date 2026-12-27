import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

async function load(t, name) {
  const server = await createServer({ configFile: false, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, hmr: false, watch: null }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  return server.ssrLoadModule("/src/packages/" + name);
}

test("memory has scope and undo, no speculative confirmation or stale title", async t => {
  const { MemoryReceipt, MemoryContext, LearningSwitch, audience, memoryError } = await load(t, "memory");
  assert.equal(audience({ project: "repo" }), "仅小刺 · #repo");
  assert.equal(audience({ shared: true, project: "repo" }), "项目 repo");
  const receipt = { action: "saved", id: "a", updated: 10, project: "repo", shared: true };
  const render = props => renderToStaticMarkup(createElement(MemoryReceipt, { receipt, href: "#/memory", ...props }));
  assert.match(render(), /已记住.*项目 repo.*撤销/);
  assert.doesNotMatch(render(), /确认/);
  assert.match(render({ receipt: { id: "b", updated: 17, action: "inferred" } }), /3 个话题.*仅小刺.*撤销/);
  assert.doesNotMatch(render({ changed: true }), /撤销/);
  assert.doesNotMatch(render({ receipt: { action: "paused" } }), /已记住/);
  assert.match(render({ receipt: { action: "failed" } }), /未能保存/);
  assert.match(render({ receipt: { action: "forgotten", id: "x", updated: 11 } }), /已移入归档.*撤销/);
  assert.match(memoryError(new Error("403")), /当前连接无权修改记忆/);
  assert.match(memoryError(new Error("已有新版")), /已有新版/);
  assert.equal(render({ receipt: undefined }), "");
  const references = renderToStaticMarkup(createElement(MemoryContext, { items: [
    { id: "old", updated: 1 }, { id: "active", title: "核对<版本>", project: "repo", updated: 2 }
  ] }));
  assert.match(references, /2 条记忆/);
  assert.match(references, /原版本已变更或移除/);
  assert.match(references, /核对&lt;版本&gt;/);
  const paused = renderToStaticMarkup(createElement(LearningSwitch, { enabled: false, busy: false }));
  assert.match(paused, /role="switch" aria-label="自动记忆" aria-checked="false"/);
  assert.match(paused, /跳过暂停期间/);
});

test("only built-in memory attribution changes with the interface language", async t => {
  const server = await createServer({ configFile: false, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, hmr: false, watch: null }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { memorySource, audience } = await server.ssrLoadModule("/src/packages/memory");
  const { initLanguage, selectLanguage } = await server.ssrLoadModule("/src/packages/language/locale.ts");
  const { english } = await server.ssrLoadModule("/src/i18n/en.ts");
  initLanguage(english);
  selectLanguage("en");
  assert.equal(memorySource("自动记忆 · a", "a"), "Automatic memory");
  assert.equal(memorySource("三个话题的相同偏好 · a", "a"), "Same preference in 3 topics");
  assert.equal(memorySource("独立复核通过 · a", "a"), "Passed independent review");
  assert.equal(memorySource("今天 · 原文", "a"), "今天 · 原文");
  assert.equal(memorySource("自动记忆 · 备忘", "a"), "自动记忆 · 备忘");
  assert.equal(audience({ shared: true, project: "今天" }), "Project 今天");
  selectLanguage("zh-CN");
  assert.equal(memorySource("自动记忆 · a", "a"), "自动记忆");
});

test("team action freezes the shown members and respects plan-only, IM and changed recipients", async t => {
  const { dispatchChoice } = await load(t, "team-dispatch");
  const team = { id: "example", members: ["dev", "test"] };
  const current = dispatchChoice("lead", team, false);
  assert.deepEqual(current.fields, { team_id: "example", team_target: { agent: "lead", members: ["dev", "test"] }, auto_start: true });
  const plan = { recipient: current.recipient, execute: false };
  assert.equal(dispatchChoice("lead", team, false, plan).execute, false);
  assert.equal(dispatchChoice("lead", team, true).execute, false);
  assert.equal(dispatchChoice("lead", undefined, true).execute, false);
  assert.equal(dispatchChoice("lead", undefined, false).execute, true);
  assert.equal(dispatchChoice("", undefined, false).execute, false);
  const consent = { recipient: current.recipient, execute: true };
  for (const change of [dispatchChoice("other", team, false, consent),
    dispatchChoice("lead", { ...team, members: ["new"] }, false, consent),
    dispatchChoice("lead", team, true, consent)]) assert.equal(change.execute, false);
});

test("a live correction retires the earlier undo button and stale context label", async t => {
  const { appendMemoryEvents } = await load(t, "memory");
  const initial = [
    { payload: { memory: { id: "old", action: "saved" } } },
    { payload: { included: [{ id: "old", title: "旧版" }, { id: "other", title: "其他" }] } },
  ];
  const events = appendMemoryEvents(initial, [{ payload: { memory: { id: "new", action: "replaced", replaced_id: "old" } } }]);
  assert.equal(events[0].payload.memory_changed, true);
  assert.equal(events[1].payload.included[0].title, undefined);
  assert.equal(events[1].payload.included[1].title, "其他");
  assert.equal(events[2].payload.memory_changed, undefined);
  assert.equal(initial[1].payload.included[0].title, "旧版");
  const forgotten = appendMemoryEvents(initial, [{payload:{memory:{id:"old", action:"forgotten", replaced_id:"old"}}}]);
  assert.equal(forgotten[0].payload.memory_changed, true);
  assert.equal(forgotten[2].payload.memory_changed, undefined);
});

test("only an unanswered direct review may show live topics and at most two current titles", async t => {
  const { waitingReview, MemoryContext } = await load(t, "memory");
  const event = (type, payload = {}) => ({ type, payload });
  const user = event("user", { text: "你了解我什么？" });
  const included = ["甲", "乙", "丙"].map(title => ({ id: title, title, reason: "review" }));
  const review = event("memory_context", { included, interests: 3 });
  const state = event("state", { text: "running" });
  const active = [user, review, state, event("session"), event("thinking"), event("usage")];
  assert.equal(waitingReview(active), review);
  for (const extra of ["result", "user", "error", "tool", "approval", "state", "assistant_actions"])
    assert.equal(waitingReview([...active, event(extra)]), undefined);
  for (const input of [[], [event("user", { queued: true })], [event("user", { mode: "plan" })], [state]])
    assert.equal(waitingReview([...input, review]), undefined);
  for (const item of [{reason:"default"}, {reason:"review", project:"test"}, {reason:"review", linked:true}])
    assert.equal(waitingReview([user, event("memory_context", { included:[item], interests: 1 })]), undefined);
  for (const interests of [undefined, 0, -1, 0.5])
    assert.equal(waitingReview([user, event("memory_context", { interests })]), undefined);
  assert.ok(waitingReview([user, event("memory_context", { interests: 1 })]));
  assert.ok(waitingReview([user, event("memory_context", { included })]));
  const render = props => renderToStaticMarkup(createElement(MemoryContext, { href:"#/memory", items: included, ...props }));
  const watch = () => { throw Error("SSR must not read"); };
  const shown = render({ interests:3, watch });
  assert.match(shown, /memory-wait.*近 7 天常提.*3 个方向.*已保存的偏好.*甲.*乙/);
  assert.doesNotMatch(shown, /丙/);
  assert.match(render({ watch, items:[{ id:"old", reason:"review" }] }), /原版本已变更或移除/);
  assert.doesNotMatch(render({}), /memory-wait/);
});

test("personal review links the right answers and retires edited versions", async t => {
  const { MemoryContext, ReviewAnswers, appendMemoryEvents, maskMemoryEvents } = await load(t, "memory");
  const href = (id, seq) => "#/session?id=" + encodeURIComponent(id) + "&event=" + seq;
  const example = { task: "example&id=other", reply: 14 };
  const item = { id: "q", title: "简短汇报", updated: 4, personal: true, reason: "review", example };
  const user = { type: "user", payload: {} }, answer = { type: "result", payload: {} };
  const receipt = (...included) => ({ type: "memory_context", payload: { included } });
  const render = (...turns) => renderToStaticMarkup(createElement(ReviewAnswers, { turns, href }));
  const context = (items, extra) => renderToStaticMarkup(createElement(MemoryContext,
    { items, href: "#/memory", answerHref: href, ...extra }));
  const many = receipt(item, { ...item, id: "dup" },
    { ...item, id: "c", title: "先说结论", example: { ...example, reply: 22 } },
    { ...item, id: "d", title: "最后一条", example: { ...example, reply: 33 } });
  const html = render(user, many, answer);
  assert.match(html, /对照当时的答复.*example%26id%3Dother&amp;event=14.*event=22/);
  assert.equal((html.match(/<a /g) ?? []).length, 2);
  assert.doesNotMatch(html, /最后一条/);
  for (const change of [{personal:false}, {project:"P"}, {title:undefined}, {linked:true}, {reason:"default"},
    {example:undefined}, {example:{task:"bad",reply:-1}}]) {
    assert.equal(render(user, receipt({...item, ...change}), answer), "");
  }
  for (const turns of [[many, answer], [user, many, user, answer], [user, many, { ...answer, payload:{is_error:true} }],
    [{ ...user, payload:{queued:true} }, many, answer], [user, many, answer, user]]) assert.equal(render(...turns), "");
  assert.match(context([item], { watch: () => () => {} }), /已保存的偏好.*简短汇报.*看原答复/);
  assert.match(context([{ ...item, reason:"delivery" }]), /本次参考 · 简短汇报.*查看或修改偏好/);
  assert.doesNotMatch(context([{ ...item, reason:"delivery" }], { answerHref:undefined }), /本次参考/);
  const edited = appendMemoryEvents([receipt(item)], [{ payload:{ memory:{replaced_id:"q"} } }]);
  assert.equal(edited[0].payload.included[0].example, undefined);
  assert.equal(render(user, edited[0], answer), "");
  const masked = maskMemoryEvents([user, many, answer]);
  assert.equal(render(...masked), "");
  assert.equal(maskMemoryEvents(masked), masked);
  assert(!masked[1].payload.included.some(ref => ref.title || ref.example));
  assert.equal(masked[0], user);
  assert.equal(render(user, many, answer), html);
});

test("already handled preferences have no duplicate save action on brief acknowledgements", async t => {
  const { memoryReplies } = await load(t, "memory");
  const request = { type:"user", seq:1, payload:{ memory:{ action:"saved" } } };
  const ack = { type:"result", seq:3, payload:{ text:"好的" } };
  assert.deepEqual([...memoryReplies([request, {type:"memory_context", seq:2, payload:{}}, ack])], [3]);
  assert.equal(memoryReplies([request, {type:"tool", seq:2, payload:{}}, ack]).size, 0);
  assert.equal(memoryReplies([{...request, payload:{...request.payload, queued:true}},ack]).size,0);
  assert.equal(memoryReplies([request,{...ack,payload:{text:"结果".repeat(128)}}]).size,0);
  assert.equal(memoryReplies([{...request,payload:{memory:{action:"failed"}}},ack]).size,0);
  assert.equal(memoryReplies([{...request,payload:{memory:{action:"inferred",with_question:true}}},ack]).size,0);
  assert.equal(memoryReplies([{...request,payload:{memory:{action:"inferred"}}},ack]).size,1);
});

test("a preference links to its exact revision without putting personal text in the URL", async t => {
  const { memoryHref, PreferenceLink, MemoryContext, MemoryActivity } = await load(t, "memory");
  const html = (component, props) => renderToStaticMarkup(createElement(component, props));
  const item = { id: "private/one?", updated: 42, title: "先说风险", reason: "delivery" };
  assert.equal(memoryHref("#/memory", item), "#/memory?item=private%2Fone%3F&v=42");
  assert.equal(memoryHref("#/memory", { id: "incomplete" }), "#/memory");
  assert.equal(html(PreferenceLink, { count: 0, href: "#/preferences" }), "");
  assert.match(html(PreferenceLink, { count: 3, href: "#/preferences" }), /我的偏好，共 3 条/);
  const content = html(MemoryContext, { href: "#/memory", items: [
    item, { id: "gone", updated: 10, reason: "product" },
    { id: "link", updated: 10, title: "外部", linked: true }, { id: "legacy", updated: 11, title: "旧版" }
  ] });
  assert.match(content, /href="#\/memory\?item=private%2Fone%3F&amp;v=42">先说风险<\/a>.*交付进展/);
  assert.doesNotMatch(content, /item=(?:gone|link)|产品体验|item=先说风险/);
  assert.match(content, /item=legacy.*旧版/);
  const usage = { task: "topic", updated: 42, count: 2, at: 8000 };
  const props = { href: id => "#/session?id=" + id, stamp: String, updated: 42 };
  assert.equal(html(MemoryActivity, props), "");
  assert.equal(html(MemoryActivity, { ...props, updated: 43, usage }), "");
  assert.match(html(MemoryActivity, { ...props, usage }), /7 天内附带 2 次.*#\/session\?id=topic.*8000/);
  const href = (id, seq) => "#/session?id=" + encodeURIComponent(id) + (seq ? "&event=" + seq : "");
  const recent = { ...usage, task: "topic?old", reason: "product", reply: 19 };
  assert.match(html(MemoryActivity, { ...props, href, usage: recent }), /topic%3Fold&amp;event=19">查看当时的答复.*产品体验 · 8000/);
  for (const reply of [-5, "2", 0, 2.9, Infinity, undefined]) {
    const chat = html(MemoryActivity, { ...props, href, usage: { ...recent, reply, reason: "constructor" } });
    assert.match(chat, /查看最近的对话/);
    assert.doesNotMatch(chat, /event=|constructor|产品体验/);
  }
});
test("personal origin is derived from the Hub record, not editable notes", async t => {
  const { preferenceOrigin, preferenceTitle, MemoryContext, LearningSwitch } = await load(t, "memory");
  const saved = { source: "三个话题的相同偏好 · alpha", task: "alpha" };
  assert.equal(preferenceOrigin(saved), "手动整理");
  assert.equal(preferenceOrigin({ ...saved, automatic: true }), "从 3 个话题学到");
  assert.equal(preferenceOrigin({ ...saved, automatic: true, source: "自动记忆 · alpha" }), "你明确提出");
  assert.equal(preferenceTitle("  先说结论 \n"), "先说结论");
  assert.equal(preferenceTitle("🌱".repeat(38)), "🌱".repeat(35) + "…");
  const html = renderToStaticMarkup(createElement(MemoryContext, { items: [
    { reason: "review", title: "先说结论", id: "t", updated: 1 }
  ] }));
  assert.match(html, /回顾了 1 条个人偏好.*不计入/);
  assert.doesNotMatch(html, /本轮附带/);
  assert.match(renderToStaticMarkup(createElement(LearningSwitch, { enabled: true, compact: true })), /<details>.*自动记忆/);
  assert.doesNotMatch(renderToStaticMarkup(createElement(LearningSwitch, { enabled: false, compact: true })), /<details>/);
});

test("recent topics show separate, bounded references and editable choices", async t => {
  const { RecentInterests, MemoryContext } = await load(t, "memory");
  const html = (component, props) => renderToStaticMarkup(createElement(component, props));
  const props = {
    href: (task, seq) => "#/session?id=" + encodeURIComponent(task) + "&event=" + seq,
    stamp: at => "at" + at, expanded: false, busy: false,
    data: { recent: [{ key:"mobile", label:"手机端体验", count:4, examples: [
      { task:"first?", seq:2, at:10 }, { task:"second", seq:1, at:9 }, { task:"invalid", seq:-1, at:8 },
    ] }], hidden:[{ key:"delivery", label:"交付和验证" }] },
  };
  const card = html(RecentInterests, props);
  assert.match(card, /近 7 天常提.*手机端体验.*不会自动存成偏好.*4 个会话/);
  assert.match(card, /id=first%3F&amp;event=2.*查看原话，手机端体验，at10.*id=second&amp;event=1/);
  assert.match(card, /写成偏好.*隐藏这类.*交付和验证.*恢复显示/);
  assert.doesNotMatch(card, /invalid|event=-1|open=""/);
  assert.match(html(RecentInterests, { ...props, busy: true, expanded: true }), /open="".*disabled=""/);
  assert.equal(html(RecentInterests, { ...props, data: { recent: [] } }), "");
  const open = { href: "#/memory", interests: 2 };
  assert.match(html(MemoryContext, open), /tab=preferences&amp;show=interests.*核对近期关注的 2 个方向/);
  assert.equal(html(MemoryContext, { ...open, interests: -1 }), "");
  assert.match(html(MemoryContext, { ...open, items: [{ reason:"review", title:"先说结论", id:"t", updated:1 }] }), /回顾了 1 条个人偏好.*核对近期关注的 2 个方向/);
});
