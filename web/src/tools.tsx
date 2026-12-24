import {useTargetFilter,TargetFilterControls} from "./target-filter";
import { useModelDiscovery } from "./model-discovery-cache";
import { ProbeChat } from "./probe-chat";
import { ModelTargetPicker } from "./model-target-picker";

import { modelBindings } from "./model-bindings";
import { useEffect, useState } from "react";
import { get, send } from "./api";
import type {
  Channel,
  ChannelWrite,
  Draft,
  Protocol,
  DiscoveredModel,
  DiscoveryResult,
  ProbeResult,
  KeyView,
  KeyPage,
} from "./contracts";
import { Modal } from "./ui";
import { billingLabels, sourceBilling, useSourcePrices, type BillingKind } from "./source-prices";
const names: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat",
  openai_responses: "Responses",
  anthropic_messages: "Claude Messages",
  gemini: "Gemini",
};
type Common = {
  credential: string;
  draft: Draft;
  onClose: () => void;
  onError: (e: unknown) => void;
};
export function DiscoveryModal({
  channel,
  credential,
  draft,
  onClose,
  onError,
  onSelect,
}: Common & {
  channel: Channel;
  onSelect?: (models: DiscoveredModel[]) => void;
}) {
  const [protocol, setProtocol] = useState<Protocol>(channel.protocols[0]),
    [key, setKey] = useState(""),
    [selected, setSelected] = useState<Record<string, DiscoveredModel>>({}),
    [selectionNotice, setSelectionNotice] = useState(""),
    [billingFilter, setBillingFilter] = useState<BillingKind | "">(""),
    [page, setPage] = useState(0);
  const {result, error, busy, refresh} = useModelDiscovery(channel, draft, credential, !!onSelect);
  const prices = useSourcePrices([channel], draft, credential);
  const sourceFor = (name: string) => prices.snapshots[channel.id]?.items.find(p => p.model_name === name);
  async function discover() {
    setSelected({});
    setSelectionNotice("");
    await refresh(protocol, key);
    setPage(0);
  }
  const targetFilter=useTargetFilter(result?.items??[],channel.id,draft);
  const rows=targetFilter.filtered.filter(m=>!billingFilter||sourceBilling(sourceFor(m.name))===billingFilter),picked=Object.values(selected);
  function clearFilteredSelection(kind:'mapping'|'search'='search'){if(kind==='mapping')setSelected({});setPage(0);setSelectionNotice('');}
  const selectionLimit = 128;
  function selectAll() {
    const next = { ...selected };
    for (const model of rows) {
      if (Object.keys(next).length >= selectionLimit) break;
      next[model.name] = model;
    }
    const remaining = rows.filter(model => !next[model.name]).length;
    setSelected(next);
    setSelectionNotice(remaining ? `已达到单次${selectionLimit}个上限，当前筛选还有${remaining}个未选；可分批添加。` : "");
  }
  return (
    <Modal
      drawer
      title="下游模型发现"
      subtitle={channel.name}
      onClose={onClose}
    >
      <div className="dialog-body">
        <p className="hint">
          模型按渠道发现；计费方式按本渠道价格目录匹配，未知不影响选择。读取已有价格不访问外部来源，获取价格需点击下方按钮。
        </p>
        <div className="form-grid">
          <label>
            发现协议
            <select
              aria-label="发现协议"
              value={protocol}
              disabled={busy}
              onChange={(e) => {
                setProtocol(e.target.value as Protocol);
                setSelected({});
                setSelectionNotice("");
              }}
            >
              {channel.protocols.map((p) => (
                <option key={p} value={p}>
                  {names[p]}
                </option>
              ))}
            </select>
          </label>
          <label>
            使用Key
            <select
              aria-label="发现使用Key"
              value={key}
              disabled={busy}
              onChange={(e) => setKey(e.target.value)}
            >
              <option value="">渠道第一个Key</option>
              {draft.config.keys
                .filter((k) => k.channel_id === channel.id)
                .map((k) => (
                  <option key={k.id} value={k.id}>
                    {k.name}
                  </option>
                ))}
            </select>
          </label>
        </div>
        <button
          className="button"
          disabled={busy}
          onClick={() => void discover()}
        >
          {busy ? "正在拉取（最多30秒）…" : result ? "刷新模型" : "拉取下游模型"}
        </button>
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        <div className="discovery-selection-toolbar">
          <label>计费方式<select aria-label="发现计费方式" value={billingFilter} onChange={e => {setBillingFilter(e.target.value as BillingKind | ""); clearFilteredSelection();}}>
            <option value="">全部计费方式</option>{Object.entries(billingLabels).map(([value,label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          <button className="button" disabled={prices.loading || !channel.pricing_source} onClick={() => void prices.refresh()}>{prices.loading ? "正在读取价格…" : "获取价格信息"}</button>
          <span className="hint">{!channel.pricing_source ? '未配置价格来源，计费方式显示未知。' : prices.errors[channel.id] ? `价格读取失败：${prices.errors[channel.id]}；仍可选择模型。` : prices.snapshots[channel.id] ? `价格获取时间：${prices.snapshots[channel.id].fetched_at}` : '尚无价格信息，仍可选择模型。'}</span>
        </div>
        {result && (
          <>
            <p className="hint">
              发现{result.items.length}个模型 · {result.duration_ms}ms
              {result.truncated ? " · 结果达到上限，可继续手工添加" : ""}
              。清单按渠道共用，协议能力按发现结果展示，需实际拨测确认。
            </p>
            <TargetFilterControls filter={targetFilter} onChange={clearFilteredSelection} searchLabel="搜索发现模型"/>
            <div className="discovery-selection-toolbar">
              <button className="button" disabled={busy || !rows.length || rows.every(model => !!selected[model.name]) || picked.length >= selectionLimit} onClick={selectAll}>全选</button>
              <button className="button" disabled={busy || targetFilter.pending || !!targetFilter.error || !picked.length} onClick={() => { setSelected({}); setSelectionNotice(""); }}>取消全选</button>
              <span className="hint">全选当前筛选结果（含其他页），单次最多{selectionLimit}个。</span>
            </div>
            {selectionNotice && <p className="hint" role="status">{selectionNotice}</p>}
            <div className="table-scroll">
              <table className="discovery-model-table">
                <thead>
                  <tr>
                    <th>选择</th>
                    <th>下游模型名称</th>
                    {targetFilter.mapping !== "unmapped" && <th>已映射对外模型</th>}
                    <th>计费方式</th>
                    <th>协议能力</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.slice(page * 50, page * 50 + 50).map((m) => (
                    <tr key={m.name}>
                      <td>
                        <input
                          type="checkbox"
                          aria-label={`选择发现模型 ${m.name}`}
                          checked={!!selected[m.name]}
                          disabled={busy || (!selected[m.name] && picked.length >= selectionLimit)}
                          onChange={(e) => {
                            setSelectionNotice("");
                            setSelected((s) => {
                              const next = { ...s };
                              if (e.target.checked) next[m.name] = m;
                              else delete next[m.name];
                              return next;
                            });
                          }}
                        />
                      </td>
                      <td>{m.name}</td>
                      {targetFilter.mapping !== "unmapped" && <td>{targetFilter.mappedModels.get(m.name)?.map(model => model.public_name).join(" / ") || "未映射"}</td>}
                      <td title={sourceFor(m.name)?.error || (sourceFor(m.name) ? '来自本渠道价格目录' : '价格目录尚未提供可确认的计费方式')}>{billingLabels[sourceBilling(sourceFor(m.name))]}</td>
                      <td>
                        {m.protocols.map((p) => names[p]).join(" / ")}
                        {!m.reported_capabilities && "（待验证）"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="table-pagination">
              <span>已选{picked.length}个</span>
              <button
                className="button"
                disabled={!page}
                onClick={() => setPage(page - 1)}
              >
                上一页
              </button>
              <button
                className="button"
                disabled={(page + 1) * 50 >= rows.length}
                onClick={() => setPage(page + 1)}
              >
                下一页
              </button>
            </div>
            {!onSelect && picked.length > 0 && (
              <label>
                所选模型名（可复制到模型配置）
                <textarea
                  aria-label="所选发现模型名"
                  readOnly
                  value={picked.map((m) => m.name).join("\n")}
                />
              </label>
            )}
          </>
        )}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          关闭
        </button>
        {onSelect && (
          <button
            className="primary"
            disabled={busy || targetFilter.pending || !!targetFilter.error || !picked.length}
            onClick={() => onSelect(picked)}
          >
            将所选加入目标路由
          </button>
        )}
      </div>
    </Modal>
  );
}
export function ProbeModal({
  row,
  channel,
  credential,
  draft,
  onClose,
  onError,
  initialModel,
  initialProtocol,
  candidate,
}: Common & {
  row: KeyView;
  channel: Channel;
  initialModel?: string;
  initialProtocol?: Protocol;
  candidate?: ChannelWrite;
}) {
  const [protocol, setProtocol] = useState<Protocol>(
      initialProtocol ?? channel.protocols[0],
    ),
    [model, setModel] = useState(
      initialModel ??
        (draft.config.models
          .flatMap((m) => modelBindings(m))
          .find((b) => b.channel_id === channel.id)
          ?.routes.find((r) => r.enabled)?.downstream_name ||
          ""),
    ),
    [busy, setBusy] = useState(false);
  return (
    <Modal
      title="Key 拨测"
      className="key-probe-modal"
      subtitle={row.name}
      onClose={onClose}
    >
      <div className="dialog-body">
        <p className="hint">
          {candidate ? "使用本次编辑的渠道配置" : "使用当前生效的渠道配置"}，固定当前 Key，最多60秒，不重试或切换。不改变Key启停状态，记录为渠道测试，不计入业务统计。
        </p>
        <p>{candidate ? "本次编辑 · 基于" : "当前生效配置"} v{draft.revision}</p>
        <div className="form-grid">
          <label>
            协议
            <select
              aria-label="拨测协议"
              value={protocol}
              disabled={busy}
              onChange={(e) => setProtocol(e.target.value as Protocol)}
            >
              {channel.protocols.map((p) => (
                <option key={p} value={p}>
                  {names[p]}
                </option>
              ))}
            </select>
          </label>
          <label>
            下游模型
            <ModelTargetPicker channel={channel} draft={draft} credential={credential}
              label="拨测下游模型" value={model} onChange={setModel} disabled={busy} browseAllOnOpen/>
          </label>
        </div>
        <p className="hint">当前Key：{row.enabled ? "已启用" : "已停用"}；拨测成功也不会自动启用。</p>
        <ProbeChat key={`${row.id}/${protocol}/${model}`} path={`keys/${row.id}/probe`}
          payload={{draft_revision:draft.revision,protocol,model,...(candidate?{candidate}:{})}}
          credential={credential} draft={draft} timeoutMS={65000} actionLabel="开始拨测"
          disabled={!model.trim()} onBusy={setBusy} onError={onError}/>
      </div>
      <div className="dialog-footer"><button className="button" onClick={onClose}>关闭</button></div>
    </Modal>
  );
}
export function CatalogPreview({
  credential,
  onClose,
  onError,
}: {
  credential: string;
  onClose: () => void;
  onError: (e: unknown) => void;
}) {
  const [value, setValue] = useState<{
      config_version: number;
      models: { data: unknown[] };
      pricing: { data: unknown[] };
    } | null>(null),
    [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    get<{ config_version: number; models: { data: unknown[] }; pricing: { data: unknown[] } }>(
      "catalog-preview",
      credential,
    )
      .then((v) => {
        if (active) setValue(v);
      })
      .catch((e) => {
        if (active) {
          setError(e instanceof Error ? e.message : "读取失败");
          onError(e);
        }
      });
    return () => {
      active = false;
    };
  }, [credential]);
  return (
    <Modal drawer title="报价同步预览" onClose={onClose}>
      <div className="dialog-body">
        <p className="hint">
          预览全部当前生效配置的模型与报价输出，不受列表勾选或筛选影响。未定价模型继续出现在模型列表中，报价输出跳过；不会向外部服务发送或写入配置。
        </p>
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {value ? (
          <>
            <p>生效配置 v{value.config_version}</p>
            <p role="status">共 {value.models.data.length} 个模型 · 输出 {value.pricing.data.length} 个模型报价 · 跳过 {value.models.data.length - value.pricing.data.length} 个未定价模型</p>
            <p className="hint">其中 {value.pricing.data.filter(p=>(p as {billing_mode?:string}).billing_mode==="tiered_expr").length} 个为阶梯报价，公开输出包含全部档位条件和金额。</p>
            <h3>GET /v1/models（上游Key认证）</h3>
            <pre className="log-code">
              {JSON.stringify(value.models, null, 2)}
            </pre>
            <h3>GET /api/pricing（公开报价）</h3>
            <pre className="log-code">
              {JSON.stringify(value.pricing, null, 2)}
            </pre>
          </>
        ) : (
          !error && <p>正在读取…</p>
        )}
      </div>
      <div className="dialog-footer">
        <button className="button" onClick={onClose}>
          关闭
        </button>
      </div>
    </Modal>
  );
}

// Opening a target test only reads this channel's bounded Key list. A paid
// downstream call still requires selecting a Key and pressing Start in ProbeModal.
export function TargetProbeModal({
  channel,
  model,
  protocol,
  candidate,
  ...common
}: Common & {
  channel: Channel;
  model: string;
  protocol?: Protocol;
  candidate?: ChannelWrite;
}) {
  const [cursor, setCursor] = useState("");
  const [keys, setKeys] = useState<KeyPage | null>(null);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState<KeyView | null>(null);
  useEffect(() => {
    let live = true;
    setKeys(null);
    setError("");
    const params = new URLSearchParams({
      channel_id: channel.id,
      limit: "50",
    });
    if (cursor) params.set("cursor", cursor);
    get<KeyPage>(`keys?${params}`, common.credential)
      .then((r) => {
        if (live) setKeys(r);
      })
      .catch((e) => {
        if (live) {
          setError(e instanceof Error ? e.message : "读取 Key 失败");
          common.onError(e);
        }
      });
    return () => {
      live = false;
    };
  }, [channel.id, cursor, common.credential]);
  return (
    <>
      <Modal
        title="选择拨测 Key"
        subtitle={model?`${channel.name} → ${model}`:channel.name}
        onClose={common.onClose}
      >
        <div className="dialog-body">
          <p className="hint">
            选择本渠道的 Key
            后确认拨测。打开此窗口不会调用下游，也不会自动启用或停用 Key。
          </p>
          {error && (
            <div className="error" role="alert">
              {error}
            </div>
          )}
          {!keys && !error && <p>正在读取 Key…</p>}
          {keys && !keys.items.length && (
            <p>该渠道暂无 Key，请先在渠道管理中导入。</p>
          )}
          <div className="mapping-choices">
            {keys?.items.map((k) => (
              <button
                className="button target-probe-key"
                key={k.id}
                onClick={() => setSelected(k)}
              >
                <strong>{k.name || k.id}</strong>
                <span>
                  {k.enabled ? "已启用" : "已停用"} ·{" "}
                  {k.published_member ? "已发布" : "草稿"}
                </span>
              </button>
            ))}
          </div>
        </div>
        <div className="dialog-footer">
          {cursor && (
            <button className="button" onClick={() => setCursor("")}>
              返回首页
            </button>
          )}
          {keys?.next_cursor && (
            <button
              className="button"
              onClick={() => setCursor(keys.next_cursor!)}
            >
              下一页 Key
            </button>
          )}
          <button className="button" onClick={common.onClose}>
            取消
          </button>
        </div>
      </Modal>
      {selected && (
        <ProbeModal
          {...common}
          row={selected}
          channel={channel}
          initialModel={model}
          initialProtocol={protocol}
          candidate={candidate}
          onClose={() => setSelected(null)}
        />
      )}
    </>
  );
}
