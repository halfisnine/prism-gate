import {useEffect,useState} from 'react';
import type {BatchRenameRequest,Draft,ModelRow} from './contracts';
import {ApiError,send} from './api';
import {Modal} from './ui';
import {NameTransformControls,NameTransformInput,namePreview,emptyNameTransform,nameTransformError,transformName} from './name-transform';

export function ModelBatchRenameModal({models,draft,credential,onClose,onSaved,onDirtyChange,onUnauthorized}:{models:ModelRow[];draft:Draft;credential:string;onClose:()=>void;onSaved:(d:Draft)=>Promise<void>;onDirtyChange:(dirty:boolean)=>void;onUnauthorized:()=>void}){
 const [initial]=useState(()=>models.map(m=>({id:m.id,name:m.public_name}))),[revision]=useState(draft.revision);
 const [names,setNames]=useState(()=>Object.fromEntries(models.map(m=>[m.id,m.public_name]))),[rule,setRule]=useState(emptyNameTransform),[error,setError]=useState(''),[notice,setNotice]=useState(''),[busy,setBusy]=useState(false);
 const [ruleVersion,setRuleVersion]=useState(0),[appliedVersions,setAppliedVersions]=useState<Record<string,number>>({});
 const pending=(id:string)=>namePreview(names[id],rule,appliedVersions[id]!==ruleVersion);
 const changed=initial.filter(m=>names[m.id]!==m.name),dirty=changed.length>0;
 useEffect(()=>{onDirtyChange(dirty);return()=>onDirtyChange(false);},[dirty,onDirtyChange]);
 useEffect(()=>{if(!dirty)return;const guard=(e:BeforeUnloadEvent)=>{e.preventDefault();e.returnValue='';};window.addEventListener('beforeunload',guard);return()=>window.removeEventListener('beforeunload',guard);},[dirty]);
 function close(){if(!busy&&(!dirty||confirm('放弃本次未保存的批量改名？')))onClose();}
 function apply(){const message=nameTransformError(rule);setError(message);if(message)return;let count=0;const next={...names},pendingIDs=new Set(initial.filter(m=>pending(m.id)!==undefined).map(m=>m.id));for(const m of initial){if(pendingIDs.size&&!pendingIDs.has(m.id))continue;next[m.id]=transformName(names[m.id],rule);if(next[m.id]!==names[m.id])count++;}setNames(next);setAppliedVersions(Object.fromEntries(initial.map(m=>[m.id,ruleVersion])));setNotice(`本次应用修改 ${count} 个名称，继续应用会基于当前结果。`);}
 async function save(){
  setError('');setNotice('');if(initial.some(m=>pending(m.id)!==undefined)){setError('改名预览尚未应用，请先点击应用，或清空改名规则后保存。');return;}const all=draft.config.models.map(m=>names[m.id]??m.public_name),seen=new Set<string>();
  for(const name of all){if(!name.trim()||name.trim()!==name||/[\r\n\x00]/.test(name)||new TextEncoder().encode(name).length>256){setError('名称不能为空，不能含换行或首尾空格，且不能超过256字节。');return;}if(seen.has(name)){setError(`对外模型名称重复：${name}。请修改后保存。`);return;}seen.add(name);}
  const request:BatchRenameRequest={draft_revision:revision,items:initial.map(m=>({model_id:m.id,public_name:names[m.id]}))};
  setBusy(true);try{const next=await send<Draft>('models/batch-rename',credential,'POST',request);await onSaved(next);onClose();}catch(e){if(e instanceof ApiError&&e.status===401)onUnauthorized();setError(e instanceof ApiError&&e.status===409?'配置已被其他操作修改，本次名称已保留。请复制需要的名称，关闭并刷新后重新操作。':e instanceof Error?e.message:'保存失败，名称已保留，请重试。');}finally{setBusy(false);}
 }
 return <Modal title="批量改名" subtitle={`仅修改选中的 ${initial.length} 个对外模型名称`} onClose={close} className="reference-dialog model-batch-rename-dialog"><div className="dialog-body reference-pricing">
 <NameTransformControls value={rule} onChange={v=>{setRule(v);setRuleVersion(n=>n+1);}} onApply={apply} disabled={busy}/>
 <p className="hint">橙色名称为尚未应用的预览；点击应用才修改本次名称，绿色表示已修改待保存。可连续应用。</p>
 {error&&<p role="alert" className="error">{error}</p>}{notice&&<p role="status" className="hint">{notice}</p>}
 <div className="table-scroll"><table><thead><tr><th>原对外名称</th><th>对外模型名称</th></tr></thead><tbody>{initial.map(m=><tr key={m.id}><td title={m.name}>{m.name}</td><td><span className="name-transform-result"><NameTransformInput label={`改名结果 ${m.name}`} name={names[m.id]} originalName={m.name} rule={rule} previewEnabled={appliedVersions[m.id]!==ruleVersion} disabled={busy} onChange={name=>{setNames({...names,[m.id]:name});setAppliedVersions({...appliedVersions,[m.id]:ruleVersion});setNotice('');}}/></span></td></tr>)}</tbody></table></div>
 </div><div className="dialog-footer"><span className="hint">待修改 {changed.length} 个</span><button className="button" disabled={busy} onClick={close}>取消</button><button className="primary" disabled={busy||!dirty} onClick={()=>void save()}>{busy?'正在保存…':'保存并生效'}</button></div></Modal>;
}
