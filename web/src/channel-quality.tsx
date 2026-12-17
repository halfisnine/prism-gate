import {createContext, useContext, useEffect, useMemo, useRef, useState} from 'react';
import type {ReactNode} from 'react';
import {ApiError, get, send} from './api';
import type {Channel, Draft, QualityDetail, QualityMetrics, QualityModel, QualitySnapshot, QualitySource, QualitySourceWrite} from './contracts';
import {Modal} from './ui';
import './channel-quality.css';

const ranges=[1,3,6,12,24,168];
const rangeName=(h:number)=>h===168?'7 天':`${h} 小时`;
function localTime(value:string|number){return new Date(typeof value==='number'?value*1000:value).toLocaleString('zh-CN',{timeZone:'Asia/Shanghai',hour12:false});}
function metric(v:number|null|undefined,suffix='',digits=2){return v==null?'—':`${v.toLocaleString('zh-CN',{maximumFractionDigits:digits})}${suffix}`;}
function duration(v:number|null|undefined){return v==null?'—':`${(v/1000).toLocaleString('zh-CN',{maximumFractionDigits:2})} 秒`;}
function qualityURL(channel:Channel){try{return new URL('/api/perf-metrics/summary',channel.base_url).href;}catch{return '';}}
function initialSource(channel:Channel):QualitySource{return channel.quality_source??{enabled:false,format:'newapi_perf',url:qualityURL(channel),hours:24,auth:'none'};}
function recent(model:QualityModel){return (model.recent_success_series?.length?model.recent_success_series.map(p=>({value:p.success_rate,ts:p.ts})):model.recent_success_rates?.map(value=>({value,ts:0}))??[]).slice(-3);}
function RecentQuality({model}:{model:QualityModel}){
 const points=recent(model);
 if(!points.length)return <span className="hint" title="供应商未提供最近统计">—</span>;
 return <span className="quality-dots" aria-label="最近统计点">{points.map((p,i)=><span key={i} className={`quality-dot ${p.value==null?'unknown':p.value>=90?'good':p.value>=70?'warning':'poor'}`} title={`${p.ts?localTime(p.ts):`最近第 ${i+1} 个统计点（供应商未提供时间）`}：${metric(p.value,'%')}`} />)}</span>;
}
function MetricsCells({m}:{m:QualityMetrics}){return <><td>{metric(m.success_rate,'%')}</td><td>{duration(m.avg_latency_ms)}</td><td>{duration(m.avg_ttft_ms)}</td><td>{metric(m.avg_tps)}</td></>;}
export function QualityDetails({channel,model,hours,credential,candidate,revision}:{channel:Channel;model:string;hours:number;credential:string;candidate?:QualitySourceWrite;revision?:number}){
 const [detail,setDetail]=useState<QualityDetail|null>(null),[error,setError]=useState(''),[reload,setReload]=useState(0),[history,setHistory]=useState(false),[group,setGroup]=useState(''),[count,setCount]=useState(50);
 useEffect(()=>{const ctrl=new AbortController();setDetail(null);setError('');setHistory(false);setGroup('');setCount(50);
 const result=candidate
  ? send<QualityDetail>(`channels/${channel.id}/quality-detail/test`,credential,'POST',{draft_revision:revision,model,hours,candidate},35000,ctrl.signal)
  : send<QualityDetail>(`channels/${channel.id}/quality-detail?model=${encodeURIComponent(model)}&hours=${hours}`,credential,'GET',undefined,35000,ctrl.signal);
 result.then(r=>{if(!ctrl.signal.aborted)setDetail(r);}).catch(e=>{if(!ctrl.signal.aborted)setError(String(e));});return()=>ctrl.abort();
 },[channel.id,channel.quality_source,channel.pricing_source,model,hours,credential,candidate,revision,reload]);
 const points=group?detail?.groups.find(g=>g.group===group)?.series:detail?.series;
 const rows=points?.slice().sort((a,b)=>b.ts-a.ts)??[];
 return <div className="quality-details" aria-label={`${model}质量明细`}>
 {error?<div className="quality-inline"><span className="error">{error}</span><button className="button" onClick={()=>setReload(v=>v+1)}>重试明细</button></div>:!detail?<p className="hint" role="status">正在获取供应商明细…</p>:<>
 <div className="quality-inline"><strong>供应商公布{candidate?" · 测试结果":""} · {rangeName(detail.hours)}</strong><span className="hint">获取于 {localTime(detail.fetched_at)}</span></div>
 <div className="table-scroll"><table className="quality-table"><thead><tr><th>分组</th><th>成功率</th><th>平均耗时</th><th title="首个Token耗时">首 Token 耗时</th><th>Token/s</th></tr></thead><tbody>
 {detail.summary&&<tr><td>整体</td><MetricsCells m={detail.summary}/></tr>}
 {detail.groups.map(g=><tr key={g.group}><td>{g.group}</td><MetricsCells m={g}/></tr>)}
 {!detail.summary&&!detail.groups.length&&<tr><td colSpan={5}>供应商未提供分组或汇总指标。</td></tr>}
 </tbody></table></div>
 <div className="quality-inline"><button className="text-link" aria-expanded={history} onClick={()=>setHistory(v=>!v)}>{history?'收起历史统计':'查看历史统计'}</button>{history&&<label>分组<select aria-label="历史统计分组" value={group} onChange={e=>{setGroup(e.target.value);setCount(50);}}>{detail.series?.length&&<option value="">整体</option>}{!detail.series?.length&&<option value="">选择分组</option>}{detail.groups.map(g=><option key={g.group} value={g.group}>{g.group}</option>)}</select></label>}</div>
 {history&&(rows.length?<><div className="table-scroll quality-history"><table className="quality-table"><thead><tr><th>时间（北京时间）</th><th>成功率</th><th>平均耗时</th><th>首 Token 耗时</th><th>Token/s</th></tr></thead><tbody>{rows.slice(0,count).map((p,i)=><tr key={i}><td>{localTime(p.ts)}</td><MetricsCells m={p}/></tr>)}</tbody></table></div>{count<rows.length&&<button className="text-link" onClick={()=>setCount(v=>v+50)}>再显示 50 条（共 {rows.length} 条）</button>}</>:<p className="hint">{group?'该分组未提供历史统计。':'请选择有历史统计的分组。'}</p>)}
 </>}
 </div>;
}

