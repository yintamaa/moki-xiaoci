import type { createDrafts } from "./drafts";

type Content = { text: string; effort?: string };
type Queued = Content & { id: string };
type Book = ReturnType<typeof createDrafts>;
type Port = {
  newKey: () => string;
  commit: () => Promise<boolean> | undefined;
  withdraw: (task: string, ticket: string, key: string, recover: boolean) => Promise<void>;
  receipt: (task: string, key: string) => Promise<Content>;
  saved: (task: string, key: string) => Promise<void>;
  uncertain: (error: unknown) => boolean;
};
const draft = (text: string) => ({ text, fields: {} });
export const withdrawalKey = (task: string) => "withdraw:" + task;

// One explicit action per task, serialized with sends by the host. Only the
// operation ID survives a reload. A legacy server needs the exact old ticket
// on retry, so that option is available only in the original document.
export function createWithdrawals(book: Book, port: Port) {
  const legacy = new Map<string, { key: string; item: Queued }>();
  const current = (task: string) => book.read(withdrawalKey(task)).text || legacy.get(task)?.key;
  const committed = async () => !book.limited() && (await port.commit() ?? true);
  const editor = (task: string) => "task:" + task;
  const mark = (task: string, id: string) => {
    const key = withdrawalKey(task);
    return book.replaceMany([{ key, before: book.read(key), next: {text:id, fields:{recovery:"withdraw"}} }], "preserve");
  };
  const forget = (task: string, key: string) => {
    if (current(task) !== key) return;
    if (legacy.delete(task)) return;
    mark(task, "");
  };

  async function restore(task: string, key: string, item: Content) {
    if (!item || typeof item.text !== "string" || !item.text.trim() ||
        (item.effort !== undefined && typeof item.effort !== "string")) return "invalid";
    if (current(task) !== key) return "changed";
    const name = editor(task), before = book.read(name);
    if (before.retryKey) return "sending";
    const next = { ...before, text: before.text ? before.text + "\n" + item.text : item.text };
    const changes = [{ key: name, before, next }];
    if (!before.text) {
      const effort = "task-effort:" + task;
      changes.push({ key: effort, before: book.read(effort), next: draft(item.effort === undefined ? "" : ":" + item.effort) });
    }
    const marker = withdrawalKey(task);
    const recover = !legacy.has(task);
    if (recover) changes.push({ key: marker, before: book.read(marker), next: draft("") });
    if (!book.replaceMany(changes, "preserve")) return "changed";
    legacy.delete(task);
    if (!await committed()) return "unsaved";
    // A failed cleanup must not put the text back twice. The server also expires it.
    if (recover) void port.saved(task, key).catch(() => {});
    return "restored";
  }

  async function send(task: string, key: string, item: Queued, recover: boolean) {
    try {
      await port.withdraw(task, item.id, key, recover);
    } catch (error) {
      if (port.uncertain(error)) return "unknown";
      forget(task, key);
      throw error;
    }
    return restore(task, key, item);
  }

  return {
    current,
    forget,
    legacy: (task: string) => legacy.get(task)?.item,
    async start(task: string, item: Queued, recover: boolean) {
      if (current(task)) return "changed";
      if (book.read(editor(task)).retryKey) return "sending";
      const key = port.newKey();
      if (recover) {
        if (!mark(task, key)) return "changed";
        if (!await committed()) {
          forget(task, key);
          return "blocked";
        }
        if (current(task) !== key) return "changed";
      } else {
        legacy.set(task, { key, item });
      }
      return send(task, key, item, recover);
    },
    async check(task: string, key: string) {
      if (current(task) !== key) return "changed";
      if (book.read(editor(task)).retryKey) return "sending";
      const old = legacy.get(task);
      if (old) return send(task, key, old.item, false);
      return restore(task, key, await port.receipt(task, key));
    },
  };
}
