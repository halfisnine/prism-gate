import { useEffect, useRef, useState } from "react";
import type {
  Channel,
  Draft,
  FormalQuote,
  Model,
  PricingResult,
  PricingSource,
  PricingSourceWrite,
  ReferencePricing,
  ReferenceResult,
  Price,
  PricingExport,
} from "./contracts";
import { ApiError, send } from "./api";
import { modelBindings } from "./model-bindings";
import { Modal } from "./ui";

const browserUA =
  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0";
const amountFields = ["input", "output", "cache_read", "cache_write"] as const;
const names: Record<string, string> = {
  input: "输入",
  output: "输出",
  cache_read: "缓存读",
  cache_write: "缓存写",
  per_request: "按次",
};
export const emptyFormal = (
  billing: "request" | "token" = "request",
): FormalQuote => ({
  billing_type: billing,
  input: null,
  output: null,
  cache_read: null,
  cache_write: null,
  per_request: null,
  free_confirmed: false,
});
export const formalFromPrice = (p: Price): FormalQuote => ({
  billing_type: p.billing_type,
  input: p.input_usd_per_million,
  output: p.output_usd_per_million,
  cache_read: p.cache_read_usd_per_million,
  cache_write: p.cache_write_usd_per_million,
  per_request: p.usd_per_request,
  free_confirmed: p.free_confirmed,
});
function errorMessage(e: unknown) {
  return e instanceof ApiError && e.status === 409
    ? "配置或价格来源已变化，输入已保留。请刷新核对后重新预览。"
    : e instanceof Error
      ? e.message
      : "操作失败";
}
export function quoteText(p: FormalQuote | undefined | null) {
  if (!p) return "未生成";
  return p.billing_type === "request"
    ? `${p.per_request ?? "—"} 元/次`
    : `输入 ${p.input ?? "—"} / 输出 ${p.output ?? "—"} 元/百万Token`;
}
export function FormalFields({
  value,
  onChange,
  disabled = false,
}: {
  value: FormalQuote;
  onChange: (v: FormalQuote) => void;
  disabled?: boolean;
}) {
  return (
    <fieldset disabled={disabled} className="reference-formal">
      <label>
        正式计费方式
        <select
          aria-label="正式计费方式"
          value={value.billing_type}
          onChange={(e) =>
            onChange({ ...emptyFormal(e.target.value as "request" | "token") })
          }
        >
          <option value="request">按次（元/次）</option>
          <option value="token">按量（元/百万Token）</option>
        </select>
      </label>
      <div className="form-grid">
        {(value.billing_type === "request"
          ? ["per_request"]
          : amountFields
        ).map((f) => (
          <label key={f}>
            {names[f]}正式报价
            <input
              aria-label={`${names[f]}正式报价`}
              inputMode="decimal"
              value={(value[f as keyof FormalQuote] as string) ?? ""}
              onChange={(e) =>
                onChange({
                  ...value,
                  [f]: e.target.value || null,
                  free_confirmed: false,
                })
              }
            />
          </label>
        ))}
      </div>
      <label className="checkbox-label">
        <input
          type="checkbox"
          checked={value.free_confirmed}
          onChange={(e) =>
            onChange({ ...value, free_confirmed: e.target.checked })
          }
        />
        明确确认本次全部适用价格为0时免费
      </label>
      <p className="hint">
        正式报价按人民币保存，最多9位小数；缓存留空表示不配置。建议值可手动调整，保存后才生效。
      </p>
    </fieldset>
  );
}

