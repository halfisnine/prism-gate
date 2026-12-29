import {QuoteAdjustmentControls} from "./quote-adjustment";
import { PriceVisibilityContext } from "./optional-price-fields";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, get, send } from "./api";
import type { Draft, FormalQuote, Model, PriceInput, ReferencePricing, ReferenceResult } from "./contracts";
import { formalFromInput } from "./tiered-pricing";
import { modelBindings } from "./model-bindings";
import { QuoteValues } from "./reference-pricing";
import { billingLabels, sourceBilling, SourcePriceValue, useSourcePrices } from "./source-prices";
import { MultipliedSourcePrice, calculationFormula } from "./source-multipliers";
export const repricingHint = "目标映射已变化，请重新核对价格参与项和权重，并重新计算。当前正式报价保持不变。";
function initialRule(model: Model | undefined, billing: PriceInput["billing_type"]): ReferencePricing {
    return { adjustment:model?.reference_pricing?.adjustment, billing_type: model?.reference_pricing?.billing_type ?? billing,
        multiplier: model?.reference_pricing?.multiplier ?? "1",
        targets: model ? modelBindings(model).flatMap(b => b.routes.map(t => model.reference_pricing?.targets.find(v => v.association_id === b.association_id && v.target_id === t.target_route_id) ?? { association_id: b.association_id, target_id: t.target_route_id, enabled: false, weight: "1" })) : [] };
}
export function ModelPricingWorkbench({ model, draft, credential, mappingDirty, enabled, price, onAdopt, onSaved, onDirty, onBusy, onError, onIssue, onClose, children, validate, initialWeighted = false }: {
    validate: () => string | undefined;
    model?: Model;
    draft: Draft;
    credential: string;
    mappingDirty: boolean;
    enabled: boolean;
    price: PriceInput;
    onAdopt: (quote: FormalQuote) => void;
    onSaved: (d: Draft) => Promise<void>;
    onDirty: (dirty: boolean) => void;
    onBusy: (busy: boolean) => void;
    onError: (e: unknown) => void;
    onIssue: (hasError: boolean) => void;
    onClose: () => void;
    children: ReactNode;
    initialWeighted?: boolean;
}) {
    const [weighted, setWeighted] = useState(initialWeighted), [ruleEdited,setRuleEdited]=useState(false), [rule, setRule] = useState(() => initialRule(model, draft.config.prices.find(p => p.model_id === model?.id)?.billing_type ?? "request"));
    const [result, setResult] = useState<ReferenceResult | null>(null), [error, setError] = useState(""), [notice, setNotice] = useState(""), [conflict, setConflict] = useState(""), [busy, setBusy] = useState(false);
    const [basis, setBasis] = useState<{
        rule: ReferencePricing;
        snapshots: Record<string, string>;
        mapping: string;
    } | null>(() => {
        const evidence = draft.config.prices.find(p => p.model_id === model?.id)?.reference_evidence;
        return evidence && model ? { rule: evidence.rule ?? initialRule(model, price.billing_type), snapshots: evidence.snapshots, mapping: evidence.mapping_fingerprint ?? (model.repricing_required ? "" : model.pricing_mapping_fingerprint ?? "") } : null;
    });
    const signature = JSON.stringify({ rule, enabled, price, basis });
    const [savedSignature, setSavedSignature] = useState(signature);
    const seq = useRef(0), mapping = useRef(model?.pricing_mapping_fingerprint);
    const callbacks = useRef({ onDirty, onBusy, onIssue });
    callbacks.current = { onDirty, onBusy, onIssue };
    useEffect(() => { callbacks.current.onDirty(signature !== savedSignature); }, [signature, savedSignature]);
    useEffect(() => { callbacks.current.onBusy(busy); }, [busy]);
    useEffect(() => { callbacks.current.onIssue(!!error); }, [error]);
    useEffect(() => () => { seq.current++; }, []);
    useEffect(() => {
        if (mapping.current === model?.pricing_mapping_fingerprint)
            return;
        mapping.current = model?.pricing_mapping_fingerprint;
        seq.current++;
        setResult(null);
        const nextRule = { ...rule, targets: initialRule(model, rule.billing_type).targets.map(t => rule.targets.find(v => v.association_id === t.association_id && v.target_id === t.target_id) ?? t) };
        setRule(nextRule);
        if (signature === savedSignature)
            setSavedSignature(JSON.stringify({ rule: nextRule, enabled, price, basis }));
    }, [model]);
    useEffect(() => { if (mappingDirty) {
        seq.current++;
        setResult(null);
    } }, [mappingDirty]);
    const displayChannels=draft.config.channels.filter(c=>model&&modelBindings(model).some(b=>b.channel_id===c.id));
    const sourceCatalog=useSourcePrices(displayChannels,draft,credential), displaySnapshots=sourceCatalog.snapshots;
    function update(next: ReferencePricing) { setRuleEdited(true); seq.current++; setRule(next); setResult(null); setNotice("参考设置已修改，待重新计算。已填写的正式报价保持不变。"); }
    function report(e: unknown) {
        setError(e instanceof ApiError && e.status === 409 ? "配置或来源已变化，输入已保留。请核对最新配置后重新打开；不会自动覆盖。" : e instanceof Error ? e.message : "保存失败");
        onError(e);
        if (e instanceof ApiError && e.status === 409) {
            const task = seq.current;
            void get<Draft>("draft", credential).then(latest => {
                if (task !== seq.current)
                    return;
                const remote = latest.config.models.find(m => m.id === model?.id), old = draft.config.prices.find(p => p.model_id === model?.id), next = latest.config.prices.find(p => p.model_id === model?.id);
                setConflict(!remote ? "最新配置已删除此模型，请保留所需输入后关闭核对。" : `最新配置 ${latest.revision}（编辑依据 ${draft.revision}）：目标映射${remote.pricing_mapping_fingerprint === model?.pricing_mapping_fingerprint ? "未变化" : "已变化"}；参考规则${JSON.stringify(remote.reference_pricing) === JSON.stringify(model?.reference_pricing) ? "未变化" : "已变化"}；正式报价${JSON.stringify(old) === JSON.stringify(next) ? "未变化" : "已变化"}。${latest.revision === draft.revision ? "版本未变，请检查来源快照并重新计算。" : "当前输入与原保存版本均保留，请核对后重新打开。"}`);
            }).catch(() => setConflict("暂时无法读取最新配置；输入已保留，请稍后核对。"));
        }
    }
    async function calculate(refresh: boolean) {
        if (!model || mappingDirty) {
            setError("请先保存目标映射；定价输入已保留。");
            return;
        }
        setBusy(true);
        setError("");
        const task = ++seq.current;
        try {
            const next=rule.targets.length===1?{...rule,targets:rule.targets.map(t=>({...t,enabled:true,weight:Number(t.weight)>0?t.weight:"1"}))}:rule;
            const out = await send<ReferenceResult>(`models/${model.id}/reference/preview`, credential, "POST", { draft_revision: draft.revision, reference: next, refresh }, 35000);
            if (task === seq.current) {
                setRule(next);
                setResult(out);
                setNotice("计算完成，正式报价保持不变；采用后才会填入报价。");
            }
        }
        catch (e) {
            if (task === seq.current)
                report(e);
        }
        finally {
            setBusy(false);
        }
    }
    async function generate(){
        if(!model||mappingDirty){setError("请先保存目标映射；定价输入已保留。");return;}
        setBusy(true);setError("");setNotice("");
        const task=++seq.current;
        try{
            const catalog=await sourceCatalog.ensure();
            if(task!==seq.current||!catalog)return;
            let next=structuredClone(rule);
            if(next.targets.length===1){
                const t=next.targets[0],b=modelBindings(model).find(b=>b.association_id===t.association_id),target=b?.routes.find(v=>v.target_route_id===t.target_id);
                const kind=sourceBilling(catalog.snapshots[b?.channel_id??""]?.items.find(p=>p.model_name===target?.downstream_name));
                if(kind!=="token"&&kind!=="request")throw new Error("来源未提供可用的计费方式和价格，可刷新来源或手动填写报价。");
                next={...next,billing_type:model.reference_pricing||ruleEdited?next.billing_type:kind,targets:[{...t,enabled:true,weight:Number(t.weight)>0?t.weight:"1"}]};
            }
            if(!next.targets.some(t=>t.enabled&&Number(t.weight)>0)){setWeighted(true);setError("未选择报价来源，请选择来源或手工填写报价。");return;}
            const out=await send<ReferenceResult>(`models/${model.id}/reference/preview`,credential,"POST",{draft_revision:draft.revision,reference:next,refresh:false},35000);
            if(task!==seq.current)return;
            if(!out.suggested||out.error||out.warning){setResult(out);setWeighted(true);throw new Error(out.error||out.warning||"请核对参与目标、计费类型及来源价格。");}
            if(JSON.stringify(price)!==JSON.stringify(JSON.parse(savedSignature).price)&&!window.confirm("生成报价将覆盖当前已编辑的报价，是否继续？")){setNotice("已保留原有报价输入。");return;}
            setRule(next);setResult(out);onAdopt({...out.suggested,free_confirmed:false});
            setBasis({rule:structuredClone(next),snapshots:{...out.snapshots},mapping:out.mapping_fingerprint??""});
            setNotice("报价已填入下方，可继续修改，保存定价后生效。");
        }catch(e){if(task===seq.current)report(e);}finally{setBusy(false);}
    }
    function adopt() {
        if (!result?.suggested || result.warning || !enabled)
            return;
        if (!window.confirm("将建议价填入正式报价并覆盖当前输入？保存定价后才会生效。"))
            return;
        onAdopt(result.suggested);
        setBasis({ rule: structuredClone(rule), snapshots: { ...result.snapshots }, mapping: result.mapping_fingerprint ?? "" });
    }
    async function save() {
        if (!model || mappingDirty) {
            setError("请先保存目标映射；定价输入已保留。");
            return;
        }
        setError("");
        const invalid = validate();
        if (invalid) {
            setError(invalid);
            return;
        }
        const legacy = price.currency !== "CNY";
        if (enabled && legacy) {
            setError("旧USD报价需明确转换为人民币并核对金额，才能保存定价。");
            return;
        }
        const calculated = !!result?.suggested && !result.error && !result.warning && result.mapping_fingerprint === model.pricing_mapping_fingerprint;
        let manual = false;
        if (model.repricing_required && !calculated && enabled) {
            if (!window.confirm("确认已核对当前全部目标及人工正式报价？本次保存将清除待重新定价提醒。"))
                return;
            manual = true;
        }
        let quoteBasis = basis;
        if (enabled && quoteBasis && quoteBasis.mapping !== model.pricing_mapping_fingerprint) {
            if (!(manual || calculated) || !window.confirm("映射已变化，原建议依据已失效。确认以当前输入作为人工正式报价保存？")) {
                setError("原建议依据已失效，请重新计算采用，或明确核对人工报价。");
                return;
            }
            quoteBasis = null;
        }
        const formal = formalFromInput(price);
        setBusy(true);
        try {
            const d = await send<Draft>(`models/${model.id}/reference`, credential, "PUT", {
                draft_revision: draft.revision, reference: rule, pricing_enabled: enabled, ...(enabled ? { price: formal } : {}),
                ...(enabled && quoteBasis ? { snapshots: quoteBasis.snapshots, quote_reference: quoteBasis.rule, quote_mapping: quoteBasis.mapping } : {}),
                ...(calculated ? { review_mode: "calculated", reviewed_mapping: result!.mapping_fingerprint, review_snapshots: result!.snapshots } : manual ? { review_mode: "manual", reviewed_mapping: model.pricing_mapping_fingerprint } : {})
            });
            setSavedSignature(JSON.stringify({ rule, enabled, price, basis: enabled ? quoteBasis : null }));
            setBasis(enabled ? quoteBasis : null);
            setNotice("定价已保存并生效，基本信息与路由保持原配置。");
            await onSaved(d);
        }
        catch (e) {
            report(e);
        }
        finally {
            setBusy(false);
        }
    }
    const total = rule.targets.reduce((sum, t) => {
        const item = result?.items.find(i => i.association_id === t.association_id && i.target_id === t.target_id);
        return sum + (item?.status === "included" && t.enabled ? Number(t.weight) : 0);
    }, 0);
    const formula = result ? calculationFormula(result, rule.multiplier,rule.adjustment) : "";
    const multiplierValues=[...new Set(rule.targets.map(t=>t.multiplier??rule.multiplier))];
    const multiple=rule.targets.length>1,selected=rule.targets.filter(t=>t.enabled&&Number(t.weight)>0).length;
    return <div className="model-pricing-workbench reference-pricing">
    {(!model || mappingDirty) && <p className="hint" role="status">请先保存目标映射，再计算或保存定价。当前定价输入会保留。</p>}
    {model?.repricing_required && <p className="repricing-notice" role="status">{repricingHint}</p>}
    <div className="segmented" role="group" aria-label="定价编辑方式">
      <button className={!weighted ? "active" : ""} aria-pressed={!weighted} onClick={() => setWeighted(false)}>手动填价</button>
      <button className={weighted ? "active" : ""} aria-pressed={weighted} onClick={() => setWeighted(true)}>权重定价</button>
    </div>
    <div className="reference-toolbar pricing-main-actions">
      <button className="primary" disabled={busy||sourceCatalog.loading||!model||mappingDirty} onClick={()=>void generate()}>按来源生成报价</button>
      <button title="重新获取渠道价格，保留当前已填写的报价。" className="button" disabled={busy||sourceCatalog.loading||!displayChannels.some(c=>c.pricing_source)} onClick={async()=>{const value=await sourceCatalog.refresh();if(!value)return;setResult(null);setNotice(value.failed?"部分来源刷新失败，原有价格和报价输入已保留。":"来源价格已刷新，报价输入保持不变。");}}>刷新渠道价格</button>
      {multiple && <button className="button" disabled={busy} onClick={()=>setWeighted(true)}>选择报价来源（{selected}/{rule.targets.length}）</button>}
    </div>
    {multiple ? <p className="hint pricing-source-explanation">此处只决定计算报价时采用哪些渠道价格，不影响目标映射和请求调用。</p> : rule.targets.length===1 && <p className="hint pricing-single-source">报价来源：{(()=>{const t=rule.targets[0],b=model&&modelBindings(model).find(b=>b.association_id===t.association_id);return `${draft.config.channels.find(c=>c.id===b?.channel_id)?.name??"—"} → ${b?.routes.find(v=>v.target_route_id===t.target_id)?.downstream_name??"—"}`;})()} · 生成报价时自动使用该目标的渠道价格。</p>}
    <div>
      {weighted&&multiple&&<strong>用哪些目标的价格计算报价</strong>}
      <div hidden={!weighted} className="pricing-rule-toolbar">
        <label><span>参考计费类型</span><select aria-label="参考计费类型" disabled={busy} value={rule.billing_type} onChange={e => update({ ...rule, billing_type: e.target.value as "request" | "token" })}><option value="request">按次</option><option value="token">按量</option></select></label>
        <QuoteAdjustmentControls prefix="统一" value={rule.targets[0]?.adjustment??rule.adjustment} multiplier={multiplierValues.length>1?"":multiplierValues[0]??rule.multiplier} multiplierLabel="倍率" multiplierPlaceholder={multiplierValues.length>1?"多个值":undefined} mixed={new Set(rule.targets.map(t=>JSON.stringify(t.adjustment??rule.adjustment??{mode:"multiply"}))).size>1} billing={rule.billing_type} disabled={busy} onChange={adjustment=>update({...rule,targets:rule.targets.map(t=>({...t,adjustment}))})} onMultiplier={value=>update({...rule,targets:rule.targets.map(t=>({...t,multiplier:value}))})}/>

      </div>
      <p hidden={!weighted||!multiple} className="hint">来源原价先按倍率或加减金额调整，再按价格权重加权；统一设置只填入各来源，不重复相乘。价格权重与请求调度权重独立。</p>
      {weighted&&multiple&&!selected&&<p className="pricing-source-warning" role="status">未选择报价来源，请选择来源或手工填写报价。</p>}
      <div className="table-scroll model-pricing-ledger" tabIndex={0} aria-label="全部目标价格明细">
        <table><thead><tr>{["渠道", "目标模型", "来源计费类型", "目标来源价（人民币）", "定价参数", "调整后价格", "用于计算报价", "价格权重", "计算占比", "状态"].map((t,i) => <th hidden={i>=6&&(!weighted||!multiple)} key={t}>{t}</th>)}</tr></thead>
        <tbody>{rule.targets.map((t, index) => {
            const b = model && modelBindings(model).find(b => b.association_id === t.association_id), target = b?.routes.find(r => r.target_route_id === t.target_id), ch = draft.config.channels.find(c => c.id === b?.channel_id), item = result?.items.find(i => i.association_id === t.association_id && i.target_id === t.target_id), source=displaySnapshots[b?.channel_id??""]?.items.find(p=>p.model_name===target?.downstream_name)??item?.price;
            return <tr key={`${t.association_id}/${t.target_id}`}><td title={ch?.name}>{ch?.name ?? "—"}</td><td title={target?.downstream_name}>{target?.downstream_name ?? "—"}</td>
            <td>{billingLabels[sourceBilling(source)]}</td><td><SourcePriceValue price={source} channel={ch} snapshot={displaySnapshots[b?.channel_id??""]} error={sourceCatalog.errors[b?.channel_id??""]}/></td>
            <td><QuoteAdjustmentControls prefix={`来源 ${target?.downstream_name}`} value={t.adjustment??rule.adjustment} multiplier={t.multiplier??rule.multiplier} multiplierLabel={`来源倍率 ${target?.downstream_name}`} billing={rule.billing_type} disabled={busy} onChange={adjustment=>update({...rule,targets:rule.targets.map((v,i)=>i===index?{...v,adjustment}:v)})} onMultiplier={multiplier=>update({...rule,targets:rule.targets.map((v,i)=>i===index?{...v,multiplier}:v)})}/></td><td><MultipliedSourcePrice price={source} multiplier={t.multiplier??rule.multiplier} adjustment={t.adjustment??rule.adjustment}/></td>

            <td hidden={!weighted||!multiple}><input type="checkbox" aria-label={`用于计算报价 ${target?.downstream_name}`} disabled={busy} checked={t.enabled} onChange={e => update({ ...rule, targets: rule.targets.map((v, i) => i === index ? { ...v, enabled: e.target.checked } : v) })}/></td>
            <td hidden={!weighted||!multiple}><input aria-label={`价格权重 ${target?.downstream_name}`} disabled={busy} inputMode="decimal" value={t.weight} onChange={e => update({ ...rule, targets: rule.targets.map((v, i) => i === index ? { ...v, weight: e.target.value } : v) })}/></td>
            <td hidden={!weighted||!multiple}>{result && total && item?.status === "included" ? `${(Number(t.weight) / total * 100).toFixed(2)}%` : "—"}</td>
            <td hidden={!weighted||!multiple} title={item?.status}>{!target?.enabled || !b?.enabled ? "路由已关闭 · " : ""}{item?.status === "included" ? "参与计算" : item?.status === "different_billing" ? "计费类型不同" : item?.status === "excluded" ? "未参与" : item?.status ?? (t.enabled ? "待计算" : "未参与")}</td></tr>;
        })}</tbody></table>
      </div>
      {!result&&<p className="hint">{Object.entries(displaySnapshots).map(([id,s])=>`${draft.config.channels.find(c=>c.id===id)?.name}：${s.fetched_at}`).join("；")}</p>}
      {result && <p className="hint">{[...new Set(result.items.filter(i => i.fetched_at).map(i => `${i.channel_name}：${i.fetched_at}`))].join("；")}</p>}
      <div hidden={!weighted} className="reference-toolbar">{multiple&&<><button className="button" disabled={busy} onClick={() => update({ ...rule, targets: rule.targets.map(t => ({ ...t, enabled: true })) })}>全部用于计算</button><button className="button" disabled={busy} onClick={() => update({ ...rule, targets: rule.targets.map(t => ({ ...t, enabled: false })) })}>清空选择</button></>}<button className="button" disabled={busy} onClick={() => void calculate(false)}>使用已有快照重新计算</button></div>
      {weighted && result && <div className="reference-summary" tabIndex={0} aria-label="参考计算结果"><div>加权参考价：<QuoteValues quote={result.reference}/></div><div>建议报价：<QuoteValues quote={result.suggested}/></div>{formula && <p className="pricing-calculation-formula" title="各来源原价先乘自己的倍率，再按价格权重计算加权均值；最终结果按最多9位小数四舍五入。">公式：{formula}</p>}{result.error && <p className="error">{result.error}</p>}{result.warning && <p>{result.warning}</p>}<button className="button" disabled={busy || !result.suggested || !!result.warning || !enabled} onClick={adopt}>采用到正式报价</button></div>}
    </div>
    <PriceVisibilityContext.Provider value={[
      ...(draft.config.prices.filter(p => p.model_id === model?.id).map(formalFromInput)),
      ...(model ? modelBindings(model).flatMap(b => b.routes.flatMap(t => {
        const source = displaySnapshots[b.channel_id]?.items.find(p => p.model_name === t.downstream_name);
        return source ? [source] : [];
      })) : []),
    ]}>
      <fieldset disabled={busy} className="model-editor-save-lock">
        {children}
      </fieldset>
    </PriceVisibilityContext.Provider>
    {basis && <p className="hint">正式输入保留已采用建议的来源校验；切换视图或微调金额不会移除该依据。</p>}
    {conflict && <p className="repricing-notice" role="status">{conflict}</p>}{error && <div className="error" role="alert">{error}</div>}{notice && <p role="status">{notice}</p>}
    <div className="dialog-footer"><button className="button" disabled={busy} onClick={onClose}>取消</button><button className="primary" disabled={busy} onClick={() => void save()}>保存定价并生效</button></div>
  </div>;
}
