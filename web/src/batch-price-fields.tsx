import { AddPriceField, usePriceFields, type VisibilityQuote } from "./optional-price-fields";
import {durationAmounts,durationTiers} from './cache-write';
import type { FormalQuote } from "./contracts";
import { emptyFormal } from "./reference-pricing";
import { QuoteMode, TieredFields, tierError } from "./tiered-pricing";
import { validMoney } from "./ui";

const tokenFields = ["input", "output", "cache_read", "cache_write", "cache_write_1h", "cache_write_12h", "audio_input", "audio_output"] as const;
const fieldNames = { input: "输入", output: "输出", cache_read: "缓存读", cache_write: "缓存写·普通", cache_write_1h: "缓存写·1小时", cache_write_12h: "缓存写·12小时", audio_input: "音频输入", audio_output: "音频输出", per_request: "按次" };
export function sameQuote(a: FormalQuote, b: FormalQuote) {
  a=durationAmounts(a);b=durationAmounts(b);
  const normal = (v: string | null | undefined) => v == null ? null : v.includes(".") ? v.replace(/0+$/, "").replace(/\.$/, "") : v;
  if(a.tiered||b.tiered) return a.billing_type===b.billing_type && JSON.stringify(a.tiered?durationTiers(a.tiered):null)===JSON.stringify(b.tiered?durationTiers(b.tiered):null);
  return a.billing_type === b.billing_type && a.free_confirmed === b.free_confirmed &&
    [...tokenFields, "per_request" as const].every(f => normal(a[f]) === normal(b[f]));
}
export function quoteError(p: FormalQuote, requireFree = true) {
  if(p.tiered) return p.billing_type!=="token" ? "阶梯报价仅支持按量。" : tierError(p.tiered,requireFree);
  const values = p.billing_type === "request" ? [p.per_request] : [p.input, p.output, ...[p.cache_read, p.cache_write, p.cache_write_1h, p.cache_write_12h, p.audio_input, p.audio_output].filter(v => v != null)];
  if (values.some(v => v === null || v === "")) return "请补全正式报价；缓存或音频开启时也需填写金额。";
  if (values.some(v => !validMoney(v!))) return "请填写非负十进制金额，最多9位小数，且不超过金额上限。";
  const zero = (v: string | null) => v != null && /^0(?:\.0+)?$/.test(v);
  if (requireFree && values.every(zero) && !p.free_confirmed) return "全部价格为0时，请明确确认免费。";
  return "";
}
export function BillingSelect({value, disabled, onChange}: {value: FormalQuote; disabled: boolean; onChange: (v: FormalQuote) => void}) {
  return <select aria-label="正式计费方式" value={value.billing_type} disabled={disabled} onChange={e => {
    const type = e.target.value as FormalQuote["billing_type"];
    if ((value.tiered || [...tokenFields, "per_request" as const].some(f => value[f] != null)) && !window.confirm("切换计费方式将清空本行原有价格输入，是否继续？")) return;
    onChange(emptyFormal(type));
  }}><option value="request">按次</option><option value="token">按量</option></select>;
}
export function BatchPriceFields({ value, disabled, onChange, related = [] }: {value: FormalQuote; disabled: boolean; onChange: (v: FormalQuote) => void; related?: readonly VisibilityQuote[]}) {
  const visibility = usePriceFields([value], related);
  const fields = value.billing_type === "request" ? ["per_request" as const] : visibility.fields;
  const values = fields.map(f => value[f]).filter(v => v != null);
  const allZero = values.length > 0 && !quoteError(value, false) && values.every(v => /^0(?:\.0+)?$/.test(v!));
  return <fieldset disabled={disabled} className="batch-inline-price-fields">
    <QuoteMode value={value} onChange={onChange} disabled={disabled}/>
    {value.tiered ? <details className="batch-tiered-editor"><summary>编辑阶梯·{value.tiered.tiers.length}档</summary><TieredFields related={related} value={value.tiered} onChange={tiered=>onChange({...value,tiered})} disabled={disabled}/></details> : <><div className="batch-amounts">{fields.map(f => {
      const optional = f !== "input" && f !== "output" && f !== "per_request";
      return <label key={f} className="batch-amount">
        {f !== "per_request" && <span>{optional ? <><input type="checkbox" aria-label={`启用${fieldNames[f]}报价`} checked={value[f] != null}
          onChange={e => onChange({...value, [f]: e.target.checked ? "" : null, free_confirmed: false})}/>{fieldNames[f]}</> : fieldNames[f]}</span>}
        <input aria-label={`${fieldNames[f]}正式报价`} inputMode="decimal" value={value[f] ?? ""}
          disabled={disabled || (optional && value[f] == null)} placeholder="未填写"
          onChange={e => onChange({...value, [f]: e.target.value, free_confirmed: false})}/>
      </label>;
    })}</div>
    {value.billing_type === "token" && <AddPriceField fields={visibility.fields} disabled={disabled} onAdd={f => {visibility.reveal(f); onChange({...value,[f]:"",free_confirmed:false});}}/>}
    <small>{value.billing_type === "request" ? "元/次" : "元/百万 Token"}</small>
    {allZero && <label className="checkbox-label"><input type="checkbox" checked={value.free_confirmed}
      onChange={e => onChange({...value, free_confirmed: e.target.checked})}/>明确确认全部适用价格为0时免费</label>}
    </>}
  </fieldset>;
}
