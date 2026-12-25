import {DiagnosticBodyViewer} from "./diagnostic-body";
import {useEffect,useRef,useState} from "react";
import {ApiError,get} from "./api";
import type {Diagnostic,DiagnosticBody} from "./contracts";
import {logDate} from "./log-presentation";

const names:Record<string,string>={request_arrived:"收到请求",request_body_read_start:"开始读取正文",request_body_read_done:"正文读取完成",parse_start:"开始解析参数",parse_done:"参数解析完成",attempt_start:"开始转发尝试",connect_start:"开始连接上游",connect_done:"连接上游结束",connection_ready:"上游连接就绪",tls_start:"开始安全连接",tls_done:"安全连接完成",request_sent:"上游请求发送结束",first_response_byte:"收到首个响应字节",response_headers:"收到上游响应头",first_business_event:"收到首个业务事件",first_effective_content:"收到首次有效内容",first_write:"首次向调用方写出",caller_write_failed:"向调用方写入失败",inbound_context_done:"入站连接取消或到期",attempt_context_done:"本次转发取消或到期",first_response_timeout:"等待首个业务事件超时",stream_idle_timeout:"等待后续数据超时",provider_read_end:"上游读取结束",provider_body_closed:"关闭上游响应",protocol_terminal:"收到协议结束事件",attempt_error:"本次转发异常",request_ended:"请求处理结束",finished:"诊断记录结束"};
const reasons:Record<string,string>={success:"正常完成",missing_terminal:"上游未发送结束标记",caller_write_failed:"向调用方写入失败",inbound_context_done:"入站连接取消或到期",scanner_error:"流读取异常",http_error:"HTTP错误",timeout:"请求超时",canceled:"连接已取消",upstream_error:"上游错误",network_error:"网络错误",insufficient_quota:"额度不足"};
const states:Record<string,string>={capture_busy:"采集繁忙，未保存全文",stored:"已保存",not_required:"无需保存",not_available:"正文不可用",body_limit:"超过正文保存上限",compression_busy:"压缩繁忙，未保存",compression_failed:"压缩失败",queue_budget:"队列容量不足",storage_budget:"存储配额不足",pending:"等待保存"};
function bodyLabel(body:DiagnosticBody){return `${states[body.state]||body.state} · ${(body.original_bytes/1024).toFixed(1)} KiB${body.state==="stored"?` → ${(body.compressed_bytes/1024).toFixed(1)} KiB${body.complete?"":"（内容不完整）"}`:""}`;}
export function RequestDiagnostics(p:{id:string;credential:string;onUnauthorized:()=>void}){
 const [records,setRecords]=useState<Diagnostic[]|null>(null),[error,setError]=useState(""),[busy,setBusy]=useState(false);
 const generation=useRef(0);
 const [viewer,setViewer]=useState<{record:Diagnostic;kind:"inbound"|"outbound"|"response"}|null>(null);
 useEffect(()=>{generation.current++;setViewer(null);setRecords(null);setError("");setBusy(false);return()=>{generation.current++;};},[p.id,p.credential]);
 async function load(){const token=++generation.current;setBusy(true);setError("");try{const result=await get<{records:Diagnostic[]}>(`diagnostics/${p.id}`,p.credential);if(token===generation.current)setRecords(result.records);}catch(e){if(token===generation.current){if(e instanceof ApiError&&e.status===401)p.onUnauthorized();setError(e instanceof ApiError&&e.status===404?"没有找到持久诊断记录：可能发生于功能启用前，或存在采集缺口。":e instanceof ApiError&&e.status===410?"诊断记录已超过当前设置的保留期。":e instanceof Error?e.message:"读取诊断失败。");}}finally{if(token===generation.current)setBusy(false);}}
 return <><details className="log-section persistent-diagnostics" onToggle={e=>{if(e.currentTarget.open&&records===null&&!busy&&!error)void load();}}>
  <summary>持久诊断 <span className="hint">分段耗时、连接中断与正文保存情况</span></summary>
  <div className="diagnostic-actions"><button className="button" disabled={busy} onClick={()=>void load()}>{busy?"读取中…":"重新读取诊断"}</button><span className="hint" title="保留期跟随系统设置，受独立存储配额限制；写入成功仅表示交给连接，不代表客户已读取。">保留期跟随系统设置；写入成功不代表客户已读取。</span></div>
  {error&&<p role="alert" className="hint">{error}</p>}
  {records?.map(d=><details className="persistent-diagnostic-record" key={`${d.request_id}:${d.attempt}`} open>
   <summary title={d.end_reason}>{d.attempt?`转发尝试 ${d.attempt}`:"整次请求"} · {reasons[d.end_reason]||d.end_reason||"未知"}</summary>
   <div className="persistent-diagnostic-facts">
    {d.attempt>0?<span>上游接收 {d.received_bytes.toLocaleString()} 字节</span>:<span>请求大小 {d.inbound.original_bytes>0?`${d.inbound.original_bytes.toLocaleString()} 字节`:d.declared_request_bytes>=0?`${d.declared_request_bytes.toLocaleString()} 字节（声明）`:"未声明"}</span>}<span>向调用方写出 {d.written_bytes.toLocaleString()} 字节</span>{d.attempt>0&&<><span>有效内容 {d.effective_events} 段</span><span>心跳 {d.heartbeats} 段</span><span>结束标记 {d.terminal_seen?"已收到":"未收到"}</span><span>用量 {d.usage_seen?"已收到":"未确认"}</span></>}
   </div>
   {d.caller_request_id&&<p className="persistent-diagnostic-line">Silvermoon 请求：<code title={d.caller_request_id}>{d.caller_request_id}</code></p>}
   {d.provider_request_id&&<p className="persistent-diagnostic-line">供应商响应：<code title={d.provider_request_id}>{d.provider_request_id}</code></p>}
   {([['inbound','网关收到的请求'],['outbound','发给供应商的请求'],['response','供应商返回的响应']] as const).map(([kind,label])=>{const body=d[kind];if(!body||body.state==='not_required')return null;const available=body.state==='stored'||kind==='response'&&d.response_preview?.state==='stored';return <div className="persistent-diagnostic-body-row" key={kind}><span>{label}：{bodyLabel(body)}</span>{available&&<button className="button" onClick={()=>setViewer({record:d,kind})}>{body.state==='stored'?'查看正文':'查看片段'} · {label}</button>}</div>;})}
   {d.response&&<p className="hint">响应所属尝试：{d.response_attempt||d.attempt} · HTTP正文读取{d.response_read_complete?'已结束':'未确认结束'}；协议结束标记单独记录。</p>}
   {d.write_error&&<p className="persistent-diagnostic-line" title={d.write_error}>写入错误：{d.write_error}</p>}
   <div className="table-scroll"><table className="data-table"><thead><tr><th>阶段</th><th>相对开始</th><th>时间</th><th>观察结果</th></tr></thead><tbody>{d.events?.map((event,index)=><tr key={index}><td title={event.name}>{names[event.name]||event.name}</td><td>{(event.elapsed_us/1000).toFixed(2)} ms</td><td>{logDate(event.at)}</td><td className="persistent-diagnostic-detail" title={event.detail||""}>{event.detail||"—"}</td></tr>)}</tbody></table></div>
   {d.dropped_events>0&&<p className="hint">中间 {d.dropped_events} 个事件已省略，保留开头和结尾。</p>}
  </details>)}
 </details>{viewer&&<DiagnosticBodyViewer key={`${p.id}:${viewer.record.attempt}:${viewer.kind}`} id={viewer.record.request_id} attempt={viewer.record.attempt} kind={viewer.kind} title={{inbound:'网关收到的请求',outbound:'发给供应商的请求',response:'供应商返回的响应'}[viewer.kind]} body={viewer.record[viewer.kind]!} preview={viewer.kind==='response'?viewer.record.response_preview:undefined} credential={p.credential} onUnauthorized={p.onUnauthorized} onClose={()=>setViewer(null)}/>}</>;
}
