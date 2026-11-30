import { useEffect, useRef, useState } from "react";
import { send } from "./api";
import { Modal } from "./ui";
import type { Adapter, QuotaRule, QuotaPreviewResult } from "./contracts";

export type QuotaSample = {
  status: number;
  body: string;
  incomplete?: boolean;
};
const names: Record<string, string> = {
  balance: "账户余额不足",
  key_quota: "Key 额度不足",
  preconsume: "预扣额度不足",
};
const values = (s: string) =>
  s
    .split(/[,，\n]+/)
    .map((v) => v.trim())
    .filter(Boolean);

export function QuotaRuleTester({
  credential,
  adapter,
  rules,
  seed,
}: {
  credential: string;
  adapter: Adapter;
  rules: QuotaRule[];
  seed?: QuotaSample;
}) {
  const [status, setStatus] = useState(seed?.status ?? 403);
  const [body, setBody] = useState(
    seed?.body ??
      '{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}',
  );
  const [incomplete, setIncomplete] = useState(seed?.incomplete ?? false);
  useEffect(() => {
    if (seed) {
      setStatus(seed.status);
      setBody(seed.body);
      setIncomplete(seed.incomplete ?? false);
    }
  }, [seed]);
  const [result, setResult] = useState<QuotaPreviewResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const revision = JSON.stringify([adapter, rules, status, body, incomplete]);
  const current = useRef(revision);
  current.current = revision;
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  useEffect(() => {
    setResult(null);
    setError("");
  }, [revision]);
  async function test() {
    const requested = revision;
    setBusy(true);
    setError("");
    setResult(null);
    try {
      const r = await send<QuotaPreviewResult>(
        "quota-rules/preview",
        credential,
        "POST",
        { adapter, rules, status, body, incomplete },
      );
      if (active.current && current.current === requested) setResult(r);
    } catch (e) {
      if (active.current && current.current === requested) setError(String(e));
    } finally {
      if (active.current) setBusy(false);
    }
  }
  return (
    <section className="rule-tester" aria-label="欠费识别测试">
      <h3>测试欠费识别</h3>
      <p className="hint">
        使用当前规则副本，无服务商调用、不启停
        Key、不保存配置。可粘贴真实错误，或从请求日志带入失败尝试。
      </p>
      <label>
        HTTP 状态码
        <input
          aria-label="欠费测试状态"
          type="number"
          value={status}
          onChange={(e) => setStatus(Number(e.target.value))}
        />
      </label>
      <label>
        服务商原始错误正文
        <textarea
          aria-label="欠费测试正文"
          rows={5}
          value={body}
          onChange={(e) => setBody(e.target.value)}
        />
      </label>
      <label className="checkbox-label">
        <input
          type="checkbox"
          checked={incomplete}
          onChange={(e) => setIncomplete(e.target.checked)}
        />
        样本已截断或不完整
      </label>
      <button className="button" disabled={busy} onClick={() => void test()}>
        {busy ? "测试中…" : "执行欠费识别测试"}
      </button>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {result && (
        <div className="rule-test-result" aria-label="欠费识别测试结果">
          <strong>
            {result.matched
              ? `已确认${names[result.reason] || "欠费"}`
              : "未确认欠费"}
          </strong>
          <p>{result.explanation}</p>
          {result.matched && (
            <p>
              命中规则：{result.rule_name} · {result.rule_id}
            </p>
          )}
          {!!Object.keys(result.evidence).length && (
            <details>
              <summary>查看实际匹配依据</summary>
              <pre>{JSON.stringify(result.evidence, null, 2)}</pre>
            </details>
          )}
        </div>
      )}
    </section>
  );
}

