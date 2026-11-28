import { useEffect, useState } from "react";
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
import { Modal } from "./ui";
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
  attempt_policy: "尝试策略",
  timeouts: "阶段超时",
  header_set: "请求头设置",
  header_remove: "请求头删除",
  ip_rewrite: "IP策略与绑定",
  quota_error_response: "欠费响应",
  quota_rules: "欠费识别补充规则",
  error_rules: "错误规则",
  public_name: "公开名称",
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
  }, [credential, draft.revision, cursor]);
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
    if (
      !diff ||
      !window.confirm(
        "放弃整个未发布草稿，恢复为当前活动配置？Key即时启停状态和历史记录保持不变。",
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      const d = await send<Draft>("draft/discard", credential, "POST", {
        expected_draft_revision: diff.draft_revision,
        expected_active_version: diff.active_version,
      });
      onDraft(d);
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
            onClick={() => void discard()}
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
              </tr>
            </thead>
            <tbody>
              {diff?.changes.map((d, i) => (
                <tr key={`${d.section}-${d.id}-${i}`}>
                  <td>{d.section}</td>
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
                              open={d.values!.length < 4}
                            >
                              <summary>{labels[v.field] || v.field}</summary>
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
                </tr>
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
