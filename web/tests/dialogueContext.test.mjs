import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

test("search excerpts distinguish identical project names and original windows by computer", async t => {
  const server = await createServer({ configFile: false, envFile: false, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, hmr: false, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { DialogueSource } = await server.ssrLoadModule("/src/components/DialogueContext.tsx");
  const { ComputerNames, computerNames } = await server.ssrLoadModule("/src/packages/workspace-picker/computer.ts");
  const host = { name: "local", display_name: "Studio", workspace_host: true };
  const laptop = { name: "travel", display_name: "Studio" };
  function render(node, workspace, computers = [host, laptop]) {
    return renderToStaticMarkup(createElement(ComputerNames.Provider, { value: computerNames(computers) },
      createElement(DialogueSource, { node, workspace })));
  }
  assert.match(render("local", "sample"), /Studio（主电脑） · sample/);
  assert.match(render("travel", "sample"), />Studio · sample</);
  assert.match(render("travel", "/folder/A&B/sample", [host, { ...laptop, display_name: "笔记本" }]),
    /笔记本 · \/folder\/A&amp;B\/sample/);
  assert.match(render("travel", "sample", [laptop, { ...laptop, name: "other" }]), /Studio · travel · sample/);
  assert.match(render("travel", undefined), />Studio</);
  assert.equal(render(undefined, undefined), "");
  const { initLanguage, selectLanguage } = await server.ssrLoadModule("/src/packages/language/locale.ts");
  initLanguage((await server.ssrLoadModule("/src/i18n/en.ts")).english);
  selectLanguage("en");
  try {
    assert.match(render("local", "sample"), /Studio \(host\) · sample/i);
  } finally { selectLanguage("zh-CN"); }
});
