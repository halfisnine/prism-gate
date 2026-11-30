import { useEffect, useRef, useState } from "react";
import { ApiError, get, send } from "./api";
import type { Draft, ModelProbeConfig, ProbeResult, Protocol } from "./contracts";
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
      {result.draft_revision ? `草稿修订 ${result.draft_revision}` : `已发布版本 ${result.config_version ?? "未读取"}`}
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
  modelID: string; credential: string; draft: Draft;
  onClose: () => void; onError: (error: unknown) => void;
}) {
  const [source, setSource] = useState<"draft" | "published">("draft"),
    [config, setConfig] = useState<ModelProbeConfig | null>(null),
    [protocol, setProtocol] = useState<Protocol>("openai_chat"),
    [prompt, setPrompt] = useState("请简短回复：测试成功"),
    [maximum, setMaximum] = useState(64),
    [result, setResult] = useState<ProbeResult | null>(null),
    [busy, setBusy] = useState(false), [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setConfig(null); setResult(null); setError("");
    get<ModelProbeConfig>(`models/${p.modelID}/test-config?config_source=${source}`, p.credential)
      .then(c => { if (live) { setConfig(c); setProtocol(c.protocols[0]); } })
      .catch(e => { if (live) { setError(e.message); p.onError(e); } });
    return () => { live = false; };
  }, [p.modelID, p.credential, source]);
  const changed = () => setResult(null);
  async function run() {
    if (!config) return;
    setBusy(true); setError(""); setResult(null);
    try {
      setResult(await send<ProbeResult>(`models/${p.modelID}/probe`, p.credential, "POST", {
        config_source: source,
        ...(source === "draft" ? { expected_draft_revision: config.draft_revision } : { expected_active_version: config.config_version }),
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
      <label>测试配置
        <select aria-label="测试配置" value={source} disabled={busy} onChange={e => setSource(e.target.value as "draft" | "published")}>
          <option value="draft">草稿测试（已保存，未发布）</option>
          <option value="published">已发布测试（当前正式版本）</option>
        </select>
      </label>
      <p className="hint">{source === "draft"
        ? "使用已保存草稿的渠道、目标及路由策略，按当前启用的Key测试；不会发布配置或改变实际Key启停状态，欠费换Key和故障切换仅作用于本次测试。尚未保存的修改不参与测试。"
        : "测试使用已发布配置，未发布的修改不会生效。按正式路由选择渠道和 Key；明确欠费会停用对应 Key，并按模型策略重试或故障切换。"}</p>
      {config && <>
        <p>{source === "draft" ? `当前草稿修订：${config.draft_revision}` : `当前已发布版本：${config.config_version}`}</p>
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
      {!config && !error && <p>正在读取{source === "draft" ? "已保存草稿" : "已发布配置"}…</p>}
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
