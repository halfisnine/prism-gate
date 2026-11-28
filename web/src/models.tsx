import { useEffect, useRef, useState } from "react";
import {
  ModelRoutingPolicy,
  defaultRoutingPolicy,
  draftConversationImpact,
  responsesRestriction,
} from "./routing-policy";
import {
  Plus,
  Pencil,
  Play,
  Zap,
  Sparkles,
  CheckCheck,
  Trash2,
  Network,
  ChevronDown,
  ChevronRight,
  Search,
  Info,
  GitFork,
  Layers3,
  Compass,
  SlidersHorizontal,
  CircleDot,
  Eye,
} from "lucide-react";
import { modelBindings, bindingShare } from "./model-bindings";
import { CatalogPreview, DiscoveryModal, TargetProbeModal } from "./tools";
import { ApiError, get, send } from "./api";
import type {
  BatchPriceRequest,
  BatchPriceResult,
  Channel,
  Draft,
  ModelRow,
  LogOverview,
  Model,
  ModelChannel,
  RoutingStrategy,
  ModelPage,
  ModelWrite,
  Price,
  PriceInput,
  PricePatch,
  Protocol,
  TargetRoute,
} from "./contracts";
import {
  Modal,
  PageActions,
  moneyFields,
  requestField,
  priceLabels,
  checkMoney,
  validMoney,
} from "./ui";

const protocolNames: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat",
  openai_responses: "Responses",
  anthropic_messages: "Claude Messages",
  gemini: "Gemini",
};
type Props = {
  credential: string;
  draft: Draft;
  onDraft: (d: Draft) => void;
  onUnauthorized: () => void;
  onDirtyChange: (dirty: boolean) => void;
};
type Edit = {
  billing_type?: Price["billing_type"];
  values: Record<string, string | null>;
  free_confirmed?: boolean;
};
const priceValue = (p: Price, field: string) =>
  p[field as keyof Price] as string | null;
