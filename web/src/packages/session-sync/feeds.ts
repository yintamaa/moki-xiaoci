// Mobile bridges carry status and JSON, but not arbitrary cache headers.
// Cursors and responses stay in this reader, never in persistent storage.
export type ListUpdate<T> = { cursor: string; base?: string; items: (T | [number, number])[] };
type Snapshot<T> = { cursor: string; value: T };
type Read<T> = (cursor: string, signal?: AbortSignal) => Promise<T | undefined>;

function conditional<T, Wire>(read: Read<Wire>, decode: (reply: Wire, previous?: Snapshot<T>) => Snapshot<T>) {
  let last: Snapshot<T> | undefined;
  let sequence = 0;
  return async (signal?: AbortSignal): Promise<T> => {
    const current = ++sequence;
    const previous = last;
    try {
      const reply = await read(previous?.cursor ?? "", signal);
      // A 204 confirms only the exact snapshot used by this request.
      const next = reply === undefined ? previous : decode(reply, previous);
      if (!next) throw Error("Missing initial snapshot");
      if (sequence === current && !signal?.aborted) last = next.cursor ? next : undefined;
      return next.value;
    } catch (error) {
      // Never apply a later delta to an unconfirmed or denied view.
      if (sequence === current) last = undefined;
      throw error;
    }
  };
}

export function snapshotReader<T extends object>(read: Read<T | Snapshot<T>>) {
  return conditional<T, T | Snapshot<T>>(read, reply =>
    "cursor" in reply && "value" in reply ? reply as Snapshot<T> : { cursor: "", value: reply as T });
}

export function listReader<T extends object>(read: Read<T[] | ListUpdate<T>>) {
  return conditional<T[], T[] | ListUpdate<T>>(read, (reply, previous) => {
    // An older Hub ignores sync and returns an ordinary array.
    if (Array.isArray(reply)) return { cursor: "", value: reply };
    const { items, cursor, base } = reply;
    if (!cursor || typeof cursor !== "string" || !Array.isArray(items) || (base && base !== previous?.cursor))
      throw Error("Invalid list snapshot");
    const rows: T[] = [];
    for (const item of items) {
      if (!Array.isArray(item)) {
        if (item === null || typeof item !== "object") throw Error("Invalid list row");
        rows.push(item);
        continue;
      }
      const [start, count] = item;
      if (!base || !previous || item.length !== 2 || !Number.isInteger(start) || !Number.isInteger(count) ||
          start < 0 || count <= 0 || start + count > previous.value.length) throw Error("Invalid list range");
      for (let i = start; i < start + count; i++) rows.push(previous.value[i]);
    }
    return { cursor, value: rows };
  });
}

// Coalesce each feed independently. An unrelated notification cannot
// postpone a task refresh or cause a scan of external sessions.
export function watchFeeds(options: {
  subscribe: (change: (source?: string) => void) => () => void;
  visible: () => boolean;
  counts: () => void; tasks: () => void; outside: () => void; periodic: () => void;
  seconds: number; saveData: boolean;
}) {
  let tasks = false, outside = false, counts = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const clear = () => {
    clearTimeout(timer);
    timer = undefined;
    tasks = outside = counts = false;
  };
  const flush = () => {
    if (options.visible()) {
      if (counts) options.counts();
      if (tasks) options.tasks();
      if (outside) options.outside();
    }
    clear();
  };
  const stop = options.subscribe(source => {
    if (!options.visible()) return;
    // Reconnect, page restore and older iOS bridges have no event source.
    tasks ||= !source || source === "tasks";
    outside ||= !source || source === "outside" || source === "nodes";
    counts ||= source !== "outside" && source !== "nodes" && source !== "reasoning";
    if (timer === undefined && (tasks || outside || counts))
      timer = setTimeout(flush, options.saveData && source ? 2000 : 600);
  });
  const seconds = options.saveData ? Math.max(60, options.seconds) : options.seconds;
  const poll = setInterval(() => {
    if (!options.visible()) return;
    clear();
    options.periodic();
  }, seconds * 1000);
  return () => { stop(); clear(); clearInterval(poll); };
}
