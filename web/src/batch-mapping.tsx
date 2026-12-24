import {QuoteAdjustmentControls} from "./quote-adjustment";
import {PriceCatalogSelection} from "./price-catalog-selection";
import {NameTransformControls,NameTransformInput,namePreview,emptyNameTransform,nameTransformError,transformName} from "./name-transform";
import { useEffect, useMemo, useRef, useState } from "react";
import type {
  BatchQuoteBasis,
  QuoteAdjustment,
  MappingGroup,
  Channel,
  Draft,
  DiscoveredModel,
  FormalQuote,
  MappingBatchRequest,
  MappingBatchResult,
  Model,
  Protocol,
  PricingResult,
  ReferenceTargetEdit,
} from "./contracts";
import { ApiError, get, send } from "./api";
import { DiscoveryModal } from "./tools";
import { ProtocolSelect } from "./protocol-select";
import { Modal } from "./ui";
import {
  emptyFormal,
  formalFromPrice,
  priceCurrencyLabel,
  QuoteValues,
} from "./reference-pricing";
import { BatchPriceFields, BillingSelect, quoteError, sameQuote } from "./batch-price-fields";
import { channelTargetModels, modelBindings } from "./model-bindings";
import { sourceBilling, SourcePriceValue, useSourcePrices } from "./source-prices";
import { MultipliedSourcePrice, calculationFormula } from "./source-multipliers";
type Props = {
  credential: string;
  draft: Draft;
  onSaved: (d: Draft) => void | Promise<void>;
  onClose: () => void;
  onError: (e: unknown) => void;
  channel?: Channel;
  models?: Model[];
};
type Row = {
  key: string;
  name: string;
  publicName: string;
  manual: boolean;
  selected: boolean;
  action: "create" | "append" | "modify" | "weighted" | "skip";
  protocols: Protocol[];
  addReference: boolean;
  referenceWeight: string;
  referenceEdited?: boolean;
  nameRuleVersion?:number;

  modelID?: string;
  importedModelID?: string;
  reported?: Protocol[];
};
type GroupEdit = {adjustment?:QuoteAdjustment;price:FormalQuote;applyPrice:boolean;quoteBasis?:BatchQuoteBasis;billingType:"request"|"token";multiplier:string;ruleEdited?:boolean;billingEdited?:boolean;referenceTargets?:ReferenceTargetEdit[]};
const actionNames={create:"新建模型",append:"追加映射",modify:"修改定价",weighted:"权重定价",skip:"跳过（本批不处理）"};
const protocolNames: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat",
  openai_responses: "Responses",
  anthropic_messages: "Claude Messages",
  gemini: "Gemini",
};
function errorText(e: unknown) {
  return e instanceof ApiError && e.status === 409
    ? "配置或来源快照已变化，输入已保留。请刷新配置核对后再保存。"
    : e instanceof Error
      ? e.message
      : "操作失败";
}
export function BatchMappingModal({
  channel,
  models,
  credential,
  draft,
  onSaved,
  onClose,
  onError,
}: Props) {
  const [current, setCurrent] = useState(draft),
    [rows, setRows] = useState<Row[]>(
      () =>
        models?.map((m) => {
          const old = draft.config.prices.find((p) => p.model_id === m.id);
          return {
            key: m.id,
            name: "",
            publicName: m.public_name,
            manual: false,
            selected: true,
            action: "append",
            protocols: m.protocols,
            addReference: false,
            referenceWeight:"1",
            modelID: m.id,
          };
        }) ?? [],
    ),
    [groupEdits,setGroupEdits]=useState<Record<string,GroupEdit>>({}),
    [nameRule,setNameRule]=useState(emptyNameTransform),
    [nameRuleVersion,setNameRuleVersion]=useState(0),
    [onlyOriginalNames,setOnlyOriginalNames]=useState(false),
    [nameReview,setNameReview]=useState(false),
    [manual, setManual] = useState(""),
    [query, setQuery] = useState(""),
    [onlySelected, setOnlySelected] = useState(false),
    [billing, setBilling] = useState<"request" | "token">("request"),
    [billingExplicit, setBillingExplicit] = useState(false),
    [multiplier, setMultiplier] = useState("1"),
    [adjustment,setAdjustment]=useState<QuoteAdjustment|undefined>(undefined),
    [protocols, setProtocols] = useState<Protocol[]>(channel?.protocols ?? []),
    [discovering, setDiscovering] = useState(false),
    [catalogItems,setCatalogItems]=useState<PricingResult|null>(null),
    [result, setResult] = useState<MappingBatchResult | null>(null),
    [calculations, setCalculations] = useState<Record<string, MappingBatchResult["groups"][number]>>({}),
    [snapshotTimes, setSnapshotTimes] = useState<string[]>([]),
    [basisConflict, setBasisConflict] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [dirty, setDirty] = useState(false),
    [batchOpen, setBatchOpen] = useState(false),
    [batchValue, setBatchValue] = useState<FormalQuote>(emptyFormal()),
    [batchMode, setBatchMode] = useState("price");
  const availableProtocols =
    current.config.channels.find((c) => c.id === channel?.id)?.protocols ??
    channel?.protocols ??
    [];
  const mappedModels = useMemo(() => channelTargetModels(current.config.models, channel?.id ?? ""), [current.config.models, channel?.id]);
  const groupLeaderByKey=new Map<string,Row>();
  for(const r of rows){const key=channel?r.publicName:r.modelID!,old=groupLeaderByKey.get(key);if(!old||!active(old)&&active(r))groupLeaderByKey.set(key,r);}
  const activeGroupLeaders=[...groupLeaderByKey.values()].filter(active);
  const priceChannels=current.config.channels.filter(c=>c.id===channel?.id||rows.some(r=>modelFor(r)&&modelBindings(modelFor(r)!).some(b=>b.channel_id===c.id)));
  const sourceCatalog=useSourcePrices(priceChannels,current,credential);
  const seq = useRef(0);
  useEffect(
    () => () => {
      seq.current++;
    },
    [],
  );
  function close() {
    if (
      !busy &&
      (!dirty || window.confirm("放弃尚未保存的批量映射或正式报价？"))
    )
      onClose();
  }
  function invalidate() {
    seq.current++;
    setResult(null);
    setCalculations({});
    setDirty(true);
    setNotice("");
  }
  function applyNameRule(){
    const problem=nameTransformError(nameRule);if(problem){setError(problem);return;}
    const selected=rows.some(r=>r.selected),affected=rows.filter(r=>!selected||r.selected);
    const pending=affected.filter(r=>pendingName(r)!==undefined);
    const changed=(pending.length?pending:affected).filter(r=>transformName(r.publicName,nameRule)!==r.publicName);
    if(!changed.length){setNotice('没有匹配的名称，本次未改名。');return;}
    if(changed.some(r=>groupEdits[groupKey(r)]?.applyPrice||groupEdits[transformName(r.publicName,nameRule)]?.applyPrice)&&!window.confirm('改名将清除涉及模型组本次未保存的报价，请重新生成报价。是否继续？'))return;
    invalidate();setError('');
    const keys=new Set(changed.map(r=>r.key));
    setRows(prev=>prev.map(r=>keys.has(r.key)?{...r,publicName:transformName(r.publicName,nameRule),nameRuleVersion,manual:true,referenceEdited:false}:r));
    setGroupEdits(prev=>{const next={...prev};for(const r of changed){delete next[r.publicName];delete next[transformName(r.publicName,nameRule)];}return next;});
    setNotice(`已应用改名，共修改 ${changed.length} 行；可继续应用其他规则。`);
  }
  function addModels(items: DiscoveredModel[]) {
    if (!channel) return;
    invalidate();
    setError("");
    setRows((prev) => {
      const out = [...prev];
      for (const m of items) {
        const existing = mappedModels.get(m.name) ?? [];
        for (const model of existing.length ? existing : [undefined]) {
          const name = model?.public_name ?? m.name;
          // Preserve local edits on a repeated import, while allowing one target
          // to populate each of its existing public models independently.
          if (out.some(r => r.name === m.name && (model ? r.importedModelID === model.id || r.publicName === name : !r.importedModelID))) continue;
          const allowed =
            m.reported_capabilities && m.protocols.length
              ? protocols.filter((p) => m.protocols.includes(p))
              : protocols;
          out.push({
            key: JSON.stringify([m.name, model?.id ?? null]),
            name: m.name,
            publicName: name,
            manual: false,
            selected: true,
            action: model ? "modify" : "create",
            protocols: model?.protocols ?? allowed,
            importedModelID: model?.id,
            reported: m.reported_capabilities ? m.protocols : undefined,
            addReference: savedReference(name,m.name)?.enabled??false,
            referenceWeight: savedReference(name,m.name)?.weight??"1",
          });
        }
      }
      return out;
    });
    setNotice(items.some(m=>mappedModels.has(m.name)) ? "已映射目标已带入对应对外模型、当前正式价及定价参数；同一目标的多个对外模型分别列出，重复添加保留本次编辑。" : "已加入本次列表，重复添加保留本次编辑。");
  }
  function changeRow(key: string, patch: Partial<Row>, structural = true) {
    if(patch.publicName!==undefined)patch={...patch,nameRuleVersion};
    if (structural) invalidate();
    else setDirty(true);
    if(patch.addReference!==undefined||patch.referenceWeight!==undefined){
      const row=rows.find(r=>r.key===key);
      patch={...patch,referenceEdited:patch.publicName===undefined||!!row?.referenceEdited};
      if(row&&groupFor(row).referenceTargets)setGroups([[row,{...groupFor(row),referenceTargets:groupFor(row).referenceTargets!.filter(t=>t.channel_id!==channel?.id||t.downstream_name!==row.name)}]]);
    }
    setRows((prev) =>
      prev.map((r) => (r.key === key ? { ...r, ...patch } : r)),
    );
  }
  function removeRow(row: Row) {
    if (busy) return;
    const remaining = rows.filter(r => r.key !== row.key), key = groupKey(row);
    const sibling = remaining.find(r => groupKey(r) === key), group = groupFor(row);
    const resetQuote = !!(sibling && channel && group.quoteBasis?.targets.some(t =>
      t.candidate && t.channel_id === channel.id && t.downstream_name === row.name));
    if (resetQuote && !window.confirm("移除该目标后，同组已生成报价的依据将失效。清除本组未保存的来源报价并移除？其他手工报价和已保存配置保持不变。")) return;
    invalidate(); setError(""); setSnapshotTimes([]);
    setRows(remaining);
    setGroupEdits(previous => {
      const next = {...previous};
      if (!sibling) delete next[key];
      else if (next[key]) next[key] = {
        ...next[key],
        ...(resetQuote ? {price: originalQuote(sibling), applyPrice: false, quoteBasis: undefined} : {}),
        referenceTargets: next[key].referenceTargets?.filter(t => !channel || t.channel_id !== channel.id || t.downstream_name !== row.name),
      };
      return next;
    });
    setNotice(`已从本次列表移除“${row.name || row.publicName}”。${resetQuote ? "同组来源报价已清除，请重新生成。" : ""}`);
  }
  function oldPrice(r: Row, d = current) {
    const id = channel ? d.config.models.find(m => m.public_name === r.publicName)?.id : r.modelID;
    return d.config.prices.find(p => p.model_id === id);
  }
  function originalQuote(r: Row) {
    const p = oldPrice(r);
    return p?.currency === "CNY" ? formalFromPrice(p) : emptyFormal(p?.billing_type ?? billing);
  }
  function modelFor(r:Row){return current.config.models.find(m=>channel?m.public_name===r.publicName:m.id===r.modelID);}
  function savedReference(name:string,target:string){const m=current.config.models.find(m=>m.public_name===name),b=m&&modelBindings(m).find(b=>b.channel_id===channel?.id),t=b?.routes.find(t=>t.downstream_name===target);return m?.reference_pricing?.targets.find(rt=>rt.association_id===b?.association_id&&rt.target_id===t?.target_route_id);}
  function groupKey(r:Row){return channel?r.publicName:r.modelID!;}
  function groupFor(r:Row, edits=groupEdits, snapshots=sourceCatalog.snapshots):GroupEdit{
    const m=modelFor(r),g=edits[groupKey(r)]??{price:originalQuote(r),applyPrice:false,adjustment:m?.reference_pricing?.adjustment??(m?undefined:adjustment),billingType:m?.reference_pricing?.billing_type??billing,multiplier:m?.reference_pricing?.multiplier??(m?"1":multiplier)};
    // Participation and weight edits do not constitute a billing-type choice.
    // Infer only a unanimous, known source type; saved and explicit rules win.
    if(m?.reference_pricing||g.billingEdited||billingExplicit)return g;
    const kinds=referenceKinds(r,edits,snapshots),kind=kinds[0];
    return kinds.length&&(kind==="token"||kind==="request")&&kinds.every(k=>k===kind)
      ?{...g,billingType:kind,ruleEdited:true}:g;
  }
  function actionFor(r:Row):Row["action"]{
    if(!channel||r.action==="skip")return r.action;
    const m=modelFor(r);if(!m)return "create";
    const bindings=modelBindings(m),present=bindings.some(b=>b.channel_id===channel.id&&b.routes.some(t=>t.downstream_name===r.name));
    if(!present)return "append";
    const identities=new Set(bindings.flatMap(b=>b.routes.map(t=>JSON.stringify([b.channel_id,t.downstream_name]))));
    for(const sibling of rows)if(sibling.publicName===r.publicName&&sibling.selected&&sibling.action!=="skip")identities.add(JSON.stringify([channel.id,sibling.name]));
    return identities.size===1?"modify":"weighted";
  }
  function rowQuote(r:Row){const g=groupFor(r);return g.applyPrice?g.price:originalQuote(r);}
  function active(r: Row) { return r.selected && (!channel || r.action !== "skip"); }
  function leaders(){return activeGroupLeaders;}
  function leader(r:Row){return groupLeaderByKey.get(groupKey(r))?.key===r.key;}
  function candidateTargets(r:Row, edits=groupEdits){
    const m=modelFor(r),targets=m?modelBindings(m).flatMap(b=>b.routes.map(t=>({channel_id:b.channel_id,downstream_name:t.downstream_name,adjustment:m.reference_pricing?.targets.find(v=>v.association_id===b.association_id&&v.target_id===t.target_route_id)?.adjustment??undefined,multiplier:m.reference_pricing?.targets.find(v=>v.association_id===b.association_id&&v.target_id===t.target_route_id)?.multiplier??undefined,enabled:m.reference_pricing?.targets.find(v=>v.association_id===b.association_id&&v.target_id===t.target_route_id)?.enabled??false,weight:m.reference_pricing?.targets.find(v=>v.association_id===b.association_id&&v.target_id===t.target_route_id)?.weight??"1"}))):[];
    if(channel)for(const row of rows.filter(row=>active(row)&&groupKey(row)===groupKey(r))){const next={channel_id:channel.id,downstream_name:row.name,adjustment:savedReference(row.publicName,row.name)?.adjustment??undefined,multiplier:savedReference(row.publicName,row.name)?.multiplier??undefined,enabled:row.addReference,weight:row.referenceWeight},i=targets.findIndex(t=>t.channel_id===channel.id&&t.downstream_name===row.name);if(i<0)targets.push(next);else targets[i]=next;}
    return targets.map(t=>({...t,...edits[groupKey(r)]?.referenceTargets?.find(v=>v.channel_id===t.channel_id&&v.downstream_name===t.downstream_name)}));
  }
  function referenceKinds(r:Row,edits=groupEdits,snapshots=sourceCatalog.snapshots){
    return candidateTargets(r,edits).filter(t=>t.enabled&&Number(t.weight)>0).map(t=>sourceBilling(snapshots[t.channel_id]?.items.find(p=>p.model_name===t.downstream_name)));
  }
  function prepareReference(edits:Record<string,GroupEdit>,snapshots:Record<string,PricingResult>){
    const proposed={...edits},defaults:Row[]=[];
    for(const r of leaders()){
      const g=groupFor(r,edits,snapshots),targets=candidateTargets(r,edits);
      proposed[groupKey(r)]=g;
      if(targets.length!==1)continue;
      const t=targets[0],price=snapshots[t.channel_id]?.items.find(p=>p.model_name===t.downstream_name),kind=sourceBilling(price);
      if(price?.error||(kind!=="token"&&kind!=="request"))continue;
      proposed[groupKey(r)]={...g,billingType:modelFor(r)?.reference_pricing||g.billingEdited||billingExplicit?g.billingType:kind,ruleEdited:true,referenceTargets:[{...t,enabled:true,weight:Number(t.weight)>0?t.weight:"1"}]};
      defaults.push(r);
    }
    return {edits:proposed,defaults};
  }
  function suggestionProblem(r:Row,calculated:MappingBatchResult,edits=groupEdits,snapshots=sourceCatalog.snapshots){
    const item=calculated.items[rows.indexOf(r)],group=calculated.groups.find(g=>g.public_name===r.publicName),g=groupFor(r,edits,snapshots);
    if(item?.error||group?.error||group?.warning)return item?.error||group?.error||group?.warning||"";
    const kinds=referenceKinds(r,edits,snapshots);
    if(!modelFor(r)?.reference_pricing&&!g.billingEdited&&!billingExplicit&&kinds.includes("token")&&kinds.includes("request"))return "参与目标同时包含按量和按次价格，请明确选择参考计费类型，或调整参与目标";
    if(item?.suggested)return quoteError(item.suggested,false);
    if(group?.items.some(t=>t.enabled&&Number(t.weight)>0&&t.status==="different_billing"))return `来源计费方式与参考${group.billing_type==="token"?"按量":"按次"}不一致，请调整参考计费类型或参与目标`;
    const targets=candidateTargets(r,edits);
    if(!targets.some(t=>t.enabled&&Number(t.weight)>0)){
      if(targets.length!==1)return "未选择报价来源，请选择来源或手工填写报价";
      const t=targets[0],snapshot=snapshots[t.channel_id],price=snapshot?.items.find(p=>p.model_name===t.downstream_name);
      if(!snapshot)return "尚未获取渠道价格，请先刷新渠道价格，或手动填写报价";
      if(!price)return "渠道来源未提供该模型价格，请补充来源或手动填写报价";
      if(price.error)return price.error;
      if(sourceBilling(price)==="complex"||sourceBilling(price)==="unknown")return "来源为复杂或未知计费，无法自动生成建议，请手动填写报价";
      return "未选择可用报价来源，请选择来源或手工填写报价";
    }
    return item?.reference_status||group?.status||"请检查参与参考的目标和渠道来源价";
  }
  function setGroups(changes:[Row,GroupEdit][]){setGroupEdits(prev=>({...prev,...Object.fromEntries(changes.map(([r,g])=>[groupKey(r),g]))}));}
  function editQuote(r:Row,price:FormalQuote,clearReference=false){
    setError("");if(clearReference)invalidate();else setDirty(true);
    const old=oldPrice(r),unchanged=old?.currency==="CNY"&&!quoteError(price,false)&&sameQuote(price,formalFromPrice(old));
    setGroups([[r,{...groupFor(r),price,applyPrice:!unchanged,...(clearReference||unchanged?{quoteBasis:undefined}:{})}]]);
  }
  function restoreQuote(r:Row){setError("");setDirty(true);setGroups([[r,{...groupFor(r),price:originalQuote(r),applyPrice:false,quoteBasis:undefined}]]);}
  function editGroupRule(r:Row,patch:Partial<GroupEdit>){invalidate();setGroups([[r,{...groupFor(r),...patch,ruleEdited:true,...(patch.billingType!==undefined?{billingEdited:true}:{})}]]);}
  function setSourceMultipliers(r:Row,value:string){editGroupRule(r,{referenceTargets:candidateTargets(r).map(t=>targetLocked(r,t)?t:{...t,multiplier:value})});}
  function setSourceAdjustment(r:Row,value:QuoteAdjustment){editGroupRule(r,{referenceTargets:candidateTargets(r).map(t=>targetLocked(r,t)?t:{...t,adjustment:value})});}
  function effectiveAdjustment(r:Row,t:ReferenceTargetEdit|undefined){return t?.adjustment??groupFor(r).adjustment;}
  function unifiedAdjustment(value:QuoteAdjustment){invalidate();setAdjustment(value);setGroups(leaders().map(r=>[r,{...groupFor(r),ruleEdited:true,referenceTargets:candidateTargets(r).map(t=>targetLocked(r,t)?t:{...t,adjustment:value})}]));}
  function sourceMultiplierValues(r:Row){return [...new Set(candidateTargets(r).map(t=>t.multiplier??groupFor(r).multiplier))];}
  function unifiedRule(field:"billingType"|"multiplier",value:string){
    invalidate();
    if(field==="billingType"){setBilling(value as "request"|"token");setBillingExplicit(true);setGroups(leaders().map(r=>[r,{...groupFor(r),billingType:value as "request"|"token",ruleEdited:true,billingEdited:true}]));}
    else {const changes: [Row,GroupEdit][]=leaders().map(r=>[r,{...groupFor(r),ruleEdited:true,referenceTargets:candidateTargets(r).map(t=>targetLocked(r,t)?t:{...t,multiplier:value})}]);setGroups(changes);setMultiplier(value);}
  }
  function referenceEdits(r:Row, edits=groupEdits){return groupFor(r,edits).referenceTargets?.filter(t=>!channel||t.channel_id!==channel.id||!rows.some(row=>groupKey(row)===groupKey(r)&&row.name===t.downstream_name&&!active(row)));}
  function ruleSettings(r:Row, edits=groupEdits){const g=groupFor(r,edits);return {...(g.ruleEdited?{billing_type:g.billingType,multiplier:g.multiplier,...(g.adjustment?{adjustment:g.adjustment}:{})}:{}),...(referenceEdits(r,edits)?.length?{reference_targets:referenceEdits(r,edits)}:{})};}
  function groupSettings(edits=groupEdits):MappingGroup[]{return leaders().map(r=>{const g=groupFor(r,edits);return {public_name:r.publicName,...ruleSettings(r,edits),...(g.applyPrice?{price:g.price,...(g.quoteBasis?{quote_basis:g.quoteBasis}:{})}:{})};});}
  function mappingRequest(previewResult = result, edits=groupEdits): MappingBatchRequest {
    return {
      draft_revision: current.revision, channel_id: channel!.id, find_text: "", replace_text: "",
      billing_type: billing, multiplier, adjustment, groups:groupSettings(edits),
      rows: rows.map(r=>{const saved=savedReference(r.publicName,r.name),changed=r.referenceEdited||r.addReference!==(saved?.enabled??false)||r.referenceWeight!==(saved?.weight??"1");return {downstream_name:r.name,public_name:r.publicName,action:r.selected?actionFor(r):"skip",protocols:r.protocols,add_reference:false,...(active(r)&&changed?{reference_enabled:r.addReference,reference_weight:r.referenceWeight}:{})};}),
      ...(previewResult ? { snapshots: previewResult.snapshots, preview_token: previewResult.preview_token } : {}),
    };
  }
  function formalRequest(previewResult = result, edits=groupEdits) {
    return {
      draft_revision: current.revision,
      rows: rows.map(r=>{const g=groupFor(r,edits);return {model_id:r.modelID!,selected:r.selected,...(r.selected?{...ruleSettings(r,edits),...(g.applyPrice?{price:g.price,...(g.quoteBasis?{quote_basis:g.quoteBasis}:{})}:{})}:{})};}),
      ...(previewResult ? { snapshots: previewResult.snapshots, preview_token: previewResult.preview_token } : {}),
    };
  }
  async function preview(edits=groupEdits, snapshots=sourceCatalog.snapshots) {
    setBusy(true);
    setError("");
    setNotice("");
    const task = ++seq.current;
    setResult(null); setSnapshotTimes([]); setBasisConflict(false);
    try {
      if (rows.length === 0 || rows.filter(r=>r.selected&&(!channel||r.action!=="skip")).length > 200)
        throw new Error("每批最多操作200个已选模型；可以从更多候选中筛选并分批处理。");
      // Suggestions depend on reference rules, not on unfinished formal quotes.
      // Keep local prices and their adopted source evidence intact; save() still
      // validates the actual quotes and snapshots before applying anything.
      const prepared=prepareReference(edits,snapshots),proposed=prepared.edits,referenceEdits={...proposed};
      // Freeze the resolved type in this request copy, including when generation
      // just fetched a newer catalog that React has not rendered yet.
      for(const r of leaders())referenceEdits[groupKey(r)]={...groupFor(r,proposed,snapshots),billingEdited:true,applyPrice:false,quoteBasis:undefined};
      const out = await send<MappingBatchResult>(
        channel
          ? "models/batch-mapping/preview"
          : "prices/reference-batch/preview",
        credential,
        "POST",
        channel ? mappingRequest(null,referenceEdits) : formalRequest(null,referenceEdits),
        35000,
      );
      if (task === seq.current) {
        setResult(out);
        // Calculation alone preserves the basis of any previously adopted quote.
        const times = await Promise.allSettled(Object.keys(out.snapshots ?? {}).map(async id => {
          const snap = await get<PricingResult>(`channels/${id}/pricing-snapshots`, credential);
          // A concurrently replaced snapshot cannot be presented as the calculation's source.
          if (snap.token !== out.snapshots[id]) return "价格快照已变化，请重新计算";
          return `${current.config.channels.find(c => c.id === id)?.name ?? id}：${snap.fetched_at}`;
        }));
        if (task === seq.current) {
          setSnapshotTimes(times.map(t => t.status === "fulfilled" ? t.value : "快照时间暂不可读取"));
          return out;
        }
      }
    } catch (e) {
      if (task === seq.current) {
        setError(errorText(e));
        onError(e);
      }
    } finally {
      setBusy(false);
    }
    return null;
  }
  function pendingName(r:Row){return channel?namePreview(r.publicName,nameRule,(!rows.some(r=>r.selected)||r.selected)&&r.nameRuleVersion!==nameRuleVersion):undefined;}
  function originalName(r:Row){return !!channel&&r.publicName===r.name&&!modelFor(r)&&actionFor(r)==="create";}
  async function save(allowOriginalNames=false) {
    const pending=rows.filter(r=>active(r)&&pendingName(r)!==undefined);
    if(pending.length){setError(`还有 ${pending.length} 行改名预览尚未应用，请先点击应用，或清空改名规则后保存。`);return;}
    if(!allowOriginalNames&&rows.some(r=>active(r)&&originalName(r))){setNameReview(true);return;}
    setBusy(true);
    setError("");
    const task = ++seq.current;
    try {
      if (basisConflict) throw new Error("价格依据已变化，输入已保留。请刷新配置并保留输入，或重新计算后再保存。");
      const invalid = leaders().find(r => groupFor(r).applyPrice && quoteError(groupFor(r).price));
      if (invalid) {
        setQuery(""); setOnlySelected(false);
        requestAnimationFrame(() => document.getElementById(`batch-price-${rows.indexOf(invalid)}`)?.scrollIntoView({block: "center"}));
        throw new Error(`${invalid.publicName}：${quoteError(groupFor(invalid).price)}`);
      }
      // Always validate the submitted rows against the current server revision.
      // This reads existing snapshots; it never fetches a remote price source.
      const checked = await send<MappingBatchResult>(channel ? "models/batch-mapping/preview" : "prices/reference-batch/preview",
        credential, "POST", channel ? mappingRequest(null) : formalRequest(null), 35000);
      if (task !== seq.current) return;
      const sameSnapshots = !result || Object.keys({...result.snapshots, ...checked.snapshots})
        .every(id => result.snapshots[id] === checked.snapshots[id]);
      const oldBasisChecks = await Promise.all(leaders().filter(r=>groupFor(r).applyPrice).flatMap(r=>Object.entries(groupFor(r).quoteBasis?.snapshots??{}).map(async ([id,token])=>{
        if(checked.snapshots[id]!==undefined)return checked.snapshots[id]===token;
        // A formerly participating source still protects an adopted quote even
        // when the newly edited reference rule no longer uses that source.
        try{return (await get<PricingResult>(`channels/${id}/pricing-snapshots`,credential)).token===token;}catch{return false;}
      })));
      if(task!==seq.current)return;
      const sameAdoptedBasis=oldBasisChecks.every(Boolean);
      if (!sameSnapshots || !sameAdoptedBasis) {
        setBasisConflict(true); setResult(null); setSnapshotTimes([]);
        throw new Error("价格来源快照已变化，输入已保留。请刷新配置核对后再保存。");
      }
      setResult(checked);
      if (!checked.can_apply) throw new Error("请修正表格中的错误后再保存，输入已保留。");
      const out = await send<Draft>(
        channel ? "models/batch-mapping/apply" : "prices/reference-batch/apply", credential, "POST",
        channel ? mappingRequest(checked) : formalRequest(checked), 20000);
      await onSaved(out);
      setDirty(false);
      onClose();
    } catch (e) {
      if (task === seq.current) { setError(errorText(e)); onError(e); }
    } finally { setBusy(false); }
  }
  async function refreshConfig() {
    setBusy(true);
    setError("");
    try {
      const d = await get<Draft>("draft", credential);
      const changed = rows.filter(r=>groupFor(r).applyPrice&&JSON.stringify(oldPrice(r))!==JSON.stringify(oldPrice(r,d)));
      if (changed.length && !window.confirm(`${changed.length}行的当前正式价已在其他页面变化。保留本地输入继续编辑，保存将以本地输入更新这些价格，是否继续？`)) return;
      seq.current++;
      setCalculations({});
      setCurrent(d); setResult(null); setSnapshotTimes([]); setBasisConflict(false);
      // After a reported source conflict the refresh action explicitly acknowledges
      // revalidation against the latest basis; ordinary refreshes retain provenance.
      // Refresh does not discard adopted source protection.
      await onSaved(d);
      setNotice("已刷新生效配置，手工名字、金额和选择已保留；请核对后保存，将自动重新校验。");
    } catch (e) { setError(errorText(e)); onError(e); }
    finally { setBusy(false); }
  }
  function targetLocked(r:Row,t:ReferenceTargetEdit){return !!(channel&&t.channel_id===channel.id&&rows.some(row=>groupKey(row)===groupKey(r)&&row.name===t.downstream_name&&!active(row)));}
  function selectSources(r:Row,enabled:boolean){editGroupRule(r,{referenceTargets:candidateTargets(r).map(t=>targetLocked(r,t)?t:{...t,enabled})});}
  function openSources(r:Row){
    const section=document.querySelector<HTMLDetailsElement>(".batch-group-container"),group=document.getElementById(`batch-group-${rows.indexOf(r)}`);
    if(section)section.open=true;
    if(group instanceof HTMLDetailsElement){group.open=true;group.scrollIntoView({block:"nearest"});}
  }
  function editTarget(r:Row,t:ReferenceTargetEdit,patch:Partial<ReferenceTargetEdit>){
    const targets=candidateTargets(r).map(v=>v.channel_id===t.channel_id&&v.downstream_name===t.downstream_name?{...v,...patch}:v);
    editGroupRule(r,{referenceTargets:targets});
  }
  function sourceIDs(calculation=false){if(channel&&!leaders().length)return [channel.id];return [...new Set(leaders().flatMap(r=>{const targets=candidateTargets(r);return targets.filter(t=>!calculation||targets.length===1||t.enabled&&Number(t.weight)>0).map(t=>t.channel_id);} ))];}
  async function generateQuotes(){
    setError("");setNotice("");setBusy(true);
    const task=++seq.current;
    try{
      const catalog=await sourceCatalog.ensure(sourceIDs(true));
      if(task!==seq.current||!catalog)return;
      // Preview and generation share reference preparation. Confirmation still
      // precedes committing generated rules or replacing any edited quote.
      const proposed=prepareReference(groupEdits,catalog.snapshots).edits;
      const calculated=await preview(proposed,catalog.snapshots);
      if(!calculated)return;
      const eligible=leaders().filter(r=>!suggestionProblem(r,calculated,proposed,catalog.snapshots));
      const overwrite=eligible.filter(r=>groupFor(r).applyPrice).length;
      const billingChanges=eligible.filter(r=>{const p=oldPrice(r);return p&&p.billing_type!==calculated.items[rows.indexOf(r)].suggested!.billing_type;}).length;
      if((overwrite||billingChanges)&&!window.confirm(`生成报价将${[overwrite?`覆盖${overwrite}个模型组已编辑的报价`:"",billingChanges?`切换${billingChanges}个已有报价模型的计费方式`:""].filter(Boolean).join("，并")}，保存后生效。是否继续？`)){setResult(null);setNotice("已保留原有报价输入。");return;}
      setGroups(eligible.map(r=>[r,{...groupFor(r,proposed,catalog.snapshots),price:{...calculated.items[rows.indexOf(r)].suggested!,free_confirmed:false},applyPrice:true,quoteBasis:calculated.groups.find(g=>g.public_name===r.publicName)?.basis??undefined}]));
      setCalculations(Object.fromEntries(eligible.map(r=>[groupKey(r),calculated.groups.find(g=>g.public_name===r.publicName)!])));
      setResult(null);setDirty(eligible.length>0||dirty);
      const unresolved=leaders().length-eligible.length;
      const reasons=leaders().filter(r=>!eligible.includes(r)).slice(0,3).map(r=>`${r.publicName}（${suggestionProblem(r,calculated,proposed,catalog.snapshots)}）`).join("；");
      setNotice(`已生成${eligible.length}个模型组报价，保存后生效。${unresolved?`${unresolved}组暂未生成：${reasons}。`:""}`);
    }catch(e){setError(errorText(e));onError(e);}finally{setBusy(false);}
  }
  function applyBatch(){
    const eligible=leaders();if(!eligible.length)return;
    if(batchMode==="price"&&quoteError(batchValue)){setError(quoteError(batchValue));return;}
    if(!window.confirm(`将对${eligible.length}个已选模型组${batchMode==="price"?"统一填写正式报价，覆盖原有价格输入":"统一计费方式，类型变化将清空原价格输入"}，是否继续？`))return;
    invalidate();setError("");setGroups(eligible.map(r=>[r,{...groupFor(r),price:batchMode==="price"?{...batchValue}:rowQuote(r).billing_type===batchValue.billing_type?rowQuote(r):emptyFormal(batchValue.billing_type),applyPrice:true,quoteBasis:undefined}]));
    setNotice(`已更新${eligible.length}个模型组，保存后才生效。`);setBatchOpen(false);
  }
  const selectedCount = rows.filter((r) => r.selected).length;
  const operationCount = rows.filter(
    (r) => r.selected && (!channel || r.action !== "skip"),
  ).length;
  const priceCount=leaders().filter(r=>groupFor(r).applyPrice).length;
  const groupBillingValues=[...new Set(leaders().map(r=>groupFor(r).billingType))],groupMultiplierValues=[...new Set(leaders().flatMap(r=>sourceMultiplierValues(r)))];
  const needsBillingChoice=leaders().some(r=>{const kinds=referenceKinds(r);return !modelFor(r)?.reference_pricing&&!groupFor(r).billingEdited&&!billingExplicit&&kinds.includes("token")&&kinds.includes("request");});
  const visible = rows
    .map((r, i) => ({ r, i }))
    .filter(({ r }) =>
      (!onlySelected || r.selected) &&
      (!onlyOriginalNames||active(r)&&originalName(r)) &&
      (r.name + " " + r.publicName).toLowerCase().includes(query.toLowerCase()),
    );
  const replacementMatches=rows.filter(r=>pendingName(r)!==undefined);
  const replacementExample=replacementMatches[0];
  return (
    <>
      <Modal
        title={channel ? "批量映射定价" : "批量定价"}
        subtitle={channel?.name ?? `选中${models?.length ?? 0}个已有模型`}
        onClose={close}
        className="reference-dialog batch-mapping-dialog"
      >
        <div className="dialog-body reference-pricing">
          <div className="batch-config-area">
          {channel && (
            <>
              <div className="reference-toolbar">
                <button
                  className="button"
                  disabled={busy}
                  onClick={() => setDiscovering(true)}
                >
                  从渠道发现选择
                </button>
                <button
                  className="button"
                  disabled={busy||sourceCatalog.loading}
                  onClick={async () => {
                    try {
                      setBusy(true);setError("");
                      const catalog=await sourceCatalog.ensure([channel.id]),snap=catalog?.snapshots[channel.id];
                      if(!snap)throw new Error(catalog?.errors[channel.id]||"尚无价格目录，请先在渠道设置中配置价格来源。");
                      setCatalogItems(snap);
                    } catch (e) {
                      setError(errorText(e));
                      onError(e);
                    } finally { setBusy(false); }
                  }}
                >
                  从价格目录添加
                </button>
              </div>
              <details>
                <summary>手工输入目标模型（尚未验证调用权限）</summary>
                <textarea
                  aria-label="批量目标模型"
                  disabled={busy}
                  rows={4}
                  value={manual}
                  onChange={(e) => setManual(e.target.value)}
                  placeholder="每行一个渠道模型原名"
                />
                <button
                  className="button"
                  disabled={busy}
                  onClick={() => {
                    addModels(
                      [
                        ...new Set(
                          manual
                            .split(/\r?\n/)
                            .map((v) => v.trim())
                            .filter(Boolean),
                        ),
                      ].map((name) => ({
                        name,
                        protocols: [],
                        reported_capabilities: false,
                      })),
                    );
                    setManual("");
                  }}
                >
                  添加手工目标
                </button>
              </details>
            </>
          )}
          </div>
          <div className="batch-common-settings" role="group" aria-label="常用设置">
            {channel && <>
              <NameTransformControls value={nameRule} onChange={rule=>{setNameRule(rule);setNameRuleVersion(v=>v+1);}} onApply={applyNameRule} disabled={busy}/>
              {!nameTransformError(nameRule) && <div className="batch-name-preview" role="status" aria-label="名称替换预览"><span>下一次应用预览 · 匹配 {replacementMatches.length} 项</span>{replacementExample?<div className="batch-name-pair"><span title={replacementExample.publicName}>{replacementExample.publicName}</span><span>→</span><strong>{transformName(replacementExample.publicName,nameRule)||'（名称为空，请调整）'}</strong></div>:<span className="hint">当前没有待应用的改名预览</span>}<span className="hint">橙色为预览，点击应用才修改本次名称</span></div>}
            </>}
              <div className="form-grid batch-inline-fields batch-defaults-toolbar">
                <label>
                  参考计费类型
                  <select
                    aria-label="批量参考计费类型"
                    title="未保存参考规则且未手动指定类型时，按参与目标的渠道来源价自动识别；修改此项后保留手动选择。"
                    disabled={busy}
                    value={needsBillingChoice||groupBillingValues.length>1?"":groupBillingValues[0]??billing}
                    onChange={e=>unifiedRule("billingType",e.target.value)}
                  >
                    {(needsBillingChoice||groupBillingValues.length>1)&&<option value="" disabled>{needsBillingChoice?"请选择参考类型":"多个值"}</option>}
                    <option value="request">按次</option>
                    <option value="token">按量</option>
                  </select>
                </label>
                <QuoteAdjustmentControls prefix="统一" value={leaders().length?effectiveAdjustment(leaders()[0],candidateTargets(leaders()[0])[0]):adjustment} multiplier={groupMultiplierValues.length>1?"":groupMultiplierValues[0]??multiplier} multiplierLabel="批量倍率" multiplierPlaceholder={groupMultiplierValues.length>1?"多个值":undefined} mixed={new Set(leaders().flatMap(r=>candidateTargets(r).map(t=>JSON.stringify(effectiveAdjustment(r,t)??{mode:"multiply"})))).size>1} billing={groupBillingValues.length>1?"mixed":groupBillingValues[0]??billing} disabled={busy} onChange={unifiedAdjustment} onMultiplier={v=>unifiedRule("multiplier",v)}/>

                {channel && <div className="batch-protocol-template">
                  <ProtocolSelect
                    value={protocols}
                    disabled={busy}
                    options={
                      Object.fromEntries(
                        availableProtocols.map((p) => [p, protocolNames[p]]),
                      ) as Record<Protocol, string>
                    }
                    onChange={(p) => {
                      invalidate();
                      setProtocols(p);
                      setRows(
                        rows.map((r) => ({
                          ...r,
                          protocols: r.reported?.length
                            ? p.filter((v) => r.reported!.includes(v))
                            : p,
                        })),
                      );
                    }}
                  />
                </div>}
              </div>
          </div>
          <div className="reference-toolbar batch-filter-toolbar">
            <input
              aria-label="筛选批量模型"
              placeholder="筛选目标或对外名字"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <button
              className="button"
              disabled={busy}
              onClick={() => {
                invalidate();
                setRows(
                  rows.map((r) =>
                    (r.name + " " + r.publicName)
                      .toLowerCase()
                      .includes(query.toLowerCase())
                      ? { ...r, selected: true }
                      : r,
                  ),
                );
              }}
            >
              选择匹配行
            </button>
            <button
              className="button"
              disabled={busy}
              onClick={() => {
                invalidate();
                setRows(rows.map((r) => ({ ...r, selected: false })));
              }}
            >
              取消选择
            </button>
            <button
              className="button"
              disabled={busy}
              onClick={() => void refreshConfig()}
            >
              刷新配置并保留输入
            </button>
          </div>
          <div className="reference-toolbar batch-price-toolbar" aria-label="本次定价操作">
            <button className="primary" disabled={busy||sourceCatalog.loading||!operationCount} onClick={()=>void generateQuotes()}>按来源生成报价</button>
            <button title="为已选模型统一设置计费方式或报价；单个模型也可直接在表格中编辑。" className="button" disabled={busy||!operationCount} onClick={()=>setBatchOpen(v=>!v)}>批量手动填价</button>
            <button title="重新获取渠道价格，保留当前已填写的报价。" className="button" disabled={busy||sourceCatalog.loading||!priceChannels.some(c=>c.pricing_source)} onClick={async()=>{const value=await sourceCatalog.refresh(sourceIDs());if(!value)return;setCalculations({});setResult(null);setSnapshotTimes([]);setNotice(value.failed?"部分来源刷新失败，已保留原有价格和报价输入。":"来源价格已刷新，本次报价保持不变。");}}>刷新渠道价格</button>
            <button title="撤销已选模型本次编辑的报价；已有报价恢复原价，未定价模型保持未定价。" className="button" disabled={busy||!operationCount} onClick={()=>{if(priceCount&&!window.confirm("撤销已选模型本次报价修改并恢复原报价？未定价模型将保持未定价。"))return;setGroups(leaders().map(r=>[r,{...groupFor(r),price:originalQuote(r),applyPrice:false,quoteBasis:undefined}]));setNotice("已恢复已选模型的原报价；未定价模型保持未定价。");}}>恢复原报价</button>
          </div>
          {notice && <p className="batch-operation-feedback" role="status">{notice}</p>}
          {error && <div className="error batch-operation-feedback" role="alert">{error}</div>}
          {result && snapshotTimes.length > 0 && <p className="hint batch-snapshot-times">参考快照（非实时）：{snapshotTimes.join("；")}</p>}
          {batchOpen && <div className="batch-settings" aria-label="批量价格设置">
            <label><span>设置范围</span><select aria-label="批量价格操作" value={batchMode} disabled={busy} onChange={e => setBatchMode(e.target.value)}>
              <option value="price">统一计费方式及价格</option><option value="billing">仅统一计费方式</option>
            </select></label>
            <BillingSelect value={batchValue} disabled={busy} onChange={setBatchValue}/>
            {batchMode === "price" && <BatchPriceFields value={batchValue} disabled={busy} onChange={setBatchValue}/>}
            <button className="button" disabled={busy} onClick={applyBatch}>应用到{operationCount}个已选模型</button>
          </div>}

          <div className="batch-selection-bar">
            <p>
              候选 <strong>{rows.length}</strong> · 已选 <strong>{selectedCount}</strong> ·
              本批操作 <strong>{operationCount}</strong> / 200 · 待保存报价 <strong>{priceCount}</strong>
              {channel&&rows.some(r=>active(r)&&originalName(r))&&<span className="original-name-notice"> · 仍用下游原名 <strong>{rows.filter(r=>active(r)&&originalName(r)).length}</strong> 行</span>}
            </p>
            <label className="checkbox-label">
              <input type="checkbox" checked={onlySelected}
                onChange={(e) => setOnlySelected(e.target.checked)} />
              仅看已选
            </label>
            {channel&&<label className="checkbox-label"><input type="checkbox" aria-label="仅看原名未改" checked={onlyOriginalNames} onChange={e=>{setOnlyOriginalNames(e.target.checked);setQuery('');}}/>仅看原名未改</label>}
            <span className="hint">当前显示 {visible.length} 项</span>
          </div>
          <div className="table-scroll batch-table-scroll">
            <table className={`batch-mapping-table${channel ? " batch-channel-table" : ""}`}>
              <thead>
                <tr>
                  <th>选择 / 目标原名</th>
                  <th>对外模型名称</th>
                  {channel && <>
                    <th>处理方式</th>
                    <th>上游支持协议</th>
                  </>}
                  <th>报价来源</th>
                  <th>目标来源价</th>
                  <th>当前正式价</th>
                  <th>定价参数</th>
                  <th>本次报价</th>
                  <th>状态</th>
                  <th className="batch-remove-cell">操作</th>
                </tr>
              </thead>
              <tbody>
                {visible.map(({ r, i }) => {
                  const item = result?.items[i],
                    existing = current.config.models.find(
                      (m) => m.public_name === r.publicName,
                    ),
                    savedPrice = oldPrice(r),
                    price = rowQuote(r),
                    disabled = busy || !active(r),
                    group=groupFor(r),isLeader=leader(r),action=actionFor(r),priceError=group.applyPrice?quoteError(price):"",
                    suggestionError=item&&result&&active(r)?suggestionProblem(r,result):"",
                    allTargets=candidateTargets(r),sourceTarget=channel?{channel_id:channel.id,downstream_name:r.name}:allTargets.length===1?allTargets[0]:undefined,
                    sourceChannel=current.config.channels.find(c=>c.id===sourceTarget?.channel_id),sourceSnapshot=sourceCatalog.snapshots[sourceTarget?.channel_id??""],
                    source=sourceSnapshot?.items.find(p=>p.model_name===sourceTarget?.downstream_name);
                  return (
                    <tr key={r.key} className={r.selected ? "batch-row is-selected" : "batch-row"}>
                        <td>
                          <label className="checkbox-label">
                            <input
                              type="checkbox"
                              aria-label={`选择批量模型${i + 1}`}
                              disabled={busy}
                              checked={r.selected}
                              onChange={(e) =>
                                changeRow(r.key, { selected: e.target.checked })
                              }
                            />
                            <span className="batch-model-name" title={r.name || r.publicName}>{r.name || r.publicName}</span>
                          </label>
                        </td>
                        <td>
                          {channel ? (
                            <span className="name-transform-result"><NameTransformInput
                              label={`批量对外名字${i + 1}`}
                              disabled={busy}
                              name={r.publicName} originalName={r.name} rule={nameRule} previewEnabled={(!selectedCount||r.selected)&&r.nameRuleVersion!==nameRuleVersion}
                              onChange={(name) => {
                                changeRow(r.key, {
                                  publicName: name,
                                  manual: true,
                                  action:"create",
                                  addReference:savedReference(name,r.name)?.enabled??(r.referenceEdited?r.addReference:false),referenceWeight:savedReference(name,r.name)?.weight??(r.referenceEdited?r.referenceWeight:"1"),
                                });
                              }}
                            /></span>
                          ) : (
                            <span className="batch-model-name" title={r.publicName}>{r.publicName}</span>
                          )}
                        </td>
                        {channel && <>
                          <td className="batch-action-cell">
                            <select
                              aria-label={`批量同名处理${i + 1}`}
                              title={action==="skip"?"不提交本行目标与参考改动；同组其他行仍可能更新共用报价":action==="append"?"增加尚不存在的渠道目标，保留现有映射与调度":action==="create"?"创建一个对外模型，同名多行归为一组":"修改已有目标的价格参与和权重，保留映射身份与调度"}
                              disabled={busy||!r.selected} value={action}
                              onChange={e=>changeRow(r.key,{action:e.target.value as Row["action"]})}>
                              <option value="skip">跳过</option>
                              <option value={action==="skip"?actionFor({...r,action:"create"}):action}>{actionNames[action==="skip"?actionFor({...r,action:"create"}):action]}</option>
                            </select>
                          </td>
                          <td className="batch-protocol-cell">
                            {existing ? <>
                              <span>{existing.protocols.map((p) => protocolNames[p]).join(" / ")}</span>
                            </> : <ProtocolSelect
                              floating
                              value={r.protocols}
                              disabled={busy || !r.selected || action !== "create"}
                              options={Object.fromEntries(
                                availableProtocols
                                  .filter((p) => !r.reported?.length || r.reported.includes(p))
                                  .map((p) => [p, protocolNames[p]]),
                              ) as Record<Protocol, string>}
                              onChange={(p) => changeRow(r.key, { protocols: p })}
                            />}
                          </td>
                        </>}
                        <td className="batch-quote-source-cell">{isLeader ? !allTargets.length ? <span>未关联目标</span> : allTargets.length===1 ? <span title={`${sourceChannel?.name??""} → ${sourceTarget?.downstream_name??""}；生成报价时自动使用该目标的渠道价格`}>自动使用该目标</span> : <button className="button" disabled={disabled} onClick={()=>openSources(r)}>选择报价来源（{allTargets.filter(t=>t.enabled&&Number(t.weight)>0).length}/{allTargets.length}）</button> : <span>共用模型报价来源</span>}</td>
                        <td className="batch-source-price">{sourceTarget?<SourcePriceValue price={source} channel={sourceChannel} snapshot={sourceSnapshot} error={sourceCatalog.errors[sourceTarget.channel_id]}/>:<button className="button" onClick={()=>{const el=document.getElementById(`batch-group-${i}`);if(el instanceof HTMLDetailsElement){el.open=true;const parent=el.closest('.batch-group-container');if(parent instanceof HTMLDetailsElement)parent.open=true;el.scrollIntoView({block:"nearest"});}}}>{allTargets.length}个目标来源</button>}</td>
                        <td className="batch-current-price">
                          {savedPrice
                            ? <QuoteValues quote={formalFromPrice(savedPrice)} currency={priceCurrencyLabel(savedPrice)}/>
                            : "未定价"}
                        </td>
                        <td className="batch-multiplier-cell" title="各报价来源先乘自己的倍率，再按价格权重计算；同一对外模型仍共用一份正式报价。">
                          {(()=>{const targets=candidateTargets(r),t=channel?targets.find(t=>t.channel_id===channel.id&&t.downstream_name===r.name):targets.length===1?targets[0]:undefined;return t?<QuoteAdjustmentControls prefix={`报价${i+1}`} value={effectiveAdjustment(r,t)} multiplier={t.multiplier??group.multiplier} multiplierLabel={`报价倍率${i+1}`} billing={group.billingType} disabled={disabled} onChange={adjustment=>editTarget(r,t,{adjustment})} onMultiplier={value=>editTarget(r,t,{multiplier:value})}/>:targets.length>1?<button className="text-link" disabled={disabled} onClick={()=>openSources(r)}>逐来源设置</button>:"—";})()}
                        </td><td className="batch-write-price-cell" id={`batch-price-${i}`}><div className="batch-price-editor">
                        <span className="batch-billing-cell">
                          {isLeader?<BillingSelect value={price} disabled={disabled} onChange={p => editQuote(r, p, true)}/>:<span>共用模型组报价</span>}
                        </span>
                          {isLeader?<section className="batch-price-editor" aria-label={`正式报价：${r.publicName}`}>
                            <BatchPriceFields related={[
                              ...(savedPrice ? [formalFromPrice(savedPrice)] : []),
                              ...allTargets.flatMap(t => {const p=sourceCatalog.snapshots[t.channel_id]?.items.find(p=>p.model_name===t.downstream_name);return p?[p]:[];}),
                            ]} value={price} disabled={disabled} onChange={p => editQuote(r, p)}/>
                            <button className="button" disabled={disabled || !group.applyPrice} onClick={() => restoreQuote(r)}>
                              {savedPrice ? "恢复原价" : "清空报价"}
                            </button>
                          </section>:<span title="同一个对外模型只有一份正式报价，在该模型首个实际操作行编辑">{active(r)?"在同组首个操作行编辑":"本行不提交 · 共用模型报价"}</span>}
                        </div></td>
                        <td>
                          {group.applyPrice && <small>{active(r) ? "待保存报价" : "已编辑（本批不保存）"}</small>}
                          {priceError && <small className="error">{priceError}</small>}
                          {item?.error ? (
                            <span className="error">{item.error}</span>
                          ) : suggestionError ? (
                            <span className="error" title={suggestionError}>建议需核对</span>
                          ) : (
                            (group.applyPrice?"":"保持报价")
                          )}
                          {channel && item && (
                            <small>{item.replacements}处文本匹配</small>
                          )}
                        </td>
                        <td className="batch-remove-cell"><button className="button" disabled={busy} aria-label={`移除候选 ${r.name || r.publicName}`} title="仅从本次列表移除，不删除已保存的模型或映射" onClick={() => removeRow(r)}>移除</button></td>
                      </tr>
                  );
                })}
              </tbody>
            </table>
            {visible.length === 0 && <p className="batch-empty">
              {rows.length === 0 ? "请先从渠道发现、价格快照或手工输入添加候选模型。" : "没有符合当前筛选的模型；可清空搜索或关闭“仅看已选”。"}
            </p>}
          </div>
          {leaders().some(r=>candidateTargets(r).length>1) && <details className="batch-group-container"><summary>多目标报价来源 · 选择用于计算报价的渠道目标</summary><div className="batch-model-groups" aria-label="模型组定价设置">{leaders().filter(r=>candidateTargets(r).length>1).map(r=>{
            const g=groupFor(r),calculated=calculations[groupKey(r)]??result?.groups.find(v=>v.public_name===r.publicName),targets=candidateTargets(r),selected=targets.filter(t=>t.enabled&&Number(t.weight)>0).length;
            return <details id={`batch-group-${rows.indexOf(r)}`} key={groupKey(r)}><summary>{r.publicName} · 已选 {selected}/{targets.length} 个报价来源</summary>
            <div className="reference-toolbar"><strong>用哪些目标的价格计算报价</strong><label>参考计费类型<select aria-label={`模型参考类型 ${r.publicName}`} value={g.billingType} disabled={busy} onChange={e=>editGroupRule(r,{billingType:e.target.value as "request"|"token"})}><option value="request">按次</option><option value="token">按量</option></select></label>
            <QuoteAdjustmentControls prefix={`模型 ${r.publicName}`} value={effectiveAdjustment(r,targets[0])} multiplier={sourceMultiplierValues(r).length>1?"":sourceMultiplierValues(r)[0]??g.multiplier} multiplierLabel={`模型倍率 ${r.publicName}`} billing={g.billingType} disabled={busy} onChange={v=>setSourceAdjustment(r,v)} onMultiplier={v=>setSourceMultipliers(r,v)}/>

            <button className="button" disabled={busy} onClick={()=>selectSources(r,true)}>全部用于计算</button><button className="button" disabled={busy} onClick={()=>selectSources(r,false)}>清空选择</button></div>
            <p className="hint">此处只决定计算报价时采用哪些渠道价格，不影响目标映射和请求调用。先按倍率或加减金额调整来源价，再按价格权重加权；上方统一设置只填入各来源倍率，不重复相乘。价格权重与请求调度权重独立；未选或跳过的本行目标不提交改动。</p>
            {!selected && <p className="pricing-source-warning" role="status">未选择报价来源，请选择来源或手工填写报价。</p>}
            <div className="table-scroll"><table><thead><tr><th>用于计算报价</th><th>渠道</th><th>目标模型</th><th>渠道价格</th><th>定价参数</th><th>调整后价格</th><th>价格权重</th><th>状态</th></tr></thead><tbody>{targets.map(t=>{const item=calculated?.items?.find(v=>v.channel_id===t.channel_id&&v.downstream_name===t.downstream_name),ch=current.config.channels.find(c=>c.id===t.channel_id),snapshot=sourceCatalog.snapshots[t.channel_id],price=snapshot?.items.find(p=>p.model_name===t.downstream_name)??item?.price,locked=busy||targetLocked(r,t);return <tr key={JSON.stringify([t.channel_id,t.downstream_name])}><td><input type="checkbox" aria-label={`用于计算报价 ${r.publicName} ${t.channel_id} ${t.downstream_name}`} checked={t.enabled} disabled={locked} onChange={e=>editTarget(r,t,{enabled:e.target.checked})}/></td><td>{ch?.name??t.channel_id}</td><td title={t.downstream_name}>{t.downstream_name}</td><td><SourcePriceValue price={price} channel={ch} snapshot={snapshot} error={sourceCatalog.errors[t.channel_id]}/></td><td><QuoteAdjustmentControls prefix={`来源 ${r.publicName} ${t.channel_id} ${t.downstream_name}`} value={effectiveAdjustment(r,t)} multiplier={t.multiplier??g.multiplier} multiplierLabel={`来源倍率 ${r.publicName} ${t.channel_id} ${t.downstream_name}`} billing={g.billingType} disabled={locked} onChange={adjustment=>editTarget(r,t,{adjustment})} onMultiplier={multiplier=>editTarget(r,t,{multiplier})}/></td><td><MultipliedSourcePrice price={price} multiplier={t.multiplier??g.multiplier} adjustment={effectiveAdjustment(r,t)}/></td><td><input aria-label={`价格权重 ${r.publicName} ${t.channel_id} ${t.downstream_name}`} value={t.weight} disabled={locked} onChange={e=>editTarget(r,t,{weight:e.target.value})}/></td><td>{!t.enabled?"不用于计算报价":Number(t.weight)<=0?"权重需大于0":item?.status==="included"?"已用于计算":item?.status==="different_billing"?"计费类型不同":item?.status==="missing_price"?"缺少渠道价格":"待生成报价"}</td></tr>;})}</tbody></table></div>
            <div className="pricing-source-summary" tabIndex={0} aria-label={`报价计算结果 ${r.publicName}`}>已选 {selected} 个报价来源 · 各来源分别调整后加权{calculated?.reference&&<> · 参考价：<QuoteValues quote={calculated.reference}/></>}{calculated?.suggested&&<> · 生成报价：<QuoteValues quote={calculated.suggested}/></>}{calculated?.reference&&calculated.suggested&&<span className="pricing-calculation-formula"> · 公式：{calculationFormula(calculated,g.multiplier,g.adjustment)}</span>}{calculated?.error&&<span className="error"> · {calculated.error}</span>}</div>
            </details>;
          })}</div></details>}
          <p className="hint batch-save-hint">
            {channel && "新建＝创建对外模型；追加＝增加尚不存在的映射；修改/权重定价＝更新已有目标的参考配置；跳过＝不提交本行改动。每个模型组只保存一份共用报价。"}
            每批最多操作200个已选模型；筛选不改变已选范围。编辑后的人民币报价随最终保存生效，未编辑保留原价；新模型留空保持未定价。旧USD报价只有输入人民币新价后才更新。
          </p>
        </div>
        <div className="dialog-footer">
          <button className="button" disabled={busy} onClick={close}>
            取消
          </button>
          <span className="batch-save-summary" aria-label="保存摘要">{channel?`新建${leaders().filter(r=>!modelFor(r)).length}组 · 追加${rows.filter(r=>active(r)&&actionFor(r)==="append").length}个目标 · 已有目标${rows.filter(r=>active(r)&&["modify","weighted"].includes(actionFor(r))).length}个 · `:""}更新报价{priceCount}组 · 跳过{rows.filter(r=>!active(r)).length}行</span>
          <button
            className="primary"
            disabled={busy || operationCount === 0 || operationCount > 200}
            onClick={() => void save()}
          >
            保存并生效
          </button>
        </div>
      </Modal>
      {nameReview&&<Modal title="核对对外名称" onClose={()=>setNameReview(false)} className="reference-dialog original-name-review"><div className="dialog-body"><p>以下 {rows.filter(r=>active(r)&&originalName(r)).length} 行仍使用下游原名。请确认是否需要先修改对外名称。</p><div className="table-scroll"><table><thead><tr><th>将创建的对外名称</th></tr></thead><tbody>{rows.filter(r=>active(r)&&originalName(r)).map(r=><tr key={r.key}><td>{r.publicName}</td></tr>)}</tbody></table></div></div><div className="dialog-footer"><button className="button" onClick={()=>{setNameReview(false);setOnlyOriginalNames(true);setOnlySelected(false);setQuery('');}}>返回改名</button><button className="primary" onClick={()=>{setNameReview(false);void save(true);}}>确认保留原名并保存</button></div></Modal>}
      {catalogItems&&channel&&<PriceCatalogSelection channel={channel} draft={current} catalog={catalogItems} group={current.config.channels.find(c=>c.id===channel.id)?.pricing_source?.group??''} onClose={()=>setCatalogItems(null)} onSelect={items=>{addModels(items);setCatalogItems(null);}}/>}
      {discovering && channel && (
        <DiscoveryModal
          channel={channel}
          draft={current}
          credential={credential}
          onClose={() => setDiscovering(false)}
          onError={onError}
          onSelect={(items) => {
            addModels(items);
            setDiscovering(false);
          }}
        />
      )}
    </>
  );
}
