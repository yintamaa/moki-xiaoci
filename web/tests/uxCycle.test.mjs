import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, realpath, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { resolve } from "node:path";
import { lowSpace, collect, nextStreak, strategy } from "../scripts/ux-cycle.mjs";

test("reserve 2 GiB of available disk blocks before new captures", () => {
  assert.equal(lowSpace({ bavail: 524287, bsize: 4096 }), true);
  assert.equal(lowSpace({ bavail: 524288, bsize: 4096 }), false);
});

test("review new proposals, drain older ones and still make space for redesign", () => {
  const pending = [{ cycle: 7 }, { cycle: 2 }];
  assert.equal(strategy(0, ["error"], pending, 8).mode, "regression");
  assert.equal(strategy(1, [], pending, 8).item.cycle, 7);
  assert.equal(strategy(0, [], pending, 9, [7]).item.cycle, 2);
  assert.equal(strategy(0, [], pending, 10, [7]).mode, "design");
  assert.equal(strategy(0, [], [], 9).mode, "design");
  assert.equal(nextStreak(2, "交互候选待整合"), 3);
  assert.equal(nextStreak(2, "已合入 abc"), 0);
});

test("capture tracked and new sources without staging the host checkout", async () => {
  const initial = process.cwd();
  const dir = await realpath(await mkdtemp(resolve(tmpdir(), "ux-cycle-")));
  try {
    process.chdir(dir);
    const git = (...args) => execFileSync("git", args, { encoding: "utf8" }).trim();
    git("init", "-q", "-b", "main");
    await mkdir("web/src", { recursive: true });
    await mkdir("data/ux", { recursive: true });
    await writeFile("web/src/main.ts", "export const a = 0;\n");
    await writeFile("web/vite.config.ts", "export {};\n");
    await writeFile("web/tsconfig.json", '{"include":["src"],"compilerOptions":{"types":[],"skipLibCheck":true}}');
    git("add", "web");
    git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "baseline");
    const base = git("rev-parse", "HEAD");
    const id = "t261218-a0b0c0";
    const workdir = resolve("data/node/worktrees/life-agent", id);
    git("worktree", "add", "-qb", "life-agent/" + id, workdir, base);
    await symlink(resolve(initial, "node_modules"), "web/node_modules");
    const task = { id, workdir, agent: "ux-gemini", runtime: "agy", model: "gemini-4-neon-high", team: { phase: "done" } };
    await writeFile(resolve(workdir,"web/src/main.ts"), "export const a = 1;\n");
    await writeFile(resolve(workdir,"web/src/b.ts"), "export const b = 2;\n");
    assert.equal(await collect({...task, workdir: dir}, [], base, "data/ux"), undefined);
    const result = await collect(task, [], base, "data/ux");
    assert.equal(result.typed, true);
    assert.equal(result.paths.length, 2);
    assert.equal(result.peerReplied, false);
    git("apply", "--check", "data/ux/candidate.patch");
    assert.equal(git("diff", "--cached"), "");
    assert.match(await readFile("data/ux/candidate.patch", "utf8"), /export const b/);
    await writeFile(resolve(workdir,"web/src/b.ts"), "const b: number = false;");
    assert.equal((await collect(task, [], base, "data/ux")).typed, false);
    await rm(resolve(workdir, "web/src/main.ts"));
    await writeFile(resolve(workdir,"web/src/b.ts"), "export const b = 2;");
    assert.equal((await collect(task, [], base, "data/ux")).typed, true);
    assert.match(await readFile("data/ux/candidate.patch", "utf8"), /deleted file mode/);
  } finally {
    process.chdir(initial);
    await rm(dir, { recursive: true, force: true });
  }
});

test("candidate adoption requires its full hash, not a peer reply or repeated proposal", async () => {
  const { summarize } = await import("../scripts/ux-history.mjs");
  const hash = "a".repeat(64), revision = "b".repeat(40);
  const row = { candidate: { hash, peerReplied: true, typed: true }, submitted: "2026-01-01T00:00:00Z" };
  const rows = [1, 3].map(n => ({ ...row, finished: Date.parse(row.submitted) + n * 60000 }));
  const review = summarize(rows, revision + "\nUX-Candidate: " + hash.slice(0, 12));
  assert.equal(review.pending.length, 1);
  assert.equal(review.medianMinutes, 2);
  assert.equal(review.integrated.length, 0);
  assert.equal(summarize(rows, revision + "\nUX-Candidate: " + hash).integrated[0].revision, revision);
});

