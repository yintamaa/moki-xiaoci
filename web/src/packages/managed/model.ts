// One card is one run of one demand. Turns, retries and repeated delivery
// of the same request must never change the denominator.
export type Target = {node: string; workspace: string; path: string; worktree: boolean};
export type Check = {provider: string; project: string; connection: string; worker?: string};
export type Choice = Target & {workers: string[]; reviewers: string[]; checks: Check[]; knowledge_unavailable?: boolean};
export type Rules = {plan: string; execute: string; test: string; review: string};
export type Project = Target & {
  id: string; revision: number; name: string; mode: "git" | "report"; memory: string;
  worker: string; reviewer: string; worker_model?: string; reviewer_model?: string;
  check?: string; binding?: string; rules: Rules; archived?: boolean;
  select_library?: boolean;
};
export type Demand = {
  goal: string; title?: string; criteria: string; reference?: string; minutes: number; interval?: number;
};
type State = "running" | "blocked" | "ready" | "accepted" | "paused" | "stopped";
type Progress = {
  id: string; revision: number; state: State; created: number; updated: number;
  repairs: number; returns: number; interventions: number; approvals: number;
  waiting?: string; problem?: string; needs_approval?: boolean;
  ready_at?: number; accepted_at?: number;
  series?: string; next_at?: number; superseded?: string; schedule_paused?: boolean;
};
export type Card = Progress & {
  project_id: string; project_name: string; title: string; current?: string; following?: string;
  agent_done?: boolean; reviewed?: boolean;
};
export type Step = {
  kind: "prepare" | "plan" | "execute" | "freeze" | "test" | "control" | "receipt" | "review" | "verify";
  title: string; state: string; instruction?: string; output?: string; task?: string; runtime?: string;
  version?: string; started?: number; ended?: number; operation?: string; next?: number;
  observation?: {
    args: string[]; exit: number; suite: string; total: number; failed: number; skipped?: number;
    case_set?: string; runtime_id?: string; environment?: string[]; runtime_delta?: string[];
    test_scope?: "matched" | "missing" | "unnamed" | "unrelated";
  };
  lesson?: string;
};
export type Run = Progress & Demand & {
  knowledge?: Reference[];
  project: Project; current: number; steps: Step[]; deadline: number; head?: string; base?: string;
  directory?: string; branch?: string; changes?: string; feedback?: string; cancel_task?: string;
  report_from?: number;
  control_files?: string[];
  test_only_files?: string[];
  compare_behavior?: boolean;
  predecessor?: string; retries: number;
};
export type Reference = {id: string; updated: number; origin: "workspace" | "saved" | "linked"; development_only?: boolean; title: string; source: string; text: string};
export type Batch = {project_id: string; revision: number; demands: Demand[]; fingerprint?: string; with_knowledge?: boolean; selected?: string[][]};
export type Preview = {project: Project; demands: Demand[]; base: string; max_items: number; max_repairs: number; fingerprint: string; knowledge?: Reference[][]};
export type Dashboard = {as_of: number; projects: Project[]; runs: Card[]; targets: Choice[]; can_manage: boolean; knowledge_preview?: boolean};
// Remember explicit exclusions only. A first preview that had no hits
// cannot tell us whether to exclude a newly discovered reference.
export const initialSelection = (v: Preview, omitted?: string[][]) => v.knowledge?.map((rows, i) =>
  rows.filter(r => !omitted?.[i]?.includes(r.id))
    .filter(r => r.origin === "workspace" || v.project.select_library && (r.origin === "saved" || r.origin === "linked")).map(r => r.id));
export type Command = {action: string; revision: number; feedback?: string; version?: string};
export type Source = {
  list(): Promise<Dashboard>;
  memories(project: string): Promise<{title: string; body: string}[]>;
  check(project: Project): Promise<{base: string}>;
  save(project: Project, key: string): Promise<Project>;
  preview(batch: Batch): Promise<Preview>;
  start(batch: Batch, key: string): Promise<Card[]>;
  needsPreview?(error: unknown): boolean;
  read(id: string): Promise<Run>;
  act(id: string, command: Command): Promise<Run>;
  diff(id: string, revision: number, head: string): Promise<{diff: string}>;
  subscribe(refresh: () => void): () => void;
  key(): string;
};

export const sameTarget = (a: Target, b: Target) => a.node === b.node && a.workspace === b.workspace &&
  a.path === b.path && !!a.worktree === !!b.worktree;
