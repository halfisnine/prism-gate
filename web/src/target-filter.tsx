import {useEffect,useMemo,useState,type ReactNode} from 'react';
import type {DiscoveredModel,Draft} from './contracts';
import {channelTargetModels} from './model-bindings';
export function useTargetFilter(items:DiscoveredModel[],channelID:string,draft:Draft){
 const [query,setQuery]=useState(''),[mode,setMode]=useState('plain'),[mapping,setMapping]=useState('unmapped');
 const namesKey=JSON.stringify(items.map(m=>m.name));
 const requestKey=JSON.stringify([namesKey,query,mode]);
 const [answer,setAnswer]=useState<{key:string;names:string[];error:string}|null>(null);
 const regexActive=mode==='regex'&&!!query;
 useEffect(()=>{
  if(!regexActive)return;
  if(query.length>256){setAnswer({key:requestKey,names:[],error:'正则表达式最多256个字符。'});return;}
  const worker=new Worker(new URL('./model-search-worker.ts',import.meta.url),{type:'module'});
  const timer=setTimeout(()=>{worker.terminate();setAnswer({key:requestKey,names:[],error:'正则搜索耗时过长，请简化表达式后重试。'});},1000);
  worker.onmessage=e=>{clearTimeout(timer);worker.terminate();setAnswer({key:requestKey,names:e.data.names??[],error:e.data.error??''});};
  worker.onerror=()=>{clearTimeout(timer);worker.terminate();setAnswer({key:requestKey,names:[],error:'正则搜索未完成，请重新输入。'});};
  worker.postMessage({names:JSON.parse(namesKey),query});
  return()=>{clearTimeout(timer);worker.terminate();};
 },[regexActive,query,requestKey,namesKey]);
 const mappedModels=useMemo(()=>channelTargetModels(draft.config.models,channelID),[draft.config.models,channelID]);
 const pending=regexActive&&answer?.key!==requestKey,error=regexActive&&answer?.key===requestKey?answer.error:'';
 const matches=new Set(regexActive&&answer?.key===requestKey?answer.names:[]);
 const filtered=items.filter(m=>(mapping==='all'||(mapping==='mapped'?mappedModels.has(m.name):!mappedModels.has(m.name)))&&(regexActive?!pending&&!error&&matches.has(m.name):m.name.toLowerCase().includes(query.toLowerCase())));
 return {query,setQuery,mode,setMode,mapping,setMapping,filtered,mappedModels,pending,error};
}
export function TargetFilterControls({filter,onChange,searchLabel="搜索下游模型",before}:{filter:ReturnType<typeof useTargetFilter>;onChange:(kind:"mapping"|"search")=>void;searchLabel?:string;before?:ReactNode}){
 return <><div className={before?"target-filter-controls price-group-filter-controls":"target-filter-controls"}>
 {before}
 <label>映射筛选<select aria-label="当前渠道映射筛选" value={filter.mapping} onChange={e=>{filter.setMapping(e.target.value);onChange("mapping");}}><option value="unmapped">排除已映射</option><option value="mapped">仅看已映射</option><option value="all">显示所有</option></select></label>
 <select aria-label="下游模型搜索模式" value={filter.mode} onChange={e=>{filter.setMode(e.target.value);onChange("search");}}><option value="plain">普通搜索</option><option value="regex">正则搜索</option></select>
 <input aria-label={searchLabel} placeholder={filter.mode==='regex'?'输入正则表达式':'搜索下游模型'} value={filter.query} onChange={e=>{filter.setQuery(e.target.value);onChange("search");}}/>
 </div>{filter.pending&&<p className="hint" role="status">正在筛选模型…</p>}{filter.error&&<p className="error" role="alert">{filter.error}</p>}</>;
}
