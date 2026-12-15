import { useId, useLayoutEffect, useRef, useState } from "react";
import { ChevronDown } from "lucide-react";

export function PriceGroupPicker({value, names, groups, onChange, sub2api}: {
  value: string; names?: Record<string, string>; groups: Record<string, string>;
  onChange: (value: string) => void; sub2api: boolean;
}) {
  const id = useId(), root = useRef<HTMLDivElement>(null), input = useRef<HTMLInputElement>(null), panel = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false), [search, setSearch] = useState(""), [active, setActive] = useState(-1);
  const entries = Object.keys(groups).filter(key => `${names?.[key] ?? key} ${key}`.toLocaleLowerCase().includes(search.toLocaleLowerCase()));
  const display = names?.[value] ? `${names[value]} · ID ${value}` : sub2api && value === "default" ? "" : value;
  function show() { if (!open) { setSearch(""); setActive(-1); setOpen(true); } }
  function choose(key: string) { onChange(key); setOpen(false); input.current?.focus({preventScroll: true}); }
  useLayoutEffect(() => {
    if (!open || !panel.current) return;
    const popup = panel.current;
    popup.showPopover();
    const place = () => {
      const box = root.current?.getBoundingClientRect(), dialog = root.current?.closest("dialog")?.getBoundingClientRect();
      if (!box) return;
      const top = Math.max(8, dialog?.top ?? 0), bottom = Math.min(innerHeight - 8, dialog?.bottom ?? innerHeight);
      const width = Math.min(Math.max(box.width, 260), 480, innerWidth - 24);
      popup.style.width = `${width}px`;
      popup.style.left = `${Math.max(12, Math.min(box.left, innerWidth - width - 12))}px`;
      const below = bottom - box.bottom - 4, above = box.top - top - 4, down = below >= Math.min(250, above);
      popup.style.maxHeight = `${Math.max(0, Math.min(260, down ? below : above))}px`;
      popup.style.top = `${down ? box.bottom + 4 : box.top - popup.getBoundingClientRect().height - 4}px`;
      if (box.bottom < top || box.top > bottom) setOpen(false);
    };
    const outside = (event: PointerEvent) => { if (!root.current?.contains(event.target as Node)) setOpen(false); };
    place();
    const observer = new ResizeObserver(place); observer.observe(popup);
    document.addEventListener("pointerdown", outside);
    window.addEventListener("resize", place); window.addEventListener("scroll", place, true);
    return () => { observer.disconnect(); document.removeEventListener("pointerdown", outside); window.removeEventListener("resize", place); window.removeEventListener("scroll", place, true); popup.hidePopover(); };
  }, [open]);
  useLayoutEffect(() => {
    if (open && active >= 0) document.getElementById(`${id}-${active}`)?.scrollIntoView({block: "nearest"});
  }, [active, open, id]);
  return <div className="price-group-picker" ref={root} onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setOpen(false); }}>
    <input ref={input} role="combobox" aria-label="价格分组" aria-expanded={open} aria-autocomplete="list" aria-controls={open ? id : undefined}
      aria-activedescendant={open && active >= 0 && active < entries.length ? `${id}-${active}` : undefined}
      autoComplete="off" placeholder={open ? "搜索分组名称或 ID" : sub2api ? (Object.keys(groups).length ? "选择调用 Key 所属分组" : "先读取分组，再选择 Key 所属分组") : "选择或填写分组"}
      value={open ? search : display} title={display}
      onClick={show} onChange={event => { setOpen(true); setSearch(event.target.value); setActive(-1); onChange(event.target.value); }}
      onKeyDown={event => {
        if (event.key === "Escape" && open) { event.preventDefault(); event.stopPropagation(); setOpen(false); }
        else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
          event.preventDefault(); show(); setActive(index => Math.max(0, Math.min(entries.length - 1, index + (event.key === "ArrowDown" ? 1 : -1))));
        } else if (event.key === "Enter" && open) {
          event.preventDefault(); const key = entries[active >= 0 ? active : 0]; if (key) choose(key); else setOpen(false);
        } else if (event.key === "Tab") setOpen(false);
      }} />
    <button type="button" className="price-group-arrow" aria-label="展开价格分组" tabIndex={-1} onClick={() => {input.current?.focus({preventScroll: true}); if (open) setOpen(false); else show();}}><ChevronDown size={14}/></button>
    {open && <div ref={panel} className="price-group-panel" popover="manual" id={id} role="listbox" aria-label="价格分组候选">
      {entries.map((key, index) => <div key={key} id={`${id}-${index}`} role="option" aria-selected={value === key} className={active === index ? "is-active" : undefined}
        title={`${names?.[key] ?? key} · ID ${key} · 倍率 ${groups[key]}`} onPointerDown={event => event.preventDefault()} onMouseEnter={() => setActive(index)}
        onClick={event => {event.preventDefault(); choose(key);}}>
        <span className="price-group-name">{names?.[key] ?? key}</span><span className="price-group-meta">{names?.[key] ? `ID ${key} · ` : ""}×{groups[key]}</span>
      </div>)}
      {!entries.length && <p>{Object.keys(groups).length ? "没有匹配分组，可直接填写 ID。" : "点击“测试获取与解析”读取分组。"}</p>}
    </div>}
  </div>;
}
