import { tr } from "@life-agent/language/locale";
import { useSyncExternalStore } from "react";
import { createSubmissionGroup } from "../packages/composer/submission";
import type { Draft } from "../packages/composer/drafts";
import { api, ApiError, missingReceipt, newOpKey } from "../api";
import { draftCommit, drafts, useDraft } from "./useSessionDraft";
import { RUNTIME_LABEL } from "./task";

export const newDraftKey = (tool?: string | null) => "new:" + (tool || "");

// A "new conversation with this tool" link has its own draft. It must also
// be reachable from the ordinary home button and the session picker.
export function useNewDrafts() {
  const keys = useSyncExternalStore(drafts.subscribe, drafts.keys, drafts.keys);
  return keys.filter(key => key.startsWith("new:")).map(key => {
    const tool = key.slice(4);
    const { runtime, target } = drafts.read(key).fields;
    const label = [RUNTIME_LABEL[runtime || tool], target?.split("\0")[1]].filter(Boolean).join(" · ");
    return { href: tool ? "#/new?tool=" + encodeURIComponent(tool) : "#/new", label: label || tr("新会话") };
  });
}

// One lock per composer, independent of its current route or React mount.
const operation = () => createSubmissionGroup()();
const operations = new Map<string, ReturnType<typeof operation>>();
export function useSubmission(key: string) {
  const submit = operations.get(key) ?? operation();
  operations.set(key, submit);
  const busy = useSyncExternalStore(submit.subscribe, submit.pending, submit.pending);
  const { error } = useSyncExternalStore(submit.subscribe, submit.snapshot, submit.snapshot);
  return { ...submit, busy, error };
}

export function sendFailure(e: unknown) {
  if (e instanceof ApiError && e.message && e.message !== String(e.status)) return e;
  if (e instanceof ApiError && e.status === 403) return Error(tr("当前连接没有发送权限，草稿已保留。请检查设备授权。"));
  if (e instanceof ApiError && e.status === 401) return Error(tr("连接已失效，请重新连接工作台。"));
  if (e instanceof ApiError) return Error(tr("发送失败（{0}），草稿已保留。", e.status));
  return Error(tr("发送未确认，草稿已保留。请先核对会话再重试。"));
}

// Persist only an operation ID and the non-sensitive parts of the selected
// action alongside its original draft. The server also verifies the payload.
export async function draftRequest<T>(key: string, value: Draft, request: (id: string) => Promise<T>, intent?: string) {
  const op = drafts.begin(key, value, newOpKey, intent);
  if (!op) throw Error(tr("草稿已变化，请核对后重试。"));
  const saved = draftCommit();
  if (saved) {
    const ok = await saved;
    if (!ok || !op.current()) {
      op.finish("cancelled");
      throw new ApiError(0, ok ? tr("草稿已变化，请核对后重试。") : tr("未能保存发送回执，消息尚未发出。请保留草稿并重试。"));
    }
  }
  try {
    const result = await request(op.key);
    op.finish("accepted");
    return result;
  } catch (error) {
    op.finish(missingReceipt(error) ? "unknown" : "rejected");
    throw error;
  }
}

// The assistant can start or retire a topic between a send and its reply.
// Never reconstruct the old message using the *current* topic, mode or tool.
// A manual check carries only the random receipt ID, even on legacy servers.
export async function checkAssistantReceipt(key: string, value: Draft, allowReview: (id: string) => void) {
  const id = value.retryKey;
  if (!id || drafts.read(key) !== value) throw Error(tr("草稿已变化，请核对后重试。"));
  try {
    const task = await api.assistantReceipt(id);
    if (!task?.id) throw Error();
    drafts.clear(key, value);
    return task;
  } catch (error) {
    if (error instanceof ApiError) {
      if (error.status === 409 && error.unconfirmed) throw Error(tr("上次发送还在处理中，请稍后再核对。"));
      if (!error.unconfirmed && [400,404,409,422].includes(error.status)) {
        allowReview(id);
        throw Error(tr("没查到成功回执。请先查看原话题，确认消息没有发出。"));
      }
    }
    throw Error(tr("暂时无法核对发送结果。连接恢复后请再试，不会自动重发。"));
  }
}

// Withdrawals and one-off delegation have no editable, persistent draft.
// Never put a withdrawal ticket or the source message in browser storage.
const receipts = new Map<string, { intent: string; key: string }>();
export async function manualRequest<T>(source: string, intent: string, request: (id: string) => Promise<T>) {
  const old = receipts.get(source);
  const op = { intent, key: old?.intent === intent ? old.key : newOpKey() };
  receipts.set(source, op);
  try {
    const result = await request(op.key);
    if (receipts.get(source) === op) receipts.delete(source);
    return result;
  } catch (error) {
    if (receipts.get(source) === op && !missingReceipt(error)) receipts.delete(source);
    throw error;
  }
}

export function useTaskDraft(key: string) {
  const value = useDraft(key);
  const submit = useSubmission(key);
  function edit(text: string, fields: Record<string, string> = {}) {
    if (submit.pending()) return;
    submit.dismiss();
    drafts.replace(key, value, { text, fields });
  }
  function send<T>(request: (id: string) => Promise<T>, accepted: (result: T) => void) {
    if (!value.text.trim() || submit.pending() || drafts.read(key) !== value) return;
    return submit.run(async () => {
      try { return await draftRequest(key, value, request); }
      catch (e) {
        if (e instanceof ApiError && missingReceipt(e)) {
          if (e.status === 409) throw Error(tr("任务正在创建中，请稍候"));
          if (e.status === 502) throw Error(tr("会话可能已创建。草稿已保留，请先查看会话列表。"));
        }
        throw sendFailure(e);
      }
    }, accepted);
  }
  return { ...value, edit, send, busy: submit.busy, error: submit.error || (!submit.busy && value.retryKey ? tr("上次发送未确认，请先核对会话再重试。") : "") };
}
