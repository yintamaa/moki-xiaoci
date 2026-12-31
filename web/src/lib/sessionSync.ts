import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useSyncExternalStore } from "react";
import { api, ApiError, subscribe, taskReadIssue } from "../api";
import { appendMemoryEvents, maskMemoryEvents } from "../packages/memory";
import { coalesce, createReadRecovery, createSessionCache, observeTail } from "../packages/session-sync";
import type { OutsideSession, Task, TaskEvent } from "../types";
import { outsideKey, parseOutsideKey } from "./agents";
import { isLive } from "./task";

// The node returns the tail on the first read, then pages of 400. The Hub
// starts at the beginning of a task and returns 500 events per request.
const cache = createSessionCache<TaskEvent>({
  read(key, after, signal) {
    const ext = parseOutsideKey(key);
    return ext ? api.outsideEvents(ext.node, ext.id, after, signal) : api.taskEvents(key, after, 500, signal);
  },
  pageSize: key => parseOutsideKey(key) ? 400 : 500,
  append: appendMemoryEvents,
  mask: maskMemoryEvents,
  recheckStatus: true,
  revoked(error, key) {
    // A closed external terminal legitimately returns 404 on its last read.
    if (parseOutsideKey(key)) return error instanceof ApiError && (error.status === 401 || error.status === 403);
    const issue = taskReadIssue(error);
    return issue.hide && issue.message;
  },
});

export function useSessionSync(tasks: Task[], outside: OutsideSession[] | null, saveData: boolean) {
  useEffect(() => {
    // Only sessions opened by the user have entries. A list refresh never
    // creates subscriptions to unseen histories.
    for (const t of tasks) cache.activity(t.id, isLive(t.status));
  }, [tasks]);
  useEffect(() => {
    for (const o of outside ?? []) cache.activity(outsideKey(o), o.state === "working" || o.state === "needs", o.state === "stopped");
  }, [outside]);

  useEffect(() => {
    const stop = subscribe(source => {
      if (source === "knowledge") cache.invalidateLabels();
      else if (!source) cache.refreshAll();
      else if (source === "tasks") cache.refreshAll(key => !parseOutsideKey(key));
      else if (source === "outside") cache.refreshAll(key => !!parseOutsideKey(key));
    }, cache.hasWork);
    // A node can append to its local transcript without notifying the Hub.
    // Keep event-driven catch-up active even on a metered background tab.
    const background = () => saveData && document.hidden;
    const tasks = setInterval(() => { if (!background()) cache.refreshAll(key => !parseOutsideKey(key)); }, 5000);
    const windows = setInterval(() => { if (!background()) cache.refreshAll(key => !!parseOutsideKey(key)); }, 2000);
    const fallback = saveData ? setInterval(() => { if (document.hidden) cache.refreshAll(); }, 30000) : undefined;
    return () => { stop(); clearInterval(tasks); clearInterval(windows); clearInterval(fallback); };
  }, [saveData]);
}

export const refreshTranscript = cache.refresh;
export const invalidateTranscript = cache.invalidateHistory;
export const taskDetailDenied = cache.detailDenied;
export const taskDetailConfirmed = cache.detailConfirmed;
export function useTranscript(key: string, live?: boolean, stopped = false) {
  const watch = useCallback((notify: () => void) => key ? cache.watch(key, notify) : () => {}, [key]);
  const snapshot = useSyncExternalStore(watch, () => cache.snapshot(key));
  useEffect(() => {
    if (key && live !== undefined) cache.activity(key, live, stopped);
  }, [key, live, stopped]);
  return { ...snapshot, confirmStatus: () => cache.confirmStatus(key, snapshot) };
}

const recovery = createReadRecovery();
export const reportHubRead = recovery.report;
export function useRetryOnReconnect(failed: boolean, read: () => void) {
  useLayoutEffect(() => failed ? recovery.watch(read) : undefined, [failed, read]);
}

// Task controls and assistant status have separate freshness requirements
// from the transcript. A slow status read must not delay transcript updates.
export function useStatusRead(read: (signal: AbortSignal) => Promise<void>) {
  const latest = useRef(read);
  latest.current = read;
  const current = useRef<AbortController>();
  const mounted = useRef(false);
  const load = useMemo(() => coalesce(async () => {
    if (!mounted.current) return;
    const controller = new AbortController();
    current.current = controller;
    const timer = setTimeout(() => controller.abort(new DOMException("Timeout", "TimeoutError")), 15_000);
    try { await latest.current(controller.signal); }
    finally { clearTimeout(timer); }
  }), []);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; current.current?.abort(); };
  }, []);
  return load;
}

export function useFollowTail(changes: readonly unknown[], threshold = 80) {
  const follow = useRef(true);
  const attached = useRef<ReturnType<typeof observeTail>>();
  const scroller = useCallback((el: HTMLDivElement | null) => {
    attached.current?.disconnect();
    attached.current = el ? observeTail(el, follow, threshold) : undefined;
  }, [threshold]);
  useLayoutEffect(() => { attached.current?.align(); }, changes);
  return { scroller, follow };
}