export const emptyProject = (): Project => ({
  id: "", revision: 0, name: "", node: "", workspace: "", path: "", worktree: false, mode: "git",
  worker: "", reviewer: "", memory: "", rules: {plan: "", execute: "", test: "", review: ""},
});
export const emptyDemand = (): Demand => ({goal: "", criteria: "", minutes: 120});
export const deliverables = (r: Pick<Run, "steps" | "report_from">) =>
  r.steps.slice(r.report_from ?? 0).filter(s=>s.kind==="execute" && s.state==="passed");
export function needsRetest(r: Run) {
  const control = r.steps[r.current];
  if (r.state!=="blocked" || r.project.mode!=="git" || r.project.check || r.reference || !r.control_files?.length ||
    !r.head || control?.kind!=="control" || control.state!=="failed" || control.version!==r.head || !control.observation) return false;
  const steps = r.steps.slice(0,r.current);
  const test = steps[steps.map(s=>s.kind).lastIndexOf("test")];
  return test?.state==="passed" && test.version===r.head && !!test.observation &&
    test.observation.runtime_id!==control.observation.runtime_id;
}
export function verification(r: Pick<Run, "head" | "steps">) {
  if (!r.head) return [];
  const latest = r.steps.map(s=>s.kind).lastIndexOf("freeze");
  if (latest < 0 || r.steps[latest].state !== "passed" || r.steps[latest].version !== r.head) return [];
  return r.steps.slice(latest+1).filter(s=>["test","control","receipt","review"].includes(s.kind)
    && s.version===r.head && s.output && s.state !== "invalid");
}
export const targetOnly = ({node, workspace, path, worktree}: Target): Target => ({node, workspace, path, worktree: !!worktree});
export function chooseTarget(p: Project, target: Target, choices: Choice[], mode = p.mode): Project {
  if (p.path && !sameTarget(p,target)) p = emptyProject();
  const choice = choices.find(c => sameTarget(c, target));
  const workers = (mode === "report" ? choice?.reviewers : choice?.workers) ?? [];
  const preferred = (names: string[]) => names.includes("codex") ? "codex" : names[0] ?? "";
  const same = sameTarget(p, target);
  const worker = same && workers.includes(p.worker) ? p.worker : preferred(workers);
  const reviewer = same && choice?.reviewers.includes(p.reviewer) ? p.reviewer : preferred(choice?.reviewers ?? []);
  return {
    ...p, ...targetOnly(target), mode, name: !p.name || p.name === p.workspace ? target.workspace : p.name,
    worker, reviewer, worker_model: same && p.worker === worker ? p.worker_model : undefined,
    reviewer_model: same && p.reviewer === reviewer ? p.reviewer_model : undefined,
    check: same && mode === "git" ? p.check : undefined, binding: undefined,
  };
}

export const lanes = ["action", "ready", "running", "waiting", "paused", "accepted", "stopped"] as const;
export type Lane = typeof lanes[number];
export function lane(run: Progress): Lane {
  if (run.needs_approval || run.state === "blocked") return "action";
  if (run.state === "running" && run.waiting) return "waiting";
  return run.state;
}

export const metrics = ["total", "done", "reviewed", "accepted", "automatic", "repairs", "blocked", "intervention"] as const;
export type Metric = typeof metrics[number];
type Samples = Record<Metric, Card[]>;
const helped = (r: Card) => r.interventions > 0 || r.approvals > 0;
export function samples(rows: Card[], asOf: number, days: 7 | 30): Samples {
  const total = rows.filter(r => r.created > asOf - days * 86400000 && r.created <= asOf);
  const accepted = total.filter(r => r.state === "accepted" && !!r.accepted_at);
  return {
    total, done: total.filter(r => r.agent_done), reviewed: total.filter(r => r.reviewed),
    accepted, automatic: accepted.filter(r => !helped(r)), repairs: total.filter(r => r.repairs > 0),
    blocked: total.filter(r => r.state === "blocked"), intervention: total.filter(helped),
  };
}

export function groups(rows: Card[], history: boolean) {
  const byLane = new Map<Lane, Card[]>(lanes.map(k => [k, []]));
  for (const r of rows) if (history || !r.superseded) byLane.get(lane(r))!.push(r);
  return Array.from(byLane.entries()).filter(([, cards]) => cards.length);
}

export function validateBatch(demands: Demand[]): "goal" | "criteria" | "minutes" | "interval" | "size" | "" {
  if (!demands.length || demands.length > 8) return "size";
  for (const d of demands) {
    if (!d.goal.trim()) return "goal";
    if (!d.criteria.trim()) return "criteria";
    if (!Number.isInteger(d.minutes) || d.minutes < 5 || d.minutes > 1440) return "minutes";
    if (d.interval !== undefined && d.interval !== 0 && (!Number.isInteger(d.interval) || d.interval < 5 || d.interval > 43200)) return "interval";
  }
  return "";
}