test("same probes must recover without losing coverage or moving targets", async () => {
  const { compareMeasures } = await import("../scripts/ux-compare.mjs");
  const lost = { id: "lostFocus", value: 1, expected: 0 };
  const fixed = { ...lost, value: 0 };
  const stable = { id: "requests", value: 3, expected: 3 };
  assert.equal(compareMeasures([lost], [fixed]).verdict, "improved");
  assert.equal(compareMeasures([fixed], [fixed]).verdict, "unchanged");
  assert.equal(compareMeasures([lost, stable], [fixed, { ...stable, value: 4 }]).verdict, "failed");
  for (const sample of [[], [fixed], [fixed, fixed], [fixed, { ...stable, expected: 4 }]])
    assert.equal(compareMeasures([lost, stable], sample).verdict, "incomplete");
});

test("declined candidates leave the queue without counting as adopted", async () => {
  const { summarize } = await import("../scripts/ux-history.mjs");
  const hash = "a".repeat(64), revision = "b".repeat(40);
  const rows = [{ candidate: { hash, typed: true } }];
  const decision = revision + "\nUX-Declined: " + hash;
  const result = summarize(rows, decision);
  assert.equal(result.declined[0].declinedAt, revision);
  assert.equal(result.pending.length + result.integrated.length, 0);
  assert.equal(summarize(rows, "c".repeat(40) + "\nUX-Candidate: " + hash + "\x1e" + decision).integrated.length, 1);
});

import { due, ready, model } from "../scripts/ux-team.mjs";

test("hourly dispatch includes changed revisions and retries", () => {
  assert.ok(due({}));
  assert.equal(due({ task: "missing-time" }), false);
  for (const retryPending of [true, false]) {
    const state = { head: "old", retryPending, submitted: new Date(0).toISOString() };
    assert.equal(due(state, 3599999), false);
    assert.equal(due(state, 3600000), true);
  }
});

test("only dispatch to the configured Gemini model with a Codex reviewer", () => {
  const team = { agent: "ux-gemini", members: ["ux-codex"] };
  const agents = [{ name: team.agent, runtime: "agy", model, available: true },
    { name: team.members[0], runtime: "codex", available: true }];
  assert.ok(ready(team, agents));
  assert.equal(ready({ ...team, agent: "ux-codex" }, agents), false);
  agents[0].model = "default";
  assert.equal(ready(team, agents), false);
});