function errorText(e: unknown) {
  if (e instanceof ApiError && e.status === 409)
    return "草稿已被其他操作修改，输入已保留。请放弃当前修改并刷新后重试。";
  return e instanceof Error ? e.message : "请求失败，请重试。";
}
export function ModelsWorkspace({
  credential,
  draft,
  onDraft,
  onUnauthorized,
  onDirtyChange,
}: Props) {
  const [page, setPage] = useState<ModelPage | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [view, setView] = useState("models");
  const [expandedPrices, setExpandedPrices] = useState<Record<string, boolean>>(
    {},
  );
  const [discovery, setDiscovery] = useState<Channel | null>(null);
  const [overview, setOverview] = useState<LogOverview | null>(null);
  useEffect(() => {
    let live = true;
    get<LogOverview>("overview", credential)
      .then((v) => {
        if (live) setOverview(v);
      })
      .catch(() => {
        if (live) setOverview(null);
      });
    return () => {
      live = false;
    };
  }, [credential, draft.revision]);
  const [matrix, setMatrix] = useState(false);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [channel, setChannel] = useState(""),
    [query, setQuery] = useState(""),
    [billing, setBilling] = useState("all");
  const [edits, setEdits] = useState<Record<string, Edit>>({}),
    [selected, setSelected] = useState<Record<string, ModelRow>>({});
  const [editing, setEditing] = useState<ModelRow | "new" | null>(null),
    [preview, setPreview] = useState<ModelRow | null>(null),
    [batch, setBatch] = useState(false),
    [syncPreview, setSyncPreview] = useState(false);
  const [cursors, setCursors] = useState<string[]>([""]),
    [position, setPosition] = useState(0);
  const requestSeq = useRef(0),
    dirty = Object.keys(edits).length > 0;
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(errorText(e));
  }
  async function load(cursor = "") {
    const seq = ++requestSeq.current;
    setBusy(true);
    try {
      const q = new URLSearchParams({
        limit: "50",
        channel_id: channel,
        query,
      });
      if (cursor) q.set("cursor", cursor);
      const data = await get<ModelPage>(`models?${q}`, credential);
      if (seq === requestSeq.current) setPage(data);
    } catch (e) {
      if (seq === requestSeq.current) fail(e);
    } finally {
      if (seq === requestSeq.current) setBusy(false);
    }
  }
  useEffect(() => {
    if (dirty) {
      setError("草稿已刷新，当前未保存输入仍保留；保存前请确认版本。");
      return;
    }
    const timer = setTimeout(() => {
      setCursors([""]);
      setPosition(0);
      void load();
    }, 100);
    return () => clearTimeout(timer);
  }, [channel, query, draft.revision]);
  useEffect(
    () => () => {
      requestSeq.current++;
    },
    [],
  );
  useEffect(() => {
    onDirtyChange(dirty || !!editing || batch);
    return () => onDirtyChange(false);
  }, [dirty, !!editing, batch, onDirtyChange]);
  useEffect(() => {
    if (!dirty) return;
    const guard = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [dirty]);
  function guard(action: () => void) {
    if (dirty) {
      setError("请先保存或放弃行内未保存的报价，再进行此操作。");
      return;
    }
    setError("");
    action();
  }
  function edit(row: ModelRow, patch: Partial<Edit>) {
    setEdits((prev) => {
      const current = prev[row.id] || { values: {} };
      return {
        ...prev,
        [row.id]: {
          ...current,
          ...patch,
          values: { ...current.values, ...patch.values },
        },
      };
    });
  }
  async function saveRows() {
    if (!page) return;
    setError("");
    for (const e of Object.values(edits)) {
      const invalid = checkMoney(e.values);
      if (invalid) {
        setError(invalid);
        return;
      }
    }
    const items: PricePatch[] = Object.entries(edits).map(([model_id, e]) => ({
      model_id,
      values: Object.fromEntries(
        Object.entries(e.values).map(([k, v]) => [k, v === "" ? null : v]),
      ),
      ...(e.billing_type ? { billing_type: e.billing_type } : {}),
      ...(e.free_confirmed === undefined
        ? {}
        : { free_confirmed: e.free_confirmed }),
    }));
    setBusy(true);
    try {
      const next = await send<Draft>("prices", credential, "PATCH", {
        draft_revision: page.draft_revision,
        items,
      });
      setEdits({});
      setSelected({});
      onDraft(next);
      await load();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  async function saved(next?: Draft) {
    setEditing(null);
    setBatch(false);
    setSelected({});
    onDraft(next ?? (await get<Draft>("draft", credential)));
    await load();
  }
  const shown = (page?.items || []).filter(
    (r) => billing === "all" || r.price.billing_type === billing,
  );
  const selectedRows = Object.values(selected);
  const [discoveryChoice, setDiscoveryChoice] = useState(false);
  const [choiceChannel, setChoiceChannel] = useState("");
  const [selectedChannels, setSelectedChannels] = useState<
    Record<string, boolean>
  >({});
  const [mappingChoice, setMappingChoice] = useState<Channel | null>(null);
  const requestChannel = (id: string) =>
    overview?.channels.find((c) => c.id === id);
  const availableText = (ch: Channel) => {
    const stats = requestChannel(ch.id);
    if (!ch.enabled) return "渠道关闭";
    if (!overview?.key_pool_known || !stats) return "Key 状态未知";
    return `${stats.available} / ${stats.keys} Key 可用`;
  };
  const visibleChannels = draft.config.channels.filter(
    (ch) =>
      (!channel || channel === ch.id) &&
      (!query ||
        ch.name.toLowerCase().includes(query.toLowerCase()) ||
        shown.some((m) =>
          modelBindings(m).some((b) => b.channel_id === ch.id),
        )),
  );
  return (
    <div className="pricing-page model-design-page">
      <div className="model-design-banner">
        <Info size={17} />
        <span>
          <strong>架构升级提示：</strong>模型与渠道采用 <b>N:M 级联拓扑</b>
          。对外统一定价，支持在多渠道与内部目标模型间配置<b>轮询</b>或
          <b>按权重</b>负载分流。<small>版本草稿 · 保存后统一发布</small>
        </span>
        <div>
          <button
            className="button"
            disabled={!draft.config.channels.length}
            onClick={() => guard(() => setDiscoveryChoice(true))}
          >
            <Compass size={14} />
            下游模型发现
          </button>
          <a className="model-release-link" href="#releases">
            查看草稿并发布
          </a>
        </div>
      </div>
      {error && (
        <div role="alert" className="error">
          {error}
        </div>
      )}
      <section className="pricing-card model-design-workspace">
        <div className="pricing-workspace-toolbar">
          <div className="segmented model-view-switch">
            <button
              className={view === "models" ? "active" : ""}
              onClick={() => guard(() => setView("models"))}
            >
              <GitFork size={15} />
              按对外模型透视 <span>{page?.total ?? 0}</span>
            </button>
            <button
              className={view === "channels" ? "active" : ""}
              onClick={() => guard(() => setView("channels"))}
            >
              <Network size={15} />
              按渠道聚合巡检 <span>{draft.config.channels.length}</span>
            </button>
          </div>
          <div className="model-toolbar-right">
            <label className="model-search">
              <Search size={15} />
              <input
                aria-label="搜索模型"
                placeholder="搜索对外模型、渠道、下游目标…"
                value={query}
                onChange={(e) => guard(() => setQuery(e.target.value))}
              />
            </label>
            <select
              aria-label="选择渠道"
              value={channel}
              onChange={(e) =>
                guard(() => {
                  setChannel(e.target.value);
                  setSelected({});
                })
              }
            >
              <option value="">
                全部渠道 ({draft.config.channels.length})
              </option>
              {draft.config.channels.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
            <button
              className="button model-matrix-button"
              onClick={() => guard(() => setMatrix(true))}
            >
              <Network size={15} />
              拓扑矩阵
            </button>
            <button
              className="primary"
              aria-label="新增模型"
              disabled={!draft.config.channels.length || busy}
              onClick={() =>
                guard(() =>
                  setEditing(
                    selectedRows.length === 1 ? selectedRows[0] : "new",
                  ),
                )
              }
            >
              <SlidersHorizontal size={15} />
              编辑模型与多渠道路由
            </button>
            <details className="model-more-actions">
              <summary>更多操作</summary>
              <div>
                <button
                  className="button"
                  disabled={busy}
                  onClick={() =>
                    guard(() => {
                      void get<Draft>("draft", credential)
                        .then((next) => {
                          onDraft(next);
                          void load();
                        })
                        .catch(fail);
                    })
                  }
                >
                  刷新
                </button>
                <button
                  className="button"
                  onClick={() => guard(() => setSyncPreview(true))}
                >
                  同步预览
                </button>
                <button
                  className="button"
                  disabled={!selectedRows.length || busy}
                  onClick={() => guard(() => setBatch(true))}
                >
                  批量定价{" "}
                  <span className="selected-counter">
                    {selectedRows.length}
                  </span>
                </button>
                <select
                  aria-label="计费方式筛选"
                  value={billing}
                  onChange={(e) => guard(() => setBilling(e.target.value))}
                >
                  <option value="all">全部计费方式</option>
                  <option value="token">按 Token</option>
                  <option value="request">按次</option>
                </select>
              </div>
            </details>
          </div>
        </div>
        {view === "models" && (
          <div className="table-scroll model-summary-scroll">
            <table className="pricing-workbench-table model-summary-table">
              <thead>
                <tr>
                  <th className="check-cell">
                    <input
                      type="checkbox"
                      aria-label="选择本页模型"
                      checked={
                        shown.length > 0 && shown.every((r) => !!selected[r.id])
                      }
                      onChange={(e) =>
                        setSelected((prev) => {
                          const next = { ...prev };
                          for (const r of shown)
                            if (e.target.checked) next[r.id] = r;
                            else delete next[r.id];
                          return next;
                        })
                      }
                    />
                  </th>
                  <th>对外公开模型 (PUBLIC ID)</th>
                  <th>计费方式 / 基准定价 (USD)</th>
                  <th>
                    下游渠道分发 &amp; 映射目标模型拓扑{" "}
                    <code>Channel → Target Model</code>
                  </th>
                  <th>综合运行状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((row) => {
                  const e = edits[row.id],
                    mode = e?.billing_type || row.price.billing_type,
                    bindings = modelBindings(row);
                  return (
                    <tr key={row.id} className={e ? "price-row-dirty" : ""}>
                      <td className="check-cell">
                        <input
                          type="checkbox"
                          aria-label={`选择报价模型 ${row.public_name}`}
                          checked={!!selected[row.id]}
                          onChange={(event) =>
                            setSelected((prev) => {
                              const next = { ...prev };
                              if (event.target.checked) next[row.id] = row;
                              else delete next[row.id];
                              return next;
                            })
                          }
                        />
                      </td>
                      <td>
                        <div className="pricing-model-title">
                          <span className="model-title-icon">
                            <Sparkles size={17} />
                          </span>
                          <div>
                            <strong>{row.public_name}</strong>
                            <span
                              className={`model-state-label ${e || !row.published ? "is-draft" : ""}`}
                            >
                              {e
                                ? "未保存"
                                : row.published
                                  ? "已发布"
                                  : "待发草稿"}
                            </span>
                            <small>
                              {row.display_name ? `${row.display_name} · ` : ""}
                              {bindings.length} 渠道{" "}
                              {bindings.flatMap((b) => b.routes).length} 目标{" "}
                              <span className="model-route-tally">
                                ·{" "}
                                {
                                  bindings
                                    .filter((b) => b.enabled)
                                    .flatMap((b) => b.routes)
                                    .filter((r) => r.enabled).length
                                }{" "}
                                / {bindings.flatMap((b) => b.routes).length}{" "}
                                启用
                              </span>
                            </small>
                          </div>
                        </div>
                      </td>
                      <td>
                        <button
                          className="model-price-summary"
                          aria-label={`编辑报价 ${row.public_name}`}
                          aria-expanded={!!expandedPrices[row.id]}
                          onClick={() =>
                            setExpandedPrices((v) => ({
                              ...v,
                              [row.id]: !v[row.id],
                            }))
                          }
                        >
                          <span>{mode === "token" ? "按 Token" : "按次"}</span>
                          {mode === "token" ? (
                            <>
                              入 $
                              {e?.values.input_usd_per_million ??
                                row.price.input_usd_per_million ??
                                "—"}{" "}
                              / 出 $
                              {e?.values.output_usd_per_million ??
                                row.price.output_usd_per_million ??
                                "—"}
                            </>
                          ) : (
                            <>
                              $
                              {e?.values.usd_per_request ??
                                row.price.usd_per_request ??
                                "—"}{" "}
                              / 次
                            </>
                          )}
                        </button>
                        {expandedPrices[row.id] && (
                          <div className="model-inline-price-editor">
                            <select
                              aria-label={`${row.public_name} 计费方式`}
                              value={mode}
                              onChange={(event) =>
                                edit(row, {
                                  billing_type: event.target
                                    .value as Price["billing_type"],
                                })
                              }
                            >
                              <option value="token">按 Token</option>
                              <option value="request">按次</option>
                            </select>
                            <div
                              className={
                                mode === "token"
                                  ? "inline-token-prices"
                                  : "inline-call-price"
                              }
                            >
                              {(mode === "token"
                                ? moneyFields
                                : [requestField]
                              ).map((f) => (
                                <label className="inline-price" key={f}>
                                  <span>{priceLabels[f]}</span>
                                  <input
                                    aria-label={`${row.public_name} ${priceLabels[f]}报价`}
                                    inputMode="decimal"
                                    placeholder="未配置"
                                    value={
                                      e?.values[f] !== undefined
                                        ? (e.values[f] ?? "")
                                        : (priceValue(row.price, f) ?? "")
                                    }
                                    onChange={(event) =>
                                      edit(row, {
                                        values: { [f]: event.target.value },
                                      })
                                    }
                                  />
                                </label>
                              ))}
                            </div>
                            <small>
                              USD / {mode === "token" ? "百万 Token" : "次"} ·
                              保存草稿后发布
                            </small>
                          </div>
                        )}
                      </td>
                      <td>
                        <div className="workbench-route-summary">
                          {bindings.map((b, i) => (
                            <span
                              key={b.channel_id}
                              className={`model-topology-chip tone-${i % 4}`}
                              title={`按 ${protocolNames[row.protocols[0]]} 的配置比例，非实时流量；故障切换时实际比例可能变化`}
                            >
                              <b>
                                {draft.config.channels.find(
                                  (c) => c.id === b.channel_id,
                                )?.name ?? b.channel_id}
                              </b>{" "}
                              (
                              {bindingShare(
                                row,
                                b.channel_id,
                                draft.config.channels,
                              ).toFixed(1)}
                              %) → {b.routes.filter((r) => r.enabled).length}{" "}
                              目标{!b.enabled ? " · 已关闭" : ""}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="model-health-cell">
                        <span className="model-health-text">
                          {row.published ? "● 活动配置已发布" : "草稿 · 待发布"}
                        </span>
                        <small>
                          {row.publish_errors.length
                            ? "需检查报价"
                            : !overview?.key_pool_known
                              ? "Key 状态未知"
                              : `${bindings.filter((b) => b.enabled && requestChannel(b.channel_id)?.available).length} / ${bindings.length} 渠道 Key 确认可用`}
                        </small>
                      </td>
                      <td>
                        <div className="pricing-row-actions">
                          <button
                            className="model-icon-action"
                            aria-label="路由预览"
                            title="路由预览"
                            onClick={() => setPreview(row)}
                          >
                            <Eye size={16} />
                          </button>
                          <button
                            className="model-icon-action"
                            aria-label="编辑"
                            title="编辑模型与多渠道路由"
                            onClick={() => guard(() => setEditing(row))}
                          >
                            <Pencil size={16} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {!shown.length && (
              <div className="empty">
                {busy
                  ? "读取中…"
                  : draft.config.channels.length
                    ? "暂无模型，可手工新增目标模型和报价。"
                    : "请先配置渠道，再新增模型映射。"}
              </div>
            )}
          </div>
        )}
        {view === "channels" && (
          <div className="model-channel-groups model-channel-inspection">
            <div className="inspection-columns">
              <span>渠道标识 / 接口地址 (CHANNEL &amp; BASE URL)</span>
              <span>KEY 池状态 / 协议</span>
              <span>已映射对外模型 (PUBLIC MODELS) 及配置分配比</span>
              <span>渠道运行统计</span>
              <span>操作</span>
            </div>
            {visibleChannels.map((ch, i) => {
              const models = shown.filter((m) =>
                  modelBindings(m).some((b) => b.channel_id === ch.id),
                ),
                stats = requestChannel(ch.id);
              return (
                <section
                  className={`channel-group inspection-channel tone-${i % 4}`}
                  key={ch.id}
                >
                  <div className="inspection-channel-head">
                    <div className="inspection-channel-identity">
                      <input
                        type="checkbox"
                        aria-label={`选择巡检渠道 ${ch.name}`}
                        checked={!!selectedChannels[ch.id]}
                        onChange={(e) =>
                          setSelectedChannels((v) => ({
                            ...v,
                            [ch.id]: e.target.checked,
                          }))
                        }
                      />
                      <button
                        className="group-toggle"
                        aria-label={`展开模型渠道 ${ch.name}`}
                        aria-expanded={!collapsed[ch.id]}
                        onClick={() =>
                          setCollapsed((v) => ({ ...v, [ch.id]: !v[ch.id] }))
                        }
                      >
                        {collapsed[ch.id] ? (
                          <ChevronRight size={16} />
                        ) : (
                          <ChevronDown size={16} />
                        )}
                      </button>
                      <span className="channel-icon">
                        <Network size={18} />
                      </span>
                      <div>
                        <strong>{ch.name}</strong>
                        <span className="inspection-adapter">{ch.adapter}</span>
                        <code>{ch.base_url}</code>
                      </div>
                    </div>
                    <div className="inspection-key-status">
                      <button
                        className="text-link"
                        onClick={() => {
                          window.location.hash = "channels";
                        }}
                      >
                        ● Key: {availableText(ch)}
                      </button>
                      <small>
                        {ch.protocols.map((p) => protocolNames[p]).join(" / ")}
                      </small>
                    </div>
                    <div className="inspection-model-chips">
                      {models.map((m) => (
                        <span key={m.id}>
                          <b>{m.public_name}</b>
                          <strong>
                            {bindingShare(
                              m,
                              ch.id,
                              draft.config.channels,
                            ).toFixed(1)}
                            % 配置比例
                          </strong>
                        </span>
                      ))}
                      {!models.length && <small>本页无关联模型</small>}
                    </div>
                    <div className="inspection-health">
                      <strong>
                        {!ch.enabled
                          ? "渠道关闭"
                          : stats?.requests
                            ? `${((stats.success / stats.requests) * 100).toFixed(2)}% 成功`
                            : "暂无请求统计"}
                      </strong>
                      <small>
                        {stats?.known_first
                          ? `平均首响应 ${Math.round(stats.first_response_ms / stats.known_first)} ms`
                          : "非在线探测"}
                      </small>
                    </div>
                    <div className="inspection-actions">
                      <button
                        className="model-icon-action"
                        aria-label={`发现渠道模型 ${ch.name}`}
                        title="下游模型发现"
                        onClick={() => setDiscovery(ch)}
                      >
                        <Compass size={17} />
                      </button>
                      <button
                        className="model-icon-action"
                        aria-label={`编排渠道 ${ch.name}`}
                        title="选择要编排的对外模型"
                        onClick={() => guard(() => setMappingChoice(ch))}
                      >
                        <Pencil size={17} />
                      </button>
                    </div>
                  </div>
                  <div
                    className="inspection-channel-detail"
                    hidden={!!collapsed[ch.id]}
                  >
                    <div className="inspection-detail-heading">
                      <strong>
                        该渠道承载的 {models.length} 个对外公开模型分发拓扑{" "}
                        <span>支持【轮询】与【按权重】双重分流</span>
                      </strong>
                      <button
                        className="text-link"
                        onClick={() => setDiscovery(ch)}
                      >
                        <Compass size={14} />
                        从下游发现选择拉取
                      </button>
                      <button
                        className="text-link"
                        onClick={() => guard(() => setMappingChoice(ch))}
                      >
                        <SlidersHorizontal size={14} />
                        调整模型路由策略
                      </button>
                    </div>
                    <div className="inspection-model-grid">
                      {models.map((m) => {
                        const b = modelBindings(m).find(
                          (b) => b.channel_id === ch.id,
                        )!;
                        const enabled = b.routes.filter((r) => r.enabled),
                          total = enabled.reduce(
                            (n, r) =>
                              n +
                              (b.routing_strategy === "weighted"
                                ? r.weight
                                : 1),
                            0,
                          );
                        return (
                          <article key={m.id} className="inspection-model-card">
                            <header>
                              <strong>
                                <GitFork size={15} />
                                对外: {m.public_name}{" "}
                                <small>
                                  {b.routing_strategy === "weighted"
                                    ? "调度：按权重"
                                    : "调度：轮询"}
                                </small>
                              </strong>
                              <span>
                                渠道承担{" "}
                                {bindingShare(
                                  m,
                                  ch.id,
                                  draft.config.channels,
                                ).toFixed(1)}
                                % 配置比例
                              </span>
                              <button
                                className="model-icon-action"
                                aria-label="编辑模型与路由"
                                title="编辑模型与路由"
                                onClick={() => guard(() => setEditing(m))}
                              >
                                <Pencil size={14} />
                              </button>
                            </header>
                            {b.routes.map((r, j) => (
                              <div
                                className="inspection-target"
                                key={r.target_route_id}
                              >
                                <code>
                                  ↳ 下游目标 {j + 1}: {r.downstream_name}
                                </code>
                                <strong>
                                  {!r.enabled
                                    ? "已关闭"
                                    : `权重 ${b.routing_strategy === "weighted" ? r.weight : 1} (${(total ? ((b.routing_strategy === "weighted" ? r.weight : 1) / total) * 100 : 0).toFixed(1)}% 内部)`}
                                </strong>
                              </div>
                            ))}
                          </article>
                        );
                      })}
                    </div>
                  </div>
                </section>
              );
            })}
            <p className="inspection-scope-note">
              显示当前模型分页的关联；百分比按{" "}
              {protocolNames[shown[0]?.protocols[0] ?? "openai_chat"]}{" "}
              配置计算，故障切换时实际份额可能变化。统计为本实例近24小时记录，无在线探测。
            </p>
          </div>
        )}
        <div className="model-workspace-footer">
          <div className={`pricing-save-bar ${dirty ? "is-dirty" : "is-idle"}`}>
            <div>
              <span>
                已选择{" "}
                <strong>
                  {view === "channels"
                    ? Object.values(selectedChannels).filter(Boolean).length
                    : selectedRows.length}
                </strong>{" "}
                个{view === "channels" ? "渠道" : "模型"}
                {view === "models" &&
                selectedRows.some((r) => !shown.some((s) => s.id === r.id))
                  ? `（筛选外 ${selectedRows.filter((r) => !shown.some((s) => s.id === r.id)).length} 个）`
                  : ""}{" "}
                · 当前共 {draft.config.channels.length} 个渠道 /{" "}
                {page?.total ?? 0} 个模型
              </span>
              <span>未保存修改：{Object.keys(edits).length} 个模型</span>
            </div>
            <div>
              <button
                className="button"
                disabled={!dirty || busy}
                onClick={() => {
                  setEdits({});
                  setError("");
                  void load();
                }}
              >
                放弃修改
              </button>
              <button
                className="primary"
                disabled={!dirty || busy}
                onClick={() => void saveRows()}
              >
                <CheckCheck size={14} />
                检查并保存草稿
              </button>
            </div>
          </div>
          <div className="table-pagination">
            <span>
              第 {position + 1} 页 · 共 {page?.total ?? 0} 个模型
            </span>
            <button
              className="button"
              disabled={position === 0 || busy}
              onClick={() =>
                guard(() => {
                  setPosition(position - 1);
                  void load(cursors[position - 1]);
                })
              }
            >
              上一页
            </button>
            <span>
              {position + 1} /{" "}
              {Math.max(
                cursors.length,
                position + 1 + (page?.next_cursor ? 1 : 0),
              )}
              {page?.next_cursor ? "+" : ""}
            </span>
            <button
              className="button"
              disabled={!page?.next_cursor || busy}
              onClick={() =>
                guard(() => {
                  const next = page!.next_cursor!;
                  setCursors([...cursors.slice(0, position + 1), next]);
                  setPosition(position + 1);
                  void load(next);
                })
              }
            >
              下一页
            </button>
          </div>
        </div>
      </section>
      {discoveryChoice && (
        <Modal
          title="选择下游模型发现渠道"
          onClose={() => setDiscoveryChoice(false)}
        >
          <div className="dialog-body">
            <label>
              选择渠道
              <select
                aria-label="发现模型的渠道"
                value={choiceChannel || draft.config.channels[0]?.id || ""}
                onChange={(e) => setChoiceChannel(e.target.value)}
              >
                {draft.config.channels.map((c) => (
                  <option value={c.id} key={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <div className="dialog-footer">
            <button
              className="button"
              onClick={() => setDiscoveryChoice(false)}
            >
              取消
            </button>
            <button
              className="primary"
              onClick={() => {
                setDiscovery(
                  draft.config.channels.find(
                    (c) =>
                      c.id === (choiceChannel || draft.config.channels[0]?.id),
                  ) ?? null,
                );
                setDiscoveryChoice(false);
              }}
            >
              进入模型发现
            </button>
          </div>
        </Modal>
      )}
      {discovery && (
        <DiscoveryModal
          channel={discovery}
          draft={draft}
          credential={credential}
          onClose={() => setDiscovery(null)}
          onError={fail}
        />
      )}
      {mappingChoice && (
        <Modal
          title="选择要编排的对外模型"
          subtitle={mappingChoice.name}
          onClose={() => setMappingChoice(null)}
        >
          <div className="dialog-body mapping-choices">
            {shown
              .filter((m) =>
                modelBindings(m).some((b) => b.channel_id === mappingChoice.id),
              )
              .map((m) => (
                <button
                  className="button"
                  key={m.id}
                  onClick={() => {
                    setEditing(m);
                    setMappingChoice(null);
                  }}
                >
                  {m.public_name}
                  <Pencil size={14} />
                </button>
              ))}
            <button
              className="button"
              onClick={() => {
                setEditing("new");
                setMappingChoice(null);
              }}
            >
              <Plus size={14} />
              新增模型
            </button>
            <p className="hint">
              按当前分页展示关联，保存修改到草稿后统一发布。
            </p>
          </div>
        </Modal>
      )}
      {editing && (
        <ModelEditor
          row={editing === "new" ? undefined : editing}
          draft={draft}
          channels={draft.config.channels}
          revision={page?.draft_revision ?? draft.revision}
          credential={credential}
          onClose={() => setEditing(null)}
          onSave={saved}
          onError={fail}
        />
      )}
      {matrix && (
        <TopologyMatrix draft={draft} onClose={() => setMatrix(false)} />
      )}
      {syncPreview && (
        <CatalogPreview
          credential={credential}
          onClose={() => setSyncPreview(false)}
          onError={fail}
        />
      )}
      {preview && (
        <RoutePreview
          row={preview}
          channels={draft.config.channels}
          onClose={() => setPreview(null)}
        />
      )}
      {batch && page && (
        <BatchPrices
          rows={selectedRows}
          revision={page.draft_revision}
          credential={credential}
          onClose={() => setBatch(false)}
          onSave={() => saved()}
          onError={fail}
        />
      )}
    </div>
  );
}
const emptyPrice = (): PriceInput => ({
  billing_type: "token",
  input_usd_per_million: null,
  output_usd_per_million: null,
  cache_read_usd_per_million: null,
  cache_write_usd_per_million: null,
  usd_per_request: null,
  free_confirmed: false,
});
export type EditableModel = Model & { price: Price };
export function ModelEditor({
  draft,
  row,
  channels,
  revision,
  credential,
  onClose,
  onSave,
  onError,
  initialChannel,
}: {
  initialChannel?: string;
  draft: Draft;
  row?: EditableModel;
  channels: Channel[];
  revision: number;
  credential: string;
  onClose: () => void;
  onSave: (d: Draft) => Promise<void>;
  onError: (e: unknown) => void;
}) {
  const [routingPolicy, setRoutingPolicy] = useState(() =>
    row?.routing_policy
      ? structuredClone(row.routing_policy)
      : defaultRoutingPolicy(),
  );
  const [maxSeconds, setMaxSeconds] = useState<number | null>(null);
  useEffect(() => {
    let active = true;
    get<{ max_request_duration_seconds: number }>("capabilities", credential)
      .then((c) => {
        if (active) setMaxSeconds(c.max_request_duration_seconds);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [credential]);
  const [displayName, setDisplayName] = useState(row?.display_name || "");
  const [name, setName] = useState(row?.public_name || "");
  const [bindings, setBindings] = useState<ModelChannel[]>(
    row
      ? modelBindings(row).map((b) => ({
          ...b,
          routes: b.routes.map((r) => ({ ...r })),
        }))
      : [
          {
            association_id: "",
            channel_id: initialChannel || channels[0]?.id || "",
            enabled: true,
            weight: 1,
            routing_strategy: "round_robin",
            routes: [
              {
                target_route_id: "",
                downstream_name: "",
                enabled: true,
                weight: 1,
              },
            ],
          },
        ],
  );
  const [active, setActive] = useState(0);
  const [protocols, setProtocols] = useState<Protocol[]>(
    row?.protocols ??
      (
        channels.find((c) => c.id === initialChannel) ?? channels[0]
      )?.protocols.slice(0, 1) ??
      [],
  );
  const [channelStrategy, setChannelStrategy] = useState<RoutingStrategy>(
    row?.channel_strategy ?? "round_robin",
  );
  const [price, setPrice] = useState<PriceInput>(
      row ? { ...row.price } : emptyPrice(),
    ),
    [discovering, setDiscovering] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  // Only editable price fields are sent; model_id is not accepted in the price input.
  function priceInput(): PriceInput {
    return {
      billing_type: price.billing_type,
      input_usd_per_million: price.input_usd_per_million,
      output_usd_per_million: price.output_usd_per_million,
      cache_read_usd_per_million: price.cache_read_usd_per_million,
      cache_write_usd_per_million: price.cache_write_usd_per_million,
      usd_per_request: price.usd_per_request,
      free_confirmed: price.free_confirmed,
    };
  }
  async function save() {
    setError("");
    const invalid = checkMoney(
      Object.fromEntries(
        [...moneyFields, requestField].map((f) => [
          f,
          price[f as keyof PriceInput] as string | null,
        ]),
      ),
    );
    if (invalid) {
      setError(invalid);
      return;
    }
    if (
      !name.trim() ||
      !protocols.length ||
      !bindings.length ||
      !bindings.some((b) => b.enabled) ||
      bindings.some(
        (b) =>
          !b.channel_id ||
          !b.routes.length ||
          !b.routes.some((r) => r.enabled) ||
          !Number.isSafeInteger(b.weight) ||
          b.weight < 1 ||
          b.routes.some(
            (r) =>
              !r.downstream_name.trim() ||
              !Number.isSafeInteger(r.weight) ||
              r.weight < 1,
          ),
      )
    ) {
      setError(
        "请填写模型名、协议和目标路由；至少启用一个目标，权重须为正整数。",
      );
      return;
    }
    const body: ModelWrite = {
      draft_revision: revision,
      public_name: name.trim(),
      display_name: displayName.trim(),
      channel_id: "",
      routes: [],
      protocols,
      channel_strategy: channelStrategy,
      routing_policy: routingPolicy,
      channel_bindings: bindings.map((b) => ({
        ...b,
        routes: b.routes.map((r) => ({
          ...r,
          downstream_name: r.downstream_name.trim(),
        })),
      })),
      price: priceInput(),
    };
    setBusy(true);
    try {
      const d = await send<Draft>(
        row ? `models/${row.id}` : "models",
        credential,
        row ? "PATCH" : "POST",
        body,
      );
      await onSave(d);
    } catch (e) {
      setError(errorText(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  async function remove() {
    if (
      !row ||
      !window.confirm(
        `从草稿删除模型“${row.public_name}”及其报价？${draftConversationImpact}`,
      )
    )
      return;
    setBusy(true);
    try {
      await onSave(
        await send<Draft>(`models/${row.id}`, credential, "DELETE", {
          draft_revision: revision,
        }),
      );
    } catch (e) {
      setError(errorText(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  const [previewOpen, setPreviewOpen] = useState(false);
  const [targetProbe, setTargetProbe] = useState<{
    channel: Channel;
    model: string;
  } | null>(null);
  const current = bindings[active];
  const selectedChannel = channels.find((c) => c.id === current?.channel_id);
  const updateBinding = (index: number, patch: Partial<ModelChannel>) =>
    setBindings((prev) =>
      prev.map((b, i) => (i === index ? { ...b, ...patch } : b)),
    );
  const previewModel: EditableModel = {
    routing_policy: routingPolicy,
    id: row?.id ?? "draft-preview",
    public_name: name,
    channel_id: "",
    routes: [],
    protocols,
    channel_strategy: channelStrategy,
    channel_bindings: bindings,
    price: { ...price, model_id: row?.id ?? "draft-preview" },
  };
  return (
    <Modal
      className="model-composer-dialog"
      heading={
        <span className="composer-heading">
          <span className="composer-heading-icon">
            <GitFork size={23} />
          </span>
          <span>编辑模型与多渠道路由编排</span>
          <b>草稿模式</b>
        </span>
      }
      title={row ? "编辑模型与报价" : "新增模型映射"}
      subtitle="统一对外计费口径，支持在渠道内对下游目标配置按权重或轮询调度。"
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
        <div className="composer-identity model-editor-identity">
          <label>
            对外公开模型标识（Model ID）
            <input
              aria-label="对外模型名称"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label>
            显示友好别名
            <input
              aria-label="显示友好别名"
              placeholder="可选，用于后台展示"
              maxLength={80}
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
            />
          </label>
          <div className="protocol-checks">
            <span className="protocol-label">上游支持协议（可多选）</span>
            {(Object.keys(protocolNames) as Protocol[]).map((p) => (
              <label key={p}>
                <input
                  type="checkbox"
                  checked={protocols.includes(p)}
                  onChange={(e) =>
                    setProtocols(
                      e.target.checked
                        ? [...protocols, p]
                        : protocols.filter((v) => v !== p),
                    )
                  }
                />
                {protocolNames[p]}
              </label>
            ))}
          </div>
        </div>
        {protocols.includes("openai_responses") && (
          <p
            role="note"
            className="responses-restriction composer-responses-note"
          >
            {responsesRestriction}
          </p>
        )}
        <div className="composer-section-heading">
          <span className="composer-mark">
            <GitFork size={23} />
          </span>
          <div>
            <h3>
              下游渠道分发与目标模型编排{" "}
              <span className="composer-tag">两级分流架构</span>
            </h3>
            <p>
              第一级决定流量打向哪个渠道；第二级在渠道内将请求派发至下游目标模型
            </p>
          </div>
          <button className="button" onClick={() => setPreviewOpen(true)}>
            <CircleDot size={15} />
            路由分配预览
          </button>
        </div>
        <section id="composer-routes">
          <div className="editor-strategy-bar">
            <strong className="channel-level-title">
              <span>第一级</span> 跨渠道调度策略{" "}
              <small>(Channel-level Routing)</small>
            </strong>
            <div
              className="segmented composer-main-strategy"
              role="group"
              aria-label="渠道调度策略"
            >
              {(
                [
                  ["weighted", "按权重分流 (Weight-based)"],
                  ["round_robin", "轮询 (Round-Robin)"],
                ] as const
              ).map(([v, label]) => (
                <button
                  key={v}
                  aria-pressed={channelStrategy === v}
                  className={channelStrategy === v ? "active" : ""}
                  onClick={() => setChannelStrategy(v)}
                >
                  {label}
                </button>
              ))}
            </div>
            <div className="composer-distribution">
              <Info size={16} />
              <span>
                {channelStrategy === "weighted"
                  ? "按权重分流：为每个挂载渠道配置固定权重，按权重比例分发。"
                  : "轮询分流：符合所选协议的启用渠道均等分配。"}
              </span>
              <strong>
                当前比例：
                {bindings
                  .map(
                    (b) =>
                      `${bindingShare(previewModel, b.channel_id, channels).toFixed(0)}% (${channels.find((c) => c.id === b.channel_id)?.name ?? "未选"})`,
                  )
                  .join(" : ")}
              </strong>
            </div>
          </div>
          <div className="binding-cards">
            {bindings.map((binding, index) => {
              const ch = channels.find((c) => c.id === binding.channel_id);
              const total = binding.routes
                .filter((r) => r.enabled)
                .reduce(
                  (n, r) =>
                    n +
                    (binding.routing_strategy === "weighted" ? r.weight : 1),
                  0,
                );
              const share = bindingShare(
                previewModel,
                binding.channel_id,
                channels,
              );
              const patch = (v: Partial<ModelChannel>) =>
                updateBinding(index, v);
              return (
                <section
                  className={`binding-card tone-${index % 4} ${binding.routes.length === 1 ? "single-target-binding" : ""}`}
                  key={index}
                  aria-label={`渠道关联 ${ch?.name ?? index + 1}`}
                >
                  <div className="binding-card-head">
                    <Layers3 className="binding-grip" size={19} />
                    <span className={`channel-status-dot tone-${index % 4}`} />
                    <strong className="binding-channel-number">
                      渠道 {index + 1}:
                    </strong>
                    <label className="compact-field">
                      <select
                        aria-label={`绑定渠道${index + 1}`}
                        value={binding.channel_id}
                        onChange={(e) =>
                          patch({
                            channel_id: e.target.value,
                            association_id: "",
                            routes: binding.routes.map((r) => ({
                              ...r,
                              target_route_id: "",
                            })),
                          })
                        }
                      >
                        {channels
                          .filter(
                            (c) =>
                              c.id === binding.channel_id ||
                              !bindings.some((b) => b.channel_id === c.id),
                          )
                          .map((c) => (
                            <option value={c.id} key={c.id}>
                              {c.name}
                            </option>
                          ))}
                      </select>
                    </label>
                    <span className="badge green">{share.toFixed(1)}%</span>
                    <label className="compact-field">
                      第一级分配权重：
                      <input
                        aria-label={`渠道关联权重${index + 1}`}
                        className="weight-input"
                        type="number"
                        min="1"
                        max="1000000"
                        disabled={channelStrategy !== "weighted"}
                        value={binding.weight}
                        onChange={(e) =>
                          patch({ weight: Number(e.target.value) })
                        }
                      />
                    </label>
                    <div className="binding-internal-strategy">
                      <strong>第二级内部调度</strong>
                      <div className="segmented">
                        {[
                          ["round_robin", "轮询"],
                          ["weighted", "按权重"],
                        ].map(([v, label]) => (
                          <button
                            key={v}
                            aria-pressed={binding.routing_strategy === v}
                            className={
                              binding.routing_strategy === v ? "active" : ""
                            }
                            onClick={() =>
                              patch({ routing_strategy: v as RoutingStrategy })
                            }
                          >
                            {label}
                          </button>
                        ))}
                      </div>
                    </div>
                    <label className="checkbox-label">
                      <input
                        aria-label={`关联渠道启用${index + 1}`}
                        type="checkbox"
                        checked={binding.enabled}
                        onChange={(e) => {
                          if (
                            !e.target.checked &&
                            row &&
                            !window.confirm(draftConversationImpact)
                          )
                            return;
                          patch({ enabled: e.target.checked });
                        }}
                      />
                      启用
                    </label>
                    <button
                      className="text-link danger"
                      disabled={bindings.length < 2}
                      onClick={() => {
                        if (
                          row &&
                          binding.association_id &&
                          !window.confirm(draftConversationImpact)
                        )
                          return;
                        setBindings((prev) =>
                          prev.filter((_, i) => i !== index),
                        );
                        setDiscovering(false);
                      }}
                    >
                      移除关联
                    </button>
                  </div>
                  <div className="binding-target-controls">
                    <span className="hint">
                      <Info size={15} />
                      <span>
                        {binding.routing_strategy === "weighted"
                          ? "按权重分流：为每个启用的目标模型设置权重，实时计算预期分配比例。"
                          : "轮询分流：启用的目标均等分配，忽略权重。"}
                      </span>
                      <b className="target-total">
                        当前总权重：{total} →{" "}
                        {binding.routes
                          .map(
                            (r) =>
                              `${(r.enabled && total ? ((binding.routing_strategy === "weighted" ? r.weight : 1) / total) * 100 : 0).toFixed(0)}%`,
                          )
                          .join(" / ")}
                      </b>
                    </span>
                  </div>
                  <div className="table-scroll">
                    <table className="binding-target-table">
                      <thead>
                        <tr>
                          <th>启用</th>
                          <th>下游目标模型</th>
                          <th>内部调度权重</th>
                          <th>预期比例</th>
                          <th>操作</th>
                        </tr>
                      </thead>
                      <tbody>
                        {binding.routes.map((route, j) => (
                          <tr key={j}>
                            <td>
                              <input
                                type="checkbox"
                                aria-label={`渠道${index + 1}路由${j + 1}启用`}
                                checked={route.enabled}
                                onChange={(e) => {
                                  if (
                                    !e.target.checked &&
                                    row &&
                                    route.target_route_id &&
                                    !window.confirm(draftConversationImpact)
                                  )
                                    return;
                                  patch({
                                    routes: binding.routes.map((r, k) =>
                                      k === j
                                        ? { ...r, enabled: e.target.checked }
                                        : r,
                                    ),
                                  });
                                }}
                              />
                            </td>
                            <td>
                              <input
                                aria-label={`渠道${index + 1}目标模型${j + 1}`}
                                placeholder="填写下游模型名称"
                                value={route.downstream_name}
                                onChange={(e) =>
                                  patch({
                                    routes: binding.routes.map((r, k) =>
                                      k === j
                                        ? {
                                            ...r,
                                            downstream_name: e.target.value,
                                          }
                                        : r,
                                    ),
                                  })
                                }
                              />
                            </td>
                            <td>
                              <input
                                type="number"
                                min="1"
                                max="1000000"
                                className="weight-input"
                                aria-label={`渠道${index + 1}路由${j + 1}权重`}
                                disabled={
                                  binding.routing_strategy !== "weighted"
                                }
                                value={route.weight}
                                onChange={(e) =>
                                  patch({
                                    routes: binding.routes.map((r, k) =>
                                      k === j
                                        ? {
                                            ...r,
                                            weight: Number(e.target.value),
                                          }
                                        : r,
                                    ),
                                  })
                                }
                              />
                            </td>
                            <td>
                              <b className="target-share">
                                {(route.enabled && total
                                  ? ((binding.routing_strategy === "weighted"
                                      ? route.weight
                                      : 1) /
                                      total) *
                                    100
                                  : 0
                                ).toFixed(1)}
                                %
                              </b>
                            </td>
                            <td className="target-row-actions">
                              <button
                                className="text-link target-probe-button"
                                aria-label={`拨测 渠道${index + 1}目标模型${j + 1}`}
                                disabled={!ch || !route.downstream_name.trim()}
                                onClick={() =>
                                  ch &&
                                  setTargetProbe({
                                    channel: ch,
                                    model: route.downstream_name.trim(),
                                  })
                                }
                              >
                                <Zap size={14} /> 拨测
                              </button>
                              <button
                                className="text-link danger"
                                aria-label={`移除 渠道${index + 1}目标模型${j + 1}`}
                                title="移除目标"
                                onClick={() => {
                                  if (
                                    row &&
                                    route.target_route_id &&
                                    !window.confirm(draftConversationImpact)
                                  )
                                    return;
                                  patch({
                                    routes: binding.routes.filter(
                                      (_, k) => k !== j,
                                    ),
                                  });
                                }}
                              >
                                <Trash2 size={15} />
                              </button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <div className="binding-add-actions">
                    <button
                      className="button"
                      onClick={() =>
                        patch({
                          routes: [
                            ...binding.routes,
                            {
                              target_route_id: "",
                              downstream_name: "",
                              weight: 1,
                              enabled: true,
                            },
                          ],
                        })
                      }
                    >
                      <Plus size={13} />
                      添加目标模型
                    </button>
                    <button
                      className="button discovery-target-button"
                      disabled={!ch}
                      onClick={() => {
                        setActive(index);
                        setDiscovering(true);
                      }}
                    >
                      <Compass size={15} /> 从下游发现选择
                    </button>
                  </div>
                </section>
              );
            })}
          </div>
          <button
            className="add-association"
            disabled={bindings.length >= channels.length}
            onClick={() => {
              const next = channels.find(
                (c) => !bindings.some((b) => b.channel_id === c.id),
              );
              if (next)
                setBindings([
                  ...bindings,
                  {
                    association_id: "",
                    channel_id: next.id,
                    enabled: true,
                    weight: 1,
                    routing_strategy: "round_robin",
                    routes: [
                      {
                        target_route_id: "",
                        downstream_name: "",
                        enabled: true,
                        weight: 1,
                      },
                    ],
                  },
                ]);
            }}
          >
            <Plus size={16} />
            关联另一个渠道
          </button>
          {discovering && selectedChannel && (
            <DiscoveryModal
              channel={selectedChannel}
              draft={draft}
              credential={credential}
              onClose={() => setDiscovering(false)}
              onError={onError}
              onSelect={(items) => {
                const existing = current.routes.filter((r) =>
                  r.downstream_name.trim(),
                );
                const added = items
                  .filter(
                    (m) => !existing.some((r) => r.downstream_name === m.name),
                  )
                  .map((m) => ({
                    target_route_id: "",
                    downstream_name: m.name,
                    enabled: true,
                    weight: 1,
                  }));
                if (existing.length + added.length > 128) {
                  setError("目标路由最多128条，请减少选择。");
                  return;
                }
                updateBinding(active, { routes: [...existing, ...added] });
                setDiscovering(false);
              }}
            />
          )}
          {targetProbe && (
            <TargetProbeModal
              channel={targetProbe.channel}
              model={targetProbe.model}
              protocol={protocols.find((p) =>
                targetProbe.channel.protocols.includes(p),
              )}
              draft={draft}
              credential={credential}
              onClose={() => setTargetProbe(null)}
              onError={onError}
            />
          )}
          {previewOpen && (
            <RoutePreview
              row={previewModel}
              channels={channels}
              onClose={() => setPreviewOpen(false)}
            />
          )}
        </section>
        <section className="composer-pricing" id="composer-pricing">
          <h3>
            统一对外报价 <small>USD / 百万 Token · 按次 USD / 次</small>
          </h3>
          <label>
            计费方式
            <select
              aria-label="模型计费方式"
              value={price.billing_type}
              onChange={(e) =>
                setPrice({
                  ...price,
                  billing_type: e.target.value as Price["billing_type"],
                })
              }
            >
              <option value="token">按 Token（USD / 百万 Token）</option>
              <option value="request">按次（USD / 次）</option>
            </select>
          </label>
          <div className="form-grid">
            {(price.billing_type === "token"
              ? moneyFields
              : [requestField]
            ).map((f) => (
              <label key={f}>
                {priceLabels[f]}报价
                <input
                  aria-label={`模型${priceLabels[f]}报价`}
                  inputMode="decimal"
                  placeholder="未配置"
                  value={(price[f as keyof PriceInput] as string | null) ?? ""}
                  onChange={(e) =>
                    setPrice({
                      ...price,
                      [f]: e.target.value === "" ? null : e.target.value,
                    })
                  }
                />
              </label>
            ))}
          </div>
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={price.free_confirmed}
              onChange={(e) =>
                setPrice({ ...price, free_confirmed: e.target.checked })
              }
            />
            明确确认为免费报价（仅适用于所有适用价格为0）
          </label>
          <p className="hint">
            未填写的价格保持未配置，发布前需补齐。输入价为0且其他价格非0时无法发布。
          </p>
        </section>
        <ModelRoutingPolicy
          value={routingPolicy}
          onChange={setRoutingPolicy}
          responses={false}
          maxSeconds={maxSeconds}
        />
      </div>
      <div className="dialog-footer">
        {row && (
          <button
            className="text-link danger"
            disabled={busy}
            onClick={() => void remove()}
          >
            <Trash2 size={14} />
            删除模型
          </button>
        )}
        <button className="button" disabled={busy} onClick={onClose}>
          取消
        </button>
        <button className="primary" disabled={busy} onClick={() => void save()}>
          保存模型草稿
        </button>
      </div>
    </Modal>
  );
}
export function RoutePreview({
  row,
  channels,
  onClose,
}: {
  row: EditableModel;
  channels: Channel[];
  onClose: () => void;
}) {
  const [protocol, setProtocol] = useState<Protocol>(row.protocols[0]);
  const bindings = modelBindings(row);
  const eligible = (b: ModelChannel) =>
    b.enabled &&
    !!channels.find(
      (c) =>
        c.id === b.channel_id && c.enabled && c.protocols.includes(protocol),
    );
  const channelWeight = (b: ModelChannel) =>
    row.channel_strategy === "weighted" ? b.weight : 1;
  const total = bindings
    .filter(eligible)
    .reduce((n, b) => n + channelWeight(b), 0);
  return (
    <Modal
      title="路由分配预览"
      subtitle="当前草稿的理论分配比例；不调用下游，也不是实时调度结果。"
      onClose={onClose}
    >
      <div className="dialog-body">
        <label className="compact-field">
          请求协议
          <select
            aria-label="预览协议"
            value={protocol}
            onChange={(e) => setProtocol(e.target.value as Protocol)}
          >
            {row.protocols.map((p) => (
              <option value={p} key={p}>
                {protocolNames[p]}
              </option>
            ))}
          </select>
        </label>
        <p>
          {row.public_name} · 渠道
          {row.channel_strategy === "weighted" ? "按权重" : "轮询"}
        </p>
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>渠道 / 渠道份额</th>
                <th>目标模型</th>
                <th>状态</th>
                <th>权重</th>
                <th>预期比例</th>
              </tr>
            </thead>
            <tbody>
              {bindings.flatMap((b) => {
                const share =
                  eligible(b) && total ? channelWeight(b) / total : 0;
                const targetTotal = b.routes
                  .filter((r) => r.enabled)
                  .reduce(
                    (n, r) =>
                      n + (b.routing_strategy === "weighted" ? r.weight : 1),
                    0,
                  );
                return b.routes.map((r) => (
                  <tr key={r.target_route_id}>
                    <td>
                      {channels.find((c) => c.id === b.channel_id)?.name ??
                        b.channel_id}{" "}
                      · {(share * 100).toFixed(1)}%
                    </td>
                    <td>{r.downstream_name}</td>
                    <td>
                      {eligible(b) && r.enabled ? "启用" : "关闭或协议不匹配"}
                    </td>
                    <td>{r.weight}</td>
                    <td>
                      {(
                        share *
                        (r.enabled && targetTotal
                          ? (b.routing_strategy === "weighted" ? r.weight : 1) /
                            targetTotal
                          : 0) *
                        100
                      ).toFixed(1)}
                      %
                    </td>
                  </tr>
                ));
              })}
            </tbody>
          </table>
        </div>
        <p className="hint">
          渠道内目标共用该渠道 Key
          池；全部渠道共用对外报价。没有跨渠道失败重放。
        </p>
      </div>
      <div className="dialog-footer">
        <button className="button" onClick={onClose}>
          关闭
        </button>
      </div>
    </Modal>
  );
}

function BatchPrices({
  rows,
  revision,
  credential,
  onClose,
  onSave,
  onError,
}: {
  rows: ModelRow[];
  revision: number;
  credential: string;
  onClose: () => void;
  onSave: () => Promise<void>;
  onError: (e: unknown) => void;
}) {
  const [ids, setIDs] = useState(rows.map((r) => r.id)),
    [field, setField] = useState<string>(
      rows.every((r) => r.price.billing_type === "request")
        ? requestField
        : moneyFields[1],
    ),
    [operation, setOperation] = useState("up"),
    [value, setValue] = useState("20"),
    [confirm, setConfirm] = useState(false);
  const [result, setResult] = useState<BatchPriceResult | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const seq = useRef(0);
  function invalidate() {
    seq.current++;
    setResult(null);
    setError("");
  }
  useEffect(
    () => () => {
      seq.current++;
    },
    [],
  );
  const fields = field === "all" ? [...moneyFields] : [field],
    unit = field === requestField ? "USD / 次" : "USD / 百万 Token";
  const body: BatchPriceRequest = {
    draft_revision: revision,
    model_ids: ids,
    fields,
    operation,
    value,
    confirm_free: confirm,
  };
  async function preview() {
    setError("");
    if (!ids.length || !validMoney(value)) {
      setError("请选择模型，并填写有效的非负十进制数（最多9位小数）。");
      return;
    }
    setBusy(true);
    const current = ++seq.current;
    try {
      const out = await send<BatchPriceResult>(
        "prices/preview",
        credential,
        "POST",
        body,
      );
      if (current === seq.current) setResult(out);
    } catch (e) {
      if (current === seq.current) {
        setError(errorText(e));
        onError(e);
      }
    } finally {
      setBusy(false);
    }
  }
  async function save() {
    if (!result || result.no_changes) return;
    setBusy(true);
    try {
      await send<BatchPriceResult>("prices/apply", credential, "POST", body);
      await onSave();
    } catch (e) {
      setError(errorText(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  const verb: Record<string, string> = {
    up: "上调百分比",
    down: "下调百分比",
    set: "统一设价",
    add: "加固定金额",
    multiply: "乘以倍数",
  };
  const example = result?.items
    .flatMap((i) => i.changes.map((c) => ({ name: i.public_name, ...c })))
    .find((c) => !c.skipped);
  return (
    <Modal
      title="批量定价"
      subtitle={`只调整从报价表中勾选的${rows.length}个模型，基于当前草稿报价。`}
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body batch-pricing">
        <div className="batch-basis">
          <strong>调整的是对上游的报价</strong>
          <span className="badge">基于草稿 {revision}</span>
        </div>
        <div className="form-grid three">
          <label>
            调整哪项报价
            <select
              aria-label="调整哪项报价"
              value={field}
              disabled={busy}
              onChange={(e) => {
                invalidate();
                setField(e.target.value);
              }}
            >
              {moneyFields.map((f) => (
                <option key={f} value={f}>
                  {priceLabels[f]}报价
                </option>
              ))}
              <option value="all">全部四项 Token 报价</option>
              <option value={requestField}>按次报价</option>
            </select>
          </label>
          <label>
            怎么调整
            <select
              aria-label="怎么调整"
              value={operation}
              disabled={busy}
              onChange={(e) => {
                invalidate();
                setOperation(e.target.value);
              }}
            >
              {Object.entries(verb).map(([v, label]) => (
                <option key={v} value={v}>
                  {label}
                </option>
              ))}
            </select>
          </label>
          <label>
            {operation === "up" || operation === "down"
              ? "幅度（%）"
              : operation === "multiply"
                ? "倍数"
                : `金额（${unit}）`}
            <input
              aria-label="批量数值"
              inputMode="decimal"
              value={value}
              disabled={busy}
              onChange={(e) => {
                invalidate();
                setValue(e.target.value);
              }}
            />
          </label>
        </div>
        <label className="checkbox-label">
          <input
            type="checkbox"
            checked={confirm}
            disabled={busy}
            onChange={(e) => {
              invalidate();
              setConfirm(e.target.checked);
            }}
          />
          对本次产生的全0报价明确确认为免费
        </label>
        <p className="hint">
          单位：{unit}
          。未配置的值只有“统一设价”才会填写；其余操作跳过。按次与Token模型互不混用。
        </p>
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {example && (
          <div className="batch-explanation">
            算例：{example.name} · {priceLabels[example.field]}{" "}
            {example.before ?? "未配置"} → {example.after ?? "未配置"}（
            {verb[operation]} {value}
            {operation === "up" || operation === "down" ? "%" : ""}），变动{" "}
            {example.difference}
          </div>
        )}
        <div className="table-scroll">
          <table className="batch-preview-table">
            <thead>
              <tr>
                <th>选择 / 模型</th>
                <th>报价项</th>
                <th>原价</th>
                <th>新价</th>
                <th>变动</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const item = result?.items.find((i) => i.model_id === row.id);
                return (
                  <tr key={row.id}>
                    <td>
                      <label className="checkbox-label">
                        <input
                          type="checkbox"
                          aria-label={`批量选择 ${row.public_name}`}
                          checked={ids.includes(row.id)}
                          disabled={busy}
                          onChange={(e) => {
                            invalidate();
                            setIDs(
                              e.target.checked
                                ? [...ids, row.id]
                                : ids.filter((id) => id !== row.id),
                            );
                          }}
                        />
                        {row.public_name}
                      </label>
                    </td>
                    {item && !item.skipped ? (
                      <>
                        <td>
                          {item.changes.map((c) => (
                            <div key={c.field}>
                              {priceLabels[c.field]}
                              {c.skipped ? "（未配置，跳过）" : ""}
                            </div>
                          ))}
                        </td>
                        <td>
                          {item.changes.map((c) => (
                            <div key={c.field}>{c.before ?? "未配置"}</div>
                          ))}
                        </td>
                        <td>
                          {item.changes.map((c) => (
                            <div key={c.field}>{c.after ?? "未配置"}</div>
                          ))}
                        </td>
                        <td>
                          {item.changes.map((c) => (
                            <div key={c.field}>{c.difference}</div>
                          ))}
                        </td>
                      </>
                    ) : (
                      <td colSpan={4}>
                        {!ids.includes(row.id)
                          ? "未选择，不修改"
                          : item?.skipped
                            ? "计费方式不适用，不修改"
                            : "点击预览查看逐项原价、新价和变动"}
                      </td>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        {result && (
          <p className="hint">
            {result.no_changes
              ? "没有实际修改，不会创建新草稿版本。"
              : `将修改${result.changed_models}个模型的${result.changed_fields}个价格项。`}
          </p>
        )}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          取消
        </button>
        <button
          className="button"
          disabled={busy}
          onClick={() => void preview()}
        >
          计算预览
        </button>
        <button
          className="primary"
          disabled={busy || !result || result.no_changes}
          onClick={() => void save()}
        >
          保存批量草稿
        </button>
      </div>
    </Modal>
  );
}

function TopologyMatrix({
  draft,
  onClose,
}: {
  draft: Draft;
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  const [rowPage, setRowPage] = useState(0);
  const [columnPage, setColumnPage] = useState(0);
  const [protocol, setProtocol] = useState<Protocol>("openai_chat");
  const models = draft.config.models.filter((m) =>
    m.public_name.toLowerCase().includes(query.toLowerCase()),
  );
  const channels = draft.config.channels.slice(
    columnPage * 12,
    columnPage * 12 + 12,
  );
  return (
    <Modal
      title="模型与渠道拓扑矩阵"
      subtitle="当前草稿 · 按所选协议计算理论渠道份额，不调用下游"
      onClose={onClose}
    >
      <div className="dialog-body topology-matrix">
        <div className="table-toolbar">
          <input
            aria-label="矩阵搜索模型"
            placeholder="搜索对外模型"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setRowPage(0);
            }}
          />
          <select
            aria-label="矩阵请求协议"
            value={protocol}
            onChange={(e) => setProtocol(e.target.value as Protocol)}
          >
            {Object.entries(protocolNames).map(([v, n]) => (
              <option key={v} value={v}>
                {n}
              </option>
            ))}
          </select>
          <span className="hint">每页最多25模型 × 12渠道</span>
        </div>
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>对外模型</th>
                {channels.map((c) => (
                  <th key={c.id}>{c.name}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {models.slice(rowPage * 25, rowPage * 25 + 25).map((m) => (
                <tr key={m.id}>
                  <th>{m.public_name}</th>
                  {channels.map((c) => {
                    const b = modelBindings(m).find(
                      (v) => v.channel_id === c.id,
                    );
                    return (
                      <td key={c.id}>
                        {b ? (
                          <>
                            <span
                              className={`badge ${b.enabled ? "green" : "amber"}`}
                            >
                              {bindingShare(
                                m,
                                c.id,
                                draft.config.channels,
                                protocol,
                              ).toFixed(1)}
                              %
                            </span>
                            <small className="cell-small">
                              {b.routes.filter((r) => r.enabled).length}/
                              {b.routes.length} 目标
                            </small>
                          </>
                        ) : (
                          <span className="hint">—</span>
                        )}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {!models.length && <p className="empty">没有符合条件的模型。</p>}
        <div className="matrix-pagination">
          <span>
            模型 {rowPage * 25 + 1}–
            {Math.min((rowPage + 1) * 25, models.length)} / {models.length}
          </span>
          <button
            className="button"
            disabled={!rowPage}
            onClick={() => setRowPage((v) => v - 1)}
          >
            上一页模型
          </button>
          <button
            className="button"
            disabled={(rowPage + 1) * 25 >= models.length}
            onClick={() => setRowPage((v) => v + 1)}
          >
            下一页模型
          </button>
          <span>
            渠道 {columnPage * 12 + 1}–
            {Math.min((columnPage + 1) * 12, draft.config.channels.length)}
          </span>
          <button
            className="button"
            disabled={!columnPage}
            onClick={() => setColumnPage((v) => v - 1)}
          >
            上一组渠道
          </button>
          <button
            className="button"
            disabled={(columnPage + 1) * 12 >= draft.config.channels.length}
            onClick={() => setColumnPage((v) => v + 1)}
          >
            下一组渠道
          </button>
        </div>
      </div>
      <div className="dialog-footer">
        <button className="button" onClick={onClose}>
          关闭
        </button>
      </div>
    </Modal>
  );
}
