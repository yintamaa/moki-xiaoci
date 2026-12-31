export type Placement = "request" | "quoted" | "chat";
export type Chat = { id: string; title: string; kind: string };
export type Summary = Chat & { direct: boolean; prefix: string; revision: number };
export interface Settings {
  agent: string; prefix: string; direct: boolean; mention: boolean; placement: Placement; closing?: string;
  revision: number; binding: string;
}
export interface View extends Settings {
  agents: string[]; default_agent: string; runtimes: Record<string, string>; runtime: string;
  writable: boolean; available: boolean; live: boolean; changed: boolean; suffix: string;
}
export type Update = Settings & { consent: boolean };
export interface Client {
  list(): Promise<Summary[]>;
  read(id: string): Promise<View>;
  save(id: string, update: Update): Promise<View>;
}

export function validPrefix(value: string) {
  const p = value.trim();
  return !p || (p.startsWith("/") && !p.startsWith("//") && [...p].length >= 2 && [...p].length <= 32
    && !/[\s:：\p{Cc}\p{Cf}]/u.test(p) && !/^\/(stop|new)$/i.test(p));
}

export function validClosing(value = "") {
  const p = value.trim();
  return !p || ([...p].length >= 4 && [...p].length <= 100
    && !/[@＠\p{Cc}\p{Cf}\p{Zl}\p{Zp}]|ai 代答|:\/\/|www\./iu.test(p));
}

export function commandSuffix(closing?: string) {
  return "🤖 AI 代答，" + (closing?.trim() || "仅供参考");
}

export function directReady(cfg: View) {
  return cfg.live && !!cfg.binding && cfg.available && cfg.writable && !cfg.changed;
}

export function initial(cfg: View): Update {
  const agent = cfg.agent || cfg.default_agent || cfg.agents[0] || "";
  return { agent, prefix: cfg.prefix, direct: cfg.direct, mention: cfg.mention,
    placement: cfg.placement, closing: cfg.closing || "", revision: cfg.revision, binding: cfg.binding, consent: false };
}

export function prepare(cfg: View, edit: Update, stop = false): Update | undefined {
  if (cfg.revision !== edit.revision) return;
  if (stop) return { ...initial(cfg), direct: false, agent: "", prefix: "", closing: "", mention: false, binding: "", placement: "request" };
  if (!validPrefix(edit.prefix) || !validClosing(edit.closing) || cfg.binding !== edit.binding || cfg.changed) return;
  if (!cfg.live && (edit.mention || edit.placement !== "request" || edit.closing)) return;
  if (edit.direct ? !directReady(cfg) || !edit.consent : !cfg.agents.includes(edit.agent)) return;
  return { ...edit, agent: edit.direct ? "" : edit.agent, consent: edit.direct && edit.consent, prefix: edit.prefix.trim() };
}
