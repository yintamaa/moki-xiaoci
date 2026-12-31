import { test } from "node:test";
import assert from "node:assert/strict";
import { stripActions } from "../src/packages/topics/actions.ts";

test("strip only one complete top-level action, preserving code examples and embedded fences", () => {
  const action = '```xiaoci\n[{"op":"finish","text":"contains ```"}]\n```';
  assert.equal(stripActions("开头\n" + action + "\n结尾"), "开头\n\n结尾");
  assert.equal(stripActions(action.replaceAll("\n", "\r\n")), "");
  for (const text of ["行内 " + action, "````md\n" + action + "\n````", "~~~\n" + action + "\n~~~",
    action + "\n" + action, action + "\n```xiaoci\n[", action.slice(0, -1)]) {
    assert.equal(stripActions(text), text);
  }
});
