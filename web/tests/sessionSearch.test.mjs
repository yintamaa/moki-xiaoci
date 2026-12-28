import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

test("dialogue search shows escaped excerpts, scope, paging, offline and retry without stale results", async () => {
  const server = await createServer({ configFile: false, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, hmr: false, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  try {
    const { DialogueSearch } = await server.ssrLoadModule("/src/packages/session-search/index.tsx");
    const cursor = { id: "session", seq: 12, at: 100 };
    const data = { hits: [{ ...cursor, type: "user", title: "主会话", prefix: "<img>", text: "A&B", suffix: " 配对" }], next: cursor };
    let request;
    function render(props, result) {
      return renderToStaticMarkup(createElement(DialogueSearch, {
        term: " A&B ", touch: true, nodes: ["desk"], title: hit => hit.title,
        useResults(value) {
          request = value;
          return { input: { current: null }, busy: false, data, ...result };
        },
        ...props,
      }));
    }
    const html = render();
    assert.deepEqual(request, { query: "A&B", before: undefined, node: "" });
    assert.match(html, /工作台对话/);
    assert.match(html, /&lt;img&gt;<mark>A&amp;B<\/mark>/);
    assert.match(html, /下一页/);
    assert.doesNotMatch(render({ term: " " }), /<mark>/);
    assert.equal(request, null);
    const position = { trail: [cursor], top: 0, node: "desk", index: 0 };
    const next = render({ position }, { data: { hits: [], skipped: 2 } });
    assert.deepEqual(request, { query: "A&B", before: cursor, node: "desk" });
    assert.match(next, /有 2 个原窗口未能读取/);
    assert.match(next, /第 2 页/);
    const offline = render({ position, computers: [{ name: "desk", online: false }] });
    assert.equal(request, null);
    assert.match(offline, /「desk」未连接/);
    assert.doesNotMatch(offline, /没有匹配内容|<mark>/);
    const failed = render({ position }, { error: "error", feedback: "重试" });
    assert.match(failed, /重试/);
    assert.doesNotMatch(failed, /<mark>|没有匹配内容/);
  } finally { await server.close(); }
});

test("window search keeps its computer when labels change, windows disappear or the host goes away", async () => {
  const server = await createServer({ configFile: false, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, hmr: false, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  try {
    const { DialogueSearch } = await server.ssrLoadModule("/src/packages/session-search/index.tsx");
    const { computerNames } = await server.ssrLoadModule("/src/packages/workspace-picker/computer.ts");
    const host = { name: "local", display_name: "Studio", workspace_host: true, online: true };
    const laptop = { name: "node-1234abcd", display_name: "Studio", this_computer: true, online: true };
    const both = [host, laptop];
    const cursor = { id: "original", seq: 42, at: 1 };
    let request;
    function render(node, computers = both, nodes = both.map(row => row.name)) {
      return renderToStaticMarkup(createElement(DialogueSearch, {
        term: "sample", touch: true, computers, nodes, computerName: computerNames(computers),
        position: { trail: [cursor], top: 0, node, index: 0 }, title: hit => hit.title,
        useResults(value) {
          request = value;
          const hits = (node ? [node] : nodes).map((id, seq) => ({
            id: "task", node: id, seq, title: "same", workspace: "repo", text: "sample",
          }));
          return { input: { current: null }, busy: false, data: { hits } };
        },
      }));
    }
    const workspace = render("");
    assert.match(workspace, /原窗口 · Studio（主电脑）/);
    assert.match(workspace, /原窗口 · Studio（本机）/);
    assert.match(workspace, /repo · Studio（主电脑）/);
    assert.match(workspace, /repo · Studio（本机）/);
    assert.equal(request.node, "");
    const others = ["node-33334444", "node-33335555"].map(name => ({ name, display_name: "Office", online: true, paired: true }));
    const choices = render(others[0].name, [...both, ...others], [laptop.name, laptop.name, ...others.map(row => row.name)]);
    const labels = [...choices.matchAll(/<option value="[^"]+"[^>]*>([^<]+)<\/option>/g)].map(match => match[1]);
    assert.equal(labels.length, 4);
    assert.equal(new Set(labels).size, 4);
    assert.equal(request.node, others[0].name);
    const renamed = render(laptop.name, [host, { ...laptop, display_name: "Travel" }]);
    assert.match(renamed, /发往「Travel（本机）」/);
    assert.match(renamed, /repo · Travel（本机）/);
    assert.deepEqual(request, { query: "sample", before: cursor, node: laptop.name });
    for (const [computers, nodes, message] of [
      [both, [host.name], /在线，暂未列出可查的原窗口/],
      [[host, { ...laptop, online: false }], [host.name, laptop.name], /「Studio（本机）」未连接/],
      [[], [laptop.name], /暂时无法确认执行电脑的连接/],
      [[host, { ...laptop, name: "other" }], ["other"], /暂时无法确认执行电脑的连接/],
    ]) {
      const html = render(laptop.name, computers, nodes);
      assert.equal(request, null);
      assert.match(html, message);
      assert.match(html, /value="node-1234abcd" selected/);
      assert.equal(html.match(/value="node-1234abcd"/g).length, 1);
      assert.match(html, /<button class="btn" disabled/);
      assert.doesNotMatch(html, /<mark>|发往|没有匹配内容/);
    }
    assert.match(render(laptop.name), /repo · Studio（本机）/);
    assert.deepEqual(request, { query: "sample", before: cursor, node: laptop.name });
    const { initLanguage, selectLanguage } = await server.ssrLoadModule("/src/packages/language/locale.ts");
    initLanguage((await server.ssrLoadModule("/src/i18n/en.ts")).english);
    selectLanguage("en");
    try {
      const html = render(host.name);
      assert.match(html, /repo · Studio \(host\)/i);
      assert.match(html, /Search sends keywords to Studio/i);
      assert.equal(request.node, host.name);
      const noWindows = render(laptop.name, both, []);
      assert.match(noWindows, /no original windows are listed/i);
      assert.doesNotMatch(noWindows, /offline|<mark>/);
      assert.equal(request, null);
      const offline = render(host.name, [{ ...host, online: false }, laptop]);
      assert.match(offline, /Studio \(host\) is disconnected/);
      assert.equal(request, null);
      assert.match(render(host.name, []), /unable to confirm the computer/i);
      assert.equal(request, null);
    } finally { selectLanguage("zh-CN"); }
  } finally { await server.close(); }
});
