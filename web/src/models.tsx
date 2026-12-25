import {TargetQualityProvider,TargetQuality} from "./channel-quality";
import {ModelBatchRenameModal} from "./model-batch-rename";
import { AddPriceField, PriceFieldVisibility, type PriceField } from "./optional-price-fields";
import {durationPrice} from './cache-write';
import { ModelPricingWorkbench, repricingHint } from "./model-pricing-workbench";
import { BatchMappingModal } from "./batch-mapping";
import { QuoteMode, TieredFields, formalFromInput, inputFromFormal, tierError } from "./tiered-pricing";
import { priceUnit, QuoteValues, formalFromPrice } from "./reference-pricing";
import { ModelTargetPicker } from "./model-target-picker";
import { ConfigDeleteModal } from "./config-delete";
import { ModelTestModal } from "./management-test";
import { ProtocolSelect } from "./protocol-select";
import { useEffect, useId, useRef, useState } from "react";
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
  ArrowUp,
  ArrowDown,
  ArrowUpDown,
  ChevronRight,
  Search,
  Info,
  GitFork,
  Layers3,
  Compass,
  SlidersHorizontal,
  CircleDot,
  Eye,
  Waypoints,
} from "lucide-react";
import { modelBindings, bindingShare } from "./model-bindings";
import { CatalogPreview, DiscoveryModal, TargetProbeModal } from "./tools";
import { ApiError, get, send } from "./api";
import type {
  BatchPriceRequest,
  BatchPriceResult,
  Channel,
  Draft,
  DiscoveredModel,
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
type ModelNameSort = "" | "name_asc" | "name_desc";
const nextNameSort: Record<ModelNameSort, ModelNameSort> = {"": "name_asc", name_asc: "name_desc", name_desc: ""};
const nameSortAction: Record<ModelNameSort, string> = {"": "按模型名称升序排序", name_asc: "按模型名称降序排序", name_desc: "恢复模型默认顺序"};
const priceValue = (p: Price, field: string) =>
  durationPrice(p)[field as keyof Price] as string | null;
function errorText(e: unknown) {
  if (e instanceof ApiError && e.status === 409)
    return "生效配置已被其他操作修改，输入已保留。请放弃当前修改并刷新后重试。";
  return e instanceof Error ? e.message : "请求失败，请重试。";
}
function rowsForDraft(snapshot: Draft): ModelRow[] {
  return snapshot.config.models.map((model) => {
    const price = snapshot.config.prices.find((item) => item.model_id === model.id);
    return {
      ...model,
      channel_bindings: modelBindings(model),
      pricing_enabled: !!price,
      price: price ?? { model_id: model.id, currency: "CNY", billing_type: "token", input_usd_per_million: null, output_usd_per_million: null, cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false },
      published: true,
      publish_errors: [],
    };
  });
}
export function ModelsWorkspace({
  credential,
  draft,
  onDraft,
  onUnauthorized,
  onDirtyChange,
}: Props) {
  const [referenceBatch,setReferenceBatch]=useState(false);
  const [referenceModel,setReferenceModel]=useState<EditableModel|null>(null);
  const [bulkDeleting,setBulkDeleting]=useState(false);
  const [bulkRenaming,setBulkRenaming]=useState(false),[renameDirty,setRenameDirty]=useState(false);
  const [deleting, setDeleting] = useState<ModelRow | null>(null);
  const [page, setPage] = useState<ModelPage | null>(null),
    [error, setError] = useState(""),
    [loading, setBusy] = useState(true),
    [refreshing, setRefreshing] = useState(false);
  const busy = loading || refreshing;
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
  const [expandedChannels, setExpandedChannels] = useState<Record<string, boolean>>(
    {},
  );
  const [channel, setChannel] = useState(""),
    [query, setQuery] = useState(""),
    [billing, setBilling] = useState("all");
  const [nameSort, setNameSort] = useState<ModelNameSort>("");
  const [displayedNameSort, setDisplayedNameSort] = useState<ModelNameSort>("");
  const [testModel,setTestModel]=useState<string|null>(null);
  const [edits, setEdits] = useState<Record<string, Edit>>({}),
    [selected, setSelected] = useState<Record<string, ModelRow>>({});
  const [editing, setEditing] = useState<ModelRow | "new" | null>(null),
    [preview, setPreview] = useState<ModelRow | null>(null),
    [batch, setBatch] = useState(false),
    [syncPreview, setSyncPreview] = useState(false);
  const [cursors, setCursors] = useState<string[]>([""]),
    [position, setPosition] = useState(0);
  const [reload, setReload] = useState(0);
  const requestSeq = useRef(0),
    dirty = Object.keys(edits).length > 0;
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(errorText(e));
  }
  async function load(cursor = "", resetPagination = false) {
    const seq = ++requestSeq.current;
    setBusy(true);
    try {
      const q = new URLSearchParams({
        limit: "50",
        channel_id: channel,
        query,
      });
      if (cursor) q.set("cursor", cursor);
      if (nameSort) q.set("sort", nameSort);
      const data = await get<ModelPage>(`models?${q}`, credential);
      if (seq === requestSeq.current) {
        setPage(data);
        setDisplayedNameSort(nameSort);
        if (resetPagination) {
          setCursors([""]);
          setPosition(0);
        }
      }
    } catch (e) {
      if (seq === requestSeq.current) fail(e);
    } finally {
      if (seq === requestSeq.current) setBusy(false);
    }
  }
  async function refreshModels() {
    setRefreshing(true);
    try {
      const next = await get<Draft>("draft", credential);
      setBusy(true);
      onDraft(next);
      setReload((value) => value + 1);
    } catch (e) {
      fail(e);
    } finally {
      setRefreshing(false);
    }
  }
  async function adoptSavedDraft(next: Draft) {
    // A confirmed write and its version form one snapshot, even while the list is loading.
    requestSeq.current++;
    setBusy(true);
    const rows = new Map(rowsForDraft(next).map((row) => [row.id, row]));
    setPage((current) => !current || current.draft_revision > next.revision ? current : {
      ...current,
      draft_revision: next.revision,
      active_version: next.base_version_id,
      items: current.items.flatMap((row) => rows.has(row.id) ? [rows.get(row.id)!] : []),
    });
    onDraft(next);
    setReload((value) => value + 1);
  }
  useEffect(() => {
    if (dirty) {
      setError("生效配置已刷新，当前未保存输入仍保留；保存前请确认版本。");
      return;
    }
    // Lock actions throughout the debounce and ignore results from an older query.
    requestSeq.current++;
    setBusy(true);
    const timer = setTimeout(() => {
      void load("", true);
    }, 100);
    return () => clearTimeout(timer);
  }, [channel, query, nameSort, draft.revision, reload]);
  useEffect(
    () => () => {
      requestSeq.current++;
    },
    [],
  );
  useEffect(() => {
    onDirtyChange(dirty || !!editing || batch || renameDirty);
    return () => onDirtyChange(false);
  }, [dirty, !!editing, batch, renameDirty, onDirtyChange]);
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
      cache_write_mode:"duration",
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
      await adoptSavedDraft(next);
    } catch (e) {
      fail(e);
      setBusy(false);
    }
  }
  async function saved(next?: Draft) {
    setEditing(null);
    setBatch(false);
    setSelected({});
    await adoptSavedDraft(next ?? (await get<Draft>("draft", credential)));
  }
  const shown = (page?.items || []).filter(
    (r) => billing === "all" || (billing === "unpriced" ? !r.pricing_enabled : r.pricing_enabled && r.price.billing_type === billing),
  );
  const allRows = rowsForDraft(draft);
  const matchingRows=allRows.filter(m=>{
    const bindings=modelBindings(m),needle=query.toLowerCase();
    const matches=[m.public_name,m.display_name??"",...bindings.flatMap(b=>[draft.config.channels.find(c=>c.id===b.channel_id)?.name??"",...b.routes.map(t=>t.downstream_name)])].some(value=>value.toLowerCase().includes(needle));
    return matches&&(!channel||bindings.some(b=>b.channel_id===channel))&&(billing==="all"||(billing==="unpriced"?!m.pricing_enabled:m.pricing_enabled&&m.price.billing_type===billing));
  });
  const selectedRows = allRows.filter(row=>!!selected[row.id]).map(row => page?.items.find(current => current.id === row.id) ?? row);
  const pricedSelectedRows = selectedRows.filter(row => row.pricing_enabled);
  const unpricedSelectedCount = selectedRows.length - pricedSelectedRows.length;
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
          <b>按权重</b>负载分流。<small>保存后立即生效</small>
        </span>
        <div>
          <a className="model-release-link" href="#releases">
            查看配置变更记录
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
            <select aria-label="定价筛选" value={billing} onChange={e => guard(() => setBilling(e.target.value))}>
              <option value="all">全部模型</option>
              <option value="unpriced">未配置定价</option>
              <option value="token">已配置定价·按 Token</option>
              <option value="request">已配置定价·按次</option>
            </select>
            <button className="button" disabled={busy} onClick={() => guard(() => { void refreshModels(); })}>刷新</button>
            <button className="button" disabled={busy} onClick={() => guard(() => setSyncPreview(true))}>报价同步预览</button>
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
          </div>
        </div>
        {view === "models" && <div className="management-bulk-toolbar" aria-label="模型选择操作">
          <button className="button" disabled={busy||!matchingRows.length} onClick={()=>setSelected(Object.fromEntries(matchingRows.map(row=>[row.id,row])))}>全选筛选结果（{matchingRows.length}）</button>
          <span>全选包含当前筛选结果的所有分页</span>
        </div>}
 {view === "models" && selectedRows.length > 0 && <div className="model-bulk-actions" aria-label="模型批量操作">
          <span>已选 <strong>{selectedRows.length}</strong> 个模型 · 可改价 <strong>{pricedSelectedRows.length}</strong> 个 · 未定价 <strong>{unpricedSelectedCount}</strong> 个
            {selectedRows.some(r => !matchingRows.some(v => v.id === r.id)) && `（筛选外 ${selectedRows.filter(r => !matchingRows.some(v => v.id === r.id)).length} 个）`}
          </span>
          <button className="button" disabled={busy} onClick={()=>guard(()=>setReferenceBatch(true))}>批量参考定价</button>
 <button className="button" disabled={!pricedSelectedRows.length || busy} onClick={() => guard(() => setBatch(true))}>批量改价 <span className="selected-counter">{pricedSelectedRows.length}</span></button>
          <button className="button danger" disabled={busy} onClick={()=>guard(()=>setBulkDeleting(true))}>批量删除（{selectedRows.length}）</button>
          <button className="button" disabled={busy} onClick={()=>guard(()=>setBulkRenaming(true))}>批量改名（{selectedRows.length}）</button>
          <button className="text-link" onClick={() => setSelected({})}>取消选择</button>
          {!pricedSelectedRows.length && <span className="bulk-pricing-hint">所选模型尚未开启定价，请在模型编辑中开启。</span>}
        </div>}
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
                  <th aria-label="对外公开模型 (PUBLIC ID)" aria-sort={displayedNameSort === "name_asc" ? "ascending" : displayedNameSort === "name_desc" ? "descending" : "none"}>
                    <button
                      type="button"
                      className="model-name-sort"
                      aria-label={nameSortAction[displayedNameSort]}
                      title={`对全部筛选结果按名称排序；点击${nameSortAction[displayedNameSort]}`}
                      disabled={busy}
                      onClick={() => guard(() => {
                        setNameSort(nextNameSort[displayedNameSort]);
                        setReload(value => value + 1);
                      })}
                    >
                      对外公开模型 (PUBLIC ID)
                      {displayedNameSort === "name_asc" ? <ArrowUp size={13} aria-hidden="true"/> : displayedNameSort === "name_desc" ? <ArrowDown size={13} aria-hidden="true"/> : <ArrowUpDown size={13} aria-hidden="true"/>}
                    </button>
                  </th>
                  <th>计费方式 / 正式报价</th>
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
                                  ? "已生效"
                                  : "未生效"}
                            </span>
                            {(row.display_name || !bindings.length) && <small>{[row.display_name, !bindings.length ? "未关联渠道" : ""].filter(Boolean).join(" · ")}</small>}
                          </div>
                        </div>
                      </td>
                      <td>
                        <button
                          className="model-price-summary"
                          aria-label={`${row.pricing_enabled ? "编辑报价" : "配置报价"} ${row.public_name}`}
                          aria-expanded={!!expandedPrices[row.id]}
                          onClick={() => row.pricing_enabled ?
                            setExpandedPrices((v) => ({
                              ...v,
                              [row.id]: !v[row.id],
                            })) : guard(() => setEditing(row))
                          }
                        >
                          {!row.pricing_enabled ? <><span>未配置定价</span>可正常调用 · 不输出报价</> : row.price.tiered ? <>阶梯·{row.price.tiered.tiers.length}档 · {priceUnit(row.price)}</> : mode === "token" ? (
                            <>输入 {e?.values.input_usd_per_million ?? row.price.input_usd_per_million ?? "—"} / 输出 {e?.values.output_usd_per_million ?? row.price.output_usd_per_million ?? "—"} {priceUnit({...row.price, billing_type: mode})}</>
                          ) : (
                            <>{e?.values.usd_per_request ?? row.price.usd_per_request ?? "—"} {priceUnit({...row.price, billing_type: mode})}</>
                          )}
                        </button>
                        {row.pricing_enabled && expandedPrices[row.id] && (row.price.tiered ? <div className="model-inline-price-editor"><QuoteValues quote={formalFromPrice(row.price)}/><button className="button" onClick={()=>guard(()=>setReferenceModel(row))}>编辑完整阶梯报价</button></div> : (
                          <div className="model-inline-price-editor">
                            <select
                              aria-label={`${row.public_name} 计费方式`}
                              disabled={busy}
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
                                ? moneyFields.filter(f => !isCachePrice(f) || priceValue(row.price, f) != null || e?.values[f] != null)
                                : [requestField]
                              ).map((f) => (
                                <label className="inline-price" key={f}>
                                  {f !== requestField && <span>{priceLabels[f]}</span>}
                                  <input
                                    aria-label={`${row.public_name} ${priceLabels[f]}报价`}
                                    disabled={busy}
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
                            {mode === "token" && <button className="text-link" onClick={()=>guard(()=>setReferenceModel(row))}>添加报价项</button>}
                            <small>
                              {priceUnit({...row.price, billing_type: mode})} ·
                              保存并生效
                            </small>
                          </div>
                        ))}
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
                          {row.published ? "● 当前生效配置" : "未生效"}
                        </span>
                        {row.publish_errors.length > 0 && <small>需检查报价</small>}
                      </td>
                      <td>
                        <div className="pricing-row-actions">
                          <button className="model-icon-action" title="测试当前生效模型" aria-label={`测试模型 ${row.public_name}`} onClick={()=>setTestModel(row.id)}><Zap size={16}/></button>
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
                          <button className="model-icon-action" title="参考定价与人民币正式报价" aria-label={`参考定价 ${row.public_name}`} onClick={()=>guard(()=>setReferenceModel(row))}><SlidersHorizontal size={16}/></button>
 <button className="model-icon-action danger" disabled={busy} aria-label={`删除模型 ${row.public_name}`} title="删除模型与报价" onClick={() => guard(() => setDeleting(row))}><Trash2 size={16}/></button>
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
                        aria-expanded={!!expandedChannels[ch.id]}
                        onClick={() =>
                          setExpandedChannels((v) => ({
                            ...v,
                            [ch.id]: !v[ch.id],
                          }))
                        }
                      >
                        {!expandedChannels[ch.id] ? (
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
                        <code title={ch.base_url}>{ch.base_url}</code>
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
                      {models.slice(0, 2).map((m) => (
                        <span key={m.id} title={`${m.public_name} · ${bindingShare(m, ch.id, draft.config.channels).toFixed(1)}% 配置比例（非实时流量）`}>
                          <b>{m.public_name}</b>
                          <strong>
                            {bindingShare(
                              m,
                              ch.id,
                              draft.config.channels,
                            ).toFixed(1)}
                            %
                          </strong>
                        </span>
                      ))}
                      {models.length > 0 && <button
                        className="text-link inspection-model-expand"
                        aria-label={`查看渠道 ${ch.name} 的本页 ${models.length} 个模型`}
                        aria-expanded={!!expandedChannels[ch.id]}
                        title="展开或收起当前模型分页中此渠道的完整关联明细"
                        onClick={() => setExpandedChannels(v => ({...v, [ch.id]: !v[ch.id]}))}
                      >{expandedChannels[ch.id] ? "收起" : "展开"} · 本页 {models.length} 个</button>}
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
                    hidden={!expandedChannels[ch.id]}
                  >
                    <div className="inspection-detail-heading">
                      <strong>
                        该渠道承载的 {models.length} 个对外公开模型分发拓扑{" "}
                        <span>支持轮询、按权重与按优先级</span>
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
                                  {b.routing_strategy === "priority" ? "调度：按优先级" : b.routing_strategy === "weighted"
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
                                    : b.routing_strategy === "priority" ? priorityPosition(b, j) : `权重 ${b.routing_strategy === "weighted" ? r.weight : 1} (${(total ? ((b.routing_strategy === "weighted" ? r.weight : 1) / total) * 100 : 0).toFixed(1)}% 内部)`}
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

        {dirty && <div className="pricing-save-bar model-inline-save-bar">
          <span>未保存修改：{Object.keys(edits).length} 个模型</span>
          <div>
            <button className="button" disabled={busy} onClick={() => {setEdits({});setError("");void load();}}>放弃修改</button>
            <button className="primary" disabled={busy} onClick={() => void saveRows()}><CheckCheck size={14} />保存并生效</button>
          </div>
        </div>}
        <div className="model-workspace-footer">
          <span className="model-footer-summary">
            {view === "channels" && Object.values(selectedChannels).some(Boolean) && <>已选 {Object.values(selectedChannels).filter(Boolean).length} 个渠道 · </>}
            当前共 {draft.config.channels.length} 个渠道 / {page?.total ?? 0} 个模型
          </span>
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
      {bulkDeleting && <ConfigDeleteModal entity={selectedRows.map(row=>({kind:"model" as const,id:row.id,name:row.public_name}))} draft={draft} revision={draft.revision} credential={credential} onClose={()=>setBulkDeleting(false)} onDeleted={async next=>{setBulkDeleting(false);await saved(next);}} onError={fail}/>}
      {bulkRenaming&&<ModelBatchRenameModal models={selectedRows} draft={draft} credential={credential} onClose={()=>setBulkRenaming(false)} onSaved={saved} onDirtyChange={setRenameDirty} onUnauthorized={onUnauthorized}/>}
      {deleting && <ConfigDeleteModal entity={{kind:"model",id:deleting.id,name:deleting.public_name}} draft={draft} revision={page?.draft_revision ?? draft.revision} credential={credential} onClose={() => setDeleting(null)} onDeleted={async next => { setDeleting(null); await saved(next); }} onError={fail}/>}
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
              按当前分页展示关联，保存修改后立即生效。
            </p>
          </div>
        </Modal>
      )}
      {testModel&&<ModelTestModal modelID={testModel} credential={credential} draft={draft} onClose={()=>setTestModel(null)} onError={e=>{if(e instanceof ApiError&&e.status===401)onUnauthorized();}}/>}
      {editing && (
        <ModelEditor
          row={editing === "new" ? undefined : editing}
          draft={draft}
          channels={draft.config.channels}
          revision={page?.draft_revision ?? draft.revision}
          credential={credential}
          onClose={() => setEditing(null)}
          onSave={adoptSavedDraft}
          onError={fail}
        />
      )}
      {referenceBatch&&<BatchMappingModal models={selectedRows} credential={credential} draft={draft} onSaved={adoptSavedDraft} onClose={()=>setReferenceBatch(false)} onError={fail}/>}
 {referenceModel&&<ModelEditor row={referenceModel} initialPricing draft={draft} channels={draft.config.channels} revision={draft.revision} credential={credential} onSave={adoptSavedDraft} onClose={()=>setReferenceModel(null)} onError={fail}/>}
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
          rows={pricedSelectedRows}
          skippedUnpriced={unpricedSelectedCount}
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
const cachePriceFields = ["cache_read_usd_per_million", "cache_write_usd_per_million", "cache_write_1h_usd_per_million", "cache_write_12h_usd_per_million", "audio_input_usd_per_million", "audio_output_usd_per_million"] as const;
const isCachePrice = (field: string): field is typeof cachePriceFields[number] =>
  cachePriceFields.some(item => item === field);
const emptyPrice = (): PriceInput => ({
  currency:"CNY",
  billing_type: "token",
  input_usd_per_million: null,
  output_usd_per_million: null,
  cache_read_usd_per_million: null,
  cache_write_usd_per_million: null, cache_write_1h_usd_per_million:null, cache_write_12h_usd_per_million:null, cache_write_mode:"duration",
  audio_input_usd_per_million: null,
  audio_output_usd_per_million: null,
  usd_per_request: null,
  free_confirmed: false,
});
const defaultTargetStatuses = [429, 500, 502, 503, 504];
type EditableBinding = ModelChannel & { statusInput?: string };
function targetStatuses(binding: EditableBinding): number[] {
  if (binding.statusInput === undefined) return binding.target_failover_statuses ?? defaultTargetStatuses;
  const values = binding.statusInput.trim() ? binding.statusInput.trim().split(/[\s,，]+/) : [];
  if (values.some(v => !/^\d{3}$/.test(v) || Number(v) < 400 || Number(v) > 599))
    throw new Error("切换状态码须为 400–599 的整数，用逗号或空格分隔；留空表示不按 HTTP 状态码换目标。");
  return [...new Set(values.map(Number))];
}
function priorityPosition(b: ModelChannel, index: number) {
  if (!b.routes[index].enabled) return "已关闭";
  const rank = b.routes.slice(0, index + 1).filter(r => r.enabled).length;
  return rank === 1 ? "首选" : `备选 ${rank - 1}`;
}
export type EditableModel = Model & { price: Price; pricing_enabled: boolean };
export function ModelEditor({
  draft: initialDraft,
  row: initialRow,
  channels,
  revision: initialRevision,
  credential,
  onClose,
  onSave,
  onError,
  initialChannel,
  initialPricing=false,
}: {
  initialPricing?: boolean;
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
  // Form values and their CAS version must stay on the same snapshot.
  const [revision,setRevision] = useState(initialRevision);
  const [draft,setDraft]=useState(initialDraft),[row,setRow]=useState(initialRow);
  const [tab,setTab]=useState<"mapping"|"pricing">(initialPricing?"pricing":"mapping");
  const [pricingError,setPricingError]=useState(false),[pricingDirty,setPricingDirty]=useState(false),[pricingBusy,setPricingBusy]=useState(false),[mappingNotice,setMappingNotice]=useState(""),[conflictNotice,setConflictNotice]=useState("");
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [testCandidate,setTestCandidate]=useState<ModelWrite|null>(null);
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
  const [attachmentConfig] = useState(draft.config);
  const appendOnly = !row && !!initialChannel;
  const mergeModel = appendOnly ? attachmentConfig.models.find(m => m.public_name === name.trim()) : undefined;
  const [bindings, setBindings] = useState<EditableBinding[]>(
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
  const [pricingEnabled, setPricingEnabled] = useState(row?.pricing_enabled ?? false);
  const [price, setPrice] = useState<PriceInput>(
      row?.pricing_enabled ? durationPrice(row.price) : emptyPrice(),
    ),
    [discovering, setDiscovering] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const priceFieldID = useId();
  const [cacheEnabled, setCacheEnabled] = useState(() => ({
    cache_read_usd_per_million: price.cache_read_usd_per_million != null,
    cache_write_usd_per_million: price.cache_write_usd_per_million != null,
    cache_write_1h_usd_per_million: price.cache_write_1h_usd_per_million != null,
    cache_write_12h_usd_per_million: price.cache_write_12h_usd_per_million != null,
    audio_input_usd_per_million: price.audio_input_usd_per_million != null,
    audio_output_usd_per_million: price.audio_output_usd_per_million != null,
  }));
  // Only editable price fields are sent; model_id is not accepted in the price input.
  function priceInput(): PriceInput {
    return {
      currency:price.currency, cache_write_mode:price.cache_write_mode,
 billing_type: price.billing_type,
      tiered: price.tiered,
      input_usd_per_million: price.input_usd_per_million,
      output_usd_per_million: price.output_usd_per_million,
      cache_read_usd_per_million: cacheEnabled.cache_read_usd_per_million ? price.cache_read_usd_per_million : null,
      cache_write_usd_per_million: cacheEnabled.cache_write_usd_per_million ? price.cache_write_usd_per_million : null,
      cache_write_1h_usd_per_million: cacheEnabled.cache_write_1h_usd_per_million ? price.cache_write_1h_usd_per_million : null,
      cache_write_12h_usd_per_million: cacheEnabled.cache_write_12h_usd_per_million ? price.cache_write_12h_usd_per_million : null,
      audio_input_usd_per_million: cacheEnabled.audio_input_usd_per_million ? price.audio_input_usd_per_million : null,
      audio_output_usd_per_million: cacheEnabled.audio_output_usd_per_million ? price.audio_output_usd_per_million : null,
      usd_per_request: price.usd_per_request,
      free_confirmed: price.free_confirmed,
    };
  }
  const mappingSignature=JSON.stringify({name,displayName,protocols,bindings,channelStrategy,routingPolicy});
  const [mappingBaseline,setMappingBaseline]=useState(mappingSignature);
  // New forms have an initial baseline too; creation status is not a user edit.
  const mappingDirty=mappingSignature!==mappingBaseline;
  const referenceIdentity=(items:ModelChannel[])=>JSON.stringify(items.flatMap(b=>b.routes.map(t=>[b.association_id,b.channel_id,t.target_route_id,t.downstream_name])).sort((a,b)=>JSON.stringify(a).localeCompare(JSON.stringify(b))));
  const referenceObjectsChanged=!!row&&referenceIdentity(bindings)!==referenceIdentity(modelBindings(row));
  function close(){if(!busy&&!pricingBusy&&(!(mappingDirty||pricingDirty)||window.confirm("放弃尚未保存的目标映射或定价输入？已保存内容不会回滚。")))onClose();}
  async function pricingSaved(d:Draft){
    const saved=d.config.models.find(m=>m.id===row?.id);
    setDraft(d);setRevision(d.revision);
    if(saved)setRow({...saved,price:d.config.prices.find(p=>p.model_id===saved.id)??{...emptyPrice(),model_id:saved.id},pricing_enabled:d.config.prices.some(p=>p.model_id===saved.id)});
    await onSave(d);
  }
  async function submit(body: ModelWrite, test: boolean) {
    if (test) { setTestCandidate(body); return; }
    setBusy(true);
    try {
      const d = await send<Draft>(row ? `models/${row.id}` : "models", credential, row ? "PATCH" : "POST", body);
      const saved=d.config.models.find(m=>m.id===row?.id)??d.config.models.find(m=>m.public_name===body.public_name);
      if(saved){
        const nextBindings=modelBindings(saved).map(b=>({...b,routes:b.routes.map(r=>({...r}))}));
        const nextPolicy=saved.routing_policy??defaultRoutingPolicy();
        setBindings(nextBindings);setName(saved.public_name);setDisplayName(saved.display_name??"");setProtocols(saved.protocols);setChannelStrategy(saved.channel_strategy??"round_robin");setRoutingPolicy(nextPolicy);
        setMappingBaseline(JSON.stringify({name:saved.public_name,displayName:saved.display_name??"",protocols:saved.protocols,bindings:nextBindings,channelStrategy:saved.channel_strategy??"round_robin",routingPolicy:nextPolicy}));
        setRow({...saved,price:d.config.prices.find(p=>p.model_id===saved.id)??{...emptyPrice(),model_id:saved.id},pricing_enabled:d.config.prices.some(p=>p.model_id===saved.id)});
      }
      setDraft(d);setRevision(d.revision);setMappingNotice("目标映射已保存并生效，正式报价保持原配置。");
      await onSave(d);
      if(mergeModel)onClose();
    } catch (e) {
      setError(errorText(e)); onError(e);
      if(e instanceof ApiError&&e.status===409)try{
        const latest=await get<Draft>("draft",credential),remote=latest.config.models.find(m=>m.id===row?.id);
        setConflictNotice(!remote?"最新配置中未找到此模型；当前输入已保留，请核对模型名称或删除情况。":`最新配置 ${latest.revision}（编辑依据 ${revision}）：基本信息${remote.public_name===row?.public_name&&remote.display_name===row?.display_name&&JSON.stringify(remote.protocols)===JSON.stringify(row?.protocols)?"未变化":"已变化"}；目标与路由${JSON.stringify(modelBindings(remote))===JSON.stringify(row&&modelBindings(row))?"未变化":"已变化"}。请保留所需输入并重新打开核对，不会自动覆盖。`);
      }catch{setConflictNotice("暂时无法读取最新配置；输入已保留，请稍后核对。");}
    }
    finally { setBusy(false); }
  }
  async function save(test=false) {
    setError("");
    if (mergeModel) {
      if (!bindings.length || bindings.some(b => !b.routes.length || b.routes.some(r => !r.downstream_name.trim()))) {
        setError("请填写要追加的目标模型。"); return;
      }
      await submit({draft_revision: revision, append_only: true, public_name: mergeModel.public_name,
        protocols: mergeModel.protocols, channel_id: "", routes: [],
        channel_bindings: bindings.map(b => ({association_id:"", channel_id:b.channel_id, enabled:true, weight:1,
          routing_strategy:"round_robin", routes:b.routes.map(r => ({...r,target_route_id:"",downstream_name:r.downstream_name.trim(),weight:1}))}))}, test);
      return;
    }
    if (
      !name.trim() ||
      !protocols.length ||
      (!row?.routing_incomplete && (!bindings.length || !bindings.some((b) => b.enabled))) ||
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
    let submittedBindings: ModelChannel[];
    try {
      submittedBindings = bindings.map(({ statusInput, ...b }) => ({
        ...b,
        ...(b.routing_strategy === "priority" || statusInput !== undefined
          ? { target_failover_statuses: targetStatuses({ ...b, statusInput }) } : {}),
        routes: b.routes.map(r => ({ ...r, downstream_name: r.downstream_name.trim() })),
      }));
    } catch (e) { setError(errorText(e)); return; }
    if (bindings.some(b => b.routing_strategy === "priority") && routingPolicy.mode !== "failover") {
      setError("按优先级需要启用尝试预算，请选择跨渠道故障切换模式。"); return;
    }
    const body: ModelWrite = {
      draft_revision: revision,
      append_only: appendOnly,
      mapping_only: true,
      public_name: name.trim(),
      display_name: displayName.trim(),
      channel_id: "",
      routes: [],
      protocols,
      channel_strategy: channelStrategy,
      routing_policy: routingPolicy,
      channel_bindings: submittedBindings,

    };
    if(!test&&row&&body.public_name!==row.public_name&&!window.confirm(`将对外模型名从 ${row.public_name} 改为 ${body.public_name}。调用方需要更新请求模型名，旧名不会自动保留为别名。内部模型ID、渠道关联及其他配置保持。确认改名并保存？`))return;
    await submit(body, test);
  }

  const [previewOpen, setPreviewOpen] = useState(false);
  const [targetProbe, setTargetProbe] = useState<{
    channel: Channel;
    model: string;
  } | null>(null);
  const current = bindings[active];
  const selectedChannel = channels.find((c) => c.id === current?.channel_id);
  const updateBinding = (index: number, patch: Partial<EditableBinding>) =>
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
    channel_bindings: bindings.map(({statusInput, ...b}) => {
      try { return {...b, target_failover_statuses:targetStatuses({...b,statusInput})}; }
      catch { return b; }
    }),
    price: { ...price, model_id: row?.id ?? "draft-preview" },
    pricing_enabled: pricingEnabled,
  };
  function selectDiscovered(items: DiscoveredModel[]) {
    const routes = current.routes.map(r => ({...r}));
    for (const item of items) {
      if (routes.some(r => r.downstream_name.trim() === item.name)) continue;
      const blank = routes.find(r => !r.target_route_id && !r.downstream_name.trim());
      if (blank) blank.downstream_name = item.name;
      else routes.push({target_route_id: "", downstream_name: item.name, enabled: true, weight: 1});
    }
    if (routes.length > 128) {
      setError("目标路由最多128条，请减少选择。");
      return;
    }
    updateBinding(active, {routes});
    setDiscovering(false);
  }
  if (mergeModel) {
    const mergedBindings = modelBindings(mergeModel).map(b => ({...b, routes:b.routes.map(r => ({...r}))}));
    for (const incoming of bindings) {
      let b = mergedBindings.find(b => b.channel_id === incoming.channel_id);
      if (!b) { b={association_id:"",channel_id:incoming.channel_id,enabled:true,weight:1,routing_strategy:"round_robin",routes:[]}; mergedBindings.push(b); }
      for (const r of incoming.routes) if (r.downstream_name.trim() && !b.routes.some(v => v.downstream_name === r.downstream_name.trim()))
        b.routes.push({...r, target_route_id:"", downstream_name:r.downstream_name.trim(), weight:1});
    }
    const existingPrice=attachmentConfig.prices.find(p=>p.model_id===mergeModel.id);
    const mergedPreview: EditableModel={...mergeModel, channel_id:"", routes:[], channel_bindings:mergedBindings,
      pricing_enabled:!!existingPrice, price:existingPrice ?? {...emptyPrice(),model_id:mergeModel.id}};
    return <><Modal className="model-composer-dialog model-append-dialog" title="新增模型映射" subtitle="同名模型只追加关联，首次公共配置保持。" onClose={() => {if(!busy)onClose();}}>
      <div className="dialog-body">
        {error && <div className="error" role="alert">{error}</div>}
        <label>对外公开模型标识（Model ID）<input aria-label="对外模型名称" value={name} onChange={e=>setName(e.target.value)}/></label>
        <p className="hint" role="status">将追加到已有模型 {mergeModel.public_name}。沿用首次设置的报价、协议、调用预算及调度策略；只追加渠道或目标，已有权重和启停状态不变。</p>
        <p className="hint">渠道调度：{mergeModel.channel_strategy==="weighted"?"按权重":"轮询"}；{existingPrice?"保留已有定价":"未配置定价"}；协议：{mergeModel.protocols.map(p=>protocolNames[p]).join(" / ")}</p>
        {bindings.map((binding,index)=>{
          const existing=modelBindings(mergeModel).find(b=>b.channel_id===binding.channel_id);
          const strategy=existing?.routing_strategy??"round_robin";
          return <section className="binding-card" key={index} aria-label={`追加渠道 ${index+1}`}>
            <h3>{channels.find(c=>c.id===binding.channel_id)?.name??binding.channel_id}</h3>
            <p className="hint">{strategy==="priority"?"保留原优先级，新增目标追加到最后。":strategy==="weighted"?"保留原权重，新增目标权重为 1。":"保持轮询，新增目标参与轮询。"} {!existing&&"新增渠道权重为 1。"}</p>
            {binding.routes.map((r,i)=><label className="append-target-field" key={i}>新增目标 {i+1}
              <ModelTargetPicker channel={channels.find(c=>c.id===binding.channel_id)} draft={{...draft,revision}} credential={credential} label={`渠道${index+1}目标模型${i+1}`} value={r.downstream_name} onChange={value=>updateBinding(index,{routes:binding.routes.map((v,n)=>n===i?{...v,downstream_name:value}:v)})}/>
              <button className="text-link" disabled={binding.routes.length===1} onClick={()=>updateBinding(index,{routes:binding.routes.filter((_,n)=>n!==i)})}>移除</button>
            </label>)}
            <div className="append-target-actions">
              <button className="button" onClick={()=>updateBinding(index,{routes:[...binding.routes,{target_route_id:"",downstream_name:"",enabled:true,weight:1}]})}>添加目标模型</button>
              <button className="button discovery-target-button" onClick={() => {setActive(index);setDiscovering(true);}}><Compass size={14}/>批量发现添加</button>
            </div>
            <p className="hint">同渠道同目标不重复新增；已关闭的关联和目标不会自动恢复。</p>
          </section>;
        })}
        <div className="append-preview-actions"><button className="button" onClick={()=>setPreviewOpen(true)}>路由分配预览</button></div>
      </div>
      <div className="dialog-footer"><button className="button" disabled={busy} onClick={onClose}>取消</button><button className="button" disabled={busy} onClick={()=>void save(true)}>测试本次编辑</button><button className="primary" disabled={busy} onClick={()=>void save()}>保存并生效</button></div>
    </Modal>
    {discovering && selectedChannel && <DiscoveryModal channel={selectedChannel} draft={{...draft,revision}} credential={credential} onClose={()=>setDiscovering(false)} onError={onError} onSelect={selectDiscovered}/>}
    {previewOpen&&<RoutePreview row={mergedPreview} channels={channels} onClose={()=>setPreviewOpen(false)}/>}
    {testCandidate&&<ModelTestModal modelID="new" credential={credential} draft={{...draft,revision}} candidate={testCandidate} onClose={()=>setTestCandidate(null)} onError={onError}/>}
    </>;
  }
  return (
    <><Modal
      className="model-composer-dialog"
      heading={
        <span className="composer-heading">
          <span className="composer-heading-icon">
            <GitFork size={23} />
          </span>
          <span>编辑模型与多渠道路由编排</span>
          <b>保存即生效</b>
        </span>
      }
      title={row ? "编辑模型与报价" : "新增模型映射"}
      subtitle="统一对外计费口径，渠道内目标支持轮询、按权重或按优先级调度。"
      onClose={close}
    >
      <div className="dialog-body">
        <fieldset disabled={busy||pricingBusy} className="model-editor-save-lock">
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {conflictNotice&&<p className="repricing-notice" role="status">{conflictNotice}</p>}
        {row?.routing_incomplete && <p className="hint" role="status">{!bindings.length ? "未关联渠道：模型与定价已保留，暂不可调用。请关联渠道并保存以恢复。" : "部分协议暂无可用渠道关联，请补齐后恢复对应协议调用。"}</p>}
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
          <ProtocolSelect value={protocols} options={protocolNames} onChange={setProtocols} />
        </div>
        <div className="model-workbench-tabs" role="tablist" aria-label="模型配置区域">
          <button role="tab" id="model-mapping-tab" aria-controls="model-mapping-panel" disabled={busy||pricingBusy} aria-selected={tab==="mapping"} onClick={()=>setTab("mapping")}>目标映射{mappingDirty?" · 未保存":""}</button>
          <button role="tab" id="model-pricing-tab" aria-controls="model-pricing-panel" disabled={busy||pricingBusy} aria-selected={tab==="pricing"} onClick={()=>setTab("pricing")}>定价{pricingError?" · 有错误":""}{pricingDirty?" · 未保存":""}{row?.repricing_required?" · 待重新定价":""}</button>
        </div>
        <div hidden={tab!=="mapping"} role="tabpanel" id="model-mapping-panel" aria-labelledby="model-mapping-tab">
        {(row?.repricing_required||referenceObjectsChanged&&!!row?.reference_pricing)&&<p className="repricing-notice" role="status">{repricingHint}</p>}
        {mappingNotice&&<p role="status">{mappingNotice} <button className="text-link" onClick={()=>setTab("pricing")}>前往定价</button></p>}
        {row&&name.trim()!==row.public_name&&<p className="hint" role="status">公开模型名已修改：调用方需要更新请求模型名；旧名不会自动保留为别名。保存前会再次确认，内部身份与关联配置保持。</p>}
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
              const patch = (v: Partial<EditableBinding>) =>
                updateBinding(index, v);
              const outputLimitHint = binding.remove_output_token_limit && <p className="hint association-output-hint">转发时移除 max_tokens、max_completion_tokens 和 generationConfig.maxOutputTokens；服务商自行控制输出长度，可能增加响应时间与费用。</p>;
              const outputLimitControls = <div className="association-output-option">                    <label className="checkbox-label">
                      <input type="checkbox" aria-label={`渠道${index + 1}移除输出Token上限`}
                        checked={binding.remove_output_token_limit ?? false}
                        onChange={e => patch({remove_output_token_limit:e.target.checked})}/>
                      移除输出 Token 上限（仅此模型的当前渠道）
                    </label>
                    {binding.routing_strategy === "priority" && outputLimitHint}</div>;
              return (
                <section
                  className={`binding-card tone-${index % 4} ${binding.routes.length === 1 ? "single-target-binding" : ""} ${binding.routing_strategy === "priority" ? "priority-binding" : ""}`}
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
                          ["priority", "按优先级"],
                        ].map(([v, label]) => (
                          <button
                            key={v}
                            aria-pressed={binding.routing_strategy === v}
                            className={
                              binding.routing_strategy === v ? "active" : ""
                            }
                            onClick={() => {
                              patch({ routing_strategy: v as RoutingStrategy });
                              if (v === "priority" && routingPolicy.mode === "legacy") {
                                setRoutingPolicy(defaultRoutingPolicy());
                                setError("");
                              }
                            }}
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
                        {binding.routing_strategy === "priority"
                          ? "每个新请求从首选开始，命中下方原始 HTTP 状态码后依次尝试备选；跳过关闭的目标。"
                          : binding.routing_strategy === "weighted"
                          ? "按权重分流：为每个启用的目标模型设置权重，实时计算预期分配比例。"
                          : "轮询分流：启用的目标均等分配，忽略权重。"}
                      </span>
                      {binding.routing_strategy !== "priority" && <b className="target-total">
                        当前总权重：{total} →{" "}
                        {binding.routes
                          .map(
                            (r) =>
                              `${(r.enabled && total ? ((binding.routing_strategy === "weighted" ? r.weight : 1) / total) * 100 : 0).toFixed(0)}%`,
                          )
                          .join(" / ")}
                      </b>}
                    </span>
                  </div>
                  {binding.routing_strategy === "priority" && <div className="association-parameters">
                      <div className="target-status-field">
                        <label>切换目标的原始 HTTP 状态码
                          <input aria-label={`渠道${index + 1}切换状态码`}
                            placeholder="留空：不按 HTTP 状态码换目标"
                            value={binding.statusInput ?? (binding.target_failover_statuses ?? defaultTargetStatuses).join(", ")}
                            onChange={e => patch({ statusInput: e.target.value })}/>
                        </label>
                        <button className="button" onClick={() => patch({statusInput: defaultTargetStatuses.join(", ")})}>恢复默认状态码</button>
                      </div>
                      <p className="hint">默认 429、500、502、503、504，可填写 400–599；留空关闭 HTTP 换目标。明确欠费时，仅未开启“禁止自动停用”的 Key 会自动停用；是否更换本渠道 Key 按现有策略和预算，目标不变；其他状态码不自动停用 Key。目标用尽后按模型级策略决定是否换渠道。</p>
                      <p className="hint">按优先级使用下方尝试预算；选择此策略会为兼容原策略的模型填入默认预算。切换共用总调用次数和总时长，可能增加调用与费用。流式已输出或 Responses 续接不切换。</p>
                    {outputLimitControls}
                  </div>}
                  <div className="table-scroll">
                    <TargetQualityProvider channel={ch} credential={credential}><table className={`binding-target-table${ch?.adapter==="newapi"&&ch.quality_source?.enabled?" has-quality":""}`}>
                      <thead>
                        <tr>
                          <th>启用</th>
                          <th>下游目标模型</th>
 {ch?.adapter==="newapi"&&ch.quality_source?.enabled&&<th>供应商质量</th>}
                          <th>内部调度权重</th>
                          <th>{binding.routing_strategy === "priority" ? "优先顺序" : "预期比例"}</th>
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
                              <ModelTargetPicker channel={ch} draft={{...draft,revision}} credential={credential}
                                label={`渠道${index + 1}目标模型${j + 1}`}
                                value={route.downstream_name}
                                onChange={(value) =>
                                  patch({
                                    routes: binding.routes.map((r, k) =>
                                      k === j
                                        ? {
                                            ...r,
                                            downstream_name: value,
                                          }
                                        : r,
                                    ),
                                  })
                                }
                              />
                            </td>
                            {ch?.adapter==="newapi"&&ch.quality_source?.enabled&&<td><TargetQuality channel={ch} model={route.downstream_name} credential={credential}/></td>}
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
                                {binding.routing_strategy === "priority" ? priorityPosition(binding, j) : <>{(route.enabled && total
                                  ? ((binding.routing_strategy === "weighted"
                                      ? route.weight
                                      : 1) /
                                      total) *
                                    100
                                  : 0
                                ).toFixed(1)}
                                %</>}
                              </b>
                            </td>
                            <td className="target-row-actions">
                              {binding.routing_strategy === "priority" && <>
                                <button className="text-link" aria-label={`上移 渠道${index + 1}目标模型${j + 1}`} title="上移" disabled={j === 0} onClick={() => {
                                  const routes = [...binding.routes];
                                  [routes[j-1], routes[j]] = [routes[j], routes[j-1]];
                                  patch({routes});
                                }}><ArrowUp size={14}/></button>
                                <button className="text-link" aria-label={`下移 渠道${index + 1}目标模型${j + 1}`} title="下移" disabled={j === binding.routes.length - 1} onClick={() => {
                                  const routes = [...binding.routes];
                                  [routes[j+1], routes[j]] = [routes[j], routes[j+1]];
                                  patch({routes});
                                }}><ArrowDown size={14}/></button>
                              </>}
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
                    </table></TargetQualityProvider>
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
                      <Compass size={15} /> 批量发现添加
                    </button>
                    {binding.routing_strategy !== "priority" && outputLimitControls}
                  </div>
                  {binding.routing_strategy !== "priority" && outputLimitHint}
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
              onSelect={selectDiscovered}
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
        <ModelRoutingPolicy
          value={routingPolicy}
          onChange={p => {
            if (p.mode === "legacy" && bindings.some(b => b.routing_strategy === "priority")) {
              setError("请先将所有按优先级的渠道改为轮询或按权重，再选择兼容原策略。"); return;
            }
            setRoutingPolicy(p);
          }}
          responses={false}
          targetPriority={bindings.some(b => b.routing_strategy === "priority")}
          maxSeconds={maxSeconds}
        />
      <div className="dialog-footer">
        {row && (
          <button
            className="text-link danger"
            disabled={busy}
            onClick={() => setDeleteOpen(true)}
          >
            <Trash2 size={14} />
            删除模型
          </button>
        )}
        <button className="button" disabled={busy} onClick={close}>
          取消
        </button>
        <button className="button" disabled={busy} onClick={() => void save(true)}>测试本次编辑</button>
        <button className="primary" disabled={busy} onClick={() => void save()}>
          保存并生效
        </button>
      </div>
        </div>
        <div hidden={tab!=="pricing"} role="tabpanel" id="model-pricing-panel" aria-labelledby="model-pricing-tab">
          <ModelPricingWorkbench model={row} draft={draft} credential={credential} mappingDirty={mappingDirty} enabled={pricingEnabled} price={priceInput()}
            onAdopt={q=>{setPricingEnabled(true);setPrice(inputFromFormal(q));setCacheEnabled({cache_read_usd_per_million:q.cache_read!=null,cache_write_usd_per_million:q.cache_write!=null,cache_write_1h_usd_per_million:q.cache_write_1h!=null,cache_write_12h_usd_per_million:q.cache_write_12h!=null,audio_input_usd_per_million:q.audio_input!=null,audio_output_usd_per_million:q.audio_output!=null});}}
            validate={()=>{
              if(!pricingEnabled)return;
              if(price.tiered)return tierError(price.tiered)||undefined;
              if(price.billing_type==="token")for(const f of cachePriceFields)if(cacheEnabled[f]&&!price[f])return `请填写${priceLabels[f]}报价，或关闭该项开关。`;
              return checkMoney(Object.fromEntries([...moneyFields,requestField].map(f=>[f,priceInput()[f as keyof PriceInput] as string|null])))||undefined;
            }}
            onIssue={hasError=>{setPricingError(hasError);if(hasError)setTab("pricing");}} onSaved={pricingSaved} onDirty={setPricingDirty} onBusy={setPricingBusy} onError={onError} onClose={close} initialWeighted={initialPricing}>
        <section className="composer-pricing" id="composer-pricing">
          <h3>
            统一对外报价 <small>{priceUnit(price)}</small>
          </h3>
          <div className="composer-pricing-controls">
          <label className="checkbox-label">
            <input type="checkbox" role="switch" aria-label="配置定价" checked={pricingEnabled} onChange={e => setPricingEnabled(e.target.checked)} />
            配置定价
          </label>
          {pricingEnabled && (
          <label className="composer-billing-type">
            <span>计费方式</span>
            <select
              aria-label="模型计费方式"
              disabled={price.currency!=="CNY"}
              value={price.billing_type}
              onChange={(e) => {
                if(price.tiered && !window.confirm("切换计费方式将清空全部阶梯报价，是否继续？"))return;
                setPrice(price.tiered ? {...emptyPrice(),billing_type:e.target.value as Price["billing_type"]} : {...price,billing_type:e.target.value as Price["billing_type"]});
              }}
            >
              <option value="token">按量</option>
              <option value="request">按次</option>
            </select>
          </label>
          )}
          {pricingEnabled && <QuoteMode value={formalFromInput(priceInput())} onChange={q=>{setPrice(inputFromFormal(q));setCacheEnabled({cache_read_usd_per_million:q.cache_read!=null,cache_write_usd_per_million:q.cache_write!=null,cache_write_1h_usd_per_million:q.cache_write_1h!=null,cache_write_12h_usd_per_million:q.cache_write_12h!=null,audio_input_usd_per_million:q.audio_input!=null,audio_output_usd_per_million:q.audio_output!=null});}} disabled={price.currency!=="CNY"}/>}
          </div>
          {!pricingEnabled && <p className="hint">未配置定价：可正常调用和发现，报价同步跳过；不视为免费。关闭后保存会移除已有报价。</p>}
          {pricingEnabled&&price.currency!=="CNY"&&<label className="checkbox-label"><input type="checkbox" aria-label="将旧USD报价转换为人民币" onChange={()=>{setPrice({...emptyPrice(),billing_type:price.billing_type});setCacheEnabled({cache_read_usd_per_million:false,cache_write_usd_per_million:false,cache_write_1h_usd_per_million:false,cache_write_12h_usd_per_million:false,audio_input_usd_per_million:false,audio_output_usd_per_million:false});}}/>将旧USD报价明确改为人民币，请重新填写并核对金额</label>}
          {pricingEnabled && <PriceFieldVisibility value={formalFromInput(price)}>{visibility => <fieldset disabled={price.currency!=="CNY"} className="composer-pricing-fields">
          {price.tiered ? <TieredFields value={price.tiered} onChange={tiered=>setPrice({...price,tiered})}/> : <>
          <div className={`form-grid${price.billing_type === "request" ? " composer-request-price" : ""}`}>
            {(price.billing_type === "token"
              ? moneyFields.filter(f => visibility.fields.includes(f.replace("_usd_per_million", "") as PriceField))
              : [requestField]
            ).map((f) => (
              <div className="composer-price-field" key={f}>
                <div className="composer-price-label">
                  <label htmlFor={`${priceFieldID}-${f}`}>{f === requestField ? "报价" : `${priceLabels[f]}报价`}</label>
                  {isCachePrice(f) && (
                    <input type="checkbox" role="switch" className="cache-price-toggle"
                      aria-label={`启用${priceLabels[f]}报价`}
                      checked={cacheEnabled[f]}
                      onChange={event => setCacheEnabled({ ...cacheEnabled, [f]: event.target.checked })}
                    />
                  )}
                </div>
                <input
                  id={`${priceFieldID}-${f}`}
                  aria-label={`模型${priceLabels[f]}报价`}
                  inputMode="decimal"
                  disabled={isCachePrice(f) && !cacheEnabled[f]}
                  placeholder={isCachePrice(f) && !cacheEnabled[f] ? "未启用" : "未配置"}
                  value={isCachePrice(f) && !cacheEnabled[f] ? "" : ((price[f as keyof PriceInput] as string | null) ?? "")}
                  onChange={(e) =>
                    setPrice({
                      ...price,
                      [f]: e.target.value === "" ? null : e.target.value,
                    })
                  }
                />
              </div>
            ))}
          </div>
          {price.billing_type === "token" && <AddPriceField fields={visibility.fields} onAdd={f => {
            visibility.reveal(f);
            const key = `${f}_usd_per_million` as typeof cachePriceFields[number];
            setCacheEnabled({...cacheEnabled,[key]:true});
            setPrice({...price,[key]:price[key]??"",free_confirmed:false});
          }}/>}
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
            保存前需补齐输入、输出或按次报价；缓存和音频报价可独立关闭，各时长缓存写独立配置；关闭项不输出对应价格，由接入方按自身规则处理，不等于免费。
          </p>
          </>}</fieldset>}</PriceFieldVisibility>}
        </section>
          </ModelPricingWorkbench>
        </div>
        </fieldset>
      </div>
    </Modal>
    {deleteOpen && row && <ConfigDeleteModal entity={{kind:"model",id:row.id,name:row.public_name}} draft={draft} revision={revision} credential={credential} onClose={() => setDeleteOpen(false)} onDeleted={async d=>{await onSave(d);onClose();}} onError={onError}/>}
    {testCandidate && <ModelTestModal modelID={row?.id || "new"} credential={credential} draft={{...draft,revision}} candidate={testCandidate} onClose={() => setTestCandidate(null)} onError={onError}/>}
    </>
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
    b.routes.some((r) => r.enabled) &&
    channels.some(
      (c) =>
        c.id === b.channel_id && c.enabled && c.protocols.includes(protocol),
    );
  const channelWeight = (b: ModelChannel) =>
    row.channel_strategy === "weighted" ? b.weight : 1;
  const total = bindings
    .filter(eligible)
    .reduce((sum, b) => sum + channelWeight(b), 0);
  const percent = (value: number) => `${value.toFixed(1)}%`;
  const sharePercent = (value: number) =>
    `${value.toFixed(1).replace(/\.0$/, "")}%`;
  const targets = bindings.reduce((sum, b) => sum + b.routes.length, 0);
  const channelLabel =
    bindings.length === 1
      ? "单渠道"
      : bindings.length === 2
        ? "双渠道"
        : `${bindings.length} 渠道`;
  return (
    <Modal
      title="路由分配预览"
      className="model-route-preview"
      heading={
        <>
          <span className="route-preview-icon">
            <Waypoints size={26} />
          </span>
          <span>对外模型与渠道下游模型映射矩阵</span>
        </>
      }
      subtitle="查看客户端公开请求名如何按策略分发并在各渠道中映射至真实目标模型"
      onClose={onClose}
    >
      <div className="dialog-body">
        <section
          className="route-matrix-card"
          aria-label={`${row.public_name} 路由映射`}
        >
          <header className="route-matrix-heading">
            <div>
              <Sparkles size={18} />
              <strong>{row.public_name}</strong>
              <span>
                {channelLabel} {targets} 目标分流
              </span>
            </div>
            <code
              className="route-unified-price"
              title={priceUnit(row.price)}
            >
              {!row.pricing_enabled ? "未配置定价" : row.price.tiered ? `阶梯·${row.price.tiered.tiers.length}档` : row.price.billing_type === "token"
                ? `输入 ${row.price.input_usd_per_million ?? "未设置"} / 输出 ${row.price.output_usd_per_million ?? "未设置"} ${priceUnit(row.price)}`
                : `${row.price.usd_per_request ?? "未设置"} ${priceUnit(row.price)}`}
            </code>
          </header>
          {bindings.map((b, i) => {
            const share = eligible(b) && total ? channelWeight(b) / total : 0;
            const targetTotal = b.routes
              .filter((r) => r.enabled)
              .reduce(
                (sum, r) =>
                  sum + (b.routing_strategy === "weighted" ? r.weight : 1),
                0,
              );
            return (
              <div
                className={`route-channel-row tone-${i % 2}${eligible(b) ? "" : " is-ineligible"}`}
                key={b.association_id || b.channel_id}
              >
                <div className="route-channel-name">
                  ↳{" "}
                  {channels.find((c) => c.id === b.channel_id)?.name ||
                    b.channel_id}{" "}
                  ({sharePercent(share * 100)})
                  {!eligible(b) && <small>关闭、无启用目标或协议不匹配</small>}
                </div>
                <div>
                  <span className="route-strategy-badge">
                    {row.channel_strategy === "weighted"
                      ? "权重负载"
                      : "轮询分流"}{" "}
                    {sharePercent(share * 100)}
                  </span>
                </div>
                <div
                  className="route-target-pairs"
                  aria-label="目标模型与综合分配比例"
                >
                  {b.routes.map((r, j) => {
                    const targetShare =
                      r.enabled && targetTotal
                        ? (b.routing_strategy === "weighted" ? r.weight : 1) /
                          targetTotal
                        : 0;
                    return (
                      <div
                        className="route-target-pair"
                        key={r.target_route_id || r.downstream_name}
                      >
                        <div
                          className={`route-target-line${r.enabled ? "" : " is-disabled"}`}
                        >
                          <strong>{r.downstream_name}</strong>
                          <span>
                            {!r.enabled
                              ? "已关闭"
                              : b.routing_strategy === "priority" ? priorityPosition(b, j)
                              : targetShare === 1
                                ? "独占 100%"
                                : sharePercent(targetShare * 100)}
                          </span>
                        </div>
                        <strong className="route-combined-share">
                          {b.routing_strategy === "priority" ? "条件切换" : percent(share * targetShare * 100)}
                        </strong>
                      </div>
                    );
                  })}
                  {b.routing_strategy === "priority" && <p className="hint">按优先级：{(b.target_failover_statuses ?? defaultTargetStatuses).length ? `原始 HTTP ${(b.target_failover_statuses ?? defaultTargetStatuses).join("、")} 时换目标` : "不按 HTTP 状态码换目标"}，每次从首选开始，不按比例分流。</p>}
                  {!b.routes.length && <p className="hint">未配置目标模型</p>}
                </div>
              </div>
            );
          })}
          {!bindings.length && <p className="hint">未配置渠道关联。</p>}
        </section>
        <div className="route-preview-scope">
          {row.protocols.length > 1 ? (
            <label>
              请求协议
              <select
                aria-label="预览协议"
                value={protocol}
                onChange={(e) => setProtocol(e.target.value as Protocol)}
              >
                {row.protocols.map((p) => (
                  <option key={p} value={p}>
                    {protocolNames[p]}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            <span>{protocolNames[protocol]}</span>
          )}
          <span>
            当前配置理论比例；不调用下游。故障切换与 Key
            可用情况会影响实际结果。
            {!row.pricing_enabled ? "未配置定价，不输出报价。" : ""}
          </span>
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

function BatchPrices({
  rows,
  skippedUnpriced,
  revision,
  credential,
  onClose,
  onSave,
  onError,
}: {
  rows: ModelRow[];
  skippedUnpriced: number;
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
  const fields = field === "all" ? moneyFields.filter(f => !f.startsWith("audio_")) : [field],
    unit = field === requestField ? "各模型原币种 / 次" : "各模型原币种 / 百万 Token";
  const body: BatchPriceRequest = {
    cache_write_mode:"duration",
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
      title="批量改价"
      subtitle={`只调整从报价表中勾选的${rows.length}个模型，基于当前生效报价。`}
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body batch-pricing">
        {skippedUnpriced > 0 && <p className="hint" role="status">已跳过 {skippedUnpriced} 个未定价模型；本次仅调整 {rows.length} 个已配置定价模型，不会自动开启定价。</p>}
        <div className="batch-basis">
          <strong>调整的是对上游的报价</strong>
          <span className="badge">基于配置 {revision}</span>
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
                            ? item.skipped === "tiered_requires_full_quote" ? "阶梯报价，请编辑完整阶梯；本次跳过" : item.skipped === "pricing_disabled" ? "未配置定价，不修改" : "计费方式不适用，不修改"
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
              ? "没有实际修改，不会创建新配置变更。"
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
          保存并生效
        </button>
      </div>
    </Modal>
  );
}
