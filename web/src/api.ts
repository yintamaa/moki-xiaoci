import { tr } from "@life-agent/language/locale";
import { request, nativeEvents, pairedPhone } from "./packages/phone";
import { desk } from "./lib/desktop";
import type { Client as ReplyClient, Summary as ReplySummary, View as ReplyView } from "./packages/autoreply";
import type { Client as CommandClient, Summary as CommandChat, View as CommandView } from "./packages/commands";
import { listReader, snapshotReader } from "./packages/session-sync/feeds";
import type { ItemRef } from "./packages/priority";
import type { DialoguePage, DialogueRequest } from "./packages/session-search";
import type { PackOption, PackPreview, PackRequest } from "./packages/workflow-packs";
import type { Quota, QuotaSource, QuotaTarget, UsageReport } from "./packages/usage";
import type {
  AgentPreset, Approval, AssistantState, ModelChoice, Conversation, Counts, CreateTaskReq, Message, NodeStatus, NativeView, OutsideSession, SearchHit, Source, Task, TaskBody,
  TaskEvent, View, Template, TemplateSpec, WorkflowRun, MessageRuleSpec, MessageRule,
} from "./types";

const enc = encodeURIComponent;

export async function req<T>(path: string, init?: RequestInit, expectedStatus?: number): Promise<T> {
  const r = await request(desk.api(path), init);
  if (!r.ok) {
    let msg = `${r.status}`;
    let body: unknown;
    try { body = await r.json(); msg = (body as { error?: string }).error ?? msg; } catch { /* ignore */ }
    throw new ApiError(r.status, msg, body);
  }
  if (expectedStatus && r.status !== expectedStatus) throw new ApiError(r.status, "", { unconfirmed:true });
  if (r.status === 204) return undefined as T;
  return r.json() as Promise<T>;
}

export class ApiError extends Error {
  constructor(public status: number, message: string, public body?: unknown) { super(message); }
  get unconfirmed() { return (this.body as { unconfirmed?: unknown } | undefined)?.unconfirmed === true; }
}

// A temporary loss of the connection to the other computer also returns 503.
// Only a response that explicitly says agents are disabled can hide the tools.
export function agentsDisabled(error: unknown) {
  return error instanceof ApiError && error.status === 503 && error.message.includes("未启用 Agent");
}

// An individual computer list can fail even while counts and the event
// stream stay healthy. Do not retry authorization or configuration errors.
export function retryNodeRead(error: unknown) {
  return error instanceof TypeError ||
    (error instanceof ApiError && error.status === 503 && !agentsDisabled(error));
}

// A task link is meaningful only on its original workbench. If this
// workbench rejects it, don't let a cached list row keep the thread open.
export function taskReadIssue(error: unknown) {
  if (error instanceof ApiError) {
    if (error.status === 404) return { hide: true, message: tr("当前工作台找不到这段会话。请返回核对工作台，或检查会话是否已移除。") };
    if (error.status === 401) return { hide: true, message: tr("连接已失效，请重新连接工作台。") };
    if (error.status === 403) return { hide: true, message: tr("当前连接无权查看这段会话。请在主电脑上核对授权。") };
    if (error.message && error.message !== String(error.status)) return { hide: false, message: tr(error.message) };
  }
  return { hide: false, message: tr("暂时无法读取会话。请检查工作台连接后重试。") };
}

type DecisionReceipt = { approval: Approval; conflict?: "already" | "recorded" | "pending" };

export function decisionText({ approval, conflict }: DecisionReceipt) {
  if (conflict === "pending") return tr("工作台仍显示待审批。请等执行电脑连接后重新读取，再决定是否重试。");
  if (conflict === "recorded")
    return tr("工作台已记录「{0}」，执行电脑尚未确认收到。请在原会话核对进度。", tr(approval.status === "allowed" ? "允许" : "拒绝"));
  if (approval.status === "expired") return tr("Agent 已不再等待（超时自动拒绝）");
  if (conflict === "already") return tr("已在其他设备处理：{0}", tr(approval.status === "allowed" ? "允许" : "拒绝"));
  return tr(approval.status === "allowed" ? "已允许" : "已拒绝");
}

