import { tr } from "@life-agent/language/locale";
import { createContext, useContext } from "react";
import { rememberedWorkspaceKey, workspaceChoices, workspaceIdentity, type Computer, type ComputerIdentity } from "./choices";

// "local" identifies the host's node, not necessarily the user's computer.
// Only the server knows where the current page is being viewed.
function label(node: ComputerIdentity) {
  const name = node.display_name?.trim() || node.name;
  if (node.this_computer) return name === "local" ? tr("本机") : tr("{0}（本机）", name);
  if (node.workspace_host) return name === "local" ? tr("主电脑") : tr("{0}（主电脑）", name);
  return name;
}

// Names belong only on screen. Requests, drafts, project keys and session
// groups continue to use the original node identity.
export function computerNames(nodes: readonly ComputerIdentity[]) {
  const names = new Map<string, { name: string; display?: string }>();
  const counts = new Map<string, number>();
  // Match the leading digits of the pairing ID. A restart can leave only
  // this registration until the other computer shares its name again.
  const prefixes = new Map<string, number>();
  for (const node of nodes) {
    if (!node.paired || !/^node-[0-9a-f]{8}$/.test(node.name)) continue;
    const prefix = node.name.slice(5, 9);
    prefixes.set(prefix, (prefixes.get(prefix) ?? 0) + 1);
  }
  for (const node of nodes) {
    let display = node.display_name?.trim();
    if (node.paired && (!display || display === node.name) && /^node-[0-9a-f]{8}$/.test(node.name)) {
      const prefix = node.name.slice(5, 9);
      const code = prefixes.get(prefix) === 1 ? prefix : node.name.slice(5);
      display = tr("电脑 {0}", code.toUpperCase());
    }
    const name = label({ ...node, display_name: display });
    names.set(node.name, { name, display });
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return (id: string, snapshot?: Omit<ComputerIdentity, "name">, showID = false) => {
    const known = names.get(id);
    // Without the list there is no way to disambiguate a short prefix.
    const unknown = !known && /^node-[0-9a-f]{8}$/.test(id) ? tr("电脑 {0}", id.slice(5).toUpperCase()) : id;
    const name = snapshot && (snapshot.display_name || snapshot.this_computer || snapshot.workspace_host)
      ? label({ ...snapshot, name: id }) : known?.name ?? unknown;
    const ambiguous = (counts.get(name) ?? 0) > (known ? 1 : 0);
    const display = snapshot?.display_name?.trim() || known?.display;
    return (ambiguous || showID && display && display !== id) && name !== id ? name + " · " + id : name;
  };
}

export const ComputerNames = createContext(computerNames([]));
export const useComputerName = () => useContext(ComputerNames);

// An explicit draft target takes precedence over another tab's preference.
// Never infer the original computer by matching a project or display name.
export function unavailableWorkspaceHint(nodes: readonly Computer[], target: string, last: string | null) {
  const [id, project, extra] = (target || rememberedWorkspaceKey(last ?? "")).split("\0");
  if (!id || !project || extra !== undefined)
    return tr("找不到原工作区。请重新选择工作区。");
  const hasOther = workspaceChoices(nodes).some(choice => !choice.pending);
  const suggest = (text: string) => hasOther ? tr("{0}也可以另选工作区。", text) : text;
  const node = nodes.find(n => n.name === id);
  if (!node) return suggest(tr("找不到原来的执行电脑。请检查它是否已连接到这个工作台。"));
  const name = computerNames(nodes)(id);
  if (!node.online) {
    if (node.this_computer)
      return suggest(tr("「{0}」暂时不能接任务。请等「{1}」恢复。", name, project));
    if (!node.paired)
      return suggest(tr("「{0}」已离线。请等电脑上线再用「{1}」。", name, project));
    const sameName = nodes.some(n => n !== node && (n.this_computer || n.workspace_host) &&
      (n.display_name?.trim() || n.name) === name);
    return suggest(sameName
      ? tr("另一台「{0}」未连接。要用「{1}」，请在那台电脑上打开小刺。", name, project)
      : tr("「{0}」未连接。要用「{1}」，请在那台电脑上打开小刺。", name, project));
  }
  const current = node.info?.workspaces?.find(ws => ws.name === project);
  if (!current) {
    if (node.workspace_restart && node.pending_workspaces?.some(ws => ws.name === project))
      return tr("「{0} / {1}」等待生效。任务、待发和审批结束后，请完整重启电脑工作台。", name, project);
    return suggest(tr("「{0}」已连接，找不到项目「{1}」。请核对这台电脑的项目设置。", name, project));
  }
  // The exact preference is about to be restored by the composer.
  if (!target && workspaceIdentity(id, current) === last) return "";
  return tr("「{0} / {1}」的目录或副本设置已变。请核对后重新选择工作区。", name, project);
}
