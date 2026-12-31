import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { commandSuffix, validClosing, validPrefix, initial, prepare, directReady } from "../src/packages/commands/types.ts";

const cfg = { revision: 4, prefix: "", agent: "", agents: ["other","writer"], default_agent: "writer",
  direct: false, mention: false, placement: "request", writable: true, live: true, available: true, binding: "one" };

test("shortcut prefixes match connector limits, including Unicode and reserved controls", () => {
  for (const p of ["", "/ai", " /翻译 ", "/"+ "问".repeat(31)]) assert.ok(validPrefix(p), p);
  for (const p of ["text","/","//example","/a b","/a:","/a：","/a\u200d","/nEW","/STOP","/"+ "问".repeat(32)]) assert.equal(validPrefix(p), false, p);
});

test("grant is specific to the recipient, revision and mode, and can be revoked while offline", () => {
  const review = initial(cfg);
  assert.equal(review.agent, "writer");
  assert.equal(review.consent, false);
  assert.equal(prepare(cfg, review).agent, "writer");
  const direct = { ...review, direct: true, prefix: "/问", mention: true, placement: "quoted" };
  assert.equal(prepare(cfg, direct), undefined);
  const grant = { ...direct, consent: true };
  assert.deepEqual(prepare(cfg, grant), { ...grant, agent: "" });
  for (const patch of [{ revision: 5 }, { binding: "other" }, { prefix: "/stop" }]) {
    assert.equal(prepare(cfg, { ...grant, ...patch }), undefined);
  }
  for (const patch of [{ writable: false }, { changed: true }, { live: false }, { available: false }, { binding: "" }]) {
    const current = { ...cfg, ...patch, direct: true };
    assert.equal(directReady(current), false);
    assert.equal(prepare(current, grant), undefined);
    const stop = prepare(current, grant, true);
    assert.ok(stop && !stop.direct && !stop.mention && !stop.consent && !stop.agent && !stop.binding);
  }
  assert.equal(prepare({ ...cfg, live: false }, { ...review, mention: true }), undefined);
});

test("closing notes preserve the disclosure in previews and cannot include mentions or line breaks", () => {
  assert.equal(commandSuffix(""), "🤖 AI 代答，仅供参考");
  assert.equal(commandSuffix("由小刺整理"), "🤖 AI 代答，由小刺整理");
  assert.ok(validClosing("问".repeat(100)));
  for (const closing of ["短", "AI 代答", "测试\n测试", "问".repeat(101), "请@所有人","https://example.invalid"]) {
    assert.equal(prepare(cfg, { ...initial(cfg), closing }), undefined);
  }
});

test("chat, management list and review name the actual Feishu destination", async t => {
  const server = await createServer({configFile:false,server:{middlewareMode:true,hmr:false,watch:null},
    appType:"custom", optimizeDeps:{noDiscovery:true},esbuild:{jsx:"automatic"}});
  t.after(() => server.close());
  const { CommandLink, CommandDialog, CommandList, placementText } = await server.ssrLoadModule("/src/packages/commands/index.tsx");
  const row = { id:"demo", title:"讨论组 <script>", kind:"group", direct:true, prefix:"/问" };
  const render = (element, props) => renderToStaticMarkup(createElement(element, props));
  assert.match(render(CommandLink, {row}), /\/问.*快捷指令.*直接回答/);
  assert.match(render(CommandList, {rows:[row]}), /讨论组 &lt;script&gt;.*\/问/);
  assert.match(render(CommandDialog, {chat:row}), /AI 快捷指令.*讨论组.*群聊.*role="region"/s);
  assert.match(placementText("chat", true), /原话题/);
  assert.match(placementText("quoted"), /被引用/);
});
