import { desktopWorkspace, workspaceRoute } from "../packages/workspaces/desktop";

export const desk = workspaceRoute(typeof location === "undefined" ? "" : location.pathname ?? "");

export async function readDesktop(signal: AbortSignal) {
  const res = await fetch("/api/desktop-workspace", { signal, cache: "no-store", redirect: "error" });
  if (res.status === 403 || res.status === 404) return;
  if (!res.ok) throw Error("Workspace unreachable");
  // A legacy SPA may answer unknown routes with index.html.
  if (res.headers.get("content-type")?.includes("text/html")) return;
  const status = desktopWorkspace(await res.json());
  if (!status) throw Error("Workspace not recognized");
  return status;
}
