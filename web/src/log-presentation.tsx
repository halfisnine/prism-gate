import type { Draft, LogAttempt, LogDetail, LogRequest } from "./contracts";

export function logChannel(item: { channel_id: string; channel_name?: string }) {
  return item.channel_name || (item.channel_id ? "历史渠道名称未记录" : "未选定渠道");
}
export function logKey(item: { key_id: string; key_name?: string }) {
  return item.key_name || (item.key_id ? "历史 Key 名称未记录" : "未选定 Key");
}
export function upstreamLabel(slot: string) {
  return ({ "upstream-a": "接入 Key A", "upstream-b": "接入 Key B", management: "管理员拨测" } as Record<string, string>)[slot] || slot || "接入凭据未记录";
}

export const logMillis = (value: number | null) =>
  value === null ? "未知" : `${value} ms`;
export const logDate = (iso: string) =>
  new Date(iso).toLocaleString("zh-CN", { hour12: false });
export function requestResult(request: LogRequest) {
  if (request.result === "success" && request.attempts > 1) {
    if ((request.channels_tried ?? 0) > 1)
      return { label: "跨渠道成功", tone: "recovered" };
    if (request.routing_policy?.mode === "failover")
      return { label: "切换后成功", tone: "recovered" };
    if (
      request.channels_tried === 1 ||
      request.routing_policy?.mode !== "failover"
    )
      return { label: "换 Key 成功", tone: "recovered" };
    return { label: "重试后成功", tone: "recovered" };
  }
  return {
    label:
      (
        {
          success: "成功",
          error: "失败",
          rejected: "拒绝",
          canceled: "取消",
          timeout: "超时",
        } as Record<string, string>
      )[request.result] || request.result,
    tone: request.result === "success" ? "success" : "error",
  };
}
const actions: Record<string, string> = {
  next_key: "换 Key",
  next_channel: "换渠道",
  next_target: "换目标",
  success: "成功",
  stop: "结束",
};
const categories: Record<string, string> = {
  success: "成功",
  quota_insufficient: "明确欠费",
  auth_error: "鉴权失败",
  rate_limited: "限流",
  provider_error: "下游故障",
  temporary_unavailable: "下游暂不可用",
  model_unavailable: "模型不可用",
  request_error: "请求错误",
  unknown: "未识别错误",
  connect_before_send: "发送前连接失败",
  ambiguous_transport: "发送后传输异常",
};
function changes(previous: LogAttempt | undefined, current: LogAttempt) {
  if (!previous || previous.sequence + 1 !== current.sequence) return "";
  const result: string[] = [];
  if (previous.channel_id !== current.channel_id) result.push("切换渠道");
  if (
    previous.target_id !== current.target_id ||
    previous.target_name !== current.target_name
  )
    result.push("目标模型切换");
  if (previous.key_id !== current.key_id) result.push("更换 Key");
  return result.join(" · ");
}
function offset(start: string, base: string) {
  const n = Date.parse(start) - Date.parse(base);
  return Number.isFinite(n)
    ? `${n < 0 ? "时钟偏差 " : "+"}${n} ms`
    : "时间未记录";
}
export function RequestTimeline({
  detail,
  draft,
  selected,
  onSelect,
}: {
  detail: LogDetail;
  draft: Draft;
  selected: number;
  onSelect: (attempt: number) => void;
}) {
  const r = detail.request;
  return (
    <section className="log-section log-timeline" aria-label="全链路执行时序">
      <div className="diagnostic-section-heading">
        <h3>
          全链路执行时序 <span>TRACE TRACK</span>
        </h3>
        <small>
          本批 {detail.attempts.length} / 共 {r.attempts} 次调用
        </small>
      </div>
      <div className="trace-track">
        <div className="trace-event trace-neutral">
          <div>
            <strong>网关记录请求</strong>
            <time>{logDate(r.started_at)}</time>
          </div>
          <p>
            {r.model || "模型未解析"} · {r.stream ? "流式请求" : "非流式请求"} ·{" "}
            {upstreamLabel(r.upstream_slot)}
          </p>
        </div>
        {detail.attempts.length > 0 && detail.attempts[0].sequence > 1 && (
          <p className="trace-page-gap">
            前序尝试未包含在本批，点击“首批尝试”查看。
          </p>
        )}
        <div className="attempt-chain">
          {detail.attempts.map((a, i) => (
            <button
              type="button"
              key={a.sequence}
              className={`trace-attempt ${a.category === "success" ? "trace-success" : "trace-error"}${selected === a.sequence ? " selected" : ""}`}
              aria-pressed={selected === a.sequence}
              onClick={() => onSelect(a.sequence)}
            >
              <div className="trace-event-title">
                <strong>
                  尝试 {a.sequence} · HTTP {a.status || "无响应"}
                </strong>
                <time>
                  开始 {offset(a.started_at, r.started_at)} · 耗时{" "}
                  {logMillis(a.duration_ms)}
                </time>
              </div>
              {changes(detail.attempts[i - 1], a) && (
                <span className="trace-change">
                  {changes(detail.attempts[i - 1], a)}
                </span>
              )}
              <small>
                <b>
                  {logChannel(a)}
                </b>{" "}
                · {a.target_name || "目标未记录"}
              </small>
              <small>
                Key：{logKey(a)}
              </small>
              <small>
                Key 状态版本 {a.state_revision} · {a.draft_revision ? `草稿修订 ${a.draft_revision}` : a.config_version ? `配置 v${a.config_version}` : "配置未知"}
              </small>
              <small>
                {categories[a.category] || a.category} · 动作：
                {actions[a.routing_action || ""] || "未记录"} · 原因：
                {a.routing_reason === "http_status" ? "原始 HTTP 状态码命中换目标条件" : a.routing_reason || a.reason || "未记录"}
              </small>
              {a.error_code && (
                <small>
                  下游错误码：{a.error_code} · 识别规则：
                  {a.classification_rule ? "已记录，见技术标识" : "未记录"}
                </small>
              )}
              <small>
                首包 {logMillis(a.first_response_ms)} ·{" "}
                {!a.stream
                  ? "非流式"
                  : a.business_started
                    ? "已输出业务，不再切换"
                    : a.response_committed
                      ? a.business_started == null ? "SSE已提交（业务状态未记录）" : "HTTP已开始，未输出业务"
                      : "SSE未提交"}{" "}
                · 点击查看本次报文
              </small>
            </button>
          ))}
        </div>
        {!detail.attempts.length && (
          <p className="trace-page-gap">
            {r.attempts === 0
              ? "未调用下游，查看最终原因及对上游响应。"
              : "本批尚无尝试记录，可能存在刷盘延迟或采集缺口。"}
          </p>
        )}
        <div
          className={`trace-event ${r.result === "success" ? "trace-success" : "trace-error"}`}
        >
          <div>
            <strong>
              {r.final?.write_error ? "响应写入失败" : "网关请求结束"} · 对上游
              HTTP {r.status || "未记录"}
            </strong>
            <time>总耗时 {logMillis(r.duration_ms)}</time>
          </div>
          <p>{r.stop_reason || r.reason || "停止原因未记录"}</p>
        </div>
      </div>
      <p className="diagnostic-footnote">
        依据已记录的请求和尝试时间排列；未单独采集鉴权、路由计算或 TCP
        握手耗时。分页仅展示本批尝试。
      </p>
    </section>
  );
}
