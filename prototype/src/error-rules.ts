// Final response mapping is independent of adapter classification and Key scheduling.
export type ErrorCategory = "quota" | "auth" | "model" | "rate_limit" | "other";
export type LocalReason =
  | "total_timeout"
  | "no_available_key"
  | "connect_failed"
  | "internal_error";
export type FinalError = {
  source: "downstream" | "local";
  category: ErrorCategory;
  status?: number;
  code: string;
  body: string;
  localReason?: LocalReason;
};
export type ErrorRule = {
  id: string;
  name: string;
  enabled: boolean;
  builtin?: "quota";
  source: FinalError["source"];
  category?: ErrorCategory;
  statuses: number[];
  codes: string[];
  contains: string[];
  localReasons: LocalReason[];
  message: string;
};
export type QuotaOverride = {
  errorMode: "inherit" | "custom" | "off";
  errorMessage: string;
};
export type RuleTestSeed = {
  error: FinalError;
  channelId: string;
  requestId: string;
};
export const categoryLabels: Record<ErrorCategory, string> = {
  quota: "适配器已确认欠费",
  auth: "鉴权失败",
  model: "模型不可用",
  rate_limit: "限流",
  other: "其他错误",
};
export const localLabels: Record<LocalReason, string> = {
  total_timeout: "请求总超时",
  no_available_key: "开始时没有可用 Key",
  connect_failed: "下游连接失败",
  internal_error: "网关内部错误",
};
export const defaultRules: ErrorRule[] = [
  {
    id: "builtin_quota",
    name: "欠费最终失败",
    enabled: true,
    builtin: "quota",
    source: "downstream",
    category: "quota",
    statuses: [],
    codes: [],
    contains: [],
    localReasons: [],
    message: "当前服务暂不可用，请稍后重试。",
  },
  {
    id: "downstream_auth",
    name: "下游鉴权失败",
    enabled: true,
    source: "downstream",
    statuses: [401],
    codes: [],
    contains: [],
    localReasons: [],
    message: "下游认证异常，请联系管理员。",
  },
  {
    id: "model_code",
    name: "模型不可用（错误码）",
    enabled: true,
    source: "downstream",
    statuses: [],
    codes: ["model_not_found"],
    contains: [],
    localReasons: [],
    message: "当前模型暂不可用，请稍后重试。",
  },
  {
    id: "model_text",
    name: "模型不可用（正文）",
    enabled: true,
    source: "downstream",
    statuses: [],
    codes: [],
    contains: ["no available channel for model", "model not found"],
    localReasons: [],
    message: "当前模型暂不可用，请稍后重试。",
  },
  {
    id: "rate_limited",
    name: "请求频率过高",
    enabled: true,
    source: "downstream",
    statuses: [429],
    codes: [],
    contains: [],
    localReasons: [],
    message: "当前请求较多，请稍后重试。",
  },
  {
    id: "request_timeout",
    name: "请求总超时",
    enabled: true,
    source: "local",
    statuses: [],
    codes: [],
    contains: [],
    localReasons: ["total_timeout"],
    message: "请求处理超时，请稍后重试。",
  },
  {
    id: "no_keys",
    name: "没有可用 Key",
    enabled: true,
    source: "local",
    statuses: [],
    codes: [],
    contains: [],
    localReasons: ["no_available_key"],
    message: "当前没有可用的服务凭证，请联系管理员。",
  },
];
export function validateRules(rules: ErrorRule[], global = false): string {
  if (rules.length > 64) return "每个作用域最多配置 64 条规则。";
  if (new Set(rules.map((r) => r.id)).size !== rules.length)
    return "规则 ID 不能重复。";
  if (global && rules.filter((r) => r.builtin === "quota").length !== 1)
    return "必须保留一条内置欠费规则。";
  for (const r of rules) {
    const prefix = r.name || "未命名规则";
    if (!r.name.trim() || r.name.length > 80)
      return "规则名称必填，最多 80 个字符。";
    if (!r.message.trim() || new TextEncoder().encode(r.message).length > 1024)
      return `${prefix}：返回消息必填，最多 1024 UTF-8 字节。`;
    if (
      r.builtin &&
      (r.builtin !== "quota" ||
        r.id !== "builtin_quota" ||
        r.source !== "downstream" ||
        r.category !== "quota" ||
        r.statuses.length ||
        r.codes.length ||
        r.contains.length ||
        r.localReasons.length)
    )
      return "内置欠费规则的匹配条件不可修改。";
    if (!global && r.builtin)
      return "渠道通过继承、覆盖或关闭内置欠费规则配置消息。";
    if (r.statuses.some((s) => !Number.isInteger(s) || s < 100 || s > 599))
      return `${prefix}：原始状态码应为 100–599 的整数。`;
    if (
      [r.statuses, r.codes, r.contains, r.localReasons].some(
        (a) => a.length > 16,
      ) ||
      [...r.codes, ...r.contains].some(
        (s) => !s.trim() || new TextEncoder().encode(s).length > 256,
      )
    )
      return `${prefix}：每种条件最多 16 个值，每个文本值最多 256 字节。`;
    if (r.source === "local") {
      if (
        !r.localReasons.length ||
        r.localReasons.some((x) => !(x in localLabels)) ||
        r.category ||
        r.statuses.length ||
        r.codes.length ||
        r.contains.length
      )
        return `${prefix}：本地错误需要选择原因，不能混用下游匹配条件。`;
    } else if (r.source === "downstream") {
      if (
        r.localReasons.length ||
        (r.category && !(r.category in categoryLabels))
      )
        return `${prefix}：下游错误条件不合法。`;
      if (
        !r.category &&
        !r.statuses.length &&
        !r.codes.length &&
        !r.contains.length
      )
        return `${prefix}：至少填写一个匹配条件，不能全部留空。`;
    } else return `${prefix}：错误来源不合法。`;
  }
  return "";
}
export function matchesRule(r: ErrorRule, e: FinalError): boolean {
  if (!r.enabled || r.source !== e.source) return false;
  if (e.source === "local")
    return !!e.localReason && r.localReasons.includes(e.localReason);
  return (
    (!r.category || r.category === e.category) &&
    (!r.statuses.length ||
      (e.status !== undefined && r.statuses.includes(e.status))) &&
    (!r.codes.length || r.codes.includes(e.code)) &&
    (!r.contains.length ||
      r.contains.some((s) => e.body.toLowerCase().includes(s.toLowerCase())))
  );
}
export type RuleResolution = {
  rule: ErrorRule | null;
  origin: "渠道" | "全局" | "默认";
  message: string;
  code: string;
  replaced: boolean;
  reason: string;
};
export function resolveError(
  e: FinalError,
  globals: ErrorRule[],
  channelRules: ErrorRule[] = [],
  override?: QuotaOverride,
): RuleResolution {
  const raw = (reason: string): RuleResolution => ({
    rule: null,
    origin: "默认",
    message: e.body || "下游返回了错误。",
    code: e.code || "downstream_error",
    replaced: false,
    reason,
  });
  if (e.source === "downstream" && e.category === "quota") {
    if (override?.errorMode === "off")
      return raw("渠道关闭欠费替换；不再匹配其他规则，保留原错误。");
    if (override?.errorMode === "custom") {
      const rule: ErrorRule = {
        ...defaultRules[0],
        id: "channel_quota_override",
        message: override.errorMessage,
        name: "欠费最终失败（渠道覆盖）",
      };
      return {
        rule,
        origin: "渠道",
        message: rule.message,
        code: "quota_exhausted",
        replaced: true,
        reason: "渠道内置欠费覆盖优先。",
      };
    }
    if (!globals.find((r) => r.builtin === "quota")?.enabled)
      return raw("全局欠费替换已关闭；保留原错误，不落入其他宽泛规则。");
  }
  const buffer = new Uint8Array(32768);
  const { written } = new TextEncoder().encodeInto(
    e.body.slice(0, 32768),
    buffer,
  );
  const matchError = {
    ...e,
    body: new TextDecoder().decode(buffer.subarray(0, written)),
  };
  for (const [origin, rules] of [
    ["渠道", channelRules],
    ["全局", globals],
  ] as const) {
    const rule = rules.find((r) => matchesRule(r, matchError));
    if (rule)
      return {
        rule,
        origin,
        message: rule.message,
        code:
          rule.builtin === "quota" ? "quota_exhausted" : `gateway_${rule.id}`,
        replaced: true,
        reason: "按列表顺序命中第一条；不再检查后续规则。",
      };
  }
  if (e.source === "downstream") return raw("未命中规则，保留下游原错误内容。");
  const reason = e.localReason || "internal_error";
  return {
    rule: null,
    origin: "默认",
    message: {
      total_timeout: "请求处理超时，请稍后重试。",
      no_available_key: "当前没有可用 Key。",
      connect_failed: "无法连接下游服务。",
      internal_error: "网关内部错误。",
    }[reason],
    code: `gateway_${reason}`,
    replaced: false,
    reason: "未命中规则，使用本地固定错误；不会返回前一次下游错误。",
  };
}
export function errorEnvelope(protocol: string, message: string, code: string) {
  if (protocol === "Messages")
    return { type: "error", error: { type: "api_error", message } };
  if (protocol === "Gemini")
    return { error: { code: 503, message, status: "UNAVAILABLE" } };
  return { error: { message, type: "server_error", param: null, code } };
}
export function ruleSummary(r: ErrorRule) {
  if (r.source === "local")
    return r.localReasons.map((x) => localLabels[x]).join(" / ");
  return (
    [
      r.category && categoryLabels[r.category],
      r.statuses.length && `HTTP ${r.statuses.join(" / ")}`,
      r.codes.length && `错误码：${r.codes.join(" / ")}`,
      r.contains.length && `正文包含：${r.contains.join(" / ")}`,
    ]
      .filter(Boolean)
      .join(" 且 ") || "未配置条件"
  );
}
