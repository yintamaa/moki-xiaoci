import { tr } from "@life-agent/language/locale";
import { createSubmissionGroup } from "../packages/composer/submission";
import type { Draft } from "../packages/composer/drafts";
import { checkAssistantReceipt, draftRequest, manualRequest } from "../lib/useTaskDraft";
import { drafts } from "../lib/useSessionDraft";
import { reference, type ItemRef } from "../packages/priority";
import { useEffect, useState, useSyncExternalStore } from "react";
import { reasoningSettings, useReasoningRevision } from "./useSessionCatalog";
import { RuntimeTools } from "./RuntimeTools";
import { api, req } from "../api";
import { useRetryOnReconnect } from "../lib/sessionSync";
import { RUNTIME_LABEL } from "../lib/task";
import type { AssistantState, ModelChoice } from "../types";
import "./assistant-models.css";

import { ModelMenu, ModelIdInput, EffortPicker, catalogForRuntime, nativeEffort, type ModelCatalog as Catalog } from "../packages/model-picker";
const defaults: ModelChoice = { model: "", effort: "" };
const entry = createSubmissionGroup();
export const assistantSubmissions = { today: entry(), chat: entry(), priority: entry() };

// Keep an explicit model selection with its draft, only for the same main session.
type Selection = { session: string; target: string; draft?: ModelChoice; typing: boolean };
function modelDraft() {
  let value: Selection | undefined;
  const listeners = new Set<() => void>();
  return {
    snapshot: () => value,
    subscribe(notify: () => void) {
      listeners.add(notify);
      return () => { listeners.delete(notify); };
    },
    set(next?: Selection) {
      value = next;
      listeners.forEach(notify => notify());
    },
  };
}
const selections = { today: modelDraft(), chat: modelDraft() };

// A new topic can become the current topic before the receipt arrives. Keep
// a way to check the original draft even when the composer has changed.
function useAssistantReceipt(source: keyof typeof selections, composer: {key:string; value:Draft}, busy: boolean) {
  const entry = assistantSubmissions[source];
  const [review, allowReview] = useState("");
  const previous = useSyncExternalStore(drafts.subscribe, () => source === "chat"
    ? drafts.keys().find(key => key.startsWith("assistant-") && drafts.read(key).retryKey) : undefined);
  const key = composer.value.retryKey ? composer.key : previous;
  if (!key || busy) return null;
  const value = drafts.read(key);
  if (!value.retryKey) return null;
  const check = () => {
    allowReview("");
    void entry.run(() => checkAssistantReceipt(key, value, allowReview), () => {});
  };
  const release = () => {
    if (entry.pending() || review !== value.retryKey) return;
    if (drafts.replace(key, value, { text:value.text, fields:value.fields })) entry.dismiss();
    allowReview("");
  };
  return <div className="assistant-receipt" role="status">
    <span>{key === composer.key ? tr("发送未确认，草稿已保留。") : tr("上个话题的发送结果未确认。")}</span>
    <button type="button" onClick={check}>{tr("核对上次发送")}</button>
    {review === value.retryKey && <button type="button" onClick={release}>{tr("已核对，恢复发送")}</button>}
  </div>;
}

