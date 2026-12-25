import { responsesRestriction } from "./routing-policy";
import { useEffect, useState } from "react";
import { CheckCheck } from "lucide-react";
import { QuotaRulesEditor, ChannelQuotaRulesEditor } from "./quota-rules";
import { ErrorRulesEditor } from "./error-rules";
import { ApiError, get, send } from "./api";
import type { Adapter, Channel, ChannelWrite, Draft, Settings, Timeouts } from "./contracts";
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
  const [errorSection, setErrorSection] = useState<"quota" | "messages">(
    "quota",
  );
  const [channelID, setChannelID] = useState(
    draft.config.channels[0]?.id || "",
  );
  const [channelForm, setChannelForm] = useState<Channel | null>(() =>
    structuredClone(draft.config.channels[0] || null),
  );
  const [channelBaseline, setChannelBaseline] = useState(
    JSON.stringify(draft.config.channels[0] || null),
  );
  const [globalAdapter, setGlobalAdapter] = useState<Adapter>("newapi");
  const channelDirty = JSON.stringify(channelForm) !== channelBaseline;
  const channelScope = tab === "errors" && !!channelForm;
  const activeDirty = channelScope ? channelDirty : dirty;
  function reset() {
    const channel =
      draft.config.channels.find((c) => c.id === channelID) || null;
    setChannelForm(structuredClone(channel));
    setChannelBaseline(JSON.stringify(channel));
    setForm(structuredClone(draft.config.settings));
    setBaseline(JSON.stringify(draft.config.settings));
    setRevision(draft.revision);
    setError("");
  }
  function changeContext(section: "quota" | "messages", id: string) {
    if (ruleEditing || busy) return;
    if (id !== channelID && (dirty || channelDirty)) {
      if (!window.confirm("当前有未保存的修改，放弃修改并切换配置范围？"))
        return;
      reset();
    }
    const channel = draft.config.channels.find((c) => c.id === id) || null;
    if (id !== channelID) {
      setChannelForm(structuredClone(channel));
      setChannelBaseline(JSON.stringify(channel));
    }
    setChannelID(id);
    setErrorSection(section);
    setError("");
  }
  function changeTab(id: string) {
    if (busy || ruleEditing) return;
    if (
      (channelDirty || (dirty && id === "errors" && channelForm)) &&
      id !== tab
    ) {
      if (!window.confirm("当前渠道有未保存的修改，放弃修改并切换？")) return;
      reset();
    }
    setTab(id);
  }
  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 401) onUnauthorized();
    setError(managementError(e));
  }
  useEffect(() => {
    onDirtyChange(dirty || channelDirty || ruleEditing);
    return () => onDirtyChange(false);
  }, [dirty, channelDirty, ruleEditing, onDirtyChange]);
  useEffect(() => {
    if (dirty || channelDirty || ruleEditing) return;
    reset();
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
	const retentionDays = form.request_log_retention_days ?? 7;
	if (!channelScope && (!Number.isInteger(retentionDays) || retentionDays < 1 || retentionDays > 365)) {
	  setError("请求日志保留天数请填写1至365天的整数。");
	  return;
	}
	if (!channelScope && Number.isInteger(form.request_log_retention_days) && (form.request_log_retention_days ?? 7) >= 1 && (form.request_log_retention_days ?? 7) < (draft.config.settings.request_log_retention_days ?? 7) &&
	  !window.confirm(`将请求日志保留期从 ${draft.config.settings.request_log_retention_days ?? 7} 天缩短为 ${form.request_log_retention_days} 天？超期日志、失败快照和诊断正文将停止展示，并由后台分批清理；清理后无法通过延长保留期找回。`)) return;
    setBusy(true);
    setError("");
    try {
      let d: Draft;
      if (channelScope && channelForm) {
        // Submit only writable channel fields. Pricing sources and network/IP
        // settings are preserved by omission, without resending read-only data.
        const id = channelForm.id;
        const body: ChannelWrite = {
          draft_revision: revision,
          name: channelForm.name,
          adapter: channelForm.adapter,
          base_url: channelForm.base_url,
          enabled: channelForm.enabled,
          protocols: channelForm.protocols,
          attempt_policy: channelForm.attempt_policy,
          timeouts: channelForm.timeouts,
          error_rules: channelForm.error_rules,
          quota_rules: channelForm.quota_rules,
          quota_mode: channelForm.quota_mode,
          quota_error_response: channelForm.quota_error_response,
        };
        d = await send<Draft>(`channels/${id}`, credential, "PATCH", body);
        const channel = d.config.channels.find((c) => c.id === id) || null;
        setChannelForm(structuredClone(channel));
        setChannelBaseline(JSON.stringify(channel));
      } else {
        d = await send<Draft>("draft", credential, "PATCH", {
          draft_revision: revision,
          settings: form,
        });
      }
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
            ["errors", "错误处理"],
            ["routing", "调度与超时"],
            ["discovery", "模型发现"],
            ["logs", "日志与保留"],
            ["access", "接入与数据库"],
          ].map(([id, label]) => (
            <button
              key={id}
              disabled={ruleEditing || busy}
              className={tab === id ? "active" : ""}
              onClick={() => changeTab(id)}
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
          {tab === "discovery" && <>
            <h2>下游模型发现</h2>
            <label className="settings-discovery-field"><span>下游模型发现缓存时间（分钟）</span>
              <input aria-label="下游模型发现缓存时间（分钟）" type="number" min="1" max="1440"
                value={form.model_discovery_cache_minutes ?? 20}
                onChange={e => setForm({...form, model_discovery_cache_minutes: Number(e.target.value)})}/>
            </label>
            <p className="hint">默认20分钟，可设为1至1440分钟。同一渠道共用模型清单；过期先显示已有清单并后台刷新，手动刷新立即重新获取。缓存保留在当前浏览器会话，退出登录后清理。</p>
          </>}
          {tab === "errors" && (
            <>
              <h2>错误处理</h2>
              <p className="hint">
                先识别是否明确欠费，再按请求最终失败原因选择返回消息。两类规则独立配置。
              </p>
              <div
                className="tabs error-processing-tabs"
                role="tablist"
                aria-label="错误处理类型"
              >
                <button
                  role="tab"
                  aria-selected={errorSection === "quota"}
                  className={errorSection === "quota" ? "selected" : ""}
                  disabled={busy || ruleEditing}
                  onClick={() =>
                    changeContext(
                      "quota",
                      channelID,
                    )
                  }
                >
                  欠费识别
                </button>
                <button
                  role="tab"
                  aria-selected={errorSection === "messages"}
                  className={errorSection === "messages" ? "selected" : ""}
                  disabled={busy || ruleEditing}
                  onClick={() => changeContext("messages", channelID)}
                >
                  最终错误消息
                </button>
              </div>
              <label className="error-scope-picker">
                配置范围
                <select
                  aria-label="错误处理配置范围"
                  value={channelID}
                  disabled={busy || ruleEditing}
                  onChange={(e) => changeContext(errorSection, e.target.value)}
                >
                  <option value="">{errorSection === "quota" ? "全局规则" : "全局默认"}</option>
                  {draft.config.channels.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name} · {c.adapter}
                    </option>
                  ))}
                </select>
              </label>
              {errorSection === "quota" ? (
                channelForm ? (
                  <ChannelQuotaRulesEditor
                    key={`quota-${channelID}`}
                    mode={channelForm.quota_mode}
                    onModeChange={quota_mode => setChannelForm({...channelForm, quota_mode})}
                    globalRules={form.global_quota_rules?.[channelForm.adapter] || []}
                    credential={credential}
                    adapter={channelForm.adapter}
                    value={channelForm.quota_rules}
                    onChange={(quota_rules) =>
                      setChannelForm({ ...channelForm, quota_rules })
                    }
                    onEditingChange={setRuleEditing}
                  />
                ) : (
                  <div>
                    <label className="settings-inline-field"><span>渠道类型</span>
                      <select aria-label="全局欠费规则渠道类型" value={globalAdapter} disabled={busy || ruleEditing}
                        onChange={e => {
                          if (dirty && !window.confirm("当前有未保存的修改，放弃修改并切换渠道类型？")) return;
                          if (dirty) reset();
                          setGlobalAdapter(e.target.value as Adapter);
                        }}>
                        <option value="newapi">NewAPI</option><option value="sub2api">Sub2API</option><option value="openai_compatible">OpenAI 兼容</option>
                      </select>
                    </label>
                    <p className="hint">保存后影响 {draft.config.channels.filter(c => c.adapter === globalAdapter && c.quota_mode === "inherit").length} 个采用“全局＋本渠道”的渠道；其他渠道保持原设置。</p>
                    <QuotaRulesEditor key={`global-quota-${globalAdapter}`} credential={credential} adapter={globalAdapter} scope="global"
                      value={form.global_quota_rules?.[globalAdapter] || []}
                      onChange={rules => setForm({...form, global_quota_rules: {...form.global_quota_rules, [globalAdapter]: rules}})}
                      onEditingChange={setRuleEditing}/>
                  </div>
                )
              ) : channelForm ? (
                <div key={`messages-${channelID}`}>
                  <h3>渠道最终错误消息</h3>
                  <p className="hint">
                    优先匹配本渠道规则，未命中时使用全局规则。模型路由不可用只使用全局规则。
                  </p>
                  <label className="settings-inline-field">
                    <span>欠费最终失败消息</span>
                    <select
                      aria-label="渠道欠费响应方式"
                      value={
                        channelForm.quota_error_response
                          ? channelForm.quota_error_response.enabled
                            ? "custom"
                            : "disabled"
                          : "inherit"
                      }
                      onChange={(e) =>
                        setChannelForm({
                          ...channelForm,
                          quota_error_response:
                            e.target.value === "inherit"
                              ? null
                              : {
                                  enabled: e.target.value === "custom",
                                  message:
                                    channelForm.quota_error_response?.message ||
                                    "",
                                },
                        })
                      }
                    >
                      <option value="inherit">继承全局</option>
                      <option value="custom">使用本渠道消息</option>
                      <option value="disabled">关闭本渠道欠费覆盖</option>
                    </select>
                  </label>
                  {channelForm.quota_error_response?.enabled && (
                    <label className="settings-message-field">
                      <span>自定义消息</span>
                      <textarea
                        aria-label="渠道欠费消息"
                        rows={3}
                        value={channelForm.quota_error_response.message}
                        onChange={(e) =>
                          setChannelForm({
                            ...channelForm,
                            quota_error_response: {
                              enabled: true,
                              message: e.target.value,
                            },
                          })
                        }
                      />
                    </label>
                  )}
                  <ErrorRulesEditor
                    credential={credential}
                    rules={channelForm.error_rules}
                    globalRules={form.error_rules}
                    channels={draft.config.channels}
                    scope="channel"
                    quotaOverride={channelForm.quota_error_response}
                    onChange={(error_rules) =>
                      setChannelForm({ ...channelForm, error_rules })
                    }
                    onEditingChange={setRuleEditing}
                  />
                </div>
              ) : (
                <>
                  <h3>全局最终错误消息</h3>
                  <ErrorRulesEditor
                    key="global"
                    credential={credential}
                    rules={form.error_rules}
                    globalRules={form.error_rules}
                    channels={draft.config.channels}
                    scope="global"
                    onChange={(error_rules) =>
                      setForm({ ...form, error_rules })
                    }
                    onEditingChange={setRuleEditing}
                  />
                </>
              )}
            </>
          )}
          {tab === "logs" && (
            <>
              <h2>日志与保留</h2>
              <label>
                请求日志保留天数
                <input type="number" min="1" max="365" step="1"
                  aria-label="请求日志保留天数" value={form.request_log_retention_days ?? 7}
                  disabled={busy}
                  onChange={e => setForm({...form, request_log_retention_days: Number(e.target.value)})}/>
              </label>
              <p className="hint">可设置 1～365 天，默认 7 天。保存并生效后无需重启，对已有和后续请求日志、失败快照、持久诊断及已保存正文统一生效。</p>
              <dl>
                <div>
                  <dt>当前生效保留期</dt>
                  <dd>保留 {draft.config.settings.request_log_retention_days ?? 7} 天</dd>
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
                  <dt>操作审计</dt>
                  <dd>保留 30 天</dd>
                </div>
                <div>
                  <dt>下游凭证</dt>
                  <dd>配置凭证加密，普通列表不返回明文</dd>
                </div>
              </dl>
              <p className="hint">
                超期记录停止展示，后台按批清理，通常在下一轮清理时处理（最长约一小时开始，积压分批继续）。延长保留期无法恢复已清理的数据。保留天数不增加日志和正文的存储配额；配额不足仍可能存在采集缺口。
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
              配置编辑标识 {revision} ·{" "}
              {activeDirty ? "有未保存修改" : "已保存"}
            </span>
            <div className="row-actions">
              <button
                className="button"
                disabled={!activeDirty || busy || ruleEditing}
                onClick={reset}
              >
                放弃修改
              </button>
              <button
                className="primary"
                disabled={!activeDirty || busy || max === null || ruleEditing}
                onClick={() => void save()}
              >
                <CheckCheck size={14} />
                {channelScope ? "保存并生效" : "保存并生效"}
              </button>
            </div>
          </div>
        </section>
      </div>
    </>
  );
}
