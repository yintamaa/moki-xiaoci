import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowRight, Laptop, Monitor, RefreshCw } from "lucide-react";
import { LanguageButton, tr, useLanguage } from "@life-agent/language";
import { localComputer, localDesk, type DesktopWorkspace } from "./desktop";
import "./switch.css";

type Read = (signal: AbortSignal) => Promise<DesktopWorkspace | undefined>;

// Once open, keep editors mounted across a network interruption. Revocation
// and a change of workspace identity must close the old view immediately.
export function DesktopAccess({ read, scope, start, children }: {
  read: Read; scope?: string; start?: (url: string) => void; children: (value?: DesktopWorkspace) => ReactNode;
}) {
  const [status, setStatus] = useState<DesktopWorkspace>();
  const [checked, setChecked] = useState(false);
  const [checking, setChecking] = useState(false);
  const [admitted, setAdmitted] = useState(false);
  const openedLocal = useRef(false);
  const active = useRef<AbortController>();
  const check = useCallback(async (manual = false) => {
    if (active.current && !manual) return;
    active.current?.abort();
    const controller = active.current = new AbortController();
    if (manual) setChecking(true);
    // The computer can spend up to eight seconds checking all routes.
    const timer = setTimeout(() => controller.abort(), 9000);
    try {
      const next = await read(controller.signal);
      if (active.current !== controller) return;
      if (!scope && start && !openedLocal.current) {
        // The default route can serve the shell with a temporary 503 while
        // the local process restarts. Never mount a different workspace's
        // business views or carry a local session fragment through recovery.
        if (next?.href && !next.tasksOnly) return start(next.href + "#/today");
        openedLocal.current = true;
        setAdmitted(true);
      }
      setStatus(current => JSON.stringify(current) === JSON.stringify(next) ? current : next);
      if (scope && (next?.scope !== scope || next.state !== "offline")) {
        setAdmitted(next?.scope === scope && next.state === "ready");
      }
    } catch {
      // Preserve the editor, but never present a timed-out target as online.
      if (scope && active.current === controller) {
        setStatus(current => current?.scope === scope && current.state === "ready"
          ? { ...current, state: "offline" } : current);
      }
    } finally {
      clearTimeout(timer);
      if (active.current === controller) {
        active.current = undefined;
        setChecked(true);
        setChecking(false);
      }
    }
  }, [scope, read, start]);
  useEffect(() => {
    const visible = () => { if (!document.hidden) void check(); };
    void check();
    window.addEventListener("online", visible);
    window.addEventListener("pageshow", visible);
    window.addEventListener("focus", visible);
    window.addEventListener("lifeagent:desktop-check", visible);
    document.addEventListener("visibilitychange", visible);
    return () => {
      active.current?.abort();
      active.current = undefined;
      window.removeEventListener("online", visible);
      window.removeEventListener("pageshow", visible);
      window.removeEventListener("focus", visible);
      window.removeEventListener("lifeagent:desktop-check", visible);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [check]);
  useEffect(() => {
    // Old local workspaces without the selector need no polling.
    if (!scope && !status && (!start || admitted)) return;
    const interval = setInterval(() => {
      if (!document.hidden) void check();
    }, !admitted && (scope || start) ? 5000 : scope ? 15000 : 30000);
    return () => clearInterval(interval);
  }, [admitted, check, scope, start, !!status]);

  if ((!scope && !start) || admitted) return children(status);
  return <DesktopRecovery status={status} scope={scope} loading={!checked} checking={checking} retry={() => check(true)}/>;
}

export function DesktopRecovery({ status, scope, loading, checking, retry }: {
  status?: DesktopWorkspace; scope?: string; loading?: boolean; checking?: boolean; retry?: () => void;
}) {
  useLanguage();
  const changed = !!status && status.scope !== scope;
  const title = loading ? tr("正在连接工作台…")
    : changed ? tr("这台电脑已更换工作台")
    : !status ? tr("暂时无法打开这个工作台")
    : status.state === "needs_access" ? tr("还需允许这台电脑访问工作台")
    : status.state === "revoked" ? tr("「{0}」已取消与这台电脑的配对", status.name)
    : status.state === "unsupported" && status.restartLocal ? tr("需要重启本机的小刺")
    : status.state === "unsupported" ? tr("需要更新「{0}」上的小刺", status.name)
    : tr("暂时连不上「{0}」", status.name);
  const detail = loading ? ""
    : changed ? tr("原会话和草稿仍属于原工作台。请打开当前工作台，或检查本机连接。")
    : !status ? tr("请检查这台电脑上的小刺是否正在运行，或返回本机工作台。")
    : status.state === "needs_access"
    ? tr("在「{0}」打开「设备配对 → 已配对设备」，找到「{1}」，点「允许访问工作台」。", status.name, status.computerName || status.localName)
    : status.state === "revoked" ? tr("请打开「本机连接设置」，切回本机，移除原连接，再重新配对。")
    : status.state === "unsupported" && status.restartLocal
    ? tr("本机还在运行旧版服务。请等任务、待发和审批结束，完全退出并重新打开小刺。")
    : status.state === "unsupported" ? tr("请在保存会话的电脑上更新并重启小刺，再回来重试。")
    : tr("请确认保存会话的电脑已开机，小刺正在运行。连接恢复后会自动打开。");
  return <main className="ws-access">
    <section aria-labelledby="ws-access-title" aria-busy={!!loading || !!checking}>
      <header><Monitor size={22} aria-hidden/><LanguageButton/></header>
      <h1 id="ws-access-title" role="status">{title}</h1>
      {detail && <p>{detail}</p>}
      {!loading && status?.href && !changed && status.state !== "revoked" &&
        <p>{tr("本机仍为「{0}」接任务。要恢复本机执行，请在「本机连接设置」点「切回本机」。", status.name)}</p>}
      {!loading && <footer>
        {changed && status.href ? <a className="btn btn-primary" href={status.href}>{tr("打开「{0}」", status.name)}<ArrowRight size={16}/></a>
          : retry && !changed && <button type="button" className="btn btn-primary" onClick={retry} disabled={checking}>
            <RefreshCw size={16}/>{checking ? tr("检测中…") : tr("重试")}</button>}
        <a className="btn btn-quiet" href={localComputer}>{tr("本机连接设置")}</a>
        <a className="btn btn-quiet" href={localDesk}><Laptop size={16}/>{status?.href ? tr("查看本机历史") : tr("打开本机工作台")}</a>
      </footer>}
    </section>
  </main>;
}
