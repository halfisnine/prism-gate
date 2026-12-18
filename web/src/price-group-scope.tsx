import type {PricingResult,SourcePrice} from './contracts';
type Groups=Pick<PricingResult,'groups'|'group_names'>;
export function priceGroupID(group:string,catalog:Groups){
 if(Object.hasOwn(catalog.groups,group))return group;
 const matches=Object.entries(catalog.group_names??{}).filter(([,name])=>name===group);
 return matches.length===1?matches[0][0]:group;
}
export function priceInGroup(price:Pick<SourcePrice,'groups'>,group:string,catalog:Groups){
 return (price.groups??[]).includes(priceGroupID(group,catalog));
}
export function PriceGroupScope({value,onChange,group,catalog}:{value:string;onChange:(value:string)=>void;group:string;catalog:Groups}){
 const id=priceGroupID(group,catalog),label=catalog.group_names?.[id]??id;
 return <label className="price-group-scope">分组范围<select aria-label="价格分组范围" value={value} onChange={e=>onChange(e.target.value)}><option value="selected">仅所选分组（{label||'未选定'}）</option><option value="all">显示全部</option></select></label>;
}
