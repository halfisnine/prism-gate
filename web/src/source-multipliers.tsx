import {durationAmounts} from './cache-write';
import type { QuoteAmounts, ReferenceResult, SourcePrice } from './contracts';
import { tierRange } from "./tiered-pricing";
import { QuoteValues } from './reference-pricing';

// Display only: exact integer multiplication, rounded once to nine decimals.
// Actual weighted arithmetic and its final rounding remain on the server.
function product(a: string, b: string): string | null {
  const parse=(value:string)=>{
    if(!/^\d+(?:\.\d{1,9})?$/.test(value))return null;
    const [whole,fraction='']=value.split('.');
    const n=BigInt(whole)*1000000000n+BigInt(fraction.padEnd(9,'0'));
    return n<=9223372036854775807n?n:null;
  };
  const x=parse(a),y=parse(b);if(x===null||y===null)return null;
  const rounded=(x*y+500000000n)/1000000000n;
  if(rounded>9223372036854775807n)return null;
  return `${rounded/1000000000n}${rounded%1000000000n?'.'+String(rounded%1000000000n).padStart(9,'0').replace(/0+$/,''):''}`;
}
export function MultipliedSourcePrice({price,multiplier}:{price?:SourcePrice|null;multiplier:string}){
  if(!price||price.error||!['request','token'].includes(price.billing_type??''))return <span>—</span>;
  const fields=['input','output','cache_read','cache_write', 'cache_write_1h', 'cache_write_12h','audio_input','audio_output','per_request'] as const;
  let invalid=false;
  const scale=<T extends QuoteAmounts,>(value:T)=>{
    value=durationAmounts(value);
    const amounts=Object.fromEntries(fields.map(field=>[field,value[field]==null?null:product(value[field]!,multiplier)]));
    if(fields.some(field=>value[field]!=null&&amounts[field]===null))invalid=true;
    return {...value,...amounts};
  };
  const scaled=scale(price);
  if(price.tiered)scaled.tiered={...price.tiered,tiers:price.tiered.tiers.map(t=>({...t,...scale(t),up_to:t.up_to,free_confirmed:t.free_confirmed}))};
  if(invalid)return <span>请核对倍率及金额</span>;
  return <span title="来源原价 × 该来源倍率；此处最多显示9位小数，最终加权由服务端精确计算。"><QuoteValues quote={scaled}/></span>;
}
export function calculationFormula(result:Pick<ReferenceResult,"items"|"reference"|"suggested"|"error">,fallback:string):string{
  if(!result.reference||!result.suggested||result.error)return '';
  if(result.reference.tiered && result.suggested.tiered){
    const tiers=result.reference.tiered.tiers;
    return tiers.map((tier,index)=>{
      const start=index?(tiers[index-1].up_to??0)+1:0;
      const items=result.items.map(item=>{
        if(!item.price?.tiered)return item;
        const selected=item.price.tiered.tiers.find(t=>t.up_to==null||start<=t.up_to);
        return {...item,price:{...item.price,...selected,tiered:null}};
      });
      return `${tierRange(tiers,index)} Token：${calculationFormula({...result,items,reference:{...result.reference!,...tier,tiered:null},suggested:{...result.suggested!,...result.suggested!.tiered!.tiers[index],tiered:null}},fallback)}`;
    }).join('；');
  }
  const included=result.items.map(item=>({...item,price:item.price?durationAmounts(item.price):item.price})).filter(i=>i.enabled&&i.status==='included'&&i.price&&!/^0(?:\.0+)?$/.test(i.weight));
  const fields=result.reference.billing_type==='request'?['per_request'] as const:['input','output','cache_read','cache_write', 'cache_write_1h', 'cache_write_12h','audio_input','audio_output'] as const;
  const labels={per_request:'按次',input:'输入',output:'输出',cache_read:'缓存读',cache_write:'缓存写·普通', cache_write_1h:'缓存写·1小时', cache_write_12h:'缓存写·12小时',audio_input:'音频输入',audio_output:'音频输出'};
  const unit=result.reference.billing_type==='request'?'元/次':'元/百万Token';
  return fields.flatMap(field=>{
    if(result.suggested?.[field]==null||!included.length||included.some(i=>i.price?.[field]==null))return [];
    const sum=included.map(i=>`${i.price![field]} × ${i.multiplier??fallback} × ${i.weight}`).join(' + ');
    return [`${labels[field]}：[(${sum}) ÷ (${included.map(i=>i.weight).join(' + ')})] → ${result.suggested[field]} ${unit}`];
  }).join('；');
}
