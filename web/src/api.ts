export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}
export const adminUnauthorizedEvent = "prismgate:admin-unauthorized";
export async function send<T>(
  path: string,
  key: string,
  method = "GET",
  payload?: unknown,
  timeoutMS = 10000,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(`/api/admin/${path.startsWith("legacy/") ? path.slice(7) : `live/${path}`}`, {
    method,
    body: payload === undefined ? undefined : JSON.stringify(payload),
    headers: {
      Authorization: `Bearer ${key}`,
      ...(payload === undefined ? {} : { "Content-Type": "application/json" }),
    },
    credentials: "omit",
    cache: "no-store",
    signal: signal
      ? AbortSignal.any([signal, AbortSignal.timeout(timeoutMS)])
      : AbortSignal.timeout(timeoutMS),
  }).catch((e: unknown) => {
    if(method!=='GET'&&path.endsWith('/auto-disable-protection'))throw new Error('保护设置结果暂未确认，选项已保留。请重新读取Key状态核对后再决定是否重试。');
    const mutation = method !== "GET" && /^(draft$|channels(?:\/[^/]+)?$|models(?:\/[^/]+(?:\/reference)?)?$|keys\/(?:import|[^/]+(?:\/replace)?)$|prices(?:\/apply)?$|models\/batch-mapping\/apply$|prices\/reference-batch\/apply$|history\/restore$|channels\/[^/]+\/quality-source$)/.test(path);
    if (mutation) throw new Error("保存结果暂未确认，输入已保留。请刷新并核对当前生效配置，再决定是否重新提交。");
    throw e;
  });
  if (response.status === 401)
    window.dispatchEvent(
      new CustomEvent(adminUnauthorizedEvent, { detail: key }),
    );
  const body = await response.json();
  if (!response.ok)
    throw new ApiError(response.status, managementMessage(body.error));
  return body.data as T;
}
export function get<T>(
  path: string,
  key: string,
  signal?: AbortSignal,
): Promise<T> {
  return send<T>(path, key, "GET", undefined, 10000, signal);
}
import type { OperationsStatus } from "./contracts";
export type { Draft, Release } from "./contracts";
export type Runtime = {
  operations: OperationsStatus;
  version: string;
  go_version: string;
  mode: string;
  database: string;
  database_tls: boolean;
  cluster_status: {
    mode: string;
    cluster_id?: string;
    instance_id?: string;
    auth_epoch?: number;
    maintenance: boolean;
    identity_matches: boolean;
  };
  uptime_seconds: number;
  heap_alloc_bytes: number;
  goroutines: number;
  active_version_id: number;
  sampled_at: string;
  admin_ready: boolean;
  inference_ready: boolean;
  max_request_duration_seconds: number;
};