test("new policy starts with a focused prototype even with a legacy backlog", async () => {
  const { brief } = await import("../scripts/ux-brief.mjs");
  const pending = [{ cycle: 101 }, { cycle: 90 }];
  const plan = strategy(15, [], pending, 106);
  assert.equal(plan.kind, "structure");
  const describe = plan => brief("head", "out", "prior", plan);
  assert.match(describe(plan), /可点击/);
  assert.match(describe(plan), /UX_DESIGN=/);
  assert.match(describe(plan), /#\/today/);
  assert.doesNotMatch(describe(plan), /ui=2/);
  assert.equal(strategy(0, [], pending, 107, [106]).item.cycle, 90);
  assert.equal(strategy(0, [], pending, 109, [106]).kind, "local");
  assert.doesNotMatch(describe(strategy(0, ["500"], pending, 106)), /UX_DESIGN=/);
  assert.match(describe(strategy(0, [], pending, 107, [106])), /UX_REVIEW=/);
});

test("only complete new design records enter review, preserving legacy proposals", async () => {
  const { summarize } = await import("../scripts/ux-history.mjs");
  const plan = strategy(0, [], [], 106);
  const candidate = { hash: "d".repeat(64), typed: true, peerReplied: true };
  const run = changes => summarize([{ cycle: 106, plan, candidate: { ...candidate, ...changes } }], "");
  assert.equal(run({}).held.length, 1);
  assert.equal(run({}).pending.length, 0);
  const partial = { replay: "steps" };
  assert.equal(run({ evidence: partial }).pending.length, 0);
  const { verifyCandidate } = await import("../scripts/ux-integration.mjs");
  await assert.rejects(verifyCandidate("", "", run({ evidence: partial }).held[0]), /缺少验证记录/);
  const evidence = { ...partial, baseline: "A", candidate: "B", alternative: "C",
    desktop: "keyboard", mobile: "touch", cost: "cost", counterexample: "exception" };
  assert.equal(run({ evidence, typed: false }).held.length, 1);
  assert.equal(run({ evidence, peerReplied: false }).held.length, 1);
  assert.deepEqual(run({ evidence }).designs, [106]);
  assert.equal(run({ evidence }).pending[0].task, plan.task);
  assert.equal(summarize([{ cycle: 90, candidate }], "").pending.length, 1);
});

test("a second desktop must open the original session, reopen it and recover before review", async () => {
  const { summarize } = await import("../scripts/ux-history.mjs");
  const { adaptConflict, evidence, journeyReport, requiresHold } = await import("../scripts/packages/ux-planning/index.mjs");
  const { brief } = await import("../scripts/ux-brief.mjs");
  const { verifyCandidate } = await import("../scripts/ux-integration.mjs");
  const plan = strategy(0, [], [], 5, [1, 2, 3, 4]);
  assert.deepEqual(Object.keys(plan.checkpoints),
    ["entry", "history", "primary", "secondary", "android", "ios", "progress", "receipts", "withdrawal", "recovery", "upgrade"]);
  const prompt = brief("head", "out", "prior", plan);
  assert.ok(prompt.includes(plan.task));
  for (const step of Object.values(plan.checkpoints)) assert.ok(prompt.includes(step));
  assert.match(prompt, /没有补丁.*observations/);
  const report = { baseline: "no projects", candidate: "shared", alternative: "separate tabs",
    desktop: "keyboard", mobile: "touch", cost: "cost", counterexample: "offline", replay: "steps" };
  const candidate = { hash: "c".repeat(64), peerReplied: true, typed: true };
  const record = observations => {
    const result = "UX_DESIGN=" + JSON.stringify({ ...report, observations });
    return { cycle: 5, plan, observations: journeyReport(result, plan.checkpoints).observations,
      candidate: { ...candidate, evidence: evidence(result, plan.kind, plan.checkpoints) } };
  };
  const collect = observations => summarize([record(observations)], "");
  const opened = Object.fromEntries(Object.keys(plan.checkpoints).filter(id => id !== "recovery")
    .map(id => [id, { state: "passed", detail: "record " + id }]));
  const recovery = { state: "passed", detail: "offline, then a single send on A" };
  for (const [observations, reason] of [
    [{ ...opened, recovery, progress: { state: "failed", detail: "timer advanced during sleep" } }, "failed"],
    [{ ...opened, recovery, receipts: { state: "unverified", detail: "only saw the count" } }, "unverified"],
    [{ ...opened, recovery, withdrawal: { state: "failed", detail: "reopened with only the previous draft" } }, "failed"],
    [{ ...opened, recovery, withdrawal: { state: "unverified", detail: "only saw the HTTP response" } }, "unverified"],
    [undefined, "incomplete"], [opened, "incomplete"], [{ ...opened, other: recovery }, "incomplete"],
    [{ ...opened, recovery: { ...recovery, detail: " " } }, "incomplete"],
    [{ ...opened, recovery: { state: "unverified", detail: "phone unavailable" } }, "unverified"],
    [{ ...opened, recovery: { state: "failed", detail: "two sends" } }, "failed"]
  ]) {
    const ledger = collect(observations);
    assert.equal(ledger.pending.length, 0);
    const item = ledger.held[0];
    assert.equal(item.holdReason, reason);
    await assert.rejects(verifyCandidate("", "", item),
      { incomplete: /缺少验证记录/, failed: /复验失败/, unverified: /尚未实测/ }[reason]);
  }
  const item = collect({ ...opened, recovery }).pending[0];
  for (const id of Object.keys(plan.checkpoints))
    assert.equal(collect({ ...opened, recovery, [id]: undefined }).pending.length, 0);
  assert.equal(requiresHold(item), false);
  assert.equal(requiresHold({ ...item, evidence: report }), true);
  const review = { mode: "review", item };
  const reviewPrompt = brief("head", "out", "prior", review);
  assert.match(reviewPrompt, /复核者.*UX_REVIEW.*observations/);
  for (const step of Object.values(plan.checkpoints)) assert.ok(reviewPrompt.includes(step));
  const fresh = adaptConflict(review);
  assert.deepEqual(fresh.checkpoints, plan.checkpoints);
  assert.equal(fresh.task, plan.task);
  assert.equal(fresh.evidence, undefined);

  const partial = record({ entry: opened.entry, history: { state: "failed", detail: "empty after restart" },
    android: { state: "unverified", detail: "no phone" } });
  const absent = summarize([{ ...partial, candidate: undefined }], "");
  assert.equal(absent.pending.length + absent.held.length, 0);
  const [summary] = absent.assessments;
  assert.deepEqual(summary.passed, ["entry"]);
  assert.deepEqual(summary.failed, ["history"]);
  assert.deepEqual(summary.unverified, ["android"]);
  assert.deepEqual(summary.missing, ["primary", "secondary", "ios", "progress", "receipts", "withdrawal", "recovery", "upgrade"]);
  assert.equal(summary.observations.android.detail, "no phone");

  // The same diff can show up in another round. A simpler journey does not
  // erase the unresolved checks, regardless of decision file order.
  const ordinary = { cycle: 6, plan: { mode: "design", kind: "local" }, candidate: { ...candidate, evidence: report } };
  assert.equal(summarize([ordinary], "").pending.length, 1);
  for (const rows of [[partial, ordinary], [ordinary, partial]])
    assert.equal(summarize(rows, "").pending.length, 0);
  const retry = { ...record({ ...opened, recovery }), cycle: 7 };
  assert.equal(summarize([retry, ordinary, partial], "").pending[0].cycle, 7);
});

test("retrying the same patch with an older checklist cannot erase an unresolved withdrawal", async () => {
  const { summarize } = await import("../scripts/ux-history.mjs");
  const passed = { state: "passed", detail: "reopened the original thread" };
  const offer = (cycle, checks, observations) => ({
    cycle, plan: { mode: "design", kind: "structure", checkpoints: checks },
    candidate: { hash: "b".repeat(64), typed: true, peerReplied: true,
      evidence: { baseline: "old", candidate: "shared", alternative: "private", desktop: "desktop",
        mobile: "phone", counterexample: "offline", cost: "cost", replay: "steps", observations } },
  });
  const original = { entry: "reopen" };
  const current = { entry: "reopen from the original shortcut", withdrawal: "recover the original text" };
  const missed = offer(5, current, { entry: passed, withdrawal: { state: "failed", detail: "lost queued text" } });
  const old = offer(6, original, { entry: passed });
  assert.deepEqual(summarize([old], "").pending[0].checkpoints, original);
  // The wake-up test was originally added as a second sentence, not a new key.
  const wake = { primary: "选择主机。第二台电脑刚唤醒时也能选择主机", history: "原会话" };
  const failed = offer(9, wake, { primary: { state: "failed", detail: "empty after wake" }, history: passed });
  const shortened = offer(10, { ...wake, primary: "选择主机" }, { primary: passed, history: passed });
  for (const rows of [[failed, shortened], [shortened, failed]]) {
    const ledger = summarize(rows, "");
    assert.equal(ledger.pending.length, 0);
    assert.deepEqual(ledger.held[0].checkpoints, wake);
    assert.deepEqual(ledger.held[0].evidence.observations, { history: passed });
    assert.equal(ledger.assessments[0].passed.length, 2);
    assert.equal(summarize([...rows, offer(11, wake, shortened.candidate.evidence.observations)], "").pending[0].cycle, 11);
  }
  for (const attempts of [[missed, old], [old, missed]]) {
    const ledger = summarize(attempts, "");
    assert.equal(ledger.pending.length, 0);
    assert.equal(ledger.held.length, 1);
    assert.deepEqual(ledger.assessments[0].missing, []);
    assert.deepEqual(ledger.assessments[1].failed, ["withdrawal"]);
    const retried = offer(7, current, { entry: passed, withdrawal: { state: "passed", detail: "both drafts present" } });
    for (const rows of [[...attempts, retried], [retried, ...attempts]]) {
      const [item] = summarize(rows, "").pending;
      assert.equal(item.cycle, 7);
      assert.deepEqual(item.checkpoints, current);
    }
  }
});
