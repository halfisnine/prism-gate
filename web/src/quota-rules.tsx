import type { Adapter, QuotaRule } from "./contracts";
export function QuotaRulesEditor({
  adapter,
  value,
  onChange,
}: {
  adapter: Adapter;
  value: QuotaRule[];
  onChange: (rules: QuotaRule[]) => void;
}) {
  const update = (i: number, patch: Partial<QuotaRule>) =>
    onChange(value.map((r, n) => (n === i ? { ...r, ...patch } : r)));
  return (
    <details className="quota-rule-editor">
      <summary>欠费识别补充规则（{value.length}/16）</summary>
      <p className="hint">
        {adapter === "newapi"
          ? "内置特征来自已核对的 Silvermoon 源码样本，不保证所有 NewAPI 版本一致。"
          : "当前适配器尚无已验证的内置欠费特征，可按实际错误配置补充规则。"}
        仅明确欠费才停用 Key；这里的识别规则与错误响应改写分开保存。
      </p>
      {value.map((r, i) => (
        <fieldset key={r.id}>
          <legend>补充规则 {i + 1}</legend>
          <div className="form-grid">
            <label>
              欠费原因
              <select
                aria-label={`规则${i + 1}欠费原因`}
                value={r.reason}
                onChange={(e) => update(i, { reason: e.target.value })}
              >
                <option value="balance">账号余额不足</option>
                <option value="key_quota">Key 额度耗尽</option>
                <option value="preconsume">明确预扣不足</option>
              </select>
            </label>
            <label>
              HTTP 状态（逗号分隔，空为不限）
              <input
                aria-label={`规则${i + 1}状态`}
                value={(r.statuses || []).join(",")}
                onChange={(e) =>
                  update(i, {
                    statuses: e.target.value
                      ? e.target.value.split(",").map(Number)
                      : [],
                  })
                }
              />
            </label>
          </div>
          <label>
            错误码（逗号分隔，空为不限）
            <input
              aria-label={`规则${i + 1}错误码`}
              value={(r.codes || []).join(",")}
              onChange={(e) =>
                update(i, {
                  codes: e.target.value
                    .split(",")
                    .map((s) => s.trim())
                    .filter(Boolean),
                })
              }
            />
          </label>
          <label>
            明确欠费消息
            <input
              aria-label={`规则${i + 1}消息`}
              maxLength={256}
              value={r.message}
              onChange={(e) => update(i, { message: e.target.value })}
            />
          </label>
          <div className="inline-actions">
            <label className="checkbox-label">
              <input
                type="checkbox"
                checked={r.enabled}
                onChange={(e) => update(i, { enabled: e.target.checked })}
              />
              启用识别
            </label>
            <label className="checkbox-label">
              <input
                type="checkbox"
                checked={r.regex}
                onChange={(e) => update(i, { regex: e.target.checked })}
              />
              使用有界 RE2 正则
            </label>
            <button onClick={() => onChange(value.filter((_, n) => n !== i))}>
              删除补充规则
            </button>
          </div>
        </fieldset>
      ))}
      <p className="hint">
        状态、错误码及消息同时满足才命中；消息默认完整相等。正则须以 ^
        开头并有至少12字节固定前缀；不支持脚本、回溯引用或宽泛 quota/balance
        关键词。
      </p>
      <button
        className="button"
        disabled={value.length >= 16}
        onClick={() =>
          onChange([
            ...value,
            {
              id: `cq_${crypto.randomUUID()}`,
              enabled: true,
              message: "",
              regex: false,
              reason: "balance",
            },
          ])
        }
      >
        添加欠费识别规则
      </button>
    </details>
  );
}
