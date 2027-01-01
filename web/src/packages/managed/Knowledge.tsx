import { tr } from "@life-agent/language/locale";
import { stamp } from "./Board";
import type { Reference } from "./model";

// Render even an external document as plain text. Show the same excerpt
// and version again in the job, without fetching a moving source.
export function Knowledge({items, selected, change, workspace}: {
  items: Reference[]; selected?: string[]; change?: (ids: string[]) => void; workspace: string;
}) {
  if (!items.length) return <small>{tr("本条不附带项目知识。")}</small>;
  return <section className="mg-knowledge">
    <h4>{change ? tr("附带项目知识 · 已选 {0}/{1}",selected?.length ?? 0,items.length) : tr("本次附带的知识 · {0} 条", items.length)}</h4>
    {change && items.some(r => r.origin !== "workspace") && <small>{tr("请核对 #{0} 是否属于当前项目。同名标签可能来自其他电脑。",workspace)}</small>}
    {items.map(r => {
      const origin = r.origin === "workspace" ? tr("当前工作区") : r.origin === "linked" ? tr("外部资料") : tr("手动保存");
      return <div className="mg-ref" key={r.id}>
        {change && selected && <label><input type="checkbox" aria-label={tr("附带「{0}」", r.title)} checked={selected.includes(r.id)}
          onChange={e=>change(e.target.checked ? [...selected,r.id] : selected.filter(id=>id!==r.id))}/></label>}
        <details>
          <summary>{r.title}<small>{origin} · {stamp(r.updated)}{r.development_only && tr(" · 仅供执行和测试参考")}</small></summary>
          <p className="mg-prose">{r.text}</p>
          {r.source && <small>{tr("出处")} · {r.origin==="workspace" ? tr(r.source) : r.source}</small>}
        </details>
      </div>;
    })}
  </section>;
}
