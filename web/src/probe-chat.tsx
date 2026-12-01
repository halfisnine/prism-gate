import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, adminUnauthorizedEvent, send } from "./api";
import type { Draft, ProbeMessage, ProbeResult } from "./contracts";
import { TestResult, ProbeLogButton } from "./management-test";

type Delta = { text?: string; reasoning?: string };
type Round = { id: number; user: string; text: string; reasoning: string; requestID?: string; result?: ProbeResult; error?: string; state: "running" | "done" | "stopped" | "error" };

async function streamProbe(path: string, credential: string, payload: unknown, signal: AbortSignal, onDelta: (d: Delta) => void, onBegin:(id:string)=>void): Promise<ProbeResult> {
  const response = await fetch(`/api/admin/live/${path}`, {
    method: "POST", headers: { Authorization: `Bearer ${credential}`, "Content-Type": "application/json" },
    body: JSON.stringify(payload), credentials: "omit", cache: "no-store", signal,
  });
  if (response.status === 401) window.dispatchEvent(new CustomEvent(adminUnauthorizedEvent, { detail: credential }));
  if (!response.ok) {
    const body = await response.json();
    throw new ApiError(response.status, body.error?.fields?.some((f: { field: string }) => f.field === "messages")
      ? "对话已达到长度上限，请点击新对话后重试。" : body.error?.message || "测试请求失败。");
  }
  if (!response.headers.get("Content-Type")?.startsWith("text/event-stream") || !response.body) throw Error("测试接口没有返回流式响应。");
  const reader = response.body.getReader(), decoder = new TextDecoder();
  let buffer = "", result: ProbeResult | undefined;
  function frame(block: string) {
    const lines = block.split("\n"), event = lines.find(l => l.startsWith("event:"))?.slice(6).trim();
    const raw = lines.filter(l => l.startsWith("data:")).map(l => l.slice(5).trimStart()).join("\n");
    if (!raw) return;
    const data = JSON.parse(raw);
    if (event === "delta") onDelta(data);
    if (event === "begin") onBegin(data.request_id);
    if (event === "result") result = data;
  }
  try {
    for (;;) {
      const { value, done } = await reader.read();
      buffer = (buffer + decoder.decode(value, { stream: !done })).replace(/\r\n/g, "\n");
      let end: number;
      while ((end = buffer.indexOf("\n\n")) >= 0) { frame(buffer.slice(0, end)); buffer = buffer.slice(end + 2); }
      if (buffer.length > 512 * 1024) throw Error("测试事件超过展示上限。");
      if (done) break;
    }
    if (!result) throw Error("连接已中断，未收到最终测试结果；已显示的回答可能不完整。");
    return result;
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock(); }
}

// React escapes all source text. Only a small, safe Markdown subset is needed
// for text probes; raw HTML and executable links are never rendered.
function inline(text: string): ReactNode[] {
  return text.split(/(`[^`]+`|\*\*[^*]+\*\*)/g).map((part, i) => part.startsWith("`")
    ? <code key={i}>{part.slice(1, -1)}</code> : part.startsWith("**") ? <strong key={i}>{part.slice(2, -2)}</strong> : part);
}
function Markdown({ text }: { text: string }) {
  const blocks: ReactNode[] = [], lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (line.startsWith("```")) {
      const code: string[] = [];
      while (++i < lines.length && !lines[i].startsWith("```")) code.push(lines[i]);
      blocks.push(<pre key={i}><code>{code.join("\n")}</code></pre>);
    } else if (/^\s*[-*]\s/.test(line)) {
      const items = [line.replace(/^\s*[-*]\s/, "")];
      while (i + 1 < lines.length && /^\s*[-*]\s/.test(lines[i + 1])) items.push(lines[++i].replace(/^\s*[-*]\s/, ""));
      blocks.push(<ul key={i}>{items.map((v, n) => <li key={n}>{inline(v)}</li>)}</ul>);
    } else if (/^#{1,6}\s/.test(line)) blocks.push(<h4 key={i}>{inline(line.replace(/^#{1,6}\s/, ""))}</h4>);
    else blocks.push(<p key={i}>{inline(line) || "\u00a0"}</p>);
  }
  return <>{blocks}</>;
}

