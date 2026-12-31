import { tr } from "@life-agent/language/locale";
import { createContext, useContext, useEffect, useRef, useState } from "react";
import "./memory.css";

// A label can be suggested from a workspace, but never binds a note to a
// particular computer. The host supplies only currently available names.
export const ProjectTags = createContext<readonly string[]>([]);

export function ProjectField({value, change, disabled, readOnly, placeholder}: {
  value: string; change: (project:string)=>void; disabled?: boolean; readOnly?: boolean; placeholder:string;
}) {
  const tags = useContext(ProjectTags);
  const [manual, setManual] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(()=>{ if (manual) input.current?.focus(); }, [manual]);
  const dropdown = !!tags.length && !manual && !readOnly;
  return <div className="memory-project-field">
    <label>{tr("限定项目")}
      {dropdown ? <select value={value} disabled={disabled} onChange={e=>{
        if (e.target.value === "#") setManual(true);
        else change(e.target.value);
      }}>
        <option value="">{tr("不限定项目")}</option>
        {value && !tags.includes(value) && <option value={value}>#{value}</option>}
        {tags.map(tag=><option key={tag} value={tag}>#{tag}</option>)}
        <option value="#">{tr("手动输入项目名…")}</option>
      </select> : <input ref={input} value={value} disabled={disabled} readOnly={readOnly} maxLength={60}
        onFocus={()=>{if (!readOnly) setManual(true);}} placeholder={placeholder} onChange={e=>change(e.target.value)}/>}
    </label>
    {manual && !!tags.length && !readOnly &&
      <button type="button" disabled={disabled} onClick={()=>setManual(false)}>{tr("从列表选择")}</button>}
  </div>;
}
