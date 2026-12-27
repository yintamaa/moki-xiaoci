// Stopping Android's process can drop recent localStorage writes even after
// setItem returned. Keep one copy of the phone's draft book, and wait for its
// transaction before handing an editable message to the native transport.
type RecordValue = { epoch:string; value:string | null; saved:number };
type StoragePort = Pick<Storage, "getItem" | "setItem" | "removeItem">;
const table = "drafts";

function open(timeout:number) {
  return new Promise<IDBDatabase>((resolve, reject) => {
    const request = window.indexedDB.open("life-agent.phone", 1);
    let stopped = false;
    const fail = () => { stopped = true; clearTimeout(timer); reject(); };
    const timer = setTimeout(fail, timeout);
    request.onblocked = request.onerror = fail;
    request.onupgradeneeded = () => {
      if (stopped) request.transaction?.abort();
      else request.result.createObjectStore(table);
    };
    request.onsuccess = () => {
      clearTimeout(timer);
      const db = request.result;
      if (stopped) { db.close(); return; }
      db.onversionchange = () => db.close();
      resolve(db);
    };
  });
}

function change(db:IDBDatabase, key:string, timeout:number, update:(before?:RecordValue) => RecordValue) {
  return new Promise<RecordValue>((resolve, reject) => {
    const tx = db.transaction(table, "readwrite", {durability:"strict"});
    const store = tx.objectStore(table);
    const get = store.get(key);
    let next:RecordValue;
    const timer = setTimeout(() => {
      try { tx.abort(); } catch { /* Already finished. */ }
      reject();
    }, timeout);
    tx.onabort = () => { clearTimeout(timer); reject(); };
    tx.oncomplete = () => { clearTimeout(timer); resolve(next); };
    get.onsuccess = () => {
      try {
        next = update(get.result);
        store.put(next, key);
      } catch { tx.abort(); }
    };
  });
}

// A temporarily unavailable database, or an older bundle after a rollback,
// may have written v1 drafts. Import only edits newer than the last commit.
// A committed empty record also prevents a delayed v1 deletion from reviving
// a message that was acknowledged before a process restart.
function merge(value:string | null, old?:RecordValue) {
  if (!old) return value;
  if (!value) return old.value;
  try {
    const entries = new Map<string, {updated:number}>(JSON.parse(old.value || "[]"));
    for (const [key, draft] of JSON.parse(value)) {
      if (typeof key !== "string" || !(draft?.updated > old.saved)) continue;
      entries.delete(key);
      entries.set(key, draft);
    }
    return entries.size ? JSON.stringify([...entries]) : null;
  } catch { return old.value; }
}

export function phoneDrafts(namespace:string, epoch:string, legacy:() => StoragePort, timeout = 1600) {
  let db:IDBDatabase | undefined;
  let value:string | null = null;
  let pending:Promise<boolean> | undefined;
  let limited = false;
  const listeners = new Set<() => void>();
  const warn = (next:boolean) => {
    if (next === limited) return;
    limited = next;
    listeners.forEach(notify => notify());
  };
  const ready = (async () => {
    let connection:IDBDatabase | undefined;
    try {
      // Attach synchronously so an old page cannot claim a later enrollment.
      legacy();
      connection = await open(timeout);
      const saved = await change(connection, namespace, timeout, old => ({
        epoch, saved:Date.now(), value:merge(legacy().getItem(namespace), old?.epoch === epoch ? old : undefined),
      }));
      db = connection;
      value = saved.value;
      legacy().removeItem(namespace);
    } catch {
      if (!db) connection?.close();
      warn(true);
    }
  })();
  const write = (next:string | null) => {
    value = next;
    const committed = change(db!, namespace, timeout, old => {
      legacy(); // Recheck pairing inside the transaction, including delayed writes.
      if (old?.epoch !== epoch) throw Error("配对已变化");
      return { epoch, saved:Date.now(), value:next };
    }).then(() => true, () => false);
    pending = committed;
    void committed.then(ok => { if (pending === committed) warn(!ok); });
  };
  const book:StoragePort = {
    getItem: () => value,
    setItem: (_, next) => write(next),
    removeItem: () => write(null),
  };
  return {
    ready,
    storage: () => {
      const current = legacy();
      return db ? book : current;
    },
    flush: () => {
      if (!db) return; // Unsupported WebViews keep the v1 store and visible warning.
      return pending?.then(ok => {
        try { legacy(); return ok; } catch { return false; }
      }) ?? Promise.resolve(false);
    },
    limited: () => limited,
    subscribe(notify:() => void) {
      listeners.add(notify);
      return () => { listeners.delete(notify); };
    },
  };
}