function checkedDecision(id: string, approval?: Approval) {
  if (!approval || approval.id !== id || !["allowed", "denied", "expired"].includes(approval.status)) {
    throw new Error(tr("审批结果未确认，请在原会话核对。不会自动重发。"));
  }
  return approval;
}

export function missingReceipt(error: unknown) {
  if (!(error instanceof ApiError)) return true;
  if (error.unconfirmed || error.status === 408 || error.status === 504) return true;
  // Older workspaces return a bare conflict or the original in-flight label.
  if (error.status === 409) return !error.body || error.message === "任务正在创建中";
  return error.status >= 500 && !error.body;
}

export function stopFailure(reason: unknown) {
  if (reason instanceof ApiError) {
    if (reason.message && reason.message !== String(reason.status)) return reason;
    if (reason.status === 401) return new Error(tr("连接已失效，请重新连接工作台。"));
    if (reason.status === 403) return new Error(tr("当前连接无权停止本轮，请在执行电脑上核对授权。"));
  }
  return new Error(tr("未确认是否已停止。请先查看本轮状态，再决定是否重试。"));
}

const post = (path: string, body?: unknown, headers: Record<string, string> = {}, signal?: AbortSignal) =>
  req<void>(path, {
    method: "POST", signal,
    headers: body ? { "Content-Type": "application/json", ...headers } : headers,
    body: body ? JSON.stringify(body) : undefined,
  });

export const postJSON = <T>(path: string, body: unknown, headers: Record<string, string> = {}) =>
  req<T>(path, { method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(body) });

