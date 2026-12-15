import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ChevronDown } from "lucide-react";
import type { Channel, Draft } from "./contracts";
import { useModelDiscovery } from "./model-discovery-cache";
import "./model-target-picker.css";

const rowHeight = 28, windowSize = 30;
export function ModelTargetPicker({channel, draft, credential, value, label, onChange, disabled = false, browseAllOnOpen = false}: {
  channel?: Channel; draft: Draft; credential: string; value: string; label: string; onChange: (value: string) => void;
  disabled?: boolean; browseAllOnOpen?: boolean;
}) {
  const id = useId(), root = useRef<HTMLDivElement>(null), input = useRef<HTMLInputElement>(null), panel = useRef<HTMLDivElement>(null), list = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false), [active, setActive] = useState(-1), [scroll, setScroll] = useState(0);
  const [browseAll, setBrowseAll] = useState(false);
  const discovery = useModelDiscovery(channel, draft, credential, open && !disabled);
  const items = useMemo(() => {
    const q = browseAll ? "" : value.toLocaleLowerCase();
    const rank = (name: string) => name === q ? 0 : name.startsWith(q) ? 1 : 2;
    return (discovery.result?.items || []).filter(m => m.name.toLocaleLowerCase().includes(q)).sort((a,b) => rank(a.name.toLocaleLowerCase()) - rank(b.name.toLocaleLowerCase()));
  }, [discovery.result, value, browseAll]);
  useEffect(() => { setActive(-1); setScroll(0); if (list.current) list.current.scrollTop = 0; }, [value, discovery.result, browseAll]);
  useEffect(() => { if (disabled) setOpen(false); }, [disabled]);
  useEffect(() => {
    if (!open) return;
    window.dispatchEvent(new CustomEvent("prismgate:picker-open", {detail: id}));
    const other = (e: Event) => { if ((e as CustomEvent).detail !== id) setOpen(false); };
    const outside = (e: PointerEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false); };
    window.addEventListener("prismgate:picker-open", other);
    document.addEventListener("pointerdown", outside);
    return () => { window.removeEventListener("prismgate:picker-open", other); document.removeEventListener("pointerdown", outside); };
  }, [open, id]);
  useLayoutEffect(() => {
    if (!open || !panel.current) return;
    const p = panel.current;
    p.showPopover();
    const place = () => {
      const box = root.current?.getBoundingClientRect(), dialog = root.current?.closest("dialog")?.getBoundingClientRect();
      if (!box) return;
      const top = Math.max(8, dialog?.top ?? 0), bottom = Math.min(innerHeight - 8, dialog?.bottom ?? innerHeight);
      const width = Math.min(Math.max(box.width, 260), innerWidth - 24);
      p.style.width = width + "px";
      p.style.left = Math.max(12, Math.min(box.left, innerWidth - width - 12)) + "px";
      const below = bottom - box.bottom - 4, above = box.top - top - 4;
      const down = below >= Math.min(300, above);
      p.style.maxHeight = Math.max(0, Math.min(320, down ? below : above)) + "px";
      p.style.top = (down ? box.bottom + 4 : box.top - p.getBoundingClientRect().height - 4) + "px";
      if (box.bottom < top || box.top > bottom) setOpen(false);
    };
    place();
    const observer = new ResizeObserver(place); observer.observe(p);
    window.addEventListener("resize", place); window.addEventListener("scroll", place, true);
    return () => { observer.disconnect(); window.removeEventListener("resize", place); window.removeEventListener("scroll", place, true); p.hidePopover(); };
  }, [open]);
  const start = Math.max(0, Math.floor(scroll / rowHeight) - 10), end = Math.min(items.length, start + windowSize);
  function choose(name: string) { if (disabled) return; onChange(name); setOpen(false); input.current?.focus({preventScroll: true}); }
  function expand() { setBrowseAll(browseAllOnOpen); setOpen(true); }
  function move(delta: number) {
    const next = Math.max(0, Math.min(items.length - 1, active + delta));
    setActive(next);
    if (list.current) {
      const y = next * rowHeight, box = list.current;
      if (y < box.scrollTop) box.scrollTop = y;
      else if (y + rowHeight > box.scrollTop + box.clientHeight) box.scrollTop = y + rowHeight - box.clientHeight;
    }
  }
  return <div className="model-target-picker" ref={root}>
    <input ref={input} role="combobox" aria-label={label} aria-expanded={open} aria-autocomplete="list" aria-controls={open ? id : undefined}
      aria-activedescendant={open && active >= start && active < end ? `${id}-${active}` : undefined}
      placeholder="搜索或填写下游模型名称" value={value} disabled={disabled}
      onClick={expand} onChange={e => {setBrowseAll(false); onChange(e.target.value); setOpen(true);}}
      onKeyDown={e => {
        if (e.key === "Escape" && open) {e.preventDefault(); e.stopPropagation(); setOpen(false);}
        else if (e.key === "ArrowDown" || e.key === "ArrowUp") {e.preventDefault(); if (!open) expand(); else if (items.length) move(e.key === "ArrowDown" ? 1 : -1);}
        else if (e.key === "Enter" && open) {e.preventDefault(); if (active >= 0 && items[active]) choose(items[active].name); else setOpen(false);}
        else if (e.key === "Tab") setOpen(false);
      }}/>
    <button type="button" className="model-target-arrow" aria-label={`展开${label}候选模型`} disabled={disabled} tabIndex={-1} onClick={() => {input.current?.focus(); if (open) setOpen(false); else expand();}}><ChevronDown size={13}/></button>
    {open && <div className="model-target-panel" popover="manual" ref={panel}>
      <div className="model-target-list" id={id} role="listbox" aria-label={`${label}候选模型`} ref={list} onScroll={e => setScroll(e.currentTarget.scrollTop)}>
        <div style={{height: items.length * rowHeight, position: "relative"}}>
          {items.slice(start, end).map((m, i) => <div role="option" id={`${id}-${start+i}`} key={m.name} aria-selected={active === start+i}
            className="model-target-option" title={m.name} style={{top: (start+i)*rowHeight}}
            onPointerDown={e => e.preventDefault()} onMouseEnter={() => setActive(start+i)} onClick={e => {e.preventDefault(); choose(m.name);}}>{m.name}</div>)}
        </div>
      </div>
      {!items.length && <p className="model-target-empty">{discovery.busy ? "正在获取模型，可继续手动输入…" : discovery.result ? "没有匹配模型，可手动输入" : "暂无模型清单，可手动输入"}</p>}
      {value.trim() && <button type="button" className="model-target-manual" title={value} onClick={() => choose(value)}>使用手动输入：{value}</button>}
      <div className="model-target-status"><span>{discovery.busy ? "正在刷新…" : discovery.result ? `共${discovery.result.items.length}个 · 匹配${items.length}个` : "下游模型发现"}</span>
        <button type="button" disabled={discovery.busy || !channel} onClick={() => void discovery.refresh()}>刷新</button></div>
      {discovery.result?.truncated && <p className="model-target-note">模型清单可能不完整，仍可手动填写。</p>}
      {discovery.error && <p className="model-target-note" role="status">获取失败{discovery.result ? "，已保留旧清单" : ""}，可手动填写或刷新重试。</p>}
    </div>}
  </div>;
}