export function useAssistantModels(state: AssistantState | null | undefined, busy: boolean, source: keyof typeof selections,
  composer: {key:string; value:Draft}, fresh = false, reload?: () => void) {
  const active = state?.main?.runtime || state?.runtime;
  const receipt = useAssistantReceipt(source, composer, busy);
  const store = selections[source];
  const stored = useSyncExternalStore(store.subscribe, store.snapshot);
  const session = JSON.stringify([state?.main?.id, active, state?.tool_target?.node, state?.tool_target?.workspace]);
  const selected = stored?.session === session ? stored : undefined;
  const { target = "", draft, typing = false } = selected ?? {};
  const setDraft = (next: ModelChoice, manual = typing) =>
    store.set({ session, target, draft: next, typing: manual });
  const runtime = target || active;
  const switching = !!state?.main && runtime !== active;
  const parked = state?.main?.team?.sessions?.[runtime ?? ""] ?? state?.main?.team?.parked;
  const saved = runtime === active ? state?.choice : parked?.runtime === runtime ? parked?.choice : undefined;
  const locked = !!state?.busy || !!state?.queued;
  const [loaded, setCatalog] = useState<Catalog>();
  const catalog = loaded?.runtime === runtime ? loaded : undefined;
  const [failed, setFailed] = useState(false);
  const [retry, refresh] = useState(0);
  useRetryOnReconnect(failed, () => refresh(v => v + 1));
  const revision = useReasoningRevision();
  const available = runtime && (state?.tool_target || state?.runtimes) ? !!state.runtimes?.includes(runtime) : state?.agent_ready;
  useEffect(() => {
    setCatalog(undefined);
    setFailed(false);
    if (!runtime || !available) return;
    const controller = new AbortController();
    req<Catalog>("/api/assistant/models?runtime=" + encodeURIComponent(runtime), { signal: controller.signal })
      .then(data => {
        if (controller.signal.aborted) return;
        const next = catalogForRuntime(runtime, data);
        if (next) setCatalog(next);
        else setFailed(true);
      }).catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => controller.abort();
  }, [retry, runtime, available, session, revision]);

  // A different tab can change the active runtime while this page is open.
  useEffect(() => {
    if (state && stored && stored.session !== session) store.set();
  }, [state, stored, session, store]);

  const choice = draft ?? saved ?? defaults;
  const models = catalog?.models ?? [];
  const current = models.find(m => m.id === (choice.model || catalog?.default));
  const manual = typing || (!!choice.model && !current && !!catalog);
  const native = nativeEffort(runtime);
  const incomplete = !state || (native && !catalog) || !!catalog?.verification_required || (runtime === "agy" && !catalog && !failed) || available === false || (manual && !choice.model.trim()) || (switching && locked);
  const picker = <div className="assistant-models">
    {receipt}
    {runtime && <RuntimeTools key={session} label={tr("小刺运行时")} value={runtime}
      title={locked ? tr("本轮结束后可以切换运行时") : tr("选择小刺运行时")} disabled={busy || locked}
      target={state?.tool_target ?? { node: "", workspace: state?.main?.workspace || "default" }}
      allowed={state?.runtimes ?? []} onUpdate={() => { refresh(v => v + 1); reload?.(); }}
      onSelect={target => store.set({ session, target, typing: false })}/>}
    {available === false ? <>
      <details><summary>{tr("小刺暂不可用")}</summary>{state?.agent_reason || tr("没有可用的 Agent")}</details>
      <a href="#/settings?setup=agent">{tr("检查 AI 工具与项目")}</a>
    </> : catalog && native ? <>
      {catalog.warning ? <small className="runtime-hint" role="status">{catalog.warning} <button type="button" onClick={() => refresh(v => v + 1)}>{tr("重新检测")}</button></small> :
        <small className="runtime-hint">{catalog.default && catalog.default + " · "}{runtime === "t3" ? tr("沿用 T3 的权限和线程设置，停止等待后任务可能仍在运行。") : tr("沿用执行电脑上 TRAE CLI 的权限设置。")}</small>}
    </> : catalog ? <>
      <ModelMenu key={runtime} label={tr("小刺模型")} catalog={catalog} disabled={busy} manual={manual} value={choice.model}
        onCustom={() => { if (!manual) setDraft(defaults, true); }}
        onChange={model => setDraft({ model, effort: "" }, false)}/>
      {manual && <ModelIdInput autoFocus={typing} value={choice.model} disabled={busy}
        onChange={model => setDraft({ model, effort: "" }, true)}/>}
      <EffortPicker settingsHref={reasoningSettings} key={JSON.stringify([session, runtime, choice.model])} catalog={catalog} model={choice.model} value={choice.effort} disabled={busy}
        onChange={effort => setDraft({ ...choice, effort })} retry={() => refresh(v => v + 1)}/>
      {!catalog.warning && !models.length && <small>{tr("未取得目录，可输入模型 ID")}</small>}
    </> : failed ? <button type="button" onClick={() => refresh(v => v + 1)}>{tr("重试加载模型")}</button>
      : <small>{choice.model || tr("跟随默认模型")}</small>}
    {switching && !catalog?.verification_required && <small className="runtime-hint">{locked ? tr("小刺正在处理消息，本轮结束后可切换。") : fresh ? tr("新话题将使用") + " " + RUNTIME_LABEL[runtime!] :
      tr("发送时切换到") + " " + RUNTIME_LABEL[runtime!] + tr("，带上最近对话和未完成任务。切回可继续原会话。")}</small>}
  </div>;
  return { picker, incomplete, available, switching, send: (text: string, action?: string | ItemRef, question?: string, goal_mode?: string, goal_limit?: number) => {
    const priority = typeof action === "object" ? reference(action) : undefined;
    const mode = typeof action === "object" ? "priority" : fresh && !action && !question ? "new_topic" : action;
    const main = state?.main?.id;
    const request = (key: string) => api.ask(text, choice, runtime, switching ? main : undefined,
      { main_id:main, mode, priority, ticket: mode === "steer" ? state?.ticket : undefined, question, goal_mode, goal_limit }, key);
    if (!priority && composer.value.retryKey) return Promise.reject(Error(tr("请先核对上次发送的结果。")));
    const send = priority ? manualRequest("assistant:priority", JSON.stringify([main,runtime,switching,choice,priority,text]), request)
      : draftRequest(composer.key, composer.value, request);
    return send.then(task => {
      store.set();
      return task;
    });
  } };
}
