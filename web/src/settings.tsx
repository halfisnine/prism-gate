import { responsesRestriction } from "./routing-policy";
import { useEffect, useState } from "react";
import { CheckCheck } from "lucide-react";
import { ErrorRulesEditor } from "./error-rules";
import { ApiError, get, send } from "./api";
import type { Draft, Settings, Timeouts } from "./contracts";
import { managementError, type ManagementProps } from "./channels";
const timeoutNames: Record<keyof Timeouts, string> = {
  connect_seconds: "连接超时",
  first_response_seconds: "首个有效响应超时",
  stream_idle_seconds: "流式无数据超时",
  total_seconds: "请求总时长",
};
export function SettingsWorkspace({
  credential,
  draft,
  onDraft,
  onUnauthorized,
  onDirtyChange,
}: ManagementProps) {
  const [tab, setTab] = useState("routing"),
    [form, setForm] = useState<Settings>(() =>
      structuredClone(draft.config.settings),
    ),
    [baseline, setBaseline] = useState(JSON.stringify(draft.config.settings)),
    [revision, setRevision] = useState(draft.revision),
    [max, setMax] = useState<number | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [ruleEditing, setRuleEditing] = useState(false);
  const dirty = JSON.stringify(form) !== baseline;
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(managementError(e));
  }
  useEffect(() => {
    onDirtyChange(dirty || ruleEditing);
    return () => onDirtyChange(false);
  }, [dirty, ruleEditing, onDirtyChange]);
  useEffect(() => {
    if (dirty) return;
    setForm(structuredClone(draft.config.settings));
    setBaseline(JSON.stringify(draft.config.settings));
    setRevision(draft.revision);
  }, [draft.revision]);
  useEffect(() => {
    let active = true;
    get<{ max_request_duration_seconds: number }>("capabilities", credential)
      .then((r) => {
        if (active) setMax(r.max_request_duration_seconds);
      })
      .catch((e) => {
        if (active) fail(e);
      });
    return () => {
      active = false;
    };
  }, [credential]);
  async function save() {
    if (ruleEditing) return;
    setBusy(true);
    setError("");
    try {
      const d = await send<Draft>("draft", credential, "PATCH", {
        draft_revision: revision,
        settings: form,
      });
      setRevision(d.revision);
      setForm(structuredClone(d.config.settings));
      setBaseline(JSON.stringify(d.config.settings));
      onDraft(d);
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
      <div className="settings-layout">
        <aside className="settings-nav">
          {[
            ["errors", "最终错误消息"],
            ["routing", "调度与超时"],
            ["logs", "日志与保留"],
            ["access", "接入与数据库"],
          ].map(([id, label]) => (
            <button
              key={id}
              disabled={ruleEditing}
              className={tab === id ? "active" : ""}
              onClick={() => setTab(id)}
            >
              {label}
            </button>
          ))}
        </aside>
        <section className="card settings-content">
          {tab === "routing" && (
            <>
              <h2>全局默认调度</h2>
              <p className="hint">
                新模式的次数和总时长在“模型与报价 →
                基本配置”设置；下面的次数和总时长仅用于兼容原策略的模型，可由渠道覆盖。连接、首响应、流式无数据超时对两种模式都适用。
              </p>
              <p className="responses-restriction">{responsesRestriction}</p>
              <label>
                尝试策略
                <select
                  aria-label="全局尝试策略"
                  value={form.attempt_policy.mode}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      attempt_policy:
                        e.target.value === "all"
                          ? { mode: "all" }
                          : { mode: "limited", max_attempts: 3 },
                    })
                  }
                >
                  <option value="limited">限制不同Key数量</option>
                  <option value="all">尝试全部可用Key</option>
                </select>
              </label>
              {form.attempt_policy.mode === "limited" && (
                <label>
                  最多尝试Key数（含首次）
                  <input
                    aria-label="全局最多尝试Key数"
                    type="number"
                    min="1"
                    value={form.attempt_policy.max_attempts}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        attempt_policy: {
                          mode: "limited",
                          max_attempts: Number(e.target.value),
                        },
                      })
                    }
                  />
                </label>
              )}
              <h2>阶段超时与兼容模式总时长</h2>
              <div className="form-grid">
                {(Object.keys(timeoutNames) as (keyof Timeouts)[]).map(
                  (field) => (
                    <label key={field}>
                      {timeoutNames[field]}（秒）
                      <input
                        aria-label={`全局${timeoutNames[field]}`}
                        type="number"
                        min="1"
                        max={max ?? undefined}
                        value={form.timeouts[field]}
                        onChange={(e) =>
                          setForm({
                            ...form,
                            timeouts: {
                              ...form.timeouts,
                              [field]: Number(e.target.value),
                            },
                          })
                        }
                      />
                    </label>
                  ),
                )}
              </div>
              <p className="hint">
                兼容模式的总时长覆盖整次请求；跨渠道模式使用各模型的总时长，均不会为每次尝试重置。服务端保护上限：
                {max === null ? "读取中…" : `${max}秒`}。
              </p>
              <p className="hint">
                当前
                {
                  draft.config.channels.filter(
                    (c) => c.attempt_policy || Object.keys(c.timeouts).length,
                  ).length
                }
                个渠道有独立覆盖，在渠道管理中调整。
              </p>
            </>
          )}
          {tab === "errors" && (
            <>
              <h2>全局最终错误消息</h2>
              <ErrorRulesEditor
                credential={credential}
                rules={form.error_rules}
                globalRules={form.error_rules}
                channels={draft.config.channels}
                scope="global"
                onChange={(error_rules) => setForm({ ...form, error_rules })}
                onEditingChange={setRuleEditing}
              />
            </>
          )}
          {tab === "logs" && (
            <>
              <h2>日志与保留</h2>
              <dl>
                <div>
                  <dt>请求日志</dt>
                  <dd>保留7天</dd>
                </div>
                <div>
                  <dt>成功请求正文</dt>
                  <dd>不保存</dd>
                </div>
                <div>
                  <dt>失败快照</dt>
                  <dd>有界保存请求/响应正文、原始错误和认证头原值</dd>
                </div>
                <div>
                  <dt>下游凭证</dt>
                  <dd>配置凭证加密，普通列表不返回明文</dd>
                </div>
              </dl>
              <p className="hint">
                日志采集与清理会在对应功能接入，本分区展示已确定的策略。
              </p>
            </>
          )}
          {tab === "access" && (
            <>
              <h2>接入与数据库</h2>
              <dl>
                <div>
                  <dt>上游接入</dt>
                  <dd>HTTP，IP + 端口</dd>
                </div>
                <div>
                  <dt>接入凭证</dt>
                  <dd>启动配置中固定两个上游槽位，与管理员凭证分离</dd>
                </div>
                <div>
                  <dt>单实例存储</dt>
                  <dd>SQLite本地文件，无网络加密连接</dd>
                </div>
                <div>
                  <dt>多实例存储</dt>
                  <dd>共享PostgreSQL，默认sslmode=disable；集群尚未开放</dd>
                </div>
                <div>
                  <dt>下游连接</dt>
                  <dd>按渠道HTTP/HTTPS地址；HTTPS正常验证证书</dd>
                </div>
              </dl>
              <p className="hint">
                凭证、DSN和数据库模式通过部署配置维护，此处不提供在线编辑。
              </p>
            </>
          )}
          <div className="settings-save-bar">
            <span className="hint">
              草稿 revision {revision} · {dirty ? "有未保存修改" : "已保存"}
            </span>
            <div className="row-actions">
              <button
                className="button"
                disabled={!dirty || busy}
                onClick={() => {
                  setForm(structuredClone(draft.config.settings));
                  setRevision(draft.revision);
                  setError("");
                }}
              >
                放弃修改
              </button>
              <button
                className="primary"
                disabled={!dirty || busy || max === null || ruleEditing}
                onClick={() => void save()}
              >
                <CheckCheck size={14} />
                保存设置草稿
              </button>
            </div>
          </div>
        </section>
      </div>
    </>
  );
}
