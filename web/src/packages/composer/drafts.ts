// A draft is editable content. Never restore a send, approval or attachment.
// The host supplies the destination, a private namespace and optional storage.
export type Draft = Readonly<{
  text: string;
  fields: Readonly<Record<string, string>>;
  retryKey?: string;
  retryIntent?: string;
}>;
// A recalled line belongs only to the mounted editor until explicitly sent.
// Its original snapshot still guards against an edit in a second view.
type Selection = Draft & { original?: Draft };
export function selectedDraft(original: Draft, text: string): Selection {
  return text === original.text || original.retryKey ? original : { original, text, fields: original.fields };
}

const empty: Draft = { text: "", fields: {} };
type StoragePort = Pick<Storage, "getItem" | "setItem" | "removeItem">;
type Options = { storage?: () => StoragePort; namespace?: string; maxAge?: number; ready?: Promise<void> };
type Saved = Draft & { updated: number };
type Snapshot = [string, Saved][];
type Failure = "clear" | "preserve";

export function createDrafts({ storage, namespace = "drafts", maxAge = 86400000, ready }: Options = {}) {
  const entries = new Map<string, Saved>();
  const listeners = new Set<() => void>();
  const pending = new Set<string>();
  const read = (key: string): Draft => entries.get(key) ?? empty;
  let limited = false;
  // Track the last committed snapshot independently of in-memory edits. A
  // failed recovery can leave a receipt on disk even after the editor merged it.
  let savedRecovery: Snapshot = [];
  const recoverable = (snapshot: Snapshot) =>
    snapshot.some(([, value]) => value.retryKey || value.fields.recovery) ? snapshot : [];
  function persist(keepPrevious = false, cleared: string[] = []) {
    if (!storage) return;
    const write = (current: Snapshot) => {
      const db = storage();
      if (current.length) db.setItem(namespace, JSON.stringify(current));
      else db.removeItem(namespace);
      savedRecovery = recoverable(current);
    };
    try {
      const cutoff = Date.now() - maxAge;
      write([...entries].filter(([, value]) => value.updated > cutoff));
      limited = false;
    } catch {
      limited = true;
      if (keepPrevious) return;
      // An oversized draft in a different editor must not erase the only
      // receipt. Acknowledge any cleared messages in the smaller, previously
      // committed snapshot. Never add an unsaved operation to the fallback.
      const kept = savedRecovery.filter(([key]) => !cleared.includes(key));
      if (kept.length && kept.length === savedRecovery.length) return;
      try { write(recoverable(kept)); } catch { /* Storage is blocked. */ }
    }
  }

  let keys:string[] = [];
  function restore() {
    if (!storage || entries.size) return;
    try {
      const raw = storage().getItem(namespace);
      if (raw) {
        const saved: unknown = JSON.parse(raw);
        if (!Array.isArray(saved)) throw Error();
        const now = Date.now();
        for (const item of saved) {
          if (!Array.isArray(item)) continue;
          const [key, value] = item;
          if (typeof key !== "string" || typeof value?.text !== "string" || !value.text ||
              !Number.isFinite(value.updated) || value.updated > now || now - value.updated >= maxAge ||
              !value.fields || typeof value.fields !== "object" || Array.isArray(value.fields) ||
              !Object.values(value.fields).every(field => typeof field === "string")) continue;
          entries.set(key, { text: value.text, fields: value.fields, updated: value.updated,
            retryKey: typeof value.retryKey === "string" ? value.retryKey : undefined,
            ...(typeof value.retryIntent === "string" && { retryIntent:value.retryIntent }) });
        }
        savedRecovery = recoverable([...entries]);
        if (saved.length !== entries.size) persist(savedRecovery.length > 0);
      }
    } catch {
      try { storage().removeItem(namespace); } catch { /* Warn if writing also fails. */ }
    }
    // Navigation only needs the most recent non-empty keys, not every keystroke.
    keys = [...entries].filter(([, draft]) => draft.text.trim()).map(([key]) => key).reverse();
  }
  const loaded = ready?.then(restore);
  if (!loaded) restore();

  // Compare snapshots, not text. Deleting and retyping the same words is a new edit.
  function assign(key: string, next: Draft) {
    entries.delete(key);
    if (next.text) entries.set(key, { text: next.text, fields: { ...next.fields }, retryKey: next.retryKey,
      ...(next.retryIntent !== undefined && { retryIntent:next.retryIntent }), updated: Date.now() });
    if (next.text.trim()) {
      if (keys[0] !== key) keys = [key, ...keys.filter(item => item !== key)];
    } else if (keys.includes(key)) keys = keys.filter(item => item !== key);
  }
  // Consume a receipt and restore the editor in one storage transaction.
  // A restart must see either the old receipt or the new draft, never both.
  function replaceMany(changes: readonly { key: string; before: Draft; next: Draft }[], onFailure: Failure = "clear") {
    if (!changes.length || (changes.length > 1 && new Set(changes.map(item => item.key)).size !== changes.length) ||
        changes.some(({ key, before }) => read(key) !== before)) return false;
    for (const { key, next } of changes) assign(key, next);
    persist(onFailure === "preserve", changes.filter(item => !item.next.text).map(item => item.key));
    listeners.forEach(notify => notify());
    return true;
  }
  function replace(key: string, before: Draft, next: Draft, onFailure?: Failure) {
    return replaceMany([{ key, before, next }], onFailure);
  }
  // Reserve an operation only on an explicit send. The host describes the
  // target and mode without tickets, secrets, attachments or another copy of
  // the text. An uncertain receipt is never an instruction to resend.
  function begin(key: string, before: Selection, newKey: () => string, intent?: string) {
    const original = before.original ?? before;
    if (!before.text.trim() || read(key) !== original || pending.has(key) || before.original?.retryKey) return;
    const id = before.retryKey && before.retryIntent === intent ? before.retryKey : newKey();
    pending.add(key);
    replace(key, original, { text:before.text, fields:before.fields, retryKey:id, retryIntent:intent }, "preserve");
    const submitted = read(key);
    let done = false;
    return {
      key:id,
      current: () => read(key) === submitted,
      finish(result: "accepted" | "rejected" | "unknown" | "cancelled") {
        if (done) return;
        done = true;
        pending.delete(key);
        if (result === "cancelled") replace(key, submitted, before, "preserve");
        else if (result !== "unknown") replace(key, submitted, result === "accepted" ? empty :
          { text:before.text, fields:before.fields });
      },
    };
  }
  return {
    loaded, begin,
    read, replace, replaceMany,
    keys: (): readonly string[] => keys,
    clear: (key: string, before: Draft) => replace(key, before, empty),
    limited: () => limited && entries.size > 0,
    subscribe(notify: () => void) {
      listeners.add(notify);
      return () => { listeners.delete(notify); };
    },
  };
}
