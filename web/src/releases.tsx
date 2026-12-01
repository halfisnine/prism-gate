import { useEffect, useState } from "react";
import { get, send } from "./api";
import type { BusinessConfig, ConfigDifference, Draft, Release, ReleasePage } from "./contracts";
import { Modal, PageActions } from "./ui";
import { managementError } from "./channels";

type Detail = { version_id: number; config: BusinessConfig; changes: ConfigDifference[] };
type Pending = { draft: Draft; changes: ConfigDifference[] };
function Changes({ changes }: { changes: ConfigDifference[] }) {
  return <div className="history-changes">{changes.map((c, i) => <div className="history-change" key={i}>
    <strong><span className="badge">{c.action}</span> {c.section} · {c.name}</strong>
    <p className="hint">{c.fields.join("、")}</p>
    {c.values?.map(v => <p className="history-value" key={v.field}>
      <span>{v.field}</span> <del>{v.before_truncated ? "内容较长，展开完整 JSON 查看" : v.before ?? "未设置"}</del> → <ins>{v.after_truncated ? "内容较长，展开完整 JSON 查看" : v.after ?? "未设置"}</ins>
    </p>)}
  </div>)}</div>;
}
export function ReleasesWorkspace({ credential, draft, onDraft, onPublished, onError }: {
  credential: string; draft: Draft; onDraft: (d: Draft) => void;
  onPublished: () => void | Promise<void>; onError: (e: unknown) => void;
}) {
  const [versions, setVersions] = useState<ReleasePage | null>(null),
    [pending, setPending] = useState<Pending | null>(null),
    [detail, setDetail] = useState<Detail | null>(null),
    [restore, setRestore] = useState<Release | null>(null),
    [cursor, setCursor] = useState(""), [previous, setPrevious] = useState<string[]>([]),
    [reload, setReload] = useState(0), [busy, setBusy] = useState(false),
    [error, setError] = useState(""), [success, setSuccess] = useState("");
  function fail(e: unknown) { setError(managementError(e)); onError(e); }
  useEffect(() => {
    let live = true; setError("");
    Promise.all([get<ReleasePage>(`releases?limit=50${cursor ? `&cursor=${cursor}` : ""}`, credential), get<Pending>("history/pending", credential)])
      .then(([v, p]) => { if (live) { setVersions(v); setPending(p); } }).catch(e => { if (live) fail(e); });
    return () => { live = false; };
  }, [credential, cursor, reload, draft.revision]);
  async function inspect(id: number) { setBusy(true); try { setDetail(await get<Detail>(`releases/${id}`, credential)); } catch(e) { fail(e); } finally { setBusy(false); } }
  async function applyRestore() {
    if (!restore) return; setBusy(true); setError("");
    try {
      const next = await send<Draft>("history/restore", credential, "POST", { expected_version: draft.revision, source_version: restore.id });
      onDraft(next); setRestore(null); setSuccess("历史配置已恢复并生效，Key启停状态保持原样。"); setReload(v => v + 1); await onPublished();
    } catch(e) { fail(e); } finally { setBusy(false); }
  }
  return <>
    <PageActions><button className="button" disabled={busy} onClick={() => { void onPublished(); setReload(v => v + 1); }}>刷新</button></PageActions>
    {error && <div className="error" role="alert">{error}</div>}{success && <div className="notice" role="status">{success}</div>}
    <section className="card history-intro"><strong>保存后立即生效</strong><p className="hint">渠道、对外模型、报价与设置在校验通过后一次保存。这里记录配置变更，便于追溯和恢复。</p></section>
    {!!pending?.changes.length && <section className="card history-legacy">
      <strong>旧的未发布改动已保留 · {pending.changes.length} 项</strong>
      <p className="hint">这些改动来自旧工作流程，没有自动上线。请查看后，在对应渠道或模型中重新确认并保存；新的保存以当前生效配置为基础。</p>
      <details><summary>查看旧改动</summary><Changes changes={pending.changes}/><details><summary>高级：旧草稿完整 JSON（只读）</summary><pre className="config-preview">{JSON.stringify(pending.draft.config, null, 2)}</pre></details></details>
    </section>}
    <section className="card management-table-card"><div className="section-heading"><h2>配置变更记录</h2><span className="hint">当前生效 · v{draft.revision}</span></div>
      <div className="table-scroll"><table className="release-table"><thead><tr><th>时间</th><th>变更内容</th><th>操作</th></tr></thead><tbody>
        {versions?.items.map(v => <tr key={v.id}><td>{new Date(v.created_at).toLocaleString("zh-CN")}<small className="cell-small">记录 v{v.id} {v.id === draft.revision && <span className="badge">当前生效</span>}</small></td><td>{v.note || "初始配置 / 历史记录"}</td><td><div className="row-actions"><button className="text-link" disabled={busy} onClick={() => void inspect(v.id)}>查看变更</button><button className="text-link" disabled={busy || v.id === draft.revision} onClick={() => setRestore(v)}>恢复此配置</button></div></td></tr>)}
      </tbody></table></div>
      <div className="table-pagination"><span>每页最多 50 条记录</span><button className="button" disabled={!previous.length || busy} onClick={() => { setCursor(previous.at(-1)!); setPrevious(previous.slice(0,-1)); }}>上一页</button><button className="button" disabled={!versions?.next_cursor || busy} onClick={() => { setPrevious([...previous,cursor]); setCursor(versions!.next_cursor!); }}>下一页</button></div>
    </section>
    {detail && <Modal title={`配置变更 · v${detail.version_id}`} onClose={() => setDetail(null)}><div className="dialog-body">{detail.changes.length ? <Changes changes={detail.changes}/> : <p>初始配置，没有更早的对比记录。</p>}<details><summary>高级：完整配置 JSON</summary><pre className="config-preview">{JSON.stringify(detail.config,null,2)}</pre></details></div><div className="dialog-footer"><button className="button" onClick={() => setDetail(null)}>关闭</button></div></Modal>}
    {restore && <Modal title="恢复历史配置" onClose={() => { if (!busy) setRestore(null); }}><div className="dialog-body"><p>恢复 v{restore.id} 的完整业务配置，校验通过后立即生效，并记录为一条新变更。</p><p className="notice">Key启停状态不随配置恢复。此操作可能影响已有 Responses 续接；续接固定原渠道、目标和 Key，不能自动切换。缺失的凭证或已释放的资源会导致恢复失败。</p>{error && <p className="error" role="alert">{error}</p>}</div><div className="dialog-footer"><button className="button" disabled={busy} onClick={() => setRestore(null)}>取消</button><button className="primary" disabled={busy} onClick={() => void applyRestore()}>确认恢复并生效</button></div></Modal>}
  </>;
}
