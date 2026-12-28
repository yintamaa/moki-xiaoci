// Older workspaces saved the long form in both the task and its state event.
// This is a presentation hint only. Never infer whether to retry from text.
export function unconfirmedTurn(status?: string, detail?: string) {
  return status === "failed" && (
    detail === "执行电脑已重连，无法确认这轮任务是否完成。请先核对结果，再决定是否重试。" ||
    detail === "节点重连后未找到运行中的任务，也没有收到结束回执，请检查已有产物后决定是否重试"
  );
}

// A status read can arrive before the last page of history. A warning in an
// older turn does not cover a newer request, even if both messages are equal.
export function needsTurnNotice(task: { status: string; error?: string }, events: readonly {
  type: string; payload: { text?: string; input?: string };
}[]) {
  if (!unconfirmedTurn(task.status, task.error)) return false;
  for (let i = events.length - 1; i >= 0; i--) {
    const { type, payload } = events[i];
    if (type === "user") break;
    if (type === "state" && unconfirmedTurn(payload.text, payload.input)) return false;
  }
  return true;
}

// The task snapshot may still carry the previous turn's answer. A reply
// suggestion must belong to the last request in the loaded transcript.
export function confirmedResult(task: {status: string; result: string}, events: readonly {
  type: string; payload: {text?: string; is_error?: boolean};
}[]) {
  if (!task.result || (task.status !== "idle" && task.status !== "done")) return false;
  for (let i = events.length - 1; i >= 0; i--) {
    const { type, payload } = events[i];
    if (type === "result") return !payload.is_error && payload.text === task.result;
    if (type === "user" || type === "state" && payload.text !== "idle") return false;
  }
  return false;
}

// Invalidations are hints, not a reason to throw away a slow response.
// One trailing read covers every hint received during the current read.
export function coalesce(read: () => Promise<void>) {
  let pending = false;
  let running: Promise<void> | undefined;
  return function refresh() {
    pending = true;
    return running ??= (async () => {
      try {
        while (pending) {
          pending = false;
          await read();
        }
      } finally { running = undefined; }
    })();
  };
}

// Either read can invalidate a button before the slower request finishes.
// Keep both in the same refresh so a late reply cannot restore it.
export async function confirmedControls<T>(
  detail: Promise<unknown>, controls: Promise<T>, signal: AbortSignal, invalidate: () => void,
) {
  let failed = false;
  const fail = () => {
    if (failed) return;
    failed = true;
    if (!signal.aborted || signal.reason?.name === "TimeoutError") invalidate();
  };
  if (signal.aborted) fail();
  else signal.addEventListener("abort", fail, { once: true });
  try {
    const [, rows] = await Promise.all([detail.catch(fail), controls.catch(fail)]);
    if (!failed && !signal.aborted) return rows;
  } finally {
    signal.removeEventListener("abort", fail);
  }
}

// A list may arrive after a newer list, or after the decision it preceded.
// Confirmed decisions stay closed. A missing receipt requires a deliberate
// recheck before another pending row can be used. Store no approval content.
export function createDecisionReads() {
  let issued = 0, applied = 0;
  const closed = new Set<string>();
  const uncertain = new Set<string>();
  return {
    begin() {
      const read = ++issued;
      return () => {
        if (read <= applied) return false;
        applied = read;
        return true;
      };
    },
    invalidate() { applied = ++issued; },
    submitted(id: string, confirmed: boolean) {
      applied = ++issued;
      if (confirmed) closed.add(id);
      else uncertain.add(id);
    },
    recheck(id: string) {
      applied = ++issued;
      uncertain.delete(id);
    },
    awaitingCheck(id: string) { return uncertain.has(id); },
    current(row: { id: string; status: string }) {
      return row.status !== "pending" || !(closed.has(row.id) || uncertain.has(row.id));
    },
  };
}

// Report the result of an actual read, not just a change of network.
// Only mounted views with a failed read should subscribe. Never replay writes.
export function createReadRecovery() {
  const listeners = new Set<() => void>();
  let offline = false;
  return {
    watch(read: () => void) {
      listeners.add(read);
      return () => { listeners.delete(read); };
    },
    report(ok: boolean) {
      const recovered = offline && ok;
      offline = !ok;
      if (recovered) for (const read of [...listeners]) read();
      return recovered;
    },
  };
}

