import { useEffect, useRef, useState } from "react";
import { ApiError, get } from "./api";
import { ProbeChat } from "./probe-chat";
import type { Draft, ModelWrite, ModelProbeConfig, ProbeResult, Protocol } from "./contracts";
import { Modal } from "./ui";
import { LogDrawer } from "./logs";

const names: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat", openai_responses: "Responses",
  anthropic_messages: "Claude Messages", gemini: "Gemini",
};
export function ProbeLogButton({requestID, credential, draft, onError}: {
  requestID:string; credential:string; draft:Draft; onError:(e:unknown)=>void;
}) {
  const [detail, setDetail] = useState(false), [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const live = useRef(true);
  useEffect(() => { live.current = true; return () => { live.current = false; }; }, []);
  async function openLog() {
    setBusy(true); setError("");
    try {
      // The bounded asynchronous log writer may not have flushed yet.
      for (let i = 0; i < 20 && live.current; i++) {
        try {
          await get(`logs/${requestID}`, credential);
          if (live.current) setDetail(true);
          return;
        } catch (e) {
          if (!(e instanceof ApiError) || e.status !== 404) throw e;
          await new Promise(resolve => setTimeout(resolve, 150));
        }
      }
      throw new Error("日志尚未刷盘或存在采集缺口，请稍后到请求日志中按请求 ID 查询。");
    } catch (e) {
      if (live.current) { setError(e instanceof Error ? e.message : "日志读取失败"); onError(e); }
    } finally {
      if (live.current) setBusy(false);
    }
  }
  return <>
    <button className="button" disabled={busy || !requestID} onClick={() => void openLog()}>{busy ? "读取日志中…" : "查看请求详情"}</button>
    {error && <p role="alert" className="error">{error}</p>}
    {detail && <LogDrawer credential={credential} draft={draft} id={requestID} onClose={()=>setDetail(false)} refreshToken={0}
      onUnauthorized={()=>onError(new ApiError(401,"管理员凭证已失效。"))}/>}
  </>;
}
export function TestResult({ result, credential, draft, onError, compact }: {
  compact?: boolean;
  result: ProbeResult; credential: string; draft: Draft;
  onError: (error: unknown) => void;
}) {
  const channelName = draft.config.channels.find(channel => channel.id === result.channel_id)?.name;
  const keyName = draft.config.keys.find(key => key.id === result.key_id)?.name;
  return <section aria-label="拨测结果" className="management-test-result">
    <strong>{result.success ? "拨测成功" : "拨测失败"}</strong>
    {result.stream && <span className="hint"> · 流式 · 首内容 {result.first_content_ms == null ? "未知" : `${result.first_content_ms}ms`}</span>}
    <p>HTTP {result.status || "未收到响应"} · {result.duration_ms}ms · {result.category}</p>
    <p className="probe-usage">{compact && <span>{result.target_name || "未选定模型"} · </span>}输入 / 输出 Token：{result.usage.input ?? "未知"} / {result.usage.output ?? "未知"} · 缓存读 / 写：{result.usage.cache_read ?? "未知"} / {result.usage.cache_write ?? "未知"}</p>
    {result.warning && <p className="hint" role="status">{result.warning}</p>}
    {!result.success && result.error_body && <pre className="log-code">{result.error_body}</pre>}
    <details className="probe-diagnostics"><summary>本轮诊断</summary>
    <p className="hint">
      {result.test_config_source === "editing" ? `本次编辑 · 基于 v${result.test_base_version}` : result.draft_revision ? `草稿修订 ${result.draft_revision}` : `生效配置 v${result.config_version ?? "未读取"}`}
      {" "}· 实际调用 {result.attempts} 次
    </p>
    <p className="test-route">渠道：<span title={result.channel_id}>{channelName || result.channel_id || "未选定"}</span> · 下游模型：{result.target_name || "未选定"} · Key：<span title={result.key_id}>{keyName || result.key_id || "未选定"}</span></p>
    {!compact && result.text && <><h4>实际回答</h4><pre className="log-code test-answer">{result.text}</pre></>}
    <details><summary>原始响应</summary>
      <pre className="log-code">{result.response_body || result.error_body || "未收到响应正文"}</pre>
    </details>
    {result.truncated && <p className="hint">响应超出 32 KiB 展示限制，内容已截断。</p>}
    <p className="hint">测试已提交请求日志，保留 {draft.config.settings.request_log_retention_days ?? 7} 天，不计入业务统计；异步采集可能有缺口。请求 ID：{result.request_id}</p>
    </details>
    <ProbeLogButton requestID={result.request_id} credential={credential} draft={draft} onError={onError}/>
  </section>;
}
export function ModelTestModal(p: {
  modelID: string; credential: string; draft: Draft; candidate?: ModelWrite;
  onClose: () => void; onError: (error: unknown) => void;
}) {
  const source = p.candidate ? "editing" : "published";
 const
    [config, setConfig] = useState<ModelProbeConfig | null>(null),
    [protocol, setProtocol] = useState<Protocol>("openai_chat"),
    [busy, setBusy] = useState(false), [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setConfig(null); setError("");
    if(p.candidate){
      setConfig({config_source:"editing",model_id:p.modelID,public_name:p.candidate.public_name,protocols:p.candidate.protocols,config_version:p.draft.revision,timeout_seconds:900});setProtocol(p.candidate.protocols[0]);return () => {live=false;};
    }
    get<ModelProbeConfig>(`models/${p.modelID}/test-config?config_source=${source}`, p.credential)
      .then(c => { if (live) { setConfig(c); setProtocol(c.protocols[0]); } })
      .catch(e => { if (live) { setError(e.message); p.onError(e); } });
    return () => { live = false; };
  }, [p.modelID, p.credential, source, p.candidate]);
  return <Modal title="对外模型测试" subtitle={config?.public_name}
    className="management-test-modal" onClose={p.onClose}>
    <div className="dialog-body">
      <strong>{p.candidate ? "测试本次编辑内容" : "测试当前生效配置"}</strong>
      <p className="hint">{p.candidate
        ? "使用本次表单的模型名、渠道、目标、报价和路由预算；不保存配置，不改变实际Key启停状态，不写Responses会话。欠费重试和切换仅作用于本次测试。"
        : "按当前生效配置选择渠道和Key；明确欠费会停用未开启“禁止自动停用”的对应Key，并按模型策略重试或故障切换。"}</p>
      {config && <>
        <p>{p.candidate ? `基于生效配置 v${config.config_version}` : `当前生效配置 v${config.config_version}`}</p>
        <label>协议
          <select aria-label="测试协议" disabled={busy} value={protocol}
            onChange={e => setProtocol(e.target.value as Protocol)}>
            {config.protocols.map(value => <option key={value} value={value}>{names[value]}</option>)}
          </select>
        </label>
      </>}
      {!config && !error && <p>正在读取当前生效配置…</p>}
      {error && <div role="alert" className="error">{error}</div>}
      {config && <ProbeChat key={`${p.modelID}/${protocol}/${source}`} path={`models/${p.modelID}/probe`}
        payload={{config_source:source, expected_active_version:config.config_version, ...(p.candidate ? {candidate:p.candidate} : {}), protocol}}
        credential={p.credential} draft={p.draft} timeoutMS={(config.timeout_seconds+5)*1000}
        actionLabel="开始测试" onBusy={setBusy} onError={p.onError} />}
    </div>
    <div className="dialog-footer"><button className="button" onClick={p.onClose}>关闭</button></div>
  </Modal>;
}
