import { useEffect, useId, useRef, useState } from "react";
import { ChevronDown } from "lucide-react";
import type { Protocol } from "./contracts";

export function ProtocolSelect({ value, options, onChange }: {
  value: Protocol[];
  options: Record<Protocol, string>;
  onChange: (value: Protocol[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const id = useId();
  const selected = (Object.keys(options) as Protocol[]).filter(p => value.includes(p));
  useEffect(() => {
    if (!open) return;
    function outside(event: PointerEvent) {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [open]);
  return (
    <div className="model-protocol-select" ref={root}
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setOpen(false);
      }}
      onKeyDown={event => {
        if (open && event.key === "Escape") {
          event.preventDefault();
          event.stopPropagation();
          setOpen(false);
          trigger.current?.focus();
        }
      }}>
      <span className="protocol-label" id={id + "-label"}>上游支持协议（可多选）</span>
      <button type="button" className="model-protocol-trigger" ref={trigger}
        aria-labelledby={id + "-label"} aria-expanded={open} aria-controls={id + "-options"}
        onClick={() => setOpen(!open)}>
        <span className="model-protocol-values">
          {selected.length ? selected.slice(0, 2).map(p => <span className="model-protocol-chip" key={p}>{options[p]}</span>) : <span className="model-protocol-placeholder">请选择协议</span>}
          {selected.length > 2 && <span className="model-protocol-count" title={selected.slice(2).map(p => options[p]).join("、")} aria-label={`另有 ${selected.length - 2} 项`}>+{selected.length - 2}</span>}
        </span>
        <ChevronDown size={14} aria-hidden="true" />
      </button>
      {open && <div className="model-protocol-options" id={id + "-options"} role="group" aria-labelledby={id + "-label"}>
        {(Object.keys(options) as Protocol[]).map(p => <label key={p}>
          <input type="checkbox" checked={value.includes(p)} onChange={event => onChange(event.target.checked ? [...value, p] : value.filter(item => item !== p))} />
          {options[p]}
        </label>)}
      </div>}
    </div>
  );
}
