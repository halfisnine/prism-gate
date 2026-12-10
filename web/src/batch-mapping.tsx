import { useEffect, useRef, useState } from "react";
import type {
  Channel,
  Draft,
  DiscoveredModel,
  FormalQuote,
  MappingBatchRequest,
  MappingBatchResult,
  Model,
  Protocol,
  PricingResult,
} from "./contracts";
import { ApiError, get, send } from "./api";
import { DiscoveryModal } from "./tools";
import { ProtocolSelect } from "./protocol-select";
import { Modal } from "./ui";
import {
  emptyFormal,
  formalFromPrice,
  FormalFields,
  quoteText,
} from "./reference-pricing";
import { modelBindings } from "./model-bindings";
type Props = {
  credential: string;
  draft: Draft;
  onSaved: (d: Draft) => void | Promise<void>;
  onClose: () => void;
  onError: (e: unknown) => void;
  channel?: Channel;
  models?: Model[];
};
type Row = {
  key: string;
  name: string;
  publicName: string;
  manual: boolean;
  selected: boolean;
  action: "create" | "append" | "skip";
  protocols: Protocol[];
  addReference: boolean;
  applyPrice: boolean;
  price: FormalQuote;
  modelID?: string;
  reported?: Protocol[];
};
const protocolNames: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat",
  openai_responses: "Responses",
  anthropic_messages: "Claude Messages",
  gemini: "Gemini",
};
function errorText(e: unknown) {
  return e instanceof ApiError && e.status === 409
    ? "配置或来源快照已变化，输入已保留。请刷新配置并重新预览后再保存。"
    : e instanceof Error
      ? e.message
      : "操作失败";
}
export function BatchMappingModal({
  channel,
  models,
  credential,
  draft,
  onSaved,
  onClose,
  onError,
}: Props) {
  const [current, setCurrent] = useState(draft),
    [rows, setRows] = useState<Row[]>(
      () =>
        models?.map((m) => {
          const old = draft.config.prices.find((p) => p.model_id === m.id);
          return {
            key: m.id,
            name: "",
            publicName: m.public_name,
            manual: false,
            selected: true,
            action: "append",
            protocols: m.protocols,
            addReference: false,
            applyPrice: false,
            price:
              old?.currency === "CNY"
                ? formalFromPrice(old)
                : emptyFormal(old?.billing_type ?? "request"),
            modelID: m.id,
          };
        }) ?? [],
    ),
    [find, setFind] = useState(""),
    [replacement, setReplacement] = useState(""),
    [manual, setManual] = useState(""),
    [query, setQuery] = useState(""),
    [billing, setBilling] = useState<"request" | "token">("request"),
    [multiplier, setMultiplier] = useState("1"),
    [addReference, setAddReference] = useState(false),
    [protocols, setProtocols] = useState<Protocol[]>(channel?.protocols ?? []),
    [discovering, setDiscovering] = useState(false),
    [result, setResult] = useState<MappingBatchResult | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [dirty, setDirty] = useState(false);
  const availableProtocols =
    current.config.channels.find((c) => c.id === channel?.id)?.protocols ??
    channel?.protocols ??
    [];
  const seq = useRef(0);
  useEffect(
    () => () => {
      seq.current++;
    },
    [],
  );
  function close() {
    if (
      !busy &&
      (!dirty || window.confirm("放弃尚未保存的批量映射或正式报价？"))
    )
      onClose();
  }
  function invalidate() {
    seq.current++;
    setResult(null);
    setDirty(true);
    setNotice("");
  }
  function changeRule(
    nextFind: string,
    nextReplacement: string,
    force = false,
  ) {
    invalidate();
    setFind(nextFind);
    setReplacement(nextReplacement);
    setRows((prev) =>
      prev.map((r) => {
        if (r.manual && !force) return r;
        const name = nextFind
          ? r.name.split(nextFind).join(nextReplacement)
          : r.name;
        const existing = current.config.models.some(
          (m) => m.public_name === name,
        );
        return {
          ...r,
          publicName: name,
          manual: false,
          action: existing ? "skip" : "create",
          selected: nextFind ? r.name.includes(nextFind) : false,
        };
      }),
    );
  }
  function addModels(items: DiscoveredModel[]) {
    if (!channel) return;
    invalidate();
    setRows((prev) => {
      const out = [...prev];
      for (const m of items) {
        if (out.some((r) => r.name === m.name)) continue;
        const name = find ? m.name.split(find).join(replacement) : m.name;
        const allowed =
          m.reported_capabilities && m.protocols.length
            ? protocols.filter((p) => m.protocols.includes(p))
            : protocols;
        out.push({
          key: m.name,
          name: m.name,
          publicName: name,
          manual: false,
          selected: !!find && m.name.includes(find),
          action: current.config.models.some((x) => x.public_name === name)
            ? "skip"
            : "create",
          protocols: allowed,
          reported: m.reported_capabilities ? m.protocols : undefined,
          addReference,
          applyPrice: false,
          price: emptyFormal(billing),
        });
      }
      return out;
    });
  }
  function changeRow(key: string, patch: Partial<Row>, structural = true) {
    if (structural) invalidate();
    else setDirty(true);
    setRows((prev) =>
      prev.map((r) => (r.key === key ? { ...r, ...patch } : r)),
    );
  }
  function mappingRequest(): MappingBatchRequest {
    return {
      draft_revision: current.revision,
      channel_id: channel!.id,
      find_text: find,
      replace_text: replacement,
      billing_type: billing,
      multiplier,
      rows: rows.map((r) => ({
        downstream_name: r.name,
        public_name: r.publicName,
        action: r.selected ? r.action : "skip",
        protocols: r.protocols,
        add_reference: r.addReference,
        ...(r.selected && r.action !== "skip" && r.applyPrice
          ? { price: r.price }
          : {}),
      })),
      ...(result
        ? { snapshots: result.snapshots, preview_token: result.preview_token }
        : {}),
    };
  }
  function formalRequest() {
    return {
      draft_revision: current.revision,
      rows: rows.map((r) => ({
        model_id: r.modelID!,
        selected: r.selected,
        ...(r.selected && r.applyPrice ? { price: r.price } : {}),
      })),
      ...(result
        ? { snapshots: result.snapshots, preview_token: result.preview_token }
        : {}),
    };
  }
  async function preview(refresh = false) {
    setBusy(true);
    setError("");
    const task = ++seq.current;
    try {
      if (rows.length === 0 || rows.filter(r=>r.selected&&(!channel||r.action!=="skip")).length > 200)
        throw new Error("每批最多操作200个已选模型；可以从更多候选中筛选并分批处理。");
      if (channel && !find)
        throw new Error("请填写查找文本，可以在名字任意位置替换。");
      if (refresh) {
        const ids = new Set<string>();
        if (channel) ids.add(channel.id);
        else
          for (const row of rows) {
            if (!row.selected) continue;
            const m = current.config.models.find((m) => m.id === row.modelID);
            if (!m) continue;
            for (const t of m.reference_pricing?.targets ?? []) {
              if (t.enabled && Number(t.weight) > 0) {
                const b = modelBindings(m).find(
                  (b) =>
                    b.association_id === t.association_id ||
                    b.routes.some((r) => r.target_route_id === t.target_id),
                );
                if (b) ids.add(b.channel_id);
              }
            }
          }
        for (const id of ids) {
          const ch = current.config.channels.find((c) => c.id === id);
          if (ch?.pricing_source?.mode === "remote")
            await send(
              `channels/${id}/pricing-snapshots`,
              credential,
              "POST",
              { draft_revision: current.revision },
              35000,
            );
        }
      }
      const out = await send<MappingBatchResult>(
        channel
          ? "models/batch-mapping/preview"
          : "prices/reference-batch/preview",
        credential,
        "POST",
        channel ? mappingRequest() : formalRequest(),
        35000,
      );
      if (task === seq.current) {
        setResult(out);
        setNotice("预览完成。参考结果不会自动填入或覆盖正式报价。");
      }
    } catch (e) {
      if (task === seq.current) {
        setError(errorText(e));
        onError(e);
      }
    } finally {
      setBusy(false);
    }
  }
  async function save() {
    if (!result) return;
    setBusy(true);
    setError("");
    try {
      const out = await send<Draft>(
        channel ? "models/batch-mapping/apply" : "prices/reference-batch/apply",
        credential,
        "POST",
        channel ? mappingRequest() : formalRequest(),
        20000,
      );
      await onSaved(out);
      setDirty(false);
      onClose();
    } catch (e) {
      setError(errorText(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  async function refreshConfig() {
    setBusy(true);
    try {
      const d = await get<Draft>("draft", credential);
      setCurrent(d);
      setResult(null);
      await onSaved(d);
      setNotice("已刷新生效配置，手工名字和金额保留；请重新核对并预览。");
    } catch (e) {
      setError(errorText(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  function adoptSelected() {
    if (!result) return;
    if (
      !rows.some(
        (r, i) =>
          r.selected &&
          result.items[i]?.suggested &&
          (r.action !== "skip" || !channel),
      )
    ) {
      setNotice("所选行没有可用建议，请先配置参考规则，或直接手填正式报价。");
      return;
    }
    setDirty(true);
    setRows((prev) =>
      prev.map((r, i) =>
        r.selected &&
        result.items[i]?.suggested &&
        (r.action !== "skip" || !channel)
          ? { ...r, applyPrice: true, price: { ...result.items[i].suggested! } }
          : r,
      ),
    );
    setNotice("已将选中行建议价填入正式报价；可以继续手工修改，保存后才生效。");
  }
  const visible = rows
    .map((r, i) => ({ r, i }))
    .filter(({ r }) =>
      (r.name + " " + r.publicName).toLowerCase().includes(query.toLowerCase()),
    );
  return (
    <>
      <Modal
        title={channel ? "批量文本替换映射与定价" : "批量参考定价与正式报价"}
        subtitle={channel?.name ?? `选中${models?.length ?? 0}个已有模型`}
        onClose={close}
        className="reference-dialog batch-mapping-dialog"
      >
        <div className="dialog-body reference-pricing">
          {channel && (
            <>
              <div className="reference-toolbar">
                <button
                  className="button"
                  disabled={busy}
                  onClick={() => setDiscovering(true)}
                >
                  从渠道发现选择
                </button>
                <button
                  className="button"
                  disabled={busy}
                  onClick={async () => {
                    try {
                      const snap = await get<PricingResult>(
                        `channels/${channel.id}/pricing-snapshots`,
                        credential,
                      );
                      addModels(
                        snap.items.map((p) => ({
                          name: p.model_name,
                          protocols: p.protocols,
                          reported_capabilities: p.protocols.length > 0,
                        })),
                      );
                      setNotice(
                        "已从价格目录添加候选，请核对实际调用权限。价格目录不能证明模型可调用。",
                      );
                    } catch (e) {
                      setError(errorText(e));
                      onError(e);
                    }
                  }}
                >
                  从价格快照添加候选
                </button>
              </div>
              <details>
                <summary>手工输入目标模型（尚未验证调用权限）</summary>
                <textarea
                  aria-label="批量目标模型"
                  rows={4}
                  value={manual}
                  onChange={(e) => setManual(e.target.value)}
                  placeholder="每行一个渠道模型原名"
                />
                <button
                  className="button"
                  disabled={busy}
                  onClick={() => {
                    addModels(
                      [
                        ...new Set(
                          manual
                            .split(/\r?\n/)
                            .map((v) => v.trim())
                            .filter(Boolean),
                        ),
                      ].map((name) => ({
                        name,
                        protocols: [],
                        reported_capabilities: false,
                      })),
                    );
                    setManual("");
                  }}
                >
                  添加手工目标
                </button>
              </details>
              <div className="form-grid">
                <label>
                  查找文本
                  <input
                    aria-label="批量查找文本"
                    disabled={busy}
                    value={find}
                    onChange={(e) => changeRule(e.target.value, replacement)}
                  />
                </label>
                <label>
                  替换为
                  <input
                    aria-label="批量替换文本"
                    disabled={busy}
                    value={replacement}
                    onChange={(e) => changeRule(find, e.target.value)}
                  />
                </label>
              </div>
              <p className="hint">
                在名字任意位置替换全部匹配，区分大小写，按普通文本处理；替换为空表示删除。渠道原名保持不变。手工改过的对外名字会保留。
              </p>
              <button
                className="button"
                disabled={busy}
                onClick={() => {
                  if (
                    rows.some((r) => r.manual) &&
                    !window.confirm(
                      "重新应用文本替换将覆盖手工修改的对外名字，是否继续？",
                    )
                  )
                    return;
                  changeRule(find, replacement, true);
                }}
              >
                重新应用文本替换
              </button>
              <div className="form-grid">
                <label>
                  参考计费类型
                  <select
                    aria-label="批量参考计费类型"
                    disabled={busy}
                    value={billing}
                    onChange={(e) => {
                      invalidate();
                      setBilling(e.target.value as "request" | "token");
                    }}
                  >
                    <option value="request">按次</option>
                    <option value="token">按量</option>
                  </select>
                </label>
                <label>
                  建议系数
                  <input
                    aria-label="批量建议系数"
                    disabled={busy}
                    value={multiplier}
                    inputMode="decimal"
                    onChange={(e) => {
                      invalidate();
                      setMultiplier(e.target.value);
                    }}
                  />
                </label>
              </div>
              <ProtocolSelect
                value={protocols}
                options={
                  Object.fromEntries(
                    availableProtocols.map((p) => [p, protocolNames[p]]),
                  ) as Record<Protocol, string>
                }
                onChange={(p) => {
                  invalidate();
                  setProtocols(p);
                  setRows(
                    rows.map((r) => ({
                      ...r,
                      protocols: r.reported?.length
                        ? p.filter((v) => r.reported!.includes(v))
                        : p,
                    })),
                  );
                }}
              />
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={addReference}
                  disabled={busy}
                  onChange={(e) => {
                    invalidate();
                    setAddReference(e.target.checked);
                    setRows(
                      rows.map((r) => ({
                        ...r,
                        addReference: e.target.checked,
                      })),
                    );
                  }}
                />
                将新增目标加入参考计算，权重1；已有目标参考设置保留
              </label>
            </>
          )}
          <div className="reference-toolbar">
            <input
              aria-label="筛选批量模型"
              placeholder="筛选目标或对外名字"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <button
              className="button"
              disabled={busy}
              onClick={() => {
                invalidate();
                setRows(
                  rows.map((r) =>
                    (r.name + " " + r.publicName)
                      .toLowerCase()
                      .includes(query.toLowerCase())
                      ? { ...r, selected: true }
                      : r,
                  ),
                );
              }}
            >
              选择匹配行
            </button>
            <button
              className="button"
              disabled={busy}
              onClick={() => {
                invalidate();
                setRows(rows.map((r) => ({ ...r, selected: false })));
              }}
            >
              取消选择
            </button>
            <button
              className="button"
              disabled={busy}
              onClick={() => void refreshConfig()}
            >
              刷新配置并保留输入
            </button>
          </div>
          <div className="table-scroll">
            <table className="batch-mapping-table">
              <thead>
                <tr>
                  <th>选择 / 目标原名</th>
                  <th>对外名字 / 处理方式</th>
                  <th>当前正式价</th>
                  <th>参考 / 建议价</th>
                  <th>写入人民币正式价</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                {visible.map(({ r, i }) => {
                  const item = result?.items[i],
                    existing = current.config.models.find(
                      (m) => m.public_name === r.publicName,
                    );
                  return (
                    <tr key={r.key}>
                      <td>
                        <label className="checkbox-label">
                          <input
                            type="checkbox"
                            aria-label={`选择批量模型${i + 1}`}
                            disabled={busy}
                            checked={r.selected}
                            onChange={(e) =>
                              changeRow(r.key, { selected: e.target.checked })
                            }
                          />
                          {r.name || r.publicName}
                        </label>
                      </td>
                      <td>
                        {channel ? (
                          <>
                            <input
                              aria-label={`批量对外名字${i + 1}`}
                              disabled={busy}
                              value={r.publicName}
                              onChange={(e) => {
                                const name = e.target.value;
                                changeRow(r.key, {
                                  publicName: name,
                                  manual: true,
                                  action: current.config.models.some(
                                    (m) => m.public_name === name,
                                  )
                                    ? "skip"
                                    : "create",
                                });
                              }}
                            />
                            <select
                              aria-label={`批量同名处理${i + 1}`}
                              disabled={busy || !r.selected}
                              value={r.action}
                              onChange={(e) =>
                                changeRow(r.key, {
                                  action: e.target.value as Row["action"],
                                })
                              }
                            >
                              <option value="skip">跳过</option>
                              {existing ? (
                                <option value="append">
                                  追加映射，保留原配置
                                </option>
                              ) : (
                                <option value="create">新建模型</option>
                              )}
                            </select>
                            <details>
                              <summary>协议与参考</summary>
                              <ProtocolSelect
                                value={r.protocols}
                                options={
                                  Object.fromEntries(
                                    availableProtocols
                                      .filter(
                                        (p) =>
                                          !r.reported?.length ||
                                          r.reported.includes(p),
                                      )
                                      .map((p) => [p, protocolNames[p]]),
                                  ) as Record<Protocol, string>
                                }
                                onChange={(p) =>
                                  changeRow(r.key, { protocols: p })
                                }
                              />
                              <label className="checkbox-label">
                                <input
                                  type="checkbox"
                                  checked={r.addReference}
                                  onChange={(e) =>
                                    changeRow(r.key, {
                                      addReference: e.target.checked,
                                    })
                                  }
                                />
                                新增目标加入参考
                              </label>
                            </details>
                          </>
                        ) : (
                          r.publicName
                        )}
                      </td>
                      <td>
                        {item?.current_price
                          ? `${item.current_price.currency ?? "USD"} · ${quoteText(formalFromPrice(item.current_price)).replaceAll("元/", `${item.current_price.currency ?? "USD"}/`)}`
                          : "未配置 / 待预览"}
                      </td>
                      <td>
                        {item ? (
                          <>
                            <small>参考：{quoteText(item.reference)}</small>
                            <small>建议：{quoteText(item.suggested)}</small>
                          </>
                        ) : (
                          "待预览"
                        )}
                      </td>
                      <td>
                        <label className="checkbox-label">
                          <input
                            type="checkbox"
                            aria-label={`批量写入正式价${i + 1}`}
                            disabled={
                              busy ||
                              !r.selected ||
                              (!!channel && r.action === "skip")
                            }
                            checked={r.applyPrice}
                            onChange={(e) =>
                              changeRow(
                                r.key,
                                { applyPrice: e.target.checked },
                                false,
                              )
                            }
                          />
                          明确写入
                        </label>
                        {r.applyPrice && (
                          <details open>
                            <summary>手动编辑正式价</summary>
                            <FormalFields
                              value={r.price}
                              disabled={busy}
                              onChange={(price) =>
                                changeRow(r.key, { price }, false)
                              }
                            />
                          </details>
                        )}
                      </td>
                      <td>
                        {item?.error ? (
                          <span className="error">{item.error}</span>
                        ) : (
                          (item?.reference_status ?? "待预览")
                        )}
                        {channel && item && (
                          <small>{item.replacements}处文本匹配</small>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <p className="hint">
            每批最多操作200个已选模型，未选候选不占本批名额。仅明确选中并选择新建/追加的行写入映射；只有勾选“明确写入”的正式价才保存。旧USD报价被勾选写入时，将以本次输入的人民币金额替换，请核对。
          </p>
          <div className="reference-toolbar">
            <button
              className="button"
              disabled={busy || !rows.length}
              onClick={() => void preview(true)}
            >
              拉取最新价格并预览
            </button>
            <button
              className="button"
              disabled={busy || !rows.length}
              onClick={() => void preview(false)}
            >
              使用已有快照预览
            </button>
            <button
              className="button"
              disabled={busy || !result}
              onClick={adoptSelected}
            >
              将建议价填入选中行
            </button>
          </div>
          {notice && <p role="status">{notice}</p>}
          {error && (
            <div className="error" role="alert">
              {error}
            </div>
          )}
        </div>
        <div className="dialog-footer">
          <button className="button" disabled={busy} onClick={close}>
            取消
          </button>
          <button
            className="primary"
            disabled={busy || !result || !result.can_apply}
            onClick={() => void save()}
          >
            保存选中映射与正式价
          </button>
        </div>
      </Modal>
      {discovering && channel && (
        <DiscoveryModal
          channel={channel}
          draft={current}
          credential={credential}
          onClose={() => setDiscovering(false)}
          onError={onError}
          onSelect={(items) => {
            addModels(items);
            setDiscovering(false);
          }}
        />
      )}
    </>
  );
}
