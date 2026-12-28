import { holdReason, matchingEvidence, mergeCheckpoints, scoreObservations } from "./packages/ux-planning/index.mjs";
// A decision is immutable evidence of one attempt. Link later reviews through Git.
import { execFileSync } from "node:child_process";
import { readdir, readFile } from "node:fs/promises";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

export function summarize(decisions, log) {
  const adopted = new Map(), declined = new Map();
  for (const commit of log.split("\x1e")) {
    const [revision, ...body] = commit.trim().split("\n");
    if (!/^[a-f0-9]{40}$/.test(revision)) continue;
    for (const line of body) {
      const match = /^UX-(Candidate|Declined): ([a-f0-9]{64})$/.exec(line);
      if (!match) continue;
      const [, kind, hash] = match;
      if (adopted.has(hash) || declined.has(hash)) continue;
      (kind === "Candidate" ? adopted : declined).set(hash, revision);
    }
  }
  const reviews = new Map();
  for (const row of decisions) {
    const hash = row.review?.hash;
    if (hash && row.cycle > (reviews.get(hash)?.cycle ?? 0))
      reviews.set(hash, { ...row.review, cycle: row.cycle, outcome: row.outcome });
  }
  const adaptations = new Map();
  for (const row of decisions) {
    if (row.plan?.mode !== "adapt" || !row.plan.source || row.outcome === "任务中断") continue;
    const { hash } = row.plan.source;
    if (row.cycle > (adaptations.get(hash) ?? 0)) adaptations.set(hash, row.cycle);
  }
  const designs = new Set();
  const candidates = new Map();
  const assessments = [];
  // A later retry can use an older checklist. Require one attempt to cover
  // every step already requested for this patch, without rewriting history.
  // Cycle-10 can precede cycle-9 on disk.
  const scopes = new Map();
  const scoped = decisions.filter(row => row.plan?.checkpoints && row.candidate);
  for (const { plan, candidate } of scoped.sort((a, b) => a.cycle - b.cycle)) {
    scopes.set(candidate.hash, mergeCheckpoints(scopes.get(candidate.hash), plan.checkpoints));
  }
  const durations = [];
  let automatic = 0;
  for (const row of decisions) {
    if (row.outcome?.startsWith("已合入 ")) automatic++;
    const ms = row.finished - Date.parse(row.submitted);
    if (ms >= 0) durations.push(ms);
    if (row.plan?.mode === "design" && row.plan.kind && Number.isSafeInteger(row.cycle))
      designs.add(row.cycle);
    const c = row.candidate;
    const checks = row.plan?.checkpoints ?? row.plan?.item?.checkpoints;
    if (checks) assessments.push({ cycle: row.cycle, mode: row.plan.mode, base: row.head, hash: c?.hash ?? row.review?.hash,
      ...scoreObservations(checks, row.observations ?? c?.evidence?.observations) });
    if (!c || !/^[a-f0-9]{64}$/.test(c.hash)) continue;
    if (scopes.has(c.hash) && !row.plan?.checkpoints) continue;
    if (candidates.get(c.hash)?.cycle > row.cycle) continue;
    const review = reviews.get(c.hash);
    const checkpoints = scopes.get(c.hash);
    const evidence = matchingEvidence(c.evidence, row.plan?.checkpoints, checkpoints);
    const reason = holdReason({ ...c, evidence, kind: row.plan?.kind, checkpoints });
    candidates.set(c.hash, { base: row.head, mode: row.plan?.mode, kind: row.plan?.kind, task: row.plan?.task, evidence,
      adaptedFrom: row.plan?.source?.hash,
      adaptedAt: adaptations.get(c.hash) > row.cycle ? adaptations.get(c.hash) : undefined,
      incomplete: !!reason, holdReason: reason, checkpoints,
      review: review?.cycle > row.cycle ? review : undefined, cycle: row.cycle, focus: row.plan?.focus, hash: c.hash,
      typed: c.typed, peerReplied: c.peerReplied, revision: adopted.get(c.hash), declinedAt: declined.get(c.hash) });
  }
  durations.sort((a, b) => a - b);
  const all = [...candidates.values()].sort((a, b) => b.cycle - a.cycle);
  return { assessments: assessments.sort((a, b) => b.cycle - a.cycle),
    designs: [...designs].sort((a, b) => a - b), attempts: decisions.length, automatic, durationSamples: durations.length,
    medianMinutes: durations.length ? Math.round((durations[(durations.length - 1) >> 1] +
      durations[durations.length >> 1]) / 12000) / 10 : null,
    integrated: all.filter(c => c.revision), declined: all.filter(c => !c.revision && (c.declinedAt || c.review?.vote === "decline")),
    held: all.filter(c => !c.revision && !c.declinedAt && (c.incomplete || c.adaptedAt || c.review) && c.review?.vote !== "decline"),
    pending: all.filter(c => !c.revision && !c.declinedAt && !c.incomplete && !c.adaptedAt && !c.review) };
}

export async function history(root) {
  const decisions = [];
  const dirs = async (path, pattern) => (await readdir(path, { withFileTypes: true }))
    .filter(d => d.isDirectory() && pattern.test(d.name)).map(d => resolve(path, d.name));
  for (const base of await dirs(root, /^[a-f0-9]{40}$/)) {
    for (const cycle of await dirs(base, /^cycle-\d+$/)) {
      for (const file of await readdir(cycle, { withFileTypes: true })) {
        if (file.isFile() && /^decision-\d+\.json$/.test(file.name))
          decisions.push(JSON.parse(await readFile(resolve(cycle, file.name), "utf8")));
      }
    }
  }
  const log = execFileSync("git", ["log", "--format=%x1e%H%n%B", "--grep=^UX-Candidate: ", "--grep=^UX-Declined: ", "HEAD"], { encoding: "utf8" });
  return summarize(decisions, log);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  console.log(JSON.stringify(await history(resolve("data/ux")), null, 2));
