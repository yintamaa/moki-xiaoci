type Key = Pick<KeyboardEvent, "key" | "shiftKey" | "altKey" | "ctrlKey" | "metaKey" | "repeat" | "defaultPrevented" | "preventDefault"> & {
  nativeEvent: Pick<KeyboardEvent, "isComposing" | "keyCode">;
};

type ComposerActions = { submit: () => void; queue?: () => void; stop?: () => void };

export function composerKeyDown(event: Key, { submit, queue, stop }: ComposerActions) {
  if (event.defaultPrevented || event.shiftKey || event.altKey ||
      event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
  const modified = event.metaKey || event.ctrlKey;
  let action;
  if (event.key === "Enter") action = modified && queue ? queue : submit;
  if (event.key === "Escape" && !modified) action = stop;
  if (!action) return;
  event.preventDefault();
  if (!event.repeat) action();
}

export function sendOnEnter(event: Key, submit: () => void, queue?: () => void) {
  composerKeyDown(event, { submit, queue });
}

export function shortcutLabel(key: string, platform = typeof navigator === "undefined" ? "" : navigator.platform) {
  if (/Mac|iPhone|iPad|iPod/.test(platform)) return (key.length === 1 ? "⌘" : "⌘+") + key;
  return "Ctrl+" + key;
}

export const queueKey = shortcutLabel("Enter");
export function composerHints(label: (source: string, key?: string) => string = (source, key) =>
  source.replace("{0}", key ?? "")) {
  const queueKeys = label("{0} 排队 · Shift+Enter 换行", queueKey);
  return {
    idleKeys: label("Enter 发送 · Shift+Enter 换行"),
    liveKeys: label("Enter 插话 · {0}", queueKeys),
    queueKeys,
    noSteer: label("当前无法插话，草稿已保留。按 {0} 或点「排队」。", queueKey),
  };
}
export const { idleKeys, queueKeys, liveKeys, noSteer } = composerHints();

// Pending intent is local to the open composer. Never persist or replay a POST.
export type Delivery = { target: string; text: string; until: number };
export function deliveryState(intent: Delivery, target: string, text: string, ready: boolean, now = Date.now()) {
  if (intent.target !== target || intent.text !== text || now >= intent.until) return "cancel";
  return ready ? "send" : "wait";
}
// A workbench tab can hide a composer without unmounting it. Only the
// foreground page may deliver this intent. Durable queues are not involved.
export function watchPageWait(intent: Delivery | undefined, page: {
  active: boolean; target: string; input: string; ready: boolean;
}, finish: (result: "send" | "cancel" | "timeout") => void) {
  if (!intent) return;
  if (!page.active || document.hidden) return finish("cancel");
  const state = deliveryState(intent, page.target, page.input, page.ready);
  if (state !== "wait") return finish(state);

  const onVisibility = () => { if (document.hidden) cancel(); };
  const cancel = () => { cleanup(); finish("cancel"); };
  const timer = setTimeout(() => { cleanup(); finish("timeout"); }, intent.until - Date.now());
  function cleanup() {
    clearTimeout(timer);
    document.removeEventListener("visibilitychange", onVisibility);
    window.removeEventListener("pagehide", cancel);
  }
  document.addEventListener("visibilitychange", onVisibility);
  window.addEventListener("pagehide", cancel);
  return cleanup;
}

export function retryDelay(attempt: number) {
  return [500, 1500, 4000][attempt] ?? null;
}

export function browserAction(input = "", fallback = "操作浏览器或应用") {
  if (!input.trimStart().startsWith("{")) return input || fallback;
  try {
    const action = JSON.parse(input);
    if (typeof action.title === "string" && action.title.trim()) return action.title;
  } catch {}
  return fallback;
}
