import { useMemo, useSyncExternalStore } from "react";
import { tr } from "@life-agent/language/locale";
import { createDrafts, selectedDraft } from "../packages/composer/drafts";
import { sentMessages } from "../packages/composer/history";
import { useComposerKeys } from "../packages/composer/useComposerKeys";
import type { TaskEvent } from "../types";
import { pairedPhone } from "../packages/phone";
import { draftStorage } from "../packages/phone/draftStorage";
import { phoneDrafts } from "../packages/phone/durableDrafts";
import { workspacePreference } from "../packages/workspace-picker/choices";
import { desk } from "./desktop";

// Browsers and old clients keep drafts in the current tab. Updated paired
// shells also survive WebView recreation. Their counter rotates on re-pairing.
const epoch = pairedPhone() ? /\bLifeAgentDraft\/(\d+)\b/.exec(navigator.userAgent)?.[1] : undefined;
const namespace = desk.storageKey("life-agent.drafts.v1");
const legacy = typeof window !== "undefined" ? draftStorage(namespace, epoch) : undefined;
const mobile = epoch && legacy ? phoneDrafts(namespace, epoch, legacy) : undefined;
export const drafts = createDrafts({ storage:mobile?.storage ?? legacy, namespace, ready:mobile?.ready });
export const draftCommit = () => mobile?.flush();
// A paired phone may have fallen back to the old draft store. It cannot
// confirm a durable write before removing the only queued copy on the Hub.
export const withdrawalCommit = () => mobile ? mobile.flush() ?? Promise.resolve(false) : undefined;
const transient = createDrafts();

// A preference survives an empty or sent draft. Keep the phone's pairing
// boundary, but let ordinary browser tabs share the choice for this origin.
const workspaceKey = desk.storageKey("life-agent.last-workspace.v1");
export const lastWorkspace = workspacePreference(workspaceKey,
  pairedPhone() ? draftStorage(workspaceKey, epoch) : () => window.localStorage);

export function useDraft(key: string, memoryOnly = false) {
  const book = memoryOnly ? transient : drafts;
  return useSyncExternalStore(book.subscribe, () => book.read(key), () => book.read(key));
}

export function useSessionDraft(key: string, memoryOnly = false) {
  const book = memoryOnly ? transient : drafts;
  const value = useDraft(key, memoryOnly);
  const setValue = (text: string) => book.replace(key, value, { text, fields: {} });
  return [value.text, setValue, value] as const;
}

type HistoryOptions = { skipInitial?: boolean; onRecall?: () => void };

export function useMessageKeys(scope: string, draft: { text: string }, events?: TaskEvent[],
  options: HistoryOptions & { locked?: boolean } = {}) {
  const messages = useMemo(() => events && sentMessages(events, options.skipInitial), [events, options.skipInitial]);
  const available = !!messages?.length && !options.locked;
  const editor = useComposerKeys(scope, draft, available ? messages : undefined, options);
  const hint = (keys: string) => editor.browsing ? tr("↑↓ 翻看历史 · Esc 恢复草稿") :
    available ? keys + tr(" · ↑↓ 历史") : keys;
  return { ...editor, hint };
}

export function useConversationDraft(key: string, events?: TaskEvent[],
  { scope = key, ...options }: HistoryOptions & { scope?: string } = {}) {
  const [, edit, stored] = useSessionDraft(key);
  const editor = useMessageKeys(scope, stored, events, { ...options, locked: !!stored.retryKey });
  return { ...editor, edit, stored, value: selectedDraft(stored, editor.text) };
}

export function useHasDraft(...keys: string[]) {
  return useSyncExternalStore(drafts.subscribe, () => keys.some(key => !!drafts.read(key).text.trim()), () => false);
}

const warning = () => drafts.limited() ? "storage" : mobile?.limited() && drafts.keys().length ? "receipt" : undefined;
function watchWarning(notify:() => void) {
  const stop = drafts.subscribe(notify), cancel = mobile?.subscribe(notify);
  return () => { stop(); cancel?.(); };
}
export const useDraftWarning = () => useSyncExternalStore(watchWarning, warning, () => undefined);
