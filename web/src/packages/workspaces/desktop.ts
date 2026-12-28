// One local browser origin can host several workspaces. Bind a document to
// exactly one identity at load time. A change on another tab must never move
// the open tab's reads, drafts or writes to another computer.
const identity = /^[0-9a-f]{32}$/;
// The local desktop API allows eight seconds for route selection. A shared
// read must not mark the host offline while it is still opening that route.
export const desktopCheckTimeout = 9000;
export const localDesk = "/?local=1";
export const localComputer = localDesk + "#/settings?section=pairing&node=1";

export function checkDefaultWorkspace(pathname: string, search: string) {
  const params = new URLSearchParams(search);
  return pathname === "/" && params.get("local") !== "1" && !params.has("access_token");
}

export function workspaceRoute(pathname: string) {
  const scope = /^\/desk\/([0-9a-f]{32})\/$/.exec(pathname)?.[1];
  const invalid = !scope && (pathname === "/desk" || pathname.startsWith("/desk/"));
  const prefix = scope ? "/desk/" + scope : "";
  return {
    scope, invalid,
    healthTimeout: scope ? desktopCheckTimeout : 6000,
    storageKey: (key: string) => prefix ? prefix + "/" + key : key,
    api(path: string) {
      if (invalid) throw Error("Unknown workspace");
      if (!prefix || !path.startsWith("/api/")) return path;
      // Block path normalization across the workspace boundary. Neither the
      // query (which can contain absolute project paths) nor the body changes.
      const route = path.split("?", 1)[0];
      if (/[\\#]/.test(route) || /(?:^|\/)(?:\.|%2e){1,2}(?:\/|$)/i.test(route)) {
        throw Error("Invalid workspace path");
      }
      // Pairing and the selector are always served by the local process.
      if (/^\/api\/(?:desktop-workspace|this-node|pairing)$/.test(route)) return path;
      return prefix + path;
    },
  };
}

const states = ["local", "ready", "needs_access", "offline", "unsupported", "revoked"] as const;
export type DesktopWorkspace = {
  state: typeof states[number]; name: string; localName: string;
  scope?: string; href?: string; tasksOnly?: boolean; restartLocal?: boolean; computerName?: string; hostsDesktops?: boolean;
};

// Build links only from a validated identity, never from an arbitrary URL
// supplied by a paired computer. Older services need no special navigation.
export function desktopWorkspace(value: unknown): DesktopWorkspace | undefined {
  if (!value || typeof value !== "object") return;
  const row = value as Partial<DesktopWorkspace>;
  if (!row.state || !states.includes(row.state) || typeof row.localName !== "string") return;
  const local = { state: row.state, name: "", localName: row.localName };
  if (row.state === "local") return { ...local, hostsDesktops:row.hostsDesktops === true };
  if (typeof row.scope !== "string" || !identity.test(row.scope) || typeof row.name !== "string") return;
  const href = "/desk/" + row.scope + "/";
  if (row.href && row.href !== href) return;
  return { ...local, name: row.name, scope: row.scope, href, tasksOnly: row.tasksOnly === true,
    restartLocal: row.restartLocal === true, computerName: typeof row.computerName === "string" ? row.computerName : undefined };
}
