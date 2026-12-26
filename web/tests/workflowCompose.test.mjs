import test from "node:test";
import assert from "node:assert/strict";
import { copyStep, inputFields, outputFields } from "../src/packages/workflow-packs/compose.ts";
import { replyTarget } from "../src/packages/workflow-packs/replyTarget.ts";

test("a workflow draft can check its original recipient again without sending", async () => {
  const original = { id: "a", title: "设计评审", source: "示例", can_send: true };
  const lookup = async id => { assert.equal(id, "a"); return original; };
  for (const args of [[undefined, undefined], ["a", "b"], ["", ""]])
    assert.equal(await replyTarget(...args, assert.fail), null);
  await assert.rejects(replyTarget("a", "a", async () => { throw Error("offline"); }), /offline/);
  for (const changed of [{ id: "b" }, { title: " " }, { source: "" }])
    assert.equal(await replyTarget("a", "a", async () => ({ ...original, ...changed })), null);
  for (const flag of [false, "true", undefined])
    assert.deepEqual(await replyTarget("a", "a", async () => ({ ...original, can_send: flag })),
      { label: "设计评审 · 示例", writable: false });
  assert.deepEqual(await replyTarget("a", "a", lookup), { label: "设计评审 · 示例", writable: true });
});

test("copies retain references after reorder and only ask for used inputs", () => {
  const read = { id: "read", args: { id: { ref: "input.issue" } }, contract: { outputs: { title: "string" } } };
  const draft = { id: "draft", args: { instruction: "fixed", subject: { ref: "read.title" } },
    confirm: true, contract: { outputs: { text: "string" } } };
  const steps = [copyStep(read), copyStep(read, "second"), copyStep(draft)];
  assert.deepEqual(steps[2].refs, { subject: "read.title" });
  assert.equal(steps[2].confirm, true);
  assert.deepEqual(inputFields(["issue", "question"], { steps }), ["issue"]);
  const plan = { steps: [read, draft] };
  const reordered = [steps[1], steps[0], steps[2]];
  assert.deepEqual(outputFields(plan, reordered).map(item => item.ref), ["second.title", "read.title", "draft.text"]);
  assert.equal(steps[2].refs.subject, "read.title");
  assert.deepEqual(outputFields(plan, [steps[1]]).map(item => item.ref), ["second.title"]);
});
