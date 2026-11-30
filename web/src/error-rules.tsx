import { useEffect, useState, useRef } from "react";
import {
  ArrowDown,
  ArrowUp,
  Pencil,
  Plus,
  Trash2,
  FlaskConical,
} from "lucide-react";
import { send } from "./api";
import { Modal } from "./ui";
import type {
  ErrorRule,
  Error as FinalError,
  Result,
  Channel,
  Protocol,
  QuotaResponse,
} from "./contracts";
const tokens = (s: string) =>
  s
    .split(/[,，\n]+/)
    .map((v) => v.trim())
    .filter(Boolean);
const categoryNames: Record<string, string> = {
  quota: "已确认欠费",
  auth: "鉴权失败",
  model: "模型不可用",
  rate_limit: "限流",
  other: "其他错误",
};
const localNames: Record<string, string> = {
  routing_exhausted: "模型路由不可用（候选或预算耗尽）",
  total_timeout: "请求总超时",
  no_available_key: "没有可用Key",
  connect_failed: "连接失败",
  internal_error: "内部错误",
};
const initial: FinalError = {
  source: "downstream",
  category: "quota",
  attempt: 3,
  status: 403,
  code: "insufficient_user_quota",
  body: '{"error":{"code":"insufficient_user_quota","message":"余额不足 $0.12"}}',
  local_reason: "",
  incomplete: false,
};
const scenarios: Record<string, { name: string; error: FinalError }> = {
  routing: {
    name: "跨渠道候选或预算耗尽 → 模型路由不可用",
    error: {
      ...initial,
      source: "local",
      category: "other",
      status: 503,
      code: "",
      body: "",
      local_reason: "routing_exhausted",
    },
  },
  quota: { name: "兼容模式三个Key均欠费 → 最后欠费", error: initial },
  model: {
    name: "A欠费 → B模型不存在",
    error: {
      ...initial,
      category: "model",
      attempt: 2,
      status: 404,
      code: "model_not_found",
      body: '{"error":{"code":"model_not_found","message":"Model not found"}}',
    },
  },
  timeout: {
    name: "A欠费 → 等待B时总超时",
    error: {
      ...initial,
      source: "local",
      category: "other",
      attempt: 2,
      status: 504,
      code: "",
      body: "",
      local_reason: "total_timeout",
    },
  },
  noKeys: {
    name: "兼容模式开始时无可用Key",
    error: {
      ...initial,
      source: "local",
      category: "other",
      attempt: 0,
      status: 503,
      code: "",
      body: "",
      local_reason: "no_available_key",
    },
  },
  auth: {
    name: "下游鉴权失败",
    error: {
      ...initial,
      category: "auth",
      attempt: 1,
      status: 401,
      code: "invalid_api_key",
      body: '{"error":{"code":"invalid_api_key","message":"Invalid API key"}}',
    },
  },
  unknown: {
    name: "未识别错误 → 默认回退",
    error: {
      ...initial,
      category: "other",
      attempt: 1,
      status: 418,
      code: "unknown",
      body: "原始错误 provider-specific failure",
    },
  },
};
function summary(r: ErrorRule) {
  if (r.source === "local")
    return (r.match.local_reasons || []).map((v) => localNames[v]).join(" / ");
  return [
    r.match.category && categoryNames[r.match.category],
    r.match.statuses?.join(" / "),
    r.match.codes?.join(" / "),
    r.match.contains?.map((v) => `包含「${v}」`).join(" / "),
  ]
    .filter(Boolean)
    .join(" 且 ");
}
type Props = {
  seed?: { error: FinalError; protocol: Protocol; channelId: string };
  credential: string;
  rules: ErrorRule[];
  onChange: (v: ErrorRule[]) => void;
  onEditingChange: (b: boolean) => void;
  scope: "global" | "channel";
  globalRules: ErrorRule[];
  quotaOverride?: QuotaResponse | null;
  channels: Channel[];
};
export function ErrorRulesEditor(p: Props) {
  const [editing, setEditing] = useState<ErrorRule | null>(null),
    [adding, setAdding] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [testOpen, setTestOpen] = useState(!!p.seed),
    [input, setInput] = useState<FinalError>(p.seed?.error || initial),
    [testChannel, setTestChannel] = useState(p.seed?.channelId || "global"),
    [protocol, setProtocol] = useState<Protocol>(
      p.seed?.protocol || "openai_chat",
    ),
    [result, setResult] = useState<Result | null>(null),
    [testError, setTestError] = useState("");
  const [scenario, setScenario] = useState(p.seed ? "history" : "quota");
  const testGeneration = useRef(0);
  function closeTest() {
    testGeneration.current++;
    setTestOpen(false);
    setResult(null);
    setTestError("");
    setBusy(false);
  }
  const [statuses, setStatuses] = useState(""),
    [codes, setCodes] = useState(""),
    [contains, setContains] = useState("");
  useEffect(() => {
    p.onEditingChange(!!editing);
    return () => p.onEditingChange(false);
  }, [!!editing, p.onEditingChange]);
  const revision = JSON.stringify([
    p.rules,
    p.globalRules,
    p.quotaOverride,
    p.channels,
    input,
    testChannel,
    protocol,
  ]);
  const previewRevision = useRef(revision);
  previewRevision.current = revision;
  useEffect(() => {
    setResult(null);
  }, [revision]);
  function payload(rules = p.rules) {
    const chosen = p.channels.find((c) => c.id === testChannel);
    return {
      protocol,
      error: input,
      global_rules: p.scope === "global" ? rules : p.globalRules,
      channel_rules: p.scope === "channel" ? rules : chosen?.error_rules || [],
      quota_override:
        p.scope === "channel"
          ? p.quotaOverride
          : chosen?.quota_error_response || null,
    };
  }
  const opener = useRef<HTMLElement | null>(null);
  async function open(r?: ErrorRule) {
    opener.current =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null;
    setError("");
    if (editing) {
      setError("请先暂存或取消当前规则。");
      return;
    }
    setBusy(true);
    try {
      const id =
        r?.id ||
        (
          await send<{ id: string }>(
            "error-rules/new-id",
            p.credential,
            "POST",
            {},
          )
        ).id;
      setAdding(!r);
      setStatuses(r?.match.statuses?.join(", ") || "");
      setCodes(r?.match.codes?.join("\n") || "");
      setContains(r?.match.contains?.join("\n") || "");
      setEditing(
        r
          ? structuredClone(r)
          : {
              id,
              name: "",
              enabled: true,
              source: "downstream",
              match: {},
              response: { message: "" },
            },
      );
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }
  async function stage() {
    if (!editing) return;
    setBusy(true);
    setError("");
    try {
      const r = {
        ...editing,
        match: editing.builtin
          ? editing.match
          : editing.source === "local"
            ? { local_reasons: editing.match.local_reasons || [] }
            : {
                ...editing.match,
                statuses: tokens(statuses).map(Number),
                codes: tokens(codes),
                contains: tokens(contains),
              },
      };
      const next = adding
        ? [...p.rules, r]
        : p.rules.map((x) => (x.id === r.id ? r : x));
      await send<Result>("error-rules/preview", p.credential, "POST", {
        ...payload(next),
        protocol: "openai_chat",
        error: initial,
      });
      p.onChange(next);
      setEditing(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "规则校验失败。");
    } finally {
      setBusy(false);
    }
  }
  async function test() {
    const generation = ++testGeneration.current;
    const requested = previewRevision.current;
    setResult(null);
    setTestError("");
    setBusy(true);
    try {
      const response = await send<Result>(
        "error-rules/preview",
        p.credential,
        "POST",
        payload(),
      );
      if (
        generation === testGeneration.current &&
        requested === previewRevision.current
      )
        setResult(response);
    } catch (e) {
      if (
        generation === testGeneration.current &&
        requested === previewRevision.current
      )
        setTestError(e instanceof Error ? e.message : "测试失败。");
    } finally {
      if (generation === testGeneration.current) setBusy(false);
    }
  }
  function patch(v: Partial<ErrorRule>) {
    if (editing) setEditing({ ...editing, ...v });
    setError("");
  }
  function move(i: number, d: number) {
    const a = [...p.rules];
    [a[i], a[i + d]] = [a[i + d], a[i]];
    p.onChange(a);
  }
  return (
    <div className={`error-rules-workspace ${p.scope}`}>
      <div className="rules-toolbar">
        <div>
          <strong>
            {p.scope === "global" ? "最终错误消息规则" : "渠道优先规则"}
          </strong>
          <small>
            渠道 → 全局，按顺序首条命中；不同条件 AND，同列多值 OR。
          </small>
        </div>
        <div>
          <button
            className="button"
            disabled={busy || !!editing}
            onClick={() => {
              opener.current =
                document.activeElement instanceof HTMLElement
                  ? document.activeElement
                  : null;
              testGeneration.current++;
              setTestOpen(true);
              setResult(null);
              setTestError("");
            }}
          >
            <FlaskConical size={14} />
            测试规则
          </button>
          <button
            className="button"
            disabled={busy || !!editing || p.rules.length >= 64}
            onClick={() => void open()}
          >
            <Plus size={14} />
            新增规则
          </button>
        </div>
      </div>
      <p className="rules-boundary-note">
        仅改写最终失败，不决定欠费识别、Key停用或重试；匹配原始状态、错误码与正文前32KiB。
      </p>
      {error && !editing && (
        <div role="alert" className="error">
          {error}
        </div>
      )}
      <div className="rules-list">
        {p.rules.map((r, i) => (
          <div
            className={`error-rule-row ${r.enabled ? "" : "off"}`}
            key={r.id}
            data-rule-id={r.id}
          >
            <span className="rule-order">{i + 1}</span>
            <div className="rule-row-main">
              <strong>
                {r.name}
                {r.builtin && <span className="badge">内置</span>}
              </strong>
              <small>{summary(r)}</small>
              <p>{r.response.message}</p>
            </div>
            <div className="rule-row-actions">
              <button
                className="text-link"
                role="switch"
                aria-checked={r.enabled}
                aria-label={`启用规则 ${r.name}`}
                disabled={!!editing}
                onClick={() =>
                  p.onChange(
                    p.rules.map((x) =>
                      x.id === r.id ? { ...x, enabled: !x.enabled } : x,
                    ),
                  )
                }
              >
                {r.enabled ? "已开启" : "已关闭"}
              </button>
              <button
                className="icon-button"
                aria-label={`上移 ${r.name}`}
                disabled={i === 0 || !!editing}
                onClick={() => move(i, -1)}
              >
                <ArrowUp size={14} />
              </button>
              <button
                className="icon-button"
                aria-label={`下移 ${r.name}`}
                disabled={i === p.rules.length - 1 || !!editing}
                onClick={() => move(i, 1)}
              >
                <ArrowDown size={14} />
              </button>
              <button
                className="text-link"
                aria-label={`编辑规则 ${r.name}`}
                disabled={!!editing || busy}
                onClick={() => void open(r)}
              >
                <Pencil size={12} />
                编辑
              </button>
              {!r.builtin && (
                <button
                  className="icon-button"
                  aria-label={`删除规则 ${r.name}`}
                  disabled={!!editing}
                  onClick={() =>
                    p.onChange(p.rules.filter((x) => x.id !== r.id))
                  }
                >
                  <Trash2 size={14} />
                </button>
              )}
            </div>
          </div>
        ))}
      </div>
      {p.rules.some((r) => r.legacy_extra_slot) && (
        <p className="hint">
          旧版满额规则已全部保留，迁移内置欠费项额外占一位；达到64条时不能新增，仍可编辑、排序和删除。
        </p>
      )}
      {!p.rules.length && (
        <p className="hint">尚未添加渠道优先规则，默认使用全局规则。</p>
      )}
      {editing && (
        <Modal
          title={adding ? "新增最终错误消息规则" : "编辑最终错误消息规则"}
          className="error-rule-modal"
          restoreFocus={opener.current}
          onClose={() => {
            if (!busy) {
              setEditing(null);
              setError("");
            }
          }}
        >
          <section className="rule-editor" aria-label="编辑错误规则">
            {error && (
              <div role="alert" className="error">
                {error}
              </div>
            )}
            <fieldset className="rule-edit-fields" disabled={busy}>
              <h3>{adding ? "新增错误规则" : `编辑：${editing.name}`}</h3>
              <small className="rule-id">
                规则 ID：{editing.id} · 服务端生成
                {editing.legacy_id && ` · 旧ID：${editing.legacy_id}`}
              </small>
              <div className="form-grid">
                <label>
                  规则名称
                  <input
                    aria-label="规则名称"
                    maxLength={80}
                    value={editing.name}
                    onChange={(e) => patch({ name: e.target.value })}
                  />
                </label>
                <label>
                  错误来源
                  <select
                    aria-label="规则错误来源"
                    disabled={!!editing.builtin}
                    value={editing.source}
                    onChange={(e) => {
                      patch({ source: e.target.value, match: {} });
                      setStatuses("");
                      setCodes("");
                      setContains("");
                    }}
                  >
                    <option value="downstream">服务商返回的错误</option>
                    <option value="local">网关自身的失败</option>
                  </select>
                </label>
              </div>
              {editing.builtin === "quota" ? (
                <p className="hint">
                  适用条件：本次请求最终以“已确认欠费”结束。此处只替换最终提示，不负责识别欠费、停用
                  Key 或决定重试。
                </p>
              ) : editing.source === "downstream" ? (
                <>
                  <details
                    className="rule-advanced"
                    open={editing.match.category ? true : undefined}
                  >
                    <summary>
                      高级条件
                      {editing.match.category
                        ? ` · 已识别类型：${categoryNames[editing.match.category]}`
                        : "（可选）"}
                    </summary>
                    <label>
                      已识别的错误类型
                      <select
                        aria-label="规则分类"
                        disabled={!!editing.builtin}
                        value={editing.match.category || ""}
                        onChange={(e) =>
                          patch({
                            match: {
                              ...editing.match,
                              category: e.target.value || undefined,
                            },
                          })
                        }
                      >
                        <option value="">不限分类</option>
                        {Object.entries(categoryNames).map(([v, s]) => (
                          <option key={v} value={v}>
                            {s}
                          </option>
                        ))}
                      </select>
                    </label>
                    <p className="hint">
                      匹配系统已经识别的结果；选择类型不会改变识别、停用或重试。与下方填写的条件必须同时满足。
                    </p>
                  </details>
                  <div className="form-grid">
                    <label>
                      HTTP 状态码
                      <input
                        aria-label="规则原始状态"
                        disabled={!!editing.builtin}
                        value={statuses}
                        placeholder="如 401, 403"
                        onChange={(e) => setStatuses(e.target.value)}
                      />
                    </label>
                    <label>
                      业务错误码
                      <input
                        aria-label="规则错误码"
                        disabled={!!editing.builtin}
                        value={codes}
                        placeholder="逗号或换行分隔"
                        onChange={(e) => setCodes(e.target.value)}
                      />
                    </label>
                  </div>
                  <label>
                    错误内容关键词（不区分大小写）
                    <input
                      aria-label="规则关键词"
                      disabled={!!editing.builtin}
                      value={contains}
                      onChange={(e) => setContains(e.target.value)}
                    />
                  </label>
                </>
              ) : (
                <div className="rule-reason-group">
                  <p className="hint">
                    按最终网关原因匹配。模型路由不可用包含候选/渠道数/调用次数耗尽，只使用全局规则；具体停止原因见日志。总超时单独匹配。
                  </p>
                  <p className="rule-reason-label">
                    最终失败原因（可多选，命中任一项）
                  </p>
                  <div
                    className="rule-reason-checks"
                    role="group"
                    aria-label="最终失败原因"
                  >
                    {Object.entries(localNames).map(([v, s]) => (
                      <label key={v}>
                        <input
                          type="checkbox"
                          checked={
                            editing.match.local_reasons?.includes(v) || false
                          }
                          onChange={(e) =>
                            patch({
                              match: {
                                local_reasons: e.target.checked
                                  ? [...(editing.match.local_reasons || []), v]
                                  : (editing.match.local_reasons || []).filter(
                                      (x) => x !== v,
                                    ),
                              },
                            })
                          }
                        />
                        {s}
                      </label>
                    ))}
                  </div>
                </div>
              )}
              <label>
                返回消息
                <textarea
                  aria-label="规则返回消息"
                  rows={3}
                  value={editing.response.message}
                  onChange={(e) =>
                    patch({ response: { message: e.target.value } })
                  }
                />
              </label>
              <p className="hint">
                HTTP固定503；消息为静态文字，最多1024
                UTF-8字节。内置欠费规则不可删除或改条件。
              </p>
              <div className="rule-editor-footer">
                <span className="hint">
                  先暂存规则，再保存父页面草稿并发布。
                </span>
                <button
                  className="button"
                  onClick={() => {
                    setEditing(null);
                    setError("");
                  }}
                >
                  取消编辑规则
                </button>
                <button
                  className="primary"
                  disabled={busy}
                  onClick={() => void stage()}
                >
                  暂存规则
                </button>
              </div>
            </fieldset>
          </section>
        </Modal>
      )}
      {testOpen && (
        <Modal
          title="测试最终错误消息规则"
          className="error-test-modal"
          restoreFocus={opener.current}
          onClose={closeTest}
        >
          <section className="rule-tester" aria-label="规则测试">
            <h3>测试最终失败</h3>
            <div className="form-grid">
              <label>
                场景样本
                <select
                  aria-label="测试场景"
                  value={scenario}
                  onChange={(e) => {
                    setScenario(e.target.value);
                    setInput(
                      structuredClone(
                        e.target.value === "history"
                          ? p.seed!.error
                          : scenarios[e.target.value].error,
                      ),
                    );
                  }}
                >
                  {p.seed && (
                    <option value="history">来自历史请求的最终错误</option>
                  )}
                  {Object.entries(scenarios).map(([v, s]) => (
                    <option key={v} value={v}>
                      {s.name}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                响应协议
                <select
                  aria-label="测试协议"
                  value={protocol}
                  onChange={(e) => setProtocol(e.target.value as Protocol)}
                >
                  <option value="openai_chat">OpenAI Chat</option>
                  <option value="openai_responses">Responses</option>
                  <option value="anthropic_messages">Claude Messages</option>
                  <option value="gemini">Gemini</option>
                </select>
              </label>
            </div>
            {p.scope === "global" && (
              <label>
                测试范围
                <select
                  aria-label="测试范围"
                  value={testChannel}
                  onChange={(e) => setTestChannel(e.target.value)}
                >
                  <option value="global">仅全局规则</option>
                  {p.channels.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <div className="form-grid">
              <label>
                最终错误来源
                <select
                  aria-label="测试错误来源"
                  value={input.source}
                  onChange={(e) =>
                    setInput({
                      ...input,
                      source: e.target.value,
                      local_reason:
                        e.target.value === "local" ? "total_timeout" : "",
                    })
                  }
                >
                  <option value="downstream">服务商返回的错误</option>
                  <option value="local">网关自身的失败</option>
                </select>
              </label>
              {input.source === "local" ? (
                <label>
                  本地原因
                  <select
                    aria-label="测试本地原因"
                    value={input.local_reason}
                    onChange={(e) =>
                      setInput({ ...input, local_reason: e.target.value })
                    }
                  >
                    {Object.entries(localNames).map(([v, s]) => (
                      <option key={v} value={v}>
                        {s}
                      </option>
                    ))}
                  </select>
                </label>
              ) : (
                <>
                  <label>
                    已识别的错误类型
                    <select
                      aria-label="测试分类"
                      value={input.category}
                      onChange={(e) =>
                        setInput({ ...input, category: e.target.value })
                      }
                    >
                      {Object.entries(categoryNames).map(([v, s]) => (
                        <option key={v} value={v}>
                          {s}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    原始HTTP状态
                    <input
                      aria-label="测试原始状态"
                      type="number"
                      value={input.status}
                      onChange={(e) =>
                        setInput({ ...input, status: Number(e.target.value) })
                      }
                    />
                  </label>
                  <label>
                    业务错误码
                    <input
                      aria-label="测试错误码"
                      value={input.code}
                      onChange={(e) =>
                        setInput({ ...input, code: e.target.value })
                      }
                    />
                  </label>
                </>
              )}
            </div>
            <label>
              原始错误正文
              <textarea
                aria-label="测试原始正文"
                rows={3}
                value={input.body}
                onChange={(e) => setInput({ ...input, body: e.target.value })}
              />
            </label>
            <button
              className="button"
              disabled={busy || !!editing}
              onClick={() => void test()}
            >
              执行规则测试
            </button>
            <p className="hint">
              使用当前页面暂存配置，无下游调用、启停、保存或发布副作用。欠费覆盖关闭或全局内置关闭时直接回退原始错误，不再被通用规则改写。
            </p>
            {testError && (
              <div role="alert" className="error">
                {testError}
              </div>
            )}
            {result && (
              <div className="rule-test-result" aria-label="规则测试结果">
                <strong>{result.rule_name || "未改写"}</strong>
                <dl>
                  <dt>规则ID / 来源</dt>
                  <dd>
                    {result.rule_id || "—"} / {result.origin || "原始回退"}
                  </dd>
                  <dt>原因</dt>
                  <dd>{result.reason}</dd>
                  <dt>返回状态</dt>
                  <dd>HTTP {result.status}</dd>
                </dl>
                <pre>{result.body}</pre>
                {result.match_body_truncated && (
                  <small>匹配正文窗口已截断。</small>
                )}
              </div>
            )}
            <div className="rule-editor-footer">
              <button className="button" onClick={closeTest}>
                关闭测试
              </button>
            </div>
          </section>
        </Modal>
      )}
    </div>
  );
}
