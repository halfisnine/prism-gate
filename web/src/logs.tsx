import { RequestDiagnostics } from "./request-diagnostics";
import { RequestTrend } from "./request-trend";
import { policySummary } from "./routing-policy";
import { auditAction, auditObject } from "./audit-presentation";
import { Fragment, useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  Clock3,
  ChevronRight,
  RefreshCw,
  Download,
  RotateCcw,
  Copy,
  Activity,
  ShieldCheck,
  TriangleAlert,
  Gauge,
  CircleAlert,
  Code2,
  Filter,
} from "lucide-react";
import { get, ApiError } from "./api";
import type {
  Draft,
  Channel,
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
import { logDate, logChannel, logKey, upstreamLabel, requestResult, RequestTimeline } from "./log-presentation";
import { Modal, PageActions, PageTitleMeta } from "./ui";
import { QuotaRuleTester, type QuotaSample } from "./quota-rules";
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
function Gap({
  health,
  compact = false,
}: {
  health: LogHealth;
  compact?: boolean;
}) {
  const degraded =
    health.dropped_metadata ||
    health.dropped_snapshots ||
    health.storage_failures ||
    health.unclean_shutdown;
  return (
    <span
      className={`collection-health${degraded ? " degraded" : ""}${compact ? " compact" : ""}`}
      role="status"
      title={`元数据队列 ${health.metadata_queued}/256 · 快照队列 ${health.snapshots_queued}/16${health.last_error_at ? ` · 最近异常 ${health.last_error_at}` : ""}`}
    >
      <i />
      采集缺口：元数据 {health.dropped_metadata} / 快照{" "}
      {health.dropped_snapshots} · 存储失败 {health.storage_failures} · 队列{" "}
      {health.metadata_queued}/256
      {!compact && ` · 快照池 ${health.snapshots_queued}/16`}
      {health.unclean_shutdown ? " · 曾未正常关闭，可能丢失未刷盘记录" : ""}
    </span>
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
            <th>{compact ? "时间" : "时间 / 请求 ID"}</th>
            <th>{compact ? "模型" : "逻辑模型"}</th>
            <th>协议</th>
            <th>最终渠道</th>
            {!compact && <th>实际下游物理目标 / Key</th>}
            <th>执行结果</th>
            <th>{compact ? "尝试" : "重试"}</th>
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
                  {!compact && <small>{r.id}</small>}
                </div>
              </td>
              <td>
                <strong className={compact ? "compact-request-model" : undefined} title={r.model || "未解析"}>{r.model || "未解析"}</strong>{r.source&&r.source!=="business"&&<small className="cell-small">{r.source==="channel_test"?"渠道测试":"模型测试"}</small>}
              </td>
              <td>
                <span className="protocol-tag">
                  {protocolNames[r.protocol] || r.protocol}
                </span>
              </td>
              <td>
                <span className={compact ? "compact-request-channel" : undefined} title={compact ? logChannel(r) : undefined}>{logChannel(r)}</span>
                {compact && <small className="cell-small log-key" title={r.key_id}>{logKey(r)}</small>}
              </td>
              {!compact && (
                <td>
                  <code className="actual-target" title={r.target_name}>
                    {r.target_name || "未选定目标"}
                  </code>
                  <small className="cell-small log-key" title={r.key_id}>
                    {logKey(r)}
                  </small>
                </td>
              )}
              <td>
                <span
                  className={`request-result result-${requestResult(r).tone}`}
                >
                  {requestResult(r).label}
                  {!compact && ` HTTP ${r.status || "—"}`}
                </span>
              </td>
              <td
                className="request-attempt-count"
                title={`实际调用 ${r.attempts} 次`}
              >
                {compact ? r.attempts : Math.max(0, r.attempts - 1)} 次
              </td>
              <td
                className={`request-duration${r.result !== "success" ? " is-error" : ""}`}
              >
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
  const [filters, setFilters] = useState<Record<string, string>>({ source: "all", model_match: "prefix" }),
    [query, setQuery] = useState<Record<string, string>>({ source: "all", model_match: "prefix" }),
    [cursors, setCursors] = useState<string[]>([""]),
    [data, setData] = useState<LogPage | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [selected, setSelected] = useState(""),
    [refresh, setRefresh] = useState(0);
  const retentionDays = data?.retention_days ?? p.draft.config.settings.request_log_retention_days ?? 7;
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
      "source",
      "model",
      "protocol",
      "association_id",
      "channel_name",
      "channel_id",
      "target_name",
      "key_name",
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
        {data && (
          <div className="log-action-health">
            <span>
              <Clock3 size={14} />
              快照留存：{retentionDays} 天
            </span>
            <Gap health={data.health} compact />
          </div>
        )}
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
      <PageTitleMeta>
        {data && (
          <span className="log-live-badge">
            <i />
            管理 API 已连接
          </span>
        )}
      </PageTitleMeta>
      <section className="card log-workspace">
        <div className="log-tabbar">
          <div className="tabs">
            {[
              ["", "全部请求"],
              ["success", "成功请求"],
              ["failed", "失败请求"],
              ["switched", "重试后成功"],
              ["slow", "慢请求（>3s）"],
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
          <span className="log-page-count">
            {data
              ? `本页已载入 ${data.items.length} 条 · 每页最多 50 条`
              : "按条件查询真实记录"}
          </span>
        </div>
        <form
          className="log-filters"
          onSubmit={(e) => {
            e.preventDefault();
            apply();
          }}
        >
          <label>
            请求来源
            <select
              aria-label="请求来源"
              value={filters.source || "all"}
              onChange={(e) => {
                const next = { ...filters, source: e.target.value };
                setFilters(next);
                setQuery(next);
                setCursors([""]);
              }}
            >
              <option value="all">全部请求</option>
              <option value="business">业务请求</option>
              <option value="management">管理测试</option>
              <option value="channel_test">渠道测试</option>
              <option value="model_test">模型测试</option>
            </select>
          </label>
          <label>
            <span className="log-filter-label">请求 ID <small>前缀匹配</small></span>
            <input placeholder="前几位或完整 ID" aria-label="日志请求 ID" autoComplete="off" spellCheck={false}
              value={filters.id || ""} onChange={e => setFilters({...filters, id: e.target.value})}/>
          </label>
          <label>
            <span className="log-filter-label">Silvermoon 请求 ID <small>精确匹配</small></span>
            <input placeholder="完整 Silvermoon 请求 ID" aria-label="Silvermoon 请求 ID" autoComplete="off" spellCheck={false} maxLength={128}
              title="查询保留期内已采集的 Silvermoon 关联 ID；与其他筛选条件组合生效"
              value={filters.caller_request_id || ""} onChange={e => setFilters({...filters, caller_request_id: e.target.value})}/>
          </label>
          <div className="log-model-filter">
            <div className="log-filter-label">
              <label htmlFor="log-model-search">模型名称</label>
              <button type="button" className="log-match-mode"
                aria-label="切换模型名称匹配方式"
                aria-pressed={filters.model_match === "prefix"}
                title={filters.model_match === "prefix" ? "点击切换为精确匹配，再点击筛选生效" : "点击切换为前缀匹配，再点击筛选生效"}
                onClick={() => setFilters({...filters, model_match: filters.model_match === "prefix" ? "exact" : "prefix"})}>
                {filters.model_match === "prefix" ? "前缀匹配" : "精确匹配"}
              </button>
            </div>
            <input id="log-model-search" aria-label="日志模型名称" list="log-model-options" spellCheck={false}
              placeholder={filters.model_match === "prefix" ? "模型名前缀或完整名称" : "完整模型名称"}
              value={filters.model || ""} onChange={e => setFilters({...filters, model: e.target.value})}/>
          </div>
          <datalist id="log-model-options">
            {p.draft.config.models.map((m) => (
              <option key={m.id} value={m.public_name} />
            ))}
          </datalist>
          <label>
            Key
            <select aria-label="日志Key" value={filters.key_id || ""} onChange={(e) => setFilters({ ...filters, key_id: e.target.value })}>
              <option value="">全部 Key</option>
              {Array.from(new Map([
                ...p.draft.config.keys.map((k) => [k.id, `${k.name || "未命名 Key"} · ${p.draft.config.channels.find((c) => c.id === k.channel_id)?.name || "已归档渠道"}`] as const),
                ...(data?.items || []).filter((r) => r.key_id).map((r) => [r.key_id, `${logKey(r)} · ${logChannel(r)}`] as const),
              ])).map(([id, label]) => <option key={id} value={id}>{label}</option>)}
            </select>
          </label>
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
              <option value="switched">重试后成功</option>
              <option value="slow">慢请求（&gt;3s）</option>
              {Object.entries(resultNames).map(([v, n]) => (
                <option key={v} value={v}>
                  {n}
                </option>
              ))}
            </select>
          </label>
          <fieldset className="log-time-range">
            <legend>时间范围</legend>
            <div className="log-time-fields">
              {[
                ["from", "开始时间"],
                ["to", "结束时间"],
              ].map(([v, n], index) => (
                <Fragment key={v}>
                  {index > 0 && <span className="log-time-separator" aria-hidden="true">至</span>}
                  <input
                    aria-label={`日志${n}`}
                    title={n}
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
                </Fragment>
              ))}
            </div>
          </fieldset>
          <div className="log-filter-actions">
            <button className="primary" disabled={busy}>
              <Filter size={15} />
              筛选
            </button>
            <button
              className="button"
              type="button"
              aria-label="重置筛选"
              disabled={busy}
              onClick={() => {
                setFilters({ source: "all", model_match: "prefix" });
                setQuery({ source: "all", model_match: "prefix" });
                setCursors([""]);
              }}
            >
              <RotateCcw size={13} />
              重置
            </button>
          </div>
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
      <div className="log-summary">
        <span>
          <Clock3 size={14} /> 请求与快照保留策略：{retentionDays} 天
        </span>
        <span>成功正文不保存，失败快照保留认证头原值。</span>
      </div>
      {selected && (
        <LogDrawer {...p} id={selected} onClose={() => setSelected("")} />
      )}
    </>
  );
}
export function LogDrawer(p: Props & { id: string; onClose: () => void }) {
  const [copied, setCopied] = useState("");
  const [snapshotRefresh, setSnapshotRefresh] = useState(0);
  const [detail, setDetail] = useState<LogDetail | null>(null),
    [error, setError] = useState(""),
    [snapshot, setSnapshot] = useState<FailureSnapshot | null>(null),
    [attempt, setAttempt] = useState(1),
    [tab, setTab] = useState("response"),
    [busy, setBusy] = useState(false),
    [after, setAfter] = useState(""),
    [testSeed, setTestSeed] = useState<FinalError | null>(null),
    [quotaSeed, setQuotaSeed] = useState<{
      sample: QuotaSample;
      channel: Channel;
      attempt: number;
    } | null>(null),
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
  const selected = detail?.attempts.find((a) => a.sequence === attempt);
  const snapshotAttempt =
    tab === "public" || detail?.request.attempts === 0 ? "final" : attempt;
  const hasSnapshot =
    snapshotAttempt === "final"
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
      `logs/${p.id}/snapshot?attempt=${snapshotAttempt}`,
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
  }, [p.id, snapshotAttempt, hasSnapshot, snapshotRefresh]);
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
  async function seedQuota() {
    if (!selected) return;
    setError("");
    const channel = p.draft.config.channels.find(
      (c) => c.id === selected.channel_id,
    );
    if (!channel) {
      setError("当前生效配置中已无此渠道，无法使用其欠费规则测试。");
      return;
    }
    const sequence = selected.sequence;
    try {
      const s = await get<FailureSnapshot>(
        `logs/${p.id}/snapshot?attempt=${sequence}`,
        p.credential,
      );
      const field = s.fields.response_body;
      if (!field || field.missing || !field.utf8) {
        setError("该尝试没有可用的文本错误正文，不能带入欠费识别测试。");
        return;
      }
      setQuotaSeed({
        sample: {
          status: selected.status,
          body: text(field),
          incomplete: !!field.truncated,
        },
        channel: structuredClone(channel),
        attempt: sequence,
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
              snapshotAttempt === "final" ? "raw_error" : "response_body",
              "transport_error",
            ];
  async function copyID(button: HTMLButtonElement) {
    try {
      if (navigator.clipboard) await navigator.clipboard.writeText(p.id);
      else {
        const area = document.createElement("textarea");
        area.value = p.id;
        area.style.position = "fixed";
        area.style.opacity = "0";
        button.closest("dialog")?.append(area);
        area.select();
        const ok = document.execCommand("copy");
        area.remove();
        if (!ok) throw Error("copy failed");
      }
      setCopied("id");
    } catch {
      setError("复制失败，请手动选择请求 ID 复制。");
    }
  }
  return (
    <Modal
      title="请求详情"
      className="request-log-drawer"
      heading={
        <>
          <span>请求排障详情</span>
          {r && (
            <span className={`request-result result-${requestResult(r).tone}`}>
              {requestResult(r).label} · HTTP {r.status || "—"}
            </span>
          )}
        </>
      }
      subtitle={
        <span className="log-drawer-subtitle">
          <code title={p.id}>{p.id}</code>
          <span>
            {r && (
              <>
                {logDate(r.started_at)} · <b>{millis(r.duration_ms)}</b>
              </>
            )}
          </span>
        </span>
      }
      onClose={p.onClose}
      drawer
    >
      <div className="dialog-body log-detail">
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {!r && <p>读取中…</p>}
        {r && (
          <>
            <section className="log-section log-route-meta">
              <div className="diagnostic-section-heading">
                <h3>路由与调度元数据</h3>
                <span className="diagnostic-state">
                  {r.attempts ? `已记录 ${r.attempts} 次调用` : "未调用下游"}
                </span>
              </div>
              <dl className="log-meta">
                {Object.entries({
                  "逻辑模型（对外）": r.model,
                  调用协议: protocolNames[r.protocol] || r.protocol,
                  最终渠道: logChannel(r),
                  "最终 Key": logKey(r),
                  接入凭据: upstreamLabel(r.upstream_slot),
                  配置版本:
                    r.test_config_source === "editing" ? `本次编辑 · 基于 v${r.test_base_version}` : r.draft_revision ? `草稿修订 ${r.draft_revision}` : r.config_version === null ? "未知" : `v${r.config_version}`,
                  "实际下游模型（最终）": r.target_name,
                  "SSE 流式已提交": !r.stream
                    ? "非流式"
                    : r.response_committed
                      ? "是（HTTP 响应已开始）"
                      : "否",
                  "SSE 业务事件已输出": !r.stream ? "—" : r.business_started == null ? "未记录" : r.business_started ? "是（不再切换）" : "否",
                }).map(([k, v]) => (
                  <div
                    key={k}
                    className={k === "最终渠道" ? "full-width" : ""}
                  >
                    <dt>{k}</dt>
                    <dd
                      className={
                        ["逻辑模型（对外）", "实际下游模型（最终）"].includes(k)
                          ? "diagnostic-model"
                          : "diagnostic-value"
                      }
                    >
                      {v || "—"}
                    </dd>
                  </div>
                ))}
              </dl>
              <details className="diagnostic-identities">
                <summary>技术标识（排障时展开）</summary>
                <dl className="log-meta">
                  {Object.entries({
                    "渠道 ID": r.channel_id,
                    "渠道关联 ID": r.association_id || "历史记录未提供",
                    "Key ID": r.key_id,
                    "目标路由 ID": r.target_id,
                    上游槽位标识: r.upstream_slot,
                    实例: r.instance_id || "历史记录未提供",
                  }).map(([k, v]) => (
                    <div key={k}>
                      <dt>{k}</dt>
                      <dd>{v || "—"}</dd>
                    </div>
                  ))}
                </dl>
              </details>
              <p className="diagnostic-footnote">名称来自请求对应的历史配置；未记录的名称明确标示，不使用当前名称替代。</p>
            </section>
            {r.source&&r.source!=="business"&&<p className="hint">请求来源：{r.source==="channel_test"?"渠道测试":"模型测试"} · {r.test_config_source==="editing"?`本次编辑 · 基于 v${r.test_base_version}`:r.draft_revision?`草稿修订 ${r.draft_revision}`:`生效配置 v${r.config_version??"未知"}`} · 不计入业务统计</p>}
            <section className="log-section log-usage-section">
              <div className="diagnostic-section-heading">
                <h3>耗时与 TOKEN 核算</h3>
                <small>按实际记录展示</small>
              </div>
              <div className="log-usage-grid">
                <div>
                  <span>首字节耗时（请求起算）</span>
                  <strong className={r.result === "success" ? "" : "is-error"}>
                    {millis(r.first_response_ms)}
                  </strong>
                </div>
                <div>
                  <span>输入 / 输出 Token</span>
                  <strong>
                    {r.usage.input ?? "未知"} / {r.usage.output ?? "未知"}
                  </strong>
                </div>
              </div>
              <p className="usage-cache">
                <span>缓存读取 / 写入 Token</span>
                <code>
                  {r.usage.cache_read ?? "未知"} /{" "}
                  {r.usage.cache_write ?? "未知"}
                </code>
              </p>
            </section>
            {r.final && (
              <section className="log-section log-rule-summary">
                <h3>
                  <CircleAlert size={17} />
                  请求当时的最终错误响应
                </h3>
                <p>
                  最终原因：
                  <strong>
                    {r.final.source} /{" "}
                    {r.final.local_reason || r.final.category} · 尝试{" "}
                    {r.final.attempt}
                  </strong>
                </p>
                <p>命中规则：</p>
                <code className="historical-rule">
                  <span title={r.final.rule_id}>{r.final.rule_name || "未改写"}</span> ·{" "}
                  {r.final.rule_origin || "—"} · HTTP {r.final.response_status}{" "}
                  · {r.test_config_source === "editing" ? `本次编辑 · 基于 v${r.test_base_version}` : r.draft_revision ? `草稿修订 ${r.draft_revision}` : `配置 v${r.config_version ?? "未知"}`}
                </code>
                {r.final.write_error && (
                  <p>响应写入失败：{r.final.write_error}</p>
                )}
                <p className="diagnostic-footnote">
                  历史记录固定保存，不按当前规则重算。
                  {r.final.match_truncated ? "原始匹配样本已截断。" : ""}
                </p>
                <div className="diagnostic-actions">
                  {["local", "downstream"].includes(r.final.source) && (
                    <button className="button" onClick={() => void seed()}>
                      带入规则测试
                    </button>
                  )}
                  <button
                    className="button"
                    onClick={() =>
                      document
                        .getElementById("request-snapshot-inspector")
                        ?.scrollIntoView({ block: "start" })
                    }
                  >
                    <Code2 size={15} />
                    查看原始报文
                  </button>
                </div>
              </section>
            )}
            <RequestDiagnostics id={p.id} credential={p.credential} onUnauthorized={p.onUnauthorized}/>
            <RequestTimeline
              detail={detail!}
              draft={p.draft}
              selected={attempt}
              onSelect={(sequence) => {
                setAttempt(sequence);
                setTab("response");
                setError("");
              }}
            />
            {selected?.quota_action&&<p className="hint" aria-label="本次欠费Key处理">欠费处理：{{protected_skip:'因保护标记跳过自动停用',disabled:'已自动停用Key',state_conflict:'Key状态已变化，未执行本次自动停用',state_unavailable:'Key状态处理结果未确认'}[selected.quota_action]||selected.quota_action} · 当时保护：{selected.quota_protection===undefined||selected.quota_protection===null?'未记录':selected.quota_protection?'已开启':'未开启'}</p>}
            {selected && <details className="diagnostic-identities log-section">
              <summary>尝试 {selected.sequence} 的技术标识（排障时展开）</summary>
              <dl className="log-meta">
                {Object.entries({ "渠道 ID": selected.channel_id, "Key ID": selected.key_id, "渠道关联 ID": selected.association_id, "目标路由 ID": selected.target_id, "欠费识别来源": selected.classification_rule?.startsWith("global.") ? "全局规则" : selected.classification_rule?.startsWith("channel.") ? "本渠道规则" : "", "欠费识别规则 ID": selected.classification_rule }).map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value || "未记录"}</dd></div>)}
              </dl>
            </details>}
            <section
              className="routing-log-policy log-section"
              aria-label="请求尝试预算"
            >
              <strong>请求当时的预算</strong>
              <p>{policySummary(r.routing_policy)}</p>
              <p>
                实际 {r.channels_tried ?? "未记录"} 渠道 / {r.attempts} 次调用 ·
                停止原因：{r.stop_reason || "未记录"} · 最后尝试：
                {r.last_attempt ?? (r.attempts === 0 ? "无" : "未记录")}
              </p>
            </section>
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
            <section
              className="log-section log-snapshot-section"
              id="request-snapshot-inspector"
              aria-label="原始报文检查器"
            >
              <div className="snapshot-head">
                <h3>{r.source&&r.source!=="business"?"测试原始报文":"原始失败快照"}</h3>
                <button
                  className="text-link"
                  disabled={!selected?.snapshot_id || busy}
                  onClick={() => void seedQuota()}
                >
                  带入欠费识别测试
                </button>
                <button
                  className="text-link"
                  disabled={busy || !hasSnapshot}
                  onClick={() => setSnapshotRefresh((n) => n + 1)}
                >
                  重新读取快照
                </button>
                <span className="hint">
                  按需读取 · 无脱敏 · 采集状态：
                  {
                    captureNames[
                      (snapshotAttempt === "final"
                        ? r.capture_state
                        : selected?.capture_state) || "none"
                    ]
                  }
                </span>
              </div>
              <p className="snapshot-scope">
                {snapshotAttempt === "final"
                  ? "整次请求的最终响应快照"
                  : `尝试 ${attempt} · ${selected ? logChannel(selected) : "渠道未记录"} · ${selected?.target_name || "目标未记录"} · ${selected ? logKey(selected) : "Key 未记录"}`}
                ；
                {tab === "public"
                  ? "展示网关实际对上游返回的内容"
                  : "展示所选尝试的原值"}
              </p>
              <div className="tabs snapshot-tabs">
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
                  {snapshotAttempt === "final"
                    ? r.result === "success"
                      ? "整体请求成功，对上游成功正文不保存。"
                      : "最终失败快照不可用，请检查采集状态；可能尚未刷盘或存在采集缺口。"
                    : selected?.category === "success"
                      ? "本次尝试成功，成功正文不保存。"
                      : "本次失败尝试快照不可用，请检查采集状态；可能尚未刷盘或存在采集缺口。"}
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
                        setCopied("snapshot");
                      } catch {
                        setError("复制失败，请在文本区手动选择复制。");
                      }
                    }}
                  >
                    复制当前快照
                  </button>
                  {copied === "snapshot" && (
                    <span className="hint">已复制</span>
                  )}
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
            </section>
            {quotaSeed && (
              <section className="log-test">
                <h3>尝试 {quotaSeed.attempt} → 当前生效配置欠费识别测试</h3>
                <p className="hint">
                  使用渠道“{quotaSeed.channel.name}
                  ”的生效规则副本；结果不代表历史识别结果，也不修改历史或 Key
                  状态。
                </p>
                <QuotaRuleTester
                  key={`${quotaSeed.attempt}-${quotaSeed.sample.body}`}
                  credential={p.credential}
                  adapter={quotaSeed.channel.adapter}
                  rules={quotaSeed.channel.quota_rules}
                  quotaMode={quotaSeed.channel.quota_mode}
                  globalRules={p.draft.config.settings.global_quota_rules?.[quotaSeed.channel.adapter] || []}
                  seed={quotaSeed.sample}
                />
              </section>
            )}
            {testSeed && (
              <section className="log-test">
                <h3>历史错误 → 当前生效配置规则测试</h3>
                <p className="hint">
                  独立测试副本，不保存配置、不修改历史、不启停Key、不调用下游。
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
      <div className="dialog-footer">
        <button className="button" onClick={p.onClose}>
          收起详情（ESC）
        </button>
        <span />
        {copied === "id" && <small>已复制</small>}
        <button
          className="button"
          onClick={(e) => void copyID(e.currentTarget)}
        >
          <Copy size={15} />
          复制请求 ID
        </button>
        <a href="#channels" className="primary diagnostic-channel-link">
          打开渠道管理
        </a>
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
        entity_name?: string;
      }>
    >([]),
    [error, setError] = useState(""),
    [recentError, setRecentError] = useState(""),
    [auditError, setAuditError] = useState(""),
    [selected, setSelected] = useState(""),
    [range, setRange] = useState("24h"),
    [automatic, setAutomatic] = useState(false),
    [reload, setReload] = useState(0),
    [loading, setLoading] = useState(false);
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
  return (
    <div className="overview-workspace">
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
      {error && (
        <p className="error" role="alert">
          {error}
          {data ? "。以下统计为旧数据，请重新刷新。" : "。暂无此范围统计。"}
        </p>
      )}
      {!data && !error && <p className="hint">读取统计中…</p>}
      {data && (
        <>
          <PageTitleMeta>
            <Gap health={data.health} compact />
          </PageTitleMeta>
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
                `重试后成功 ${totals!.switched} / 拒绝 ${totals!.rejected} / 取消 ${totals!.canceled} / 超时 ${totals!.timed_out}`,
              ],
              [
                "P95 总耗时（分桶近似）",
                p95,
                `已知输入/输出 Token：${totals!.known_input ? totals!.input_tokens : "未知"} / ${totals!.known_output ? totals!.output_tokens : "未知"}`,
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
            ].map(([name, value, hint], index) => {
              const Icon = [Activity, TriangleAlert, Gauge, ShieldCheck][index];
              const tone =
                index === 1 &&
                totals!.requests &&
                totals!.success < totals!.requests
                  ? " is-error"
                  : "";
              return (
                <section
                  className={`card stat overview-metric metric-${index}${tone}`}
                  key={name}
                >
                  <div className="metric-heading">
                    <span>{name}</span>
                    <Icon size={18} />
                  </div>
                  <div className="metric-value">
                    <strong>{value}</strong>
                    <span className={`metric-chip${tone}`}>
                      {index === 0
                        ? range === "24h"
                          ? "近 24h"
                          : "近 7d"
                        : index === 1
                          ? tone
                            ? "有失败记录"
                            : totals!.requests
                              ? "全部成功"
                              : "暂无请求"
                          : index === 3
                            ? data.key_pool_known
                              ? unknown
                                ? "含未知状态"
                                : "状态已读取"
                              : "状态未知"
                            : "分桶近似"}
                    </span>
                  </div>
                  <small>{hint}</small>
                </section>
              );
            })}
          </div>
          <div className="overview-top">
            <section className="card overview-trend">
              <div className="section-heading">
                <h2>请求趋势</h2>
                <span className="hint chart-bucket">
                  每点 {data.window_seconds / 3600} 小时
                </span>
                <span className="chart-window">
                  {logDate(data.from)} ~ {logDate(data.to)} · 总计{" "}
                  {totals!.requests} 次
                </span>
              </div>
              {totals!.requests === 0 ? (
                <p className="empty">暂无请求数据。</p>
              ) : (
                <RequestTrend key={`${data.from}:${data.to}`} data={data} />
              )}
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
              <div className="overview-event-list">
                {(allEvents ? audits : audits.slice(0, 6)).map((a) => (
                  <div className="log-event" key={a.id}>
                    <strong title={`${auditAction(a.action)} · ${auditObject(a)}`}>
                      {auditAction(a.action)} · {auditObject(a)}
                    </strong>
                    <time dateTime={a.created_at}>{logDate(a.created_at)}</time>
                  </div>
                ))}
              </div>
              {!auditError && !audits.length && (
                <p className="empty">暂无动态。</p>
              )}
            </section>
          </div>
          <div className="overview-bottom">
            <section className="card overview-channels">
              <div className="section-heading">
                <h2>
                  渠道统计 <small>点击行筛选右侧请求</small>
                </h2>
                <span className="hint" title="请求归属最终渠道 · 尝试归属实际渠道 · 当前 Key 池 · 非在线探测">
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
                        <td><span className="overview-channel-name" title={c.name || c.id}>{c.name || c.id}</span></td>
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
                      <span className="overview-filter-name" title={data.channels.find((c) => c.id === activeChannel)?.name ?? activeChannel}>
                        {data.channels.find((c) => c.id === activeChannel)?.name ?? activeChannel}
                      </span>
                      <span aria-hidden="true">×</span>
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
