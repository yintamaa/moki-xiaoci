import test from "node:test";
import assert from "node:assert/strict";
import { createElement as h } from "react";
import { renderToStaticMarkup as render } from "react-dom/server";
import { createServer } from "vite";

const server = await createServer({ configFile: false, esbuild: { jsx: "automatic" },
  server: { middlewareMode: true, hmr: false, watch: null }, optimizeDeps: { noDiscovery: true } });
test.after(() => server.close());
const { MemberProfile } = await server.ssrLoadModule("/src/packages/roles");
const { MemoryNote, LearningSwitch, ProjectTags, ProjectField } = await server.ssrLoadModule("/src/packages/memory");

test("a member keeps a stable portrait and visible role, assignment, location and warnings", () => {
  const row = { id: "a", name: "质量", kind: "reviewer", brief: "只核对测试证据", location: "主电脑 / 示例 · Codex",
    status: "待审批", actions: h("button", null, "查看会话"), details: "本次费用" };
  const member = overrides => render(h(MemberProfile, { ...row, ...overrides }, "本机离线，等待重连"));
  const html = member();
  assert.match(html, /质量.*团队只读复核.*待审批.*只核对测试证据.*主电脑 \/ 示例 · Codex.*本机离线.*查看会话/);
  assert.match(html, /aria-expanded="false"/);
  assert.doesNotMatch(html, /本次费用/);
  const portrait = s => s.match(/<svg class="member-portrait".*?<\/svg>/)[0];
  assert.equal(portrait(member({ name: "改名" })), portrait(html));
  assert.notEqual(portrait(member({ id: "b" })), portrait(html));
  assert.doesNotMatch(member({ kind: "", brief: "" }), /团队只读复核|团队执行|member-brief/);
});

test("long notes keep scope and source above the fold without mounting hidden links", () => {
  const note = { kind: "经验", title: "重试方法", label: "经验", scope: "项目 示例", date: "12/30",
    body: "查看记录\n".repeat(7) + "末尾", render: text => h("a", { href: "#body" }, text),
    actions: h("button", null, "查看并采纳") };
  const show = overrides => render(h(MemoryNote, { ...note, ...overrides }, "查看来源"));
  const short = show({});
  assert.match(short, /重试方法.*查看并采纳.*经验.*项目 示例.*12\/30.*查看记录.*展开全文.*查看来源/);
  assert.doesNotMatch(short, /href="#body"/);
  assert.match(show({ full: true }), /href="#body".*末尾/s);
  assert.doesNotMatch(show({ full: true }), /展开全文/);
  assert.match(show({ body: "很短" }), /href="#body">很短/);
  assert.doesNotMatch(show({ body: note.title }), /memory-prose/);
  assert.match(show({ body: "## 步骤\n" + "⚙".repeat(210) }), /<p>步骤 ⚙+…<\/p>/);
  assert.doesNotMatch(show({ body: "<img onerror=x>".repeat(50) }), /<img/);
});

test("the compact switch never hides the consequences of pausing memory", () => {
  const html = render(h(LearningSwitch, { compact: true, busy: true, enabled: false }));
  assert.doesNotMatch(html, /<details/);
  assert.match(html, /原有记忆仍可引用.*aria-checked="false".*disabled/);
});

test("project tags preserve an offline label, allow free entry, and never retarget a bound note", () => {
  const show = (tags, value, readOnly = false) =>
    render(h(ProjectTags.Provider, { value: tags }, h(ProjectField, {value, readOnly, change(){}, placeholder:""})));
  assert.match(show(["online"],"offline"), /<option value="offline" selected="">#offline/);
  assert.match(show(["online"],""), /<option value="" selected=""/);
  assert.match(show([],"offline"), /<input.*value="offline"/);
  assert.doesNotMatch(show(["online"],"bound",true), /<select|online/);
  assert.match(show(["online"],"bound",true), /readOnly=""/i);
});