/** A fresh idempotency key; reuse the same key only for automatic retries of one send. */
export const newOpKey = (): string =>
  (globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`);

export interface Connection extends Source {
  enabled: boolean;
  login?: string;
  account?: string;
  version?: string;
  capabilities?: string[];
  settings?: { name: string; title: string; options: string[]; value: string }[];
}
export type LoginPrompt = { issuer?: string; flow?: string; png?: string; expires_at?: number; url?: string; user_code?: string; interval?: number; done?: boolean };
export type Commands = { agent: string; prefix: string; default_agent: string; runtime: string };
const admin = { "X-Lifeagent-Admin": "1" };
export const commandClient: CommandClient = {
  list: () => req<CommandChat[]>("/api/command-chats", { headers: admin }),
  read: id => req<CommandView>(`/api/conversations/${enc(id)}/commands`, { headers: admin }),
  save: (id, body) => postJSON<CommandView>(`/api/conversations/${enc(id)}/commands`, body, admin),
};
export const replyClient: ReplyClient = {
  list: () => req<ReplySummary[]>("/api/auto-replies", { headers: admin }),
  read: id => req<ReplyView>(`/api/conversations/${enc(id)}/auto-reply`, { headers: admin }),
  change: (id, cmd) => postJSON<void>(`/api/conversations/${enc(id)}/auto-reply`, cmd, admin),
};
const projectURL = "/api/nodes/projects";
const workspaceURL = "/api/nodes/workspaces";
export const folderActions: import("./packages/workspace-picker").FolderActions<NodeStatus> = {
  browse: async (node, path, after, signal, here, disk) => {
    const local = here && desk.scope;
    const read = (url: string) => req<import("./packages/workspace-picker").FolderPage>(url, {
      method: "POST", signal, headers: { "Content-Type": "application/json", ...admin },
      body: JSON.stringify({ node, action: "browse", path, after, disk: disk || undefined }),
    });
    try {
      return await read(local ? projectURL + "?local_browse=1" : projectURL);
    } catch (error) {
      // Older desktop relays reject the new field before calling the executor.
      // Retry this read only, through the same workspace and node.
      if (local && disk && !signal.aborted && error instanceof ApiError && error.status === 400) return read(projectURL);
      throw error;
    }
  },
  register: async (node, change) => {
    const status = await postJSON<NodeStatus>(projectURL, { node, ...change }, admin);
    const project = status.info?.workspaces?.find(ws => ws.name === change.name && ws.worktree === change.worktree);
    if (!status.online || status.name !== node || !project ||
        (change.action === "bind" ? project.path !== change.path : !["/", "\\"].some(sep =>
          project.path === change.path + (change.path.endsWith(sep) ? "" : sep) + change.name))) {
      throw Error(tr("操作未确认，请刷新列表后重试。"));
    }
    window.dispatchEvent(new CustomEvent("lifeagent:workspaces", { detail: status }));
    return { project, status };
  },
  pick: node => postJSON(workspaceURL, {node, action: "pick"}, admin),
  inspect: (node, path, worktree) => postJSON(workspaceURL, {node, action: "inspect", path, worktree}, admin),
  add: async (node, project, after_restart) => {
    const status = await postJSON<NodeStatus>(workspaceURL, {node, action: "add", ...project, after_restart}, admin);
    const returned = [...status.info?.workspaces ?? [], ...status.pending_workspaces ?? []];
    if (status.name !== node || !returned.some(ws => ws.name === project.name && ws.path === project.path && ws.worktree === project.worktree)) {
      throw Error(tr("操作未确认，请刷新列表后重试。"));
    }
    window.dispatchEvent(new CustomEvent("lifeagent:workspaces", { detail: status }));
    return status;
  },
};
const searchDialogue = async ({ query, before, node }: DialogueRequest, signal: AbortSignal) => {
  try {
    const path = node ? `/api/outside/${enc(node)}/search` : "/api/tasks/search";
    return await req<DialoguePage>(path, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ query, before }), signal,
    });
  } catch (error) {
    if (error instanceof ApiError && (error.status === 404 || error.status === 405)) {
      throw new Error(tr("当前服务不支持正文搜索，请更新工作台或返回会话列表按标题查找"));
    }
    throw error;
  }
};
const syncQuery = (cursor: string) => "?sync=1" + (cursor ? "&cursor=" + enc(cursor) : "");
const statusReader = <T extends object>(path: string) =>
  snapshotReader<T>((cursor, signal) => req(path + syncQuery(cursor), { signal }));

// A new page can still point to an older paired Hub. Only a missing
// endpoint selects the old API. Never retry an authorization or read error
// by asking for a wider view.
const feed = listReader<Task>((cursor, signal) => req("/api/task-feed" + syncQuery(cursor), { signal }));
let legacyUntil = 0;
async function taskFeed(signal?: AbortSignal): Promise<Task[]> {
  if (Date.now() >= legacyUntil) {
    try { return await feed(signal); }
    catch (error) {
      if (!(error instanceof ApiError) || error.status !== 404) throw error;
      legacyUntil = Date.now() + 60000;
    }
  }
  const read = (origin: string) => req<Task[]>(`/api/tasks?status=active&limit=100&origin=${origin}&children=1`, { signal });
  const [manual, automatic] = await Promise.all([read("manual"), read("automatic")]);
  const tasks = new Map([...manual, ...automatic].map(t => [t.id, t]));
  if (!signal?.aborted && (manual.length >= 100 || automatic.length >= 100)) {
    for (const t of await read("approvals")) tasks.set(t.id, t);
  }
  return [...tasks.values()];
}

export const api = {
  searchDialogue,
  usage: (signal: AbortSignal) => req<UsageReport>("/api/usage", { signal }),
  quota: {
    list: signal => req<QuotaTarget[]>("/api/usage/quota", { signal }),
    read: (node, runtime, signal) => req<Quota>(`/api/usage/quota?node=${enc(node)}&runtime=${enc(runtime)}`, { signal }),
  } satisfies QuotaSource,
  packs: () => req<PackOption[]>("/api/workflow-packs", { headers: admin }),
  previewPack: (request: PackRequest) => postJSON<PackPreview>("/api/workflow-packs/preview", request, admin),
  startPack: (request: PackRequest, key: string) => postJSON<WorkflowRun>("/api/workflow-packs/runs", request, { ...admin, "Idempotency-Key": key }),
  connections: () => req<Connection[]>("/api/connections", { headers: admin }),
  saveExtensionSettings: (id: string, values: Record<string, string>) => post(`/api/connections/${enc(id)}/settings`, values, admin),
  connectionAction: (id: string, action: string, flow?: string) =>
    postJSON<LoginPrompt | undefined>(`/api/connections/${enc(id)}/${action}`, { flow }, admin),
  commands: (id: string, agent?: string) => {
    const path = `/api/conversations/${enc(id)}/commands`;
    return agent === undefined ? req<Commands>(path, { headers: admin }) : postJSON<Commands>(path, { agent }, admin);
  },
  sources: (counts = false) => req<Source[]>(counts ? "/api/sources?counts=1" : "/api/sources"),
  counts: (signal?: AbortSignal) => req<Counts>("/api/counts", { signal }),
  conversation: (id: string) => req<Conversation>(`/api/conversations/${enc(id)}`),
  conversations: (view: View, sources: string[] = [], before?: Conversation) => {
    const q = new URLSearchParams({ view, limit: "50" });
    sources.forEach((s) => q.append("source", s));
    if (before) { q.set("before", before.last_message_at); q.set("before_id", before.id); }
    return req<Conversation[]>(`/api/conversations?${q}`);
  },
  messages: (id: string, before?: string) => req<Message[]>(`/api/conversations/${enc(id)}/messages?limit=50${before ? "&before_id=" + enc(before) : ""}`),
  /** seenAt = newest message the user had on screen; newer messages stay unread. */
  read: (id: string, seenAt?: string) =>
    post(`/api/conversations/${enc(id)}/read`, seenAt ? { seen_at: seenAt } : undefined),
  /** Rejects with ApiError 409 if messages arrived after seenAt (they won't be dismissed). */
  done: (id: string, seenAt?: string) =>
    post(`/api/conversations/${enc(id)}/done`, seenAt ? { seen_at: seenAt } : undefined),
  history: (id: string, before?: number) => postJSON<{ messages: Message[]; before: number }>(
    `/api/conversations/${enc(id)}/history`, { before }, admin),
  readReceipt: (id: string, message_id: string, fingerprint: string) =>
    postJSON<void>(`/api/conversations/${enc(id)}/read-receipt`, { message_id, fingerprint },
      { ...admin, "Idempotency-Key": newOpKey() }),
  react: (id: string, message_id: string, key: string, active: boolean, fingerprint: string) =>
    postJSON<void>(`/api/conversations/${enc(id)}/reaction`, { message_id, key, active, fingerprint },
      { ...admin, "Idempotency-Key": newOpKey() }),
  sendAttachment: (id: string, file: File, kind: "image" | "file", fingerprint: string, op: string) =>
    req<void>(`/api/conversations/${enc(id)}/attachment?kind=${kind}&name=${enc(file.name)}`, {
      method: "POST", body: file, headers: { ...admin, "X-Lifeagent-Fingerprint": fingerprint, "Idempotency-Key": op },
    }),
  prepareSend: (id: string) => postJSON<{fingerprint: string; can_reply: boolean; can_react: boolean; can_attach?: boolean; emoji_keys?: string[]}>(`/api/conversations/${enc(id)}/prepare-send`, {}, admin),
  send: (id: string, text: string, opKey: string, reply_to?: string, fingerprint?: string) =>
    fingerprint ? postJSON<{ message_id: string } | undefined>(`/api/conversations/${enc(id)}/send`, { text, reply_to, fingerprint, receipt: true },
      { "Idempotency-Key": opKey, ...admin }) :
      post(`/api/conversations/${enc(id)}/send`, { text, reply_to }, { "Idempotency-Key": opKey }),
  search: async (q: string, signal?: AbortSignal) => req<SearchHit[]>(`/api/search?q=${enc(q)}&limit=50`, { signal }),

  workflowInbox: () => req<Record<string, number>>("/api/workflow-inbox"),
  messageRules: () => req<MessageRule[]>("/api/message-rules"),
  addMessageRule: (spec: MessageRuleSpec) =>
    postJSON<MessageRule>("/api/message-rules", spec),
  pauseMessageRule: (id: string, paused: boolean) =>
    postJSON<MessageRule>(`/api/message-rules/${enc(id)}/pause`, { paused }),
  deleteMessageRule: (id: string) =>
    req<void>(`/api/message-rules/${enc(id)}`, { method: "DELETE" }),
  workflowReply: (r: WorkflowRun, text: string) =>
    postJSON<WorkflowRun>(`/api/workflow-runs/${enc(r.id)}/reply`, { revision: r.revision, text }, r.trigger?.owner ? admin : {}),
  templates: () => req<Template[]>("/api/templates"),
  saveTemplate: (spec: TemplateSpec, id?: string) => req<Template>(id ? `/api/templates/${enc(id)}` : "/api/templates", {
      method: id ? "PUT" : "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(spec),
    }),
  deleteTemplate: (id: string) => req<void>(`/api/templates/${enc(id)}`, { method: "DELETE" }),
  resetResident: (id: string, task_id: string) => postJSON<Template>(`/api/templates/${enc(id)}/reset-session`, { task_id }),
  schedule: (id: string, paused: boolean) => postJSON<Template>(`/api/templates/${enc(id)}/schedule`, { paused }),
  workflowRuns: (conversation?: string | null, template?: string | null, include?: string | null) => {
    const params = new URLSearchParams();
    if (conversation) params.set("conversation_id", conversation);
    if (template) params.set("template_id", template);
    if (include) params.set("include", include);
    return req<WorkflowRun[]>("/api/workflow-runs" + (params.size ? "?" + params : ""));
  },
  startWorkflow: (id: string, instruction: string, key: string, conversation_id?: string) =>
    postJSON<WorkflowRun>(`/api/templates/${enc(id)}/runs`, { instruction, conversation_id }, { "Idempotency-Key": key }),
  workflowAction: (r: WorkflowRun, action: "confirm" | "retry" | "cancel" | "discard") =>
    postJSON<WorkflowRun>(`/api/workflow-runs/${enc(r.id)}/${action}`, { revision: r.revision }, r.pack || r.trigger?.owner ? admin : {}),

  // ---- agent orchestration ----
  nodes: statusReader<NodeStatus[]>("/api/nodes"),
  changeTool: async (change: import("./packages/runtime-picker/choices").ToolChange | {node: string; action: "refresh"}) => {
    const info = await postJSON<import("./types").NodeInfo>("/api/nodes/tools", change, admin);
    window.dispatchEvent(new CustomEvent("lifeagent:tools", { detail: info }));
    return info;
  },
  agents: () => req<AgentPreset[]>("/api/agents"),
  taskFeed,
  taskReader: (id: string) => statusReader<TaskBody>(`/api/tasks/${enc(id)}`),
  task: (id: string, signal?: AbortSignal) => req<Task>(`/api/tasks/${enc(id)}`, { signal }),
  /** Incremental: only events with seq > after. */
  taskEvents: (id: string, after: number, limit?: number, signal?: AbortSignal) =>
    req<TaskEvent[]>(`/api/tasks/${enc(id)}/events?after=${after}${limit ? "&limit=" + limit : ""}`, { signal }),
  /** opKey: keep the same key across automatic retries of one submit. */
  createTask: (body: CreateTaskReq, opKey: string) =>
    postJSON<Task>("/api/tasks", body, { "Idempotency-Key": opKey }),
  taskInput: (id: string, text: string, effort?: string, key = newOpKey()) =>
    post(`/api/tasks/${enc(id)}/input`, { text, effort }, { "Idempotency-Key": key }),
  taskAction: (id: string, action: { mode: "queue" | "steer" | "withdraw"; text?: string; effort?: string; ticket?: string; turn_at?: string; recover?: true }, key = newOpKey()) =>
    post(`/api/tasks/${enc(id)}/action`, action, { "Idempotency-Key": key }),
  steerReceipt: (id: string, key: string) => req<void>(`/api/tasks/${enc(id)}/action`, {
    method: "POST", headers: { "Content-Type": "application/json", "Idempotency-Key": key },
    body: JSON.stringify({ mode:"steer-receipt" }),
  }, 204),
  withdrawalReceipt: (id: string, key: string) =>
    postJSON<{text: string; effort?: string}>(`/api/tasks/${enc(id)}/action`, { mode: "withdraw-receipt" }, { "Idempotency-Key": key }),
  withdrawalSaved: (id: string, key: string) =>
    post(`/api/tasks/${enc(id)}/action`, { mode: "withdraw-saved" }, { "Idempotency-Key": key }),
  taskCancel: async (id: string) => {
    try { await post(`/api/tasks/${enc(id)}/cancel`); }
    catch (reason) { throw stopFailure(reason); }
  },
  taskClose: (id: string) => post(`/api/tasks/${enc(id)}/close`),
  childrenReader: (id: string) => statusReader<Task[]>(`/api/tasks/${enc(id)}/children`),
  /** Dispatch the lead's pending plan. 409 when there is none (e.g. another device started it). */
  teamStart: (id: string, plan = "") => post(`/api/tasks/${enc(id)}/team/start?plan=${enc(plan)}`),
  teamSummarize: (id: string) => post(`/api/tasks/${enc(id)}/team/summarize`),
  outsideEffort: (node: string, id: string, lease: string, signal: AbortSignal) =>
    req<NativeView>(`/api/outside/${enc(node)}/${enc(id)}/native?effort=1`, { headers: { "X-Outside-Lease": lease }, signal }),
  outsideNative: (node: string, id: string, lease: string, skills = false, signal?: AbortSignal) =>
    req<NativeView>(`/api/outside/${enc(node)}/${enc(id)}/native${skills ? "?skills=1" : ""}`, { headers: { "X-Outside-Lease": lease }, signal }),
  outsideControl: (node: string, id: string, cmd: object, opKey: string, signal?: AbortSignal) =>
    post(`/api/outside/${enc(node)}/${enc(id)}/control`, cmd, { "Idempotency-Key": opKey, ...admin }, signal).then(() => notify("outside")),
  /** Sessions the user runs themselves on each node. */
  outside: listReader<OutsideSession>((cursor, signal) => req("/api/outside" + syncQuery(cursor), { signal })),
  /** Incremental like taskEvents; read live from the node. 404 once the session ended. */
  outsideEvents: (node: string, id: string, after: number, signal?: AbortSignal) =>
    req<TaskEvent[]>(`/api/outside/${enc(node)}/${enc(id)}/events?after=${after}`, { signal }),
  // ---- 小刺 (main session) ----
  assistant: statusReader<AssistantState>("/api/assistant"),
  /** Talk to 小刺; queued while it is busy. */
  ask: (text: string, choice?: ModelChoice, runtime?: string, switch_from?: string, options?: {main_id?: string; mode?: string; ticket?: string; question?: string; goal_mode?: string; goal_limit?: number; priority?: ItemRef}, key = newOpKey()) =>
    postJSON<Task>("/api/assistant/messages", { text, choice, runtime, switch_from, ...options }, { "Idempotency-Key": key }),
  assistantReceipt: (key: string) =>
    postJSON<Task>("/api/assistant/messages", { mode:"receipt" }, { "Idempotency-Key": key }),
  controlGoal: (id: string, command: "pause" | "resume" | "end") => post(`/api/assistant/goals/${enc(id)}/${command}`, {}),
  handoff: () => postJSON<Task>("/api/assistant/handoff", {}),
  noteAction: (id: string, action: "accept" | "cancel" | "resume", text?: string) =>
    post(`/api/assistant/notes/${enc(id)}`, { action, text }),
  approvals: (pendingOnly: boolean, taskId?: string, signal?: AbortSignal) =>
    req<Approval[]>(`/api/approvals?pending=${pendingOnly ? 1 : 0}${taskId ? `&task_id=${enc(taskId)}` : ""}`, { signal }),
  // Recording the decision and delivering it to the executor are separate.
  // Legacy hosts could synthesize "expired" on delivery failure. Require a
  // fresh read for those replies and never repeat a write on reconnect.
  decide: async (id: string, allow: boolean): Promise<DecisionReceipt> => {
    try {
      const row = checkedDecision(id, await postJSON<Approval>(`/api/approvals/${enc(id)}`, { allow }));
      if (row.status === (allow ? "allowed" : "denied")) return { approval: row };
    } catch (e) {
      if (!(e instanceof ApiError) || (e.status !== 409 && e.status !== 410)) throw e;
      const body = e.body as { approval?: Approval; error?: unknown } | undefined;
      const a = body?.approval;
      if (e.status === 409) return { approval: checkedDecision(id, a), conflict: "already" };
      if (a?.id === id && typeof body?.error === "string" && body.error.trim()) {
        if (a.status === "pending") return { approval: a, conflict: "pending" };
        if (a.status === "allowed" || a.status === "denied") return { approval: a, conflict: "recorded" };
      }
    }
    throw new Error(tr("审批结果未确认，请在原会话核对。不会自动重发。"));
  },
};

// ---- web push (requires a backend + service worker) ----
export const pushApi = {
  vapid: () => req<{ public_key: string }>("/api/push/vapid"),
  subscribe: (sub: PushSubscriptionJSON) => postJSON<void>("/api/push/subscribe", sub),
  unsubscribe: (endpoint: string) => postJSON<void>("/api/push/unsubscribe", { endpoint }),
  /** delivered = web_push + stream; stream counts Android apps on the long connection. */
  test: () => postJSON<{ delivered: number; web_push?: number; stream?: number }>("/api/push/test", {}),
};

/**
 * Subscribe to backend change events. Returns unsubscribe.
 * Each event carries the hub's change seq as its SSE id; on reconnect the
 * browser sends Last-Event-ID and the hub immediately reports anything missed.
 */
let es: EventSource | null = null;
type ChangeListener = (source?: string) => void;
const listeners = new Map<ChangeListener, (() => boolean) | undefined>();
let retry: ReturnType<typeof setTimeout> | undefined;
const notify = (source?: string) => listeners.forEach((background, listener) => {
  if (!document.hidden || background?.()) listener(source);
});

function connectEvents(recovering = false, delay = 3000) {
  const stream = new EventSource(desk.api("/api/events"));
  es = stream;
  stream.addEventListener("changed", event => {
    if (es !== stream) return;
    let source: unknown;
    try { source = JSON.parse(event.data)?.source; } catch { /* refresh all on a legacy event */ }
    notify(typeof source === "string" ? source : undefined);
    if (source === "reasoning") window.dispatchEvent(new Event("lifeagent:reasoning"));
  });
  stream.addEventListener("open", () => {
    if (es !== stream) return;
    clearTimeout(retry);
    retry = undefined;
    delay = 3000;
    // A newly constructed stream has no Last-Event-ID. Refresh all views
    // even when the last update was committed while we were offline.
    if (recovering) notify();
    recovering = false;
  });
  stream.addEventListener("error", () => {
    if (es !== stream || retry !== undefined) return;
    recovering = true;
    // Leave native reconnects alone. Some clients only enter CLOSED after
    // their error handler returns, so check the state after a short delay.
    retry = setTimeout(() => {
      retry = undefined;
      if (es === stream && stream.readyState === EventSource.CLOSED) {
        connectEvents(true, Math.min(60000, delay * 2));
      }
    }, delay);
  });
}

function closeEvents() {
  clearTimeout(retry);
  retry = undefined;
  es?.close();
  es = null;
}

// Keep one stream for background transcripts. Hidden tabs with no live
// readers still release their HTTP/1 slot. A frozen page may miss any event.
function syncVisibility() {
  if (document.hidden && !Array.from(listeners.values()).some(active => active?.())) {
    closeEvents();
    return;
  }
  if (!es && listeners.size && typeof EventSource !== "undefined") connectEvents();
  notify();
}

function restorePage(event: PageTransitionEvent) {
  if (event.persisted) syncVisibility();
}

// The native iOS bridge and reconnects send an unscoped change. Coalesce
// bursts there, and allow one trailing read if a node changes during a fetch.
export function watchNodes(read: () => Promise<void>, needsPolling = () => true, needsRetry?: () => boolean) {
  let pending: ReturnType<typeof setTimeout> | undefined;
  let running = false, again = false, closed = false;
  async function refresh() {
    pending = undefined;
    if (running) { again = true; return; }
    running = true;
    try {
      do {
        again = false;
        await read();
      } while (again && !closed);
    } finally { running = false; }
  }
  const stop = subscribe(source => {
    if (source === "nodes") { clearTimeout(pending); void refresh(); }
    else if (!source && pending === undefined) pending = setTimeout(refresh, 1000);
  });
  // Android WebView can keep an intercepted stream open without delivering
  // a small change to the page. Poll only when a foreground view needs it.
  // Other clients only need a follow-up after a transient failure. Reuse
  // the same timer and read guard so an event and a retry cannot race.
  const android = pairedPhone() && !nativeEvents();
  const poll = android || needsRetry ? setInterval(() => {
    if (!document.hidden && !running && pending === undefined &&
        ((android && needsPolling()) || needsRetry?.())) void refresh();
  }, 5000) : undefined;
  return () => { closed = true; clearInterval(poll); clearTimeout(pending); stop(); };
}

export function subscribe(onChange: ChangeListener, background?: () => boolean): () => void {
  if (nativeEvents()) {
    const listener = () => { if (!document.hidden || background?.()) onChange(); };
    window.addEventListener("lifeagent:changed", listener);
    document.addEventListener("visibilitychange", listener);
    return () => {
      window.removeEventListener("lifeagent:changed", listener);
      document.removeEventListener("visibilitychange", listener);
    };
  }
  // Even without a stream, a page which skipped polls while hidden must
  // revalidate its lists as soon as it is restored or comes back online.
  if (typeof document === "undefined" || typeof window === "undefined") return () => {};
  listeners.set(onChange, background);
  if (listeners.size === 1) {
    document.addEventListener("visibilitychange", syncVisibility);
    window.addEventListener("online", syncVisibility);
    window.addEventListener("pagehide", closeEvents);
    window.addEventListener("pageshow", restorePage);
  }
  if (!es && typeof EventSource !== "undefined" && (!document.hidden || background?.())) connectEvents();
  return () => {
    listeners.delete(onChange);
    if (listeners.size === 0) {
      document.removeEventListener("visibilitychange", syncVisibility);
      window.removeEventListener("online", syncVisibility);
      window.removeEventListener("pagehide", closeEvents);
      window.removeEventListener("pageshow", restorePage);
      closeEvents();
    }
  };
}