type Snapshot<E> = {
  events: E[]; loaded: boolean; error?: unknown;
  unavailable?: string; historyDenied?: string; statusNeeded?: string;
};
type Source<E> = {
  read: (key: string, after: number, signal: AbortSignal) => Promise<E[]>;
  pageSize: (key: string) => number;
  append: (previous: E[], incoming: E[]) => E[];
  // A displayable reason also hides the task until a full history read succeeds.
  revoked: (error: unknown, key: string) => boolean | string;
  // Hosts with separate status and events APIs confirm a fresh status after recovery.
  recheckStatus?: boolean;
  // Remove server-derived labels and actions that can expire independently.
  mask?: (events: E[]) => E[];
};

// The cache belongs to one workbench, not the currently mounted panel.
// Never persist transcripts or use a cursor shared between different keys.
export function createSessionCache<E extends { seq: number }>(source: Source<E>, capacity = 6) {
  const empty: Snapshot<E> = { events: [], loaded: false };
  const sessions = new Map<string, ReturnType<typeof create>>();
  // A list row, a successful events query or reopening the same panel
  // cannot overrule an explicit denial from this workbench's detail API.
  const unavailable = new Map<string, Snapshot<E>>();
  // A successful detail read cannot override a history denial, or vice versa.
  // Keep only a safe message across panel changes, never a server response.
  const recovery = new Map<string, Snapshot<E>>();

  function create(key: string) {
    // On eviction only the reason survives. Re-read history from the start.
    const reason = recovery.get(key)?.statusNeeded;
    if (reason) recovery.set(key, { events: [], loaded: false, historyDenied: reason });
    const listeners = new Set<() => void>();
    const entry = {
      data: empty, listeners, live: false, stopped: false, recheck: false, access: 0, controller: new AbortController(),
      mask() {
        if (!source.mask) return;
        const events = source.mask(entry.data.events);
        if (events === entry.data.events) return;
        entry.data = { ...entry.data, events };
        entry.recheck = true;
        listeners.forEach(notify => notify());
      },
      refresh: coalesce(async () => {
        if (sessions.get(key) !== entry || unavailable.has(key)) return;
        const original = entry.data;
        const access = entry.access;
        const recheck = entry.recheck && listeners.size > 0;
        const previous = recheck ? [] : original.events;
        let after = previous[previous.length - 1]?.seq ?? 0;
        const incoming: E[] = [];
        let error: unknown;
        try {
          for (;;) {
            const controller = entry.controller = new AbortController();
            const timer = setTimeout(() => controller.abort(), 15_000);
            let page: E[];
            try { page = await source.read(key, after, controller.signal); }
            finally { clearTimeout(timer); }
            if (sessions.get(key) !== entry || entry.access !== access) return;
            const cursor = after;
            for (const event of page) {
              if (event.seq <= after) continue;
              incoming.push(event);
              after = event.seq;
            }
            if (page.length < source.pageSize(key) || cursor === after) break;
          }
        } catch (reason) { error = reason; }

        if (sessions.get(key) !== entry || entry.access !== access) return;
        const denied = error ? source.revoked(error, key) : false;
        const pending = recovery.get(key);
        if (denied || (error && pending)) {
          const reason = typeof denied === "string" ? denied : pending?.statusNeeded;
          if (reason) recovery.set(key, { events: [], loaded: false, historyDenied: reason });
          entry.live = false;
          entry.recheck = false;
          entry.data = { events: [], loaded: true, error };
        } else {
          if (entry.data !== original) return; // invalidated while in flight
          if (pending?.historyDenied) {
            if (source.recheckStatus) recovery.set(key, { events: [], loaded: false, statusNeeded: pending.historyDenied });
            else recovery.delete(key);
          }
          if (!recheck && !incoming.length && entry.data.loaded && !error && !entry.data.error) return;
          // Publish once per catch-up, including completed pages on a later failure.
          const events = recheck && error ? original.events : incoming.length ? source.append(previous, incoming) : previous;
          if (recheck && !error) entry.recheck = false;
          entry.data = { events, loaded: true, error };
          if (!listeners.size) entry.mask();
        }
        listeners.forEach(notify => notify());
      }),
    };
    return entry;
  }

  function trim() {
    // Prefer to drop finished sessions. Never evict a mounted detail or preview.
    for (const live of [false, true]) {
      for (const [key, entry] of sessions) {
        if (sessions.size <= capacity) return;
        if (entry.listeners.size || entry.live !== live) continue;
        sessions.delete(key);
        entry.controller.abort();
      }
    }
  }

  function invalidateHistory(key: string, message: string) {
    if (!recovery.get(key)?.historyDenied) recovery.set(key, { events: [], loaded: false, historyDenied: message });
    const entry = sessions.get(key);
    if (!entry) return;
    entry.access++;
    entry.controller.abort();
    entry.live = entry.recheck = false;
    entry.data = { events: [], loaded: false };
    entry.listeners.forEach(notify => notify());
  }

  return {
    snapshot: (key: string) => unavailable.get(key) ?? recovery.get(key) ?? sessions.get(key)?.data ?? empty,
    // Only the read started for this recovery may release the original draft.
    // Keep the hold across notification opens, page changes and late responses.
    confirmStatus(key: string, observed: Snapshot<E>) {
      if (!observed.statusNeeded || unavailable.has(key) || recovery.get(key) !== observed) return;
      const entry = sessions.get(key);
      if (!entry?.data.loaded || entry.data.error) return;
      recovery.delete(key);
      entry.listeners.forEach(notify => notify());
    },
    invalidateHistory,
    detailDenied(key: string, message: string) {
      if (unavailable.get(key)?.unavailable === message) return;
      unavailable.set(key, { events: [], loaded: false, unavailable: message });
      invalidateHistory(key, message);
    },
    detailConfirmed(key: string) {
      if (!unavailable.delete(key)) return;
      const entry = sessions.get(key);
      if (!entry) return;
      entry.listeners.forEach(notify => notify());
      if (entry.listeners.size) void entry.refresh();
    },
    watch(key: string, notify: () => void) {
      const entry = sessions.get(key) ?? create(key);
      sessions.delete(key);
      sessions.set(key, entry);
      entry.listeners.add(notify);
      trim();
      void entry.refresh();
      return () => {
        entry.listeners.delete(notify);
        if (!entry.listeners.size) entry.mask();
        trim();
      };
    },
    activity(key: string, live: boolean, stopped = false) {
      const entry = sessions.get(key);
      if (!entry || (entry.live === live && entry.stopped === stopped)) return;
      entry.stopped = stopped;
      entry.live = live;
      // A final result can arrive with the transition to idle.
      if (!entry.listeners.size || !live) void entry.refresh();
    },
    invalidateLabels() {
      for (const entry of sessions.values()) {
        entry.mask();
        if (entry.recheck && entry.listeners.size) void entry.refresh();
      }
    },
    refresh: (key: string) => sessions.get(key)?.refresh(),
    hasWork: () => Array.from(sessions.values()).some(entry => !entry.stopped && (entry.listeners.size || entry.live)),
    refreshAll(matches?: (key: string) => boolean) {
      for (const [key, entry] of sessions) {
        if (matches && !matches(key)) continue;
        const retry = entry.data.error && !source.revoked(entry.data.error, key);
        if ((!entry.stopped && (entry.listeners.size || entry.live)) || retry) void entry.refresh();
      }
    },
  };
}

