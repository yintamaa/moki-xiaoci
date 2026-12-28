import assert from "node:assert/strict";
import {spawnSync} from "node:child_process";
import {existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, symlinkSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname, join} from "node:path";
import test from "node:test";
import {fileURLToPath} from "node:url";

test("a # in the source path preserves the output location and cleans up after a retry", t => {
  const repo = mkdtempSync(join(tmpdir(), "构建 # Moki "));
  t.after(() => rmSync(repo, {recursive:true, force:true}));
  const web = join(repo, "web");
  for (const path of ["web/src", "web/public", "pkg/pairpanel"]) mkdirSync(join(repo, path), {recursive:true});
  for (const file of ["package.json", "tsconfig.json"]) writeFileSync(join(web, file), "{}");
  writeFileSync(join(web, "vite.config.ts"), "export default {}");
  writeFileSync(join(web, "pnpm-lock.yaml"), "");
  writeFileSync(join(web, "index.html"), '<script type="module" src="/src/main.js"></script>');
  writeFileSync(join(web, "src/main.js"), 'import "../../pkg/pairpanel/panel.js"');
  // The fixture has no dependencies. Use the real Vite resolver and record
  // the temporary working directory without installing packages over the network.
  const install = join(repo, "pnpm.cjs");
  writeFileSync(install, `
    require("node:assert/strict").deepEqual(process.argv.slice(2),
      ["install", "--offline", "--frozen-lockfile", "--ignore-scripts"]);
    require("node:fs").writeFileSync(__dirname + "/location", process.cwd());
  `);
  function run(temp = tmpdir()) {
    const result = spawnSync(process.execPath, [fileURLToPath(new URL("../scripts/build.mjs", import.meta.url))],
      {cwd:web, env:{...process.env, TMPDIR:temp, TEMP:temp, TMP:temp, npm_execpath:install}, encoding:"utf8", timeout:30000});
    assert.ifError(result.error);
    const copy = readFileSync(join(repo, "location"), "utf8");
    assert.doesNotMatch(copy, /[#?]/);
    assert.equal(existsSync(dirname(copy)), false);
    return result;
  }
  assert.notEqual(run().status, 0);
  assert.equal(existsSync(join(web, "dist/index.html")), false);
  writeFileSync(join(repo, "pkg/pairpanel/panel.js"), 'console.log("paired")');
  const result = run();
  assert.equal(result.status, 0, result.stderr);
  assert.ok(statSync(join(web, "dist/index.html")).size > 0);
  const storage = mkdtempSync(join(tmpdir(), "moki-storage-"));
  t.after(() => rmSync(storage, {recursive:true, force:true}));
  mkdirSync(join(storage, "physical"));
  const alias = join(storage, "alias");
  symlinkSync(join(storage, "physical"), alias, process.platform === "win32" ? "junction" : "dir");
  rmSync(join(web, "dist/index.html"));
  const retry = run(alias);
  assert.equal(retry.status, 0, retry.stderr);
  assert.ok(statSync(join(web, "dist/index.html")).size > 0);
});
