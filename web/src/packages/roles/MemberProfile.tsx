import { tr } from "@life-agent/language/locale";
import { ChevronDown, Folder } from "lucide-react";
import { useState, type ReactNode } from "react";
import type { TeamRole } from "./index";

// Keep the portrait when a member is renamed or the list changes order.
// The small pixel faces use the same stepped outlines as the Moki mascot.
const paints = ["#df8966", "#75aaa0", "#899bca", "#ddaa52", "#b28fb7", "#8ba964", "#ce838a"];
function Portrait({ id, reviewer }: { id: string; reviewer: boolean }) {
  let seed = 0;
  for (const c of id) seed = (seed * 31 + c.codePointAt(0)!) >>> 0;
  const paint = paints[seed % paints.length];
  return <svg className="member-portrait" aria-hidden="true" width="48" height="48" viewBox="0 0 24 24">
    <circle cx="12" cy="12" r="12" fill={paint} opacity=".2"/>
    <g shapeRendering="crispEdges" fill="#44372e">
      {(seed >> 3) & 1 ? <path d="M11 4h2v4h-2zM10 3h4v3h-4z"/> : <path d="M6 5h2v2h2v2H7V7H6zM16 5h2v2h-1v2h-3V7h2z"/>}
      <path d="M6 7h12v1h2v3h1v5h-1v2h-2v1H6v-1H4v-2H3v-5h1V8h2z"/>
      <path fill={paint} d="M6 8h12v1h1v8h-2v1H7v-1H5V9h1z"/>
      <path fill="#ffefda" d="M7 10h10v1h1v5h-1v1H7v-1H6v-5h1z"/>
      {reviewer && <path d="M6 11h5v1h2v-1h5v4h-5v-2h-2v2H6z"/>}
      <path fill={reviewer ? "#fff5df" : "#392b24"} d="M8 12h2v2H8zM14 12h2v2h-2z"/>
      <path d={seed % 3 ? "M11 15h2v1h-2z" : "M10 15h4v1h-4z"}/>
      <path fill="#f4a28a" d="M7 15h2v1H7zM15 15h2v1h-2z"/>
    </g>
  </svg>;
}

export function MemberProfile({ id, name, kind, brief, location, status, actions, details, children }: {
  id: string; name: string; kind?: TeamRole["kind"] | ""; brief?: string;
  location: string; status: ReactNode; actions: ReactNode; details: ReactNode; children?: ReactNode;
}) {
  const [expanded, expand] = useState(false);
  return <article className="member-profile">
    <Portrait id={id} reviewer={kind === "reviewer"}/>
    <div className="member-name">
      <h2>{name}</h2>
      {kind && <span>{kind === "reviewer" ? tr("团队只读复核") : tr("团队执行")}</span>}
      {status}
    </div>
    {brief && !expanded && <p className="member-brief">{brief}</p>}
    <div className="member-info">
      <button type="button" aria-expanded={expanded} onClick={() => expand(!expanded)}
        aria-label={tr("查看 {0} 的详情", name) + " · " + location} title={tr("长期说明与会话详情")}>
        <Folder size={14} aria-hidden/><span>{location}</span><ChevronDown size={14} aria-hidden/>
      </button>
      {expanded && <div className="member-details">
        {brief && <p>{brief}</p>}
        {details}
      </div>}
      {children}
    </div>
    <div className="member-actions">{actions}</div>
  </article>;
}