type PanelProps={channel:Channel;draft:Draft;credential:string;active:boolean;onSaved:(d:Draft)=>void;onStateChange:(s:{dirty:boolean;busy:boolean})=>void;onClose:()=>void;onError:(e:unknown)=>void};
export function ChannelQualityPanel({channel,draft,credential,active,onSaved,onStateChange,onClose,onError}:PanelProps){
 const [source,setSource]=useState(()=>initialSource(channel));
 const [baseline,setBaseline]=useState(()=>JSON.stringify(initialSource(channel)));
 const [headerText,setHeaderText]=useState(''),[clear,setClear]=useState(false);
 const [testedSource,setTestedSource]=useState<{candidate:QualitySourceWrite;signature:string}|null>(null);
 const formSignature=JSON.stringify([source,headerText,clear]);
 const [hours,setHours]=useState(source.hours),[snapshot,setSnapshot]=useState<QualitySnapshot|null>(null),[tested,setTested]=useState(false);
 const [busy,setBusy]=useState(false),[loading,setLoading]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[filter,setFilter]=useState(''),[page,setPage]=useState(0),[expanded,setExpanded]=useState('');
 const [current,setCurrent]=useState(draft);
 const saved=current.config.channels.find(c=>c.id===channel.id)?.quality_source;
 const seq=useRef(0);
 const dirty=JSON.stringify(source)!==baseline||!!headerText||clear;
 useEffect(()=>{onStateChange({dirty,busy});},[dirty,busy,onStateChange]);
 useEffect(()=>{const next=draft.config.channels.find(c=>c.id===channel.id)?.quality_source;if(draft.revision>current.revision&&JSON.stringify(next)===JSON.stringify(saved))setCurrent(draft);},[draft,current.revision,saved,channel.id]);
 useEffect(()=>()=>{seq.current++;},[]);
 useEffect(()=>{
  if(!active)return;const n=++seq.current;const ctrl=new AbortController();setSnapshot(null);setTested(false);setTestedSource(null);setExpanded('');setError('');
  if(!saved?.enabled){setLoading(false);return()=>ctrl.abort();}
  setLoading(true);get<QualitySnapshot>(`channels/${channel.id}/quality-snapshots?hours=${hours}`,credential,ctrl.signal).then(r=>{if(seq.current===n)setSnapshot(r);}).catch(e=>{if(!ctrl.signal.aborted&&seq.current===n&&!(e instanceof ApiError&&e.status===404))setError(String(e));}).finally(()=>{if(seq.current===n)setLoading(false);});
  return()=>ctrl.abort();
 },[active,channel.id,saved,current.config.channels.find(c=>c.id===channel.id)?.pricing_source,hours,credential]);
 useEffect(()=>{setPage(0);},[filter,hours]);
 function request():QualitySourceWrite{
  const updates:Record<string,string|null>={};const seen=new Set<string>();
  if(source.auth==='custom')for(const line of headerText.split('\n').filter(v=>v.trim())){const pos=line.indexOf(':');if(pos<=0)throw Error('请按「请求头名称: 值」填写，每行一个。');const name=line.slice(0,pos).trim(),value=line.slice(pos+1).trim();if(seen.has(name.toLowerCase()))throw Error('请求头名称重复。');seen.add(name.toLowerCase());if(!value)throw Error('新增或覆盖请求头时请填写值。');updates[name]=value;}
  return {draft_revision:current.revision,source,headers:updates,clear_headers:clear};
 }
 async function save(){setBusy(true);setError('');setNotice('');try{
  const d=await send<Draft>(`channels/${channel.id}/quality-source`,credential,'PUT',request());const s=d.config.channels.find(c=>c.id===channel.id)!.quality_source!;
  setCurrent(d);setSource(s);setBaseline(JSON.stringify(s));setHeaderText('');setClear(false);setTested(false);setTestedSource(null);setSnapshot(null);setExpanded('');setNotice('渠道质量设置已保存并生效。');onSaved(d);
 }catch(e){setError(String(e));onError(e);}finally{setBusy(false);}}
 async function fetchQuality(test:boolean){const n=++seq.current;setBusy(true);setError('');setNotice('');setExpanded('');try{
  const candidate=test?request():undefined;
  const signature=formSignature;
  const out=await send<QualitySnapshot>(`channels/${channel.id}/${test?'quality-source/test':'quality-snapshots'}`,credential,'POST',{draft_revision:current.revision,hours,...(test?{candidate}:{})},35000);
  if(n!==seq.current)return;setSnapshot(out);setTested(test);setTestedSource(candidate?{candidate,signature}:null);setNotice(test?'测试结果，仅供预览，未保存配置或质量数据。':out.error?'':'质量数据已更新。');
 }catch(e){if(n===seq.current){setError(String(e));onError(e);}}finally{setBusy(false);}}
 const models=snapshot?.result?.models??[];
 const filtered=useMemo(()=>models.filter(m=>m.model_name.toLowerCase().includes(filter.toLowerCase())),[models,filter]);
 const pages=Math.max(1,Math.ceil(filtered.length/30));const currentPage=Math.min(page,pages-1);
 return <div className="quality-panel">
 <div className="quality-toolbar"><label><input type="checkbox" aria-label="启用渠道质量" checked={source.enabled} disabled={busy} onChange={e=>setSource({...source,enabled:e.target.checked})}/>启用渠道质量</label><label>统计范围<select aria-label="质量统计范围" value={hours} disabled={busy} onChange={e=>{setNotice('');setHours(Number(e.target.value));}}>{ranges.map(h=><option key={h} value={h}>{rangeName(h)}</option>)}</select></label><button className="button" disabled={busy||loading||dirty||!saved?.enabled} title={dirty?'请先保存来源设置，或使用测试获取':undefined} onClick={()=>fetchQuality(false)}>{busy?'正在处理…':'刷新质量'}</button><button className="button" disabled={busy||!source.enabled} onClick={()=>fetchQuality(true)}>测试获取</button></div>
 <details className="quality-settings"><summary>来源与认证{dirty?' · 未保存':''}</summary><div className="quality-settings-fields"><label>来源类型<select aria-label="质量来源类型" value={source.format} disabled><option value="newapi_perf">NewAPI 性能统计</option></select></label><label>默认范围<select aria-label="质量默认范围" disabled={busy} value={source.hours} onChange={e=>setSource({...source,hours:Number(e.target.value)})}>{ranges.map(h=><option key={h} value={h}>{rangeName(h)}</option>)}</select></label><label>认证方式<select aria-label="质量认证方式" value={source.auth} disabled={busy} onChange={e=>setSource({...source,auth:e.target.value})}><option value="none">无需认证</option><option value="pricing">复用价格来源认证（同源）</option><option value="custom">独立请求头</option></select></label></div><label className="quality-url">统计接口<input aria-label="质量统计接口" value={source.url} disabled={busy} onChange={e=>setSource({...source,url:e.target.value})}/></label>
 {source.auth==='custom'&&<div className="quality-auth"><p className="hint">{source.header_names?.length?`已保存：${source.header_names.join('、')}。留空保留原值；输入同名请求头可覆盖。`:'请求头加密保存，不会在这里回显。'}</p><label>请求头<textarea aria-label="质量独立请求头" value={headerText} disabled={busy} onChange={e=>setHeaderText(e.target.value)} placeholder={'Cookie: …\nNew-Api-User: …'} rows={2} autoComplete="off" spellCheck={false}/></label><label><input aria-label="清除质量原有请求头" type="checkbox" disabled={busy} checked={clear} onChange={e=>setClear(e.target.checked)}/>清除原有请求头后使用本次输入</label></div>}
 {source.auth==='pricing'&&<p className="hint">仅复用价格来源中已保存的认证；质量接口与价格接口必须同源。</p>}
 </details>
 {error&&<p className="error" role="alert">{error}</p>}{notice&&<p className="hint" role="status">{notice}</p>}
 {tested&&testedSource&&testedSource.signature!==formSignature&&<p className="quality-warning" role="status">来源设置已变更，请重新测试获取后查看明细。</p>}
 {snapshot?.error&&<p className="quality-warning" role="alert">本次获取失败。{snapshot.error}{snapshot.result?'以下保留上次成功数据。':'尚无成功数据。'} 最近尝试：{localTime(snapshot.last_attempt_at)}</p>}
 <div className="quality-meta"><strong>供应商公布{tested?' · 测试结果':''}</strong><span className="hint">{snapshot?.result?`${rangeName(snapshot.result.hours)} · 获取于 ${localTime(snapshot.result.fetched_at)}`:loading?'正在读取已保存数据…':saved?.enabled?'该范围尚未获取质量数据':'保存并启用后可获取质量数据'}</span><label className="quality-filter">模型<input aria-label="筛选质量模型" placeholder="搜索完整或部分名称" value={filter} onChange={e=>setFilter(e.target.value)}/></label></div>
 <div className="table-scroll"><table className="quality-table" aria-label="供应商模型质量"><thead><tr><th>目标模型</th><th>成功率</th><th title="供应商统计的平均耗时，可能包含失败请求">平均耗时</th><th>Token/s</th><th>最近表现</th><th>详情</th></tr></thead><tbody>{filtered.slice(currentPage*30,currentPage*30+30).map(m=><QualityTableRow key={m.model_name} model={m} expanded={expanded===m.model_name} onToggle={()=>setExpanded(expanded===m.model_name?'':m.model_name)} detailAllowed={!busy&&!loading&&(tested?!!testedSource&&testedSource.signature===formSignature:!dirty)} candidate={tested?testedSource?.candidate:undefined} revision={current.revision} detailHint={tested?"来源设置已变更，请重新测试获取后查看明细":"请先保存来源设置并刷新质量，再获取明细"} channel={current.config.channels.find(c=>c.id===channel.id)!} hours={snapshot!.result!.hours} credential={credential}/>)}{!filtered.length&&<tr><td colSpan={6}>{models.length?'没有匹配的模型。':snapshot?.result?'供应商未返回此范围的模型指标。':'暂无质量数据。'}</td></tr>}</tbody></table></div>
 {filtered.length>30&&<div className="quality-pagination"><span>共 {filtered.length} 个模型 · {currentPage+1} / {pages} 页</span><button className="button" disabled={currentPage===0} onClick={()=>setPage(currentPage-1)}>上一页</button><button className="button" disabled={currentPage>=pages-1} onClick={()=>setPage(currentPage+1)}>下一页</button></div>}
 <div className="quality-footer"><span className="hint">仅供查看，不影响报价、调度或 Key 状态</span><button className="button" disabled={busy} onClick={onClose}>关闭</button><button className="button primary" disabled={busy||!dirty} onClick={save}>保存质量设置并生效</button></div>
 </div>;
}
function QualityTableRow({model,expanded,onToggle,detailAllowed,channel,hours,credential,candidate,revision,detailHint}:{model:QualityModel;expanded:boolean;onToggle:()=>void;detailAllowed:boolean;channel:Channel;hours:number;credential:string;candidate?:QualitySourceWrite;revision:number;detailHint:string}){return <><tr><td className="quality-model" title={model.model_name}>{model.model_name}</td><td>{metric(model.success_rate,'%')}</td><td>{duration(model.avg_latency_ms)}</td><td>{metric(model.avg_tps)}</td><td><RecentQuality model={model}/></td><td><button className="text-link" disabled={!detailAllowed} title={!detailAllowed?detailHint:undefined} aria-expanded={expanded} aria-label={`查看质量 ${model.model_name}`} onClick={onToggle}>{expanded?'收起':'查看'}</button></td></tr>{expanded&&detailAllowed&&<tr className="quality-expanded"><td colSpan={6}><QualityDetails channel={channel} model={model.model_name} hours={hours} credential={credential} candidate={candidate} revision={revision}/></td></tr>}</>;}