type BaseProps = {
  credential: string;
  draft: Draft;
  onSaved: (d: Draft) => void | Promise<void>;
  onClose: () => void;
  onError: (e: unknown) => void;
};
type HeaderRow = {
  original: string;
  name: string;
  value: string;
  remove: boolean;
};
export function PricingSourceModal({
  channel,
  credential,
  draft,
  onSaved,
  onClose,
  onError,
}: BaseProps & { channel: Channel }) {
  const [current, setCurrent] = useState(draft),
    [source, setSource] = useState<PricingSource>(
      () =>
        channel.pricing_source ?? {
          mode: "remote",
          url: channel.base_url.replace(/\/$/, "") + "/api/pricing",
          group: "default",
          units_per_cny: "1",
          display_multiplier: "1",
        },
    );
  const [headers, setHeaders] = useState<HeaderRow[]>(
      () =>
        channel.pricing_source?.header_names?.map((name) => ({
          original: name,
          name,
          value: "",
          remove: false,
        })) ?? [],
    ),
    [clear, setClear] = useState(false),
    [content, setContent] = useState(""),
    [result, setResult] = useState<PricingResult | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [query, setQuery] = useState(""),
    [page, setPage] = useState(0);
  const seq = useRef(0);
  useEffect(
    () => () => {
      seq.current++;
    },
    [],
  );
  const persisted = current.config.channels.find(
    (c) => c.id === channel.id,
  )?.pricing_source;
  const dirty =
    JSON.stringify(source) !==
      JSON.stringify(
        persisted ?? {
          mode: "remote",
          url: channel.base_url.replace(/\/$/, "") + "/api/pricing",
          group: "default",
          units_per_cny: "1",
          display_multiplier: "1",
        },
      ) ||
    clear ||
    headers.some((h) => h.remove || h.value || h.original !== h.name);
  function close() {
    if (!busy && (!dirty || window.confirm("放弃尚未保存的价格来源设置？")))
      onClose();
  }
  function request(): PricingSourceWrite {
    const updates: Record<string, string | null> = {},
      seen = new Set<string>();
    for (const h of headers) {
      const name = h.name.trim();
      if (!name) throw new Error("请填写请求头名称，或移除空行。");
      const key = name.toLowerCase();
      if (seen.has(key)) throw new Error("请求头名称重复（忽略大小写）。");
      seen.add(key);
      if (h.original && h.original.toLowerCase() !== key)
        updates[h.original] = null;
      if (h.remove) {
        updates[name] = null;
        continue;
      }
      if (h.value !== "") updates[name] = h.value;
      else if (!h.original)
        throw new Error("新增请求头请填写值；已有值留空可保留。");
    }
    return {
      draft_revision: current.revision,
      source,
      headers: updates,
      clear_headers: clear,
    };
  }
  async function save() {
    setBusy(true);
    setError("");
    try {
      const d = await send<Draft>(
        `channels/${channel.id}/pricing-source`,
        credential,
        "PUT",
        request(),
      );
      setCurrent(d);
      const saved = d.config.channels.find(
        (c) => c.id === channel.id,
      )!.pricing_source!;
      setSource(saved);
      setHeaders(
        saved.header_names?.map((name) => ({
          original: name,
          name,
          value: "",
          remove: false,
        })) ?? [],
      );
      setClear(false);
      setNotice("价格来源已保存；正式报价保持不变。");
      await onSaved(d);
    } catch (e) {
      setError(errorMessage(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  async function fetchPrices(store: boolean) {
    setBusy(true);
    setError("");
    const task = ++seq.current;
    try {
      if (store && dirty)
        throw new Error("请先保存来源配置，再拉取或导入快照。");
      const out = await send<PricingResult>(
        `channels/${channel.id}/${store ? "pricing-snapshots" : "pricing-source/test"}`,
        credential,
        "POST",
        {
          draft_revision: current.revision,
          ...(!store ? { candidate: request() } : {}),
          ...(content ? { content } : {}),
        },
        35000,
      );
      if (task !== seq.current) return;
      setResult(out);
      setPage(0);
      setNotice(
        store
          ? "价格快照已保存，可用于参考计算；正式报价保持不变。"
          : "获取与解析测试完成，尚未保存价格快照。",
      );
    } catch (e) {
      if (task === seq.current) {
        setError(errorMessage(e));
        onError(e);
      }
    } finally {
      setBusy(false);
    }
  }
  const rows = (result?.items ?? []).filter((p) =>
    p.model_name.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <Modal
      title="NewAPI价格来源"
      subtitle={channel.name}
      onClose={close}
      className="reference-dialog"
    >
      <div className="dialog-body reference-pricing">
        <div className="form-grid">
          <label>
            来源模式
            <select
              value={source.mode}
              aria-label="价格来源模式"
              onChange={(e) => setSource({ ...source, mode: e.target.value })}
            >
              <option value="remote">在线获取</option>
              <option value="import">手动导入NewAPI JSON</option>
            </select>
          </label>
          <label>
            完整价格URL
            <input
              aria-label="完整价格URL"
              value={source.url}
              onChange={(e) => setSource({ ...source, url: e.target.value })}
            />
          </label>
          <label>
            价格分组
            <input
              aria-label="价格分组"
              list="source-price-groups"
              value={source.group}
              onChange={(e) => setSource({ ...source, group: e.target.value })}
            />
            <datalist id="source-price-groups">
              {Object.keys(result?.groups ?? {}).map((g) => (
                <option key={g} value={g} />
              ))}
            </datalist>
          </label>
          <label>
            多少渠道金额等于人民币1元
            <input
              aria-label="渠道金额换算"
              inputMode="decimal"
              value={source.units_per_cny}
              onChange={(e) =>
                setSource({ ...source, units_per_cny: e.target.value })
              }
            />
          </label>
          <label>
            接口金额转页面标价的系数
            <input
              aria-label="页面金额系数"
              inputMode="decimal"
              value={source.display_multiplier}
              onChange={(e) =>
                setSource({ ...source, display_multiplier: e.target.value })
              }
            />
          </label>
        </div>
        <p className="hint">
          人民币价 = 接口基础价 × 分组倍率 × 页面系数 ÷
          渠道金额换算。请用网站显示的一条价格核对；充值折扣不会自动叠加。
        </p>
        <h3>自定义请求头</h3>
        <p className="hint">
          可添加Cookie、Authorization、new-api-user、Referer等。已有值留空保留，删除需勾选。请求头值加密保存。
        </p>
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>名称</th>
                <th>值</th>
                <th>删除</th>
              </tr>
            </thead>
            <tbody>
              {headers.map((h, i) => (
                <tr key={i}>
                  <td>
                    <input
                      aria-label={`请求头名称${i + 1}`}
                      value={h.name}
                      onChange={(e) =>
                        setHeaders(
                          headers.map((v, n) =>
                            n === i ? { ...v, name: e.target.value } : v,
                          ),
                        )
                      }
                    />
                  </td>
                  <td>
                    <input
                      aria-label={`请求头值${i + 1}`}
                      type="password"
                      autoComplete="off"
                      placeholder={
                        h.original ? "已配置，留空保留" : "填写请求头值"
                      }
                      value={h.value}
                      onChange={(e) =>
                        setHeaders(
                          headers.map((v, n) =>
                            n === i ? { ...v, value: e.target.value } : v,
                          ),
                        )
                      }
                    />
                  </td>
                  <td>
                    {h.original ? (
                      <input
                        type="checkbox"
                        aria-label={`删除请求头${i + 1}`}
                        checked={h.remove}
                        onChange={(e) =>
                          setHeaders(
                            headers.map((v, n) =>
                              n === i ? { ...v, remove: e.target.checked } : v,
                            ),
                          )
                        }
                      />
                    ) : (
                      <button
                        className="text-link"
                        onClick={() =>
                          setHeaders(headers.filter((_, n) => n !== i))
                        }
                      >
                        移除
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <button
          className="button"
          onClick={() =>
            setHeaders([
              ...headers,
              { original: "", name: "", value: "", remove: false },
            ])
          }
        >
          添加请求头
        </button>
        <label className="checkbox-label">
          <input
            type="checkbox"
            checked={clear}
            onChange={(e) => setClear(e.target.checked)}
          />
          清除所有已存请求头后使用本次填写值（跨源更换地址时需要）
        </label>
        <details>
          <summary>默认浏览器User-Agent</summary>
          <code className="reference-ua">{browserUA}</code>
          <p className="hint">
            未显式覆盖时使用上述完整值；删除自定义UA恢复默认，空UA不接受。
          </p>
        </details>
        {source.mode === "import" && (
          <label>
            NewAPI价格JSON
            <textarea
              aria-label="NewAPI价格JSON"
              rows={6}
              value={content}
              onChange={(e) => setContent(e.target.value)}
            />
            <input
              type="file"
              accept=".json,application/json"
              onChange={async (e) => {
                const f = e.target.files?.[0];
                if (!f) return;
                if (f.size > 2 * 1024 * 1024) {
                  setError("文件超过2MiB");
                  return;
                }
                setContent(await f.text());
              }}
            />
          </label>
        )}
        <div className="reference-toolbar">
          <button
            className="button"
            disabled={busy}
            onClick={() => void fetchPrices(false)}
          >
            测试获取与解析
          </button>
          <button
            className="button"
            disabled={busy}
            onClick={() => void fetchPrices(true)}
          >
            {source.mode === "import" ? "导入价格快照" : "拉取并保存价格快照"}
          </button>
        </div>
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {notice && <p role="status">{notice}</p>}
        {result && (
          <>
            <p>
              共{result.items.length}个模型，可用
              {result.items.filter((p) => !p.error).length}个 ·{" "}
              {result.fetched_at}
            </p>
            <input
              aria-label="搜索来源模型"
              placeholder="搜索模型名称"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setPage(0);
              }}
            />
            <div className="table-scroll reference-result">
              <table>
                <thead>
                  <tr>
                    <th>模型</th>
                    <th>计费</th>
                    <th>渠道页面标价</th>
                    <th>人民币价格</th>
                    <th>状态</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.slice(page * 50, (page + 1) * 50).map((p) => (
                    <tr key={p.model_name}>
                      <td>{p.model_name}</td>
                      <td>{p.billing_type === "request" ? "按次" : "按量"}</td>
                      <td>
                        {p.billing_type === "request"
                          ? p.page_price?.per_request
                          : `${p.page_price?.input ?? "—"} / ${p.page_price?.output ?? "—"}`}
                      </td>
                      <td>
                        {p.billing_type === "request"
                          ? p.per_request
                          : `${p.input ?? "—"} / ${p.output ?? "—"}`}
                      </td>
                      <td>{p.error || "可用"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="reference-toolbar">
              <button
                className="button"
                disabled={!page}
                onClick={() => setPage(page - 1)}
              >
                上一页
              </button>
              <span>
                {page + 1} / {Math.max(1, Math.ceil(rows.length / 50))}
              </span>
              <button
                className="button"
                disabled={(page + 1) * 50 >= rows.length}
                onClick={() => setPage(page + 1)}
              >
                下一页
              </button>
            </div>
          </>
        )}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={close}>
          关闭
        </button>
        <button className="primary" disabled={busy} onClick={() => void save()}>
          保存来源配置
        </button>
      </div>
    </Modal>
  );
}

export function ReferencePricingModal({
  model,
  credential,
  draft,
  onSaved,
  onClose,
  onError,
}: BaseProps & { model: Model }) {
  const old = draft.config.prices.find((p) => p.model_id === model.id),
    [current, setCurrent] = useState(draft),
    [rule, setRule] = useState<ReferencePricing>(() => ({
      billing_type:model.reference_pricing?.billing_type??old?.billing_type??"request",
      multiplier:model.reference_pricing?.multiplier??"1",
      targets:modelBindings(model).flatMap(b=>b.routes.map(t=>model.reference_pricing?.targets.find(saved=>saved.association_id===b.association_id&&saved.target_id===t.target_route_id)??{association_id:b.association_id,target_id:t.target_route_id,enabled:false,weight:"1"}))
    })),
    [formal, setFormal] = useState<FormalQuote>(() =>
      old ? formalFromPrice(old) : emptyFormal(),
    ),
    [result, setResult] = useState<ReferenceResult | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [adopted, setAdopted] = useState(false),
    [changed, setChanged] = useState(false);
  const seq = useRef(0);
  useEffect(
    () => () => {
      seq.current++;
    },
    [],
  );
  const isLegacy = !!old && old.currency !== "CNY";
  const [convert, setConvert] = useState(!isLegacy);
  function close() {
    if (
      !busy &&
      (!changed || window.confirm("放弃尚未保存的参考规则或正式报价？"))
    )
      onClose();
  }
  function update(v: ReferencePricing) {
    seq.current++;
    setRule(v);
    setResult(null);
    setAdopted(false);
    setChanged(true);
  }
  async function calculate(refresh: boolean) {
    setBusy(true);
    setError("");
    const task = ++seq.current;
    try {
      const out = await send<ReferenceResult>(
        `models/${model.id}/reference/preview`,
        credential,
        "POST",
        { draft_revision: current.revision, reference: rule, refresh },
        35000,
      );
      if (task === seq.current) {
        setResult(out);
        setNotice("参考计算完成；正式报价输入保持不变。");
        setAdopted(false);
      }
    } catch (e) {
      if (task === seq.current) {
        setError(errorMessage(e));
        onError(e);
      }
    } finally {
      setBusy(false);
    }
  }
  async function save(writePrice: boolean) {
    setBusy(true);
    setError("");
    try {
      if (writePrice && !convert)
        throw new Error(
          "旧报价以USD保存，请先明确选择转为人民币并核对正式数值。",
        );
      const d = await send<Draft>(
        `models/${model.id}/reference`,
        credential,
        "PUT",
        {
          draft_revision: current.revision,
          reference: rule,
          ...(writePrice ? { price: formal } : {}),
          ...(adopted && result ? { snapshots: result.snapshots } : {}),
        },
      );
      setCurrent(d);
      if (writePrice) setChanged(false);
      setNotice(
        writePrice
          ? "人民币正式报价已保存。"
          : "参考规则已保存；正式报价保持不变。",
      );
      await onSaved(d);
      if (writePrice) onClose();
    } catch (e) {
      setError(errorMessage(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="参考定价与正式报价"
      subtitle={model.public_name}
      onClose={close}
      className="reference-dialog"
    >
      <div className="dialog-body reference-pricing">
        <div className="form-grid">
          <label>
            参考计费类型
            <select
              aria-label="参考计费类型"
              disabled={busy}
              value={rule.billing_type}
              onChange={(e) =>
                update({
                  ...rule,
                  billing_type: e.target.value as "request" | "token",
                })
              }
            >
              <option value="request">按次</option>
              <option value="token">按量</option>
            </select>
          </label>
          <label>
            建议定价系数
            <input
              aria-label="建议定价系数"
              disabled={busy}
              inputMode="decimal"
              value={rule.multiplier}
              onChange={(e) => update({ ...rule, multiplier: e.target.value })}
            />
          </label>
        </div>
        <p className="hint">
          只将同计费类型、参与开启且权重大于0的目标纳入加权平均。价格权重支持6位小数，与请求分流权重独立。
        </p>
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>参与</th>
                <th>渠道 / 目标</th>
                <th>价格权重</th>
                <th>人民币价格 / 快照时间</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody>
              {rule.targets.map((t, i) => {
                const b = modelBindings(model).find(
                    (b) => b.association_id === t.association_id,
                  ),
                  target = b?.routes.find(
                    (r) => r.target_route_id === t.target_id,
                  ),
                  ch = current.config.channels.find(
                    (c) => c.id === b?.channel_id,
                  ),
                  item = result?.items.find(
                    (r) =>
                      r.association_id === t.association_id &&
                      r.target_id === t.target_id,
                  );
                return (
                  <tr key={`${t.association_id}/${t.target_id}`}>
                    <td>
                      <input
                        type="checkbox"
                        aria-label={`参与价格计算${i + 1}`}
                        disabled={busy}
                        checked={t.enabled}
                        onChange={(e) =>
                          update({
                            ...rule,
                            targets: rule.targets.map((v, n) =>
                              n === i ? { ...v, enabled: e.target.checked } : v,
                            ),
                          })
                        }
                      />
                    </td>
                    <td>
                      {ch?.name}
                      <br />
                      {target?.downstream_name}
                    </td>
                    <td>
                      <input
                        aria-label={`价格权重${i + 1}`}
                        disabled={busy || !t.enabled}
                        inputMode="decimal"
                        value={t.weight}
                        onChange={(e) =>
                          update({
                            ...rule,
                            targets: rule.targets.map((v, n) =>
                              n === i ? { ...v, weight: e.target.value } : v,
                            ),
                          })
                        }
                      />
                    </td>
                    <td>
                      {item?.price
                        ? quoteText({
                            ...emptyFormal(item.price.billing_type),
                            ...item.price,
                          })
                        : "—"}
                      <small>{item?.fetched_at}</small>
                    </td>
                    <td>
                      {item?.status === "included"
                        ? "参与计算"
                        : item?.status === "different_billing"
                          ? "计费类型不同，不参与"
                          : item?.status === "excluded"
                            ? "未参与"
                            : (item?.status ?? "待计算")}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <div className="reference-toolbar">
          <button
            className="button"
            disabled={busy}
            onClick={() =>
              update({
                ...rule,
                targets: rule.targets.map((t) => ({ ...t, enabled: true })),
              })
            }
          >
            全选参与
          </button>
          <button
            className="button"
            disabled={busy}
            onClick={() => void calculate(true)}
          >
            拉取最新价格并计算
          </button>
          <button
            className="button"
            disabled={busy}
            onClick={() => void calculate(false)}
          >
            使用已有快照重新计算
          </button>
        </div>
        {result && (
          <div className="reference-summary">
            <p>
              加权参考价：<strong>{quoteText(result.reference)}</strong>
            </p>
            <p>
              建议报价：<strong>{quoteText(result.suggested)}</strong>
            </p>
            {result.error && <p className="error">{result.error}</p>}
            {result.warning && <p>{result.warning}</p>}
            <button
              className="button"
              disabled={busy || !result.suggested || !convert}
              onClick={() => {
                if (result.suggested) {
                  setFormal({ ...result.suggested });
                  setAdopted(true);
                  setChanged(true);
                }
              }}
            >
              采用建议价
            </button>
          </div>
        )}
        <h3>手动正式报价</h3>
        <p>
          当前正式价：
          {old
            ? `${old.currency ?? "USD"} · ${quoteText(formalFromPrice(old)).replaceAll("元/", `${old.currency ?? "USD"}/`)}`
            : "未配置"}
        </p>
        {isLegacy && (
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={convert}
              onChange={(e) => {
                setConvert(e.target.checked);
                if (e.target.checked) setFormal(emptyFormal(old.billing_type));
                setChanged(true);
              }}
            />
            将本模型旧USD报价明确改为人民币，请重新填写并核对金额
          </label>
        )}
        <FormalFields
          disabled={busy || !convert}
          value={formal}
          onChange={(v) => {
            setFormal(v);
            setChanged(true);
          }}
        />
        {!current.config.settings.pricing_export && (
          <p className="hint">
            尚未配置Silvermoon金额换算。人民币正式价可以保存，完成出口设置前不会对外同步；旧报价继续原规则。
          </p>
        )}
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {notice && <p role="status">{notice}</p>}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={close}>
          取消
        </button>
        <button
          className="button"
          disabled={busy}
          onClick={() => void save(false)}
        >
          保存参考规则
        </button>
        <button
          className="primary"
          disabled={busy || !convert}
          onClick={() => void save(true)}
        >
          保存正式报价
        </button>
      </div>
    </Modal>
  );
}

export function PricingExportModal({
  credential,
  draft,
  onSaved,
  onClose,
  onError,
}: BaseProps) {
  const [mode, setMode] = useState(
      draft.config.settings.pricing_export?.mode ?? "legacy_usd",
    ),
    [unit, setUnit] = useState(
      draft.config.settings.pricing_export?.cny_per_unit ?? "",
    ),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const cny = draft.config.prices.filter((p) => p.currency === "CNY"),
    legacy = draft.config.prices.filter((p) => p.currency !== "CNY");
  async function save() {
    if (
      !window.confirm(
        `此设置将影响${cny.length}个人民币报价的接口输出数值。请确认已核对Silvermoon接收单位；正式人民币金额保持不变。`,
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      const settings: PricingExport = {
        mode,
        cny_per_unit: mode === "cny" ? "1" : unit,
      };
      const d = await send<Draft>("pricing-export", credential, "PUT", {
        draft_revision: draft.revision,
        export: settings,
      });
      await onSaved(d);
      onClose();
    } catch (e) {
      setError(errorMessage(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="Silvermoon金额换算"
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body reference-pricing">
        <p>
          人民币正式价与接口金额单位分开设置；不自动采用站点显示汇率。当前人民币报价
          {cny.length}个，旧USD报价{legacy.length}个。
        </p>
        <label>
          接口金额单位
          <select
            aria-label="接口金额单位"
            value={mode}
            onChange={(e) => {
              setMode(e.target.value);
              if (e.target.value === "cny") setUnit("1");
            }}
          >
            <option value="legacy_usd">沿用旧接口单位</option>
            <option value="cny">接口数值直接表示人民币</option>
          </select>
        </label>
        <label>
          一个接口金额单位折合人民币多少元
          <input
            aria-label="Silvermoon金额换算值"
            value={mode === "cny" ? "1" : unit}
            disabled={mode === "cny"}
            inputMode="decimal"
            onChange={(e) => setUnit(e.target.value)}
          />
        </label>
        <p className="hint">
          按次输出=人民币正式价÷此值；按量输入倍率=人民币输入价÷(2×此值)。存在旧USD报价时，先显式迁移并核对接收端，才能切直接人民币模式。
        </p>
        <div className="table-scroll">
          <table>
            <thead>
              <tr>
                <th>模型</th>
                <th>人民币正式价</th>
              </tr>
            </thead>
            <tbody>
              {cny.slice(0, 20).map((p) => (
                <tr key={p.model_id}>
                  <td>
                    {
                      draft.config.models.find((m) => m.id === p.model_id)
                        ?.public_name
                    }
                  </td>
                  <td>{quoteText(formalFromPrice(p))}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {error && (
          <div role="alert" className="error">
            {error}
          </div>
        )}
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          取消
        </button>
        <button className="primary" disabled={busy} onClick={() => void save()}>
          确认影响并保存
        </button>
      </div>
    </Modal>
  );
}
