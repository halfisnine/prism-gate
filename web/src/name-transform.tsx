export type NameTransform = {mode:'replace'|'prefix';find:string;replacement:string;prefix:string};
export const emptyNameTransform:NameTransform={mode:'replace',find:'',replacement:'',prefix:''};
export function transformName(name:string,rule:NameTransform):string{
 if(rule.mode==='prefix')return rule.prefix+name;
 return rule.find?name.split(rule.find).join(rule.replacement):name;
}
export function nameTransformError(rule:NameTransform){
 if(rule.mode==='replace'&&!rule.find)return '请填写查找文本。';
 if(rule.mode==='prefix'&&!rule.prefix)return '请填写添加的前缀。';
 return '';
}
export function namePreview(name:string,rule:NameTransform,enabled=true):string|undefined{
 const next=transformName(name,rule);
 return enabled&&!nameTransformError(rule)&&next!==name?next:undefined;
}
export function NameTransformInput({name,originalName,rule,previewEnabled=true,label,disabled,onChange}:{name:string;originalName:string;rule:NameTransform;previewEnabled?:boolean;label:string;disabled?:boolean;onChange:(name:string)=>void}){
 const next=namePreview(name,rule,previewEnabled),preview=next!==undefined;
 return <input aria-label={label} aria-description={preview?`尚未应用的改名预览，当前名称：${name}`:undefined} title={preview?`当前名称：${name}\n预览：${next||'（名称为空）'}\n点击应用才修改本次名称`:name} className={preview?'name-input-preview':name!==originalName?'name-input-edited':''} data-name-preview={preview?'true':undefined} data-applied-name={name} disabled={disabled} value={next??name} onChange={e=>onChange(e.target.value)}/>;
}
export function NameTransformControls({value,onChange,onApply,disabled=false}:{value:NameTransform;onChange:(r:NameTransform)=>void;onApply:()=>void;disabled?:boolean}){
 return <div className="batch-replacement-toolbar name-transform-controls">
 <label>改名方式<select aria-label="批量改名方式" value={value.mode} disabled={disabled} onChange={e=>onChange({...value,mode:e.target.value as NameTransform['mode']})}><option value="replace">文本替换</option><option value="prefix">添加前缀</option></select></label>
 {value.mode==='replace'?<><label>查找文本<input aria-label="批量查找文本" value={value.find} disabled={disabled} onChange={e=>onChange({...value,find:e.target.value})}/></label><label>替换为<input aria-label="批量替换文本" value={value.replacement} disabled={disabled} onChange={e=>onChange({...value,replacement:e.target.value})}/></label></>:<label>前缀<input aria-label="批量添加前缀" value={value.prefix} disabled={disabled} onChange={e=>onChange({...value,prefix:e.target.value})}/></label>}
 <button className="button" disabled={disabled} onClick={onApply}>{value.mode==='prefix'?'应用添加前缀':'应用文本替换'}</button>
 </div>;
}
