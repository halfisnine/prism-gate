import {useState} from 'react';
import type {Channel,DiscoveredModel,Draft,PricingResult} from './contracts';
import {Modal} from './ui';
import {TargetFilterControls,useTargetFilter} from './target-filter';
import {PriceGroupScope,priceInGroup,priceGroupID} from './price-group-scope';
export function PriceCatalogSelection({channel,draft,catalog,group,onClose,onSelect}:{channel:Channel;draft:Draft;catalog:PricingResult;group:string;onClose:()=>void;onSelect:(items:DiscoveredModel[])=>void}){
 const [scope,setScope]=useState('selected');
 const items=catalog.items.filter(p=>scope==='all'||priceInGroup(p,group,catalog)).map(p=>({name:p.model_name,protocols:p.protocols??[],reported_capabilities:(p.protocols??[]).length>0}));
 const filter=useTargetFilter(items,channel.id,draft),[selected,setSelected]=useState<Record<string,DiscoveredModel>>({}),[page,setPage]=useState(0);
 const picked=Object.values(selected),rows=filter.filtered;
 return <Modal drawer title="价格目录模型选择" subtitle={channel.name} onClose={onClose}><div className="dialog-body"><p className="hint">仅本渠道价格目录；价格记录不代表实际调用权限。</p>{!Object.hasOwn(catalog.groups,priceGroupID(group,catalog))&&<p className="error" role="alert">未找到所选价格分组，请在渠道价格来源中选择有效分组并重新获取；显示全部可查看诊断记录。</p>}<TargetFilterControls filter={filter} before={<PriceGroupScope value={scope} onChange={value=>{setScope(value);setSelected({});setPage(0);}} group={group} catalog={catalog}/>} onChange={kind=>{if(kind==="mapping")setSelected({});setPage(0);}}/>
 <div className="target-selection-actions"><button className="button" disabled={!rows.length||picked.length>=128||rows.every(m=>!!selected[m.name])} onClick={()=>setSelected(prev=>{const next={...prev};for(const m of rows){if(Object.keys(next).length>=128)break;next[m.name]=m;}return next;})}>全选</button><button className="button" disabled={!picked.length} onClick={()=>setSelected({})}>取消全选</button><span className="hint">当前筛选 {rows.length} 个 · 已选 {picked.length} 个 · 单次最多128个</span></div>
 <div className="table-scroll"><table className="discovery-model-table"><thead><tr><th>选择</th><th>下游模型名称</th>{filter.mapping!=="unmapped"&&<th>已映射对外模型</th>}</tr></thead><tbody>{rows.slice(page*50,page*50+50).map(m=><tr key={m.name}><td><input type="checkbox" aria-label={`选择目录模型 ${m.name}`} checked={!!selected[m.name]} disabled={!selected[m.name]&&picked.length>=128} onChange={e=>setSelected(prev=>{const next={...prev};if(e.target.checked)next[m.name]=m;else delete next[m.name];return next;})}/></td><td>{m.name}</td>{filter.mapping!=="unmapped"&&<td>{filter.mappedModels.get(m.name)?.map(model=>model.public_name).join(" / ")||"未映射"}</td>}</tr>)}</tbody></table></div>
 <div className="table-pagination"><span>{page+1} / {Math.max(1,Math.ceil(rows.length/50))}</span><button className="button" disabled={!page} onClick={()=>setPage(page-1)}>上一页</button><button className="button" disabled={(page+1)*50>=rows.length} onClick={()=>setPage(page+1)}>下一页</button></div>
 </div><div className="dialog-footer"><button className="button" onClick={onClose}>关闭</button><button className="primary" disabled={!picked.length||filter.pending||!!filter.error} onClick={()=>onSelect(picked)}>将所选加入批量列表</button></div></Modal>;
}