export function ProbeChat(p: {
  path: string; payload: Record<string, unknown>; credential: string; draft: Draft; timeoutMS: number;
  actionLabel: string; disabled?: boolean; onBusy: (busy: boolean) => void; onError: (e: unknown) => void;
}) {
  const [rounds, setRounds] = useState<Round[]>([]), [prompt, setPrompt] = useState("请简短回复：测试成功"),
    [maximum, setMaximum] = useState(64), [stream, setStream] = useState(true), [busy, setBusy] = useState(false),
    [error, setError] = useState(""), [copied, setCopied] = useState<number>();
  const active = useRef<AbortController | null>(null), sequence = useRef(0), bottom = useRef<HTMLDivElement>(null),
    scroller = useRef<HTMLDivElement>(null), stick = useRef(true);
  useEffect(() => () => { active.current?.abort(); }, []);
  useEffect(() => { if (stick.current) bottom.current?.scrollIntoView({ block: "nearest" }); }, [rounds]);
  function patch(id: number, change: Partial<Round> | ((r: Round) => Partial<Round>)) {
    setRounds(rows => rows.map(r => r.id === id ? { ...r, ...(typeof change === "function" ? change(r) : change) } : r));
  }
  function reset() { setRounds([]); setError(""); setPrompt(""); stick.current = true; }
  async function copy(round: Round) {
    try {
      if (navigator.clipboard) await navigator.clipboard.writeText(round.text);
      else {
        const area = document.createElement("textarea");
        area.value = round.text; area.style.cssText = "position:fixed;left:-10000px";
        document.body.appendChild(area);
        try { area.select(); if (!document.execCommand("copy")) throw Error("copy"); } finally { area.remove(); }
      }
      setCopied(round.id);
    } catch { setError("复制失败，请手动选择文本复制。"); }
  }
  async function run() {
    if (active.current || !prompt.trim() || maximum < 16 || maximum > 512) return;
    const messages: ProbeMessage[] = rounds.filter(r => r.result?.success && r.text.trim()).flatMap(r => [
      { role: "user", content: r.user }, { role: "assistant", content: r.text },
    ]);
    messages.push({ role: "user", content: prompt });
    const bytes = new TextEncoder();
    if (messages.length > 31 || messages.reduce((n, m) => n + bytes.encode(m.content).length, 0) > 32768 || bytes.encode(prompt).length > 4096) {
      setError("对话已达到长度上限（最多16轮、上下文32 KiB、单次输入4096字节），请缩短输入或新建对话。"); return;
    }
    const id = ++sequence.current, controller = new AbortController(); active.current = controller;
    setRounds(rows => [...rows, { id, user: prompt, text: "", reasoning: "", state: "running" }]);
    setPrompt(""); setBusy(true); p.onBusy(true); setError(""); stick.current = true;
    const payload = { ...p.payload, prompt: "", messages, stream, max_output_tokens: maximum };
    try {
      const result = stream ? await streamProbe(p.path, p.credential, payload,
        AbortSignal.any([controller.signal, AbortSignal.timeout(p.timeoutMS)]), delta => {
          if (active.current === controller) patch(id, r => ({ text: r.text + (delta.text || ""), reasoning: r.reasoning + (delta.reasoning || "") }));
        }, requestID => { if (active.current === controller) patch(id, {requestID}); }) : await send<ProbeResult>(p.path, p.credential, "POST", payload, p.timeoutMS, controller.signal);
      if (active.current !== controller) return;
      patch(id, { result, text: result.text, reasoning: result.reasoning || "", state: result.success ? "done" : "error" });
    } catch (e) {
      if (active.current !== controller) return;
      const stopped = controller.signal.aborted;
      patch(id, { state: stopped ? "stopped" : "error", error: stopped ? "已停止生成；已收到的内容仅供查看，不会带入下一轮。" : e instanceof ApiError && e.status === 409 ? "所选配置已变化，请关闭并重新打开测试。" : e instanceof Error ? e.message : "测试失败" });
      if (!stopped) p.onError(e);
    } finally {
      if (active.current === controller) { active.current = null; setBusy(false); p.onBusy(false); }
    }
  }
  return <div className="probe-chat">
    <div className="probe-chat-toolbar">
      <span>对话拨测 <small>关闭后清空 · 每轮记录请求日志</small></span>
      <button className="button" disabled={busy || !rounds.length} onClick={reset}>新对话</button>
    </div>
    <div className="probe-chat-messages" aria-label="拨测对话" ref={scroller} onScroll={() => {
      const el = scroller.current; if (el) stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 64;
    }}>
      {!rounds.length && <div className="probe-chat-empty">发送一条消息，验证模型的实际回答。<small>可连续追问；每轮会携带本窗口中成功的文本对话，可能消耗服务商额度。</small></div>}
      {rounds.map(round => <div className="probe-chat-round" key={round.id}>
        <div className="probe-user-message">{round.user}</div>
        <article className="probe-assistant-message" aria-label="模型回答">
          {round.reasoning && <details className="probe-reasoning"><summary>服务商返回的思考内容</summary><pre>{round.reasoning}</pre></details>}
          <div className="test-answer probe-markdown"><Markdown text={round.text} /></div>
          {round.state === "running" && <p className="probe-generating" role="status">{round.text || round.reasoning ? "正在接收回答…" : "等待服务商响应…"}</p>}
          {round.error && <p className="error" role="status">{round.error}</p>}
          {round.result && <TestResult result={round.result} credential={p.credential} draft={p.draft} onError={p.onError} compact />}
          {!round.result && round.state !== "running" && round.requestID && <ProbeLogButton requestID={round.requestID} credential={p.credential} draft={p.draft} onError={p.onError}/>}
          {round.text && round.state !== "running" && <button className="button probe-copy" onClick={() => void copy(round)}>{copied === round.id ? "已复制" : "复制回答"}</button>}
        </article>
      </div>)}
      <div ref={bottom} />
    </div>
    <div className="probe-chat-composer">
      {error && <p className="error" role="alert">{error}</p>}
      <textarea aria-label="测试内容" rows={2} placeholder="输入消息，继续追问…" value={prompt} disabled={busy}
        onChange={e => setPrompt(e.target.value)} onKeyDown={e => { if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); if (!busy && !p.disabled) void run(); } }} />
      <div className="probe-composer-actions">
        <label>响应方式<select aria-label="响应方式" value={stream ? "stream" : "json"} disabled={busy} onChange={e => setStream(e.target.value === "stream")}><option value="stream">流式</option><option value="json">非流式</option></select></label>
        <label>最大输出 Token<input aria-label="最大输出 Token" type="number" min={16} max={512} value={maximum} disabled={busy} onChange={e => setMaximum(Number(e.target.value))} /></label>
        {busy ? <button className="button" onClick={() => active.current?.abort()}>停止生成</button> :
          <button className="primary" disabled={p.disabled || !prompt.trim() || maximum < 16 || maximum > 512} onClick={() => void run()}>{p.actionLabel}</button>}
      </div>
      <p className="hint">Enter 发送 · Shift+Enter 换行 · 输出16–512 Token；用量以服务商实际返回为准。</p>
    </div>
  </div>;
}
