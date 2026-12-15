import { useEffect, useRef, useState, type FormEvent } from "react";
import { get } from "./api";
import type { AuditPage } from "./contracts";
import { auditAction, auditActions, auditObject } from "./audit-presentation";
import "./audit.css";

const emptyFilters = { action: "", from: "", to: "" };
type Filters = typeof emptyFilters;
function stamp(value: string) { return value ? new Date(value).toLocaleString("zh-CN") : "未知"; }

export function AuditPanel({ credential }: { credential: string }) {
  const [filters, setFilters] = useState<Filters>(emptyFilters);
  const [applied, setApplied] = useState<Filters>(emptyFilters);
  const [page, setPage] = useState<AuditPage | null>(null);
  const [cursors, setCursors] = useState([""]);
  const [position, setPosition] = useState(0);
  const [busy, setBusy] = useState(false), [error, setError] = useState("");
  const sequence = useRef(0);
  useEffect(() => () => { sequence.current++; }, [credential]);

  async function load(at: number, query = applied, reset = false) {
    const seq = ++sequence.current;
    setBusy(true); setError("");
    const params = new URLSearchParams({ limit: "20" });
    for (const [key, value] of Object.entries(query)) if (value) params.set(key, value);
    if (at > 0) params.set("cursor", cursors[at]);
    try {
      const result = await get<AuditPage>(`audits?${params}`, credential);
      if (seq !== sequence.current) return false;
      setPage(result); setPosition(at); setApplied(query);
      setCursors(old => [...(reset ? [""] : old).slice(0, at + 1), ...(result.next_cursor ? [result.next_cursor] : [])]);
      return true;
    } catch (e) {
      if (seq === sequence.current) setError(e instanceof Error ? e.message : "读取操作记录失败");
      return false;
    } finally { if (seq === sequence.current) setBusy(false); }
  }
  function search(event?: FormEvent) {
    event?.preventDefault();
    const query = { ...filters };
    for (const key of ["from", "to"] as const) {
      if (!query[key]) continue;
      const date = new Date(query[key]);
      if (!Number.isFinite(date.getTime())) { setError("请选择有效的时间。"); return; }
      query[key] = date.toISOString();
    }
    if (query.from && query.to && query.from > query.to) { setError("开始时间不能晚于结束时间。"); return; }
    void load(0, query, true);
  }
  async function reset() { if (await load(0, emptyFilters, true)) setFilters(emptyFilters); }

  return <section className="card audit-card" aria-label="操作审计" aria-busy={busy}>
    <div className="audit-toolbar"><div><h2>操作审计</h2><p className="hint">每页20条 · 保留30天 · 按需读取</p></div>
      <div className="audit-actions"><button className="button" aria-label="读取最近20条操作" disabled={busy} onClick={() => search()}>{busy ? "读取中…" : page ? "刷新记录" : "读取记录"}</button></div>
    </div>
    <form className="audit-filters" onSubmit={search}>
      <label>操作<select aria-label="审计操作" disabled={busy} value={filters.action} onChange={e => setFilters({ ...filters, action: e.target.value })}>
        <option value="">全部操作</option>{Object.entries(auditActions).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select></label>
      <div className="audit-time-range"><span>时间</span>
        <input aria-label="审计开始时间" title="开始时间（本地时间）" type="datetime-local" step="1" disabled={busy} value={filters.from} onChange={e => setFilters({ ...filters, from: e.target.value })} />
        <span>至</span>
        <input aria-label="审计结束时间" title="结束时间（本地时间）" type="datetime-local" step="1" disabled={busy} value={filters.to} onChange={e => setFilters({ ...filters, to: e.target.value })} />
      </div>
      <div className="audit-actions"><button className="button primary" type="submit" disabled={busy}>筛选</button><button className="button" type="button" disabled={busy} onClick={() => void reset()}>重置</button></div>
    </form>
    {error && <p role="alert" className="error">{error}</p>}
    {page && <>
      <div className="table-scroll"><table className="audit-table"><thead><tr><th>时间</th><th>操作</th><th>对象</th><th>版本</th></tr></thead><tbody>{page.items.map(a => <tr key={a.id} data-audit-id={a.id}>
        <td><time>{stamp(a.created_at)}</time></td><td><span className="audit-action">{auditAction(a.action)}</span></td>
        <td><div className="audit-object"><span title={auditObject(a)}>{auditObject(a)}</span>{a.details.client_ip && <span className="audit-client-ip" title="服务端连接来源IP；经过代理时可能是代理地址。">来源 {a.details.client_ip}</span>}<details className="audit-identifiers"><summary>标识</summary><dl>
          {Object.entries({ ...(a.details.client_ip ? { "连接来源 IP": a.details.client_ip } : {}), "审计 ID": a.id, "对象 ID": a.entity_id, "操作代码": a.action, "配置版本": a.version_id ? `v${a.version_id}` : "未记录", "草稿修订": a.draft_revision || "未记录", "Key 状态版本": a.state_revision || "未记录" }).map(([label, text]) => <div key={label}><dt>{label}</dt><dd>{text}</dd></div>)}
        </dl></details></div></td>
        <td>{a.version_id ? `v${a.version_id}` : a.state_revision ? `Key v${a.state_revision}` : a.draft_revision ? `草稿 r${a.draft_revision}` : "—"}</td>
      </tr>)}</tbody></table>{page.items.length === 0 && <p className="hint" role="status">没有符合条件的操作记录。</p>}</div>
      <nav className="audit-pagination" aria-label="审计分页">
        <span role="status">第 {position + 1} 页 · 本页 {page.items.length} 条</span>
        <div className="audit-actions">
          <button className="button" disabled={busy || position === 0} onClick={() => void load(0)}>首页</button>
          <button className="button" disabled={busy || position === 0} onClick={() => void load(position - 1)}>上一页</button>
          <button className="button" disabled={busy || !page.next_cursor} onClick={() => void load(position + 1)}>下一页</button>
        </div>
      </nav>
    </>}
  </section>;
}
