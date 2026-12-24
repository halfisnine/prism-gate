import {ChannelQualityPanel} from "./channel-quality";
import { BatchMappingModal } from "./batch-mapping";
import { PricingSourcePanel, priceCurrencyLabel, priceUnit } from "./reference-pricing";
import { ConfigDeleteModal } from "./config-delete";
import { TargetProbeModal } from "./tools";
import { draftConversationImpact } from "./routing-policy";
import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import {
  Plus,
  Upload,
  Network,
  KeyRound,
  ChevronDown,
  Search,
  Layers3,
  Server,
  ShieldCheck,
  SlidersHorizontal,
  RefreshCw,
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
  Model,
} from "./contracts";
import { ErrorRulesEditor } from "./error-rules";
import { ChannelQuotaRulesEditor } from "./quota-rules";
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
const compactProtocolNames: Record<Protocol, string> = {
  openai_chat: "Chat",
  openai_responses: "Responses",
  anthropic_messages: "Claude",
  gemini: "Gemini",
};
const strategyNames = {round_robin: "轮询", weighted: "加权", priority: "优先级"};
function matchesMappedModel(model: Model, channelID: string, query: string) {
  return !query || model.public_name.toLowerCase().includes(query) || modelBindings(model).find(b => b.channel_id === channelID)?.routes.some(r => r.downstream_name.toLowerCase().includes(query));
}
export function managementError(e: unknown) {
  if (e instanceof ApiError && e.status === 409)
    return "生效配置已被其他操作修改，输入已保留。请取消并刷新后重新编辑。";
  return e instanceof Error ? e.message : "请求失败，请重试。";
}
export function ChannelsWorkspace(
  props: ManagementProps & { initialKeyPool?: boolean },
) {
  const { credential, draft, onDraft, onUnauthorized, onDirtyChange } = props;
  const [selected,setSelected]=useState<Record<string,Channel>>({});
  const [bulkDeleting,setBulkDeleting]=useState(false);
  const [deleting, setDeleting] = useState<Channel | null>(null);
  const [testChannel,setTestChannel]=useState<Channel|null>(null);
  const [pool, setPool] = useState<LogOverview | null>(null);
  const [reload, setReload] = useState(0);
  const [adapter, setAdapter] = useState("");
  const [modelQuery, setModelQuery] = useState("");
  const modelTerm = modelQuery.trim().toLowerCase();
  const [searchExpanded, setSearchExpanded] = useState<Record<string, boolean>>({});
  const modelsByChannel = useMemo(() => {
    const index = new Map<string, Model[]>();
    for (const model of draft.config.models) for (const binding of modelBindings(model)) {
      const models = index.get(binding.channel_id) ?? [];
      models.push(model); index.set(binding.channel_id, models);
    }
    return index;
  }, [draft.config.models]);
  const [batchChannel,setBatchChannel]=useState<Channel|null>(null);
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
  }, [credential, draft.revision, reload]);
  function rowFor(modelID: string): EditableModel {
    const model = draft.config.models.find((m) => m.id === modelID);
    const price = draft.config.prices.find((p) => p.model_id === modelID);
    if (!model) throw new Error("模型配置缺失，请刷新后重试。");
    return { ...model, pricing_enabled: !!price, price: price ?? { model_id: modelID, billing_type: "token", input_usd_per_million: null, output_usd_per_million: null, cache_read_usd_per_million: null, cache_write_usd_per_million: null, usd_per_request: null, free_confirmed: false } };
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
  const [editorTab, setEditorTab] = useState(
    props.initialKeyPool ? "keys" : "basic",
  );
  const [page, setPage] = useState<ChannelPage | null>(null),
    [cursor, setCursor] = useState(""),
    [previous, setPrevious] = useState<string[]>([]),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [editor, setEditor] = useState<Channel | "new" | "all" | null>(
      props.initialKeyPool ? "all" : null,
    ),
    [query, setQuery] = useState("");
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(managementError(e));
  }
  useEffect(() => {
    onDirtyChange(!!editor || !!modelEdit);
    return () => onDirtyChange(false);
  }, [!!editor, !!modelEdit, onDirtyChange]);
  useEffect(() => {
    let cancelled = false;
    setBusy(true);
    get<ChannelPage>(
      `channels?limit=50&query=${encodeURIComponent(query)}&model_query=${encodeURIComponent(modelQuery)}&adapter=${encodeURIComponent(adapter)}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      credential,
    )
      .then((data) => {
        if (!cancelled) { setPage(data); setError(""); }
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
  }, [credential, cursor, draft.revision, query, modelQuery, adapter, reload]);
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
  const matching=draft.config.channels.filter(c=>(!adapter||c.adapter===adapter)&&(c.name+" "+c.base_url).toLowerCase().includes(query.toLowerCase())&&(!modelTerm||(modelsByChannel.get(c.id)??[]).some(m=>matchesMappedModel(m,c.id,modelTerm))));
  const selectedRows=draft.config.channels.filter(c=>!!selected[c.id]);
  function openEditor(channel: Channel | "new", tab = "basic") {
    setEditorTab(tab);
    setEditor(channel);
  }

  return (
    <>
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
          <RefreshCw size={14} />
          刷新渠道
        </button>
        <button
          className="primary"
          disabled={busy}
          onClick={() => openEditor("new")}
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
          ["当前生效配置", draft.revision, "保存后立即生效"],
        ].map(([label, count, hint], i) => (
          <section className="card" key={label}>
            <div>
              <span>{label}</span>
              <p>
                <strong>{count}</strong> {hint}
              </p>
            </div>
            <span className={`channel-metric-icon metric-${i}`}>
              {i === 2 ? (
                <KeyRound size={20} />
              ) : i === 1 ? (
                <Layers3 size={20} />
              ) : i === 3 ? (
                <SlidersHorizontal size={20} />
              ) : (
                <Network size={20} />
              )}
            </span>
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
        <input
          aria-label="搜索已挂载模型"
          placeholder="搜索对外模型或下游模型"
          title="搜索已挂载的对外模型名或本渠道下游目标名，包含已关闭映射"
          maxLength={256}
          value={modelQuery}
          onChange={e => {
            setModelQuery(e.target.value);
            setSearchExpanded({});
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
                onClick={() => { setAdapter(a); setCursor(""); setPrevious([]); }}
              >
                {a || `全部 (${draft.config.channels.length})`}
              </button>
            ),
          )}
        </div>
        {!!modelTerm && <span className="channel-model-search-summary" role="status">匹配 {matching.length} 个渠道 · 下游名称仅匹配所属渠道</span>}
      </div>
      <div className="management-bulk-toolbar" aria-label="渠道批量操作">
        <button className="button" disabled={busy||!matching.length} onClick={()=>setSelected(Object.fromEntries(matching.map(c=>[c.id,c])))}>全选筛选结果（{matching.length}）</button>
        <button className="button" disabled={busy||!selectedRows.length} onClick={()=>setSelected({})}>取消选择</button>
        <span>已选 {selectedRows.length} 个渠道{selectedRows.some(c=>!matching.some(v=>v.id===c.id))&&`（筛选外 ${selectedRows.filter(c=>!matching.some(v=>v.id===c.id)).length} 个）`}</span>
        <button className="button danger" disabled={busy||!selectedRows.length} onClick={()=>setBulkDeleting(true)}>批量删除（{selectedRows.length}）</button>
      </div>
      {error && (
        <div className="error" role="alert">
          {error}
        </div>
      )}
      {
        <>
        <div className="channel-list-columns" aria-hidden="true">
          <span>渠道信息</span>
          <span>启用状态</span>
          <span>操作</span>
        </div>
        <div className="channel-groups">
          {shown.map((ch) => {
            const channelModels = modelsByChannel.get(ch.id) ?? [];
            const models = channelModels.filter(m => matchesMappedModel(m, ch.id, modelTerm));
            const isExpanded = modelTerm ? searchExpanded[ch.id] !== false : !!expanded[ch.id];
            const channelPool = pool?.key_pool_known ? pool.channels.find(c => c.id === ch.id) : undefined;
            const keyPoolStatus = channelPool ? `${channelPool.available}/${channelPool.keys} 已确认可用${channelPool.unknown ? " · 含未知状态" : ""}` : "状态未知";
            return (
              <section className="card channel-group" key={ch.id}>
                <div className="channel-group-head">
                  <button
                    className="group-toggle"
                    aria-label={`${isExpanded ? "收起" : "展开"}渠道 ${ch.name}`}
                    aria-expanded={isExpanded}
                    onClick={() =>
                      (modelTerm ? setSearchExpanded : setExpanded)((v) => ({
                        ...v,
                        [ch.id]: !isExpanded,
                      }))
                    }
                  >
                    <ChevronDown
                      size={16}
                      className={isExpanded ? "rotated" : ""}
                    />
                  </button>
                  <span
                    className={`channel-provider-icon provider-${ch.adapter}`}
                  >
                    <Server size={21} />
                  </span>
                  <div className="channel-identity">
                    <div className="channel-name-line">
                      <input className="channel-selection" type="checkbox" aria-label={`选择渠道 ${ch.name}`} disabled={busy} checked={!!selected[ch.id]} onChange={e=>setSelected(prev=>{const next={...prev};if(e.target.checked)next[ch.id]=ch;else delete next[ch.id];return next;})}/>
                      <strong>{ch.name}</strong>
                      <span className="badge">{ch.adapter}</span>
                      <span className="channel-protocols" title={ch.protocols.map((p) => protocolNames[p]).join(" / ")}>
                        {ch.protocols.map((p) => compactProtocolNames[p]).join(" · ")}
                      </span>
                      {ch.ip_rewrite.enabled && (
                        <span className="badge green">
                          IP 声明已开启 ·{" "}
                          {Object.keys(ch.ip_rewrite.bindings).length} 个绑定
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="channel-enable-cell">
                    <span className="channel-enable-caption">启用状态</span>
                    <input
                      className="channel-toggle-input"
                      type="checkbox"
                      role="switch"
                      aria-label={`渠道 ${ch.name} 启用状态`}
                      title="控制整个渠道，影响所有关联模型；修改后立即生效"
                      checked={ch.enabled}
                      disabled={busy}
                      onChange={() => void toggle(ch)}
                    />
                    <span className={ch.enabled ? "is-enabled" : "is-disabled"}>
                      {ch.enabled ? "已启用" : "已停用"}
                    </span>
                  </div>
                  <div className="row-actions">
                    <button className="button" aria-label={`测试渠道 ${ch.name}`} onClick={()=>setTestChannel(ch)}>测试</button>
                    <button
                      className="button channel-key-pill"
                      aria-label="渠道设置"
                      title={`配置渠道与管理 Key · ${keyPoolStatus}`}
                      onClick={() => openEditor(ch, "keys")}
                    >
                      渠道设置
                    </button>
                    <button
                      className="button"
                      onClick={() => void editMapping("", ch.id)}
                    >
                      挂载模型
                    </button>
                    <button className="button" aria-label={`批量映射 ${ch.name}`} onClick={()=>setBatchChannel(ch)}>批量映射定价</button>
                    <button className="text-link danger" disabled={busy} aria-label={`删除渠道 ${ch.name}`} onClick={() => setDeleting(ch)}>删除</button>
                  </div>
                </div>
                {isExpanded && (
                  <div className="table-scroll">
                    <div className="channel-table-caption">
                      <b>已挂载模型（{channelModels.length}）{!!modelTerm && ` · 匹配 ${models.length} 个`}</b>
                      <span>配置占比按行内协议计算</span>
                    </div>
                    <table className="channel-mapping-table">
                      <thead>
                        <tr>
                          <th>对外模型</th>
                          <th>正式报价</th>
                          <th>渠道分流 / 目标调度</th>
                          <th>目标模型</th>
                          <th>关联状态</th>
                          <th>操作</th>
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
                                <div className="channel-model-identity">
                                <strong>
                                  <span
                                    className={`status-dot ${binding.enabled ? "" : "off"}`}
                                  />
                                  {m.public_name}
                                </strong>
                                <span className="protocol-tag" title={m.protocols.map((p) => protocolNames[p]).join(" / ")}>
                                  {m.protocols
                                    .map((p) => compactProtocolNames[p])
                                    .join(" · ")}
                                </span>
                                </div>
                              </td>
                              <td>
                                {!price ? <span className="hint" title="可正常调用，不输出报价">未配置定价</span> : price.billing_type === "request"
                                  ? <span className="channel-price-summary">{price.usd_per_request ?? "—"} {priceCurrencyLabel(price)}/次</span>
                                  : <span className="channel-price-summary">
                                    <span>输入 {price.input_usd_per_million ?? "—"}</span>
                                    <span>输出 {price.output_usd_per_million ?? "—"}</span>
                                    {price.cache_read_usd_per_million != null && <span>缓存读 {price.cache_read_usd_per_million}</span>}
                                    {price.cache_write_usd_per_million != null && <span>缓存写 {price.cache_write_usd_per_million}</span>}
                                    {price.audio_input_usd_per_million != null && <span>音频输入 {price.audio_input_usd_per_million}</span>}
                                    {price.audio_output_usd_per_million != null && <span>音频输出 {price.audio_output_usd_per_million}</span>}
                                    <span className="hint">{priceUnit(price)}</span>
                                  </span>}
                              </td>
                              <td>
                                <span className="channel-routing-summary">
                                  {m.channel_strategy !== "priority" && <span title={`按 ${protocolNames[m.protocols[0]]} 计算的配置占比，非实时流量；其他协议的占比可能不同。`}>
                                    {compactProtocolNames[m.protocols[0]]} <b>{share.toFixed(1)}%</b>
                                  </span>}
                                  <span>渠道{strategyNames[m.channel_strategy ?? "round_robin"]}</span>
                                  <span>目标{strategyNames[binding.routing_strategy]}</span>
                                </span>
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
                                  {binding.enabled ? "启用" : "关闭"}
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
                        {modelTerm ? "未找到匹配的已挂载模型，请调整模型搜索条件。" : "尚未关联对外模型，可在模型与报价中配置。"}
                      </div>
                    )}
                  </div>
                )}
              </section>
            );
          })}
          {!shown.length && (
            <section className="card empty">
              {busy ? "读取中…" : modelTerm || query || adapter ? "未找到匹配的渠道或已挂载模型，请调整筛选条件。" : "暂无渠道，点击新增渠道开始配置。"}
            </section>
          )}
        </div>
        </>
      }
      <section className="card management-table-card">
        <div className="table-pagination">
          <span>{modelTerm || query || adapter ? `匹配 ${matching.length} 个渠道 / 共 ${draft.config.channels.length} 个` : `共 ${draft.config.channels.length} 个渠道`} · 每页最多50个</span>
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
      {batchChannel&&<BatchMappingModal channel={batchChannel} credential={credential} draft={draft} onSaved={saved} onClose={()=>setBatchChannel(null)} onError={fail}/>}
 {bulkDeleting && <ConfigDeleteModal entity={selectedRows.map(ch=>({kind:"channel" as const,id:ch.id,name:ch.name}))} draft={draft} revision={draft.revision} credential={credential} onClose={()=>setBulkDeleting(false)} onDeleted={async next=>{setBulkDeleting(false);setSelected({});await saved(next);}} onError={fail}/>}
 {deleting && <ConfigDeleteModal entity={{kind:"channel",id:deleting.id,name:deleting.name}} draft={draft} revision={page?.draft_revision ?? draft.revision} credential={credential} onClose={() => setDeleting(null)} onDeleted={async next => { setDeleting(null); await saved(next); }} onError={fail}/>}
      {testChannel&&<TargetProbeModal channel={testChannel} model="" credential={credential} draft={draft} onClose={()=>setTestChannel(null)} onError={e=>{if(e instanceof ApiError&&e.status===401)onUnauthorized();}}/>}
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
      {editor && (
        <ChannelEditor
          {...props}
          row={typeof editor === "object" ? editor : undefined}
          allKeys={editor === "all"}
          revision={page?.draft_revision ?? draft.revision}
          initialTab={editorTab}
          onSelectChannel={(id) => {
            const channel = draft.config.channels.find((c) => c.id === id);
            setEditorTab("keys");
            setEditor(channel ?? "all");
          }}
          onSave={saved}
          onClose={() => {
            setEditor(null);
            setReload((v) => v + 1);
          }}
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
type ChannelEditorProps = ManagementProps & {
  row?: Channel;
  allKeys?: boolean;
  initialTab?: string;
  onSelectChannel: (id: string) => void;
  revision: number;
  onSave: (d: Draft) => Promise<void>;
  onClose: () => void;
  onError: (e: unknown) => void;
};
function ChannelEditor(props: ChannelEditorProps) {
  const { row, allKeys } = props;
  const [tab, setTab] = useState(props.initialTab ?? "basic");
  const closeGuard = useRef<(() => void) | null>(null);
  return (
    <Modal
      drawer
      className={`channel-config-drawer${tab === "keys" ? " channel-key-drawer" : ""}`}
      title={row || allKeys ? "渠道配置与凭据池" : "新增下游渠道"}
      heading={
        <>
          <Layers3 size={21} />
          {row || allKeys ? (
            <>
              渠道配置与凭据池{" "}
              <span className="badge">{row?.name ?? "全部渠道"}</span>
            </>
          ) : (
            "新增下游渠道"
          )}
        </>
      }
      subtitle={
        row || allKeys ? (
          <>
            {row?.base_url ?? "全部渠道凭据"} ·{" "}
            <strong>Key 启停即时生效</strong>
            ，配置及成员变更保存后生效
          </>
        ) : (
          "可先在 Key 页签录入凭据，与渠道一起保存并生效。"
        )
      }
      onClose={() => closeGuard.current?.()}
    >
      <ChannelEditorForm
        key={row?.id ?? (allKeys ? "all" : "new")}
        {...props}
        closeGuard={closeGuard}
        onTabChange={setTab}
      />
    </Modal>
  );
}
function ChannelEditorForm({
  row,
  allKeys = false,
  closeGuard,
  onTabChange,
  revision: initialRevision,
  credential,
  draft,
  onDraft,
  onUnauthorized,
  onSelectChannel,
  onSave,
  onClose,
  onError,
  initialTab = "basic",
}: ChannelEditorProps & {
  closeGuard: RefObject<(() => void) | null>;
  onTabChange: (tab: string) => void;
}) {
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [testCandidate,setTestCandidate]=useState<ChannelWrite|null>(null);
  const [revision, setRevision] = useState(initialRevision);
  const [keyDirty, setKeyDirty] = useState(false);
  const [sourceState, setSourceState] = useState({dirty: false, busy: false});
 const [qualityState,setQualityState]=useState({dirty:false,busy:false});
  const channelBaseline = useRef(row);
  const [initialKeyText, setInitialKeyText] = useState("");
  const [initialKeyName, setInitialKeyName] = useState("");
  const [initialKeyNote, setInitialKeyNote] = useState("");
  const [name, setName] = useState(row?.name || ""),
    [adapter, setAdapter] = useState(row?.adapter || "newapi"),
    [url, setURL] = useState(row?.base_url || ""),
    [enabled, setEnabled] = useState(row?.enabled ?? true),
    [protocols, setProtocols] = useState<Protocol[]>(
      row?.protocols || ["openai_chat"],
    );
  const [tab, setTab] = useState(initialTab),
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
  const [quotaRecognitionMode, setQuotaRecognitionMode] = useState(row?.quota_mode || "");
  const initialQuotaRules = useRef(quotaRules);
  const [errorSection, setErrorSection] = useState("quota");
  const [quotaLoading, setQuotaLoading] = useState(!row && !allKeys);
  const [quotaLoadError, setQuotaLoadError] = useState("");
  const [quotaReload, setQuotaReload] = useState(0);
  useEffect(() => {
    if (row || allKeys) return;
    let active = true;
    setQuotaLoading(true);
    setQuotaLoadError("");
    send<Channel["quota_rules"]>("quota-rules/defaults", credential, "POST", {
      adapter,
    })
      .then((r) => {
        if (active) {
          initialQuotaRules.current = r;
          setQuotaRules(r);
          setQuotaLoading(false);
        }
      })
      .catch((e) => {
        if (active) setQuotaLoadError(String(e));
      });
    return () => {
      active = false;
    };
  }, [adapter, quotaReload]);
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
  const fields = JSON.stringify([
    name,
    adapter,
    url,
    enabled,
    protocols,
    mode,
    attempts,
    timeouts,
    headerText,
    removeText,
    ipEnabled,
    ipHeaders,
    addresses,
    ipText,
    rebind,
    errorRules,
    quotaMode,
    quotaRecognitionMode,
    quotaMessage,
    initialKeyText, initialKeyName, initialKeyNote,
  ]);
  const originalFields = useRef(fields);
  const configDirty =
    fields !== originalFields.current ||
    JSON.stringify(quotaRules) !== JSON.stringify(initialQuotaRules.current);
  function channelSignature(channel?: Channel) {
    return JSON.stringify(
      channel && {
        ...channel,
        ip_rewrite: { ...channel.ip_rewrite, bindings: {} },
      },
    );
  }
  function keysChanged(next: Draft) {
    // Key-only changes may advance the draft without discarding local channel edits.
    // A concurrent channel edit must still conflict rather than be overwritten.
    if (
      channelSignature(channelBaseline.current) ===
      channelSignature(next.config.channels.find((c) => c.id === row?.id))
    )
      setRevision(next.revision);
    onDraft(next);
  }
  function independentSaved(next: Draft,field:"pricing_source"|"quality_source") {
    // Accept only our pricing-source change; unrelated concurrent channel edits
    // must still fail CAS when the local channel configuration is saved.
    const updated = next.config.channels.find(c => c.id === row?.id);
    if (updated && channelBaseline.current && channelSignature({...updated, [field]: channelBaseline.current[field]}) === channelSignature(channelBaseline.current)) {
      channelBaseline.current = updated;
      setRevision(next.revision);
    }
    onDraft(next);
  }
  function closeEditor() {
    if (busy || keyDirty || sourceState.busy || qualityState.busy) return;
    if ((configDirty || sourceState.dirty || qualityState.dirty) && !window.confirm("放弃当前未保存的渠道配置、价格来源或质量设置并关闭？"))
      return;
    onClose();
  }
  function selectChannel(id: string) {
    if (keyDirty || busy || sourceState.busy || qualityState.busy || ruleEditing) return false;
    if (
      (configDirty || sourceState.dirty || qualityState.dirty) &&
      !window.confirm("切换渠道会放弃当前未保存的渠道配置、价格来源或质量设置，是否继续？")
    )
      return false;
    onSelectChannel(id);
  }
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
  async function save(test=false) {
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
    const initialKeys = initialKeyText.split(/\r?\n/).map(v=>v.trim()).filter(Boolean);
    if (!row && (new TextEncoder().encode(initialKeyText).length > 1<<20 || initialKeys.length > 1000 || initialKeys.some(v=>v.length>8192 || /[^\x21-\x7e]/.test(v)))) {
      setError("Key须为不含空白的可见ASCII字符，单个最多8192字节、最多1000行，总大小不超过1MiB。");
      setTab("keys"); return;
    }
    const body: ChannelWrite = {
      draft_revision: revision,
      ...(!row ? {initial_keys:initialKeys.map(credential=>({credential,name:initialKeyName.trim(),note:initialKeyNote}))} : {}),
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
      ...(quotaRecognitionMode ? {quota_mode: quotaRecognitionMode} : {}),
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
    if(test){setTestCandidate(body);return;}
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
  useEffect(() => {
    closeGuard.current = closeEditor;
    return () => {
      closeGuard.current = null;
    };
  });
  useEffect(() => onTabChange(tab), [tab, onTabChange]);
  return (
    <>
      <div className="tabs channel-tabs">
        {[
          ["keys", "凭据与 Key 池"],
          ["basic", "基本配置"],
          ["pricing", "价格来源"],
          ["quality", "渠道质量"],
          ["routing", "调度策略"],
          ["headers", "请求头与 IP"],
          ["error", "错误处理"],
        ].map(([id, label]) => (
          <button
            key={id}
            disabled={
              busy ||
              sourceState.busy || qualityState.busy ||
              keyDirty ||
              ruleEditing ||
              (allKeys && id !== "keys")
            }
            title={
              allKeys && id !== "keys"
                ? "请选择具体渠道后编辑配置"
                : undefined
            }
            className={tab === id ? "active" : ""}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>
      <div
        className={`dialog-body${tab === "keys" ? " key-workspace-body" : ""}`}
        style={tab === "pricing" || tab === "quality" ? {display: "none"} : undefined}
      >
        {!row && !allKeys && <section hidden={tab !== "keys"} className="initial-channel-keys">
          <p className="hint">Key 暂存在本次表单中，与渠道一起保存并生效；切换页签保留，取消不写入。重复 Key 自动合并。最多1000个、文件最多1MiB。</p>
          <label>Key（每行一个）<textarea aria-label="新渠道 Key（每行一个）" autoComplete="off" spellCheck={false} rows={7} value={initialKeyText} onChange={e=>setInitialKeyText(e.target.value)}/></label>
          <label className="button file-button">从文本文件读取<input type="file" aria-label="新渠道 Key 文件" accept=".txt,text/plain" onChange={async e=>{
            const file=e.target.files?.[0]; if(!file)return;
            if(file.size>1<<20){setError("Key文件不能超过1MiB。");return;}
            try{setInitialKeyText(await file.text());setError("");}catch{setError("读取Key文件失败。");}
            e.target.value="";
          }}/></label>
          <p className="hint">已填写 {new Set(initialKeyText.split(/\r?\n/).map(v=>v.trim()).filter(Boolean)).size} 个不同 Key。</p>
          <label>Key 名称（可选，统一应用）<input aria-label="新渠道 Key 名称" value={initialKeyName} onChange={e=>setInitialKeyName(e.target.value)}/></label>
          <label>Key 备注（可选，统一应用）<input aria-label="新渠道 Key 备注" value={initialKeyNote} onChange={e=>setInitialKeyNote(e.target.value)}/></label>
        </section>}
        {(row || allKeys) && (
          <div hidden={tab !== "keys"}>
            <div className="key-policy-note">
              <ShieldCheck size={19} />
              <div>
                <strong>凭据生效规则：Key 启停即时生效</strong>
                ；录入、退役和备注等配置保存后立即生效。
                未开启保护的 Key 仅在明确欠费时自动停用；已有 Responses 会话固定原渠道、原目标、原
                Key。
              </div>
            </div>
            <KeysWorkspace
              credential={credential}
              draft={draft}
              onDraft={keysChanged}
              onUnauthorized={onUnauthorized}
              onDirtyChange={setKeyDirty}
              initialChannel={row?.id ?? ""}
              onChannelChange={selectChannel}
            />
          </div>
        )}
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {quotaLoadError && (
          <div className="error" role="alert">
            {quotaLoadError}
            <button
              className="button"
              onClick={() => setQuotaReload((n) => n + 1)}
            >
              重新加载预置规则
            </button>
          </div>
        )}
        {quotaLoading && !quotaLoadError && (
          <p className="hint">读取适用欠费规则中…</p>
        )}
        {tab === "basic" && (
          <>
            <div className="channel-basic-fields">
              <label>
                渠道名称
                <input
                  aria-label="渠道名称"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <div className="channel-connection-fields">
                <label>
                  下游适配器
                  <select
                    aria-label="下游适配器"
                    value={adapter}
                    onChange={(e) => {
                      if (
                        !row &&
                        quotaRules.length &&
                        !window.confirm(
                          "切换渠道类型将重新载入该类型的默认欠费规则，继续？",
                        )
                      )
                        return;
                      setAdapter(e.target.value as Channel["adapter"]);
                    }}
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
              <div className="channel-field-label">协议能力</div>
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
              {protocols.includes("openai_responses") && <p className="hint responses-restriction">Responses 续接固定原渠道、目标和 Key；修改渠道地址、接入方式或停用渠道后立即生效，可能使已有续接不可用。</p>}
              <label className="checkbox-label channel-enabled-row">
                <span>
                  渠道开启状态 <small>保存后立即生效</small>
                </span>
                <input
                  aria-label="渠道开启（当前配置）"
                  className="channel-toggle-input"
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
              </label>
            </div>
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
                        {draft.config.channels.find((c) => c.id === row?.id)
                          ?.ip_rewrite.bindings[k.id] || "未绑定"}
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
            <div className="tabs error-processing-tabs">
              <button
                className={errorSection === "quota" ? "selected" : ""}
                disabled={ruleEditing}
                onClick={() => setErrorSection("quota")}
              >
                欠费识别
              </button>
              <button
                className={errorSection === "messages" ? "selected" : ""}
                onClick={() => setErrorSection("messages")}
              >
                最终错误消息
              </button>
            </div>
            {errorSection === "quota" ? (
              quotaLoading ? null : (
                <ChannelQuotaRulesEditor
                  mode={quotaRecognitionMode}
                  onModeChange={setQuotaRecognitionMode}
                  globalRules={draft.config.settings.global_quota_rules?.[adapter] || []}
                  credential={credential}
                  adapter={adapter}
                  value={quotaRules}
                  onChange={setQuotaRules}
                  onEditingChange={setRuleEditing}
                />
              )
            ) : (
              <>
                <h3>欠费最终失败消息</h3>
                <p className="hint">
                  仅在最终原因为已确认欠费时适用。关闭消息替换不会关闭欠费识别或阻止
                  Key 停用。模型路由不可用只使用全局对应消息。
                </p>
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
                      : {
                          enabled: quotaMode === "custom",
                          message: quotaMessage,
                        }
                  }
                  onEditingChange={setRuleEditing}
                />
              </>
            )}
          </>
        )}
      </div>
      <section className="channel-pricing-tab pricing-source-dialog" hidden={tab !== "pricing"} aria-label="渠道价格来源">
        {row && (row.adapter === "newapi" || row.adapter === "sub2api") ? <PricingSourcePanel
          channel={row} credential={credential} draft={{...draft, revision}}
          onSaved={d=>independentSaved(d,"pricing_source")} onClose={closeEditor} onError={onError}
          onStateChange={setSourceState}
        /> : <div className="dialog-body"><p className="hint">{!row ? "请先保存渠道，再配置价格来源。" : "当前 NewAPI 和 Sub2API 渠道支持价格来源。"}</p></div>}
      </section>
      <section className="channel-quality-tab" hidden={tab!=="quality"} aria-label="渠道质量设置">{row&&row.adapter==="newapi"?<ChannelQualityPanel channel={row} credential={credential} draft={{...draft,revision}} active={tab==="quality"} onSaved={d=>independentSaved(d,"quality_source")} onClose={closeEditor} onError={onError} onStateChange={setQualityState}/>:<div className="dialog-body"><p className="hint">{!row?"请先保存渠道，再配置渠道质量。":"当前仅支持 NewAPI 性能统计接口，其他渠道类型暂未适配。"}</p></div>}</section>
      {tab !== "pricing" && tab!=="quality" && <div className="dialog-footer">
        {row && <button className="text-link danger" disabled={busy || keyDirty || sourceState.busy || qualityState.busy} onClick={() => setDeleteOpen(true)}>删除渠道</button>}
        {tab === "keys" && (row || allKeys) ? (
          <>
            <span className="hint">
              Key 启停即时生效 · 配置及成员变更保存后生效
              {configDirty ? " · 有未保存的渠道配置" : ""}
              {sourceState.dirty ? " · 有未保存的价格来源设置" : ""}
            </span>
            <button
              className="button"
              disabled={keyDirty || busy}
              onClick={closeEditor}
            >
              返回渠道列表
            </button>
          </>
        ) : (
          <>
            {sourceState.dirty && <span className="hint">价格来源有未保存更改，请先保存来源配置或导入价格快照。</span>}
            <button className="button" disabled={busy || sourceState.busy || qualityState.busy} onClick={closeEditor}>
              取消
            </button>
            {row && <button className="button" disabled={busy || maxSeconds===null || ruleEditing || quotaLoading} onClick={() => void save(true)}>测试本次编辑</button>}
            <button
              className="primary"
              disabled={
                busy || sourceState.busy || sourceState.dirty || qualityState.busy || qualityState.dirty || maxSeconds === null || ruleEditing || quotaLoading
              }
              title={qualityState.dirty?"请先保存质量设置":sourceState.dirty ? "请先保存来源配置或导入价格快照" : undefined}
              onClick={() => void save()}
            >
              保存并生效
            </button>
          </>
        )}
      </div>}
      {deleteOpen && row && <ConfigDeleteModal entity={{kind:"channel",id:row.id,name:row.name}} draft={draft} revision={revision} credential={credential} onClose={() => setDeleteOpen(false)} onDeleted={onSave} onError={onError}/>}
      {testCandidate && row && <TargetProbeModal channel={{...row,protocols:testCandidate.protocols}} model="" candidate={testCandidate} credential={credential} draft={{...draft,revision}} onClose={() => setTestCandidate(null)} onError={onError}/>}
    </>
  );
}
