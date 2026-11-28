import { policySummary } from "./routing-policy";
import { useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  Clock3,
  ChevronRight,
  RefreshCw,
  Download,
  RotateCcw,
} from "lucide-react";
import { get, ApiError } from "./api";
import type {
  Draft,
  LogRequest,
  LogPage,
  LogDetail,
  FailureSnapshot,
  LogFragment,
  LogOverview,
  LogHealth,
  ErrorRule,
  Error as FinalError,
} from "./contracts";
import { Modal, PageActions } from "./ui";
import { ErrorRulesEditor } from "./error-rules";
const protocolNames: Record<string, string> = {
  openai_chat: "Chat",
  openai_responses: "Responses",
  anthropic_messages: "Messages",
  gemini: "Gemini",
};
const resultNames: Record<string, string> = {
  success: "成功",
  error: "失败",
  rejected: "拒绝",
  canceled: "取消",
  timeout: "超时",
};
const actionNames: Record<string, string> = {
  "config.discard": "放弃草稿",
  "config.publish": "发布配置",
  "config.rollback": "回滚配置",
  "key.enable": "启用Key",
  "key.disable": "停用Key",
  "key.import": "导入Key",
  "key.retire": "退役Key",
  "key.update": "修改Key",
  "ip.rebind": "IP换绑",
  "channel.create": "新增渠道",
  "channel.update": "修改渠道",
  "channel.delete": "删除渠道",
  "settings.update": "修改设置",
  "model.update": "修改模型",
  "price.update": "修改报价",
};
const categoryNames: Record<string, string> = {
  success: "成功",
  quota_insufficient: "明确欠费",
  auth_error: "鉴权失败",
  rate_limited: "限流",
  provider_error: "其他下游故障",
};
const captureNames: Record<string, string> = {
  stored: "已保存",
  pending: "等待刷盘",
  snapshot_queue_full: "快照队列已满",
  snapshot_storage_gap: "存储缺口",
  none: "无失败快照",
};
const fragmentNames: Record<string, string> = {
  inbound_url: "入站URL",
  outbound_url: "出站URL",
  inbound_headers: "入站请求头",
  outbound_headers: "实际出站请求头",
  response_headers: "下游响应头",
  inbound_body: "入站正文",
  outbound_body: "实际出站正文",
  response_body: "下游响应正文",
  raw_error: "原始错误",
  upstream_response: "实际对上游响应",
  transport_error: "传输错误",
};
const millis = (n: number | null) => (n === null ? "未知" : `${n} ms`);
function text(f?: LogFragment) {
  if (!f) return "未采集";
  try {
    return new TextDecoder().decode(
      Uint8Array.from(atob(f.base64), (c) => c.charCodeAt(0)),
    );
  } catch {
    return "无法解码；原始字节仍可在详情API读取。";
  }
}
function Gap({ health }: { health: LogHealth }) {
  const n = health.dropped_metadata + health.dropped_snapshots;
  return (
    <p
      className={
        n || health.storage_failures || health.unclean_shutdown
          ? "notice"
          : "hint"
      }
      role="status"
    >
      采集缺口：元数据 {health.dropped_metadata} / 快照{" "}
      {health.dropped_snapshots} · 存储失败 {health.storage_failures} · 队列{" "}
      {health.metadata_queued}/256，快照 {health.snapshots_queued}/16
      {health.unclean_shutdown
        ? " · 曾发生未正常关闭，可能有未刷盘记录丢失"
        : ""}
      {health.last_error_at && ` · 最近异常 ${health.last_error_at}`}
    </p>
  );
}
function RequestTable({
  items,
  draft,
  onDetail,
  compact = false,
}: {
  items: LogRequest[];
  draft: Draft;
  onDetail: (id: string) => void;
  compact?: boolean;
}) {
  return (
    <div className="table-scroll">
      <table
        className={`request-table ${compact ? "compact-request-table" : ""}`}
      >
        <thead>
          <tr>
            <th>时间 / 请求 ID</th>
            <th>模型</th>
            <th>协议</th>
            <th>最终渠道</th>
            {!compact && <th>实际下游物理目标 / Key</th>}
            <th>结果 / HTTP</th>
            <th>尝试</th>
            <th>总耗时</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          {items.map((r) => (
            <tr
              key={r.id}
              className="request-row"
              tabIndex={0}
              aria-label={`打开请求 ${r.id}`}
              onClick={() => onDetail(r.id)}
              onKeyDown={(e) => {
                if (
                  e.target === e.currentTarget &&
                  (e.key === "Enter" || e.key === " ")
                ) {
                  e.preventDefault();
                  onDetail(r.id);
                }
              }}
            >
              <td>
                <div className="request-id">
                  <span>
                    {new Date(r.started_at).toLocaleString("zh-CN", {
                      hour12: false,
                    })}
                  </span>
                  <small>{r.id}</small>
                </div>
              </td>
              <td>
                <strong>{r.model || "未解析"}</strong>
              </td>
              <td>
                <span className="protocol-tag">
                  {protocolNames[r.protocol] || r.protocol}
                </span>
              </td>
              <td>
                {draft.config.channels.find((c) => c.id === r.channel_id)
                  ?.name ||
                  r.channel_id ||
                  "—"}
              </td>
              {!compact && (
                <td>
                  <code className="actual-target" title={r.target_name}>
                    {r.target_name || "未选定目标"}
                  </code>
                  <small className="cell-small log-key" title={r.key_id}>
                    {r.key_id || "未选定 Key"}
                  </small>
                </td>
              )}
              <td>
                <span
                  className={`badge ${r.result === "success" ? "green" : "red"}`}
                >
                  {resultNames[r.result] || r.result}
                </span>
                <small className="cell-small">HTTP {r.status || "—"}</small>
                {r.result === "success" && r.attempts > 1 && (
                  <small className="switch-label">换 Key 成功</small>
                )}
              </td>
              <td>{r.attempts} 次</td>
              <td>
                {millis(r.duration_ms)}
                {!compact && (
                  <small className="cell-small">
                    首包 {millis(r.first_response_ms)}
                  </small>
                )}
              </td>
              <td>
                <button
                  className="text-link"
                  onClick={(e) => {
                    e.stopPropagation();
                    onDetail(r.id);
                  }}
                >
                  详情
                  <ChevronRight size={12} />
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {!items.length && <p className="empty">暂无请求记录。</p>}
    </div>
  );
}
type Props = {
  credential: string;
  draft: Draft;
  onUnauthorized: () => void;
  refreshToken: number;
};
export function LogsWorkspace(p: Props) {
  const [filters, setFilters] = useState<Record<string, string>>({}),
    [query, setQuery] = useState<Record<string, string>>({}),
    [cursors, setCursors] = useState<string[]>([""]),
    [data, setData] = useState<LogPage | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [selected, setSelected] = useState(""),
    [refresh, setRefresh] = useState(0);
  const before = cursors.at(-1) || "";
  useEffect(() => {
    let active = true;
    setBusy(true);
    setError("");
    const params = new URLSearchParams({
      ...Object.fromEntries(Object.entries(query).filter(([, v]) => v)),
      limit: "50",
      ...(before ? { before } : {}),
    });
    get<LogPage>(`logs?${params}`, p.credential)
      .then((d) => {
        if (active) setData(d);
      })
      .catch((e) => {
        if (!active) return;
        if (e instanceof ApiError && e.status === 401) p.onUnauthorized();
        setError(e.message || "读取失败");
        setData(null);
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [p.credential, query, before, refresh, p.refreshToken]);
  function apply(result?: string) {
    const next = { ...filters, ...(result !== undefined ? { result } : {}) };
    setFilters(next);
    setQuery(next);
    setCursors([""]);
  }
  function exportPage() {
    if (!data?.items.length) return;
    const quote = (value: unknown) => {
      let text = String(value ?? "");
      if (/^\s*[=+@-]|^[\t\r\n]/.test(text)) text = "'" + text;
      return '"' + text.replaceAll('"', '""') + '"';
    };
    const fields: (keyof LogRequest)[] = [
      "id",
      "started_at",
      "model",
      "protocol",
      "association_id",
      "channel_id",
      "target_name",
      "key_id",
      "result",
      "status",
      "attempts",
      "duration_ms",
      "first_response_ms",
    ];
    const csv =
      "\uFEFF" +
      [fields, ...data.items.map((r) => fields.map((f) => r[f]))]
        .map((row) => row.map(quote).join(","))
        .join("\r\n");
    const url = URL.createObjectURL(
      new Blob([csv], { type: "text/csv;charset=utf-8" }),
    );
    const link = document.createElement("a");
    link.href = url;
    link.download = "prismgate-requests-page.csv";
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 0);
  }
  const localTime = (iso?: string) => {
    if (!iso) return "";
    const date = new Date(iso);
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16);
  };
  return (
    <>
      <PageActions>
        {" "}
        <button
          className="button"
          disabled={busy || !data?.items.length}
          onClick={exportPage}
        >
          <Download size={13} />
          导出本页 CSV
        </button>{" "}
        <button
          className="button"
          disabled={busy}
          onClick={() => setRefresh((v) => v + 1)}
        >
          <RefreshCw size={13} />
          刷新日志
        </button>
      </PageActions>
      <div className="log-summary">
        <span>
          <Clock3 size={14} /> 请求与快照保留策略：7 天
        </span>
        <span>成功正文不保存，失败快照保留认证头原值。</span>
      </div>
      {data && <Gap health={data.health} />}
      <section className="card log-workspace">
        <div className="log-tabbar">
          <div className="tabs">
            {[
              ["", "全部请求"],
              ["success", "成功请求"],
              ["failed", "失败请求"],
              ["switched", "换 Key 成功"],
            ].map(([v, n]) => (
              <button
                className={
                  (["error", "rejected", "canceled", "timeout"].includes(
                    query.result,
                  )
                    ? "failed"
                    : query.result || "") === v
                    ? "selected"
                    : ""
                }
                key={v}
                onClick={() => apply(v)}
              >
                {n}
              </button>
            ))}
          </div>
        </div>
        <form
          className="log-filters"
          onSubmit={(e) => {
            e.preventDefault();
            apply();
          }}
        >
          {[
            ["id", "请求 ID"],
            ["model", "模型名称"],
            ["key_id", "Key 标识"],
          ].map(([v, n]) => (
            <label key={v}>
              <span>{n}</span>
              <input
                placeholder={n}
                aria-label={`日志${n}`}
                value={filters[v] || ""}
                onChange={(e) =>
                  setFilters({ ...filters, [v]: e.target.value })
                }
              />
            </label>
          ))}
          <label>
            协议
            <select
              aria-label="日志协议"
              value={filters.protocol || ""}
              onChange={(e) =>
                setFilters({ ...filters, protocol: e.target.value })
              }
            >
              <option value="">全部协议</option>
              {Object.entries(protocolNames).map(([v, n]) => (
                <option key={v} value={v}>
                  {n}
                </option>
              ))}
            </select>
          </label>
          <label>
            最终渠道
            <select
              aria-label="日志渠道"
              value={filters.channel_id || ""}
              onChange={(e) =>
                setFilters({ ...filters, channel_id: e.target.value })
              }
            >
              <option value="">全部渠道</option>
              {p.draft.config.channels.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </label>
          <label>
            结果
            <select
              aria-label="日志结果"
              value={filters.result || ""}
              onChange={(e) =>
                setFilters({ ...filters, result: e.target.value })
              }
            >
              <option value="">全部结果</option>
              <option value="failed">全部失败</option>
              <option value="switched">换 Key 成功</option>
              {Object.entries(resultNames).map(([v, n]) => (
                <option key={v} value={v}>
                  {n}
                </option>
              ))}
            </select>
          </label>
          <details className="log-advanced">
            <summary>高级筛选</summary>
            <div className="log-advanced-fields">
              {[
                ["from", "开始时间"],
                ["to", "结束时间"],
              ].map(([v, n]) => (
                <label key={v}>
                  {n}
                  <input
                    aria-label={`日志${n}`}
                    type="datetime-local"
                    value={localTime(filters[v])}
                    onChange={(e) =>
                      setFilters({
                        ...filters,
                        [v]: e.target.value
                          ? new Date(e.target.value).toISOString()
                          : "",
                      })
                    }
                  />
                </label>
              ))}
            </div>
          </details>
          <button className="primary" disabled={busy}>
            筛选
          </button>
          <button
            className="button"
            type="button"
            disabled={busy}
            onClick={() => {
              setFilters({});
              setQuery({});
              setCursors([""]);
            }}
          >
            <RotateCcw size={13} />
            重置筛选
          </button>
        </form>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {busy && <p className="hint">读取中…</p>}
        {data && (
          <>
            <RequestTable
              items={data.items}
              draft={p.draft}
              onDetail={setSelected}
            />
            <div className="table-footer">
              <span>本页 {data.items.length} 条 · 游标分页</span>
              <div className="row-actions">
                <button
                  className="button"
                  disabled={busy || cursors.length === 1}
                  onClick={() => setCursors([""])}
                >
                  首页
                </button>
                <button
                  className="button"
                  disabled={busy || cursors.length === 1}
                  onClick={() => setCursors((v) => v.slice(0, -1))}
                >
                  上一页
                </button>
                <button
                  className="button"
                  disabled={busy || !data.next_cursor}
                  onClick={() => setCursors((v) => [...v, data.next_cursor!])}
                >
                  下一页
                </button>
              </div>
            </div>
          </>
        )}
      </section>
      {selected && (
        <LogDrawer {...p} id={selected} onClose={() => setSelected("")} />
      )}
    </>
  );
}
function LogDrawer(p: Props & { id: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false);
  const [detail, setDetail] = useState<LogDetail | null>(null),
    [error, setError] = useState(""),
    [snapshot, setSnapshot] = useState<FailureSnapshot | null>(null),
    [attempt, setAttempt] = useState<number | "final">(1),
    [tab, setTab] = useState("response"),
    [busy, setBusy] = useState(false),
    [after, setAfter] = useState(""),
    [testSeed, setTestSeed] = useState<FinalError | null>(null),
    [rules, setRules] = useState<ErrorRule[]>(() =>
      structuredClone(p.draft.config.settings.error_rules),
    );
  useEffect(() => {
    let active = true;
    setError("");
    get<LogDetail>(
      `logs/${p.id}${after ? `?after_attempt=${after}` : ""}`,
      p.credential,
    )
      .then((d) => {
        if (active) {
          setDetail(d);
          if (after && d.attempts[0]) setAttempt(d.attempts[0].sequence);
        }
      })
      .catch((e) => {
        if (active) {
          if (e instanceof ApiError && e.status === 401) p.onUnauthorized();
          setError(e.message);
        }
      });
    return () => {
      active = false;
    };
  }, [p.id, after]);
  const selected = detail?.attempts.find((a) => a.sequence === attempt),
    hasSnapshot =
      attempt === "final"
        ? !!detail?.request.snapshot_id
        : !!selected?.snapshot_id;
  useEffect(() => {
    let active = true;
    setSnapshot(null);
    setError("");
    if (!hasSnapshot) {
      setBusy(false);
      return;
    }
    setBusy(true);
    get<FailureSnapshot>(
      `logs/${p.id}/snapshot?attempt=${attempt}`,
      p.credential,
    )
      .then((s) => {
        if (active) setSnapshot(s);
      })
      .catch((e) => {
        if (active)
          setError(
            e instanceof ApiError && e.status === 404
              ? "该快照尚未刷盘或存在采集缺口，请稍后重新打开详情。"
              : e.message,
          );
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [p.id, attempt, hasSnapshot]);
  async function seed() {
    setError("");
    try {
      const s = await get<FailureSnapshot>(
        `logs/${p.id}/snapshot?attempt=final`,
        p.credential,
      );
      const f = detail!.request.final!;
      const field = s.fields.raw_error;
      if (field && !field.utf8) {
        setError(
          "二进制错误不能直接作为文本匹配样本；请在规则测试中手工填写文本。",
        );
        return;
      }
      setTestSeed({
        source: f.source,
        category: f.category,
        attempt: f.attempt,
        status: f.status,
        code: f.code,
        body: text(field),
        local_reason: f.local_reason,
        incomplete: !!field?.truncated,
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : "读取失败");
    }
  }
  const r = detail?.request;
  const keys =
    tab === "inbound"
      ? ["inbound_url", "inbound_headers", "inbound_body"]
      : tab === "outbound"
        ? ["outbound_url", "outbound_headers", "outbound_body"]
        : tab === "public"
          ? ["upstream_response"]
          : [
              "response_headers",
              attempt === "final" ? "raw_error" : "response_body",
              "transport_error",
            ];
  return (
    <Modal title="请求详情" subtitle={p.id} onClose={p.onClose} drawer>
      <div className="dialog-body log-detail">
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {!r && <p>读取中…</p>}
        {r && (
          <>
            <div className="log-result">
              <span className="badge">{resultNames[r.result]}</span>
              <span>
                {new Date(r.started_at).toLocaleString("zh-CN", {
                  hour12: false,
                })}{" "}
                · {millis(r.duration_ms)}
              </span>
            </div>
            <dl className="log-meta">
              {Object.entries({
                模型: r.model,
                协议: protocolNames[r.protocol],
                最终渠道: r.channel_id,
                渠道关联: r.association_id || "历史记录未提供",
                Key标识: r.key_id,
                上游槽位: r.upstream_slot,
                配置版本:
                  r.config_version === null ? "未知" : `v${r.config_version}`,
                选中模型路由: r.target_id,
                实际下游模型: r.target_name,
                SSE已提交: !r.stream
                  ? "非流式"
                  : r.response_committed
                    ? "是（提交后不重放）"
                    : "否",
                "首字节（请求起算）": millis(r.first_response_ms),
                "输入 / 输出 Token": `${r.usage.input ?? "未知"} / ${r.usage.output ?? "未知"}`,
                "缓存读取 / 写入 Token": `${r.usage.cache_read ?? "未知"} / ${r.usage.cache_write ?? "未知"}`,
              }).map(([k, v]) => (
                <div key={k}>
                  <dt>{k}</dt>
                  <dd>{v || "—"}</dd>
                </div>
              ))}
            </dl>
            <section className="routing-log-policy" aria-label="请求尝试预算">
              <strong>请求当时的预算</strong>
              <p>{policySummary(r.routing_policy)}</p>
              <p>
                实际 {r.channels_tried ?? "未记录"} 渠道 / {r.attempts} 次调用 ·
                停止原因：{r.stop_reason || "未记录"} · 最后尝试：
                {r.last_attempt ?? (r.attempts === 0 ? "无" : "未记录")}
              </p>
            </section>
            {r.final && (
              <section className="log-rule-summary">
                <strong>请求当时的最终错误响应</strong>
                <p>
                  最终原因：{r.final.source} /{" "}
                  {r.final.local_reason || r.final.category} · 尝试{" "}
                  {r.final.attempt}
                </p>
                <p>
                  规则：{r.final.rule_name || "未改写"} ·{" "}
                  {r.final.rule_id || "—"} · {r.final.rule_origin || "—"} · HTTP{" "}
                  {r.final.response_status} · 配置 v{r.config_version}
                </p>
                {r.final.write_error && (
                  <p>响应写入失败：{r.final.write_error}</p>
                )}
                <p>历史记录固定保存，不按当前规则重算。</p>
                {["local", "downstream"].includes(r.final.source) && (
                  <button className="button" onClick={() => void seed()}>
                    带入规则测试
                  </button>
                )}
              </section>
            )}
            <h3>尝试链路 · {r.attempts} 次</h3>
            <div className="attempt-chain">
              {detail!.attempts.map((a) => (
                <button
                  className={attempt === a.sequence ? "selected" : ""}
                  key={a.sequence}
                  onClick={() => {
                    setAttempt(a.sequence);
                    setTab("response");
                    setError("");
                  }}
                >
                  <strong>
                    尝试 {a.sequence} · HTTP {a.status || "无响应"}
                  </strong>
                  <small>
                    {categoryNames[a.category] || a.category} ·{" "}
                    {p.draft.config.channels.find((c) => c.id === a.channel_id)
                      ?.name || a.channel_id}{" "}
                    · {a.key_id}
                  </small>
                  <small>
                    关联 {a.association_id || "未记录"} · revision{" "}
                    {a.state_revision}
                  </small>
                  <small>
                    动作：
                    {(
                      {
                        next_key: "换 Key",
                        next_channel: "换渠道",
                        success: "成功",
                        stop: "结束",
                      } as Record<string, string>
                    )[a.routing_action || ""] || "未记录"}{" "}
                    · 原因：{a.routing_reason || "未记录"}
                  </small>
                  <small>
                    {a.target_name} · {millis(a.duration_ms)} ·{" "}
                    {!a.stream
                      ? "非流式"
                      : a.response_committed
                        ? "SSE已提交"
                        : "SSE未提交"}
                  </small>
                </button>
              ))}
            </div>
            {detail!.next_attempt && (
              <button
                className="button"
                onClick={() => setAfter(detail!.next_attempt!)}
              >
                下一页尝试
              </button>
            )}
            {after && (
              <button
                className="button"
                onClick={() => {
                  setAfter("");
                  setAttempt(1);
                }}
              >
                首批尝试
              </button>
            )}
            <div className="snapshot-head">
              <h3>原始失败快照</h3>
              <span className="hint">
                按需读取 · 无脱敏 · 采集状态：
                {
                  captureNames[
                    (attempt === "final"
                      ? r.capture_state
                      : selected?.capture_state) || "none"
                  ]
                }
              </span>
            </div>
            <div className="tabs">
              {[
                ["response", "下游原始响应"],
                ["inbound", "入站请求"],
                ["outbound", "实际出站"],
                ["public", "对上游响应"],
              ].map(([v, n]) => (
                <button
                  className={tab === v ? "selected" : ""}
                  key={v}
                  onClick={() => {
                    setTab(v);
                    if (v === "public") setAttempt("final");
                    else if (attempt === "final")
                      setAttempt(detail!.attempts.at(-1)?.sequence || 1);
                  }}
                >
                  {n}
                </button>
              ))}
            </div>
            {busy ? (
              <p>读取快照中…</p>
            ) : !hasSnapshot ? (
              <p className="success-no-body">
                {tab === "public" && r.result === "success"
                  ? "整体请求成功，对上游成功正文不保存。"
                  : "本次尝试无失败快照；成功正文不保存。"}
              </p>
            ) : snapshot ? (
              <div className="log-code">
                <button
                  className="text-link"
                  onClick={async (e) => {
                    const value = JSON.stringify(
                      Object.fromEntries(
                        keys
                          .filter((k) => snapshot.fields[k])
                          .map((k) => [
                            k,
                            {
                              ...snapshot.fields[k],
                              text: text(snapshot.fields[k]),
                            },
                          ]),
                      ),
                      null,
                      2,
                    );
                    const dialog = e.currentTarget.closest("dialog");
                    try {
                      if (navigator.clipboard) {
                        await navigator.clipboard.writeText(value);
                      } else {
                        const area = document.createElement("textarea");
                        area.value = value;
                        area.style.position = "fixed";
                        area.style.opacity = "0";
                        dialog?.append(area);
                        area.select();
                        const ok = document.execCommand("copy");
                        area.remove();
                        if (!ok) throw Error("copy failed");
                      }
                      setCopied(true);
                    } catch {
                      setError("复制失败，请在文本区手动选择复制。");
                    }
                  }}
                >
                  复制当前快照
                </button>
                {copied && <span className="hint">已复制</span>}
                {keys.map((k) => {
                  const f = snapshot.fields[k];
                  return (
                    <section key={k}>
                      <strong>
                        {fragmentNames[k] || k} <small>({k})</small>
                      </strong>
                      <p className="hint">
                        {f
                          ? `原长 ${f.original_bytes} B · 保存 ${f.captured_bytes} B · ${f.missing ? "缺失" : f.truncated ? "已截断" : "未截断"} · ${f.utf8 ? "UTF-8" : "二进制/无效UTF-8"} · ${f.json ? "合法JSON" : "非JSON或片段"}`
                          : "本类快照不含此字段"}
                      </p>
                      <pre>{text(f)}</pre>
                    </section>
                  );
                })}
              </div>
            ) : null}
            {testSeed && (
              <section className="log-test">
                <h3>历史错误 → 当前草稿规则测试</h3>
                <p className="hint">
                  独立测试副本，不保存草稿、不修改历史、不启停Key、不调用下游。
                </p>
                <ErrorRulesEditor
                  credential={p.credential}
                  rules={rules}
                  globalRules={rules}
                  channels={p.draft.config.channels}
                  onChange={setRules}
                  onEditingChange={() => {}}
                  scope="global"
                  seed={{
                    error: testSeed,
                    protocol: r.protocol,
                    channelId: r.channel_id,
                  }}
                />
              </section>
            )}
          </>
        )}
      </div>
    </Modal>
  );
}
export function OverviewWorkspace(p: Props) {
  const [data, setData] = useState<LogOverview | null>(null),
    [recent, setRecent] = useState<LogRequest[]>([]),
    [audits, setAudits] = useState<
      Array<{
        id: number;
        created_at: string;
        action: string;
        entity_id: string;
      }>
    >([]),
    [error, setError] = useState(""),
    [recentError, setRecentError] = useState(""),
    [auditError, setAuditError] = useState(""),
    [selected, setSelected] = useState(""),
    [range, setRange] = useState("24h"),
    [automatic, setAutomatic] = useState(false),
    [reload, setReload] = useState(0),
    [loading, setLoading] = useState(false),
    [updated, setUpdated] = useState("");
  const [activeChannel, setActiveChannel] = useState("");
  const [allEvents, setAllEvents] = useState(false);
  const channelRef = useRef(activeChannel);
  channelRef.current = activeChannel;
  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    get<LogPage>(
      `logs?limit=6${activeChannel ? `&channel_id=${encodeURIComponent(activeChannel)}` : ""}`,
      p.credential,
      controller.signal,
    )
      .then((d) => {
        if (active) {
          setRecent(d.items);
          setRecentError("");
        }
      })
      .catch((e) => {
        if (active) {
          setRecentError("最近请求读取失败；已有记录可能过期。");
          if (e instanceof ApiError && e.status === 401) p.onUnauthorized();
        }
      });
    return () => {
      active = false;
      controller.abort();
    };
  }, [activeChannel, p.credential]);
  const autoRef = useRef(automatic);
  autoRef.current = automatic;
  useEffect(() => {
    let active = true,
      inflight = false;
    const controller = new AbortController();
    async function load() {
      if (document.hidden || inflight) return;
      inflight = true;
      setLoading(true);
      const requestedChannel = channelRef.current;
      const results = await Promise.allSettled([
        get<LogOverview>(
          `overview?range=${range}`,
          p.credential,
          controller.signal,
        ),
        get<LogPage>(
          `logs?limit=6${requestedChannel ? `&channel_id=${encodeURIComponent(requestedChannel)}` : ""}`,
          p.credential,
          controller.signal,
        ),
        get<{ items: typeof audits }>(
          "audits?limit=20",
          p.credential,
          controller.signal,
        ),
      ]);
      if (active) {
        for (const result of results) {
          if (
            result.status === "rejected" &&
            result.reason instanceof ApiError &&
            result.reason.status === 401
          )
            p.onUnauthorized();
        }
        const [overview, requests, activity] = results;
        if (overview.status === "fulfilled") {
          setData(overview.value);
          setUpdated(new Date().toLocaleString());
          setError("");
        } else
          setError(
            overview.reason instanceof Error
              ? overview.reason.message
              : "统计读取失败",
          );
        if (
          requests.status === "fulfilled" &&
          requestedChannel === channelRef.current
        ) {
          setRecent(requests.value.items);
          setRecentError("");
        } else if (requestedChannel === channelRef.current)
          setRecentError("最近请求读取失败；已有记录可能过期。");
        if (activity.status === "fulfilled") {
          setAudits(activity.value.items);
          setAuditError("");
        } else setAuditError("最近动态读取失败；已有记录可能过期。");
        setLoading(false);
      }
      inflight = false;
    }
    void load();
    const timer = setInterval(() => {
      if (autoRef.current) void load();
    }, 60000);
    const onVisible = () => {
      if (!document.hidden && autoRef.current) void load();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      active = false;
      controller.abort();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [p.credential, p.refreshToken, range, reload]);
  const totals = data?.totals,
    rate = totals?.requests
      ? `${((totals.success / totals.requests) * 100).toFixed(2)}%`
      : "未知",
    keys = data?.channels.reduce((s, c) => s + c.keys, 0) || 0,
    available = data?.channels.reduce((s, c) => s + c.available, 0) || 0,
    unknown = data?.channels.reduce((s, c) => s + c.unknown, 0) || 0;
  let p95 = "未知";
  if (data && totals?.requests) {
    let count = 0;
    for (let i = 0; i < totals.buckets.length; i++) {
      count += totals.buckets[i];
      if (count >= Math.ceil(totals.requests * 0.95)) {
        p95 =
          i < data.latency_upper_bounds_ms.length
            ? `≤ ${data.latency_upper_bounds_ms[i]} ms`
            : `> ${data.latency_upper_bounds_ms.at(-1)} ms`;
        break;
      }
    }
  }
  const max = Math.max(1, ...(data?.minutes.map((m) => m.requests) || []));
  return (
    <div className="overview-workspace">
      <div className="overview-toolbar">
        <div className="hint">
          {updated ? `最近读取 ${updated}` : "尚未读取统计"} ·
          基于实例内已落库记录
          {error && data ? " · 旧数据，刷新失败" : ""}
        </div>
        <PageActions>
          <div className="segmented" role="group" aria-label="概览时间范围">
            {[
              ["24h", "最近 24 小时"],
              ["7d", "最近 7 天"],
            ].map(([value, label]) => (
              <button
                key={value}
                className={range === value ? "active" : ""}
                aria-pressed={range === value}
                onClick={() => {
                  if (range !== value) {
                    setData(null);
                    setUpdated("");
                    setError("");
                    setRange(value);
                  }
                }}
              >
                {label}
              </button>
            ))}
          </div>
          <label className="auto-refresh">
            <input
              type="checkbox"
              checked={automatic}
              onChange={(e) => setAutomatic(e.target.checked)}
            />
            每 60 秒刷新
          </label>
          <button
            className="button"
            disabled={loading}
            onClick={() => setReload((n) => n + 1)}
          >
            <RefreshCw size={14} />
            {loading ? "读取中…" : "刷新概览"}
          </button>
        </PageActions>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
          {data ? "。以下统计为旧数据，请重新刷新。" : "。暂无此范围统计。"}
        </p>
      )}
      {!data && !error && <p className="hint">读取统计中…</p>}
      {data && (
        <>
          <Gap health={data.health} />
          <div className="stats overview-stats">
            {[
              [
                "请求总量",
                totals!.requests,
                `尝试 ${totals!.attempts} / 失败尝试 ${totals!.attempt_failed}`,
              ],
              [
                "成功率",
                rate,
                `换 Key / 换渠道后成功 ${totals!.switched} · 超时 ${totals!.timed_out}`,
              ],
              [
                "P95 总耗时（分桶近似）",
                p95,
                `拒绝 ${totals!.rejected} · 取消 ${totals!.canceled}`,
              ],
              [
                "可用 Key",
                data.key_pool_known ? `${available} / ${keys}` : "未知",
                data.key_pool_known
                  ? unknown
                    ? `${unknown} 个状态未确认`
                    : "活动配置 · 即时状态缓存"
                  : "活动配置读取失败",
              ],
            ].map(([name, value, hint]) => (
              <section className="card stat" key={name}>
                <span>{name}</span>
                <strong>{value}</strong>
                <small>{hint}</small>
              </section>
            ))}
          </div>
          <div className="overview-top">
            <section className="card overview-trend">
              <div className="section-heading">
                <h2>请求趋势</h2>
                <span className="hint">
                  每柱 {data.window_seconds / 3600} 小时
                </span>
              </div>
              <div className="chart-legend">
                <span>
                  <i />
                  成功
                </span>
                <span>
                  <i className="failed" />
                  未成功（含拒绝/取消/超时）
                </span>
                <small>
                  峰值 {max === 1 && totals!.requests === 0 ? 0 : max}
                </small>
              </div>
              {totals!.requests === 0 ? (
                <p className="empty">暂无请求数据。</p>
              ) : (
                <div
                  className="traffic-chart"
                  role="img"
                  aria-label="所选范围真实请求趋势"
                >
                  {data.minutes.map((m, i) => (
                    <div
                      key={m.minute}
                      title={`${new Date(m.minute).toLocaleString()} · 请求 ${m.requests} / 成功 ${m.success} / 未成功 ${m.requests - m.success}`}
                    >
                      <div
                        className="traffic-stack"
                        style={{ height: `${(m.requests / max) * 100}%` }}
                      >
                        <i
                          className="traffic-failed"
                          style={{ flex: m.requests - m.success }}
                        />
                        <i
                          className="traffic-success"
                          style={{ flex: m.success }}
                        />
                      </div>
                      <small>
                        {i % (data.window_seconds === 3600 ? 3 : 4) === 0
                          ? new Date(m.minute).toLocaleString(
                              [],
                              data.window_seconds === 3600
                                ? {
                                    hour: "2-digit",
                                    minute: "2-digit",
                                    hour12: false,
                                  }
                                : { month: "numeric", day: "numeric" },
                            )
                          : ""}
                      </small>
                    </div>
                  ))}
                </div>
              )}
              <p className="hint chart-range">
                {new Date(data.from).toLocaleString()} —{" "}
                {new Date(data.to).toLocaleString()}
              </p>
              <p className="hint usage-summary">
                已知输入 / 输出 Token{" "}
                {`${totals!.known_input ? totals!.input_tokens : "未知"} / ${totals!.known_output ? totals!.output_tokens : "未知"}`}
                （{totals!.known_usage} 条有用量）。隐藏页面时暂停自动刷新。
              </p>
            </section>
            <section className="card overview-activity">
              <div className="section-heading">
                <h2>最近动态</h2>
                <button
                  className="text-link"
                  onClick={() => setAllEvents((v) => !v)}
                >
                  {allEvents ? "收起" : "全部"}
                  <ArrowRight size={12} />
                </button>
              </div>
              {auditError && (
                <p className="error" role="status">
                  {auditError}
                </p>
              )}
              {(allEvents ? audits : audits.slice(0, 3)).map((a) => (
                <div className="log-event" key={a.id}>
                  <strong>
                    {actionNames[a.action] || a.action} · {a.entity_id}
                  </strong>
                  <small>{new Date(a.created_at).toLocaleString()}</small>
                </div>
              ))}
              {!auditError && !audits.length && (
                <p className="empty">暂无动态。</p>
              )}
            </section>
          </div>
          <div className="overview-bottom">
            <section className="card overview-channels">
              <div className="section-heading">
                <h2>
                  渠道统计 <small>点击行筛选最终渠道</small>
                </h2>
                <span className="hint">
                  请求归属最终渠道 · 尝试归属实际渠道 · 当前 Key 池 · 非在线探测
                </span>
              </div>
              <div className="table-scroll">
                <table>
                  <thead>
                    <tr>
                      <th>渠道</th>
                      <th>Key 可用</th>
                      <th>最终请求成功率</th>
                      <th>尝试 / 失败</th>
                      <th>平均首响应</th>
                      <th>配置状态</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.channels.map((c) => (
                      <tr
                        key={c.id}
                        className={
                          activeChannel === c.id ? "selected-channel" : ""
                        }
                        role="button"
                        tabIndex={0}
                        aria-label={`筛选渠道 ${c.name || c.id}`}
                        aria-pressed={activeChannel === c.id}
                        onClick={() =>
                          setActiveChannel((v) => (v === c.id ? "" : c.id))
                        }
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            setActiveChannel((v) => (v === c.id ? "" : c.id));
                          }
                        }}
                      >
                        <td>{c.name || c.id}</td>
                        <td>
                          {data.key_pool_known
                            ? `${c.available} / ${c.keys}${c.unknown > 0 ? `（${c.unknown} 未确认）` : ""}`
                            : "未知"}
                        </td>
                        <td>
                          {c.requests
                            ? `${((c.success / c.requests) * 100).toFixed(2)}%`
                            : "未知"}
                        </td>
                        <td>
                          {c.attempts} / {c.attempt_failed}
                        </td>
                        <td>
                          {c.known_first
                            ? `${Math.round(c.first_response_ms / c.known_first)} ms`
                            : "未知"}
                        </td>
                        <td>
                          <span className="badge">
                            {!data.key_pool_known
                              ? "未知"
                              : c.enabled
                                ? "启用"
                                : "关闭/归档"}
                          </span>
                        </td>
                      </tr>
                    ))}
                    {!data.channels.length && (
                      <tr>
                        <td colSpan={6} className="empty">
                          暂无渠道统计。
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </section>
            <section className="card overview-requests">
              <div className="section-heading">
                <h2>
                  最近请求{" "}
                  {activeChannel && (
                    <button
                      className="filter-chip"
                      onClick={() => setActiveChannel("")}
                    >
                      {data.channels.find((c) => c.id === activeChannel)
                        ?.name ?? activeChannel}{" "}
                      ×
                    </button>
                  )}
                </h2>
                <a href="#logs" className="text-link">
                  查看请求日志
                  <ChevronRight size={12} />
                </a>
              </div>
              {recentError && (
                <p className="error" role="status">
                  {recentError}
                </p>
              )}
              <RequestTable
                compact
                items={recent}
                draft={p.draft}
                onDetail={setSelected}
              />
            </section>
          </div>
        </>
      )}
      {selected && (
        <LogDrawer {...p} id={selected} onClose={() => setSelected("")} />
      )}
    </div>
  );
}
