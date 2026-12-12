import { useEffect, useRef, useState } from "react";
import type {
  BatchQuoteBasis,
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
import { modelBindings } from "./model-bindings";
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

  modelID?: string;
  reported?: Protocol[];
};
type GroupEdit = {price:FormalQuote;applyPrice:boolean;quoteBasis?:BatchQuoteBasis;billingType:"request"|"token";multiplier:string};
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
    [find, setFind] = useState(""),
    [replacement, setReplacement] = useState(""),
    [manual, setManual] = useState(""),
    [query, setQuery] = useState(""),
    [onlySelected, setOnlySelected] = useState(false),
    [billing, setBilling] = useState<"request" | "token">("request"),
    [multiplier, setMultiplier] = useState("1"),
    [addReference, setAddReference] = useState(false),
    [protocols, setProtocols] = useState<Protocol[]>(channel?.protocols ?? []),
    [discovering, setDiscovering] = useState(false),
    [result, setResult] = useState<MappingBatchResult | null>(null),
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
  const groupLeaderByKey=new Map<string,Row>();
  for(const r of rows){const key=channel?r.publicName:r.modelID!,old=groupLeaderByKey.get(key);if(!old||!active(old)&&active(r))groupLeaderByKey.set(key,r);}
  const activeGroupLeaders=[...groupLeaderByKey.values()].filter(active);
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
    setDirty(true);
    setNotice("");
  }
  function changeRule(
    nextFind: string,
    nextReplacement: string,
    force = false,
  ) {
    invalidate();
    setFind(nextFind);
    setReplacement(nextReplacement);
    setRows((prev) =>
      prev.map((r) => {
        if (r.manual && !force) return r;
        const name = nextFind
          ? r.name.split(nextFind).join(nextReplacement)
          : r.name;
        return {
          ...r,
          publicName: name,
          manual: false,
          addReference:savedReference(name,r.name)?.enabled??r.addReference,
          referenceWeight:savedReference(name,r.name)?.weight??r.referenceWeight,
          action: r.action==="skip"?"skip":"create",
          selected: nextFind ? r.name.includes(nextFind) : false,
        };
      }),
    );
  }
  function addModels(items: DiscoveredModel[]) {
    if (!channel) return;
    invalidate();
    setRows((prev) => {
      const out = [...prev];
      for (const m of items) {
        if (out.some((r) => r.name === m.name)) continue;
        const name = find ? m.name.split(find).join(replacement) : m.name;
        const allowed =
          m.reported_capabilities && m.protocols.length
            ? protocols.filter((p) => m.protocols.includes(p))
            : protocols;
        out.push({
          key: m.name,
          name: m.name,
          publicName: name,
          manual: false,
          selected: !!find && m.name.includes(find),
          action: "create",
          protocols: allowed,
          reported: m.reported_capabilities ? m.protocols : undefined,
          addReference: savedReference(name,m.name)?.enabled??addReference,
          referenceWeight: savedReference(name,m.name)?.weight??"1",
        });
      }
      return out;
    });
  }
  function changeRow(key: string, patch: Partial<Row>, structural = true) {
    if (structural) invalidate();
    else setDirty(true);
    setRows((prev) =>
      prev.map((r) => (r.key === key ? { ...r, ...patch } : r)),
    );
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
  function groupFor(r:Row):GroupEdit{
    const stored=groupEdits[groupKey(r)];if(stored)return stored;
    const m=modelFor(r);return {price:originalQuote(r),applyPrice:false,billingType:m?.reference_pricing?.billing_type??billing,multiplier:m?.reference_pricing?.multiplier??(m?"1":multiplier)};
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
  function candidateTargets(r:Row){
    const m=modelFor(r),targets=m?modelBindings(m).flatMap(b=>b.routes.map(t=>({channel_id:b.channel_id,downstream_name:t.downstream_name,enabled:m.reference_pricing?.targets.find(v=>v.association_id===b.association_id&&v.target_id===t.target_route_id)?.enabled??false,weight:m.reference_pricing?.targets.find(v=>v.association_id===b.association_id&&v.target_id===t.target_route_id)?.weight??"1"}))):[];
    if(channel)for(const row of rows.filter(row=>active(row)&&groupKey(row)===groupKey(r))){const next={channel_id:channel.id,downstream_name:row.name,enabled:row.addReference,weight:row.referenceWeight},i=targets.findIndex(t=>t.channel_id===channel.id&&t.downstream_name===row.name);if(i<0)targets.push(next);else targets[i]=next;}
    return targets;
  }
  function setGroups(changes:[Row,GroupEdit][]){setGroupEdits(prev=>({...prev,...Object.fromEntries(changes.map(([r,g])=>[groupKey(r),g]))}));}
  function editQuote(r:Row,price:FormalQuote,clearReference=false){
    setError("");if(clearReference)invalidate();else setDirty(true);
    const old=oldPrice(r),unchanged=old?.currency==="CNY"&&!quoteError(price,false)&&sameQuote(price,formalFromPrice(old));
    setGroups([[r,{...groupFor(r),price,applyPrice:!unchanged,...(clearReference||unchanged?{quoteBasis:undefined}:{})}]]);
  }
  function restoreQuote(r:Row){setError("");setDirty(true);setGroups([[r,{...groupFor(r),price:originalQuote(r),applyPrice:false,quoteBasis:undefined}]]);}
  function editGroupRule(r:Row,patch:Partial<GroupEdit>){invalidate();setGroups([[r,{...groupFor(r),...patch}]]);}
  function unifiedRule(field:"billingType"|"multiplier",value:string){invalidate();if(field==="billingType")setBilling(value as "request"|"token");else setMultiplier(value);setGroups(leaders().map(r=>[r,{...groupFor(r),[field]:value}]));}
  function groupSettings():MappingGroup[]{return leaders().map(r=>{const g=groupFor(r);return {public_name:r.publicName,billing_type:g.billingType,multiplier:g.multiplier,...(g.applyPrice?{price:g.price,...(g.quoteBasis?{quote_basis:g.quoteBasis}:{})}:{})};});}
  function mappingRequest(previewResult = result): MappingBatchRequest {
    return {
      draft_revision: current.revision,
      channel_id: channel!.id,
      find_text: find,
      replace_text: replacement,
      billing_type: billing,
      multiplier,
      groups:groupSettings(),
      rows: rows.map(r=>({downstream_name:r.name,public_name:r.publicName,action:r.selected?actionFor(r):"skip",protocols:r.protocols,add_reference:false,...(active(r)?{reference_enabled:r.addReference,reference_weight:r.referenceWeight}:{})})),
      ...(previewResult
        ? { snapshots: previewResult.snapshots, preview_token: previewResult.preview_token }
        : {}),
    };
  }
  function formalRequest(previewResult = result) {
    return {
      draft_revision: current.revision,
      rows: rows.map(r=>{const g=groupFor(r);return {model_id:r.modelID!,selected:r.selected,...(r.selected?{billing_type:g.billingType,multiplier:g.multiplier,...(g.applyPrice?{price:g.price,...(g.quoteBasis?{quote_basis:g.quoteBasis}:{})}:{})}:{})};}),
      ...(previewResult
        ? { snapshots: previewResult.snapshots, preview_token: previewResult.preview_token }
        : {}),
    };
  }
  async function preview(refresh = false, acknowledgeBasis = true) {
    setBusy(true);
    setError("");
    const task = ++seq.current;
    setResult(null); setSnapshotTimes([]); setBasisConflict(false);
    try {
      if (rows.length === 0 || rows.filter(r=>r.selected&&(!channel||r.action!=="skip")).length > 200)
        throw new Error("每批最多操作200个已选模型；可以从更多候选中筛选并分批处理。");
      if (channel && !find)
        throw new Error("请填写查找文本，可以在名字任意位置替换。");
      if (refresh) {
        const ids = new Set<string>();
        if(channel)ids.add(channel.id);
        for(const row of leaders()){
          const m=modelFor(row);if(!m)continue;
          for(const t of m.reference_pricing?.targets??[]){
            const b=modelBindings(m).find(b=>b.association_id===t.association_id),target=b?.routes.find(r=>r.target_route_id===t.target_id);
            const edited=b?.channel_id===channel?.id?rows.find(r=>active(r)&&r.publicName===row.publicName&&r.name===target?.downstream_name):undefined;
            if(b&&(edited?edited.addReference&&Number(edited.referenceWeight)>0:t.enabled&&Number(t.weight)>0))ids.add(b.channel_id);
          }
        }
        for (const id of ids) {
          const ch = current.config.channels.find((c) => c.id === id);
          if (ch?.pricing_source?.mode === "remote")
            await send(
              `channels/${id}/pricing-snapshots`,
              credential,
              "POST",
              { draft_revision: current.revision },
              35000,
            );
        }
      }
      const out = await send<MappingBatchResult>(
        channel
          ? "models/batch-mapping/preview"
          : "prices/reference-batch/preview",
        credential,
        "POST",
        channel ? mappingRequest() : formalRequest(),
        35000,
      );
      if (task === seq.current) {
        setResult(out);
        // Calculation alone preserves the basis of any previously adopted quote.
        void acknowledgeBasis;
        const times = await Promise.allSettled(Object.keys(out.snapshots ?? {}).map(async id => {
          const snap = await get<PricingResult>(`channels/${id}/pricing-snapshots`, credential);
          // A concurrently replaced snapshot cannot be presented as the calculation's source.
          if (snap.token !== out.snapshots[id]) return "价格快照已变化，请重新计算";
          return `${current.config.channels.find(c => c.id === id)?.name ?? id}：${snap.fetched_at}`;
        }));
        if (task === seq.current) {
          setSnapshotTimes(times.map(t => t.status === "fulfilled" ? t.value : "快照时间暂不可读取"));
          setNotice("预览完成。参考结果不会自动填入或覆盖正式报价。");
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
  async function save() {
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
      setCurrent(d); setResult(null); setSnapshotTimes([]); setBasisConflict(false);
      // After a reported source conflict the refresh action explicitly acknowledges
      // revalidation against the latest basis; ordinary refreshes retain provenance.
      // Refresh does not discard adopted source protection.
      await onSaved(d);
      setNotice("已刷新生效配置，手工名字、金额和选择已保留；请核对后保存，将自动重新校验。");
    } catch (e) { setError(errorText(e)); onError(e); }
    finally { setBusy(false); }
  }
  async function adoptSelected() {
    // Selection/action changes invalidate the preview. Recalculate the current
    // operation scope from saved snapshots instead of requiring another click.
    const calculated = result ?? await preview(false, false);
    if (!calculated) return;
    const eligible=leaders().filter(r=>{const item=calculated.items[rows.indexOf(r)],group=calculated.groups.find(g=>g.public_name===r.publicName);return !item?.error&&item?.suggested&&item.suggested.billing_type===rowQuote(r).billing_type&&!quoteError(item.suggested,false)&&!group?.error&&!group?.warning;});
    if(!eligible.length){setNotice("所选模型组没有同计费方式的完整有效建议，请重新计算或直接手填正式报价。");return;}
    const overwrite=eligible.filter(r=>groupFor(r).applyPrice).length;
    if(overwrite&&!window.confirm(`采用建议价将覆盖${overwrite}个模型组已编辑的正式报价，是否继续？`))return;
    setDirty(true);setGroups(eligible.map(r=>{const resultGroup=calculated.groups.find(g=>g.public_name===r.publicName);return [r,{...groupFor(r),price:{...calculated.items[rows.indexOf(r)].suggested!,free_confirmed:false},applyPrice:true,quoteBasis:resultGroup?.basis??undefined}];}));
    setNotice(`已采用${eligible.length}个模型组建议价；可继续修改，保存后才生效。同组跳过行不提交目标改动，共用正式报价仍可能随其他操作行更新。`);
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
  const groupBillingValues=[...new Set(leaders().map(r=>groupFor(r).billingType))],groupMultiplierValues=[...new Set(leaders().map(r=>groupFor(r).multiplier))];
  const visible = rows
    .map((r, i) => ({ r, i }))
    .filter(({ r }) =>
      (!onlySelected || r.selected) &&
      (r.name + " " + r.publicName).toLowerCase().includes(query.toLowerCase()),
    );
  const replacementMatches = find ? rows.filter((r) => r.name.includes(find)) : [];
  const replacementExample = replacementMatches.find((r) => r.selected) ?? replacementMatches[0];
  return (
    <>
      <Modal
        title={channel ? "批量文本替换映射与定价" : "批量参考定价与正式报价"}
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
                  disabled={busy}
                  onClick={async () => {
                    try {
                      const snap = await get<PricingResult>(
                        `channels/${channel.id}/pricing-snapshots`,
                        credential,
                      );
                      addModels(
                        snap.items.map((p) => ({
                          name: p.model_name,
                          protocols: p.protocols,
                          reported_capabilities: p.protocols.length > 0,
                        })),
                      );
                      setNotice(
                        "已从价格目录添加候选，请核对实际调用权限。价格目录不能证明模型可调用。",
                      );
                    } catch (e) {
                      setError(errorText(e));
                      onError(e);
                    }
                  }}
                >
                  从价格快照添加候选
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
              <div className="form-grid batch-inline-fields batch-replacement-toolbar">
                <label>
                  查找文本
                  <input
                    aria-label="批量查找文本"
                    disabled={busy}
                    value={find}
                    onChange={(e) => changeRule(e.target.value, replacement)}
                  />
                </label>
                <label>
                  替换为
                  <input
                    aria-label="批量替换文本"
                    disabled={busy}
                    value={replacement}
                    onChange={(e) => changeRule(find, e.target.value)}
                  />
                </label>
                <button
                  className="button"
                  disabled={busy}
                  onClick={() => {
                    if (
                      rows.some((r) => r.manual) &&
                      !window.confirm(
                        "重新应用文本替换将覆盖手工修改的对外名字，是否继续？",
                      )
                    )
                      return;
                    changeRule(find, replacement, true);
                  }}
                >
                  重新应用文本替换
                </button>
              </div>
              <div className="batch-name-preview" role="status" aria-label="名称替换预览">
                <span>名称预览{find && ` · 匹配 ${replacementMatches.length} 项`}</span>
                {replacementExample ? (
                  <div className="batch-name-pair">
                    <span>{replacementExample.name}</span>
                    <span aria-hidden="true">→</span>
                    <strong>{replacementExample.publicName || "（名称为空，请调整）"}</strong>
                    {replacementExample.manual && <small>手工保留</small>}
                  </div>
                ) : <span className="hint">
                  {!rows.length ? "添加候选后显示修改后的名称" : !find ? "填写查找文本后显示修改后的名称" : "没有匹配的候选名称"}
                </span>}
              </div>
              <div className="form-grid batch-inline-fields batch-defaults-toolbar">
                <label>
                  参考计费类型
                  <select
                    aria-label="批量参考计费类型"
                    disabled={busy}
                    value={groupBillingValues.length>1?"":groupBillingValues[0]??billing}
                    onChange={e=>unifiedRule("billingType",e.target.value)}
                  >
                    {groupBillingValues.length>1&&<option value="">多个值</option>}
                    <option value="request">按次</option>
                    <option value="token">按量</option>
                  </select>
                </label>
                <label>
                  建议系数
                  <input
                    aria-label="批量建议系数"
                    disabled={busy}
                    value={groupMultiplierValues.length>1?"":groupMultiplierValues[0]??multiplier}
                    placeholder="多个值" inputMode="decimal"
                    onChange={e=>unifiedRule("multiplier",e.target.value)}
                  />
                </label>
                <div className="batch-protocol-template">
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
                </div>
              </div>
            </>
          )}
          {!channel&&<div className="form-grid batch-inline-fields batch-defaults-toolbar">
            <label>参考计费类型<select aria-label="批量参考计费类型" disabled={busy} value={groupBillingValues.length>1?"":groupBillingValues[0]??billing} onChange={e=>unifiedRule("billingType",e.target.value)}>{groupBillingValues.length>1&&<option value="">多个值</option>}<option value="request">按次</option><option value="token">按量</option></select></label>
            <label>建议系数<input aria-label="批量建议系数" disabled={busy} value={groupMultiplierValues.length>1?"":groupMultiplierValues[0]??multiplier} placeholder="多个值" onChange={e=>unifiedRule("multiplier",e.target.value)}/></label>
          </div>}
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
            {channel && (
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  checked={addReference}
                  disabled={busy}
                  onChange={(e) => {
                    invalidate();
                    setAddReference(e.target.checked);
                    setRows(
                      rows.map((r) => ({
                        ...r,
                        ...(active(r)?{addReference:e.target.checked,referenceWeight:"1"}:{}),
                      })),
                    );
                  }}
                />
                统一设置已选目标参与参考（权重1）
              </label>
            )}
            <button
              className="button"
              disabled={busy}
              onClick={() => void refreshConfig()}
            >
              刷新配置并保留输入
            </button>
          </div>
          </div>
          <div className="reference-toolbar batch-price-toolbar">
            <button
              className="button"
              disabled={busy || !operationCount}
              onClick={() => void preview(true)}
            >
              拉取最新价格并计算
            </button>
            <button
              className="button"
              disabled={busy || !operationCount}
              onClick={() => void preview(false)}
            >
              使用已有快照计算
            </button>
            <button
              className="button"
              disabled={busy || !operationCount}
              title="仅采用已选且非跳过行的有效建议价；需要时自动使用已有快照计算"
              onClick={() => void adoptSelected()}
            >
              采用选中行建议价
            </button>
            <button className="button" disabled={busy || !operationCount} onClick={() => setBatchOpen(v => !v)}>批量设置</button>
          </div>
          {result && snapshotTimes.length > 0 && <p className="hint batch-snapshot-times">参考快照（非实时）：{snapshotTimes.join("；")}</p>}
          {batchOpen && <div className="batch-settings" aria-label="批量价格设置">
            <label>设置范围<select aria-label="批量价格操作" value={batchMode} disabled={busy} onChange={e => setBatchMode(e.target.value)}>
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
            </p>
            <label className="checkbox-label">
              <input type="checkbox" checked={onlySelected}
                onChange={(e) => setOnlySelected(e.target.checked)} />
              仅看已选
            </label>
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
                    <th>参与参考</th><th>价格权重</th>
                  </>}
                  {channel && <th>目标来源价</th>}
                  <th>当前正式价</th>
                  <th>参考 / 建议价</th>
                  <th>计费方式</th><th>正式报价</th>
                  <th>状态</th>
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
                    source=channel ? result?.groups.find(g=>g.public_name===r.publicName)?.items.find(t=>t.channel_id===channel.id&&t.downstream_name===r.name)?.price : null;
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
                            <input
                              aria-label={`批量对外名字${i + 1}`}
                              disabled={busy}
                              value={r.publicName}
                              onChange={(e) => {
                                const name = e.target.value;
                                changeRow(r.key, {
                                  publicName: name,
                                  manual: true,
                                  action:"create",
                                  addReference:savedReference(name,r.name)?.enabled??addReference,referenceWeight:savedReference(name,r.name)?.weight??"1",
                                });
                              }}
                            />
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
                              <option value="skip">跳过（本批不处理）</option>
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
                          <td className="batch-reference-cell">
                            <label className="checkbox-label" title="设置本行目标是否参与完整模型的参考计算">
                              <input
                                type="checkbox"
                                aria-label={`目标参与参考${i+1}`}
                                checked={r.addReference}
                                disabled={busy || !r.selected || r.action === "skip"}
                                onChange={(e) => changeRow(r.key, { addReference: e.target.checked })}
                              />
                            </label>
                          </td>
                          <td className="batch-weight-cell"><input aria-label={`目标价格权重${i+1}`} inputMode="decimal" disabled={disabled} value={r.referenceWeight} onChange={e=>changeRow(r.key,{referenceWeight:e.target.value})}/></td>
                        </>}
                        {channel && <td className="batch-source-price">{source ? <QuoteValues quote={source}/> : "待计算"}</td>}
                        <td className="batch-current-price">
                          {savedPrice
                            ? <QuoteValues quote={formalFromPrice(savedPrice)} currency={priceCurrencyLabel(savedPrice)}/>
                            : "未定价"}
                        </td>
                        <td>
                          {item ? (
                            <>
                              <small className="batch-quote-comparison">参考：<QuoteValues quote={item.reference}/></small>
                              <small className="batch-quote-comparison">建议：<QuoteValues quote={item.suggested}/></small>
                            </>
                          ) : (
                            "待预览"
                          )}
                        </td>
                        <td className="batch-billing-cell">
                          {isLeader?<BillingSelect value={price} disabled={disabled} onChange={p => editQuote(r, p, true)}/>:<span>共用模型组报价</span>}
                        </td>
                        <td className="batch-write-price-cell" id={`batch-price-${i}`}>
                          {isLeader?<section className="batch-price-editor" aria-label={`正式报价：${r.publicName}`}>
                            <BatchPriceFields value={price} disabled={disabled} onChange={p => editQuote(r, p)}/>
                            <button className="button" disabled={disabled || !group.applyPrice} onClick={() => restoreQuote(r)}>
                              {savedPrice ? "恢复原价" : "清空报价"}
                            </button>
                          </section>:<span title="同一个对外模型只有一份正式报价，在该模型首个实际操作行编辑">{active(r)?"在同组首个操作行编辑":"本行不提交 · 共用模型报价"}</span>}
                        </td>
                        <td>
                          {group.applyPrice && <small>{active(r) ? "待保存报价" : "已编辑（本批不保存）"}</small>}
                          {priceError && <small className="error">{priceError}</small>}
                          {item?.error ? (
                            <span className="error">{item.error}</span>
                          ) : (
                            (item?.reference_status ?? "待预览")
                          )}
                          {channel && item && (
                            <small>{item.replacements}处文本匹配</small>
                          )}
                        </td>
                      </tr>
                  );
                })}
              </tbody>
            </table>
            {visible.length === 0 && <p className="batch-empty">
              {rows.length === 0 ? "请先从渠道发现、价格快照或手工输入添加候选模型。" : "没有符合当前筛选的模型；可清空搜索或关闭“仅看已选”。"}
            </p>}
          </div>
          <details className="batch-group-container"><summary>模型组定价设置（{leaders().length}组）· 展开查看全部渠道目标与系数</summary><div className="batch-model-groups" aria-label="模型组定价设置">{leaders().map(r=>{
            const g=groupFor(r),m=modelFor(r),old=m?.reference_pricing,calculated=result?.groups.find(v=>v.public_name===r.publicName);
            const targets=calculated?.basis?.targets??candidateTargets(r);
            return <details key={groupKey(r)}><summary>{r.publicName} · 模型组 · {calculated?.target_count??targets.length}目标 · 共用一份正式报价</summary>
            <div className="reference-toolbar"><label>参考类型<select aria-label={`模型参考类型 ${r.publicName}`} value={g.billingType} disabled={busy} onChange={e=>editGroupRule(r,{billingType:e.target.value as "request"|"token"})}><option value="request">按次</option><option value="token">按量</option></select></label>
            <label>建议系数<input aria-label={`模型建议系数 ${r.publicName}`} value={g.multiplier} disabled={busy} onChange={e=>editGroupRule(r,{multiplier:e.target.value})}/></label>
            <span>已保存 {old?.billing_type??"未设置"} / {old?.multiplier??"1"} → 待保存 {g.billingType} / {g.multiplier}</span></div>
            <p className="hint">全模型一次计算。跳过或未选行不提交目标改动；已有参考参与项继续计算，共用正式价可随其他操作行更新。完整候选清单需计算后核对。</p>
            <div className="table-scroll"><table><thead><tr><th>渠道</th><th>目标模型</th><th>目标来源价</th><th>参与</th><th>价格权重</th><th>状态</th></tr></thead><tbody>{targets.map(t=>{const item=calculated?.items.find(v=>v.channel_id===t.channel_id&&v.downstream_name===t.downstream_name);return <tr key={JSON.stringify([t.channel_id,t.downstream_name])}><td>{current.config.channels.find(c=>c.id===t.channel_id)?.name??t.channel_id}</td><td title={t.downstream_name}>{t.downstream_name}</td><td>{item?.price?<QuoteValues quote={item.price}/>:"待计算"}</td><td>{t.enabled?"参与":"未参与"}</td><td>{t.weight}</td><td>{item?.status??"待计算"}</td></tr>;})}</tbody></table></div>
            </details>;
          })}</div></details>
          <p className="hint batch-save-hint">
            {channel && "新建＝创建对外模型；追加＝增加尚不存在的映射；修改/权重定价＝更新已有目标的参考配置；跳过＝不提交本行改动。每个模型组只保存一份共用报价。"}
            每批最多操作200个已选模型；筛选不改变已选范围。编辑后的人民币报价随最终保存生效，未编辑保留原价；新模型留空保持未定价。旧USD报价只有输入人民币新价后才更新。
          </p>
          {notice && <p role="status">{notice}</p>}
          {error && (
            <div className="error" role="alert">
              {error}
            </div>
          )}
        </div>
        <div className="dialog-footer">
          <button className="button" disabled={busy} onClick={close}>
            取消
          </button>
          <button
            className="primary"
            disabled={busy || operationCount === 0 || operationCount > 200}
            onClick={() => void save()}
          >
            保存选中映射与正式价
          </button>
        </div>
      </Modal>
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
