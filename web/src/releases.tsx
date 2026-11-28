import { Fragment, useEffect, useState } from "react";
import { GitBranch, Rocket, RotateCcw, ArrowRight } from "lucide-react";
import { ApiError, get, send } from "./api";
import type {
  BusinessConfig,
  Draft,
  DraftDifference,
  PublicationResult,
  PublishRequest,
  Release,
  ReleasePage,
} from "./contracts";
import { type ManagementProps, managementError } from "./channels";
import { Modal, PageActions } from "./ui";
const labels: Record<string, string> = {
  name: "名称",
  adapter: "适配器",
  id: "标识",
  note: "备注",
  model_id: "模型",
  route_identity_id: "渠道身份",
  base_url: "下游地址",
  enabled: "启用开关",
  protocols: "协议",
  routing_policy: "模型尝试预算",
  max_channels: "最多渠道",
  max_keys_per_channel: "每渠道最多Key",
  max_calls: "整次最多调用",
  max: "数量",
  triggers: "切换条件",
  quota: "明确欠费",
  rate_limit: "限流",
  temporary_unavailable: "暂时不可用",
  model_unavailable: "模型不可用",
  connect_before_send: "发送前连接失败",
  ambiguous_transport: "模糊传输",
  attempt_policy: "兼容模式尝试策略",
  timeouts: "阶段超时",
  header_set: "请求头设置",
  header_remove: "请求头删除",
  ip_rewrite: "IP策略与绑定",
  quota_error_response: "欠费响应",
  quota_rules: "欠费识别补充规则",
  error_rules: "错误规则",
  public_name: "公开名称",
  display_name: "显示友好别名",
  channel_id: "绑定渠道",
  channel_bindings: "渠道关联与目标",
  channel_strategy: "渠道调度策略",
  association_id: "关联标识",
  weight: "权重",
  routing_strategy: "路由策略",
  routes: "目标路由",
  input_usd_per_million: "输入价",
  output_usd_per_million: "输出价",
  cache_read_usd_per_million: "缓存读取价",
  cache_write_usd_per_million: "缓存写入价",
  usd_per_request: "按次价",
  billing_type: "计费方式",
  free_confirmed: "免费确认",
  secret_ref: "凭证身份",
  settings: "全局策略",
  total_seconds: "请求总时长",
  connect_seconds: "连接超时",
  first_response_seconds: "首个有效响应",
  stream_idle_seconds: "流式无数据",
  downstream_name: "目标模型",
  max_attempts: "最多尝试Key",
  mode: "模式",
};
function displayValue(value: string | null) {
  if (value === null) return "（不存在）";
  try {
    const parsed: unknown = JSON.parse(value);
    return typeof parsed === "string"
      ? parsed
      : JSON.stringify(parsed, null, 2);
  } catch {
    return value || "（预览预算已用尽）";
  }
}
function compactChanges(
  before: string | null,
  after: string | null,
): Array<{ path: string; before: string; after: string }> {
  const result: Array<{ path: string; before: string; after: string }> = [];
  try {
    const a = before === null ? undefined : JSON.parse(before),
      b = after === null ? undefined : JSON.parse(after);
    const walk = (a: unknown, b: unknown, path: string) => {
      if (JSON.stringify(a) === JSON.stringify(b) || result.length >= 12)
        return;
      if (a && b && typeof a === "object" && typeof b === "object") {
        for (const key of new Set([...Object.keys(a), ...Object.keys(b)])) {
          walk(
            (a as Record<string, unknown>)[key],
            (b as Record<string, unknown>)[key],
            path ? `${path} / ${labels[key] || key}` : labels[key] || key,
          );
        }
      } else
        result.push({
          path,
          before:
            a === undefined
              ? "无"
              : typeof a === "string"
                ? a
                : JSON.stringify(a),
          after:
            b === undefined
              ? "无"
              : typeof b === "string"
                ? b
                : JSON.stringify(b),
        });
    };
    walk(a, b, "");
  } catch {
    /* Truncated previews remain available in the full field view. */
  }
  return result;
}
export function ReleasesWorkspace(
  props: ManagementProps & { onPublished: () => Promise<void> },
) {
  const {
    credential,
    draft,
    onDraft,
    onUnauthorized,
    onDirtyChange,
    onPublished,
  } = props;
  const [diff, setDiff] = useState<DraftDifference | null>(null),
    [versions, setVersions] = useState<ReleasePage | null>(null),
    [cursor, setCursor] = useState(""),
    [previous, setPrevious] = useState<string[]>([]),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [modal, setModal] = useState<"publish" | Release | null>(null),
    [detail, setDetail] = useState<{
      version_id: number;
      config: BusinessConfig;
    } | null>(null),
    [success, setSuccess] = useState("");
  const [reload, setReload] = useState(0);
  const [discardOpen, setDiscardOpen] = useState(false);
  const [jsonChanges, setJsonChanges] = useState<Record<string, boolean>>({});
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(managementError(e));
  }
  useEffect(() => {
    onDirtyChange(!!modal);
    return () => onDirtyChange(false);
  }, [!!modal, onDirtyChange]);
  useEffect(() => {
    let active = true;
    setBusy(true);
    Promise.all([
      get<DraftDifference>("draft/diff?values=1", credential),
      get<ReleasePage>(
        `releases?limit=50${cursor ? `&cursor=${cursor}` : ""}`,
        credential,
      ),
    ])
      .then(([d, v]) => {
        if (active) {
          setDiff(d);
          setVersions(v);
        }
      })
      .catch((e) => {
        if (active) fail(e);
      })
      .finally(() => {
        if (active) setBusy(false);
      });
    return () => {
      active = false;
    };
  }, [credential, draft.revision, cursor, reload]);
  async function completed(result: PublicationResult) {
    setModal(null);
    setError("");
    setCursor("");
    setPrevious([]);
    setSuccess(
      `已发布新版本 v${result.version_id}${result.source_version ? `，内容来自 v${result.source_version}` : ""}。Key即时启停状态保持不变。`,
    );
    onDraft(result.draft);
    await onPublished();
  }
  async function discard() {
    if (!diff) return;
    setBusy(true);
    setError("");
    try {
      const d = await send<Draft>("draft/discard", credential, "POST", {
        expected_draft_revision: diff.draft_revision,
        expected_active_version: diff.active_version,
      });
      onDraft(d);
      setDiscardOpen(false);
      setSuccess("草稿已恢复为当前活动配置。Key即时状态保持不变。");
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  async function inspect(id: number) {
    setBusy(true);
    try {
      setDetail(
        await get<{ version_id: number; config: BusinessConfig }>(
          `releases/${id}`,
          credential,
        ),
      );
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <PageActions>
        <button
          className="button"
          disabled={busy}
          onClick={() => setReload((v) => v + 1)}
        >
          刷新
        </button>
      </PageActions>
      {discardOpen && (
        <Modal
          title="放弃全部草稿变更"
          onClose={() => {
            if (!busy) setDiscardOpen(false);
          }}
        >
          <div className="dialog-body">
            <p>
              恢复为当前活动配置。未发布的渠道、模型与报价等改动会被放弃，Key即时启停状态及历史记录保持不变。
            </p>
          </div>
          <div className="dialog-footer">
            <button
              className="button"
              disabled={busy}
              onClick={() => setDiscardOpen(false)}
            >
              取消
            </button>
            <button
              className="primary danger"
              disabled={busy}
              onClick={() => void discard()}
            >
              确认放弃全部变更
            </button>
          </div>
        </Modal>
      )}
      {error && (
        <div className="error" role="alert">
          {error}
        </div>
      )}
      {success && (
        <div className="notice" role="status">
          {success}
        </div>
      )}
      <section className="card release-summary">
        <div className="release-stage current">
          <span className="hint">当前活动配置</span>
          <strong>
            <GitBranch size={16} /> v{diff?.active_version ?? "…"}
          </strong>
          <span className="badge">新请求正在使用</span>
        </div>
        <ArrowRight className="release-arrow" size={22} />
        <div className="release-stage next">
          <span className="hint">待发布草稿</span>
          <strong>revision {diff?.draft_revision ?? draft.revision}</strong>
          <span className="hint">
            基于 v{draft.base_version_id} · {diff?.changes.length ?? 0} 项变更
          </span>
        </div>
        <div className="row-actions">
          <button
            className="button"
            disabled={busy || !diff?.changes.length}
            onClick={() => setDiscardOpen(true)}
          >
            放弃草稿
          </button>
          <button
            className="primary"
            disabled={busy || !diff?.changes.length}
            onClick={() => setModal("publish")}
          >
            <Rocket size={14} />
            检查并发布
          </button>
        </div>
      </section>
      <section className="card management-table-card release-workspace">
        <div className="section-heading">
          <h2>
            草稿差异审计{" "}
            <span className="badge amber">{diff?.changes.length ?? 0} 项</span>
          </h2>
          <span className="hint">仅发布后影响新请求，已持有的快照不变</span>
        </div>
        <div className="table-scroll">
          <table className="diff-table">
            <thead>
              <tr>
                <th>分类</th>
                <th>配置项</th>
                <th>变更</th>
                <th>字段与旧值 → 新值</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {diff?.changes.map((d, i) => (
                <Fragment key={`${d.section}-${d.id}-${i}`}>
                  <tr>
                    <td>
                      <strong>
                        {(
                          {
                            channels: "渠道管理",
                            models: "模型与报价",
                            prices: "模型与报价",
                            settings: "系统设置",
                            keys: "Key成员",
                          } as Record<string, string>
                        )[d.section] ?? d.section}
                      </strong>
                    </td>
                    <td>
                      <strong>{d.name}</strong>
                      <small className="cell-small">{d.id}</small>
                    </td>
                    <td>
                      <span className="badge">{d.action}</span>
                    </td>
                    <td>
                      <div className="field-differences">
                        {d.values?.length
                          ? d.values.map((v) => (
                              <details
                                className="field-difference"
                                key={v.field}
                                open={
                                  d.values!.length < 4 &&
                                  !/^[\[{]/.test(v.after ?? v.before ?? "")
                                }
                              >
                                <summary>
                                  <span>{labels[v.field] || v.field}</span>
                                  {/^[\[{]/.test(v.after ?? v.before ?? "") && (
                                    <span className="compact-value-diff">
                                      {compactChanges(v.before, v.after).map(
                                        (c, i) => (
                                          <span
                                            key={i}
                                            className="compact-change"
                                          >
                                            <span>{c.path}</span>
                                            <del>{c.before}</del>
                                            <ArrowRight size={12} />
                                            <ins>{c.after}</ins>
                                          </span>
                                        ),
                                      )}
                                      <small>展开查看字段快照</small>
                                    </span>
                                  )}
                                </summary>
                                <div className="value-comparison">
                                  <div className="before-value">
                                    <span>活动值</span>
                                    <pre>{displayValue(v.before)}</pre>
                                    {v.before_truncated && (
                                      <small>预览已截断，请查看完整配置</small>
                                    )}
                                  </div>
                                  <ArrowRight size={13} />
                                  <div className="after-value">
                                    <span>草稿值</span>
                                    <pre>{displayValue(v.after)}</pre>
                                    {v.after_truncated && (
                                      <small>预览已截断，请查看完整配置</small>
                                    )}
                                  </div>
                                </div>
                              </details>
                            ))
                          : d.fields.map((f) => labels[f] || f).join("、")}
                      </div>
                    </td>
                    <td>
                      <button
                        className="text-link"
                        aria-expanded={!!jsonChanges[`${d.section}-${d.id}`]}
                        onClick={() =>
                          setJsonChanges((v) => ({
                            ...v,
                            [`${d.section}-${d.id}`]:
                              !v[`${d.section}-${d.id}`],
                          }))
                        }
                      >
                        查看 JSON
                      </button>
                    </td>
                  </tr>
                  {jsonChanges[`${d.section}-${d.id}`] && (
                    <tr className="diff-json-row">
                      <td colSpan={5}>
                        <pre
                          className="config-preview"
                          aria-label="配置变更 JSON"
                        >
                          {JSON.stringify(d, null, 2)}
                        </pre>
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
          {!diff?.changes.length && (
            <div className="empty compact-empty">
              {busy ? "读取中…" : "草稿与当前活动配置一致。"}
            </div>
          )}
        </div>
      </section>
      <section className="card management-table-card release-workspace">
        <div className="section-heading">
          <h2>历史版本</h2>
          <span className="hint">回滚会重新校验内容并发布为新版本</span>
        </div>
        <div className="table-scroll">
          <table className="release-table">
            <thead>
              <tr>
                <th>版本</th>
                <th>发布时间</th>
                <th>说明</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {versions?.items.map((v) => (
                <tr key={v.id}>
                  <td>
                    <strong>v{v.id}</strong>{" "}
                    {v.id === diff?.active_version && (
                      <span className="badge">当前活动</span>
                    )}
                  </td>
                  <td>{new Date(v.created_at).toLocaleString("zh-CN")}</td>
                  <td>{v.note || "—"}</td>
                  <td>
                    <div className="row-actions">
                      <button
                        className="text-link"
                        disabled={busy}
                        onClick={() => void inspect(v.id)}
                      >
                        查看配置
                      </button>
                      <button
                        className="text-link"
                        disabled={busy || v.id === diff?.active_version}
                        onClick={() => setModal(v)}
                      >
                        <RotateCcw size={12} />
                        回滚为新版本
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className="table-pagination">
          <span>每页最多50个版本</span>
          <button
            className="button"
            disabled={!previous.length || busy}
            onClick={() => {
              setCursor(previous[previous.length - 1]);
              setPrevious(previous.slice(0, -1));
            }}
          >
            上一页
          </button>
          <button
            className="button"
            disabled={!versions?.next_cursor || busy}
            onClick={() => {
              setPrevious([...previous, cursor]);
              setCursor(versions!.next_cursor!);
            }}
          >
            下一页
          </button>
        </div>
      </section>
      {modal && diff && (
        <PublishDialog
          credential={credential}
          diff={diff}
          source={modal === "publish" ? undefined : modal}
          onClose={() => setModal(null)}
          onComplete={completed}
          onError={fail}
        />
      )}{" "}
      {detail && (
        <Modal
          title={`配置版本 v${detail.version_id}`}
          subtitle="只读持久配置，凭证仅为不透明引用；不包含启动凭证或DSN。"
          onClose={() => setDetail(null)}
        >
          <div className="dialog-body">
            <pre className="config-preview">
              {JSON.stringify(detail.config, null, 2)}
            </pre>
          </div>
          <div className="dialog-footer">
            <button className="button" onClick={() => setDetail(null)}>
              关闭
            </button>
          </div>
        </Modal>
      )}
    </>
  );
}
function PublishDialog({
  credential,
  diff,
  source,
  onClose,
  onComplete,
  onError,
}: {
  credential: string;
  diff: DraftDifference;
  source?: Release;
  onClose: () => void;
  onComplete: (r: PublicationResult) => Promise<void>;
  onError: (e: unknown) => void;
}) {
  const [expected] = useState({
      expected_draft_revision: diff.draft_revision,
      expected_active_version: diff.active_version,
    }),
    [note, setNote] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function submit() {
    setBusy(true);
    setError("");
    const body: PublishRequest = {
      ...expected,
      note,
      ...(source ? { source_version: source.id } : {}),
    };
    try {
      await onComplete(
        await send<PublicationResult>(
          source ? "releases/rollback" : "draft/publish",
          credential,
          "POST",
          body,
        ),
      );
    } catch (e) {
      setError(managementError(e));
      onError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title={source ? `回滚配置 v${source.id}` : "发布配置"}
      subtitle="统一发布后新获取的快照使用新版本，已在途版本保留至引用释放。"
      onClose={() => {
        if (!busy) onClose();
      }}
    >
      <div className="dialog-body">
        {error && (
          <div className="error" role="alert">
            {error}
          </div>
        )}
        <div className="publish-basis">
          <Rocket size={24} />
          <strong>
            {source
              ? `将历史 v${source.id} 重新发布为新版本`
              : `${diff.changes.length}项草稿更改统一生效`}
          </strong>
        </div>
        {!source && (
          <ul className="publish-changes">
            {diff.changes.map((c, i) => (
              <li key={i}>
                {c.section} · {c.name} · {c.action}
              </li>
            ))}
          </ul>
        )}
        {source && (
          <p className="hint">
            这会替换当前草稿内容；缺少秘密引用、IP冲突或报价不可表达时拒绝回滚。
          </p>
        )}
        <label>
          发布说明（选填）
          <textarea
            aria-label="发布说明"
            rows={3}
            maxLength={1024}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </label>
        <div className="notice">
          只修改业务配置，Key欠费停用与管理员手动启停状态保持不变。
        </div>
      </div>
      <div className="dialog-footer">
        <button className="button" disabled={busy} onClick={onClose}>
          继续编辑
        </button>
        <button
          className="primary"
          disabled={busy}
          onClick={() => void submit()}
        >
          {source ? "确认回滚并发布" : "确认发布"}
        </button>
      </div>
    </Modal>
  );
}