function managementMessage(error?: {
  message?: string;
  fields?: Array<{ field: string; code: string }>;
}): string {
  const messages: Record<string, string> = {
    resources_released:
      "此历史版本的资源已释放，不能回滚。请根据需要重新配置模型、Key与IP。",
    referenced_by_model: "此渠道仍被模型引用。修改协议或删除渠道前，请先在模型编排中处理对应渠道关联。",
    referenced_by_key: "此渠道的 Key 池仍有成员，请先退役所有 Key，再删除渠道。",
    missing_price: "报价不完整，请在模型与报价中补齐所有适用价格后再保存。",
    confirmation_required:
      "免费报价尚未确认，请在模型与报价中明确确认后再保存。",
    invalid_reference_or_duplicate:
      "模型引用不存在或重复，请检查渠道与模型配置。",
    not_found: "配置引用的凭证不存在，请检查Key成员或历史版本。",
    address_still_bound: "该IP仍被Key绑定，不能直接移除。请先处理绑定。",
    historical_reference: "该IP仍被历史配置引用，暂时不能移除。",
    no_free_ip:
      "没有可用于换绑的空闲IP，请先补充地址。已有绑定及旧配置占用保留。",
    reserved_by_other_key: "该IP仍由另一个Key占用，请使用其他地址。",
    invalid_or_protected: "请求头名称无效或属于认证、传输、IP专用字段。",
    duplicate: "名称或凭证重复，请检查后重试。",
    incomplete_quote_basis:"建议报价的来源依据不完整，请重新计算采用，或恢复后明确填写人工报价。",
    inconsistent_mapping_identity:"目标映射已变化，请核对处理方式后重新预览。",
    duplicate_target:"同一模型组含重复的渠道目标，请移除重复候选。",
    conflicting_model_group_prices:"同一对外模型只能保存一份正式报价，请统一模型组金额。",
    conflicting_model_group_protocols:"同名新模型的协议配置不一致，请统一后保存。",
    inactive_model:"模型组没有实际操作行，请核对选择和跳过状态。",
    duplicate_or_invalid_target: "目标模型名称无效或重复，请检查目标路由。",
    duplicate_or_invalid_id: "目标路由标识重复，请刷新后重新编辑。",
    foreign_or_unknown: "目标路由不属于当前模型和渠道，请重新添加目标。",
    channel_mismatch: "所选协议不在渠道声明的能力范围内。",
    no_enabled_target: "至少需要一条启用的目标路由。",
    invalid_weight: "目标权重必须为1至1000000之间的整数。",
    overflow_or_invalid: "调价结果超出允许范围，请减小金额或倍数。",
    invalid_or_mixed_billing: "Token报价和按次报价需要分别调整。",
    missing_or_duplicate: "所选模型不存在或重复，请刷新后重新选择。",
  };
  const field = error?.fields?.[0];
  if(field?.field==="quote_adjustment") return "定价调整无效：请填写最多9位小数的加减金额，选择适用价格项，并确保结果不为负数或超出范围。";
  if (field?.field === "quality_source") {
    const qualityMessages: Record<string,string> = {
      invalid_source_or_range: "请选择 NewAPI 性能统计，范围支持 1、3、6、12、24 小时和 7 天。",
      invalid_url: "质量接口需填写完整的 http/https 地址；请移除地址中的查询参数、账号或密码。统计范围通过页面选择。",
      invalid_summary_path: "质量接口地址应以 /api/perf-metrics/summary 结尾。",
      pricing_auth_requires_same_origin: "无法复用认证：请先保存价格来源，并保证质量接口与价格接口使用相同的协议、域名和端口。",
      unsupported_adapter: "当前仅支持 NewAPI 渠道的性能统计接口。",
    };
    return qualityMessages[field.code] || "质量来源配置无效，请核对接口和认证方式。";
  }
  if (field?.field === "quality_headers") return field.code === "clear_for_new_origin" ? "质量接口已跨站点，请勾选清除原有请求头，再填写新站点认证。" : "独立请求头仅在「独立请求头」认证方式下使用。";
  if(field?.field==="pricing_source" && field.code==="sub2api_group_id_required") return "请先测试获取分组，再选择对应分组ID保存价格来源。";
  if(field?.field==="pricing_source") return "价格来源配置无效：支持NewAPI和Sub2API，请检查完整URL、来源模式、分组及大于0的金额换算。";
  if(field?.field==="pricing_headers") return field.code==="clear_for_new_origin" ? "价格地址跨源变化，请明确清除原请求头并按需重新填写。" : "请求头无效：请检查重复名称、空User-Agent、非法字符或受保护传输头。";
  if(field?.field==="reference_pricing") {
    if(field.code==="invalid_multiplier") return "来源倍率须为大于或等于0的数字，最多9位小数；设置为0时按免费报价规则确认。";
    if(field.code==="unknown_target") return "定价目标与当前映射不一致。请重新打开模型，核对目标映射后再计算；当前正式报价保持不变。";
    if(field.code==="invalid_weight_or_duplicate") return "价格权重须为0至1000000、最多6位小数，且同一目标不能重复参与定价。";
    return "参考规则无效，请检查计费方式、定价系数和参与定价的目标。";
  }
  if(field?.field==="pricing_export") return field.code==="legacy_usd_requires_migration"?"旧换算设置已停用，正式报价直接同步银月。":"旧换算设置已停用，正式报价直接同步银月。";

  if (field?.field === "request_log_retention_days")
    return "请求日志保留天数请填写1至365天的整数。";
  if (field?.field === "model_discovery_cache_minutes")
    return "下游模型发现缓存时间请填写1至1440分钟的整数。";
  if (field?.field === "error_rules")
    return "错误规则配置无效：请保留唯一内置欠费规则，填写明确条件和消息，并检查64条、每列16值及消息1024字节限制。";
  if (field?.field === "quota_mode") return "请选择全局＋本渠道、仅本渠道或关闭识别。";
  if (field?.field === "global_quota_rules") return "全局欠费规则仅支持 NewAPI、Sub2API 和 OpenAI 兼容三种渠道类型。";
  if (field?.field === "quota_rules") {
    const quotaMessages: Record<string, string> = {
      too_many: "每个规则范围最多32条欠费识别规则（包含预置项）。",
      invalid:
        "欠费识别规则无效：消息填写时需12至256字节，状态/错误码列表最多8项，ID不能重复。",
      missing_evidence: "请填写已确认的欠费业务错误码或明确欠费信息，不能仅凭HTTP状态码确认欠费。",
      invalid_capture: "正整数捕获组需要非空消息，且必须是受限正则中存在的命名组。",
      invalid_reason: "请选择余额不足、Key额度耗尽或明确预扣不足。",
      invalid_status: "欠费识别状态仅支持200或400至599。",
      invalid_code: "欠费识别错误码无效或过长。",
      unanchored_regex: "欠费正则必须以 ^ 开头。",
      invalid_regex: "欠费识别正则不符合RE2语法。",
      broad_regex:
        "欠费正则必须包含至少12字节必需固定文本，不能使用宽泛关键词。",
      complex_regex: "欠费正则过于复杂或重复展开过多，请简化表达式。",
    };
    return quotaMessages[field.code] || "请检查欠费识别规则。";
  }
  const code = field?.code;
  return (code && messages[code]) || error?.message || "请求失败，请稍后重试。";
}