const TargetQualityContext=createContext<{snapshot:QualitySnapshot|null;error:string;loading:boolean}>({snapshot:null,error:'',loading:false});
export function TargetQualityProvider({channel,credential,children}:{channel?:Channel;credential:string;children:ReactNode}){
 const [snapshot,setSnapshot]=useState<QualitySnapshot|null>(null),[error,setError]=useState(''),[loading,setLoading]=useState(false);
 useEffect(()=>{const ctrl=new AbortController();setSnapshot(null);setError('');setLoading(false);if(!channel?.quality_source?.enabled||channel.adapter!=='newapi')return;setLoading(true);
 get<QualitySnapshot>(`channels/${channel.id}/quality-snapshots`,credential,ctrl.signal).then(setSnapshot).catch(e=>{if(!ctrl.signal.aborted&&!(e instanceof ApiError&&e.status===404))setError(String(e));}).finally(()=>{if(!ctrl.signal.aborted)setLoading(false);});return()=>ctrl.abort();
 },[channel?.id,channel?.quality_source,channel?.pricing_source,credential]);
 return <TargetQualityContext.Provider value={{snapshot,error,loading}}>{children}</TargetQualityContext.Provider>;
}
export function TargetQuality({channel,model,credential}:{channel:Channel;model:string;credential:string}){
 const {snapshot,error,loading}=useContext(TargetQualityContext),[open,setOpen]=useState(false);
 const m=snapshot?.result?.models.find(v=>v.model_name===model);
 useEffect(()=>setOpen(false),[channel.id,model,channel.quality_source]);
 return <span className="target-quality"><span title={error||`供应商公布${snapshot?.result?` · ${rangeName(snapshot.result.hours)} · ${localTime(snapshot.result.fetched_at)}`:''}${snapshot?.error?' · 最近获取失败，显示上次成功数据':''}`}>{error?'读取失败':loading?'读取中…':m?`${metric(m.success_rate,'%')} · ${duration(m.avg_latency_ms)}${snapshot?.error?' · 旧数据':''}`:'暂无数据'}</span>{m&&<button className="text-link" onClick={()=>setOpen(v=>!v)} aria-expanded={open} aria-label={`查看目标质量 ${model}`}>{open?'收起':'查看质量'}</button>}{open&&<Modal title={`供应商质量 · ${model}`} className="target-quality-modal" onClose={()=>setOpen(false)}><div className="dialog-body"><QualityDetails channel={channel} model={model} hours={snapshot!.result!.hours} credential={credential}/></div><div className="dialog-footer"><button className="button" onClick={()=>setOpen(false)}>关闭质量详情</button></div></Modal>}</span>;
}
