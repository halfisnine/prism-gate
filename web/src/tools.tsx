import { TestInputs, TestResult } from "./management-test";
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
    [result, setResult] = useState<DiscoveryResult | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [selected, setSelected] = useState<Record<string, DiscoveredModel>>({}),
    [query, setQuery] = useState(""),
    [page, setPage] = useState(0);
  async function discover() {
    setBusy(true);
    setError("");
    setResult(null);
    setSelected({});
    try {
      setResult(
        await send<DiscoveryResult>(
          `channels/${channel.id}/discover-models`,
          credential,
          "POST",
          { draft_revision: draft.revision, protocol, key_id: key },
          35000,
        ),
      );
      setPage(0);
    } catch (e) {
      setError(e instanceof Error ? e.message : "发现失败，仍可手工配置模型。");
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  const rows = (result?.items || []).filter((m) =>
      m.name.toLowerCase().includes(query.toLowerCase()),
    ),
    picked = Object.values(selected);
  return (
    <Modal
      drawer
      title="下游模型发现"
      subtitle={channel.name}
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body">
        <p className="hint">
          读取下游模型清单，不拉取价格、不修改报价或自动保存。失败时仍可手工填写目标模型。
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
                setResult(null);
                setSelected({});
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
          {busy ? "正在拉取（最多30秒）…" : "拉取下游模型"}
        </button>
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {result && (
          <>
            <p className="hint">
              发现{result.items.length}个模型 · {result.duration_ms}ms
              {result.truncated ? " · 结果达到上限，可继续手工添加" : ""}
              。未声明的协议能力仅按所选协议展示，需实际拨测确认。
            </p>
            <input
              aria-label="搜索发现模型"
              value={query}
              placeholder="搜索下游模型"
              onChange={(e) => {
                setQuery(e.target.value);
                setPage(0);
              }}
            />
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <th>选择</th>
                    <th>下游模型名称</th>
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
                          disabled={!selected[m.name] && picked.length >= 128}
                          onChange={(e) =>
                            setSelected((s) => {
                              const next = { ...s };
                              if (e.target.checked) next[m.name] = m;
                              else delete next[m.name];
                              return next;
                            })
                          }
                        />
                      </td>
                      <td>{m.name}</td>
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
            disabled={busy || !picked.length}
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
    [prompt,setPrompt]=useState("请简短回复：测试成功"),
    [maximum,setMaximum]=useState(64),
    [result, setResult] = useState<ProbeResult | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function probe() {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(
        await send<ProbeResult>(
          `keys/${row.id}/probe`,
          credential,
          "POST",
          { draft_revision: draft.revision, protocol, model, prompt, max_output_tokens:maximum, ...(candidate?{candidate}:{}) },
          65000,
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "拨测失败。");
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="Key 拨测"
      className="key-probe-modal"
      subtitle={row.name}
      onClose={() => {
        if (!busy) onClose();
      }}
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
              onChange={(e) => {setProtocol(e.target.value as Protocol);setResult(null);}}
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
            <input
              aria-label="拨测下游模型"
              value={model}
              disabled={busy}
              onChange={(e) => {setModel(e.target.value);setResult(null);}}
            />
          </label>
        </div>
        <TestInputs prompt={prompt} maximum={maximum} busy={busy} onPrompt={v=>{setPrompt(v);setResult(null);}} onMaximum={v=>{setMaximum(v);setResult(null);}}/>
        <p className="hint">
          当前Key：{row.enabled ? "已启用" : "已停用"}
          ；即使拨测成功也不会自动启用。
        </p>
        {error && (
          <div role="alert" className="error">
            {error}
          </div>
        )}
        {result && <TestResult key={result.request_id} result={result} credential={credential} draft={draft} onError={onError}/>}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          关闭
        </button>
        <button
          className="primary"
          disabled={busy || !model.trim() || !prompt.trim() || maximum<16 || maximum>512}
          onClick={() => void probe()}
        >
          {busy ? "拨测中…" : "开始拨测"}
        </button>
      </div>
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
      models: unknown;
      pricing: unknown;
    } | null>(null),
    [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    get<{ config_version: number; models: unknown; pricing: unknown }>(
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
    <Modal drawer title="上游同步预览" onClose={onClose}>
      <div className="dialog-body">
        <p className="hint">
          读取活动配置的真实模型与报价输出，保存后立即进入同步。与公开接口共用同一输出器，不包含下游渠道、模型或Key。
        </p>
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {value ? (
          <>
            <p>生效配置 v{value.config_version}</p>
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
