import { useEffect, useState, type ReactNode } from "react";
import {
  ArrowDown,
  ArrowUp,
  Check,
  ChevronDown,
  Code2,
  FlaskConical,
  Pencil,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import type { Channel } from "./data";
import {
  categoryLabels,
  localLabels,
  resolveError,
  ruleSummary,
  validateRules,
  errorEnvelope,
  type ErrorRule,
  type ErrorCategory,
  type LocalReason,
  type FinalError,
  type QuotaOverride,
  type RuleTestSeed,
} from "./error-rules";
function Field({
  label,
  children,
  hint,
}: {
  label: string;
  children: ReactNode;
  hint?: string;
}) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  );
}
const tokens = (s: string) => [
  ...new Set(
    s
      .split(/[\n,，]+/)
      .map((v) => v.trim())
      .filter(Boolean),
  ),
];
const quotaError: FinalError = {
  source: "downstream",
  category: "quota",
  status: 403,
  code: "insufficient_user_quota",
  body: "余额不足，当前余额 $0.12，本次预扣需要 $0.50（渠道 7）",
};
const scenarios: Record<
  string,
  { name: string; trace: string; error: FinalError }
> = {
  quota: {
    name: "三个 Key 均欠费 → 达到尝试上限",
    trace: "A 欠费 → B 欠费 → C 欠费（最终）",
    error: quotaError,
  },
  model: {
    name: "前一次欠费 → 最后模型不可用",
    trace: "A 欠费 → B 模型不存在（最终，不再换 Key）",
    error: {
      source: "downstream",
      category: "model",
      status: 503,
      code: "model_not_found",
      body: "no available channel for model example-model",
    },
  },
  timeout: {
    name: "前一次欠费 → 请求总超时",
    trace: "A 欠费 → 等待 B 时总超时（最终，不采用 A 的错误）",
    error: {
      source: "local",
      category: "other",
      code: "",
      body: "",
      localReason: "total_timeout",
    },
  },
  noKeys: {
    name: "开始时没有可用 Key",
    trace: "未调用下游 → 网关本地失败",
    error: {
      source: "local",
      category: "other",
      code: "",
      body: "",
      localReason: "no_available_key",
    },
  },
  auth: {
    name: "下游鉴权失败（401）",
    trace: "下游返回 401 → 不停用、不换 Key",
    error: {
      source: "downstream",
      category: "auth",
      status: 401,
      code: "invalid_api_key",
      body: "invalid API key",
    },
  },
  unknown: {
    name: "未识别的下游错误 → 默认保留",
    trace: "没有命中规则 → 保留原错误内容",
    error: {
      source: "downstream",
      category: "other",
      status: 418,
      code: "unknown_provider_error",
      body: "原始错误：provider-specific failure（渠道 7）",
    },
  },
};
export function ErrorRulesWorkspace({
  rules,
  onChange,
  scope = "global",
  globalRules = [],
  quotaOverride,
  channels = [],
  seed,
  onEditingChange,
}: {
  rules: ErrorRule[];
  onChange: (r: ErrorRule[]) => void;
  scope?: "global" | "channel";
  globalRules?: ErrorRule[];
  quotaOverride?: QuotaOverride;
  channels?: Channel[];
  seed?: RuleTestSeed | null;
  onEditingChange?: (editing: boolean) => void;
}) {
  const [editing, setEditing] = useState<ErrorRule | null>(null);
  const [adding, setAdding] = useState(false);
  const [rawStatuses, setRawStatuses] = useState("");
  const [rawCodes, setRawCodes] = useState("");
  const [rawContains, setRawContains] = useState("");
  useEffect(() => {
    onEditingChange?.(!!editing);
    return () => onEditingChange?.(false);
  }, [!!editing, onEditingChange]);
  const [editorError, setEditorError] = useState("");
  const [testOpen, setTestOpen] = useState(!!seed);
  const [scenario, setScenario] = useState("quota");
  const [input, setInput] = useState<FinalError>(seed?.error || quotaError);
  const [testChannel, setTestChannel] = useState(seed?.channelId || "global");
  const [protocol, setProtocol] = useState("OpenAI");
  const [tested, setTested] = useState(false);
  const [testError, setTestError] = useState("");
  const [trace, setTrace] = useState(
    seed
      ? `从失败请求 ${seed.requestId} 带入最终错误；之前尝试不参与匹配。`
      : scenarios.quota.trace,
  );
  useEffect(() => {
    if (seed) {
      setInput(seed.error);
      setTestChannel(seed.channelId);
      setTrace(
        `从失败请求 ${seed.requestId} 带入最终错误；之前尝试不参与匹配。`,
      );
      setTestOpen(true);
      setTested(false);
    }
  }, [seed]);
  const revision = JSON.stringify([
    rules,
    globalRules,
    quotaOverride,
    channels,
  ]);
  useEffect(() => {
    setTested(false);
  }, [revision]);
  const chosenChannel = channels.find((c) => c.id === testChannel);
  const global = scope === "global" ? rules : globalRules;
  const local = scope === "channel" ? rules : chosenChannel?.errorRules || [];
  const override = scope === "channel" ? quotaOverride : chosenChannel;
  const result = resolveError(input, global, local, override);
  const openEditor = (rule?: ErrorRule) => {
    setAdding(!rule);
    setEditorError("");
    setRawStatuses(rule?.statuses.join(", ") || "");
    setRawCodes(rule?.codes.join("\n") || "");
    setRawContains(rule?.contains.join("\n") || "");
    setEditing(
      rule
        ? structuredClone(rule)
        : {
            id: `rule_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 6)}`,
            name: "",
            enabled: true,
            source: "downstream",
            statuses: [],
            codes: [],
            contains: [],
            localReasons: [],
            message: "",
          },
    );
  };
  const move = (index: number, direction: number) => {
    const next = [...rules];
    [next[index], next[index + direction]] = [
      next[index + direction],
      next[index],
    ];
    onChange(next);
  };
  const saveEditor = () => {
    if (!editing) return;
    const next = adding
      ? [...rules, editing]
      : rules.map((r) => (r.id === editing.id ? editing : r));
    const error = validateRules(next, scope === "global");
    if (error) {
      setEditorError(error);
      return;
    }
    onChange(next);
    setEditing(null);
  };
  const set = <K extends keyof ErrorRule>(key: K, value: ErrorRule[K]) => {
    if (editing) setEditing({ ...editing, [key]: value });
    setEditorError("");
  };
  const updateInput = (part: Partial<FinalError>) => {
    setInput((x) => ({ ...x, ...part }));
    setTested(false);
    setTestError("");
  };
  const runTest = () => {
    if (editing) {
      setTestError("请先暂存或取消正在编辑的规则，再执行测试。");
      setTested(false);
      return;
    }
    const error = validateRules(global, true) || validateRules(local);
    if (error) {
      setTestError(error);
      setTested(false);
      return;
    }
    if (
      input.source === "downstream" &&
      (!Number.isInteger(input.status) ||
        input.status! < 100 ||
        input.status! > 599)
    ) {
      setTestError("请输入 100–599 的下游原始状态码。");
      setTested(false);
      return;
    }
    setTestError("");
    setTested(true);
  };
  return (
    <div className={`error-rules-workspace ${scope}`}>
      <div className="rules-toolbar">
        <div>
          <strong>
            {scope === "global" ? "最终错误响应规则" : "渠道优先规则"}
          </strong>
          <small>
            {scope === "global"
              ? "命中第一条即返回；未命中则按默认方式处理。"
              : "先检查本渠道规则，未命中再检查全局规则。"}
          </small>
        </div>
        <div>
          <button
            className="button"
            onClick={() => {
              setTestOpen(!testOpen);
              setTested(false);
            }}
          >
            <FlaskConical size={14} />
            测试规则
          </button>
          <button
            className="button"
            disabled={rules.length >= 64}
            onClick={() => openEditor()}
          >
            <Plus size={14} />
            新增规则
          </button>
        </div>
      </div>
      <div className="rules-boundary-note">
        只处理本次请求的最终失败，不决定停用 Key 或换
        Key。匹配下游原始错误，不匹配改写后的 503。
      </div>
      <div className="rules-list">
        {rules.map((r, i) => (
          <div
            className={`error-rule-row ${!r.enabled ? "off" : ""}`}
            key={r.id}
            data-rule-id={r.id}
          >
            <span className="rule-order">{i + 1}</span>
            <div className="rule-row-main">
              <strong>
                {r.name}
                {r.builtin && <span className="badge">内置</span>}
              </strong>
              <small>{ruleSummary(r)}</small>
              <p>{r.message}</p>
            </div>
            <div className="rule-row-actions">
              <button
                role="switch"
                aria-checked={r.enabled}
                aria-label={`启用规则 ${r.name}`}
                className={`toggle ${r.enabled ? "on" : ""}`}
                onClick={() =>
                  onChange(
                    rules.map((x) =>
                      x.id === r.id ? { ...x, enabled: !x.enabled } : x,
                    ),
                  )
                }
              >
                <span />
              </button>
              <button
                className="icon-button"
                aria-label={`上移 ${r.name}`}
                disabled={i === 0}
                onClick={() => move(i, -1)}
              >
                <ArrowUp size={14} />
              </button>
              <button
                className="icon-button"
                aria-label={`下移 ${r.name}`}
                disabled={i === rules.length - 1}
                onClick={() => move(i, 1)}
              >
                <ArrowDown size={14} />
              </button>
              <button
                className="text-link"
                onClick={() => openEditor(r)}
                aria-label={`编辑规则 ${r.name}`}
              >
                <Pencil size={12} />
                编辑
              </button>
              {!r.builtin && (
                <button
                  className="icon-button"
                  aria-label={`删除规则 ${r.name}`}
                  onClick={() => {
                    onChange(rules.filter((x) => x.id !== r.id));
                    if (editing?.id === r.id) setEditing(null);
                  }}
                >
                  <Trash2 size={14} />
                </button>
              )}
            </div>
          </div>
        ))}
        {!rules.length && (
          <div className="rules-empty">
            尚未添加渠道优先规则，默认使用全局规则。
          </div>
        )}
      </div>
      {editing && (
        <section className="rule-editor" aria-label="编辑错误规则">
          <div className="rule-section-heading">
            <h3>{adding ? "新增错误规则" : `编辑：${editing.name}`}</h3>
            <button
              className="icon-button"
              aria-label="取消编辑规则"
              onClick={() => setEditing(null)}
            >
              <X size={15} />
            </button>
          </div>
          <span className="rule-id">规则 ID：{editing.id} · 系统生成</span>
          {editorError && (
            <div role="alert" className="rule-error">
              {editorError}
            </div>
          )}
          <div className="form-grid">
            <Field label="规则名称">
              <input
                aria-label="规则名称"
                maxLength={80}
                value={editing.name}
                onChange={(e) => set("name", e.target.value)}
              />
            </Field>
            <Field label="错误来源">
              <select
                aria-label="错误来源"
                disabled={!!editing.builtin}
                value={editing.source}
                onChange={(e) => {
                  setRawStatuses("");
                  setRawCodes("");
                  setRawContains("");
                  setEditing({
                    ...editing,
                    source: e.target.value as FinalError["source"],
                    category: undefined,
                    statuses: [],
                    codes: [],
                    contains: [],
                    localReasons:
                      e.target.value === "local" ? ["total_timeout"] : [],
                  });
                }}
              >
                <option value="downstream">下游最终错误</option>
                <option value="local">网关本地错误</option>
              </select>
            </Field>
          </div>
          {editing.builtin ? (
            <div className="rules-boundary-note">
              匹配条件固定：适配器已确认欠费，并且本次请求最终因欠费结束。关闭仅停止响应替换，欠费停用与重试仍执行。
            </div>
          ) : editing.source === "local" ? (
            <Field
              label="网关本地原因"
              hint="满足任意一个所选原因；不会匹配历史下游错误。"
            >
              <div className="rule-reason-checks">
                {Object.entries(localLabels).map(([id, label]) => (
                  <label key={id}>
                    <input
                      type="checkbox"
                      checked={editing.localReasons.includes(id as LocalReason)}
                      onChange={(e) =>
                        set(
                          "localReasons",
                          e.target.checked
                            ? [...editing.localReasons, id as LocalReason]
                            : editing.localReasons.filter((x) => x !== id),
                        )
                      }
                    />
                    {label}
                  </label>
                ))}
              </div>
            </Field>
          ) : (
            <>
              <div className="rules-condition-help">
                不同条件全部满足；同一条件的多个值满足任意一个。空条件不参与匹配。需要“错误码或关键词”时请分别建立两条规则。
              </div>
              <div className="form-grid">
                <Field label="已识别错误分类">
                  <select
                    aria-label="已识别错误分类"
                    value={editing.category || ""}
                    onChange={(e) =>
                      set(
                        "category",
                        (e.target.value as ErrorCategory) || undefined,
                      )
                    }
                  >
                    <option value="">不限分类</option>
                    {Object.entries(categoryLabels).map(([id, label]) => (
                      <option key={id} value={id}>
                        {label}
                      </option>
                    ))}
                  </select>
                </Field>
                <Field
                  label="下游原始状态码"
                  hint="多个值用逗号分隔，如 401, 403；不可仅凭 403 判定欠费。"
                >
                  <input
                    aria-label="下游原始状态码"
                    value={rawStatuses}
                    onChange={(e) => {
                      setRawStatuses(e.target.value);
                      set("statuses", tokens(e.target.value).map(Number));
                    }}
                  />
                </Field>
              </div>
              <Field
                label="下游原始错误码"
                hint="精确匹配；每行一个或用逗号分隔。"
              >
                <textarea
                  aria-label="下游原始错误码"
                  rows={2}
                  value={rawCodes}
                  onChange={(e) => {
                    setRawCodes(e.target.value);
                    set("codes", tokens(e.target.value));
                  }}
                />
              </Field>
              <Field
                label="原始正文包含"
                hint="忽略大小写的关键词包含匹配；每行一个，不支持正则表达式。"
              >
                <textarea
                  aria-label="原始正文包含"
                  rows={2}
                  value={rawContains}
                  onChange={(e) => {
                    setRawContains(e.target.value);
                    set("contains", [
                      ...new Set(
                        e.target.value
                          .split("\n")
                          .map((x) => x.trim())
                          .filter(Boolean),
                      ),
                    ]);
                  }}
                />
              </Field>
            </>
          )}
          <Field
            label="返回给上游的消息"
            hint="静态文本，最多 1024 UTF-8 字节；原始日志保持原值。"
          >
            <textarea
              aria-label="返回给上游的消息"
              rows={3}
              value={editing.message}
              onChange={(e) => set("message", e.target.value)}
            />
          </Field>
          <div className="rule-response-fixed">
            <span>
              HTTP <strong>503</strong>
            </span>
            <span>协议格式：自动适配</span>
            <span>
              对外错误码：
              <code>
                {editing.builtin ? "quota_exhausted" : `gateway_${editing.id}`}
              </code>
            </span>
          </div>
          <RuleResponse
            message={editing.message || "填写返回消息后预览"}
            code={editing.builtin ? "quota_exhausted" : `gateway_${editing.id}`}
          />
          <div className="rule-editor-footer">
            <span>先暂存规则，再保存页面草稿并发布。</span>
            <button className="button" onClick={() => setEditing(null)}>
              取消编辑
            </button>
            <button className="button primary" onClick={saveEditor}>
              <Check size={14} />
              暂存规则
            </button>
          </div>
        </section>
      )}
      {testOpen && (
        <section className="rule-tester" aria-label="最终错误规则测试">
          <div className="rule-section-heading">
            <h3>
              <FlaskConical size={15} />
              最终错误匹配测试
            </h3>
            <span className="badge">本地模拟 · 不调用下游</span>
          </div>
          <Field label="加载示例场景">
            <select
              aria-label="加载示例场景"
              value={scenario}
              onChange={(e) => {
                const s = scenarios[e.target.value];
                setScenario(e.target.value);
                setInput({ ...s.error });
                setTrace(s.trace);
                setTested(false);
              }}
            >
              {Object.entries(scenarios).map(([id, s]) => (
                <option value={id} key={id}>
                  {s.name}
                </option>
              ))}
            </select>
          </Field>
          <div className="rule-attempt-trace">{trace}</div>
          {scope === "global" && (
            <Field label="测试范围">
              <select
                aria-label="测试范围"
                value={testChannel}
                onChange={(e) => {
                  setTestChannel(e.target.value);
                  setTested(false);
                }}
              >
                <option value="global">仅全局规则</option>
                {channels.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}（含渠道规则）
                  </option>
                ))}
              </select>
            </Field>
          )}
          <div className="form-grid">
            <Field label="最终原因来源">
              <select
                aria-label="最终原因来源"
                value={input.source}
                onChange={(e) =>
                  updateInput(
                    e.target.value === "local"
                      ? {
                          source: "local",
                          category: "other",
                          localReason: "total_timeout",
                          status: undefined,
                          code: "",
                          body: "",
                        }
                      : {
                          source: "downstream",
                          category: "other",
                          localReason: undefined,
                          status: 503,
                          code: "",
                          body: "",
                        },
                  )
                }
              >
                <option value="downstream">最后一次下游错误</option>
                <option value="local">网关本地错误</option>
              </select>
            </Field>
            {input.source === "local" ? (
              <Field label="最终本地原因">
                <select
                  aria-label="最终本地原因"
                  value={input.localReason}
                  onChange={(e) =>
                    updateInput({ localReason: e.target.value as LocalReason })
                  }
                >
                  {Object.entries(localLabels).map(([id, label]) => (
                    <option key={id} value={id}>
                      {label}
                    </option>
                  ))}
                </select>
              </Field>
            ) : (
              <Field label="适配器识别结果">
                <select
                  aria-label="适配器识别结果"
                  value={input.category}
                  onChange={(e) =>
                    updateInput({ category: e.target.value as ErrorCategory })
                  }
                >
                  {Object.entries(categoryLabels).map(([id, label]) => (
                    <option key={id} value={id}>
                      {label}
                    </option>
                  ))}
                </select>
              </Field>
            )}
          </div>
          {input.source === "downstream" && (
            <>
              <div className="form-grid">
                <Field label="测试原始状态码">
                  <input
                    aria-label="测试原始状态码"
                    type="number"
                    value={input.status ?? ""}
                    onChange={(e) =>
                      updateInput({
                        status: e.target.value
                          ? Number(e.target.value)
                          : undefined,
                      })
                    }
                  />
                </Field>
                <Field label="测试原始错误码">
                  <input
                    aria-label="测试原始错误码"
                    value={input.code}
                    onChange={(e) => updateInput({ code: e.target.value })}
                  />
                </Field>
              </div>
              <Field label="测试原始正文">
                <textarea
                  aria-label="测试原始正文"
                  rows={3}
                  maxLength={32768}
                  value={input.body}
                  onChange={(e) => updateInput({ body: e.target.value })}
                />
              </Field>
            </>
          )}
          <button className="button primary" onClick={runTest}>
            <FlaskConical size={14} />
            执行匹配测试
          </button>
          {testError && (
            <div role="alert" className="rule-error">
              {testError}
            </div>
          )}
          {tested && (
            <div className="rule-test-result" data-testid="rule-test-result">
              <dl>
                <div>
                  <dt>命中规则</dt>
                  <dd>{result.rule?.name || "未命中，使用默认行为"}</dd>
                </div>
                <div>
                  <dt>规则来源</dt>
                  <dd>{result.origin}</dd>
                </div>
                <div>
                  <dt>规则 ID</dt>
                  <dd>
                    <code>{result.rule?.id || "—"}</code>
                  </dd>
                </div>
                <div>
                  <dt>对外 HTTP</dt>
                  <dd>503（尚未提交响应）</dd>
                </div>
              </dl>
              <p>{result.reason}</p>
              <strong className="rule-result-message">{result.message}</strong>
              <RuleResponse
                message={result.message}
                code={result.code}
                original={
                  input.source === "downstream" && !result.replaced
                    ? input
                    : undefined
                }
              />
            </div>
          )}
          <p className="field-hint">
            正文关键词最多匹配原始正文前 32
            KiB；超出部分不参与匹配。只测试最终原因；先前欠费不参与匹配。本工具不改变
            Key
            状态、不请求下游、不保存或发布；正在编辑的规则请先点“暂存规则”。已提交的流式响应只能使用协议错误事件，不能重设
            HTTP 状态或重放。
          </p>
        </section>
      )}
      <div className="rules-default">
        <ChevronDown size={13} />
        <span>
          未命中：下游错误保留原内容；本地错误使用固定消息。入站鉴权和请求校验错误保持原有处理。
        </span>
      </div>
    </div>
  );
}
function RuleResponse({
  message,
  code,
  original,
}: {
  message: string;
  code: string;
  original?: FinalError;
}) {
  const [protocol, setProtocol] = useState("OpenAI");
  let body: unknown = errorEnvelope(protocol, message, code);
  let preserved = false;
  if (original) {
    try {
      const raw = JSON.parse(original.body);
      const compatible =
        protocol === "Messages"
          ? raw.type === "error" &&
            typeof raw.error?.type === "string" &&
            typeof raw.error?.message === "string"
          : protocol === "Gemini"
            ? typeof raw.error?.code === "number" &&
              typeof raw.error?.status === "string" &&
              typeof raw.error?.message === "string"
            : typeof raw.error?.type === "string" &&
              typeof raw.error?.message === "string";
      if (compatible) {
        body = raw;
        preserved = true;
      }
    } catch {}
  }
  return (
    <div className="error-preview rule-protocol-preview">
      <div>
        <span>
          <Code2 size={14} />
          对上游响应预览
        </span>
        <select
          aria-label="预览响应协议"
          value={protocol}
          onChange={(e) => setProtocol(e.target.value)}
        >
          {["OpenAI", "Responses", "Messages", "Gemini"].map((p) => (
            <option key={p}>{p}</option>
          ))}
        </select>
      </div>
      <div className="code-status">
        <span className="status-code">503</span>
        <span>
          {original
            ? preserved
              ? "保留原生错误正文"
              : "保留原始文本，包装为当前协议"
            : "协议结构自动生成"}
        </span>
      </div>
      <pre>{JSON.stringify(body, null, 2)}</pre>
    </div>
  );
}
