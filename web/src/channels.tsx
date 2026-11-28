import { draftConversationImpact } from "./routing-policy";
import { useEffect, useState } from "react";
import {
  Plus,
  Pencil,
  Upload,
  Trash2,
  Network,
  KeyRound,
  ChevronDown,
  Link2,
  Settings2,
  Search,
  Layers3,
} from "lucide-react";
import { ApiError, get, send } from "./api";
import type {
  Channel,
  ChannelPage,
  ChannelWrite,
  Draft,
  IPInput,
  Protocol,
  Timeouts,
  TimeoutOverrides,
  LogOverview,
} from "./contracts";
import { ErrorRulesEditor } from "./error-rules";
import { QuotaRulesEditor } from "./quota-rules";
import { DiscoveryModal } from "./tools";
import { Modal, PageActions } from "./ui";
import { ModelEditor, RoutePreview, type EditableModel } from "./models";
import { modelBindings, bindingShare } from "./model-bindings";
import { KeysWorkspace } from "./keys";
export type ManagementProps = {
  credential: string;
  draft: Draft;
  onDraft: (draft: Draft) => void;
  onUnauthorized: () => void;
  onDirtyChange: (dirty: boolean) => void;
};
export const protocolNames: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat",
  openai_responses: "Responses",
  anthropic_messages: "Claude Messages",
  gemini: "Gemini",
};
export function managementError(e: unknown) {
  if (e instanceof ApiError && e.status === 409)
    return "草稿已被其他操作修改，输入已保留。请取消并刷新后重新编辑。";
  return e instanceof Error ? e.message : "请求失败，请重试。";
}
export function ChannelsWorkspace(
  props: ManagementProps & { initialKeyPool?: boolean },
) {
  const { credential, draft, onDraft, onUnauthorized, onDirtyChange } = props;
  const [keyChannel, setKeyChannel] = useState<string | null>(
    props.initialKeyPool ? "" : null,
  );
  const [keyDirty, setKeyDirty] = useState(false);
  const [pool, setPool] = useState<LogOverview | null>(null);
  const [reload, setReload] = useState(0);
  const [adapter, setAdapter] = useState("");
  const [modelEdit, setModelEdit] = useState<EditableModel | "new" | null>(
    null,
  );
  const [modelChannel, setModelChannel] = useState("");
  const [modelPreview, setModelPreview] = useState<EditableModel | null>(null);
  useEffect(() => {
    let active = true;
    get<LogOverview>("overview", credential)
      .then((v) => {
        if (active) setPool(v);
      })
      .catch(() => {
        if (active) setPool(null);
      });
    return () => {
      active = false;
    };
  }, [credential, draft.revision, keyChannel]);
  function rowFor(modelID: string): EditableModel {
    const model = draft.config.models.find((m) => m.id === modelID);
    const price = draft.config.prices.find((p) => p.model_id === modelID);
    if (!model || !price) throw new Error("模型或报价配置缺失，请刷新后重试。");
    return { ...model, price };
  }
  async function editMapping(modelID: string, channelID: string) {
    setModelChannel(channelID);
    try {
      setModelEdit(modelID ? rowFor(modelID) : "new");
    } catch (e) {
      fail(e);
    }
  }
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [view, setView] = useState("groups");
  const [page, setPage] = useState<ChannelPage | null>(null),
    [cursor, setCursor] = useState(""),
    [previous, setPrevious] = useState<string[]>([]),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [editor, setEditor] = useState<Channel | "new" | null>(null),
    [query, setQuery] = useState(""),
    [discovery, setDiscovery] = useState<Channel | null>(null);
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(managementError(e));
  }
  useEffect(() => {
    onDirtyChange(!!editor || keyDirty || !!modelEdit);
    return () => onDirtyChange(false);
  }, [!!editor, keyDirty, !!modelEdit, onDirtyChange]);
  useEffect(() => {
    let cancelled = false;
    setBusy(true);
    get<ChannelPage>(
      `channels?limit=50&query=${encodeURIComponent(query)}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      credential,
    )
      .then((data) => {
        if (!cancelled) setPage(data);
      })
      .catch((e) => {
        if (!cancelled) fail(e);
      })
      .finally(() => {
        if (!cancelled) setBusy(false);
      });
    return () => {
      cancelled = true;
    };
  }, [credential, cursor, draft.revision, query, reload]);
  async function saved(next: Draft) {
    setEditor(null);
    setCursor("");
    setPrevious([]);
    setError("");
    onDraft(next);
  }
  async function toggle(ch: Channel) {
    if (ch.enabled && !window.confirm(draftConversationImpact)) return;
    setBusy(true);
    try {
      const { id: _, route_identity_id: __, ip_rewrite: ___, ...base } = ch;
      await saved(
        await send<Draft>(`channels/${ch.id}`, credential, "PATCH", {
          ...base,
          draft_revision: page?.draft_revision ?? draft.revision,
          enabled: !ch.enabled,
        }),
      );
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  const shown = (page?.items || []).filter(
    (c) => !adapter || c.adapter === adapter,
  );
  const keyPool =
    keyChannel !== null ? (
      <Modal
        drawer
        title="渠道凭据与 Key 池"
        subtitle={
          draft.config.channels.find((c) => c.id === keyChannel)?.name ??
          "全部渠道"
        }
        onClose={() => {
          if (!keyDirty) setKeyChannel(null);
        }}
      >
        <div className="section-heading">
          <div>
            <h2>Key 池</h2>
            <span className="hint">
              {draft.config.channels.find((ch) => ch.id === keyChannel)?.name ??
                "全部渠道"}{" "}
              · 启停即时生效，成员变更需发布
            </span>
          </div>
          <button
            className="button"
            disabled={keyDirty}
            title={keyDirty ? "请先保存或取消 Key 编辑" : "返回渠道列表"}
            onClick={() => setKeyChannel(null)}
          >
            返回渠道列表
          </button>
        </div>
        <KeysWorkspace
          {...props}
          initialChannel={keyChannel}
          onDirtyChange={setKeyDirty}
        />
      </Modal>
    ) : null;

  return (
    <>
      {keyPool}
      <PageActions>
        <button
          className="button"
          disabled={busy}
          onClick={async () => {
            try {
              onDraft(await get<Draft>("draft", credential));
              setReload((v) => v + 1);
            } catch (e) {
              fail(e);
            }
          }}
        >
          刷新渠道
        </button>
        <button className="button" onClick={() => setKeyChannel("")}>
          <KeyRound size={14} />
          全部 Key
        </button>
        <button
          className="primary"
          disabled={busy}
          onClick={() => setEditor("new")}
        >
          <Plus size={14} />
          新增渠道
        </button>
      </PageActions>
      <div className="channel-metrics">
        {[
          ["总下游渠道数", draft.config.channels.length, "个供应商端点"],
          [
            "活跃挂载模型映射",
            draft.config.models.reduce(
              (n, m) => n + modelBindings(m).length,
              0,
            ),
            "条模型关联",
          ],
          ["Key 池凭据储备", draft.config.keys.length, "份已配置凭据"],
          ["配置草稿版本", draft.revision, "保存后统一发布"],
        ].map(([label, count, hint], i) => (
          <section className="card" key={label}>
            <div>
              <span>{label}</span>
              <p>
                <strong>{count}</strong> {hint}
              </p>
            </div>
            {i === 2 ? <KeyRound size={20} /> : <Network size={20} />}
          </section>
        ))}
      </div>
      <div className="table-toolbar channel-toolbar">
        <input
          aria-label="搜索渠道"
          placeholder="搜索渠道名称或地址"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setCursor("");
            setPrevious([]);
          }}
        />
        <div className="adapter-tabs">
          <span>适配器类型：</span>
          {["", ...new Set(draft.config.channels.map((c) => c.adapter))].map(
            (a) => (
              <button
                key={a}
                className={adapter === a ? "active" : ""}
                onClick={() => setAdapter(a)}
              >
                {a || `全部 (${draft.config.channels.length})`}
              </button>
            ),
          )}
        </div>
        <div className="segmented" aria-label="渠道显示方式">
          <button
            className={view === "groups" ? "active" : ""}
            onClick={() => setView("groups")}
          >
            渠道聚合巡检视角
          </button>
          <button
            className={view === "table" ? "active" : ""}
            onClick={() => setView("table")}
          >
            紧凑列表模式
          </button>
        </div>
      </div>
      {error && (
        <div className="error" role="alert">
          {error}
        </div>
      )}
      {view === "groups" && (
        <div className="channel-groups">
          {shown.map((ch) => {
            const models = draft.config.models.filter((m) =>
              modelBindings(m).some((b) => b.channel_id === ch.id),
            );
            return (
              <section className="card channel-group" key={ch.id}>
                <div className="channel-group-head">
                  <button
                    className="group-toggle"
                    aria-label={`${expanded[ch.id] !== false ? "收起" : "展开"}渠道 ${ch.name}`}
                    aria-expanded={expanded[ch.id] !== false}
                    onClick={() =>
                      setExpanded((v) => ({
                        ...v,
                        [ch.id]: v[ch.id] === false,
                      }))
                    }
                  >
                    <ChevronDown
                      size={16}
                      className={expanded[ch.id] !== false ? "rotated" : ""}
                    />
                  </button>
                  <div className="channel-identity">
                    <strong>
                      <Network size={15} />
                      {ch.name}
                    </strong>
                    <small>{ch.base_url}</small>
                  </div>
                  <span className="badge">{ch.adapter}</span>
                  <span className={`badge ${ch.enabled ? "" : "amber"}`}>
                    {ch.enabled ? "渠道开启" : "渠道关闭"}
                  </span>
                  <span className="hint channel-count">
                    {
                      draft.config.keys.filter((k) => k.channel_id === ch.id)
                        .length
                    }{" "}
                    Key · {models.length} 模型 · 草稿
                  </span>
                  <div className="row-actions">
                    <button
                      className="button"
                      aria-label="Key 池"
                      onClick={() => setKeyChannel(ch.id)}
                    >
                      <KeyRound size={13} />
                      Key 池{" "}
                      <span className="key-pool-summary">
                        {pool?.key_pool_known &&
                        pool.channels.some((c) => c.id === ch.id)
                          ? `${pool.channels.find((c) => c.id === ch.id)!.available}/${pool.channels.find((c) => c.id === ch.id)!.keys} 已确认可用${pool.channels.find((c) => c.id === ch.id)!.unknown ? " · 含未知状态" : ""}`
                          : "状态未知"}
                      </span>
                    </button>
                    <button
                      className="button"
                      onClick={() => void editMapping("", ch.id)}
                    >
                      <Link2 size={13} />
                      挂载对外模型
                    </button>
                    <button className="text-link" onClick={() => setEditor(ch)}>
                      配置
                    </button>
                    <button
                      className="text-link"
                      disabled={busy}
                      onClick={() => void toggle(ch)}
                    >
                      {ch.enabled ? "关闭" : "开启"}
                    </button>
                    <button
                      className="text-link"
                      disabled={busy}
                      onClick={() => setDiscovery(ch)}
                    >
                      模型发现
                    </button>
                  </div>
                </div>
                {expanded[ch.id] !== false && (
                  <div className="table-scroll">
                    <div className="channel-table-caption">
                      挂载的对外模型拓扑与物理映射关系（{models.length} 条关联）
                      <span>按请求协议筛选后分配 · 草稿视图</span>
                    </div>
                    <table className="channel-mapping-table">
                      <thead>
                        <tr>
                          <th>对外公开模型标识</th>
                          <th>计费与能力</th>
                          <th>承载分流方式 / 权重占比</th>
                          <th>下游目标物理模型</th>
                          <th>映射状态</th>
                          <th>快捷操作</th>
                        </tr>
                      </thead>
                      <tbody>
                        {models.map((m) => {
                          const binding = modelBindings(m).find(
                            (b) => b.channel_id === ch.id,
                          )!;
                          const price = draft.config.prices.find(
                            (p) => p.model_id === m.id,
                          );
                          const share = bindingShare(
                            m,
                            ch.id,
                            draft.config.channels,
                          );
                          return (
                            <tr key={m.id}>
                              <td>
                                <strong>
                                  <span
                                    className={`status-dot ${binding.enabled ? "" : "off"}`}
                                  />
                                  {m.public_name}
                                </strong>
                                <small className="cell-small">
                                  {m.protocols
                                    .map((p) => protocolNames[p])
                                    .join(" / ")}
                                </small>
                              </td>
                              <td>
                                <span className="protocol-tag">
                                  {price?.billing_type === "request"
                                    ? `$${price.usd_per_request ?? "未配置"} / 次`
                                    : `入 $${price?.input_usd_per_million ?? "—"} / 出 $${price?.output_usd_per_million ?? "—"}`}
                                </span>
                                <small className="cell-small">
                                  {price?.billing_type === "request"
                                    ? "按次"
                                    : "USD / 百万 Token"}
                                </small>
                              </td>
                              <td>
                                <div className="share-meter">
                                  <i style={{ width: `${share}%` }} />
                                </div>
                                <b>{share.toFixed(1)}%</b>{" "}
                                {m.channel_strategy === "weighted"
                                  ? "权重分流"
                                  : "轮询分流"}
                                <small className="cell-small">
                                  {protocolNames[m.protocols[0]]} · 组内
                                  {binding.routing_strategy === "weighted"
                                    ? "加权"
                                    : "轮询"}
                                </small>
                              </td>
                              <td>
                                {binding.routes.map((r) => (
                                  <code
                                    className={`target-chip ${!r.enabled ? "disabled" : ""}`}
                                    key={r.target_route_id}
                                  >
                                    {r.downstream_name}
                                  </code>
                                ))}
                              </td>
                              <td>
                                <span
                                  className={`badge ${binding.enabled ? "green" : "amber"}`}
                                >
                                  {binding.enabled ? "关联启用" : "关联关闭"}
                                </span>
                              </td>
                              <td>
                                <div className="row-actions">
                                  <button
                                    className="text-link"
                                    onClick={() =>
                                      void editMapping(m.id, ch.id)
                                    }
                                  >
                                    编辑映射
                                  </button>
                                  <button
                                    className="text-link"
                                    onClick={async () => {
                                      try {
                                        setModelPreview(rowFor(m.id));
                                      } catch (e) {
                                        fail(e);
                                      }
                                    }}
                                  >
                                    路由预览
                                  </button>
                                </div>
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                    {!models.length && (
                      <div className="empty compact-empty">
                        尚未关联对外模型，可在模型与报价中配置。
                      </div>
                    )}
                  </div>
                )}
              </section>
            );
          })}
          {!shown.length && (
            <section className="card empty">
              {busy ? "读取中…" : "暂无渠道，点击新增渠道开始配置。"}
            </section>
          )}
        </div>
      )}
      <section className="card management-table-card">
        {view === "table" && (
          <div className="table-scroll">
            <table className="channel-table">
              <thead>
                <tr>
                  <th>下游渠道</th>
                  <th>适配器 / 协议</th>
                  <th>Key / 模型</th>
                  <th>IP 请求头</th>
                  <th>配置状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((ch) => (
                  <tr key={ch.id}>
                    <td>
                      <strong className="cell-title">
                        <Network size={15} />
                        {ch.name}
                      </strong>
                      <small className="cell-small">{ch.base_url}</small>
                    </td>
                    <td>
                      {ch.adapter}
                      <small className="cell-small">
                        {ch.protocols.map((p) => protocolNames[p]).join(" / ")}
                      </small>
                    </td>
                    <td>
                      {
                        draft.config.keys.filter((k) => k.channel_id === ch.id)
                          .length
                      }{" "}
                      Key /{" "}
                      {
                        draft.config.models.filter((m) =>
                          modelBindings(m).some((b) => b.channel_id === ch.id),
                        ).length
                      }{" "}
                      模型
                    </td>
                    <td>
                      {ch.ip_rewrite.enabled
                        ? `已开启 · ${Object.keys(ch.ip_rewrite.bindings).length} 个绑定`
                        : "未开启"}
                    </td>
                    <td>
                      <span className={`badge ${ch.enabled ? "" : "amber"}`}>
                        {ch.enabled ? "渠道开启" : "渠道关闭"}
                      </span>
                      <small className="cell-small">草稿，发布后生效</small>
                    </td>
                    <td>
                      <div className="row-actions">
                        <button
                          className="text-link"
                          aria-label="Key 池"
                          onClick={() => setKeyChannel(ch.id)}
                        >
                          Key 池
                        </button>
                        <button
                          className="text-link"
                          onClick={() => setEditor(ch)}
                        >
                          配置
                          <Pencil size={12} />
                        </button>
                        <button
                          className="text-link"
                          disabled={busy}
                          onClick={() => void toggle(ch)}
                        >
                          {ch.enabled ? "关闭" : "开启"}
                        </button>
                        <button
                          className="text-link"
                          disabled={busy}
                          onClick={() => setDiscovery(ch)}
                        >
                          模型发现
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!shown.length && (
              <div className="empty compact-empty">
                {busy ? "读取中…" : "暂无渠道，点击新增渠道开始配置。"}
              </div>
            )}
          </div>
        )}
        <div className="table-pagination">
          <span>共 {draft.config.channels.length} 个渠道 · 每页最多50个</span>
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
      {modelEdit && (
        <ModelEditor
          draft={draft}
          row={modelEdit === "new" ? undefined : modelEdit}
          initialChannel={modelChannel}
          channels={draft.config.channels}
          revision={draft.revision}
          credential={credential}
          onClose={() => setModelEdit(null)}
          onSave={async (next) => {
            onDraft(next);
            setModelEdit(null);
          }}
          onError={fail}
        />
      )}
      {modelPreview && (
        <RoutePreview
          row={modelPreview}
          channels={draft.config.channels}
          onClose={() => setModelPreview(null)}
        />
      )}
      {discovery && (
        <DiscoveryModal
          credential={credential}
          draft={draft}
          channel={discovery}
          onClose={() => setDiscovery(null)}
          onError={fail}
        />
      )}
      {editor && (
        <ChannelEditor
          {...props}
          row={editor === "new" ? undefined : editor}
          revision={page?.draft_revision ?? draft.revision}
          onSave={saved}
          onClose={() => setEditor(null)}
          onError={fail}
        />
      )}
    </>
  );
}
const timeoutNames: Record<keyof Timeouts, string> = {
  connect_seconds: "连接超时",
  first_response_seconds: "首个有效响应",
  stream_idle_seconds: "流式无数据",
  total_seconds: "请求总时长",
};
function ChannelEditor({
  row,
  revision,
  credential,
  draft,
  onSave,
  onClose,
  onError,
}: ManagementProps & {
  row?: Channel;
  revision: number;
  onSave: (d: Draft) => Promise<void>;
  onClose: () => void;
  onError: (e: unknown) => void;
}) {
  const [name, setName] = useState(row?.name || ""),
    [adapter, setAdapter] = useState(row?.adapter || "newapi"),
    [url, setURL] = useState(row?.base_url || ""),
    [enabled, setEnabled] = useState(row?.enabled ?? true),
    [protocols, setProtocols] = useState<Protocol[]>(
      row?.protocols || ["openai_chat"],
    );
  const [tab, setTab] = useState("basic"),
    [mode, setMode] = useState(row?.attempt_policy?.mode || "inherit"),
    [attempts, setAttempts] = useState(row?.attempt_policy?.max_attempts || 3),
    [timeouts, setTimeouts] = useState<TimeoutOverrides>(row?.timeouts || {}),
    [maxSeconds, setMaxSeconds] = useState<number | null>(null);
  const [headerText, setHeaderText] = useState(
      Object.entries(row?.header_set || {})
        .map(([k, v]) => `${k}: ${v}`)
        .join("\n"),
    ),
    [removeText, setRemoveText] = useState(
      (row?.header_remove || []).join("\n"),
    ),
    [ipEnabled, setIPEnabled] = useState(row?.ip_rewrite.enabled || false),
    [ipHeaders, setIPHeaders] = useState(
      row?.ip_rewrite.headers.length
        ? row.ip_rewrite.headers
        : ["X-Real-IP", "X-Forwarded-For"],
    ),
    [addresses, setAddresses] = useState(row?.ip_rewrite.addresses || []),
    [ipText, setIPText] = useState(""),
    [rebind, setRebind] = useState<string[]>([]);
  const [errorRules, setErrorRules] = useState(row?.error_rules || []);
  const [ruleEditing, setRuleEditing] = useState(false);
  const [quotaRules, setQuotaRules] = useState(row?.quota_rules || []);
  const [quotaMode, setQuotaMode] = useState(
      row?.quota_error_response
        ? row.quota_error_response.enabled
          ? "custom"
          : "disabled"
        : "inherit",
    ),
    [quotaMessage, setQuotaMessage] = useState(
      row?.quota_error_response?.message || "",
    ),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const keys = draft.config.keys.filter((k) => k.channel_id === row?.id);
  useEffect(() => {
    let active = true;
    get<{ max_request_duration_seconds: number }>("capabilities", credential)
      .then((r) => {
        if (active) setMaxSeconds(r.max_request_duration_seconds);
      })
      .catch((e) => {
        if (active) {
          setError(managementError(e));
          onError(e);
        }
      });
    return () => {
      active = false;
    };
  }, [credential]);
  function appendIPs() {
    const values = ipText.split(/[\s,，]+/).filter(Boolean);
    setAddresses([...new Set([...addresses, ...values])]);
    setIPText("");
    setError("");
  }
  async function fileIPs(file?: File) {
    if (!file) return;
    if (file.size > 1 << 20) {
      setError("IP文件不能超过1MiB。");
      return;
    }
    try {
      const text = await file.text();
      setAddresses((current) => [
        ...new Set([...current, ...text.split(/[\s,，]+/).filter(Boolean)]),
      ]);
      setError("");
    } catch {
      setError("读取IP文件失败。");
    }
  }
  async function save() {
    if (ruleEditing) return;
    setError("");
    let headers: Record<string, string> = {};
    try {
      for (const line of headerText.split("\n").filter((l) => l.trim())) {
        const i = line.indexOf(":");
        if (i < 1) throw Error("请求头请按“名称: 值”逐行填写。");
        const key = line.slice(0, i).trim();
        if (
          Object.keys(headers).some(
            (k) => k.toLowerCase() === key.toLowerCase(),
          )
        )
          throw Error("请求头名称重复，大小写不区分。");
        headers[key] = line.slice(i + 1).trim();
      }
    } catch (e) {
      setError(managementError(e));
      setTab("headers");
      return;
    }
    if (ipText.trim()) {
      setError("请先将粘贴的IP加入地址池，或清空输入。");
      setTab("headers");
      return;
    }
    const ip: IPInput = {
      enabled: ipEnabled,
      headers: ipHeaders,
      addresses,
      rebind_keys: rebind,
    };
    const body: ChannelWrite = {
      draft_revision: revision,
      name,
      adapter,
      base_url: url,
      enabled,
      protocols,
      timeouts,
      header_set: headers,
      header_remove: removeText.split(/[\s,，]+/).filter(Boolean),
      ip_rewrite: ip,
      error_rules: errorRules,
      quota_rules: quotaRules,
      ...(mode === "inherit"
        ? {}
        : {
            attempt_policy:
              mode === "all"
                ? { mode: "all" }
                : { mode: "limited", max_attempts: attempts },
          }),
      ...(quotaMode === "inherit"
        ? {}
        : {
            quota_error_response: {
              enabled: quotaMode === "custom",
              message: quotaMessage,
            },
          }),
    };
    setBusy(true);
    try {
      await onSave(
        await send<Draft>(
          row ? `channels/${row.id}` : "channels",
          credential,
          row ? "PATCH" : "POST",
          body,
        ),
      );
    } catch (e) {
      setError(managementError(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  async function remove() {
    if (
      !row ||
      !window.confirm(
        `从草稿删除渠道“${row.name}”？已有模型或Key引用时不能删除。${draftConversationImpact}`,
      )
    )
      return;
    setBusy(true);
    try {
      await onSave(
        await send<Draft>(`channels/${row.id}`, credential, "DELETE", {
          draft_revision: revision,
        }),
      );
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
      title={row ? "配置下游渠道" : "新增下游渠道"}
      subtitle="配置、请求头与IP操作暂存，保存草稿并统一发布后生效。"
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="tabs channel-tabs">
        {[
          ["basic", "基本配置"],
          ["routing", "调度策略"],
          ["headers", "请求头与 IP"],
          ["error", "错误响应"],
        ].map(([id, label]) => (
          <button
            key={id}
            disabled={ruleEditing}
            className={tab === id ? "active" : ""}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="dialog-body">
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {tab === "basic" && (
          <>
            <h3>下游连接</h3>
            <label>
              渠道名称
              <input
                aria-label="渠道名称"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
            <div className="form-grid">
              <label>
                下游适配器
                <select
                  aria-label="下游适配器"
                  value={adapter}
                  onChange={(e) =>
                    setAdapter(e.target.value as Channel["adapter"])
                  }
                >
                  <option value="newapi">NewAPI</option>
                  <option value="sub2api">Sub2API</option>
                  <option value="openai_compatible">OpenAI 兼容</option>
                </select>
              </label>
              <label>
                Base URL
                <input
                  aria-label="Base URL"
                  placeholder="https://api.example.com"
                  value={url}
                  onChange={(e) => setURL(e.target.value)}
                />
              </label>
            </div>
            <p className="hint">
              使用下游提供的HTTP或HTTPS地址，认证凭证通过Key池维护。
            </p>
            <h3>渠道协议能力</h3>
            <div className="protocol-checks">
              {Object.entries(protocolNames).map(([p, label]) => (
                <label key={p}>
                  <input
                    type="checkbox"
                    checked={protocols.includes(p as Protocol)}
                    onChange={(e) =>
                      setProtocols(
                        e.target.checked
                          ? [...protocols, p as Protocol]
                          : protocols.filter((v) => v !== p),
                      )
                    }
                  />
                  {label}
                </label>
              ))}
            </div>
            <label className="checkbox-label">
              <input
                type="checkbox"
                checked={enabled}
                onChange={(e) => {
                  if (
                    !e.target.checked &&
                    row &&
                    !window.confirm(draftConversationImpact)
                  )
                    return;
                  setEnabled(e.target.checked);
                }}
              />
              渠道开启（配置草稿）
            </label>
          </>
        )}
        {tab === "routing" && (
          <>
            <h3>兼容模式 · 欠费尝试策略</h3>
            <label>
              尝试数量
              <select
                aria-label="渠道尝试策略"
                value={mode}
                onChange={(e) => setMode(e.target.value as typeof mode)}
              >
                <option value="inherit">继承全局</option>
                <option value="limited">限制不同Key数量</option>
                <option value="all">尝试全部可用Key</option>
              </select>
            </label>
            {mode === "limited" && (
              <label>
                最多尝试Key数（含首次）
                <input
                  aria-label="渠道最多尝试Key数"
                  type="number"
                  min="1"
                  max="10000"
                  value={attempts}
                  onChange={(e) => setAttempts(Number(e.target.value))}
                />
              </label>
            )}
            <p className="hint">
              此处次数和总时长仅适用于“兼容原策略”的模型。新模式使用模型基本配置的预算；连接、首响应和流式无数据超时仍可在此覆盖。
            </p>
            <QuotaRulesEditor
              adapter={adapter}
              value={quotaRules}
              onChange={setQuotaRules}
            />
            <h3>阶段超时</h3>
            {(Object.keys(timeoutNames) as (keyof Timeouts)[]).map((key) => (
              <div className="timeout-row" key={key}>
                <label className="checkbox-label">
                  <input
                    type="checkbox"
                    aria-label={`${timeoutNames[key]}独立设置`}
                    checked={timeouts[key] != null}
                    onChange={(e) =>
                      setTimeouts((prev) => {
                        const next = { ...prev };
                        if (e.target.checked)
                          next[key] = draft.config.settings.timeouts[key];
                        else delete next[key];
                        return next;
                      })
                    }
                  />
                  {timeoutNames[key]}
                </label>
                {timeouts[key] != null ? (
                  <input
                    aria-label={`${timeoutNames[key]}秒数`}
                    type="number"
                    min="1"
                    max={maxSeconds ?? undefined}
                    value={timeouts[key] ?? ""}
                    onChange={(e) =>
                      setTimeouts({
                        ...timeouts,
                        [key]: Number(e.target.value),
                      })
                    }
                  />
                ) : (
                  <span className="hint">
                    继承全局 {draft.config.settings.timeouts[key]} 秒
                  </span>
                )}
              </div>
            ))}
            <p className="hint">
              服务端保护上限：
              {maxSeconds === null ? "读取中…" : `${maxSeconds}秒`}，逐项校验。
            </p>
          </>
        )}
        {tab === "headers" && (
          <>
            <h3>普通请求头规则</h3>
            <label>
              新增或覆盖（每行 名称: 值）
              <textarea
                aria-label="新增或覆盖请求头"
                rows={3}
                value={headerText}
                onChange={(e) => setHeaderText(e.target.value)}
              />
            </label>
            <label>
              删除普通请求头
              <textarea
                aria-label="删除请求头"
                rows={2}
                value={removeText}
                onChange={(e) => setRemoveText(e.target.value)}
              />
            </label>
            <p className="hint">
              认证、传输和IP字段由专用规则管理，不允许普通规则覆盖。
            </p>
            <h3>Key固定绑定IP</h3>
            <label className="checkbox-label">
              <input
                type="checkbox"
                aria-label="开启IP请求头替换"
                checked={ipEnabled}
                onChange={(e) => setIPEnabled(e.target.checked)}
              />
              开启IP请求头替换
            </label>
            <p className="hint">
              只改变请求头声明值，不改变真实出口IP。关闭仍保存绑定，IP不足的Key仍可转发。
            </p>
            <div className="protocol-checks">
              {[
                "X-Real-IP",
                "X-Forwarded-For",
                "CF-Connecting-IP",
                "True-Client-IP",
              ].map((h) => (
                <label key={h}>
                  <input
                    type="checkbox"
                    checked={ipHeaders.some(
                      (v) => v.toLowerCase() === h.toLowerCase(),
                    )}
                    onChange={(e) =>
                      setIPHeaders(
                        e.target.checked
                          ? [...ipHeaders, h]
                          : ipHeaders.filter(
                              (v) => v.toLowerCase() !== h.toLowerCase(),
                            ),
                      )
                    }
                  />
                  {h}
                </label>
              ))}
            </div>
            <label>
              粘贴IP地址
              <textarea
                aria-label="粘贴IP地址"
                rows={3}
                placeholder="每行一个IPv4或IPv6地址"
                value={ipText}
                onChange={(e) => setIPText(e.target.value)}
              />
            </label>
            <div className="row-actions">
              <button className="button" onClick={appendIPs}>
                加入地址池
              </button>
              <label className="button upload-label">
                <Upload size={14} />
                导入IP文本
                <input
                  type="file"
                  accept=".txt,text/plain"
                  aria-label="导入IP文本"
                  onChange={(e) => {
                    void fileIPs(e.target.files?.[0]);
                    e.target.value = "";
                  }}
                />
              </label>
            </div>
            <div className="ip-pool">
              {addresses.map((ip) => (
                <span className="ip-chip" key={ip}>
                  <code>{ip}</code>
                  <button
                    aria-label={`移除IP ${ip}`}
                    onClick={() =>
                      setAddresses(addresses.filter((v) => v !== ip))
                    }
                  >
                    ×
                  </button>
                </span>
              ))}
              {!addresses.length && <span className="hint">地址池为空</span>}
            </div>
            <h3>绑定明细（保存时自动分配首个可用地址）</h3>
            <button
              className="button"
              disabled={!keys.length}
              onClick={() => setRebind(keys.map((k) => k.id))}
            >
              暂存批量换绑
            </button>
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <th>Key</th>
                    <th>当前绑定</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {keys.map((k) => (
                    <tr key={k.id}>
                      <td>{k.name}</td>
                      <td>
                        {row?.ip_rewrite.bindings[k.id] || "未绑定"}
                        {rebind.includes(k.id) && (
                          <small className="cell-small">
                            已暂存，保存时换绑
                          </small>
                        )}
                      </td>
                      <td>
                        <button
                          className="text-link"
                          onClick={() =>
                            setRebind(
                              rebind.includes(k.id)
                                ? rebind.filter((v) => v !== k.id)
                                : [...rebind, k.id],
                            )
                          }
                        >
                          {rebind.includes(k.id) ? "取消换绑" : "暂存换绑"}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p className="hint">
              已有绑定不会因导入或重启改变；被绑定或旧版本引用的地址不能直接移除。取消当前编辑不会保存IP或换绑。
            </p>
          </>
        )}
        {tab === "error" && (
          <>
            <h3>欠费响应覆盖</h3>
            <label>
              响应方式
              <select
                aria-label="渠道欠费响应方式"
                value={quotaMode}
                onChange={(e) => setQuotaMode(e.target.value)}
              >
                <option value="inherit">继承全局</option>
                <option value="custom">使用本渠道消息</option>
                <option value="disabled">关闭本渠道欠费覆盖</option>
              </select>
            </label>
            {quotaMode === "custom" && (
              <label>
                自定义消息
                <textarea
                  aria-label="渠道欠费消息"
                  rows={3}
                  value={quotaMessage}
                  onChange={(e) => setQuotaMessage(e.target.value)}
                />
              </label>
            )}
            <ErrorRulesEditor
              credential={credential}
              rules={errorRules}
              onChange={setErrorRules}
              globalRules={draft.config.settings.error_rules}
              channels={draft.config.channels}
              scope="channel"
              quotaOverride={
                quotaMode === "inherit"
                  ? null
                  : { enabled: quotaMode === "custom", message: quotaMessage }
              }
              onEditingChange={setRuleEditing}
            />
          </>
        )}
      </div>
      <div className="dialog-footer">
        {row && (
          <button
            className="text-link danger"
            disabled={busy}
            onClick={() => void remove()}
          >
            <Trash2 size={14} />
            删除渠道
          </button>
        )}
        <button className="button" disabled={busy} onClick={onClose}>
          取消
        </button>
        <button
          className="primary"
          disabled={busy || maxSeconds === null || ruleEditing}
          onClick={() => void save()}
        >
          保存渠道草稿
        </button>
      </div>
    </Modal>
  );
}
