import { KeyReservations } from "./lifecycle";
import { ProbeModal } from "./tools";
import { useEffect, useState } from "react";
import { Upload, Play, KeyRound, Pencil } from "lucide-react";
import { ApiError, get, send } from "./api";
import type {
  Draft,
  KeyPage,
  KeyView,
  KeyState,
  ImportResult,
  StateResults,
  RetirementResult,
} from "./contracts";
import { managementError, type ManagementProps } from "./channels";
import { Modal } from "./ui";
export function KeysWorkspace(
  props: ManagementProps & {
    initialChannel?: string;
    onChannelChange?: (id: string) => boolean | void;
  },
) {
  const { credential, draft, onDraft, onUnauthorized, onDirtyChange } = props;
  const [page, setPage] = useState<KeyPage | null>(null),
    [channel, setChannel] = useState(props.initialChannel ?? ""),
    [status, setStatus] = useState(""),
    [query, setQuery] = useState(""),
    [cursor, setCursor] = useState(""),
    [previous, setPrevious] = useState<string[]>([]),
    [reload, setReload] = useState(0),
    [selected, setSelected] = useState<Record<string, KeyView>>({}),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [importOpen, setImportOpen] = useState(false),
    [detail, setDetail] = useState<KeyView | null>(null),
    [results, setResults] = useState<StateResults | null>(null),
    [probe, setProbe] = useState<KeyView | null>(null);
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(managementError(e));
  }
  useEffect(() => {
    onDirtyChange(importOpen || !!detail);
    return () => onDirtyChange(false);
  }, [importOpen, !!detail, onDirtyChange]);
  useEffect(() => {
    let active = true;
    setBusy(true);
    const params = new URLSearchParams({
      channel_id: channel,
      status,
      query,
      limit: "50",
    });
    if (cursor) params.set("cursor", cursor);
    get<KeyPage>(`keys?${params}`, credential)
      .then((r) => {
        if (active) setPage(r);
      })
      .catch((e) => {
        if (active) fail(e);
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [credential, channel, status, cursor, draft, reload, query]);
  function filter(action: () => void) {
    setSelected({});
    setCursor("");
    setPrevious([]);
    setResults(null);
    action();
  }
  async function changed() {
    onDraft(await get<Draft>("draft", credential));
    setReload((v) => v + 1);
    setSelected({});
  }
  async function state(keys: KeyView[], enabled: boolean) {
    if (
      !enabled &&
      !window.confirm(
        "停用 Key 立即生效，可能影响已有 Responses 续接；原会话固定该 Key，不会自动换 Key 或渠道。继续吗？",
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      const out = await send<StateResults>("keys/state", credential, "POST", {
        enabled,
        items: keys.map((k) => ({
          key_id: k.id,
          expected_revision: k.state_revision,
        })),
      });
      setResults(out);
      setSelected({});
      setReload((v) => v + 1);
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  const shown = page?.items || [];
  const selectedKeys = Object.values(selected);
  return (
    <>
      <div className="mini-stats">
        <section className="card stat">
          <span>当前渠道 Key</span>
          <strong>
            {
              draft.config.keys.filter(
                (k) => !channel || k.channel_id === channel,
              ).length
            }
          </strong>
        </section>
        <section className="card stat">
          <span>本页启用</span>
          <strong>{page?.items.filter((k) => k.enabled).length ?? 0}</strong>
        </section>
        <section className="card stat">
          <span>本页停用</span>
          <strong>{page?.items.filter((k) => !k.enabled).length ?? 0}</strong>
        </section>
        <section className="card stat">
          <span>本页绑定IP</span>
          <strong>{page?.items.filter((k) => k.bound_ip).length ?? 0}</strong>
        </section>
      </div>
      {error && (
        <div className="error" role="alert">
          {error}
        </div>
      )}
      <section className="card management-table-card">
        <div className="tabs">
          {[
            ["", "全部 Key"],
            ["enabled", "已启用"],
            ["disabled", "已停用"],
            ["unbound", "未绑定 IP"],
          ].map(([id, label]) => (
            <button
              key={id}
              className={status === id ? "active" : ""}
              onClick={() => filter(() => setStatus(id))}
            >
              {label}
            </button>
          ))}
        </div>
        <div className="table-toolbar">
          <button
            className="button"
            disabled={busy}
            onClick={() => setReload((v) => v + 1)}
          >
            刷新
          </button>
          <input
            aria-label="搜索Key"
            placeholder="搜索Key名称或IP"
            value={query}
            onChange={(e) => filter(() => setQuery(e.target.value))}
          />
          <label className="compact-field">
            选择渠道
            <select
              aria-label="Key所属渠道"
              value={channel}
              onChange={(e) => {
                const id = e.target.value;
                if (props.onChannelChange?.(id) === false) return;
                filter(() => setChannel(id));
              }}
            >
              <option value="">全部渠道</option>
              {draft.config.channels.map((ch) => (
                <option value={ch.id} key={ch.id}>
                  {ch.name}
                </option>
              ))}
            </select>
          </label>
          <button
            className="primary"
            disabled={!draft.config.channels.length}
            onClick={() => setImportOpen(true)}
          >
            <Upload size={14} />
            导入 Key
          </button>
        </div>
        {selectedKeys.length > 0 && (
          <div className="batch-actions">
            <span>已选{selectedKeys.length}项</span>
            <button
              className="button"
              disabled={busy}
              onClick={() => void state(selectedKeys, true)}
            >
              批量启用
            </button>
            <button
              className="button"
              disabled={busy}
              onClick={() => void state(selectedKeys, false)}
            >
              批量停用
            </button>
          </div>
        )}
        {results && (
          <div className="state-results" role="status">
            <strong>
              {results.healthy
                ? "操作结果（按项核对）"
                : "状态暂不能确认，新尝试暂停授权"}
            </strong>
            {results.items.map((r) => (
              <div key={r.key_id}>
                {r.key_id}：
                {r.status === "success"
                  ? "成功"
                  : r.status === "conflict"
                    ? "冲突，已读取新状态"
                    : r.status === "not_found"
                      ? "Key不存在"
                      : "未确认，请稍后核对"}
                {r.state &&
                  ` · revision ${r.state.revision} · ${r.state.enabled ? "已启用" : "已停用"}`}
              </div>
            ))}
            {!results.healthy && (
              <button
                className="button"
                onClick={() => {
                  void send("keys/reconcile", credential, "POST", {})
                    .then(() => {
                      setResults(null);
                      setReload((v) => v + 1);
                    })
                    .catch(fail);
                }}
              >
                核对持久状态
              </button>
            )}
          </div>
        )}
        <div className="key-selection-line">
          <label className="checkbox-label">
            <input
              type="checkbox"
              aria-label="选择当前所有Key"
              checked={shown.length > 0 && shown.every((k) => !!selected[k.id])}
              onChange={(e) =>
                setSelected(
                  e.target.checked
                    ? Object.fromEntries(shown.map((k) => [k.id, k]))
                    : {},
                )
              }
            />
            选择本页
          </label>
          <span>本页 {shown.length} 个 Key · 状态以最近读取为准</span>
        </div>
        <div className="key-card-list">
          {shown.map((k) => (
            <article
              className={`key-card ${k.enabled ? "is-enabled" : "is-disabled"}`}
              key={k.id}
            >
              <div className="key-card-row">
                <div className="key-card-top">
                  <input
                    type="checkbox"
                    aria-label={`选择Key ${k.name}`}
                    checked={!!selected[k.id]}
                    onChange={(e) =>
                      setSelected((prev) => {
                        const next = { ...prev };
                        if (e.target.checked) next[k.id] = k;
                        else delete next[k.id];
                        return next;
                      })
                    }
                  />
                  <span className="key-card-icon">
                    <KeyRound size={20} />
                  </span>
                  <div className="key-card-identity">
                    <strong>{k.name}</strong>
                    <small>{k.id}</small>
                  </div>
                </div>
                <div className="key-card-state">
                  {k.prevent_auto_disable && <span className="badge green" title="命中欠费规则时不会自动关闭；管理员仍可手动停用">禁止自动停用</span>}
                  <span className={`badge ${k.enabled ? "green" : "amber"}`}>
                    {k.enabled ? "已启用" : "已停用"}
                  </span>
                  <button
                    className={`key-state-toggle ${k.enabled ? "on" : ""}`}
                    aria-label={k.enabled ? "停用" : "启用"}
                    aria-pressed={k.enabled}
                    title={
                      k.enabled ? "停用 Key（立即生效）" : "启用 Key（立即生效）"
                    }
                    disabled={busy}
                    onClick={() => void state([k], !k.enabled)}
                  >
                    <span />
                  </button>
                </div>
                <div className="key-card-actions">
                  <button
                    className="text-link"
                    aria-label={`拨测 ${k.name}`}
                    disabled={busy || !k.draft_member}
                    onClick={() => setProbe(k)}
                  >
                    <Play size={12} />
                    验证
                  </button>
                  <button className="text-link" onClick={() => setDetail(k)}>
                    <Pencil size={12} />
                    编辑
                  </button>
                </div>
              </div>
              {!channel && (
                <div className="key-card-channel">
                  渠道：
                  {draft.config.channels.find((ch) => ch.id === k.channel_id)
                    ?.name || k.channel_id}
                </div>
              )}
              {k.note && <p className="key-card-note">{k.note}</p>}
              {!k.enabled && (
                <p className="key-card-reason">
                  {k.disabled_reason || "未提供停用原因"}
                </p>
              )}
            </article>
          ))}
          {!shown.length && (
            <div className="empty compact-empty">
              {busy ? "读取中…" : "暂无符合条件的Key。"}
            </div>
          )}
        </div>
        <div className="table-pagination">
          <span>本页{page?.items.length ?? 0}项 · 每页最多50项</span>
          <button
            className="button"
            disabled={!previous.length || busy}
            onClick={() => {
              setCursor(previous[previous.length - 1]);
              setPrevious(previous.slice(0, -1));
            }}
          >
            上一页
          </button>
          <button
            className="button"
            disabled={!page?.next_cursor || busy}
            onClick={() => {
              setPrevious([...previous, cursor]);
              setCursor(page!.next_cursor!);
            }}
          >
            下一页
          </button>
        </div>
      </section>
      <p className="hint">
        未开启保护的 Key 仅在明确欠费时自动停用；管理员可以手动启停，立即生效。启用不恢复已退役成员资格；拨测不会自动启用。
      </p>
      {probe &&
        draft.config.channels.find((c) => c.id === probe.channel_id) && (
          <ProbeModal
            row={probe}
            channel={
              draft.config.channels.find((c) => c.id === probe.channel_id)!
            }
            credential={credential}
            draft={draft}
            onClose={() => setProbe(null)}
            onError={fail}
          />
        )}
      {importOpen && (
        <ImportKeys
          {...props}
          defaultChannel={channel}
          onError={fail}
          onChanged={changed}
          onClose={() => setImportOpen(false)}
        />
      )}{" "}
      {detail && (
        <KeyDetail
          {...props}
          row={detail}
          onProbe={() => {
            setDetail(null);
            setProbe(detail);
          }}
          onError={fail}
          onChanged={changed}
          onClose={() => setDetail(null)}
        />
      )}
    </>
  );
}
function ImportKeys({
  credential,
  draft,
  defaultChannel,
  onError,
  onChanged,
  onClose,
}: ManagementProps & {
  defaultChannel: string;
  onError: (e: unknown) => void;
  onChanged: () => Promise<void>;
  onClose: () => void;
}) {
  const [channel, setChannel] = useState(
      defaultChannel || draft.config.channels[0]?.id || "",
    ),
    [format, setFormat] = useState("lines"),
    [content, setContent] = useState(""),
    [name, setName] = useState(""),
    [note, setNote] = useState(""),
    [result, setResult] = useState<ImportResult | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function file(file?: File) {
    if (!file) return;
    if (file.size > 1 << 20) {
      setError("Key文件不能超过1MiB。");
      return;
    }
    try {
      setContent(await file.text());
      setFormat("file");
      setError("");
    } catch {
      setError("读取Key文件失败。");
    }
  }
  async function submit() {
    setBusy(true);
    setError("");
    try {
      const r = await send<ImportResult>("keys/import", credential, "POST", {
        draft_revision: draft.revision,
        channel_id: channel,
        format,
        content,
        name,
        note,
      });
      setContent("");
      setResult(r);
      await onChanged();
    } catch (e) {
      setError(managementError(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="导入 Key"
      subtitle="凭证仅用于本次导入，不写入浏览器持久存储。新增成员立即生效，启用状态独立。"
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body">
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        <label>
          所属渠道
          <select
            aria-label="导入Key所属渠道"
            value={channel}
            onChange={(e) => setChannel(e.target.value)}
          >
            {draft.config.channels.map((ch) => (
              <option value={ch.id} key={ch.id}>
                {ch.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          导入方式
          <select
            aria-label="Key导入方式"
            value={format}
            onChange={(e) => {
              setFormat(e.target.value);
              setContent("");
              setResult(null);
            }}
          >
            <option value="single">单个新增</option>
            <option value="lines">批量粘贴</option>
            <option value="file">文本文件</option>
          </select>
        </label>
        <div className="form-grid">
          <label>
            名称（批量时可留空）
            <input
              aria-label="导入Key名称"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label>
            备注
            <input
              aria-label="导入Key备注"
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </label>
        </div>
        {format === "file" && (
          <label>
            选择UTF-8文本文件
            <input
              aria-label="Key文本文件"
              type="file"
              accept=".txt,text/plain"
              onChange={(e) => {
                void file(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </label>
        )}
        <label>
          {format === "single" ? "Key凭证" : "Key列表（每行一个）"}
          <textarea
            aria-label="Key凭证内容"
            autoComplete="off"
            spellCheck={false}
            rows={5}
            value={content}
            onChange={(e) => setContent(e.target.value)}
          />
        </label>
        <p className="hint">
          每次最多1000个非空行、1MiB；结果只显示行号和状态，不回显凭证。成功后清空内容。
        </p>
        {result && (
          <div className="import-results" role="status">
            <strong>
              新增{result.created} · 重复{result.duplicate} · 无效
              {result.invalid}
            </strong>
            {result.items.map((item) => (
              <div key={item.line}>
                第{item.line}行：
                {item.status === "created"
                  ? "已新增"
                  : item.status === "duplicate"
                    ? "同渠道重复"
                    : "无效"}{" "}
                {item.key_id}
              </div>
            ))}
          </div>
        )}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          关闭
        </button>
        <button
          className="primary"
          disabled={busy || !content.trim()}
          onClick={() => void submit()}
        >
          导入并生效
        </button>
      </div>
    </Modal>
  );
}
function KeyDetail({
  onProbe,
  credential,
  draft,
  row,
  onError,
  onChanged,
  onClose,
}: ManagementProps & {
  onProbe: () => void;
  row: KeyView;
  onError: (e: unknown) => void;
  onChanged: () => Promise<void>;
  onClose: () => void;
}) {
  const [runtime,setRuntime]=useState<KeyState>({key_id:row.id,enabled:row.enabled,revision:row.state_revision,reason:row.disabled_reason,updated_at:row.state_updated_at,prevent_auto_disable:row.prevent_auto_disable}),[protection,setProtection]=useState(row.prevent_auto_disable);
  const [name, setName] = useState(row.name),
    [note, setNote] = useState(row.note),
    [replacement, setReplacement] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [impact, setImpact] = useState<RetirementResult | null>(null);
  async function readState(){setBusy(true);setError('');try{const list=await get<KeyPage>(`keys?query=${encodeURIComponent(row.id)}`,credential);const latest=list.items.find(k=>k.id===row.id);if(!latest)throw new Error('当前Key已不在生效配置中，请关闭后刷新。');setRuntime({key_id:latest.id,enabled:latest.enabled,revision:latest.state_revision,reason:latest.disabled_reason,updated_at:latest.state_updated_at,prevent_auto_disable:latest.prevent_auto_disable});}catch(e){setError(managementError(e));onError(e);}finally{setBusy(false);}}
  async function saveProtection(){setBusy(true);setError('');try{const result=await send<KeyState>(`keys/${row.id}/auto-disable-protection`,credential,'PATCH',{expected_revision:runtime.revision,prevent_auto_disable:protection});setRuntime(result);await onChanged();}catch(e){setError(e instanceof ApiError&&e.status===409?'Key状态已变化，保护选项已保留。请重新读取Key状态后核对并重试。':managementError(e));onError(e);}finally{setBusy(false);}}
  async function save(replace = false) {
    setBusy(true);
    setError("");
    try {
      await send(
        replace ? `keys/${row.id}/replace` : `keys/${row.id}`,
        credential,
        replace ? "POST" : "PATCH",
        {
          draft_revision: draft.revision,
          name,
          note,
          ...(replace ? { credential: replacement } : {}),
        },
      );
      setReplacement("");
      await onChanged();
      onClose();
    } catch (e) {
      setError(managementError(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  async function retire() {
    if (
      !window.confirm(
        "退役该Key后立即移除活动成员，凭证、状态及历史引用仍保留。退役后可能影响已有 Responses 续接，无法自动切换身份。",
      )
    )
      return;
    setBusy(true);
    try {
      const r = await send<RetirementResult>(
        `keys/${row.id}`,
        credential,
        "DELETE",
        { draft_revision: draft.revision },
      );
      setImpact(r);
      await onChanged();
    } catch (e) {
      setError(managementError(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      drawer
      title="Key 详情"
      className="key-detail-drawer"
      subtitle={row.id}
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body">
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        <section className="key-detail-section" aria-label="Key运行信息">
          <h3>运行信息</h3>
          <dl className="key-detail-meta">
            <div>
              <dt>运行状态</dt>
              <dd>
                {runtime.enabled ? "已启用" : "已停用"} · revision{" "}
                {runtime.revision}
              </dd>
            </div>
            <div>
              <dt>停用原因</dt>
              <dd>{runtime.reason || "—"}</dd>
            </div>
            <div>
              <dt>固定IP</dt>
              <dd>{row.bound_ip || "未绑定"}</dd>
            </div>
            <div>
              <dt>成员状态</dt>
              <dd>
                {row.draft_member && !impact ? "当前成员" : "已退役"} /{" "}
                {row.published_member && !impact ? "生效成员" : "非生效成员"}
              </dd>
            </div>
          </dl>
        </section>
        <section className="key-detail-section" aria-label="自动停用保护">
          <h3>自动停用保护</h3>
          <label className="checkbox-label"><input type="checkbox" aria-label="禁止自动停用" checked={!!protection} disabled={busy} onChange={e=>setProtection(e.target.checked)}/>禁止自动停用</label>
          <p className="hint">命中欠费规则时保持此 Key 启用；本次请求仍按已有策略切换。管理员可手动停用。给已停用Key加保护不会自动启用。</p>
          <p className="hint">当前保存状态：{runtime.prevent_auto_disable?'已保护':'未保护'} · Key仍为{runtime.enabled?'启用':'停用'}</p>
          <div className="diagnostic-actions"><button className="button" disabled={busy||protection===runtime.prevent_auto_disable||!!impact} onClick={()=>void saveProtection()}>保存自动停用保护</button><button className="button" disabled={busy} onClick={()=>void readState()}>重新读取Key状态</button></div>
        </section>
        <section
          className="key-detail-section key-detail-fields"
          aria-label="Key资料"
        >
          <h3>基本资料</h3>
          <label>
            Key名称
            <input
              aria-label="Key详情名称"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label>
            备注
            <textarea
              aria-label="Key详情备注"
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </label>
        </section>
        <section className="key-detail-section" aria-label="替换凭证">
          <h3>替换凭证</h3>
          <p className="hint">
            新凭证创建新Key身份，旧身份配置退役并保留历史引用，不沿用旧会话与IP。
          </p>
          <div className="key-replacement-controls">
            <input
              type="password"
              aria-label="替换Key凭证"
              autoComplete="off"
              value={replacement}
              onChange={(e) => setReplacement(e.target.value)}
            />
            <button
              className="button"
              disabled={busy || !replacement || !row.draft_member || !!impact}
              onClick={() => void save(true)}
            >
              替换凭证并生效
            </button>
          </div>
        </section>
        <div className="key-detail-section key-reservations-panel">
          <KeyReservations credential={credential} keyID={row.id} />
        </div>
        <section className="key-detail-section" aria-label="配置退役与拨测">
          <h3>配置退役</h3>
          <p className="hint">
            退役立即移除活动成员。手动启用不会重新加入成员，也不会清除历史状态或秘密。
          </p>
          <div className="key-detail-actions">
            <button
              className="button danger"
              disabled={busy || !row.draft_member || !!impact}
              onClick={() => void retire()}
            >
              退役Key
            </button>
            <button
              className="button"
              disabled={busy || !row.draft_member || !!impact}
              onClick={onProbe}
            >
              <Play size={14} />
              拨测
            </button>
          </div>
          {impact && (
            <div className="notice">
              已退役；活动引用：{impact.active_reference ? "有" : "无"}
              ；版本引用
              {impact.version_references}；会话引用
              {impact.conversation_references === null
                ? "子系统未开放"
                : impact.conversation_references}
              ；凭证与状态保留。
            </div>
          )}
        </section>
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          关闭
        </button>
        <button
          className="primary"
          disabled={busy || !row.draft_member || !!impact}
          onClick={() => void save()}
        >
          保存并生效
        </button>
      </div>
    </Modal>
  );
}
