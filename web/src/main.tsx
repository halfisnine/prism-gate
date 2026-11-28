import { OperationsPanel } from "./operations-status";
import { ResourceLifecycle } from "./lifecycle";
import { useEffect, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import {
  Activity,
  Database,
  FileText,
  GitBranch,
  Layers3,
  LayoutDashboard,
  LogOut,
  Menu,
  Network,
  RefreshCw,
  Settings2,
  ShieldCheck,
  X,
} from "lucide-react";
import { get, ApiError, type Draft, type Runtime, type Release } from "./api";
import { ModelsWorkspace } from "./models";
import { ChannelsWorkspace } from "./channels";
import { ReleasesWorkspace } from "./releases";
import { SettingsWorkspace } from "./settings";
import { LogsWorkspace, OverviewWorkspace } from "./logs";
import "./styles.css";
import "./next-ui.css";

const pages = [
  { id: "overview", name: "运行概览", icon: LayoutDashboard },
  { id: "channels", name: "渠道管理", icon: Network },
  { id: "models", name: "模型与报价", icon: Layers3 },
  { id: "logs", name: "请求日志", icon: FileText },
  { id: "releases", name: "草稿与发布", icon: GitBranch },
  { id: "settings", name: "系统设置", icon: Settings2 },
  { id: "runtime", name: "系统状态", icon: Activity },
];
const activePage = () =>
  location.hash === "#keys"
    ? "channels"
    : pages.some((p) => p.id === location.hash.slice(1))
      ? location.hash.slice(1)
      : "overview";
type State = { draft: Draft; runtime: Runtime; releases: Release[] };
function Brand() {
  return (
    <div className="brand">
      <span className="brand-mark">
        <svg viewBox="0 0 40 40" aria-hidden="true">
          <path d="M20 8 32 30H8ZM20 8v22M8 30l18-11" />
        </svg>
      </span>
      <span>
        PrismGate<small>棱镜网关</small>
      </span>
    </div>
  );
}
function App() {
  const [credential, setCredential] = useState("");
  const [input, setInput] = useState("");
  const [state, setState] = useState<State | null>(null);
  const [page, setPage] = useState(activePage);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [menu, setMenu] = useState(false);
  const [refreshToken, setRefreshToken] = useState(0);
  const [modelsDirty, setModelsDirty] = useState(false);
  useEffect(() => {
    const handler = () => {
      const next = activePage();
      if (modelsDirty && next !== page) {
        history.replaceState(null, "", `#${page}`);
        setError("请先保存或放弃当前页面中的未保存修改，再离开页面。");
        return;
      }
      setError("");
      setPage(next);
      setMenu(false);
    };
    window.addEventListener("hashchange", handler);
    return () => window.removeEventListener("hashchange", handler);
  }, [modelsDirty, page]);
  useEffect(() => {
    if (!modelsDirty) setError("");
  }, [modelsDirty]);
  useEffect(() => {
    if (!modelsDirty) return;
    const guard = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [modelsDirty]);
  async function load(key: string) {
    await get("session", key);
    const [draft, runtime, releases] = await Promise.all([
      get<Draft>("draft", key),
      get<Runtime>("runtime", key),
      get<{ items: Release[] }>("releases", key),
    ]);
    setState({ draft, runtime, releases: releases.items });
  }
  async function login(e: FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      await load(input);
      setCredential(input);
      setInput("");
    } catch (e) {
      setError(
        e instanceof ApiError ? e.message : "无法连接服务，请检查连接后重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  const logout = () => {
    setCredential("");
    setInput("");
    setState(null);
    setError("");
  };
  async function refresh(onlyRuntime = false) {
    setBusy(true);
    setError("");
    try {
      if (onlyRuntime) {
        const runtime = await get<Runtime>("runtime", credential);
        setState((current) => (current ? { ...current, runtime } : current));
      } else await load(credential);
      setRefreshToken((v) => v + 1);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) logout();
      setError(e instanceof Error ? e.message : "读取失败。");
    } finally {
      setBusy(false);
    }
  }
  if (!credential || !state)
    return (
      <main className="login-screen">
        <section className="login-card">
          <Brand />
          <div className="login-heading">
            <ShieldCheck size={25} />
            <h1>管理员登录</h1>
            <p>使用配置文件中的管理员 Key 进入控制台。</p>
          </div>
          <form onSubmit={login}>
            <label htmlFor="admin-key">管理员 Key</label>
            <input
              id="admin-key"
              type="password"
              value={input}
              onChange={(e) => setInput(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              required
            />
            <p className="hint">仅保留在当前页面内存中，刷新后需重新输入。</p>
            {error && (
              <p className="error" role="alert">
                {error}
              </p>
            )}
            <button className="primary" disabled={busy}>
              {busy ? "正在验证…" : "登录"}
            </button>
          </form>
        </section>
      </main>
    );
  const current = pages.find((p) => p.id === page)!;
  const { draft, runtime } = state;
  return (
    <div className="shell">
      {menu && (
        <button
          aria-label="关闭导航遮罩"
          className="overlay"
          onClick={() => setMenu(false)}
        />
      )}
      <aside className={`sidebar ${menu ? "open" : ""}`}>
        <Brand />
        <nav>
          {pages.map((p, i) => (
            <div key={p.id}>
              {(i === 0 || i === 3) && (
                <div className="nav-label">
                  {i === 0 ? "工作空间" : "管理与运维"}
                </div>
              )}
              <a href={`#${p.id}`} className={page === p.id ? "selected" : ""}>
                <p.icon size={18} />
                {p.name}
              </a>
            </div>
          ))}
        </nav>
        <div className="sidebar-status">
          <span className="dot" />
          管理服务已连接
          <small>
            {runtime.mode === "standalone"
              ? "单实例"
              : runtime.mode === "cluster"
                ? "多实例"
                : runtime.mode}{" "}
            · {runtime.database}
          </small>
        </div>
      </aside>
      <div className="main-shell">
        <header>
          <button
            className="menu-button"
            aria-label={menu ? "关闭导航" : "打开导航"}
            onClick={() => setMenu(!menu)}
          >
            {menu ? <X size={19} /> : <Menu size={19} />}
          </button>
          <span>
            控制台 <span className="breadcrumb">›</span>{" "}
            <strong>{current.name}</strong>
          </span>
          <button
            onClick={() => {
              if (modelsDirty) setError("请先保存或放弃当前编辑，再退出。");
              else logout();
            }}
            className="logout"
          >
            <LogOut size={15} />
            退出
          </button>
        </header>
        <main className="page">
          <div className="page-head">
            <div>
              <h1>{current.name}</h1>
              <p>
                {page === "models"
                  ? "统一管理模型映射和对上游报价。"
                  : page === "channels"
                    ? "管理下游渠道、Key 池、请求头和 IP 声明。"
                    : page === "overview"
                      ? "查看请求趋势、渠道统计与近期活动。"
                      : "管理网关的配置与运行数据。"}
              </p>
            </div>
            {page !== "overview" && (
              <button
                className="button"
                disabled={busy}
                onClick={() => void refresh(page === "runtime")}
              >
                <RefreshCw size={14} />
                {busy ? "读取中…" : "刷新"}
              </button>
            )}
          </div>
          {["channels", "models", "releases", "settings"].includes(page) && (
            <div className="notice">
              业务配置保存为草稿，发布后生效；Key 启停立即生效。
            </div>
          )}
          {error && (
            <div className="error" role="alert">
              {error}
            </div>
          )}
          {page === "overview" && (
            <OverviewWorkspace
              credential={credential}
              draft={draft}
              onUnauthorized={logout}
              refreshToken={refreshToken}
            />
          )}
          {page === "channels" && (
            <ChannelsWorkspace
              initialKeyPool={location.hash === "#keys"}
              credential={credential}
              draft={draft}
              onDraft={(next) =>
                setState((prev) => (prev ? { ...prev, draft: next } : prev))
              }
              onUnauthorized={logout}
              onDirtyChange={setModelsDirty}
            />
          )}
          {page === "models" && (
            <ModelsWorkspace
              credential={credential}
              draft={draft}
              onDraft={(next) =>
                setState((prev) => (prev ? { ...prev, draft: next } : prev))
              }
              onUnauthorized={logout}
              onDirtyChange={setModelsDirty}
            />
          )}
          {page === "logs" && (
            <LogsWorkspace
              credential={credential}
              draft={draft}
              onUnauthorized={logout}
              refreshToken={refreshToken}
            />
          )}
          {page === "releases" && (
            <ReleasesWorkspace
              credential={credential}
              draft={draft}
              onDraft={(next) =>
                setState((prev) => (prev ? { ...prev, draft: next } : prev))
              }
              onUnauthorized={logout}
              onDirtyChange={setModelsDirty}
              onPublished={refresh}
            />
          )}
          {page === "settings" && (
            <SettingsWorkspace
              credential={credential}
              draft={draft}
              onDraft={(next) =>
                setState((prev) => (prev ? { ...prev, draft: next } : prev))
              }
              onUnauthorized={logout}
              onDirtyChange={setModelsDirty}
            />
          )}
          {page === "runtime" && (
            <>
              <section className="card">
                <h2>
                  <Database size={17} />
                  实例状态
                </h2>
                <dl>
                  <div>
                    <dt>服务版本</dt>
                    <dd>{runtime.version}</dd>
                  </div>
                  <div>
                    <dt>Go 版本</dt>
                    <dd>{runtime.go_version}</dd>
                  </div>
                  <div>
                    <dt>运行方式</dt>
                    <dd>
                      {runtime.mode === "standalone"
                        ? "单实例"
                        : runtime.mode === "cluster"
                          ? "多实例"
                          : runtime.mode}{" "}
                      · {runtime.database}
                    </dd>
                  </div>
                  {runtime.cluster_status?.mode === "cluster" && (
                    <>
                      <div>
                        <dt>集群／实例</dt>
                        <dd>
                          {runtime.cluster_status.cluster_id} /{" "}
                          {runtime.cluster_status.instance_id}
                        </dd>
                      </div>
                      <div>
                        <dt>接入凭证代次</dt>
                        <dd>
                          {runtime.operations.cluster_known
                            ? runtime.cluster_status.auth_epoch
                            : "未知"}
                        </dd>
                      </div>
                      <div>
                        <dt>维护状态</dt>
                        <dd>
                          {!runtime.operations.cluster_known
                            ? "未知"
                            : runtime.cluster_status.maintenance
                              ? "维护中 · 不接纳新推理或新尝试"
                              : "正常"}
                        </dd>
                      </div>
                      <div>
                        <dt>身份检查</dt>
                        <dd>
                          {!runtime.operations.cluster_known
                            ? "未知"
                            : runtime.cluster_status.identity_matches
                              ? "一致"
                              : "不一致 · 不就绪"}
                        </dd>
                      </div>
                    </>
                  )}
                  <div>
                    <dt>运行时间</dt>
                    <dd>{runtime.uptime_seconds} 秒</dd>
                  </div>
                  <div>
                    <dt>Go 堆分配</dt>
                    <dd>
                      {runtime.operations.sample_stale
                        ? "未知"
                        : `${(runtime.heap_alloc_bytes / 1048576).toFixed(2)} MiB`}
                    </dd>
                  </div>
                  <div>
                    <dt>协程数</dt>
                    <dd>
                      {runtime.operations.sample_stale
                        ? "未知"
                        : runtime.goroutines}
                    </dd>
                  </div>
                  <div>
                    <dt>资源采样时间</dt>
                    <dd>
                      {new Date(runtime.sampled_at).toLocaleString("zh-CN")}
                    </dd>
                  </div>
                  <div>
                    <dt>推理就绪</dt>
                    <dd>
                      {runtime.inference_ready
                        ? "是 · Chat / Responses / Messages / Gemini"
                        : "否 · 暂不可接入"}
                    </dd>
                  </div>
                </dl>
                <p className="hint">
                  资源每 30
                  秒采样，刷新读取缓存，不触发重新采集。堆分配不等于进程总内存。
                </p>
              </section>
              <OperationsPanel
                value={runtime.operations}
                credential={credential}
                clustered={runtime.mode === "cluster"}
              />
              <ResourceLifecycle
                credential={credential}
                revision={state!.draft.revision}
                onRefresh={refresh}
              />
            </>
          )}
          <footer>PrismGate · 棱镜网关 · 管理控制台</footer>
        </main>
      </div>
    </div>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
