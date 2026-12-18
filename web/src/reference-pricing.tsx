import {parsePricingCurl, pricingCurlText, type ImportedPricingCurl} from "./pricing-curl";
import { AddPriceField, populatedPriceFields, usePriceFields, priceFields, type PriceField } from "./optional-price-fields";
import {durationAmounts} from './cache-write';
import {formalFromInput} from './tiered-pricing';
import { useEffect, useRef, useState } from "react";
import type {
  Channel,
  Draft,
  FormalQuote,
  PricingResult,
  PricingSource,
  PricingSourceWrite,
  PricingHeadersView,
  Price,
  QuoteAmounts,
  TieredQuote,
} from "./contracts";
import { QuoteMode, TieredFields, tierRange } from "./tiered-pricing";
import { ApiError, send } from "./api";
import { Modal } from "./ui";
import { PriceGroupPicker } from "./price-group-picker";
import {PriceGroupScope,priceGroupID,priceInGroup} from './price-group-scope';

const browserUA =
  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36 Edg/158.0.0.0";
const names: Record<string, string> = {
  input: "输入",
  output: "输出",
  cache_read: "缓存读",
  cache_write: "缓存写·普通", cache_write_1h: "缓存写·1小时", cache_write_12h: "缓存写·12小时",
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
  cache_write: null, cache_write_1h:null, cache_write_12h:null, cache_write_mode:"duration",
  audio_input: null,
  audio_output: null,
  per_request: null,
  free_confirmed: false,
});
export const formalFromPrice = (p: Price): FormalQuote => formalFromInput(p);
function errorMessage(e: unknown) {
  return e instanceof ApiError && e.status === 409
    ? "配置或价格来源已变化，输入已保留。请刷新核对后重新预览。"
    : e instanceof Error
      ? e.message
      : "操作失败";
}
export function quoteText(p: FormalQuote | undefined | null) {
  if (!p) return "未生成";
  if(p.tiered) return `阶梯·${p.tiered.tiers.length}档（${p.tiered.basis === "context_length" ? "总输入上下文" : "计费输入Token"}）`;
  p=durationAmounts(p);
  return p.billing_type === "request"
    ? `${p.per_request ?? "—"} 元/次`
    : priceFields.filter(f => f === 'input' || f === 'output' || p![f] != null).map(f => `${names[f]} ${p![f] ?? "—"}`).join(" / ") + " 元/百万Token";
}
// Currency codes stay in the API contract; the management UI uses familiar units.
// Historical USD amounts retain their actual unit until explicitly migrated.
export const priceCurrencyLabel = (price: Pick<Price, "currency">) => price.currency === "CNY" ? "元" : "美元";
export const priceUnit = (price: Pick<Price, "currency" | "billing_type">) => `${priceCurrencyLabel(price)}/${price.billing_type === "request" ? "次" : "百万 Token"}`;
export function QuoteValues({ quote, missing = "未提供", currency = "元", fields }: {
  quote?: (QuoteAmounts & { billing_type?: string; tiered?: TieredQuote | null }) | null;
  missing?: string;
  currency?: string;
  fields?: readonly PriceField[];
}) {
  if (!quote) return <span>未生成</span>;
  if (quote.tiered) return <details className="tiered-quote-view"><summary>阶梯·{quote.tiered.tiers.length}档</summary><div className="tiered-view-content"><p>{quote.tiered.basis === "context_length" ? "总输入上下文长度" : "计费输入Token"} · 整次请求按所在档位计价</p><div className="table-scroll"><table><thead><tr><th>Token范围（含上限）</th><th>报价</th></tr></thead><tbody>{quote.tiered.tiers.map((tier,i)=><tr key={i}><td>{tierRange(quote.tiered!.tiers,i)}</td><td><QuoteValues quote={tier} currency={currency} missing={missing} fields={populatedPriceFields([quote])}/></td></tr>)}</tbody></table></div></div></details>;
  if (quote.billing_type === "request") return <span>{quote.per_request ?? missing} {currency}/次</span>;
  const amounts=durationAmounts(quote);
  return <span className="quote-values">
    {priceFields.filter(f => f === 'input' || f === 'output' || (fields ? fields.includes(f) : amounts[f] != null)).map(field =>
      <span className={`quote-value${amounts[field] == null ? " is-missing" : ""}`} key={field} data-price-field={field} title={amounts[field] == null ? "此项价格未提供，不能视为0；同步时由接入方按自身规则处理。" : undefined}><span>{names[field]}</span><b>{amounts[field] ?? missing}</b></span>)}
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
  const visibility = usePriceFields([value]);
  return (
    <fieldset disabled={disabled} className="reference-formal">
      <label>
        正式计费方式
        <select
          aria-label="正式计费方式"
          value={value.billing_type}
          onChange={(e) =>
            (!value.tiered || window.confirm("切换计费方式将清空全部阶梯报价，是否继续？")) && onChange({ ...emptyFormal(e.target.value as "request" | "token") })
          }
        >
          <option value="request">按次（元/次）</option>
          <option value="token">按量（元/百万Token）</option>
        </select>
      </label>
      <QuoteMode value={value} onChange={onChange} disabled={disabled}/>
      {value.tiered ? <TieredFields value={value.tiered} onChange={tiered=>onChange({...value,tiered})} disabled={disabled}/> : <><div className="form-grid">
        {(value.billing_type === "request"
          ? ["per_request"]
          : visibility.fields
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
      {value.billing_type === "token" && <AddPriceField fields={visibility.fields} onAdd={f=>{visibility.reveal(f);onChange({...value,[f]:"",free_confirmed:false});}}/>}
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
      </>}<p className="hint">
        正式报价按人民币保存，最多9位小数；各时长缓存写分别填写；留空不等于0，同步时由接入方按自身规则处理。建议值可手动调整，保存后才生效。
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
          ...(channel.adapter === "sub2api" ? {format: "sub2api"} : {}),
          url: channel.base_url.replace(/\/(?:v1|v1beta)\/?$/, "").replace(/\/$/, "") + (channel.adapter === "sub2api" ? "/api/v1/model-plaza" : "/api/pricing"),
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
    [resultGroup,setResultGroup]=useState(''),
    [groupScope,setGroupScope]=useState('selected'),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [query, setQuery] = useState(""),
    [page, setPage] = useState(0);
  // Track edits against what this editor opened with, independently of the
  // page's configuration snapshot used for revision checks.
  const [sourceBaseline, setSourceBaseline] = useState(() => JSON.stringify(source));
  const [curlOpen,setCurlOpen]=useState(false),[curlExport,setCurlExport]=useState<string|null>(null);
  const [authOpen,setAuthOpen]=useState(false),[showHeaders,setShowHeaders]=useState(false),[headerBusy,setHeaderBusy]=useState(false);
  const [savedHeaders,setSavedHeaders]=useState<Record<string,string>|null>(null);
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
  useEffect(() => onStateChange({dirty: unsavedInput, busy:busy||headerBusy}), [unsavedInput, busy, headerBusy, onStateChange]);
  // Only the editor's explicitly accepted revision is passed here. Advance after
  // Key-only saves, but keep the original CAS basis if the source changed.
  useEffect(() => {
    const next = draft.config.channels.find(c => c.id === channel.id)?.pricing_source;
    if (draft.revision > current.revision && JSON.stringify(next) === JSON.stringify(persisted))
      setCurrent(draft);
  }, [draft, current.revision, persisted, channel.id]);
  useEffect(()=>{setShowHeaders(false);setSavedHeaders(null);},[persisted?.secret_ref,current.revision]);
  async function storedHeaders():Promise<Record<string,string>> {
    if(!persisted?.secret_ref)return {};
    return (await send<PricingHeadersView>(`channels/${channel.id}/pricing-source/headers`,credential,'POST',{draft_revision:current.revision})).headers;
  }
  async function toggleHeaders(){
    if(showHeaders){setShowHeaders(false);setSavedHeaders(null);return;}
    setHeaderBusy(true);setError('');
    try{setSavedHeaders(clear?{}:await storedHeaders());setShowHeaders(true);}
    catch(e){setError(errorMessage(e));onError(e);}finally{setHeaderBusy(false);}
  }
  function importCurl(parsed:ImportedPricingCurl){
    setSource({...source,mode:'remote',url:parsed.url,cache_write_choices:undefined});
    setHeaders(withCookiePreset(Object.entries(parsed.headers).map(([name,value])=>({original:'',name,value,remove:false,editing:true})),'remote'));
    setClear(true);setSavedHeaders(null);setShowHeaders(false);setResult(null);setPage(0);setError('');setAuthOpen(true);setCurlOpen(false);
    setNotice(`已填入价格 URL 和 ${Object.keys(parsed.headers).length} 项请求头，待测试和保存。分组及金额换算沿用当前设置。${parsed.ignored.length?'已跳过传输专用头：'+parsed.ignored.join('、')+'。':''}`);
  }
  async function copyCurl(){
    setHeaderBusy(true);setError('');
    try{
      if(persisted?.secret_ref&&!clear&&new URL(source.url).origin!==new URL(persisted.url).origin)
        throw new Error('价格地址跨源变化，请先清除原请求头并填写新地址的认证，再复制 cURL。');
      const req=request();const merged:Record<string,string>=Object.assign(Object.create(null),clear?{}:await storedHeaders());
      for(const [name,value] of Object.entries(req.headers??{})){
        const previous=Object.keys(merged).find(k=>k.toLowerCase()===name.toLowerCase());if(previous)delete merged[previous];
        if(value!==null)merged[name]=value;
      }
      if(!Object.keys(merged).some(k=>k.toLowerCase()==='user-agent'))merged['User-Agent']=browserUA;
      if(!Object.keys(merged).some(k=>k.toLowerCase()==='accept'))merged.Accept='application/json';
      const text=pricingCurlText(source.url,merged);
      try{await navigator.clipboard.writeText(text);setNotice('cURL 已复制，可直接用于核对本次价格请求。');}catch{setCurlExport(text);}
    }catch(e){setError(errorMessage(e));onError(e);}finally{setHeaderBusy(false);}
  }
  function close() {
    if (!busy&&!headerBusy) onClose();
  }
  function request(candidateSource = source): PricingSourceWrite {
    const updates: Record<string, string | null> = Object.create(null),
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
    let group = candidateSource.group;
    if (channel.adapter === "sub2api") {
      group = group.trim();
      if (!result?.group_names?.[group]) {
        const ids = Object.entries(result?.group_names ?? {}).filter(([, name]) => name === group).map(([id]) => id);
        if (ids.length === 1) group = ids[0];
      }
    }
    return {
      draft_revision: current.revision,
      source: {...candidateSource, group},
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
  async function fetchPrices(store: boolean, candidateSource = source) {
    setBusy(true);
    setError("");
    const task = ++seq.current;
    try {
      if (store && dirty)
        throw new Error("请先保存来源配置，再拉取或导入快照。");
      const candidate=!store?request(candidateSource):undefined;
      const fetchedGroup=candidate?.source.group??persisted?.group??candidateSource.group;
      const out = await send<PricingResult>(
        `channels/${channel.id}/${store ? "pricing-snapshots" : "pricing-source/test"}`,
        credential,
        "POST",
        {
          draft_revision: current.revision,
          ...(candidate ? { candidate } : {}),
          ...(source.mode === "import" && content ? { content } : {}),
        },
        35000,
      );
      if (task !== seq.current) return;
      setResult(out);
      setResultGroup(fetchedGroup);setGroupScope('selected');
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
  const scopedItems=(result?.items??[]).filter(p=>groupScope==='all'||!!result&&priceInGroup(p,resultGroup,result));
  const rows = scopedItems.filter((p) =>
    p.model_name.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <>
      <div className="dialog-body reference-pricing">
        <p className="hint">配置渠道参考价格，保存来源或快照不会修改正式报价。</p>
        <div className="form-grid source-connection-fields">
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
              <option value="import">手动导入{channel.adapter === "sub2api" ? "Sub2API" : "NewAPI"} JSON</option>
            </select>
          </label>
          <label>
            完整价格URL
            <input
              aria-label="完整价格URL"
              value={source.url}
              onChange={(e) => setSource({ ...source, url: e.target.value, cache_write_choices: undefined })}
            />
          </label>
        </div>
        {source.mode==='remote'&&<div className="source-curl-actions"><button className="button" disabled={busy||headerBusy} onClick={()=>setCurlOpen(true)}>导入 cURL</button><button className="button" disabled={busy||headerBusy} onClick={()=>void copyCurl()}>复制 cURL</button><span className="hint">粘贴浏览器复制的 cURL，自动填写地址与请求头</span></div>}
        <div className="source-group-row">
          <label>
            价格分组
            <PriceGroupPicker
              value={source.group}
              groups={result?.groups ?? {}}
              names={result?.group_names}
              sub2api={channel.adapter === "sub2api"}
              onChange={group => setSource({...source, group, ...(group !== source.group ? {cache_write_choices: undefined} : {})})}
            />
          </label>
          <button className="button" disabled={busy||headerBusy} title="读取价格和分组清单，不保存配置或快照。" onClick={() => void fetchPrices(false)}>测试获取与解析</button>
        </div>
        <div className="form-grid source-conversion-fields">
          <label title="多少渠道金额等于人民币1元，按渠道实际充值比例填写。">
            渠道金额换算
            <input
              aria-label="渠道金额换算"
              inputMode="decimal"
              value={source.units_per_cny}
              onChange={(e) =>
                setSource({ ...source, units_per_cny: e.target.value })
              }
            />
          </label>
          <label title="接口金额转页面标价的系数，通常为1。">
            页面金额系数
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
        <p className="source-price-formula" title="请用网站显示的一条价格核对；充值折扣不会自动叠加。">人民币价 = 接口单价 × 分组倍率 × 页面系数 ÷ 渠道金额换算</p>
        <details className="source-settings-details">
          <summary>换算与计费说明</summary>
          <p className="hint">渠道金额换算表示“多少渠道金额等于人民币1元”；页面系数用于接口金额与页面标价不同的情况，通常填1。请用网站显示的一条价格核对，充值折扣不会自动叠加。</p>
          {channel.adapter === "sub2api" && <p className="hint">先测试读取分组，再选择调用Key所属分组并重新测试；公开分组不代表Key有使用权限。按量价格自动从每Token换算到每百万Token，专属倍率替代默认分组倍率；阶梯、分时和不同缓存写时长价格需手动定价。</p>}
        </details>
        <details className="source-settings-details source-auth-settings" open={authOpen} onToggle={e=>setAuthOpen(e.currentTarget.open)}>
          <summary>认证与请求头 <span>{headers.filter(h => !emptyCookiePreset(h) && !h.remove && (h.original || h.value)).length ? `已配置 ${headers.filter(h => !emptyCookiePreset(h) && !h.remove && (h.original || h.value)).length} 项` : "无需登录时可跳过"}</span></summary>
        <div className="source-auth-content">
        <p className="hint">
          可添加Cookie、Authorization、new-api-user、Referer等。已有值留空保留，删除需勾选。请求头值加密保存，可点击显示核对。
        </p>
        {channel.adapter === "sub2api" && <p className="hint">模型广场需要登录时，Authorization应填写网站登录令牌（Bearer …），与调用模型的API Key不同；未开放模型广场的站点无法在线获取。</p>}
        <div className="source-auth-actions"><button className="button" aria-pressed={showHeaders} disabled={busy||headerBusy} onClick={()=>void toggleHeaders()}>{headerBusy?'读取中…':showHeaders?'隐藏请求头值':'显示请求头值'}</button></div>
        <div className="table-scroll source-headers-table">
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
                      type={showHeaders?"text":"password"}
                      autoComplete="new-password"
                      autoFocus={headers.length===1}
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
                      <span className={showHeaders?"source-header-plain":"hint"} title={showHeaders?(h.value||(!clear&&savedHeaders?Object.entries(savedHeaders).find(([name])=>name.toLowerCase()===h.original.toLowerCase())?.[1]:undefined)):undefined}>{showHeaders?(h.value||(!clear&&savedHeaders?Object.entries(savedHeaders).find(([name])=>name.toLowerCase()===h.original.toLowerCase())?.[1]:undefined)||(h.original&&!clear?"已配置，留空保留":"未填写")):(h.original?"已配置，留空保留":h.value?"已填写":"未填写")}</span>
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
        </div>
        </details>
        {source.mode === "import" && (
          <label>
            {channel.adapter === "sub2api" ? "Sub2API模型广场JSON" : "NewAPI价格JSON"}
            <textarea
              aria-label={channel.adapter === "sub2api" ? "Sub2API模型广场JSON" : "NewAPI价格JSON"}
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
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        {notice && <p role="status">{notice}</p>}
        {result && (
          <>
            {priceGroupID(channel.adapter==='sub2api'?source.group.trim():source.group,result)!==priceGroupID(resultGroup,result)&&<p className="error" role="status">价格分组已修改；下方仍是 {resultGroup} 分组的上次解析结果，请重新测试获取。</p>}
            {!Object.hasOwn(result.groups,priceGroupID(resultGroup,result))&&<p className="error" role="alert">未找到所选价格分组，请选择有效分组并重新获取；显示全部可查看诊断记录。</p>}
            {result.items.some(p => p.cache_write_options?.length) && <p className="hint">缓存读采用来源提供的首项；普通、1小时、12小时缓存写分别保留，各阶梯独立取价。重新保存快照后，显式生成并保存正式报价才会更新报价。</p>}
            <p>
              共{scopedItems.length}个模型，可用
              {scopedItems.filter((p) => !p.error).length}个{scopedItems.length!==result.items.length&&`（全部${result.items.length}个）`} ·{" "}
              {result.fetched_at}
            </p>
            <div className="source-model-filter"><PriceGroupScope value={groupScope} onChange={value=>{setGroupScope(value);setPage(0);}} group={resultGroup} catalog={result}/><input
              aria-label="搜索来源模型"
              placeholder="搜索模型名称"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setPage(0);
              }}
            /></div>
            <div className="table-scroll reference-result source-pricing-result">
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
                      <td title={p.model_name}>{p.model_name}</td>
                      <td>{p.billing_type === "request" ? "按次" : p.billing_type === "token" ? "按量" : "需手动"}</td>
                      <td>
                        <QuoteValues quote={p.page_tiered ? {...emptyFormal("token"),tiered:p.page_tiered} : p.page_price ? {...p.page_price, billing_type: p.billing_type} : null} currency="渠道单位"/>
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
      <div className="dialog-footer source-settings-footer">
        <button className="button source-snapshot-action" disabled={busy||headerBusy} title="来源配置更改后请先保存，再获取价格快照。" onClick={() => void fetchPrices(true)}>
          {source.mode === "import" ? "导入价格快照" : "拉取并保存价格快照"}
        </button>
        <button className="button" disabled={busy||headerBusy} onClick={close}>
          关闭
        </button>
        <button className="primary" disabled={busy||headerBusy} onClick={() => void save()}>
          保存来源配置
        </button>
      </div>
      {curlOpen&&<CurlImportModal onClose={()=>setCurlOpen(false)} onImport={importCurl}/>}
      {curlExport!==null&&<Modal title="复制价格请求 cURL" className="pricing-curl-dialog" onClose={()=>setCurlExport(null)}><div className="dialog-body"><p className="hint">剪贴板不可用，可选中下方内容手动复制。</p><textarea aria-label="价格请求 cURL" readOnly value={curlExport} rows={10} onFocus={e=>e.target.select()}/></div><div className="dialog-footer"><button className="button" onClick={()=>setCurlExport(null)}>关闭</button></div></Modal>}
    </>
  );
}

function CurlImportModal({onClose,onImport}:{onClose:()=>void;onImport:(result:ImportedPricingCurl)=>void}){
 const [text,setText]=useState(''),[error,setError]=useState('');
 async function paste(){try{setText(await navigator.clipboard.readText());setError('');}catch{setError('未能读取剪贴板，请在输入框内按 Ctrl+V 粘贴。');}}
 return <Modal title="导入价格请求 cURL" className="pricing-curl-dialog" onClose={onClose}><div className="dialog-body"><p className="hint">在浏览器开发者工具的请求上选择「复制为 cURL」，将整段命令粘贴到这里。</p><textarea aria-label="粘贴价格请求 cURL" value={text} rows={10} maxLength={131072} autoComplete="off" spellCheck={false} onChange={e=>setText(e.target.value)}/>{error&&<p className="error" role="alert">{error}</p>}<p className="hint">填入后替换价格地址和请求头，分组及金额换算沿用当前设置。</p></div><div className="dialog-footer"><button className="button" onClick={()=>void paste()}>粘贴剪贴板</button><button className="button" onClick={onClose}>取消</button><button className="primary" disabled={!text.trim()} onClick={()=>{try{onImport(parsePricingCurl(text));}catch(e){setError(e instanceof Error?e.message:'cURL 格式无效。');}}}>解析并填入</button></div></Modal>;
}