export function QuotaRulesEditor({
  credential,
  adapter,
  value,
  onChange,
  onEditingChange,
}: {
  credential: string;
  adapter: Adapter;
  value: QuotaRule[];
  onChange: (rules: QuotaRule[]) => void;
  onEditingChange?: (editing: boolean) => void;
}) {
  const [testOpen, setTestOpen] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<QuotaRule | null>(null);
  const [statuses, setStatuses] = useState("");
  const [codes, setCodes] = useState("");
  useEffect(() => {
    onEditingChange?.(!!editing);
    return () => onEditingChange?.(false);
  }, [!!editing, onEditingChange]);
  function open(rule?: QuotaRule) {
    setError("");
    setStatuses((rule?.statuses || []).join(", "));
    setCodes((rule?.codes || []).join(", "));
    setEditing(
      rule
        ? structuredClone(rule)
        : {
            id: `cq_${crypto.randomUUID()}`,
            name: "新欠费规则",
            enabled: true,
            message: "",
            regex: false,
            reason: "balance",
          },
    );
  }
  async function stage() {
    if (!editing) return;
    setBusy(true);
    setError("");
    try {
      const rule = {
        ...editing,
        statuses: values(statuses).map(Number),
        codes: values(codes),
      };
      const next = value.some((r) => r.id === rule.id)
        ? value.map((r) => (r.id === rule.id ? rule : r))
        : [...value, rule];
      await send<QuotaPreviewResult>(
        "quota-rules/preview",
        credential,
        "POST",
        {
          adapter,
          rules: next,
          status: 403,
          body: "{}",
          incomplete: false,
        },
      );
      onChange(next);
      setEditing(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "规则校验失败。");
    } finally {
      setBusy(false);
    }
  }
  const current = useRef("");
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  current.current = JSON.stringify([adapter, value]);
  const update = (i: number, patch: Partial<QuotaRule>) =>
    onChange(value.map((r, n) => (n === i ? { ...r, ...patch } : r)));
  function move(i: number, step: number) {
    const next = [...value];
    [next[i], next[i + step]] = [next[i + step], next[i]];
    onChange(next);
  }
  async function adopt() {
    const requested = current.current;
    setBusy(true);
    setError("");
    try {
      const defaults = await send<QuotaRule[]>(
        "quota-rules/defaults",
        credential,
        "POST",
        { adapter },
      );
      if (!active.current || current.current !== requested) return;
      const extra = defaults.filter((r) => !value.some((v) => v.id === r.id));
      if (value.length + extra.length > 32)
        throw Error("采用预置规则后超过32条，请先整理现有规则。");
      if (!extra.length) {
        setError(
          defaults.length
            ? "适用预置规则已存在，现有编辑及关闭状态已保留。"
            : "此渠道类型尚无经过验证的预置规则，请按实际错误添加。",
        );
        return;
      }
      onChange([...value, ...extra]);
    } catch (e) {
      if (active.current && current.current === requested) setError(String(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="quota-rule-editor" aria-label="欠费识别规则">
      <div className="inline-actions">
        <h3>欠费识别规则（{value.length}/32）</h3>
        <button className="button" onClick={() => setTestOpen(!testOpen)}>
          测试欠费识别
        </button>
        <button className="button" disabled={busy} onClick={() => void adopt()}>
          采用适用预置规则
        </button>
      </div>
      <p className="hint">
        仅明确欠费才停用当前
        Key；是否继续尝试由模型策略和请求状态决定。关闭或删除规则后不再按该规则识别。所有修改需保存草稿并发布。
      </p>
      {error && !editing && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!value.length && (
        <p className="hint">
          尚无欠费识别规则，此渠道不会因欠费识别自动停用 Key。
        </p>
      )}
      {value.map((r, i) => (
        <article key={r.id} className="quota-rule-card">
          <div className="quota-rule-summary">
            <div>
              <strong>
                {i + 1}. {r.name || r.id}
              </strong>
              <small>
                {r.preset ? "系统预置 · " : ""}
                {names[r.reason]}
              </small>
              <p>
                匹配条件：HTTP {(r.statuses || []).join(" / ") || "不限"} ·
                业务码 {(r.codes || []).join(" / ") || "不限"}
              </p>
              <p className="quota-message">
                {r.regex ? "正则" : "完整匹配"}：{r.message}
              </p>
            </div>
            <div className="inline-actions">
              <label className="checkbox-label">
                <input
                  type="checkbox"
                  aria-label={`启用欠费规则 ${r.name || r.id}`}
                  checked={r.enabled}
                  onChange={(e) => update(i, { enabled: e.target.checked })}
                />
                启用
              </label>
              <button
                className="button"
                aria-label={`编辑欠费规则 ${r.name || r.id}`}
                onClick={() => open(r)}
              >
                编辑
              </button>
              <button
                className="button"
                aria-label={`上移欠费规则${i + 1}`}
                disabled={i === 0}
                onClick={() => move(i, -1)}
              >
                上移
              </button>
              <button
                className="button"
                aria-label={`下移欠费规则${i + 1}`}
                disabled={i === value.length - 1}
                onClick={() => move(i, 1)}
              >
                下移
              </button>
              <button
                className="text-link danger"
                onClick={() => onChange(value.filter((_, n) => n !== i))}
              >
                删除欠费规则
              </button>
            </div>
          </div>
        </article>
      ))}
      <button
        className="button"
        disabled={value.length >= 32 || busy}
        onClick={() => open()}
      >
        添加欠费识别规则
      </button>
      {editing &&
        (() => {
          const r = editing,
            i = Math.max(
              0,
              value.findIndex((v) => v.id === r.id) < 0
                ? value.length
                : value.findIndex((v) => v.id === r.id),
            );
          const patch = (change: Partial<QuotaRule>) => {
            setEditing({ ...r, ...change });
            setError("");
          };
          return (
            <Modal
              title={
                value.some((v) => v.id === r.id)
                  ? "编辑欠费识别规则"
                  : "新增欠费识别规则"
              }
              className="error-rule-modal"
              onClose={() => {
                if (!busy) {
                  setEditing(null);
                  setError("");
                }
              }}
            >
              <section className="rule-editor" aria-label="编辑欠费规则">
                {error && (
                  <div role="alert" className="error">
                    {error}
                  </div>
                )}
                <fieldset
                  className="rule-edit-fields"
                  disabled={busy}
                  aria-label={`欠费规则${i + 1}`}
                >
                  <label>
                    规则名称
                    <input
                      aria-label={`规则${i + 1}名称`}
                      value={r.name || ""}
                      maxLength={80}
                      onChange={(e) => patch({ name: e.target.value })}
                    />
                  </label>
                  <div className="form-grid">
                    <label>
                      欠费原因
                      <select
                        aria-label={`规则${i + 1}欠费原因`}
                        value={r.reason}
                        onChange={(e) => patch({ reason: e.target.value })}
                      >
                        {Object.entries(names).map(([v, n]) => (
                          <option key={v} value={v}>
                            {n}
                          </option>
                        ))}
                      </select>
                    </label>
                    <label>
                      HTTP 状态码（空为不限）
                      <input
                        aria-label={`规则${i + 1}状态`}
                        value={statuses}
                        onChange={(e) => setStatuses(e.target.value)}
                      />
                    </label>
                  </div>
                  <label>
                    业务错误码（逗号或换行分隔，空为不限）
                    <textarea
                      aria-label={`规则${i + 1}错误码`}
                      rows={2}
                      value={codes}
                      onChange={(e) => setCodes(e.target.value)}
                    />
                  </label>
                  <label>
                    明确欠费信息
                    <input
                      aria-label={`规则${i + 1}消息`}
                      value={r.message}
                      maxLength={256}
                      onChange={(e) => patch({ message: e.target.value })}
                    />
                  </label>
                  <div className="form-grid">
                    <label>
                      匹配方式
                      <select
                        aria-label={`规则${i + 1}匹配方式`}
                        value={r.regex ? "regex" : "exact"}
                        onChange={(e) =>
                          patch({
                            regex: e.target.value === "regex",
                            positive_capture:
                              e.target.value === "regex"
                                ? r.positive_capture
                                : undefined,
                          })
                        }
                      >
                        <option value="exact">完整匹配</option>
                        <option value="regex">受限正则（高级）</option>
                      </select>
                    </label>
                    <label className="checkbox-label">
                      <input
                        aria-label={`规则${i + 1}忽略大小写`}
                        type="checkbox"
                        checked={r.ignore_case || false}
                        onChange={(e) =>
                          patch({ ignore_case: e.target.checked })
                        }
                      />
                      忽略错误信息大小写
                    </label>
                  </div>
                  {r.regex && (
                    <>
                      <p className="hint">
                        正则以 ^
                        开头，包含至少12字节必需固定文本。只使用明确欠费特征，不以普通403、429或
                        quota/balance 单词判断欠费。
                      </p>
                      <label>
                        正整数捕获组（可选，高级）
                        <input
                          aria-label={`规则${i + 1}正整数捕获组`}
                          value={r.positive_capture || ""}
                          onChange={(e) =>
                            patch({
                              positive_capture: e.target.value || undefined,
                            })
                          }
                        />
                      </label>
                      <p className="hint">
                        填写正则中的命名组，例如
                        need；该组必须是大于0的64位整数，零、负数和溢出不会命中。
                      </p>
                    </>
                  )}
                  <p className="hint">
                    命中后的固定动作：确认欠费并按状态版本保护停用当前
                    Key。HTTP、业务错误码及信息同时满足；同字段多值任一满足。规则
                    ID：
                    {r.id}
                  </p>
                  <div className="inline-actions">
                    <label className="checkbox-label">
                      <input
                        aria-label={`启用欠费规则 ${r.name || r.id}`}
                        type="checkbox"
                        checked={r.enabled}
                        onChange={(e) => patch({ enabled: e.target.checked })}
                      />
                      启用识别
                    </label>
                  </div>
                  <div className="rule-editor-footer">
                    <span className="hint">先暂存规则，再保存草稿并发布。</span>
                    <button
                      className="button"
                      onClick={() => {
                        setEditing(null);
                        setError("");
                      }}
                    >
                      取消编辑规则
                    </button>
                    <button className="primary" onClick={() => void stage()}>
                      暂存规则
                    </button>
                  </div>
                </fieldset>
              </section>
            </Modal>
          );
        })()}
      {testOpen && (
        <QuotaRuleTester
          credential={credential}
          adapter={adapter}
          rules={value}
        />
      )}
    </section>
  );
}
