import { useEffect, useRef, useState } from "react";
import { ApiError, get, send } from "./api";
import type { Draft, ModelWrite, ModelProbeConfig, ProbeResult, Protocol } from "./contracts";
import { Modal } from "./ui";
import { LogDrawer } from "./logs";

const names: Record<Protocol, string> = {
  openai_chat: "OpenAI Chat", openai_responses: "Responses",
  anthropic_messages: "Claude Messages", gemini: "Gemini",
};
export function TestInputs(p: {
  prompt: string; maximum: number; busy: boolean;
  onPrompt: (value: string) => void; onMaximum: (value: number) => void;
}) {
  return <>
    <label className="test-prompt-label">测试内容
      <textarea aria-label="测试内容" rows={3} value={p.prompt}
        disabled={p.busy} onChange={e => p.onPrompt(e.target.value)} />
    </label>
    <label>最大输出 Token
      <input aria-label="最大输出 Token" type="number" min={16} max={512}
        value={p.maximum} disabled={p.busy}
        onChange={e => p.onMaximum(Number(e.target.value))} />
    </label>
    <p className="hint">单轮文本 · 非流式 · 输入最多 4096 字节，输出 16–512 Token。只在点击开始后实际调用，可能消耗服务商额度。</p>
  </>;
}
export function TestResult({ result, credential, draft, onError }: {
  result: ProbeResult; credential: string; draft: Draft;
  onError: (error: unknown) => void;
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
          await get(`logs/${result.request_id}`, credential);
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
  const channelName = draft.config.channels.find(channel => channel.id === result.channel_id)?.name;
  const keyName = draft.config.keys.find(key => key.id === result.key_id)?.name;
  return <section aria-label="拨测结果" className="management-test-result">
    <strong>{result.success ? "拨测成功" : "拨测失败"}</strong>
    <p>HTTP {result.status || "未收到响应"} · {result.duration_ms}ms · {result.category}</p>
    <p className="hint">
      {result.test_config_source === "editing" ? `本次编辑 · 基于 v${result.test_base_version}` : result.draft_revision ? `草稿修订 ${result.draft_revision}` : `生效配置 v${result.config_version ?? "未读取"}`}
      {" "}· 实际调用 {result.attempts} 次
    </p>
    <p className="test-route">渠道：<span title={result.channel_id}>{channelName || result.channel_id || "未选定"}</span> · 下游模型：{result.target_name || "未选定"} · Key：<span title={result.key_id}>{keyName || result.key_id || "未选定"}</span></p>
    <p>输入 / 输出 Token：{result.usage.input ?? "未知"} / {result.usage.output ?? "未知"} · 缓存读 / 写：{result.usage.cache_read ?? "未知"} / {result.usage.cache_write ?? "未知"}</p>
    {result.warning && <p className="hint" role="status">{result.warning}</p>}
    {result.text && <><h4>实际回答</h4><pre className="log-code test-answer">{result.text}</pre></>}
    {!result.success && result.error_body && <pre className="log-code">{result.error_body}</pre>}
    <details><summary>原始响应</summary>
      <pre className="log-code">{result.response_body || result.error_body || "未收到响应正文"}</pre>
    </details>
    {result.truncated && <p className="hint">响应超出 32 KiB 展示限制，内容已截断。</p>}
    <p className="hint">测试已提交请求日志，保留 7 天，不计入业务统计；异步采集可能有缺口。请求 ID：{result.request_id}</p>
    <button className="button" disabled={busy || !result.request_id} onClick={() => void openLog()}>
      {busy ? "读取日志中…" : "查看请求详情"}
    </button>
    {error && <p role="alert" className="error">{error}</p>}
    {detail && <LogDrawer credential={credential} draft={draft} id={result.request_id}
      onClose={() => setDetail(false)} refreshToken={0}
      onUnauthorized={() => onError(new ApiError(401, "管理员凭证已失效。"))} />}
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
    [prompt, setPrompt] = useState("请简短回复：测试成功"),
    [maximum, setMaximum] = useState(64),
    [result, setResult] = useState<ProbeResult | null>(null),
    [busy, setBusy] = useState(false), [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setConfig(null); setResult(null); setError("");
    if(p.candidate){
      setConfig({config_source:"editing",model_id:p.modelID,public_name:p.candidate.public_name,protocols:p.candidate.protocols,config_version:p.draft.revision,timeout_seconds:900});setProtocol(p.candidate.protocols[0]);return () => {live=false;};
    }
    get<ModelProbeConfig>(`models/${p.modelID}/test-config?config_source=${source}`, p.credential)
      .then(c => { if (live) { setConfig(c); setProtocol(c.protocols[0]); } })
      .catch(e => { if (live) { setError(e.message); p.onError(e); } });
    return () => { live = false; };
  }, [p.modelID, p.credential, source, p.candidate]);
  const changed = () => setResult(null);
  async function run() {
    if (!config) return;
    setBusy(true); setError(""); setResult(null);
    try {
      setResult(await send<ProbeResult>(`models/${p.modelID}/probe`, p.credential, "POST", {
        config_source: source,
        expected_active_version: config.config_version,
        ...(p.candidate ? {candidate:p.candidate} : {}),
        protocol, prompt, max_output_tokens: maximum,
      }, (config.timeout_seconds + 5) * 1000));
    } catch (e) {
      setError(e instanceof ApiError && e.status === 409 ? "所选配置已变化，请关闭并重新打开测试。" : e instanceof Error ? e.message : "测试失败");
      p.onError(e);
    } finally { setBusy(false); }
  }
  return <Modal title="对外模型测试" subtitle={config?.public_name}
    className="management-test-modal" onClose={() => { if (!busy) p.onClose(); }}>
    <div className="dialog-body">
      <strong>{p.candidate ? "测试本次编辑内容" : "测试当前生效配置"}</strong>
      <p className="hint">{p.candidate
        ? "使用本次表单的模型名、渠道、目标、报价和路由预算；不保存配置，不改变实际Key启停状态，不写Responses会话。欠费重试和切换仅作用于本次测试。"
        : "按当前生效配置选择渠道和Key；明确欠费会停用对应Key，并按模型策略重试或故障切换。"}</p>
      {config && <>
        <p>{p.candidate ? `基于生效配置 v${config.config_version}` : `当前生效配置 v${config.config_version}`}</p>
        <label>协议
          <select aria-label="测试协议" disabled={busy} value={protocol}
            onChange={e => { setProtocol(e.target.value as Protocol); changed(); }}>
            {config.protocols.map(value => <option key={value} value={value}>{names[value]}</option>)}
          </select>
        </label>
        <TestInputs prompt={prompt} maximum={maximum} busy={busy}
          onPrompt={value => { setPrompt(value); changed(); }}
          onMaximum={value => { setMaximum(value); changed(); }} />
      </>}
      {!config && !error && <p>正在读取当前生效配置…</p>}
      {error && <div role="alert" className="error">{error}</div>}
      {result && <TestResult key={result.request_id} result={result}
        credential={p.credential} draft={p.draft} onError={p.onError} />}
    </div>
    <div className="dialog-footer">
      <button className="button" disabled={busy} onClick={p.onClose}>关闭</button>
      <button className="primary" disabled={busy || !config || !prompt.trim() || maximum < 16 || maximum > 512}
        onClick={() => void run()}>{busy ? "测试中…" : "开始测试"}</button>
    </div>
  </Modal>;
}
