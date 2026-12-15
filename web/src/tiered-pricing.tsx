import { AddPriceField, usePriceFields, type VisibilityQuote } from "./optional-price-fields";
import {durationAmounts, durationPrice, durationTiers} from './cache-write';
import type { FormalQuote, PriceInput, QuoteTier, TieredQuote } from './contracts';
import { validMoney } from './ui';

export const tierFields = ['input', 'output', 'cache_read', 'cache_write', 'cache_write_1h', 'cache_write_12h', 'audio_input', 'audio_output'] as const;
export const tierNames = {input:'输入', output:'输出', cache_read:'缓存读', cache_write:'缓存写·普通', cache_write_1h:'缓存写·1小时', cache_write_12h:'缓存写·12小时', audio_input:'音频输入', audio_output:'音频输出'};
export function tierRange(tiers: QuoteTier[], index: number) {
  const lower = index ? (tiers[index - 1].up_to ?? 0) + 1 : 0;
  return `${lower.toLocaleString('en-US')}～${tiers[index].up_to == null ? '无上限' : tiers[index].up_to!.toLocaleString('en-US')}`;
}
export function tierError(value: TieredQuote, requireFree = true): string {
  if (!['context_length','input_tokens'].includes(value.basis)) return '请选择有效的阶梯判断指标。';
  if (value.tiers.length < 2 || value.tiers.length > 32) return '阶梯报价需要2～32档。';
  let previous = -1;
  for (let i=0;i<value.tiers.length;i++) {
    const t=value.tiers[i], prefix=`第${i+1}档：`;
    if(i===value.tiers.length-1 ? t.up_to!==null : t.up_to===null || !Number.isSafeInteger(t.up_to) || t.up_to<=previous || t.up_to>2147483647) return prefix+'上限须为递增的非负整数，末档须无上限。';
    previous=t.up_to??previous;
    if(t.per_request!=null) return prefix+'阶梯报价仅支持按量。';
    if(t.input==null||t.input===''||t.output==null||t.output==='') return prefix+'请填写输入和输出报价。';
    const amounts=tierFields.map(f=>t[f]).filter(v=>v!=null);
    if(amounts.some(v=>!validMoney(v!))) return prefix+'请填写非负金额，最多9位小数。';
    if(requireFree && amounts.every(v=>/^0(?:\.0+)?$/.test(v!))&&!t.free_confirmed) return prefix+'全部金额为0时，请明确确认本档免费。';
  }
  return '';
}
export function formalFromInput(p: PriceInput): FormalQuote {
  p=durationPrice(p);
  return {billing_type:p.billing_type,tiered:p.tiered,input:p.input_usd_per_million,output:p.output_usd_per_million,cache_read:p.cache_read_usd_per_million,cache_write:p.cache_write_usd_per_million,cache_write_1h:p.cache_write_1h_usd_per_million,cache_write_12h:p.cache_write_12h_usd_per_million,cache_write_mode:p.cache_write_mode,audio_input:p.audio_input_usd_per_million??null,audio_output:p.audio_output_usd_per_million??null,per_request:p.usd_per_request,free_confirmed:p.free_confirmed};
}
export function inputFromFormal(q: FormalQuote): PriceInput {
  q=durationAmounts(q);
  return {currency:'CNY',billing_type:q.billing_type,tiered:q.tiered?durationTiers(q.tiered):q.tiered,input_usd_per_million:q.input,output_usd_per_million:q.output,cache_read_usd_per_million:q.cache_read,cache_write_usd_per_million:q.cache_write,cache_write_1h_usd_per_million:q.cache_write_1h,cache_write_12h_usd_per_million:q.cache_write_12h,cache_write_mode:q.cache_write_mode,audio_input_usd_per_million:q.audio_input??null,audio_output_usd_per_million:q.audio_output??null,usd_per_request:q.per_request,free_confirmed:q.free_confirmed};
}
function blankAmounts() {return {input:null,output:null,cache_read:null,cache_write:null,cache_write_1h:null,cache_write_12h:null,cache_write_mode:"duration",audio_input:null,audio_output:null,per_request:null,free_confirmed:false};}
export function QuoteMode({value,onChange,disabled=false}:{value:FormalQuote;onChange:(value:FormalQuote)=>void;disabled?:boolean}) {
  if(value.billing_type!=='token')return null;
  return <label className="quote-mode"><span>报价形式</span><select aria-label="报价形式" disabled={disabled} value={value.tiered?'tiered':'fixed'} onChange={e=>{
    if(e.target.value==='fixed') {
      if(!window.confirm('切换为固定报价将清空全部阶梯，请重新填写固定价格。是否继续？'))return;
      onChange({billing_type:'token',...blankAmounts()});
    } else {
      const amounts={...blankAmounts(),...Object.fromEntries(tierFields.map(f=>[f,value[f]??null]))};
      onChange({billing_type:'token',...blankAmounts(),tiered:{basis:'context_length',tiers:[{...amounts,up_to:200000},{...amounts,up_to:null}]}});
    }
  }}><option value="fixed">固定报价</option><option value="tiered">阶梯报价</option></select></label>;
}
export function TieredFields({value,onChange,disabled=false,related=[]}:{value:TieredQuote;onChange:(value:TieredQuote)=>void;disabled?:boolean;related?:readonly VisibilityQuote[]}) {
  const visibility = usePriceFields(value.tiers, related);
  const fields = visibility.fields;
  const update=(i:number,patch:Partial<QuoteTier>)=>onChange({...value,tiers:value.tiers.map((t,j)=>j===i?{...t,...patch}:t)});
  return <fieldset disabled={disabled} className="tiered-editor">
    <div className="tiered-toolbar"><label><span>阶梯判断指标</span><select aria-label="阶梯判断指标" value={value.basis} onChange={e=>onChange({...value,basis:e.target.value})}><option value="context_length">总输入上下文长度</option><option value="input_tokens">计费输入Token</option></select></label>
    <button className="button" disabled={disabled||value.tiers.length>=32} onClick={()=>{
      const previous=value.tiers.at(-2)?.up_to??0;
      if(previous>=2147483647)return;
      const tiers=value.tiers.map(t=>({...t}));
      tiers.splice(tiers.length-1,0,{...tiers[tiers.length-1],up_to:Math.min(previous+200000,2147483647),free_confirmed:false});
      onChange({...value,tiers});
    }}>添加档位</button><AddPriceField fields={fields} disabled={disabled} onAdd={visibility.reveal}/><span>元/百万Token · {value.tiers.length}档</span></div>
    <p className="hint">按整次请求所在档位计价；上限包含该数值，下一档从上限加1开始。总输入上下文包含缓存；计费输入Token以银月实际计费输入为准。</p>
    <div className="table-scroll tiered-table-scroll" tabIndex={0} aria-label="阶梯报价明细"><table className="tiered-table"><thead><tr><th>Token范围</th><th>包含上限</th>{fields.map(f=><th key={f}>{tierNames[f]}</th>)}<th>免费确认</th><th>操作</th></tr></thead><tbody>{value.tiers.map((t,i)=><tr key={i}><td>{tierRange(value.tiers,i)}</td><td>{i===value.tiers.length-1?'无上限':<input aria-label={`第${i+1}档包含上限`} inputMode="numeric" value={t.up_to!=null&&t.up_to>=0?t.up_to:''} onChange={e=>update(i,{up_to:e.target.value===''?-1:Number(e.target.value)})}/>}</td>{fields.map(f=><td key={f}><input aria-label={`第${i+1}档${tierNames[f]}报价`} inputMode="decimal" value={t[f]??''} placeholder={f==='input'||f==='output'?'必填':'未配置'} onChange={e=>update(i,{[f]:e.target.value===''?null:e.target.value,free_confirmed:false})}/></td>)}<td><label className="checkbox-label"><input type="checkbox" aria-label={`确认第${i+1}档免费`} checked={t.free_confirmed} onChange={e=>update(i,{free_confirmed:e.target.checked})}/>本档免费</label></td><td><button className="button" disabled={disabled||value.tiers.length<=2} aria-label={`删除第${i+1}档`} onClick={()=>{const tiers=value.tiers.filter((_,j)=>i!==j).map(t=>({...t}));tiers[tiers.length-1].up_to=null;onChange({...value,tiers});}}>删除</button></td></tr>)}</tbody></table></div>
  </fieldset>;
}
