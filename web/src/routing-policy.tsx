import type { RoutingLimit, RoutingPolicy } from "./contracts";

export const responsesRestriction =
  "使用 previous_response_id 的连续请求固定原渠道、原目标模型和原 Key，不适用换 Key 或跨渠道切换。原身份不可用时需恢复原身份，或由客户端新建会话。无既有状态的新请求可正常调度。";
export const draftConversationImpact =
  "此操作保存并生效后，可能影响已有 Responses 续接；续接固定原渠道、原目标和原 Key，不能自动切换。继续吗？";
export function defaultRoutingPolicy(): RoutingPolicy {
  return {
    mode: "failover",
    max_channels: { mode: "limited", max: 3 },
    max_keys_per_channel: { mode: "limited", max: 2 },
    max_calls: { mode: "limited", max: 6 },
    total_seconds: 900,
    triggers: {
      quota: true,
      rate_limit: true,
      temporary_unavailable: true,
      model_unavailable: true,
      connect_before_send: true,
      ambiguous_transport: false,
    },
  };
}
export function policySummary(p?: RoutingPolicy) {
  if (!p) return "未记录";
  if (p.mode === "legacy") return "兼容原策略";
  const count = (l?: RoutingLimit) =>
    l?.mode === "all" ? "全部" : (l?.max ?? "未记录");
  return `${count(p.max_channels)} 渠道 / 每渠道 ${count(p.max_keys_per_channel)} Key / 共 ${count(p.max_calls)} 调用 / ${p.total_seconds} 秒`;
}
export function ModelRoutingPolicy({
  value,
  onChange,
  responses,
  maxSeconds,
  targetPriority = false,
}: {
  value: RoutingPolicy;
  onChange: (v: RoutingPolicy) => void;
  responses: boolean;
  maxSeconds: number | null;
  targetPriority?: boolean;
}) {
  const limits = [
    ["max_channels", "最多渠道", 200, 3],
    ["max_keys_per_channel", "每渠道最多 Key", 100000, 2],
    ["max_calls", "整次最多调用", 100000, 6],
  ] as const;
  return (
    <section className="model-basic-policy" aria-label="模型基本配置">
      <div className="policy-title">
        <strong>基本配置 · 尝试预算</strong>
        <label className="compact-field">
          执行模式
          <select
            aria-label="模型执行模式"
            value={value.mode}
            onChange={(e) =>
              onChange(
                e.target.value === "legacy"
                  ? { mode: "legacy" }
                  : defaultRoutingPolicy(),
              )
            }
          >
            <option value="failover">跨渠道故障切换</option>
            <option value="legacy">兼容原策略</option>
          </select>
        </label>
      </div>
      {value.mode === "legacy" ? (
        <p className="hint">
          兼容原策略：先选一个渠道，明确欠费只在该渠道换
          Key。次数与总时长来自系统设置，可在渠道中覆盖。选择“跨渠道故障切换”后填入新默认预算，保存并生效后生效。
        </p>
      ) : (
        <>
          <div className="model-budget-grid">
            {limits.map(([field, label, max, initial]) => {
              const limit = value[field]!;
              return (
                <label key={field}>
                  {label}
                  <span className="budget-inputs">
                    <select
                      aria-label={`${label}模式`}
                      value={limit.mode}
                      onChange={(e) =>
                        onChange({
                          ...value,
                          [field]:
                            e.target.value === "all"
                              ? { mode: "all" }
                              : { mode: "limited", max: initial },
                        })
                      }
                    >
                      <option value="limited">限制数量</option>
                      <option value="all">全部候选</option>
                    </select>
                    {limit.mode === "limited" && (
                      <input
                        aria-label={label}
                        type="number"
                        min={1}
                        max={max}
                        value={limit.max ?? ""}
                        onChange={(e) =>
                          onChange({
                            ...value,
                            [field]: {
                              mode: "limited",
                              max: Number(e.target.value),
                            },
                          })
                        }
                      />
                    )}
                  </span>
                </label>
              );
            })}
            <label>
              整次总时长（秒）
              <input
                aria-label="模型整次总时长"
                type="number"
                min={1}
                max={maxSeconds ?? undefined}
                value={value.total_seconds ?? ""}
                onChange={(e) =>
                  onChange({ ...value, total_seconds: Number(e.target.value) })
                }
              />
            </label>
          </div>
          <p className="hint">
            次数包含首次，仅约束一次进入 Silver Moon Gate 的 HTTP
            请求；全部仍受其他次数与总时限限制。最多 1
            个渠道表示不跨渠道。总时长包含排队、读取与流传输，切换不重置。
            {maxSeconds !== null && `服务端上限 ${maxSeconds} 秒。`}
          </p>
          {targetPriority && <p className="hint">渠道内优先按配置的原始 HTTP 状态码切换目标；下方高级条件仅决定跨渠道切换。明确欠费先换当前目标的 Key；所有尝试共用这里的预算。</p>}
          <details className="routing-triggers">
            <summary>高级 · 故障切换条件</summary>
            <div className="trigger-grid">
              {(
                [
                  ["quota", "明确欠费：先换本渠道 Key，受限后换渠道"],
                  ["rate_limit", targetPriority ? "限流：目标用尽后允许换渠道，不等待" : "限流：直接换渠道，不等待"],
                  [
                    "temporary_unavailable",
                    targetPriority ? "502 / 503 / 504 或明确过载：目标用尽后允许换渠道" : "502 / 503 / 504 或明确过载：直接换渠道",
                  ],
                  ["model_unavailable", targetPriority ? "适配器明确模型不可用：允许换渠道" : "适配器明确模型不可用：直接换渠道"],
                  [
                    "connect_before_send",
                    "明确未发送业务请求的连接失败：换渠道",
                  ],
                  ["ambiguous_transport", "模糊传输 / 首响应超时：允许换渠道"],
                ] as const
              ).map(([field, label]) => (
                <label className="checkbox-label" key={field}>
                  <input
                    type="checkbox"
                    aria-label={label}
                    checked={value.triggers![field]}
                    onChange={(e) =>
                      onChange({
                        ...value,
                        triggers: {
                          ...value.triggers!,
                          [field]: e.target.checked,
                        },
                      })
                    }
                  />
                  {label}
                </label>
              ))}
            </div>
            <p className="hint">
              关闭欠费切换不影响欠费识别；只有未开启“禁止自动停用”的 Key 会自动停用。模糊传输默认关闭，开启可能重复执行、重复计费；502
              等故障切换也不能保证下游未执行。仅输出心跳时仍按配置切换；输出角色、响应ID、文本等业务事件后不再切换。纯心跳阶段从HTTP 200开始响应，最终失败以流内错误返回。鉴权、参数、协议及证书错误沿用原有处理规则。
            </p>
          </details>
        </>
      )}
      {responses && (
        <p className="responses-restriction" role="note">
          {responsesRestriction}
        </p>
      )}
    </section>
  );
}
