import { tr } from "@life-agent/language/locale";
import { BookOpen, Bookmark, ChevronDown, Flag, Lightbulb, Wrench } from "lucide-react";
import { useId, useRef, useState, type ReactNode } from "react";

const marks = new Map([
  ["偏好", Bookmark], ["目标", Flag], ["经验", Lightbulb], ["技能", Wrench],
]);

// Keep the excerpt inert. Clipped Markdown links must not take keyboard focus.
function excerpt(body: string) {
  const words = body.trim().replace(/^#{1,6}\s+/gm, "").replace(/\s+/g, " ");
  const start = Array.from(words).slice(0, 160).join("");
  return start.length < words.length ? start.trimEnd() + "…" : start;
}

export function MemoryNote({ title, kind, label, scope, date, body, full, render, actions, children }: {
  title: string; kind: string; label: string; scope: string; date?: string;
  body: string; full?: boolean; render: (text: string) => ReactNode;
  actions: ReactNode; children?: ReactNode;
}) {
  const heading = useId();
  const article = useRef<HTMLElement>(null);
  const [expanded, expand] = useState(false);
  const Mark = marks.get(kind) ?? BookOpen;
  const longer = !full && body !== title && (body.length > 180 || body.split("\n", 6).length > 5);
  const folded = longer && !expanded;
  function toggle() {
    // A tall note can cover the entire viewport when the reader reaches its end.
    if (expanded) article.current?.scrollIntoView({ block: "start" });
    expand(!expanded);
  }
  return <article ref={article} className="memory-note" aria-labelledby={heading}>
    <header>
      <Mark size={18} aria-hidden/>
      <h2 id={heading}>{title}</h2>
      <div className="memory-actions">{actions}</div>
    </header>
    <div className="memory-meta">
      <span>{label}</span><span>{scope}</span>{date && <span>{date}</span>}
    </div>
    {body !== title && <div className="memory-prose">
      {folded ? <p>{excerpt(body)}</p> : render(body)}
      {longer && <button type="button" aria-expanded={expanded} onClick={toggle}>
        {expanded ? tr("收起") : tr("展开全文")}<ChevronDown size={14} aria-hidden/>
      </button>}
    </div>}
    {children}
  </article>;
}
