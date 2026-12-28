// Callers supply newest-first proposals and completed design rounds.
export function schedule(policy, { cycle, failures, pending, designs }) {
  if (failures.length) return { mode: "regression", focus: "优先恢复失败路径并检查上下游" };
  const fresh = pending[0]?.cycle === cycle - 1;
  const last = Math.max(0, ...designs);
  if (pending.length && (fresh || (last && cycle - last < policy.interval))) {
    const item = fresh ? pending[0] : pending.at(-1);
    return { mode: "review", focus: "整合第 " + item.cycle + " 轮", item };
  }
  const journey = policy.journeys[designs.length % policy.journeys.length];
  return { mode: "design", ...journey };
}

const fields = ["baseline", "candidate", "desktop", "mobile", "cost", "counterexample"];
function designData(result) {
  if (typeof result !== "string") return null;
  const lines = result.split(/\r?\n/).filter(s => s.startsWith("UX_DESIGN="));
  if (lines.length !== 1 || lines[0].length > 4000) return null;
  try { return JSON.parse(lines[0].slice("UX_DESIGN=".length)); }
  catch { return null; }
}

export function evidence(result, kind, checkpoints) {
  return designRecord(designData(result), kind, checkpoints);
}

// Some older workbench plans appended the wake-up check to an existing
// instruction. Keep an explicitly appended sentence across a checklist rollback.
// For other edits use the newer wording, without guessing at its meaning.
export function mergeCheckpoints(previous, next) {
  const required = { ...previous, ...next };
  for (const [id, text] of Object.entries(next)) {
    const prior = previous?.[id];
    if (typeof prior === "string" && prior.startsWith(text + "。")) required[id] = prior;
  }
  return required;
}

// Only the selected attempt supplies observations. Preserve its original
// assessment in the archive, but exclude evidence for a different instruction.
export function matchingEvidence(evidence, performed, required) {
  if (!required || !evidence?.observations) return evidence;
  const observations = Object.fromEntries(Object.entries(evidence.observations)
    .filter(([id]) => performed?.[id] === required[id]));
  return { ...evidence, observations };
}

// Keep useful findings even if a run has no candidate or a missing step.
export function scoreObservations(checkpoints, observations) {
  if (!checkpoints) return;
  const report = { passed: [], failed: [], unverified: [], missing: [], observations: {} };
  for (const id of Object.keys(checkpoints)) {
    const row = observations?.[id];
    if (!["passed", "failed", "unverified"].includes(row?.state) ||
        typeof row.detail !== "string" || !row.detail.trim()) {
      report.missing.push(id);
      continue;
    }
    report[row.state].push(id);
    report.observations[id] = { state: row.state, detail: row.detail.trim() };
  }
  return report;
}

export function journeyReport(result, checkpoints) {
  return scoreObservations(checkpoints, designData(result)?.observations);
}

export function designRecord(data, kind, checkpoints) {
  if (!["local", "structure"].includes(kind)) return null;
  const keys = kind === "structure" ? [...fields, "alternative", "replay"] : fields;
  if (!keys.every(key => typeof data?.[key] === "string" && data[key].trim())) return null;
  const record = Object.fromEntries(keys.map(key => [key, data[key].trim()]));
  if (new Set([record.baseline, record.candidate, record.alternative]).size !== 3) return null;
  // The original journey defines the required observations. A proposal cannot
  // omit a failed step or replace it with a different, easier one.
  if (checkpoints) {
    const report = scoreObservations(checkpoints, data.observations);
    if (report.missing.length) return null;
    record.observations = report.observations;
  }
  return record;
}

export function holdReason(candidate) {
  if (!candidate.kind && !candidate.checkpoints) return;
  const record = designRecord(candidate.evidence, candidate.kind, candidate.checkpoints);
  if (!record || !candidate.typed || !candidate.peerReplied) return "incomplete";
  const states = Object.values(record.observations ?? {}).map(row => row.state);
  if (states.includes("failed")) return "failed";
  if (states.includes("unverified")) return "unverified";
}

export function requiresHold(candidate) {
  return !!holdReason(candidate);
}

// Adapt a conflicted design once. Its replacement needs fresh evidence and
// an independent vote on the new hash, just like any other design.
export function adaptConflict(plan) {
  const { item } = plan;
  if (plan.mode !== "review" || !item || item.adaptedFrom || requiresHold(item)) return plan;
  // Older implementation rounds tracked a journey but no design comparison.
  // Reopen the question, never infer what won or inherit an old vote.
  if (item.kind == null && item.mode === "implementation" && item.typed === true &&
      item.peerReplied === true && typeof item.focus === "string" && item.focus.trim())
    return { mode: "adapt", kind: "structure", focus: item.focus.trim(),
      source: { cycle: item.cycle, hash: item.hash, legacy: true }, patch: plan.patch };
  if (!item.kind) return plan;
  return { mode: "adapt", kind: item.kind, focus: "适配第 " + item.cycle + " 轮",
    ...(item.checkpoints && { task: item.task, checkpoints: item.checkpoints }),
    source: { cycle: item.cycle, hash: item.hash }, patch: plan.patch };
}
