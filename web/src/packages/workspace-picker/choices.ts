export type Project = { name: string; path: string; worktree: boolean };
export type ProjectAccess = "ready" | "update" | "disabled" | "restricted" | "pair";
export type Folder = { name: string; path: string; container?: boolean; browse_only?: boolean; home?: boolean };
export type FolderPage = Folder & { parent: string; folders: Folder[]; next?: string; disk?: boolean };
export type ProjectChange = { action: "create" | "bind"; disk?: boolean; name: string; path: string; worktree: boolean };
export type Access = "path" | "picker" | "restart";
export type ComputerIdentity = {
  name: string; display_name?: string; this_computer?: boolean; workspace_host?: boolean; paired?: boolean;
};
export type Computer = ComputerIdentity & {
  online: boolean; syncing_tasks?: boolean; workspace_access?: Access; project_access?: ProjectAccess; project_disks?: boolean;
  workspace_restart?: boolean; pending_workspaces?: readonly Project[];
  info?: { workspaces?: readonly Project[] | null };
};

export function thisComputer(nodes: readonly Computer[]) {
  const local = nodes.filter(n => n.this_computer && n.online);
  return local.length === 1 ? local[0] : undefined;
}

export function workspaceKey(node: string, workspace: string) {
  return node + "\0" + workspace;
}

// Only advertised grants are runnable. An older executor may have some new
// registrations waiting for a restart. These can only hold a local draft.
export function workspaceChoices<T extends Computer>(nodes: readonly T[]) {
  return nodes.flatMap(node => {
    if (!node.online) return [];
    const active = node.info?.workspaces ?? [];
    const saved = node.workspace_restart ? node.pending_workspaces ?? [] : [];
    const choice = (ws: Project, pending: boolean) => ({ node, ws, pending, key: workspaceKey(node.name, ws.name) });
    return [...active.map(ws => choice(ws, false)), ...saved.filter(p => !active.some(w => w.name === p.name)).map(ws => choice(ws, true))];
  });
}

export type WorkspaceChoice = ReturnType<typeof workspaceChoices>[number];

export function matchesSelection(choice: WorkspaceChoice | undefined, path: string, worktree: string) {
  return !!choice && (!path || path === choice.ws.path) &&
    (!worktree || worktree === String(!!choice.ws.worktree));
}

// Handoffs with an existing source (e.g. a message) still require a unique
// target. The last project from an unrelated conversation must not steer them.
export function onlyWorkspace<T extends Computer>(nodes: readonly T[]) {
  const choices = workspaceChoices(nodes);
  return choices.length === 1 && !choices[0].pending && nodes.length === 1 ? choices[0] : undefined;
}

// Compare with a live grant, never use stored data as a destination.
export function workspaceIdentity(node: string, ws: Project) {
  return JSON.stringify([node, ws.name, ws.path, !!ws.worktree]);
}

// A saved project may explain why a draft is waiting. Only a current
// workspaceChoices entry can be used for selection or dispatch.
export function rememberedWorkspaceKey(last: string) {
  try {
    const parts: unknown = JSON.parse(last);
    if (Array.isArray(parts) && parts.length === 4 && typeof parts[3] === "boolean" &&
      parts.slice(0, 3).every(value => typeof value === "string" && value && !value.includes("\0"))) {
      return workspaceKey(parts[0], parts[1]);
    }
  } catch { /* Older or incomplete preferences have no reliable label. */ }
  return "";
}

export function defaultWorkspace<T extends WorkspaceChoice>(
  choices: readonly T[], last: string | null, usable: (choice: T) => boolean,
): T | undefined {
  const active = choices.filter(choice => !choice.pending);
  // A laptop can load its shared page before its own executor reconnects.
  // Only a first visit may suggest an unrelated project.
  if (last) return active.find(({node, ws}) => workspaceIdentity(node.name, ws) === last);
  return active.find(usable) ?? active[0];
}

export function workspacePreference(key: string, storage: () => Pick<Storage, "getItem" | "setItem">) {
  let temporary: string | undefined;
  return {
    read() {
      try { return temporary ?? storage().getItem(key); }
      catch { return null; }
    },
    save(node: string, ws: Project) {
      const value = workspaceIdentity(node, ws);
      try { storage().setItem(key, value); temporary = undefined; }
      catch { temporary = value; }
    },
  };
}

// Keep the drive or volume syntax intact on shorter paths. The full path
// stays searchable and is available in the folder details.
export function compactPath(path: string) {
  if (path.length <= 40) return path;
  const separator = path.includes("\\") ? "\\" : "/";
  const parts = path.split(separator);
  const last = parts.pop()!;
  const parent = parts.pop();
  return "…" + separator + (parent && parent.length + last.length < 38 ? parent + separator : "") + last;
}

export function projectName(project: Project, current: readonly Project[]) {
  const existing = current.find(ws => ws.path === project.path && ws.worktree === project.worktree);
  if (existing) return existing.name;
  const names = new Set(current.map(ws => ws.name));
  let name = project.name;
  for (let i = 2; names.has(name); i++) name = project.name + "-" + i;
  return name;
}

// Resolve the shortcut against the selected computer, never the browser OS.
export function diskPath(address: string, home: string) {
  let path = address.trim();
  if (home && (path === "~" || /^~[\\/]/.test(path))) path = home + path.slice(1);
  if (/^[A-Za-z]:[\\/]/.test(path)) path = path.replace(/\//g, "\\");
  return /^(?:[A-Za-z]:)?[\\/]$/.test(path) ? path : path.replace(/[\\/]+$/, "");
}
