import { tr } from "@life-agent/language/locale";
import { createContext, useContext } from "react";
import type { ComputerIdentity } from "./choices";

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
    const name = snapshot && (snapshot.display_name || snapshot.this_computer || snapshot.workspace_host)
      ? label({ ...snapshot, name: id }) : known?.name ?? id;
    const ambiguous = (counts.get(name) ?? 0) > (known ? 1 : 0);
    const display = snapshot?.display_name?.trim() || known?.display;
    return (ambiguous || showID && display && display !== id) && name !== id ? name + " · " + id : name;
  };
}

export const ComputerNames = createContext(computerNames([]));
export const useComputerName = () => useContext(ComputerNames);
