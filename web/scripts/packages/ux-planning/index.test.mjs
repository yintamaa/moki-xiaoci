import { test } from "node:test";
import assert from "node:assert/strict";
import { adaptConflict, schedule, evidence, matchingEvidence, mergeCheckpoints } from "./index.mjs";

test("require appended steps, accept rewritten instructions and keep archived observations intact", () => {
  const original = Object.freeze({ primary: "选主机。刚唤醒时仍能选主机", ios: "打开通知", history: "看历史" });
  const performed = Object.freeze({ primary: "选主机", ios: "从回执打开会话" });
  const scope = mergeCheckpoints(original, performed);
  assert.deepEqual(scope, { ...original, ios: performed.ios });
  const observations = Object.freeze({ primary: "narrow", ios: "current" });
  const record = Object.freeze({ observations, replay: "steps" });
  assert.deepEqual(matchingEvidence(record, performed, scope), { observations: { ios: "current" }, replay: "steps" });
  assert.equal(matchingEvidence(record, undefined, undefined), record);
  assert.deepEqual(mergeCheckpoints(undefined, performed), performed);
});

test("failure, fresh review, rotation and backlog share a configurable interval", () => {
  const policy = { interval: 3, journeys: [{ kind: "structure" }, { kind: "local" }] };
  const run = (cycle, failures = []) => schedule(policy, { cycle, failures, designs: [4], pending: [{ cycle: 4 }, { cycle: 1 }] });
  assert.equal(run(5, ["error"]).mode, "regression");
  assert.equal(run(5).item.cycle, 4);
  assert.equal(run(6).item.cycle, 1);
  assert.equal(run(7).kind, "local");
  policy.interval = 4;
  assert.equal(run(7).item.cycle, 1);
});

test("structural claims require a distinct alternative and replay", () => {
  const local = { baseline: "A", candidate: "B", desktop: "keyboard", mobile: "touch", cost: "cost", counterexample: "exception" };
  const line = data => "UX_DESIGN=" + JSON.stringify(data);
  const full = { ...local, alternative: "C", replay: "open, return" };
  assert.deepEqual(evidence(line(local), "local"), local);
  assert.deepEqual(evidence(line(full), "structure"), full);
  for (const value of [line(local), line({ ...full, mobile: " " }), line({ ...full, alternative: " B " }),
    line({ ...full, replay: "" }), line(full) + "\n" + line(full), "UX_DESIGN={", "", undefined])
    assert.equal(evidence(value, "structure"), null);
});

test("conflicts get one fresh implementation, never inherited approval", () => {
  const item = { cycle: 106, hash: "a".repeat(64), kind: "structure", typed: true, peerReplied: true,
    evidence: { baseline: "A", candidate: "B", desktop: "keys", mobile: "touch",
      alternative: "C", cost: "cost", counterexample: "exception", replay: "steps" } };
  const plan = { mode: "review", item, patch: "candidate.patch" };
  const next = adaptConflict(plan);
  assert.equal(next.mode, "adapt");
  assert.equal(next.source.hash, item.hash);
  assert.equal(next.item, undefined);
  for (const override of [{ adaptedFrom: "prior" }, { kind: undefined }, { peerReplied: false }])
    assert.equal(adaptConflict({ ...plan, item: { ...item, ...override } }).mode, "review");
});

test("only identified legacy implementation journeys may be reopened, without inherited proof", () => {
  const item = { cycle: 101, hash: "b".repeat(64), mode: "implementation", focus: " 阅读与回复 ",
    typed: true, peerReplied: true, evidence: { old: "unverified" } };
  const plan = { mode: "review", item, patch: "candidate.patch" };
  assert.deepEqual(adaptConflict(plan), { mode: "adapt", kind: "structure", focus: "阅读与回复",
    source: { hash: item.hash, cycle: item.cycle, legacy: true }, patch: plan.patch });
  for (const override of [{ mode: "mixed" }, { focus: "  " }, { focus: undefined }, { typed: "true" },
    { kind: "" }, { adaptedFrom: "already" }, { typed: false }, { peerReplied: false }])
    assert.equal(adaptConflict({ ...plan, item: { ...item, ...override } }).mode, "review");
});
