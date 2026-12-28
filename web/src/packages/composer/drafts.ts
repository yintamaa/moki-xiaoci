// A draft is editable content. Never restore a send, approval or attachment.
// The host supplies the destination, a private namespace and optional storage.
export type Draft = Readonly<{
  text: string;
  fields: Readonly<Record<string, string>>;
  retryKey?: string;
  retryIntent?: string;
}>;
const empty: Draft = { text: "", fields: {} };
type StoragePort = Pick<Storage, "getItem" | "setItem" | "removeItem">;
type Options = { storage?: () => StoragePort; namespace?: string; maxAge?: number; ready?: Promise<void> };

export function createDrafts({ storage, namespace = "drafts", maxAge = 86400000, ready }: Options = {}) {
  const entries = new Map<string, Draft & { updated: number }>();
  const listeners = new Set<() => void>();
  const pending = new Set<string>();
  const read = (key: string): Draft => entries.get(key) ?? empty;
  let limited = false;
  // Track the last committed snapshot independently of in-memory edits. A
  // failed recovery can leave a receipt on disk even after the editor merged it.
  let savedRecovery = false;
  const recovery = ([, value]: [string, Draft]) => !!value.fields.recovery;
  function persist(keepPrevious = false) {
    if (!storage) return;
    try {
      const db = storage();
      const cutoff = Date.now() - maxAge;
      const current = [...entries].filter(([, value]) => value.updated > cutoff);
      if (current.length) db.setItem(namespace, JSON.stringify(current));
      else db.removeItem(namespace);
      savedRecovery = current.some(recovery);
      limited = false;
    } catch {
      // A send must not revive an acknowledged message. When recovering
      // unsent text the previous snapshot is itself the recovery path.
      if (!keepPrevious) {
        try { storage().removeItem(namespace); savedRecovery = false; } catch { /* Storage is blocked. */ }
      }
      limited = true;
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
        savedRecovery = [...entries].some(recovery);
        if (saved.length !== entries.size) persist(savedRecovery);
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
  function replaceMany(changes: readonly { key: string; before: Draft; next: Draft }[], onFailure: "clear" | "preserve" = "clear") {
    if (!changes.length || (changes.length > 1 && new Set(changes.map(item => item.key)).size !== changes.length) ||
        changes.some(({ key, before }) => read(key) !== before)) return false;
    for (const { key, next } of changes) assign(key, next);
    persist(onFailure === "preserve" || (savedRecovery && changes.every(item => item.next.text)));
    listeners.forEach(notify => notify());
    return true;
  }
  function replace(key: string, before: Draft, next: Draft) {
    return replaceMany([{ key, before, next }]);
  }
  // Reserve an operation only on an explicit send. The host describes the
  // target and mode without tickets, secrets, attachments or another copy of
  // the text. An uncertain receipt is never an instruction to resend.
  function begin(key: string, before: Draft, newKey: () => string, intent?: string) {
    if (!before.text.trim() || read(key) !== before || pending.has(key)) return;
    const id = before.retryKey && before.retryIntent === intent ? before.retryKey : newKey();
    pending.add(key);
    replace(key, before, { ...before, retryKey:id, retryIntent:intent });
    const submitted = read(key);
    let done = false;
    return {
      key:id,
      current: () => read(key) === submitted,
      finish(result: "accepted" | "rejected" | "unknown" | "cancelled") {
        if (done) return;
        done = true;
        pending.delete(key);
        if (result !== "unknown") replace(key, submitted, result === "accepted" ? empty :
          result === "cancelled" ? before : { text:before.text, fields:before.fields });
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
