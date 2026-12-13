import { useEffect, useRef, useState } from "react";
import type {
  Channel,
  Draft,
  FormalQuote,
  PricingResult,
  PricingSource,
  PricingSourceWrite,
  Price,
  QuoteAmounts,
} from "./contracts";
import { ApiError, send } from "./api";
import { Modal } from "./ui";

const browserUA =
  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0";
const amountFields = ["input", "output", "cache_read", "cache_write", "audio_input", "audio_output"] as const;
const names: Record<string, string> = {
  input: "输入",
  output: "输出",
  cache_read: "缓存读",
  cache_write: "缓存写",
  audio_input: "音频输入",
  audio_output: "音频输出",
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
  audio_input: null,
  audio_output: null,
  per_request: null,
  free_confirmed: false,
});
export const formalFromPrice = (p: Price): FormalQuote => ({
  billing_type: p.billing_type,
  input: p.input_usd_per_million,
  output: p.output_usd_per_million,
  cache_read: p.cache_read_usd_per_million,
  cache_write: p.cache_write_usd_per_million,
  audio_input: p.audio_input_usd_per_million ?? null,
  audio_output: p.audio_output_usd_per_million ?? null,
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
    : `输入 ${p.input ?? "—"} / 输出 ${p.output ?? "—"} / 缓存读 ${p.cache_read ?? "未提供"} / 缓存写 ${p.cache_write ?? "未提供"}${p.audio_input != null || p.audio_output != null ? ` / 音频输入 ${p.audio_input ?? "未提供"} / 音频输出 ${p.audio_output ?? "未提供"}` : ""} 元/百万Token`;
}
// Currency codes stay in the API contract; the management UI uses familiar units.
// Historical USD amounts retain their actual unit until explicitly migrated.
export const priceCurrencyLabel = (price: Pick<Price, "currency">) => price.currency === "CNY" ? "元" : "美元";
export const priceUnit = (price: Pick<Price, "currency" | "billing_type">) => `${priceCurrencyLabel(price)}/${price.billing_type === "request" ? "次" : "百万 Token"}`;
export function QuoteValues({ quote, missing = "未提供", currency = "元" }: {
  quote?: (QuoteAmounts & { billing_type?: string }) | null;
  missing?: string;
  currency?: string;
}) {
  if (!quote) return <span>未生成</span>;
  if (quote.billing_type === "request") return <span>{quote.per_request ?? missing} {currency}/次</span>;
  return <span className="quote-values">
    {([['input', '输入'], ['output', '输出'], ['cache_read', '缓存读'], ['cache_write', '缓存写'], ...(quote.audio_input != null || quote.audio_output != null ? [['audio_input', '音频输入'], ['audio_output', '音频输出']] as const : [])] as const).map(([field, label]) =>
      <span className={`quote-value${quote[field] == null ? " is-missing" : ""}`} key={field} data-price-field={field} title={quote[field] == null ? "此项价格未提供，不能视为0。" : undefined}><span>{label}</span><b>{quote[field] ?? missing}</b></span>)}
    <span className="quote-unit">{currency}/百万Token</span>
  </span>;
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
        正式报价按人民币保存，最多9位小数；缓存及音频留空表示不单独配置。建议值可手动调整，保存后才生效。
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
  preset?: boolean;
  editing?: boolean;
};
function emptyCookiePreset(h: HeaderRow) {
  return h.preset && !h.original && !h.remove && h.value === "" && h.name.trim().toLowerCase() === "cookie";
}
function withCookiePreset(rows: HeaderRow[], mode: string): HeaderRow[] {
  if (mode !== "remote") return rows.filter((h) => !emptyCookiePreset(h));
  if (rows.some((h) => h.name.trim().toLowerCase() === "cookie")) return rows;
  return [...rows, { original: "", name: "Cookie", value: "", remove: false, preset: true }];
}
export function PricingSourcePanel({
  channel,
  credential,
  draft,
  onSaved,
  onClose,
  onError,
  onStateChange,
}: BaseProps & { channel: Channel; onStateChange: (state: {dirty: boolean; busy: boolean}) => void }) {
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
      () => withCookiePreset(
        channel.pricing_source?.header_names?.map((name) => ({
          original: name,
          name,
          value: "",
          remove: false,
        })) ?? [], channel.pricing_source?.mode ?? "remote",
      ),
    ),
    [clear, setClear] = useState(false),
    [content, setContent] = useState(""),
    [storedContent, setStoredContent] = useState(""),
    [result, setResult] = useState<PricingResult | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [query, setQuery] = useState(""),
    [page, setPage] = useState(0);
  // Track edits against what this editor opened with, independently of the
  // page's configuration snapshot used for revision checks.
  const [sourceBaseline, setSourceBaseline] = useState(() => JSON.stringify(source));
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
    JSON.stringify(source) !== sourceBaseline ||
    clear ||
    headers.some((h) => !emptyCookiePreset(h) && (h.remove || h.value || h.original !== h.name));
  const unsavedInput = dirty || (content.trim() !== "" && content !== storedContent);
  useEffect(() => onStateChange({dirty: unsavedInput, busy}), [unsavedInput, busy, onStateChange]);
  // Only the editor's explicitly accepted revision is passed here. Advance after
  // Key-only saves, but keep the original CAS basis if the source changed.
  useEffect(() => {
    const next = draft.config.channels.find(c => c.id === channel.id)?.pricing_source;
    if (draft.revision > current.revision && JSON.stringify(next) === JSON.stringify(persisted))
      setCurrent(draft);
  }, [draft, current.revision, persisted, channel.id]);
  function close() {
    if (!busy) onClose();
  }
  function request(): PricingSourceWrite {
    const updates: Record<string, string | null> = {},
      seen = new Set<string>();
    for (const h of headers) {
      if (emptyCookiePreset(h)) continue;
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
      setSourceBaseline(JSON.stringify(saved));
      setHeaders(
        withCookiePreset(saved.header_names?.map((name) => ({
          original: name,
          name,
          value: "",
          remove: false,
        })) ?? [], saved.mode),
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
      if (store) setStoredContent(content);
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
    <>
      <div className="dialog-body reference-pricing">
        <p className="hint">配置渠道参考价格的获取方式，保存来源及快照不会修改对外模型报价。</p>
        <div className="form-grid">
          <label>
            来源模式
            <select
              value={source.mode}
              aria-label="价格来源模式"
              onChange={(e) => {
                const mode = e.target.value;
                setSource({ ...source, mode });
                setHeaders((rows) => withCookiePreset(rows, mode));
              }}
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
                    {/* Mount secret inputs only after an explicit edit action;
                        password managers can ignore autocomplete="off". */}
                    {h.editing ? <input
                      aria-label={`请求头值${i + 1}`}
                      type="password"
                      autoComplete="new-password"
                      autoFocus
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
                    /> : <div className="source-header-value">
                      <span className="hint">{h.original ? "已配置，留空保留" : "未填写"}</span>
                      <button
                        className="text-link"
                        aria-label={`${h.original ? "修改" : "填写"}请求头值${i + 1}`}
                        disabled={busy || h.remove}
                        onClick={() => setHeaders(headers.map((v, n) => n === i ? {...v, editing: true} : v))}
                      >{h.original ? "修改" : "填写"}</button>
                    </div>}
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
              { original: "", name: "", value: "", remove: false, editing: true },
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
                        <QuoteValues quote={p.page_price ? {...p.page_price, billing_type: p.billing_type} : null} currency="渠道单位"/>
                      </td>
                      <td>
                        <QuoteValues quote={p}/>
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
    </>
  );
}
