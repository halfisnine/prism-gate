import { useState } from "react";
import { get } from "./api";
import type { OperationsStatus, AuditPage, AuditRecord } from "./contracts";
import { auditAction, auditObject } from "./audit-presentation";
import "./audit.css";

function size(n: number | null | undefined) { return n == null ? "未知" : `${(n / 1048576).toFixed(2)} MiB`; }
function stamp(value: string) { return value ? new Date(value).toLocaleString("zh-CN") : "未知"; }
export function OperationsPanel({ value, credential, clustered }: { value: OperationsStatus; credential: string; clustered: boolean }) {
  const [audits,setAudits] = useState<AuditRecord[] | null>(null),[cursor,setCursor]=useState<string | null>(null),[busy,setBusy]=useState(false),[error,setError]=useState("");
  async function load(next=false) {
    setBusy(true);setError("");
    try {const page=await get<AuditPage>(`audits?limit=20${next&&cursor?`&cursor=${encodeURIComponent(cursor)}`:""}`,credential);setAudits(page.items);setCursor(page.next_cursor??null);}
    catch(e){setError(e instanceof Error?e.message:"读取操作记录失败");}finally{setBusy(false);}
  }
  return <>
    <section className="card"><h2>资源与存储</h2>
      <p className="hint">资源每30秒、磁盘估计每60秒采样；页面只读缓存，不自动刷新。{value.sample_stale?"采样已过期，资源状态未知。":""}就绪展示可能延迟；实际请求独立确认运行状态。</p>
      <dl>
        <div><dt>进程内存 RSS</dt><dd>{size(value.rss_bytes)}</dd></div>
        <div><dt>进程 CPU</dt><dd>{value.cpu_percent==null?"未知 · 等待两个采样点":`${value.cpu_percent.toFixed(2)}%`}</dd></div>
        <div><dt>推理并发 / 排队</dt><dd>{value.active} / {value.queued}</dd></div>
        <div><dt>解析 / 临时文件预算使用</dt><dd>{size(value.parse_bytes)} / {size(value.temporary_bytes)}</dd></div>
        <div><dt>配置快照</dt><dd>{size(value.snapshot_bytes)} · {value.snapshot_versions}个驻留版本</dd></div>
        <div><dt>日志磁盘估计</dt><dd>{value.disk_known?size(value.log_bytes):"未知或过期"} · {stamp(value.disk_sampled_at)}</dd></div>
        <div><dt>配置连接池</dt><dd>{value.config_pool.in_use}使用 / {value.config_pool.open}已开 / {value.config_pool.maximum}上限</dd></div>
        <div><dt>日志连接池</dt><dd>{value.log_pool.in_use}使用 / {value.log_pool.open}已开 / {value.log_pool.maximum}上限</dd></div>
        <div><dt>日志队列 / 失败快照队列</dt><dd>{value.log_health.metadata_queued} / {value.log_health.snapshots_queued}</dd></div>
        <div><dt>日志采集缺口</dt><dd>元数据{value.log_health.dropped_metadata} · 正文{value.log_health.dropped_snapshots} · 写入失败{value.log_health.storage_failures}</dd></div>
        <div><dt>日志清理</dt><dd>{stamp(value.log_health.last_cleanup_at)} · 失败{value.log_health.cleanup_failures}</dd></div>
        <div><dt>配置资源维护</dt><dd>{stamp(value.last_maintenance_at)} · {value.last_maintenance_at?(value.maintenance_ok?"最近一批完成":"最近一批失败或繁忙，下次重试"):"等待执行"}</dd></div>
      </dl>
      <p className="hint">请求及失败正文保留7天，操作审计保留30天；当前Key停用摘要独立保留。日志预算不足时记录采集缺口，推理及配置状态仍独立处理。备份与恢复使用离线命令。</p>
      {clustered && !value.nodes_known && <p className="hint">集群节点摘要未知 · 等待有效心跳采样。</p>}
      {value.nodes_known && <><h3>集群节点摘要 · {stamp(value.nodes_sampled_at)}</h3><p className="hint">最多64个节点，30秒更新；超过90秒未更新的摘要过期，不作为流量授权依据。</p><div className="table-scroll"><table><thead><tr><th>实例</th><th>采样</th><th>RSS</th><th>并发 / 队列</th></tr></thead><tbody>{(value.nodes??[]).map(n=><tr key={n.instance_id}><td>{n.instance_id}</td><td>{stamp(n.sampled_at)}</td><td>{size(n.rss_bytes)}</td><td>{n.active} / {n.queued}</td></tr>)}</tbody></table></div></>}
    </section>
    <section className="card audit-card" aria-label="操作审计">
      <div className="audit-toolbar"><div><h2>操作审计</h2><p className="hint">每页20条 · 保留30天 · 按需读取</p></div>
        <div className="audit-actions"><button className="button" aria-label="读取最近20条操作" disabled={busy} onClick={()=>void load()}>{busy ? "读取中…" : audits ? "刷新记录" : "读取记录"}</button><button className="button" aria-label="更早操作" disabled={busy||!cursor} onClick={()=>void load(true)}>更早记录</button></div>
      </div>
      {error&&<p role="alert" className="error">{error}</p>}
      {audits&&<div className="table-scroll"><table className="audit-table"><thead><tr><th>时间</th><th>操作</th><th>对象</th><th>版本</th></tr></thead><tbody>{audits.map(a=><tr key={a.id} data-audit-id={a.id}>
        <td><time>{stamp(a.created_at)}</time></td><td><span className="audit-action">{auditAction(a.action)}</span></td>
        <td><div className="audit-object"><span>{auditObject(a)}</span><details className="audit-identifiers"><summary>标识</summary><dl>
          {Object.entries({"审计 ID":a.id,"对象 ID":a.entity_id,"操作代码":a.action,"配置版本":a.version_id?`v${a.version_id}`:"未记录","草稿修订":a.draft_revision||"未记录","Key 状态版本":a.state_revision||"未记录"}).map(([label,text])=><div key={label}><dt>{label}</dt><dd>{text}</dd></div>)}
        </dl></details></div></td>
        <td>{a.version_id?`v${a.version_id}`:a.state_revision?`Key v${a.state_revision}`:a.draft_revision?`草稿 r${a.draft_revision}`:"—"}</td>
      </tr>)}</tbody></table>{audits.length===0&&<p className="hint">暂无期限内操作记录。</p>}</div>}
    </section>
  </>;
}