// Shared by the paged message list and the live session observer.
export function createTailTracker(follow: { current: boolean }, threshold: number) {
  let previousTop = 0;
  function align(el: HTMLElement) {
    if (follow.current && !el.ownerDocument.hidden && el.clientHeight) {
      el.scrollTop = el.scrollHeight;
      previousTop = el.scrollTop;
    }
  }
  function scroll(el: HTMLElement) {
    if (el.ownerDocument.hidden || !el.clientHeight) return;
    // A delayed scroll event from align() or browser scroll anchoring can
    // arrive after a thumbnail expanded. Only scrolling up leaves the tail.
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < threshold;
    if (nearBottom || el.scrollTop < previousTop) follow.current = nearBottom;
    previousTop = el.scrollTop;
  }
  return { align, scroll };
}

// A mobile tab can hide a mounted thread with display:none. New rows then
// have no measurable height, and revealing them need not change the data.
export function observeTail(el: HTMLElement, follow: { current: boolean }, threshold: number) {
  const doc = el.ownerDocument;
  const tracker = createTailTracker(follow, threshold);
  const align = () => tracker.align(el);
  const onScroll = () => tracker.scroll(el);
  const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(align) : undefined;
  observer?.observe(el);
  doc.addEventListener("visibilitychange", align);
  // Lazy images change scrollHeight without resizing the viewport. The
  // native load event does not bubble, so listen during capture.
  el.addEventListener("load", align, { capture: true });
  el.addEventListener("scroll", onScroll);
  return {
    align,
    disconnect() {
      observer?.disconnect();
      doc.removeEventListener("visibilitychange", align);
      el.removeEventListener("load", align, { capture: true });
      el.removeEventListener("scroll", onScroll);
    },
  };
}
