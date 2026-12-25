import {useEffect,useMemo,useRef,useState} from 'react';
import {get,ApiError} from './api';
import type {DiagnosticBody,DiagnosticPreview,DiagnosticPreviewResult,DiagnosticSegment} from './contracts';
import {Modal} from './ui';
import './diagnostic-body.css';

const limit=8*1024*1024,windowSize=64*1024;
const fromBase64=(value:string)=>Uint8Array.from(atob(value),c=>c.charCodeAt(0));
function decode(raw:Uint8Array,offset:number,total:number){
 let start=0;
 if(offset>0)while(start<Math.min(3,raw.length)&&(raw[start]&0xc0)===0x80)start++;
 try{return {text:new TextDecoder('utf-8',{fatal:true,ignoreBOM:true}).decode(raw.slice(start),{stream:offset+raw.length<total}),offset:offset+start,binary:false};}
 catch{return {text:Array.from(raw,b=>b.toString(16).padStart(2,'0')).join(' '),offset,binary:true};}
}
function segmentsOf(raw:Uint8Array):DiagnosticSegment[]{
 const encode=(bytes:Uint8Array)=>{let s='';for(let p=0;p<bytes.length;p+=8192)s+=String.fromCharCode(...bytes.slice(p,p+8192));return btoa(s);};
 return raw.length<=windowSize?[{offset:0,base64:encode(raw)}]:[{offset:0,base64:encode(raw.slice(0,16*1024))},{offset:raw.length-48*1024,base64:encode(raw.slice(-48*1024))}];
}
export function DiagnosticBodyViewer(p:{id:string;attempt:number;kind:string;title:string;body:DiagnosticBody;preview?:DiagnosticPreview|null;credential:string;onUnauthorized:()=>void;onClose:()=>void}){
 const [segments,setSegments]=useState<DiagnosticSegment[]>([]),[full,setFull]=useState<Uint8Array|null>(null),[busy,setBusy]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[query,setQuery]=useState(''),[position,setPosition]=useState('0'),[hit,setHit]=useState<{group:number;index:number}|null>(null);
 const controller=useRef<AbortController|null>(null);
 const path=`diagnostics/${encodeURIComponent(p.id)}`;
 async function rawBody(signal:AbortSignal){
  const response=await fetch(`/api/admin/${path}/body?attempt=${p.attempt}&kind=${encodeURIComponent(p.kind)}`,{headers:{Authorization:`Bearer ${p.credential}`},credentials:'omit',cache:'no-store',signal:AbortSignal.any([signal,AbortSignal.timeout(15000)])});
  if(response.status===401){p.onUnauthorized();throw new Error('登录已失效。');}
  if(!response.ok)throw new Error(response.status===410?'正文已超过当前设置的保留期。':response.status===404?'正文未保存、尚未落盘或已不可用。':'正文读取或校验失败，请稍后重试。');
  const reader=response.body?.getReader();if(!reader)throw new Error('响应正文不可用。');const chunks:Uint8Array[]=[];let size=0;
  try{for(;;){const next=await reader.read();if(next.done)break;size+=next.value.length;if(size>limit)throw new Error('读取内容超过8 MiB上限。');chunks.push(next.value);}}catch(e){await reader.cancel().catch(()=>{});throw e;}
  if(size!==p.body.original_bytes)throw new Error('正文长度与已保存记录不一致。');const result=new Uint8Array(size);let offset=0;for(const c of chunks){result.set(c,offset);offset+=c.length;}
  if(p.body.sha256&&crypto.subtle){const hash=await crypto.subtle.digest('SHA-256',result);const value=Array.from(new Uint8Array(hash),b=>b.toString(16).padStart(2,'0')).join('');if(value!==p.body.sha256)throw new Error('正文校验失败。');}
  return result;
 }
 function fail(e:unknown,signal:AbortSignal){if(signal.aborted)return;if(e instanceof ApiError&&e.status===401)p.onUnauthorized();setError(e instanceof Error?e.message:'读取失败。');}
 async function load(all=false){
  controller.current?.abort();const task=new AbortController();controller.current=task;setBusy(true);setError('');setNotice('');
  try{
   if(p.kind==='response'&&p.preview?.state==='stored'&&!all){const value=await get<DiagnosticPreviewResult>(`${path}/preview?attempt=${p.attempt}`,p.credential,task.signal);if(!task.signal.aborted)setSegments(value.segments);}
   else{const bytes=await rawBody(task.signal);if(!task.signal.aborted){setFull(bytes);setSegments(segmentsOf(bytes));setHit(null);}}
  }catch(e){fail(e,task.signal);}finally{if(!task.signal.aborted)setBusy(false);}
 }
 useEffect(()=>{void load();return()=>controller.current?.abort();},[p.id,p.attempt,p.kind,p.credential]);
 const total=p.preview?.total_bytes??p.body.original_bytes;
 const displayed=segments.map(s=>{const bytes=fromBase64(s.base64);return {...decode(bytes,s.offset,total),bytes:bytes.length,rawOffset:s.offset};});
 const fullDecoded=useMemo(()=>full?decode(full,0,full.length):null,[full]);
 const searchable=full&&fullDecoded?[fullDecoded]:displayed;
 function find(direction:number){
  setError('');if(!query){setNotice('请输入搜索文本。');return;}const groups=searchable;if(!groups.length)return;
  const n=groups.length,start=hit?.group??(direction>0?0:n-1);
  for(let step=0;step<=n;step++){
   const group=(start+direction*step+n*2)%n,g=groups[group];if(g.binary)continue;
   const from=step===0&&hit?hit.index+direction:direction>0?0:g.text.length;
   if(from<0)continue;const index=direction>0?g.text.indexOf(query,from):g.text.lastIndexOf(query,from);
   if(index>=0){const offset=g.offset+new TextEncoder().encode(g.text.slice(0,index)).length;setHit({group,index});setPosition(String(offset));setNotice(`命中原始字节位置 ${offset}（${full?'全文':'仅当前片段'}搜索）`);if(full)showAt(Math.max(0,offset-8192));return;}
  }
  setNotice(`${full?'全文':'当前片段'}未找到该文本。${full?'':'中间未保存内容不在搜索范围内。'}`);
 }
 function showAt(offset:number){if(!full)return;const value=Math.max(0,Math.min(offset,Math.max(0,full.length-1)));const raw=full.slice(value,value+windowSize);let binary='';for(let i=0;i<raw.length;i+=8192)binary+=String.fromCharCode(...raw.slice(i,i+8192));setSegments([{offset:value,base64:btoa(binary)}]);}
 async function copy(text:string,label:string){try{await navigator.clipboard.writeText(text);setNotice(`已复制${label}。`);}catch{setError('复制失败，请在正文区域手动选择复制。');}}
 async function download(){setError('');const task=new AbortController();controller.current?.abort();controller.current=task;setBusy(true);try{const bytes=full??await rawBody(task.signal);if(task.signal.aborted)return;const url=URL.createObjectURL(new Blob([bytes as BlobPart],{type:'application/octet-stream'}));const a=document.createElement('a');a.href=url;a.download=`${p.id}-${p.attempt}-${p.kind}.bin`;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);}catch(e){fail(e,task.signal);}finally{if(!task.signal.aborted)setBusy(false);}}
 return <Modal title={p.title} subtitle={`请求 ${p.id} · ${p.attempt?`转发尝试 ${p.attempt}`:'整次请求'}`} className="diagnostic-body-viewer" onClose={p.onClose}>
  <div className="dialog-body"><p>原始正文 {total.toLocaleString()} 字节 · {p.body.complete?'接收完整':'未确认完整接收／接收中断'} · {full?'已载入全文，按片段显示':'当前只显示已保存片段'}</p>
   {p.body.state!=='stored'&&<p className="hint">完整正文未保存：{{body_limit:'超过全文保存上限',capture_busy:'采集繁忙',storage_budget:'存储额度不足',queue_budget:'队列容量不足',compression_busy:'压缩繁忙',compression_failed:'压缩失败'}[p.body.state]||p.body.state}。仅片段可用，不能补回中间内容。</p>}
   <div className="diagnostic-body-toolbar">
    {p.body.state==='stored'&&<><button className="button" disabled={busy} onClick={()=>void load(true)}>加载全文并搜索</button><button className="button" disabled={busy} onClick={()=>void download()}>下载原文</button></>}
    <button className="button" disabled={busy} onClick={()=>void load(!!full)}>重新读取正文</button>
    {full&&fullDecoded&&!fullDecoded.binary&&<button className="button" onClick={()=>void copy(fullDecoded.text,'全文')}>复制全文</button>}
   </div>
   {error&&<p className="error" role="alert">{error}</p>}{notice&&<p role="status">{notice}</p>}{busy&&<p role="status">正在读取正文…</p>}
   <div className="diagnostic-body-toolbar"><label>搜索文本<input aria-label="正文搜索文本" maxLength={256} value={query} onChange={e=>{setQuery(e.target.value);setHit(null);}} onKeyDown={e=>{if(e.key==='Enter')find(1);}}/></label><button className="button" disabled={busy||!segments.length||!!fullDecoded?.binary} onClick={()=>find(-1)}>上一个命中</button><button className="button" disabled={busy||!segments.length||!!fullDecoded?.binary} onClick={()=>find(1)}>下一个命中</button><span className="hint">搜索范围：{full?'全文':'当前片段'}</span></div>
   {full&&<div className="diagnostic-body-toolbar"><label>原始字节位置<input aria-label="原始字节位置" inputMode="numeric" value={position} onChange={e=>setPosition(e.target.value)}/></label><button className="button" onClick={()=>{const value=Number(position);if(!Number.isSafeInteger(value)||value<0||value>full.length){setError('请输入正文范围内的非负整数字节位置。');return;}showAt(value);}}>查看指定位置</button><button className="button" onClick={()=>showAt(0)}>跳到开头</button><button className="button" onClick={()=>showAt(Math.max(0,full.length-windowSize))}>跳到末尾</button></div>}
   <p className="hint">以下片段按原始位置分别展示，省略部分不属于合法完整 JSON；下载原文不包含这些标记。UTF-8边界残缺字符仅在显示时略去，原始字节不变。</p>
   {displayed.map((s,i)=><section className="diagnostic-body-segment" key={`${s.rawOffset}:${i}`}>
    {i>0&&<p className="hint">中间省略 {Math.max(0,s.rawOffset-displayed[i-1].rawOffset-displayed[i-1].bytes).toLocaleString()} 字节</p>}
    <div className="diagnostic-body-toolbar"><strong>{displayed.length>1?(i?'结尾':'开头'):'正文片段'} · 原始位置 {s.rawOffset.toLocaleString()} · {s.bytes.toLocaleString()} 字节</strong>{!s.binary&&<button className="button" onClick={()=>void copy(s.text,displayed.length>1?(i?'结尾片段':'开头片段'):'当前片段')}>复制{displayed.length>1?(i?'结尾片段':'开头片段'):'当前片段'}</button>}</div>
    {s.binary&&<p className="hint">二进制或无效 UTF-8，以下以十六进制预览；原始字节请下载查看。</p>}<pre tabIndex={0} aria-label={`正文片段 ${i+1}`}>{s.text}</pre>
   </section>)}
  </div><div className="dialog-footer"><button className="button" onClick={p.onClose}>关闭正文</button></div>
 </Modal>;
}
