import React, {
  useEffect,
  useMemo,
  useState,
  type ReactNode,
  type FormEvent,
} from "react";
import { createRoot } from "react-dom/client";
import {
  Activity,
  ArrowDown,
  ArrowDownLeft,
  ArrowRight,
  ArrowUpRight,
  Box,
  Check,
  CheckCheck,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  CircleHelp,
  Clock3,
  Code2,
  Copy,
  Database,
  Download,
  Ellipsis,
  ExternalLink,
  FileClock,
  FileText,
  Fingerprint,
  FlaskConical,
  GitBranch,
  Globe,
  History,
  Info,
  KeyRound,
  Layers3,
  LayoutDashboard,
  ListFilter,
  Loader2,
  LogOut,
  Menu,
  Network,
  PanelLeftClose,
  Pencil,
  Play,
  Plus,
  Radio,
  RefreshCw,
  Rocket,
  Route,
  Search,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Terminal,
  Trash2,
  Upload,
  X,
  type LucideIcon,
} from "lucide-react";
import {
  baseConfig,
  channelColors,
  clone,
  formatPrice,
  initialStates,
  protocolNames,
  seedAudits,
  seedLogs,
  type Audit,
  type Channel,
  type Config,
  type KeyState,
  type Model,
  type ModelRoute,
  type Page,
  type PoolKey,
  type Protocol,
  type RequestLog,
  type Settings,
} from "./data";
import { previewRouting, routeExclusion } from "./routing";
import { ErrorRulesWorkspace } from "./error-rules-ui";
import {
  resolveError,
  validateRules,
  errorEnvelope,
  type RuleTestSeed,
} from "./error-rules";
import "./styles.css";

const nav: {
  group: string;
  items: { id: Page; title: string; icon: LucideIcon }[];
}[] = [
  {
    group: "工作空间",
    items: [
      { id: "overview", title: "运行概览", icon: LayoutDashboard },
      { id: "channels", title: "渠道管理", icon: Network },
      { id: "keys", title: "Key 池", icon: KeyRound },
      { id: "models", title: "模型与报价", icon: Layers3 },
    ],
  },
  {
    group: "管理与运维",
    items: [
      { id: "logs", title: "请求日志", icon: FileText },
      { id: "releases", title: "草稿与发布", icon: GitBranch },
      { id: "settings", title: "系统设置", icon: Settings2 },
      { id: "runtime", title: "系统状态", icon: Activity },
    ],
  },
];
const pageNames = Object.fromEntries(
  nav.flatMap((g) => g.items.map((i) => [i.id, i.title])),
) as Record<Page, string>;
const timeNow = () =>
  new Date()
    .toLocaleTimeString("zh-CN", { hour12: false, timeZone: "Asia/Shanghai" })
    .slice(0, 5);
const uid = () => Math.random().toString(36).slice(2, 9);
function Badge({
  children,
  tone = "gray",
  dot = false,
}: {
  children: ReactNode;
  tone?: string;
  dot?: boolean;
}) {
  return (
    <span className={`badge ${tone}`}>
      {dot && <span className="badge-dot" />}
      {children}
    </span>
  );
}
function Button({
  children,
  icon: Icon,
  variant = "secondary",
  className = "",
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  icon?: LucideIcon;
  variant?: string;
}) {
  return (
    <button className={`button ${variant} ${className}`} {...props}>
      {Icon && <Icon size={15} strokeWidth={1.8} />}
      {children}
    </button>
  );
}
function IconButton({
  icon: Icon,
  label,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  icon: LucideIcon;
  label: string;
}) {
  return (
    <button className="icon-button" aria-label={label} title={label} {...props}>
      <Icon size={17} strokeWidth={1.7} />
    </button>
  );
}
function Field({
  label,
  hint,
  children,
  className = "",
}: {
  label: string;
  hint?: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <label className={`field ${className}`}>
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  );
}
function Toggle({
  checked,
  onChange,
  label,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      className={`toggle ${checked ? "on" : ""}`}
      onClick={() => onChange(!checked)}
    >
      <span />
    </button>
  );
}
function Tabs({
  items,
  value,
  onChange,
}: {
  items: { id: string; label: string; count?: number }[];
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <div className="tabs">
      {items.map((i) => (
        <button
          key={i.id}
          className={value === i.id ? "active" : ""}
          onClick={() => onChange(i.id)}
        >
          {i.label}
          {i.count !== undefined && <span>{i.count}</span>}
        </button>
      ))}
    </div>
  );
}
function Empty({
  text = "没有符合条件的记录",
  detail = "试试调整搜索内容或筛选条件。",
}: {
  text?: string;
  detail?: string;
}) {
  return (
    <div className="empty">
      <Search size={26} />
      <h3>{text}</h3>
      <p>{detail}</p>
    </div>
  );
}
function Notice({
  children,
  tone = "info",
}: {
  children: ReactNode;
  tone?: string;
}) {
  return (
    <div className={`notice ${tone}`}>
      <Info size={16} />
      <div>{children}</div>
    </div>
  );
}
function SectionHead({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: ReactNode;
}) {
  return (
    <div className="section-head">
      <div>
        <h2>{title}</h2>
        {description && <p>{description}</p>}
      </div>
      {actions}
    </div>
  );
}
function PageHead({
  title,
  description,
  actions,
  eyebrow,
}: {
  title: string;
  description: string;
  actions?: ReactNode;
  eyebrow?: string;
}) {
  return (
    <div className="page-head">
      <div>
        {eyebrow && <div className="eyebrow">{eyebrow}</div>}
        <h1>{title}</h1>
        <p>{description}</p>
      </div>
      <div className="head-actions">{actions}</div>
    </div>
  );
}
function ProtocolBadges({ protocols }: { protocols: Protocol[] }) {
  return (
    <div className="protocols">
      {protocols.map((p) => (
        <span key={p} className={`protocol p-${p.toLowerCase()}`}>
          {p}
        </span>
      ))}
    </div>
  );
}
function ChannelMark({
  channel,
  small = false,
}: {
  channel: Channel;
  small?: boolean;
}) {
  const i = baseConfig.channels.findIndex((c) => c.id === channel.id);
  return (
    <span
      className={`channel-mark ${small ? "small" : ""}`}
      style={{ "--mark": channelColors[Math.max(i, 0)] } as React.CSSProperties}
    >
      {channel.adapter === "Sub2API" ? (
        <Sparkles size={small ? 14 : 19} />
      ) : (
        <Box size={small ? 14 : 19} />
      )}
    </span>
  );
}
function Modal({
  title,
  subtitle,
  children,
  onClose,
  wide = false,
}: {
  title: string;
  subtitle?: string;
  children: ReactNode;
  onClose: () => void;
  wide?: boolean;
}) {
  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", fn);
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", fn);
      document.body.style.overflow = prev;
    };
  }, [onClose]);
  return (
    <div
      className="modal-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <section
        className={`modal ${wide ? "wide" : ""}`}
        role="dialog"
        aria-modal="true"
        aria-label={title}
      >
        <div className="modal-head">
          <div>
            <h2>{title}</h2>
            {subtitle && <p>{subtitle}</p>}
          </div>
          <IconButton icon={X} label="关闭弹窗" onClick={onClose} />
        </div>
        {children}
      </section>
    </div>
  );
}
function Drawer({
  title,
  subtitle,
  children,
  onClose,
  wide = false,
}: {
  title: string;
  subtitle?: string;
  children: ReactNode;
  onClose: () => void;
  wide?: boolean;
}) {
  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", fn);
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", fn);
      document.body.style.overflow = prev;
    };
  }, [onClose]);
  return (
    <div
      className="drawer-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <section
        className={`drawer ${wide ? "wide" : ""}`}
        role="dialog"
        aria-modal="true"
        aria-label={title}
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">PRISMGATE CONSOLE</div>
            <h2>{title}</h2>
            {subtitle && <p>{subtitle}</p>}
          </div>
          <IconButton icon={X} label="关闭详情" onClick={onClose} />
        </div>
        {children}
      </section>
    </div>
  );
}
function Money({ value }: { value: number }) {
  return (
    <span className="money">
      <span>$</span>
      {formatPrice(value)}
    </span>
  );
}
function App() {
  const [page, setPage] = useState<Page>(() => {
    const p = (
      location.hash.slice(1) === "policies"
        ? "channels"
        : location.hash.slice(1)
    ) as Page;
    return pageNames[p] ? p : "overview";
  });
  const [published, setPublished] = useState<Config>(clone(baseConfig));
  const [draft, setDraft] = useState<Config>(() => {
    const c = clone(baseConfig);
    c.models[0].input = 2.8;
    c.channels[3].errorMode = "custom";
    c.channels[3].errorMessage = "当前模型暂不可用，请稍后重试或联系管理员。";
    return c;
  });
  const [states, setStates] = useState<Record<string, KeyState>>(initialStates);
  const [changes, setChanges] = useState<string[]>([
    "gpt-4o 输入报价：$2.50 → $2.80 / 百万 Token",
    "南风通道：设置独立欠费错误响应",
  ]);
  const [versions, setVersions] = useState<
    { id: number; time: string; note: string; snapshot: Config }[]
  >([
    {
      id: 12,
      time: "今天 13:48",
      note: "新增 Gemini 通道与模型映射",
      snapshot: clone(baseConfig),
    },
    {
      id: 11,
      time: "昨天 18:36",
      note: "调整 Claude 模型报价",
      snapshot: clone(baseConfig),
    },
    {
      id: 10,
      time: "11月24日 10:32",
      note: "初始化渠道、Key 池及 IP 绑定",
      snapshot: clone(baseConfig),
    },
  ]);
  const [audits, setAudits] = useState<Audit[]>(seedAudits);
  const [logs, setLogs] = useState<RequestLog[]>(seedLogs);
  const [toast, setToast] = useState<{ text: string; id: number } | null>(null);
  const [modal, setModal] = useState<ReactNode>(null);
  const [editingChannel, setEditingChannel] = useState<Channel | null>(null);
  const [ruleTestSeed, setRuleTestSeed] = useState<RuleTestSeed | null>(null);
  const [logDetail, setLogDetail] = useState<RequestLog | null>(null);
  const [keyDetail, setKeyDetail] = useState<PoolKey | null>(null);
  const [keyFilter, setKeyFilter] = useState("all");
  const [channelFilter, setChannelFilter] = useState("all");
  const [query, setQuery] = useState("");
  const [mobileNav, setMobileNav] = useState(false);
  const [period, setPeriod] = useState("24h");
  const [deployment, setDeployment] = useState("single");
  const [session, setSession] = useState("管理员");
  const activeVersion = versions[0].id;
  const enabledKeys = published.keys.filter(
    (k) => states[k.id]?.enabled,
  ).length;
  const disabledKeys = published.keys.length - enabledKeys;
  const unbound = published.keys.filter(
    (k) =>
      published.channels.find((c) => c.id === k.channelId)?.ipRewrite && !k.ip,
  ).length;
  const notify = (text: string) => setToast({ text, id: Date.now() });
  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(null), 3400);
    return () => clearTimeout(t);
  }, [toast]);
  useEffect(() => {
    const handler = () => {
      const p = (
        location.hash.slice(1) === "policies"
          ? "channels"
          : location.hash.slice(1)
      ) as Page;
      if (pageNames[p]) {
        setPage(p);
        setQuery("");
      }
    };
    window.addEventListener("hashchange", handler);
    return () => window.removeEventListener("hashchange", handler);
  }, []);
  const navigate = (p: Page) => {
    setPage(p);
    if (p === "channels") setChannelFilter("all");
    location.hash = p;
    setQuery("");
    setMobileNav(false);
  };
  const audit = (title: string, detail: string, kind: Audit["kind"]) =>
    setAudits((a) => [{ time: timeNow(), title, detail, kind }, ...a]);
  const saveDraft = (next: Config, description: string) => {
    setDraft(next);
    setChanges((c) => [...c.filter((x) => x !== description), description]);
    audit("保存配置草稿", description, "config");
    notify("已保存到草稿，发布后生效");
  };
  const setKeyEnabled = (ids: string[], enabled: boolean, quota = false) => {
    setStates((prev) => {
      const next = { ...prev };
      ids.forEach((id) => {
        const old = next[id] || {
          enabled: true,
          reason: "",
          disabledAt: "",
          revision: 0,
        };
        next[id] = {
          enabled,
          reason: enabled
            ? ""
            : quota
              ? "余额不足，当前余额 $0.12，本次预扣需要 $0.50"
              : "管理员手动停用",
          disabledAt: enabled ? "" : `今天 ${timeNow()}`,
          revision: old.revision + 1,
        };
      });
      return next;
    });
    audit(
      enabled ? "手动启用 Key" : quota ? "Key 因明确欠费停用" : "手动停用 Key",
      `${ids.length} 个 Key · 固定 IP 保留`,
      "runtime",
    );
    notify(`${ids.length} 个 Key 已${enabled ? "启用" : "停用"}，立即生效`);
  };
  const channelById = (id: string, from = published) =>
    from.channels.find((c) => c.id === id)!;
  const showConfirm = (
    title: string,
    text: string,
    action: () => void,
    label = "确认",
    danger = false,
  ) =>
    setModal(
      <Modal title={title} onClose={() => setModal(null)}>
        <div className="modal-body">
          <p className="confirm-text">{text}</p>
        </div>
        <div className="modal-footer">
          <Button onClick={() => setModal(null)}>取消</Button>
          <Button
            variant={danger ? "danger" : "primary"}
            onClick={() => {
              action();
              setModal(null);
            }}
          >
            {label}
          </Button>
        </div>
      </Modal>,
    );
  const publish = (note: string) => {
    const id = activeVersion + 1;
    setPublished(clone(draft));
    setVersions((v) => [
      {
        id,
        time: `今天 ${timeNow()}`,
        note: note || "发布配置草稿",
        snapshot: clone(draft),
      },
      ...v,
    ]);
    setChanges([]);
    audit(
      `配置版本 v${id} 已发布`,
      "模型、渠道及报价已同步更新；Key 运行状态保持",
      "release",
    );
    notify(`v${id} 已发布，后续请求使用新配置`);
  };
  const openPublish = () => {
    if (!changes.length) {
      notify("当前没有待发布的更改");
      return;
    }
    setModal(
      <PublishModal
        changes={changes}
        version={activeVersion + 1}
        onClose={() => setModal(null)}
        onPublish={(note) => {
          publish(note);
          setModal(null);
        }}
      />,
    );
  };
  const openImport = () =>
    setModal(
      <ImportKeysModal
        channels={draft.channels}
        onClose={() => setModal(null)}
        onImport={(channelId, values) => {
          const next = clone(draft),
            channel = next.channels.find((c) => c.id === channelId)!;
          const existing = new Set(
            next.keys
              .filter((k) => k.channelId === channelId)
              .map((k) => k.token),
          );
          let duplicate = 0;
          const added: PoolKey[] = [];
          const occupied = new Set(
            [...published.keys, ...next.keys]
              .filter((k) => k.channelId === channelId)
              .map((k) => k.ip)
              .filter(Boolean),
          );
          values.forEach((value) => {
            if (existing.has(value)) {
              duplicate++;
              return;
            }
            existing.add(value);
            const ip = channel.ipRewrite
              ? channel.ips.find((ip) => !occupied.has(ip)) || ""
              : "";
            if (ip) occupied.add(ip);
            const k = {
              id: `key-${uid()}`,
              channelId,
              name: `${channel.adapter.toLowerCase()}-${next.keys.filter((k) => k.channelId === channelId).length + 1}`,
              token: value,
              ip,
              created: `今天 ${timeNow()}`,
            };
            next.keys.push(k);
            added.push(k);
          });
          if (added.length) {
            setStates((prev) => ({
              ...prev,
              ...Object.fromEntries(
                added.map((k) => [
                  k.id,
                  { enabled: true, reason: "", disabledAt: "", revision: 1 },
                ]),
              ),
            }));
            saveDraft(next, `${channel.name}：导入 ${added.length} 个 Key`);
          }
          setModal(null);
          notify(
            `新增 ${added.length} 个，重复 ${duplicate} 个；发布后加入轮询`,
          );
        }}
      />,
    );
  const openKey = (k: PoolKey) => setKeyDetail(k);
  const simulateQuota = (k: PoolKey) => {
    setKeyEnabled([k.id], false, true);
    setLogs((l) => [
      {
        id: `req_demo_${uid()}`,
        time: `${timeNow()}:00`,
        model:
          published.models.find((m) => m.channelId === k.channelId)?.name ||
          "gpt-4o",
        protocol: "OpenAI",
        routeId:
          published.models
            .find((m) => m.channelId === k.channelId)
            ?.routes.find((r) => r.enabled)?.id || "demo-route",
        targetModel:
          published.models
            .find((m) => m.channelId === k.channelId)
            ?.routes.find((r) => r.enabled)?.target || "demo-model",
        channelId: k.channelId,
        keyId: k.id,
        attempts: 1,
        result: "error",
        duration: "0.32 s",
        first: "—",
        tokens: "—",
        detail: "余额不足，当前余额 $0.12，本次预扣需要 $0.50",
        upstream: "upstream-a",
        switched: false,
      },
      ...l,
    ]);
  };
  const openBatchPrice = (models: Model[], ids: string[]) =>
    setModal(
      <BatchPriceModal
        models={models}
        initialSelected={ids}
        onClose={() => setModal(null)}
        onSave={(models) => {
          saveDraft({ ...clone(draft), models }, "批量更新模型报价");
          setModal(null);
        }}
      />,
    );
  const openModel = (model?: Model) =>
    setModal(
      <ModelModal
        model={model}
        channels={draft.channels}
        keys={draft.keys}
        states={states}
        onClose={() => setModal(null)}
        onSave={(m) => {
          const next = clone(draft);
          const index = next.models.findIndex((x) => x.id === m.id);
          if (next.models.some((x) => x.name === m.name && x.id !== m.id)) {
            notify("对外模型名称已存在");
            return;
          }
          if (index >= 0) next.models[index] = m;
          else next.models.push(m);
          saveDraft(
            next,
            `${index >= 0 ? "编辑" : "新增"}模型映射与报价：${m.name}`,
          );
          setModal(null);
        }}
      />,
    );
  const resetDemo = () =>
    showConfirm(
      "重置演示数据",
      "将恢复初始渠道、Key 状态、草稿及日志。此操作仅影响当前页面的模拟数据。",
      () => {
        setPublished(clone(baseConfig));
        setDraft(clone(baseConfig));
        setStates(initialStates());
        setChanges([]);
        setLogs(seedLogs);
        setAudits(seedAudits);
        setVersions([
          {
            id: 12,
            time: "今天 13:48",
            note: "初始演示版本",
            snapshot: clone(baseConfig),
          },
        ]);
        notify("演示数据已重置");
      },
      "重置原型",
    );
  return (
    <div className="app-shell">
      {mobileNav && (
        <div className="mobile-overlay" onClick={() => setMobileNav(false)} />
      )}
      <aside className={`sidebar ${mobileNav ? "open" : ""}`}>
        <button className="brand" onClick={() => navigate("overview")}>
          <span className="brand-logo">
            <svg viewBox="0 0 40 40" aria-hidden="true">
              <path d="M20 8 32 30H8Z" />
              <path d="M20 8v22M8 30l18-11" />
            </svg>
          </span>
          <span>
            PrismGate<small>棱镜网关</small>
          </span>
        </button>
        <div className="workspace">
          <span className="workspace-icon">
            <Box size={17} />
          </span>
          <div>
            默认工作空间<small>Production workspace</small>
          </div>
          <ChevronDown size={14} />
        </div>
        <nav>
          {nav.map((g) => (
            <div className="nav-group" key={g.group}>
              <div className="nav-label">{g.group}</div>
              {g.items.map((i) => (
                <button
                  key={i.id}
                  onClick={() => navigate(i.id)}
                  className={`nav-item ${page === i.id ? "selected" : ""}`}
                >
                  <i.icon size={18} strokeWidth={1.75} />
                  <span>{i.title}</span>
                  {i.id === "keys" && disabledKeys > 0 && (
                    <span className="nav-count warning-count">
                      {disabledKeys}
                    </span>
                  )}
                  {i.id === "releases" && changes.length > 0 && (
                    <span className="nav-count">{changes.length}</span>
                  )}
                </button>
              ))}
            </div>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="node-status">
            <span className="live-dot" />
            <span>
              网关运行中
              <small>
                {deployment === "single"
                  ? "node-a · 单实例"
                  : "2 个节点 · 集群演示"}
              </small>
            </span>
            <span className="node-version">v0.1</span>
          </div>
          <button
            className="sidebar-help"
            onClick={() =>
              setModal(<HelpModal onClose={() => setModal(null)} />)
            }
          >
            <CircleHelp size={17} />
            原型使用指南
            <ArrowUpRight size={14} />
          </button>
        </div>
      </aside>
      <div className="main-shell">
        <header className="topbar">
          <div className="breadcrumbs">
            <IconButton
              icon={Menu}
              label="打开导航"
              className="mobile-menu"
              onClick={() => setMobileNav(!mobileNav)}
            />
            <span className="breadcrumb-home">控制台</span>
            <ChevronRight size={13} />
            <strong>{pageNames[page]}</strong>
            <span className="prototype-label">
              <FlaskConical size={12} />
              交互原型
            </span>
          </div>
          <div className="topbar-right">
            <span className="topbar-time">2026 年 11 月 26 日</span>
            <button
              className={`draft-pill ${changes.length ? "" : "clean"}`}
              onClick={() => navigate("releases")}
            >
              <span className="draft-dot" />
              {changes.length ? `${changes.length} 项待发布` : "配置已同步"}
              <ChevronRight size={13} />
            </button>
            <span className="topbar-divider" />
            <button
              className="avatar"
              aria-label="管理员登录"
              onClick={() =>
                setModal(
                  <LoginModal
                    onClose={() => setModal(null)}
                    onLogin={() => {
                      setSession("管理员");
                      setModal(null);
                      notify("已进入演示管理会话");
                    }}
                  />,
                )
              }
            >
              A
            </button>
          </div>
        </header>
        <main className={`page-content page-${page}`}>
          {page === "overview" && (
            <>
              <PageHead
                eyebrow="YOUR GATEWAY, AT A GLANCE"
                title="运行概览"
                description="流量、渠道与 Key 池的运行情况，尽在此处。"
                actions={
                  <>
                    <Button
                      icon={RefreshCw}
                      onClick={() => notify("演示数据已刷新")}
                    >
                      刷新数据
                    </Button>
                    <Button
                      icon={Plus}
                      variant="primary"
                      onClick={() => {
                        navigate("channels");
                        setEditingChannel({
                          ...clone(baseConfig.channels[0]),
                          id: `ch-${uid()}`,
                          name: "",
                          baseUrl: "",
                          ips: [],
                          protocols: ["OpenAI"],
                          headers: [],
                          ipRewrite: false,
                        });
                      }}
                    >
                      新增渠道
                    </Button>
                  </>
                }
              />
              <div className="overview-meta">
                <div>
                  <span className="live-dot" />
                  <span>所有服务运行正常</span>
                  <span className="meta-divider">/</span>
                  <span className="muted">最近更新于 14:32:48</span>
                </div>
                <div className="segmented">
                  <button
                    className={period === "24h" ? "active" : ""}
                    onClick={() => setPeriod("24h")}
                  >
                    近 24 小时
                  </button>
                  <button
                    className={period === "7d" ? "active" : ""}
                    onClick={() => setPeriod("7d")}
                  >
                    近 7 天
                  </button>
                </div>
              </div>
              <div className="stats-grid">
                <StatCard
                  label="请求总量"
                  value={period === "24h" ? "82,469" : "546,812"}
                  unit="次"
                  icon={Route}
                  trend="12.8%"
                  note="较上一周期"
                  spark="requests"
                />
                <StatCard
                  label="请求成功率"
                  value="99.68"
                  unit="%"
                  icon={CircleCheck}
                  trend="0.24%"
                  note="较上一周期"
                  spark="success"
                />
                <StatCard
                  label="平均首响应"
                  value="486"
                  unit="ms"
                  icon={Clock3}
                  trend="8.6%"
                  note="较上一周期"
                  down
                  spark="latency"
                />
                <StatCard
                  label="可用 Key"
                  value={String(enabledKeys)}
                  unit={`/ ${published.keys.length}`}
                  icon={KeyRound}
                  note={`${disabledKeys} 个已停用 · ${unbound} 个未绑定 IP`}
                  spark="keys"
                  action={() => {
                    setKeyFilter("disabled");
                    navigate("keys");
                  }}
                />
              </div>
              <div className="overview-middle">
                <section className="card traffic-card">
                  <SectionHead
                    title="请求趋势"
                    description="按小时查看请求分布与成功情况"
                    actions={
                      <div className="chart-legend">
                        <span>
                          <i className="legend-dot" />
                          请求量
                        </span>
                        <span>
                          <i className="legend-dash" />
                          上一周期
                        </span>
                        <button
                          className="small-menu"
                          aria-label="查看趋势说明"
                          onClick={() =>
                            notify("图表为模拟数据，用于对齐统计展示方式")
                          }
                        >
                          <Ellipsis size={18} />
                        </button>
                      </div>
                    }
                  />
                  <TrafficChart period={period} />
                  <div className="chart-bottom">
                    <span>
                      <span className="live-dot" />
                      当前并发 <strong>8</strong>
                      <span className="muted"> / 16</span>
                    </span>
                    <span className="muted">
                      峰值 <strong>7,482</strong> 次 / 小时
                    </span>
                  </div>
                </section>
                <section className="card pool-card">
                  <SectionHead
                    title="Key 池水位"
                    actions={
                      <IconButton
                        icon={ArrowUpRight}
                        label="查看 Key 池"
                        onClick={() => navigate("keys")}
                      />
                    }
                  />
                  <div className="donut-wrap">
                    <svg className="donut" viewBox="0 0 160 160">
                      <circle
                        cx="80"
                        cy="80"
                        r="61"
                        fill="none"
                        stroke="#f0f3f1"
                        strokeWidth="13"
                      />
                      <circle
                        cx="80"
                        cy="80"
                        r="61"
                        fill="none"
                        stroke="#21896b"
                        strokeWidth="13"
                        strokeDasharray={`${(enabledKeys / published.keys.length) * 383} 383`}
                        strokeLinecap="round"
                        transform="rotate(-90 80 80)"
                      />
                      <circle
                        cx="80"
                        cy="80"
                        r="61"
                        fill="none"
                        stroke="#e9b563"
                        strokeWidth="13"
                        strokeDasharray={`${Math.max(0, (disabledKeys / published.keys.length) * 383 - 8)} 383`}
                        strokeDashoffset={
                          (-enabledKeys / published.keys.length) * 383 - 7
                        }
                        strokeLinecap="round"
                        transform="rotate(-90 80 80)"
                      />
                    </svg>
                    <div className="donut-label">
                      <strong>
                        {enabledKeys}
                        <span>/{published.keys.length}</span>
                      </strong>
                      <span>可用 Key</span>
                    </div>
                  </div>
                  <div className="pool-legend">
                    <span>
                      <i style={{ background: "#21896b" }} />
                      可用<strong>{enabledKeys}</strong>
                    </span>
                    <span>
                      <i style={{ background: "#e9b563" }} />
                      已停用<strong>{disabledKeys}</strong>
                    </span>
                  </div>
                  <div className="pool-callout">
                    <div>
                      <span className="soft-icon amber">
                        <KeyRound size={15} />
                      </span>
                      <span>
                        {disabledKeys
                          ? `${disabledKeys} 个 Key 等待充值后恢复`
                          : "所有 Key 均已启用"}
                      </span>
                    </div>
                    <button
                      onClick={() => {
                        setKeyFilter("disabled");
                        navigate("keys");
                      }}
                    >
                      查看
                      <ArrowRight size={13} />
                    </button>
                  </div>
                </section>
              </div>
              <div className="overview-lower">
                <section className="card channel-overview">
                  <SectionHead
                    title="渠道运行情况"
                    description={`${published.channels.length} 个渠道 · ${published.models.length} 个模型映射`}
                    actions={
                      <button
                        className="text-link"
                        onClick={() => navigate("channels")}
                      >
                        管理渠道
                        <ArrowRight size={14} />
                      </button>
                    }
                  />
                  <div className="table-scroll">
                    <table>
                      <thead>
                        <tr>
                          <th>渠道名称</th>
                          <th>Key 可用</th>
                          <th>请求成功率</th>
                          <th>首响应</th>
                          <th>状态</th>
                        </tr>
                      </thead>
                      <tbody>
                        {published.channels.map((c, i) => {
                          const keys = published.keys.filter(
                              (k) => k.channelId === c.id,
                            ),
                            enabled = keys.filter(
                              (k) => states[k.id]?.enabled,
                            ).length;
                          return (
                            <tr
                              key={c.id}
                              onClick={() =>
                                setEditingChannel(
                                  clone(
                                    draft.channels.find((x) => x.id === c.id) ||
                                      c,
                                  ),
                                )
                              }
                              className="clickable"
                            >
                              <td>
                                <div className="channel-cell">
                                  <ChannelMark channel={c} small />
                                  <span>
                                    {c.name}
                                    <small>{c.adapter}</small>
                                  </span>
                                </div>
                              </td>
                              <td>
                                <div className="key-meter">
                                  <strong>
                                    {enabled}
                                    <span> / {keys.length}</span>
                                  </strong>
                                  <div>
                                    <i
                                      style={{
                                        width: `${keys.length ? (enabled / keys.length) * 100 : 0}%`,
                                      }}
                                    />
                                  </div>
                                </div>
                              </td>
                              <td>
                                <span className="success-text">
                                  {i < 4
                                    ? `${["99.82", "99.54", "99.76", "99.91"][i]}%`
                                    : "—"}
                                </span>
                              </td>
                              <td className="mono">
                                {i < 4 ? `${[412, 628, 846, 264][i]} ms` : "—"}
                              </td>
                              <td>
                                <Badge tone={c.enabled ? "green" : "gray"} dot>
                                  {c.enabled ? "运行中" : "已关闭"}
                                </Badge>
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                </section>
                <section className="card events-card">
                  <SectionHead
                    title="最近动态"
                    actions={
                      <button
                        className="text-link"
                        onClick={() => navigate("runtime")}
                      >
                        全部
                        <ArrowRight size={14} />
                      </button>
                    }
                  />
                  <div className="event-list">
                    {audits.slice(0, 3).map((a, i) => (
                      <div className="event" key={`${a.title}-${i}`}>
                        <span className={`event-icon ${a.kind}`}>
                          {a.kind === "runtime" ? (
                            <KeyRound size={15} />
                          ) : a.kind === "release" ? (
                            <GitBranch size={15} />
                          ) : (
                            <Upload size={15} />
                          )}
                        </span>
                        <div>
                          <strong>{a.title}</strong>
                          <p>{a.detail}</p>
                          <small>今天 {a.time}</small>
                        </div>
                      </div>
                    ))}
                  </div>
                  <div className="events-footer">
                    <ShieldCheck size={14} />
                    所有管理操作均有审计记录
                  </div>
                </section>
              </div>
              <section className="card recent-requests">
                <SectionHead
                  title="最近请求"
                  actions={
                    <button
                      className="text-link"
                      onClick={() => navigate("logs")}
                    >
                      查看请求日志
                      <ArrowRight size={14} />
                    </button>
                  }
                />
                <RequestTable
                  logs={logs.slice(0, 4)}
                  channels={published.channels}
                  onDetail={setLogDetail}
                  compact
                />
              </section>
            </>
          )}
          {page === "channels" && (
            <>
              <PageHead
                title="渠道管理"
                description="连接不同下游，维护协议能力、Key 池与转发策略。"
                actions={
                  <Button
                    icon={Plus}
                    variant="primary"
                    onClick={() =>
                      setEditingChannel({
                        ...clone(baseConfig.channels[0]),
                        id: `ch-${uid()}`,
                        name: "",
                        baseUrl: "",
                        ips: [],
                        protocols: ["OpenAI"],
                        headers: [],
                        ipRewrite: false,
                      })
                    }
                  >
                    新增渠道
                  </Button>
                }
              />
              <DraftBanner
                changes={changes}
                onClick={() => navigate("releases")}
              />
              <div className="mini-stats">
                <MiniStat
                  label="渠道总数"
                  value={draft.channels.length}
                  icon={Network}
                />
                <MiniStat
                  label="已开启"
                  value={draft.channels.filter((c) => c.enabled).length}
                  icon={Radio}
                />
                <MiniStat
                  label="模型映射"
                  value={draft.models.length}
                  icon={Layers3}
                />
                <MiniStat label="下游适配器" value="2 种" icon={Box} />
              </div>
              <section className="card">
                <div className="table-toolbar">
                  <SearchInput
                    value={query}
                    onChange={setQuery}
                    placeholder="搜索渠道名称、地址…"
                  />
                  <select
                    aria-label="筛选渠道适配器"
                    value={channelFilter}
                    onChange={(e) => setChannelFilter(e.target.value)}
                  >
                    <option value="all">全部适配器</option>
                    <option>NewAPI</option>
                    <option>Sub2API</option>
                  </select>
                  <span className="toolbar-count">
                    共 {draft.channels.length} 个渠道
                  </span>
                </div>
                <div className="table-scroll">
                  <table>
                    <thead>
                      <tr>
                        <th>渠道名称 / 地址</th>
                        <th>适配器</th>
                        <th>支持协议</th>
                        <th>Key 池</th>
                        <th>配置状态</th>
                        <th>操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {draft.channels
                        .filter(
                          (c) =>
                            `${c.name}${c.baseUrl}`
                              .toLowerCase()
                              .includes(query.toLowerCase()) &&
                            (channelFilter === "all" ||
                              c.adapter === channelFilter),
                        )
                        .map((c) => {
                          const keys = draft.keys.filter(
                              (k) => k.channelId === c.id,
                            ),
                            enabled = keys.filter(
                              (k) => states[k.id]?.enabled,
                            ).length;
                          const live = published.channels.find(
                            (x) => x.id === c.id,
                          );
                          return (
                            <tr key={c.id}>
                              <td>
                                <div className="channel-cell">
                                  <ChannelMark channel={c} />
                                  <span>
                                    <strong>{c.name}</strong>
                                    <small>{c.baseUrl}</small>
                                  </span>
                                </div>
                              </td>
                              <td>
                                <Badge>{c.adapter}</Badge>
                              </td>
                              <td>
                                <ProtocolBadges protocols={c.protocols} />
                              </td>
                              <td>
                                <strong>{enabled}</strong>
                                <span className="muted">
                                  {" "}
                                  / {keys.length} 可用
                                </span>
                              </td>
                              <td>
                                <Badge
                                  tone={
                                    live &&
                                    JSON.stringify(live) === JSON.stringify(c)
                                      ? "green"
                                      : "amber"
                                  }
                                  dot
                                >
                                  {!live
                                    ? "未发布"
                                    : JSON.stringify(live) === JSON.stringify(c)
                                      ? "已发布"
                                      : "有草稿"}
                                </Badge>
                              </td>
                              <td>
                                <div className="row-actions">
                                  <button
                                    onClick={() => setEditingChannel(clone(c))}
                                  >
                                    配置
                                  </button>
                                  <button
                                    onClick={() => {
                                      setChannelFilter(c.id);
                                      setKeyFilter("all");
                                      navigate("keys");
                                    }}
                                  >
                                    Key 池
                                  </button>
                                  <IconButton
                                    icon={Ellipsis}
                                    label={`更多操作 ${c.name}`}
                                    onClick={() =>
                                      showConfirm(
                                        c.enabled ? "关闭渠道" : "开启渠道",
                                        "此项会保存为配置草稿，发布后影响后续请求。",
                                        () => {
                                          const next = clone(draft);
                                          next.channels.find(
                                            (x) => x.id === c.id,
                                          )!.enabled = !c.enabled;
                                          saveDraft(
                                            next,
                                            `${c.enabled ? "关闭" : "开启"}渠道：${c.name}`,
                                          );
                                        },
                                        "保存到草稿",
                                      )
                                    }
                                  />
                                </div>
                              </td>
                            </tr>
                          );
                        })}
                    </tbody>
                  </table>
                </div>
                <TableFooter count={draft.channels.length} />
              </section>
            </>
          )}
          {page === "keys" && (
            <KeyPoolPage
              config={draft}
              published={published}
              states={states}
              filter={keyFilter}
              setFilter={setKeyFilter}
              channelFilter={channelFilter}
              setChannelFilter={setChannelFilter}
              query={query}
              setQuery={setQuery}
              onImport={openImport}
              onState={setKeyEnabled}
              onDetail={openKey}
              onProbe={(k) =>
                notify(`模拟拨测：${k.name}，连接成功 · 286 ms；启停状态保持`)
              }
            />
          )}
          {page === "models" && (
            <ModelsWorkspace
              config={draft}
              published={published}
              changes={changes}
              onReview={() => navigate("releases")}
              onNew={() => openModel()}
              onEdit={openModel}
              onSave={(models) =>
                saveDraft(
                  { ...clone(draft), models },
                  "保存表格中的模型计价方式与对外报价",
                )
              }
              onBatch={openBatchPrice}
              onEndpoints={() =>
                setModal(
                  <EndpointModal
                    config={published}
                    version={activeVersion}
                    onClose={() => setModal(null)}
                  />,
                )
              }
              onRoutePreview={(model) =>
                setModal(
                  <Modal
                    title={`${model.name} · 路由预览`}
                    subtitle="预览当前草稿：一个渠道，多个目标模型。"
                    onClose={() => setModal(null)}
                    wide
                  >
                    <div className="modal-body">
                      <RoutePreview
                        model={model}
                        channels={draft.channels}
                        keys={draft.keys}
                        states={states}
                      />
                    </div>
                    <div className="modal-footer">
                      <Button onClick={() => setModal(null)}>完成</Button>
                    </div>
                  </Modal>,
                )
              }
            />
          )}
          {page === "logs" && (
            <LogsPage
              logs={logs}
              channels={published.channels}
              query={query}
              setQuery={setQuery}
              onDetail={setLogDetail}
            />
          )}
          {page === "releases" && (
            <>
              <PageHead
                title="草稿与发布"
                description="审阅配置变更，统一发布。Key 的实时启停不受版本回滚影响。"
                actions={
                  <Button
                    icon={Rocket}
                    variant="primary"
                    disabled={!changes.length}
                    onClick={openPublish}
                  >
                    发布新版本
                    {changes.length > 0 && (
                      <span className="button-count">{changes.length}</span>
                    )}
                  </Button>
                }
              />
              <div className="release-summary">
                <div className="active-version">
                  <span className="release-icon">
                    <GitBranch size={23} />
                  </span>
                  <div>
                    <span>当前发布版本</span>
                    <h2>
                      v{activeVersion}
                      <Badge tone="green" dot>
                        当前生效
                      </Badge>
                    </h2>
                    <p>
                      {versions[0].note} · {versions[0].time}
                    </p>
                  </div>
                </div>
                <div className="release-summary-stat">
                  <span>待发布更改</span>
                  <strong>
                    {changes.length}
                    <small>项</small>
                  </strong>
                </div>
                <div className="release-summary-stat">
                  <span>版本记录</span>
                  <strong>
                    {versions.length}
                    <small>个</small>
                  </strong>
                </div>
              </div>
              <section className="card draft-review">
                <SectionHead
                  title="待发布的更改"
                  description="这些配置只存在于草稿中，发布前不会影响线上流量。"
                  actions={
                    changes.length > 0 ? (
                      <button
                        className="text-link muted"
                        onClick={() =>
                          showConfirm(
                            "放弃所有草稿更改",
                            "将恢复为当前已发布配置，Key 的实时状态不会回退。",
                            () => {
                              setDraft(clone(published));
                              setChanges([]);
                              notify("草稿已恢复为当前发布版本");
                            },
                            "放弃更改",
                            true,
                          )
                        }
                      >
                        放弃更改
                      </button>
                    ) : undefined
                  }
                />
                {changes.length ? (
                  <div className="change-list">
                    {changes.map((c, i) => (
                      <div key={`${c}-${i}`}>
                        <span className="change-icon">
                          <Pencil size={14} />
                        </span>
                        <span>{c}</span>
                        <Badge tone="amber">待发布</Badge>
                      </div>
                    ))}
                  </div>
                ) : (
                  <Empty
                    text="所有配置已同步"
                    detail="在渠道、模型或系统设置中保存的配置会显示在这里。"
                  />
                )}
              </section>
              <section className="card">
                <SectionHead title="版本历史" />
                <div className="table-scroll">
                  <table>
                    <thead>
                      <tr>
                        <th>版本</th>
                        <th>发布说明</th>
                        <th>发布时间</th>
                        <th>状态</th>
                        <th>操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {versions.map((v, i) => (
                        <tr key={v.id}>
                          <td>
                            <span className="version-name">
                              <GitBranch size={15} />v{v.id}
                            </span>
                          </td>
                          <td>{v.note}</td>
                          <td className="muted">{v.time}</td>
                          <td>
                            <Badge tone={i === 0 ? "green" : "gray"}>
                              {i === 0 ? "当前生效" : "历史版本"}
                            </Badge>
                          </td>
                          <td>
                            {i === 0 ? (
                              <span className="muted">—</span>
                            ) : (
                              <button
                                className="text-link"
                                onClick={() =>
                                  showConfirm(
                                    `回滚到 v${v.id} 的配置`,
                                    `将把该历史配置发布为 v${activeVersion + 1}。当前 Key 的欠费停用、手动启停状态会保留。演示不连接数据库。`,
                                    () => {
                                      const id = activeVersion + 1;
                                      setPublished(clone(v.snapshot));
                                      setDraft(clone(v.snapshot));
                                      setChanges([]);
                                      setVersions((vs) => [
                                        {
                                          id,
                                          time: `今天 ${timeNow()}`,
                                          note: `回滚自 v${v.id}`,
                                          snapshot: clone(v.snapshot),
                                        },
                                        ...vs,
                                      ]);
                                      audit(
                                        `发布回滚版本 v${id}`,
                                        `来源 v${v.id} · Key 实时状态保持`,
                                        "release",
                                      );
                                      notify(`已发布 v${id}，Key 状态未回退`);
                                    },
                                    "回滚并发布",
                                  )
                                }
                              >
                                回滚
                                <History size={13} />
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
              <Notice>
                配置发布包含渠道、模型、报价、请求头和 IP
                绑定；欠费停用与管理员启用为即时运行状态，发布和回滚均不会覆盖。
              </Notice>
            </>
          )}
          {page === "settings" && (
            <SettingsPage
              initial={draft.settings}
              channels={draft.channels}
              ruleTestSeed={ruleTestSeed}
              onSave={(settings) =>
                saveDraft(
                  { ...clone(draft), settings },
                  "更新全局调度、超时及错误响应规则",
                )
              }
            />
          )}
          {page === "runtime" && (
            <>
              <PageHead
                title="系统状态"
                description="查看实例资源、连接方式与操作审计。"
                actions={
                  <>
                    <select
                      aria-label="部署形态演示"
                      value={deployment}
                      onChange={(e) => setDeployment(e.target.value)}
                    >
                      <option value="single">演示：单实例</option>
                      <option value="cluster">演示：多实例</option>
                    </select>
                    <Button
                      icon={RefreshCw}
                      onClick={() => notify("实例状态已刷新（演示数据）")}
                    >
                      刷新状态
                    </Button>
                  </>
                }
              />
              <Notice>
                默认手动刷新，无自动轮询。正式版展示低频采样结果；当前资源与节点信息均为模拟数据。
              </Notice>
              <div className="runtime-status">
                <span className="runtime-icon">
                  <CheckCheck size={25} />
                </span>
                <div>
                  <h2>服务运行正常</h2>
                  <p>
                    {deployment === "single"
                      ? "node-a · 单实例 · 已运行 3 天 6 小时"
                      : "node-a / node-b · 同机或跨 VPS · 共享 PostgreSQL"}
                  </p>
                </div>
                <Badge tone="green" dot>
                  READY
                </Badge>
              </div>
              {deployment === "cluster" && (
                <section className="card cluster-card">
                  <SectionHead
                    title="集群实例"
                    description="相同配置连接同一个 PostgreSQL；Nginx 仅分配新请求，关闭自动重放。"
                  />
                  <div className="table-scroll">
                    <table>
                      <thead>
                        <tr>
                          <th>节点</th>
                          <th>配置版本</th>
                          <th>共享 Key 状态</th>
                          <th>Responses 关联</th>
                          <th>状态</th>
                        </tr>
                      </thead>
                      <tbody>
                        {["node-a", "node-b"].map((node) => (
                          <tr key={node}>
                            <td className="mono">{node}</td>
                            <td>v{activeVersion}</td>
                            <td>
                              {enabledKeys} 启用 / {disabledKeys} 停用
                            </td>
                            <td>同一数据库 · 原 Key 固定</td>
                            <td>
                              <Badge tone="green" dot>
                                就绪
                              </Badge>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <Notice>
                    这里用于预览多实例状态的展示方式，不会启动额外实例或连接数据库。配置发布、Key
                    即时启停和会话关联使用同一共享数据源。
                  </Notice>
                </section>
              )}
              <div className="runtime-grid">
                <section className="card">
                  <SectionHead title="资源与容量" />
                  <ResourceBar
                    label="内存占用"
                    value="62.4 / 160 MiB"
                    percent={39}
                  />
                  <ResourceBar
                    label="CPU 使用率"
                    value="8.2% / 0.75 核"
                    percent={11}
                  />
                  <ResourceBar label="推理并发" value="8 / 16" percent={50} />
                  <ResourceBar
                    label="日志磁盘"
                    value="128 / 512 MiB"
                    percent={25}
                  />
                  <div className="resource-footer">
                    <span>日志队列 0 / 256</span>
                    <span>采集缺口 0</span>
                  </div>
                </section>
                <section className="card">
                  <SectionHead title="连接与部署" />
                  <dl className="detail-list">
                    <div>
                      <dt>网关入口</dt>
                      <dd>
                        <code>http://127.0.0.1:8080</code>
                        <Badge>HTTP</Badge>
                      </dd>
                    </div>
                    <div>
                      <dt>当前数据库</dt>
                      <dd>
                        <Database size={14} />
                        {deployment === "single"
                          ? "SQLite · 本地文件"
                          : "PostgreSQL · 共享主库"}
                      </dd>
                    </div>
                    <div>
                      <dt>多实例数据库</dt>
                      <dd>PostgreSQL · TCP 连接池</dd>
                    </div>
                    <div>
                      <dt>数据库 TLS</dt>
                      <dd>
                        <Badge>默认关闭</Badge>
                        <code>sslmode=disable</code>
                      </dd>
                    </div>
                    <div>
                      <dt>下游连接</dt>
                      <dd>跟随渠道 Base URL · 通常为 HTTPS</dd>
                    </div>
                    <div>
                      <dt>当前配置</dt>
                      <dd>
                        v{activeVersion}
                        <Badge tone="green">已加载</Badge>
                      </dd>
                    </div>
                  </dl>
                </section>
              </div>
              <section className="card">
                <SectionHead
                  title="操作审计"
                  description="记录配置、Key 状态和版本发布操作。"
                />
                <div className="table-scroll">
                  <table>
                    <thead>
                      <tr>
                        <th>时间</th>
                        <th>操作</th>
                        <th>详情</th>
                        <th>类型</th>
                      </tr>
                    </thead>
                    <tbody>
                      {audits.map((a, i) => (
                        <tr key={`${a.title}-${i}`}>
                          <td className="mono muted">{a.time}</td>
                          <td>{a.title}</td>
                          <td className="muted">{a.detail}</td>
                          <td>
                            <Badge
                              tone={
                                a.kind === "runtime"
                                  ? "amber"
                                  : a.kind === "release"
                                    ? "green"
                                    : "gray"
                              }
                            >
                              {a.kind === "runtime"
                                ? "即时操作"
                                : a.kind === "release"
                                  ? "版本发布"
                                  : "配置草稿"}
                            </Badge>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
              <div className="demo-reset">
                <span>当前为静态演示，所有数据只保存在本次页面会话中。</span>
                <button onClick={resetDemo}>重置演示数据</button>
              </div>
            </>
          )}
          <footer className="page-footer">
            <span>
              <span className="footer-prism">◇</span>PrismGate ·
              让每一次连接，都有序抵达。
            </span>
            <span>静态交互原型 · 模拟数据</span>
          </footer>
        </main>
      </div>
      {editingChannel && (
        <ChannelDrawer
          channel={editingChannel}
          channelKeys={draft.keys.filter(
            (k) => k.channelId === editingChannel.id,
          )}
          reservedIps={published.keys
            .filter((k) => k.channelId === editingChannel.id)
            .map((k) => k.ip)
            .filter(Boolean)}
          isNew={!draft.channels.some((c) => c.id === editingChannel.id)}
          globalSettings={draft.settings}
          onClose={() => setEditingChannel(null)}
          onSave={(channel, bindings) => {
            const next = clone(draft);
            next.keys.forEach((k) => {
              if (k.channelId === channel.id && bindings[k.id] !== undefined)
                k.ip = bindings[k.id];
            });
            const index = next.channels.findIndex((c) => c.id === channel.id);
            if (index < 0) next.channels.push(channel);
            else next.channels[index] = channel;
            if (channel.ipRewrite) {
              const used = new Set(
                [...published.keys, ...next.keys]
                  .filter((k) => k.channelId === channel.id)
                  .map((k) => k.ip)
                  .filter(Boolean),
              );
              next.keys
                .filter((k) => k.channelId === channel.id && !k.ip)
                .forEach((k) => {
                  const ip = channel.ips.find((x) => !used.has(x));
                  if (ip) {
                    k.ip = ip;
                    used.add(ip);
                  }
                });
            }
            saveDraft(
              next,
              `${index < 0 ? "新增" : "更新"}渠道：${channel.name}`,
            );
            setEditingChannel(null);
          }}
        />
      )}
      {logDetail && (
        <LogDrawer
          log={logDetail}
          config={published}
          onClose={() => setLogDetail(null)}
          onCopy={notify}
          onTestRule={(seed) => {
            setRuleTestSeed(seed);
            setLogDetail(null);
            navigate("settings");
          }}
        />
      )}
      {keyDetail && (
        <KeyDrawer
          keyData={keyDetail}
          state={states[keyDetail.id]}
          channel={channelById(keyDetail.channelId, draft)}
          live={published.keys.some((k) => k.id === keyDetail.id)}
          onClose={() => setKeyDetail(null)}
          onEnable={() => setKeyEnabled([keyDetail.id], true)}
          onSimulate={() => simulateQuota(keyDetail)}
          onRebind={() => {
            const c = channelById(keyDetail.channelId, draft);
            const occupied = new Set(
              [...draft.keys, ...published.keys]
                .filter((k) => k.channelId === c.id)
                .map((k) => k.ip),
            );
            const nextIp = c.ips.find((ip) => !occupied.has(ip));
            if (!nextIp) {
              notify(
                "没有可分配 IP，请在“渠道管理 → 配置 → 请求头与 IP”中导入",
              );
              return;
            }
            const next = clone(draft);
            next.keys.find((k) => k.id === keyDetail.id)!.ip = nextIp;
            saveDraft(next, `${keyDetail.name}：手动更换固定 IP 至 ${nextIp}`);
            setKeyDetail({ ...keyDetail, ip: nextIp });
          }}
        />
      )}
      {modal}
      {toast && (
        <div role="status" className="toast" key={toast.id}>
          <CircleCheck size={18} />
          <span>{toast.text}</span>
          <button aria-label="关闭提示" onClick={() => setToast(null)}>
            <X size={14} />
          </button>
        </div>
      )}
    </div>
  );
}

function StatCard({
  label,
  value,
  unit,
  icon: Icon,
  trend,
  note,
  down,
  spark,
  action,
}: {
  label: string;
  value: string;
  unit: string;
  icon: LucideIcon;
  trend?: string;
  note: string;
  down?: boolean;
  spark: string;
  action?: () => void;
}) {
  const paths: Record<string, string> = {
    requests: "M0 31 9 28 18 30 27 17 36 22 45 13 54 18 63 10 72 13 81 4 90 7",
    success: "M0 25 9 21 18 24 27 19 36 20 45 12 54 15 63 9 72 13 81 6 90 7",
    latency: "M0 6 9 12 18 9 27 19 36 15 45 25 54 20 63 29 72 25 81 31 90 27",
    keys: "M0 22 15 22 15 15 30 15 30 18 45 18 45 9 60 9 60 14 75 14 75 8 90 8",
  };
  return (
    <section className="stat-card">
      <div className="stat-label">
        {label}
        <span className="stat-icon">
          <Icon size={17} strokeWidth={1.7} />
        </span>
      </div>
      <div className="stat-value">
        {value}
        <span>{unit}</span>
      </div>
      <div className="stat-foot">
        {trend ? (
          <span className="trend">
            {down ? <ArrowDown size={12} /> : <ArrowUpRight size={12} />}
            {trend}
          </span>
        ) : null}
        <span>{note}</span>
        {action && (
          <button aria-label="查看停用 Key" onClick={action}>
            <ArrowRight size={13} />
          </button>
        )}
      </div>
      <svg
        className={`sparkline ${spark}`}
        viewBox="0 0 92 38"
        aria-hidden="true"
      >
        <path
          d={paths[spark]}
          fill="none"
          stroke="currentColor"
          strokeWidth="1.7"
          strokeLinejoin="round"
          strokeLinecap="round"
        />
      </svg>
    </section>
  );
}
function TrafficChart({ period }: { period: string }) {
  const [hover, setHover] = useState<number | null>(null);
  const values =
    period === "24h"
      ? [
          18, 22, 19, 25, 24, 29, 23, 27, 34, 30, 44, 35, 51, 63, 46, 53, 70,
          64, 74, 68, 83, 75, 79, 69, 77, 88, 76, 87, 72, 82, 74, 86, 68, 76,
          69, 81, 73, 88, 78, 84, 77, 91, 80, 87, 75, 82, 73, 85,
        ]
      : [
          20, 27, 31, 24, 35, 38, 28, 41, 35, 48, 37, 52, 60, 48, 62, 56, 68,
          59, 73, 63, 78, 70, 82, 77, 90, 78, 86, 73, 88, 80, 94, 87, 91, 79,
          86, 93, 84, 96, 88, 94, 83, 91, 86, 97, 89, 95, 82, 91,
        ];
  const pts = values.map((v, i) => `${48 + i * 12.8},${190 - v * 1.5}`);
  const path = `M${pts.join(" L")}`;
  const old = values.map(
    (v, i) =>
      `${48 + i * 12.8},${203 - (v * 0.65 + Math.sin(i * 0.7) * 10) * 1.3}`,
  );
  return (
    <div className="traffic-chart" onMouseLeave={() => setHover(null)}>
      <svg
        viewBox="0 0 700 238"
        preserveAspectRatio="none"
        role="img"
        aria-label="近24小时请求趋势折线图"
      >
        <defs>
          <linearGradient id="chartFill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="#2e9a77" stopOpacity=".15" />
            <stop offset="100%" stopColor="#2e9a77" stopOpacity=".005" />
          </linearGradient>
        </defs>
        {[40, 80, 120, 160, 200].map((y, i) => (
          <g key={y}>
            <line
              x1="46"
              y1={y}
              x2="674"
              y2={y}
              stroke="#edf0ee"
              strokeDasharray="3 4"
            />
            <text x="30" y={y + 4} textAnchor="end">
              {[8, 6, 4, 2, 0][i]}k
            </text>
          </g>
        ))}
        <path d={`${path} L649.6,200 L48,200 Z`} fill="url(#chartFill)" />
        <path
          d={`M${old.join(" L")}`}
          fill="none"
          stroke="#cbd5cf"
          strokeWidth="1.5"
          strokeDasharray="4 5"
        />
        <path
          d={path}
          fill="none"
          stroke="#238865"
          strokeWidth="2.3"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
        {(period === "24h"
          ? ["00:00", "04:00", "08:00", "12:00", "16:00", "20:00", "24:00"]
          : ["11/20", "11/21", "11/22", "11/23", "11/24", "11/25", "11/26"]
        ).map((s, i) => (
          <text key={s} x={48 + i * 100} y="227" textAnchor="middle">
            {s}
          </text>
        ))}
        {values.map((v, i) => (
          <rect
            key={i}
            x={43 + i * 12.8}
            y="20"
            width="13"
            height="182"
            fill="transparent"
            onMouseEnter={() => setHover(i)}
          />
        ))}
        {hover !== null && (
          <>
            <line
              x1={48 + hover * 12.8}
              x2={48 + hover * 12.8}
              y1="20"
              y2="200"
              stroke="#a4beb0"
              strokeDasharray="3 3"
            />
            <circle
              cx={48 + hover * 12.8}
              cy={190 - values[hover] * 1.5}
              r="4"
              fill="#218465"
              stroke="white"
              strokeWidth="2"
            />
          </>
        )}
      </svg>
      {hover !== null && (
        <div
          className="chart-tooltip"
          style={{ left: `${Math.min(78, 10 + hover * 1.7)}%` }}
        >
          <span>
            {String(Math.floor(hover / 2)).padStart(2, "0")}:00 请求量
          </span>
          <strong>{(values[hover] * 84).toLocaleString()} 次</strong>
        </div>
      )}
    </div>
  );
}
function MiniStat({
  label,
  value,
  icon: Icon,
}: {
  label: string;
  value: ReactNode;
  icon: LucideIcon;
}) {
  return (
    <div className="mini-stat">
      <span className="mini-icon">
        <Icon size={18} />
      </span>
      <span>
        {label}
        <strong>{value}</strong>
      </span>
    </div>
  );
}
function SearchInput({
  value,
  onChange,
  placeholder,
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder: string;
}) {
  return (
    <div className="search-input">
      <Search size={16} />
      <input
        aria-label={placeholder}
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
      {value && (
        <button aria-label="清除搜索" onClick={() => onChange("")}>
          <X size={13} />
        </button>
      )}
    </div>
  );
}
function TableFooter({ count }: { count: number }) {
  return (
    <div className="table-footer">
      <span>共 {count} 条记录</span>
      <div>
        <span>每页 50 条</span>
        <button aria-label="上一页" disabled>
          <ChevronLeft size={14} />
        </button>
        <button className="current" aria-label="第1页">
          1
        </button>
        <button aria-label="下一页" disabled>
          <ChevronRight size={14} />
        </button>
      </div>
    </div>
  );
}
function DraftBanner({
  changes,
  onClick,
}: {
  changes: string[];
  onClick: () => void;
}) {
  if (!changes.length) return null;
  return (
    <div className="draft-banner">
      <GitBranch size={16} />
      <span>
        有 <strong>{changes.length} 项配置更改</strong>{" "}
        等待发布，当前流量继续使用已发布版本。
      </span>
      <button onClick={onClick}>
        审阅并发布
        <ArrowRight size={14} />
      </button>
    </div>
  );
}
function RequestTable({
  logs,
  channels,
  onDetail,
  compact = false,
}: {
  logs: RequestLog[];
  channels: Channel[];
  onDetail: (l: RequestLog) => void;
  compact?: boolean;
}) {
  return (
    <div className="table-scroll">
      <table>
        <thead>
          <tr>
            <th>时间 / 请求 ID</th>
            <th>模型</th>
            <th>协议</th>
            {!compact && <th>渠道</th>}
            <th>结果</th>
            <th>尝试</th>
            <th>总耗时</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          {logs.map((l) => (
            <tr key={l.id}>
              <td>
                <div className="request-id">
                  <span>{l.time}</span>
                  <small>{l.id}</small>
                </div>
              </td>
              <td>
                <strong className="medium">{l.model}</strong>
              </td>
              <td>
                <ProtocolBadges protocols={[l.protocol]} />
              </td>
              {!compact && (
                <td className="muted">
                  {
                    channels
                      .find((c) => c.id === l.channelId)
                      ?.name.split(" · ")[0]
                  }
                </td>
              )}
              <td>
                <Badge tone={l.result === "success" ? "green" : "red"} dot>
                  {l.result === "success" ? "成功" : "失败"}
                </Badge>
                {l.switched && (
                  <span className="switch-label">换 Key 成功</span>
                )}
              </td>
              <td className="mono">
                {l.attempts}
                <span className="muted"> 次</span>
              </td>
              <td className="mono">{l.duration}</td>
              <td>
                <button className="text-link" onClick={() => onDetail(l)}>
                  详情
                  <ChevronRight size={12} />
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {!logs.length && <Empty />}
    </div>
  );
}
function KeyPoolPage({
  config,
  published,
  states,
  filter,
  setFilter,
  channelFilter,
  setChannelFilter,
  query,
  setQuery,
  onImport,
  onState,
  onDetail,
  onProbe,
}: {
  config: Config;
  published: Config;
  states: Record<string, KeyState>;
  filter: string;
  setFilter: (v: string) => void;
  channelFilter: string;
  setChannelFilter: (v: string) => void;
  query: string;
  setQuery: (v: string) => void;
  onImport: () => void;
  onState: (ids: string[], enabled: boolean) => void;
  onDetail: (k: PoolKey) => void;
  onProbe: (k: PoolKey) => void;
}) {
  const [selected, setSelected] = useState<string[]>([]);
  const liveIds = new Set(published.keys.map((k) => k.id));
  const validChannelFilter = config.channels.some((c) => c.id === channelFilter)
    ? channelFilter
    : "all";
  const shown = config.keys.filter(
    (k) =>
      (validChannelFilter === "all" || k.channelId === validChannelFilter) &&
      `${k.name}${k.ip}`.includes(query) &&
      (filter === "all" ||
        (filter === "enabled" && states[k.id]?.enabled) ||
        (filter === "disabled" && !states[k.id]?.enabled) ||
        (filter === "unbound" &&
          !k.ip &&
          config.channels.find((c) => c.id === k.channelId)?.ipRewrite)),
  );
  const enabled = config.keys.filter((k) => states[k.id]?.enabled).length;
  const batch = (enable: boolean) => {
    onState(selected, enable);
    setSelected([]);
  };
  return (
    <>
      <PageHead
        title="Key 池"
        description="欠费自动停用，充值后手动恢复。启停操作立即生效。"
        actions={
          <Button icon={Upload} variant="primary" onClick={onImport}>
            导入 Key
          </Button>
        }
      />
      <div className="mini-stats">
        <MiniStat label="Key 总数" value={config.keys.length} icon={KeyRound} />
        <MiniStat label="当前启用" value={enabled} icon={CircleCheck} />
        <MiniStat
          label="已停用"
          value={config.keys.length - enabled}
          icon={Clock3}
        />
        <MiniStat
          label="已绑定 IP"
          value={config.keys.filter((k) => k.ip).length}
          icon={Fingerprint}
        />
      </div>
      <section className="card">
        <Tabs
          value={filter}
          onChange={(v) => {
            setFilter(v);
            setSelected([]);
          }}
          items={[
            { id: "all", label: "全部 Key", count: config.keys.length },
            { id: "enabled", label: "已启用", count: enabled },
            {
              id: "disabled",
              label: "已停用",
              count: config.keys.length - enabled,
            },
            {
              id: "unbound",
              label: "未绑定 IP",
              count: config.keys.filter(
                (k) =>
                  !k.ip &&
                  config.channels.find((c) => c.id === k.channelId)?.ipRewrite,
              ).length,
            },
          ]}
        />
        <div className="table-toolbar">
          <SearchInput
            value={query}
            onChange={setQuery}
            placeholder="搜索 Key 名称、固定 IP…"
          />
          <select
            aria-label="Key 所属渠道"
            value={validChannelFilter}
            onChange={(e) => {
              setChannelFilter(e.target.value);
              setSelected([]);
            }}
          >
            <option value="all">全部渠道</option>
            {config.channels.map((c) => (
              <option value={c.id} key={c.id}>
                {c.name}
              </option>
            ))}
          </select>
          {selected.length > 0 && (
            <div className="batch-actions">
              <span>已选 {selected.length} 项</span>
              <button onClick={() => batch(true)}>批量启用</button>
              <button onClick={() => batch(false)}>批量停用</button>
            </div>
          )}
        </div>
        <div className="table-scroll">
          <table className="key-table">
            <thead>
              <tr>
                <th className="check-cell">
                  <input
                    type="checkbox"
                    aria-label="选择当前所有 Key"
                    checked={
                      shown.length > 0 &&
                      shown.every((k) => selected.includes(k.id))
                    }
                    onChange={(e) =>
                      setSelected(
                        e.target.checked ? shown.map((k) => k.id) : [],
                      )
                    }
                  />
                </th>
                <th>Key 名称 / 标识</th>
                <th>所属渠道</th>
                <th>固定 IP</th>
                <th>运行状态</th>
                <th>停用原因</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {shown.map((k) => {
                const state = states[k.id];
                const channel = config.channels.find(
                  (c) => c.id === k.channelId,
                )!;
                return (
                  <tr key={k.id}>
                    <td className="check-cell">
                      <input
                        type="checkbox"
                        aria-label={`选择 ${k.name}`}
                        checked={selected.includes(k.id)}
                        onChange={(e) =>
                          setSelected((prev) =>
                            e.target.checked
                              ? [...prev, k.id]
                              : prev.filter((id) => id !== k.id),
                          )
                        }
                      />
                    </td>
                    <td>
                      <div className="key-name">
                        <span
                          className={`key-mini ${state?.enabled ? "" : "disabled"}`}
                        >
                          <KeyRound size={15} />
                        </span>
                        <span>
                          <strong>{k.name}</strong>
                          <small>{k.id}</small>
                        </span>
                      </div>
                    </td>
                    <td className="muted">
                      {channel.name.split(" · ")[0]}
                      <small className="cell-small">{channel.adapter}</small>
                    </td>
                    <td>
                      {k.ip ? (
                        <code className="plain-code">{k.ip}</code>
                      ) : channel.ipRewrite ? (
                        <Badge tone="amber">未绑定</Badge>
                      ) : (
                        <span className="muted">未开启替换</span>
                      )}
                    </td>
                    <td>
                      <Badge tone={state?.enabled ? "green" : "amber"} dot>
                        {state?.enabled ? "已启用" : "已停用"}
                      </Badge>
                      {!liveIds.has(k.id) && (
                        <small className="cell-small amber-text">
                          草稿 · 尚未参与转发
                        </small>
                      )}
                    </td>
                    <td>
                      <span className="reason-cell">
                        {state?.enabled ? "—" : state.reason}
                      </span>
                    </td>
                    <td>
                      <div className="row-actions">
                        <button
                          className={!state?.enabled ? "green-text" : ""}
                          onClick={() => onState([k.id], !state?.enabled)}
                        >
                          {state?.enabled ? "停用" : "启用"}
                        </button>
                        <button onClick={() => onDetail(k)}>详情</button>
                        <IconButton
                          icon={Play}
                          label={`拨测 ${k.name}`}
                          onClick={() => onProbe(k)}
                        />
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {!shown.length && <Empty />}
        </div>
        <TableFooter count={shown.length} />
      </section>
      <div className="inline-tip">
        <Info size={14} />
        仅明确余额不足或预扣不足会自动停用；普通鉴权失败、限流和超时均不自动停用
        Key。
      </div>
    </>
  );
}
function ChannelDrawer({
  channel,
  channelKeys,
  reservedIps,
  isNew,
  globalSettings,
  onClose,
  onSave,
}: {
  channel: Channel;
  channelKeys: PoolKey[];
  reservedIps: string[];
  isNew: boolean;
  globalSettings: Settings;
  onClose: () => void;
  onSave: (v: Channel, bindings: Record<string, string>) => void;
}) {
  const [value, setValue] = useState(clone(channel));
  const [tab, setTab] = useState("basic");
  const [error, setError] = useState("");
  const [importOpen, setImportOpen] = useState(false);
  const [rulesEditing, setRulesEditing] = useState(false);
  const [bindings, setBindings] = useState<Record<string, string>>(() =>
    Object.fromEntries(channelKeys.map((k) => [k.id, k.ip])),
  );
  const allocate = (ips: string[]) => {
    setBindings((current) => {
      const next = { ...current };
      const used = new Set(
        [...reservedIps, ...Object.values(current)].filter(Boolean),
      );
      channelKeys.forEach((k) => {
        if (next[k.id]) return;
        const ip = ips.find((candidate) => !used.has(candidate));
        if (ip) {
          next[k.id] = ip;
          used.add(ip);
        }
      });
      return next;
    });
  };
  const rebind = (keyId: string) => {
    const used = new Set(
      [...reservedIps, ...Object.values(bindings)].filter(Boolean),
    );
    const ip = value.ips.find((candidate) => !used.has(candidate));
    if (!ip) {
      setError("没有可分配的空闲 IP，请先导入新地址。已发布绑定保留占用。");
      return;
    }
    setBindings((current) => ({ ...current, [keyId]: ip }));
    setError("");
  };
  const [headers, setHeaders] = useState(
    channel.headers.map((h) => `${h.name}: ${h.value}`).join("\n"),
  );
  const [removeHeaders, setRemoveHeaders] = useState(
    (channel.removeHeaders || []).join("\n"),
  );
  const change = <K extends keyof Channel>(key: K, v: Channel[K]) =>
    setValue((prev) => ({ ...prev, [key]: v }));
  const submit = () => {
    if (rulesEditing) {
      setError("请先暂存或取消正在编辑的错误规则。");
      setTab("error");
      return;
    }
    const rulesError = validateRules(value.errorRules || []);
    if (rulesError) {
      setError(rulesError);
      setTab("error");
      return;
    }
    try {
      const url = new URL(value.baseUrl);
      if (
        !["https:", "http:"].includes(url.protocol) ||
        url.username ||
        url.password ||
        url.search
      )
        throw new Error();
    } catch {
      setError("请输入有效的 HTTP / HTTPS 下游地址，不包含认证查询参数。");
      setTab("basic");
      return;
    }
    if (!value.name.trim() || !value.protocols.length) {
      setError("请填写渠道名称，并至少选择一种协议。");
      setTab("basic");
      return;
    }
    if (
      value.errorMode === "custom" &&
      (!value.errorMessage.trim() ||
        new TextEncoder().encode(value.errorMessage).length > 1024)
    ) {
      setError("自定义错误消息必填，最多 1024 UTF-8 字节。");
      setTab("error");
      return;
    }
    if (
      value.totalTimeout < 1 ||
      value.totalTimeout > 3600 ||
      value.maxAttempts < 1
    ) {
      setError("总超时应为 1–3600 秒，尝试数量至少为 1。");
      setTab("routing");
      return;
    }
    const parsed = headers
      .split("\n")
      .filter((x) => x.trim())
      .map((line) => {
        const i = line.indexOf(":");
        return {
          name: i > 0 ? line.slice(0, i).trim() : "",
          value: line.slice(i + 1).trim(),
        };
      });
    if (
      parsed.some(
        (h) =>
          !h.name ||
          !/^[A-Za-z0-9-]+$/.test(h.name) ||
          /^(authorization|x-api-key|x-goog-api-key|host|content-length|x-real-ip|x-forwarded-for)$/i.test(
            h.name,
          ),
      )
    ) {
      setError("请求头格式为“名称: 值”，认证、传输及 IP 字段由专用规则管理。");
      setTab("headers");
      return;
    }
    const removed = removeHeaders.split(/[\s,，]+/).filter(Boolean);
    if (
      removed.some(
        (h) =>
          !/^[A-Za-z0-9-]+$/.test(h) ||
          /^(authorization|x-api-key|x-goog-api-key|host|content-length)$/i.test(
            h,
          ),
      )
    ) {
      setError("删除规则仅支持普通请求头名；认证及传输字段由适配器管理。");
      setTab("headers");
      return;
    }
    onSave(
      { ...value, headers: parsed, removeHeaders: [...new Set(removed)] },
      bindings,
    );
  };
  return (
    <>
      <Drawer
        title={isNew ? "新增下游渠道" : value.name}
        subtitle="配置保存为草稿，统一发布后生效。"
        onClose={onClose}
      >
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { id: "basic", label: "基本配置" },
            { id: "routing", label: "调度策略" },
            { id: "headers", label: "请求头与 IP" },
            { id: "error", label: "错误响应" },
          ]}
        />
        <div className="drawer-body">
          {error && <Notice tone="error">{error}</Notice>}
          {tab === "basic" && (
            <>
              <div className="form-section">
                <h3>下游连接</h3>
                <Field label="渠道名称">
                  <input
                    value={value.name}
                    placeholder="例如：北辰 · OpenAI 主通道"
                    onChange={(e) => change("name", e.target.value)}
                  />
                </Field>
                <Field label="下游适配器">
                  <select
                    value={value.adapter}
                    onChange={(e) => change("adapter", e.target.value)}
                  >
                    <option>NewAPI</option>
                    <option>Sub2API</option>
                  </select>
                </Field>
                <Field
                  label="Base URL"
                  hint="按下游提供的地址连接。HTTPS 由程序自动处理，无需上传证书。"
                >
                  <input
                    value={value.baseUrl}
                    placeholder="https://api.example.com"
                    onChange={(e) => change("baseUrl", e.target.value)}
                  />
                </Field>
                {!isNew && value.baseUrl !== channel.baseUrl && (
                  <Notice>
                    更换下游地址后，原 Responses 连续会话需要重新创建。
                  </Notice>
                )}
              </div>
              <div className="form-section">
                <h3>支持的协议</h3>
                <div className="protocol-checks">
                  {protocolNames.map((p) => (
                    <label key={p}>
                      <input
                        type="checkbox"
                        checked={value.protocols.includes(p)}
                        onChange={(e) =>
                          change(
                            "protocols",
                            e.target.checked
                              ? [...value.protocols, p]
                              : value.protocols.filter((x) => x !== p),
                          )
                        }
                      />
                      <span>{p}</span>
                    </label>
                  ))}
                </div>
                <p className="field-hint">
                  仅选择该下游实际支持的协议，PrismGate 保持原协议转发。
                </p>
              </div>
              <div className="switch-row">
                <div>
                  <strong>开启此渠道</strong>
                  <p>关闭后，该渠道在发布后停止承接新请求。</p>
                </div>
                <Toggle
                  checked={value.enabled}
                  onChange={(v) => change("enabled", v)}
                  label="开启渠道"
                />
              </div>
            </>
          )}
          {tab === "routing" && (
            <>
              <div className="form-section">
                <h3>欠费换 Key</h3>
                <Field label="尝试策略">
                  <select
                    value={value.attemptMode}
                    onChange={(e) =>
                      change(
                        "attemptMode",
                        e.target.value as Channel["attemptMode"],
                      )
                    }
                  >
                    <option value="inherit">
                      继承全局设置（
                      {globalSettings.attemptMode === "all"
                        ? "全部初始可用 Key"
                        : `最多 ${globalSettings.maxAttempts} 个 Key`}
                      ）
                    </option>
                    <option value="limited">最多 N 个不同 Key</option>
                    <option value="all">全部初始可用 Key</option>
                  </select>
                </Field>
                {value.attemptMode === "limited" && (
                  <Field
                    label="最多尝试数量"
                    hint="包含第一次请求，每个 Key 最多尝试一次。"
                  >
                    <input
                      type="number"
                      min="1"
                      value={value.maxAttempts}
                      onChange={(e) =>
                        change("maxAttempts", Number(e.target.value))
                      }
                    />
                  </Field>
                )}
                <Notice>
                  只有明确欠费才换
                  Key。非欠费错误、成功、客户端取消或总超时都会结束尝试。
                </Notice>
              </div>
              <div className="form-section">
                <h3>请求超时</h3>
                <Field
                  label="请求总超时（秒）"
                  hint="包含排队、所有 Key 尝试和响应传输，只约束本次 HTTP 请求。"
                >
                  <input
                    type="number"
                    min="1"
                    max="3600"
                    value={value.totalTimeout}
                    onChange={(e) =>
                      change("totalTimeout", Number(e.target.value))
                    }
                  />
                </Field>
                <div className="setting-inherited">
                  <Clock3 size={16} />
                  <span>其他阶段超时继承全局设置</span>
                  <span>
                    {globalSettings.connectTimeout}s /{" "}
                    {globalSettings.firstTimeout}s /{" "}
                    {globalSettings.idleTimeout}s
                  </span>
                </div>
              </div>
            </>
          )}
          {tab === "headers" && (
            <>
              <div className="form-section">
                <h3>自定义请求头</h3>
                <Field
                  label="新增或覆盖请求头"
                  hint="每行一条，格式为 Name: Value。认证头由当前选中的下游 Key 生成。"
                >
                  <textarea
                    className="mono"
                    rows={5}
                    value={headers}
                    onChange={(e) => setHeaders(e.target.value)}
                    placeholder="User-Agent: PrismGate/1.0"
                  />
                </Field>
                <Field
                  label="删除普通请求头"
                  hint="每行一个头名。删除规则在默认值与覆盖规则之后应用。"
                >
                  <textarea
                    className="mono"
                    rows={3}
                    value={removeHeaders}
                    onChange={(e) => setRemoveHeaders(e.target.value)}
                    placeholder={"X-Client-Version\nX-Custom-Trace"}
                  />
                </Field>
              </div>
              <div className="switch-row">
                <div>
                  <strong>开启固定 IP 替换</strong>
                  <p>为每个 Key 注入绑定的 X-Real-IP / X-Forwarded-For。</p>
                </div>
                <Toggle
                  checked={value.ipRewrite}
                  onChange={(v) => {
                    change("ipRewrite", v);
                    if (v) allocate(value.ips);
                  }}
                  label="开启固定IP替换"
                />
              </div>
              <div className="channel-ip-section">
                <div className="channel-ip-heading">
                  <h3>渠道 IP 地址池</h3>
                  <Button icon={Upload} onClick={() => setImportOpen(true)}>
                    导入 IP
                  </Button>
                </div>
                <div className="channel-ip-stats">
                  <span>
                    IP 总数 <strong>{value.ips.length}</strong>
                  </span>
                  <span>
                    已绑定 Key{" "}
                    <strong>
                      {Object.values(bindings).filter(Boolean).length}
                    </strong>
                  </span>
                  <span>
                    未绑定 Key{" "}
                    <strong>
                      {channelKeys.length -
                        Object.values(bindings).filter(Boolean).length}
                    </strong>
                  </span>
                </div>
                <div className="channel-ip-addresses">
                  {value.ips.map((ip) => (
                    <code key={ip}>{ip}</code>
                  ))}
                  {!value.ips.length && (
                    <span className="muted">尚未导入 IP 地址</span>
                  )}
                </div>
                {channelKeys.length > 0 && (
                  <div className="table-scroll channel-ip-bindings">
                    <table>
                      <thead>
                        <tr>
                          <th>Key 名称</th>
                          <th>固定 IP</th>
                          <th>操作</th>
                        </tr>
                      </thead>
                      <tbody>
                        {channelKeys.map((k) => (
                          <tr key={k.id}>
                            <td>{k.name}</td>
                            <td>
                              <code>{bindings[k.id] || "未绑定"}</code>
                            </td>
                            <td>
                              <button
                                className="text-link"
                                aria-label={`更换 ${k.name} 的 IP`}
                                disabled={!value.ipRewrite}
                                onClick={() => rebind(k.id)}
                              >
                                {bindings[k.id] ? "更换 IP" : "分配 IP"}
                              </button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
                {!channelKeys.length && (
                  <p className="field-hint">
                    添加 Key 后，开启替换的渠道会自动分配空闲 IP。
                  </p>
                )}
              </div>
              <Notice>
                导入和换绑先暂存于当前编辑，点击“保存草稿”后统一发布。首次自动分配，已有绑定保持固定；关闭替换保留绑定。IP
                不足时继续转发，省略替换 IP 头。请求头声明 IP
                不改变真实网络出口。
              </Notice>
              <Notice>
                默认移除入站 IP 转发头；上游认证头经验证后替换为当前下游
                Key。适配器提供默认请求头，渠道可新增、覆盖和删除普通请求头。
              </Notice>
            </>
          )}
          {tab === "error" && (
            <>
              <div className="form-section">
                <h3>内置欠费规则</h3>
                <p className="section-description">
                  明确欠费并且请求最终失败时，向上游返回指定的提示。
                </p>
                <Field label="配置方式">
                  <select
                    value={value.errorMode}
                    onChange={(e) =>
                      change(
                        "errorMode",
                        e.target.value as Channel["errorMode"],
                      )
                    }
                  >
                    <option value="inherit">继承全局设置</option>
                    <option value="custom">使用渠道独立消息</option>
                    <option value="off">关闭替换，返回原始错误</option>
                  </select>
                </Field>
                {value.errorMode === "custom" && (
                  <Field label="返回给上游的消息">
                    <textarea
                      rows={4}
                      value={value.errorMessage}
                      onChange={(e) => change("errorMessage", e.target.value)}
                      placeholder="当前服务暂不可用，请稍后重试。"
                    />
                  </Field>
                )}
                {value.errorMode === "inherit" && (
                  <div className="inherited-message">
                    <Badge>全局消息</Badge>
                    <p>
                      {globalSettings.errorRules.find(
                        (r) => r.builtin === "quota",
                      )?.message || "当前服务暂不可用，请稍后重试。"}
                    </p>
                  </div>
                )}
                <ErrorPreview
                  enabled={
                    value.errorMode === "custom" ||
                    (value.errorMode === "inherit" &&
                      !!globalSettings.errorRules.find(
                        (r) => r.builtin === "quota",
                      )?.enabled)
                  }
                  message={
                    value.errorMode === "custom"
                      ? value.errorMessage
                      : globalSettings.errorRules.find(
                          (r) => r.builtin === "quota",
                        )?.message || "当前服务暂不可用，请稍后重试。"
                  }
                />
                <Notice>
                  换 Key
                  成功时返回正常回答；替换对上游的消息，不改变日志中的下游原始错误和认证头。
                </Notice>
              </div>
              <ErrorRulesWorkspace
                scope="channel"
                rules={value.errorRules || []}
                globalRules={globalSettings.errorRules}
                quotaOverride={value}
                onChange={(rules) => change("errorRules", rules)}
                onEditingChange={setRulesEditing}
              />
            </>
          )}
        </div>
        <div className="drawer-footer">
          <span>
            <GitBranch size={14} />
            保存到草稿
          </span>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" icon={Check} onClick={submit}>
            保存草稿
          </Button>
        </div>
      </Drawer>
      {importOpen && (
        <IpImportModal
          channel={value}
          onClose={() => setImportOpen(false)}
          onSave={(ips) => {
            const merged = [...new Set([...value.ips, ...ips])];
            change("ips", merged);
            if (value.ipRewrite) allocate(merged);
            setImportOpen(false);
            setError("");
          }}
        />
      )}
    </>
  );
}
function ErrorPreview({
  message,
  enabled,
}: {
  message: string;
  enabled: boolean;
}) {
  const [protocol, setProtocol] = useState("OpenAI");
  const body =
    protocol === "Messages"
      ? { type: "error", error: { type: "api_error", message } }
      : protocol === "Gemini"
        ? { error: { code: 503, message, status: "UNAVAILABLE" } }
        : {
            error: {
              message,
              type: "server_error",
              param: null,
              code: "quota_exhausted",
            },
          };
  return (
    <div className="error-preview">
      <div>
        <span>
          <Code2 size={14} />
          对上游响应预览
        </span>
        <select
          aria-label="预览响应协议"
          value={protocol}
          onChange={(e) => setProtocol(e.target.value)}
        >
          {protocolNames.map((p) => (
            <option key={p}>{p}</option>
          ))}
        </select>
      </div>
      <div className="code-status">
        <span className="status-code">503</span>Service Unavailable
        <Badge>{enabled ? "已启用替换" : "原始错误"}</Badge>
      </div>
      <pre>
        {enabled
          ? JSON.stringify(body, null, 2)
          : "保留下游原始错误内容\n日志仍保留原始正文与认证头。"}
      </pre>
    </div>
  );
}
function SettingsPage({
  initial,
  channels,
  ruleTestSeed,
  onSave,
}: {
  initial: Settings;
  channels: Channel[];
  ruleTestSeed?: RuleTestSeed | null;
  onSave: (s: Settings) => void;
}) {
  const [tab, setTab] = useState("errors"),
    [value, setValue] = useState(clone(initial)),
    [error, setError] = useState("");
  const [rulesEditing, setRulesEditing] = useState(false);
  const update = <K extends keyof Settings>(k: K, v: Settings[K]) =>
    setValue((p) => ({ ...p, [k]: v }));
  const save = () => {
    if (rulesEditing) {
      setError("请先暂存或取消正在编辑的错误规则。");
      return;
    }
    const rulesError = validateRules(value.errorRules, true);
    if (rulesError) {
      setError(rulesError);
      setTab("errors");
      return;
    }
    if (
      [
        value.maxAttempts,
        value.connectTimeout,
        value.firstTimeout,
        value.idleTimeout,
        value.totalTimeout,
      ].some((x) => !Number.isFinite(x) || x < 1) ||
      value.totalTimeout > 3600
    ) {
      setError("超时与次数必须大于 0，总超时不超过 3600 秒。");
      return;
    }
    setError("");
    onSave(value);
  };
  return (
    <>
      <PageHead
        title="系统设置"
        description="维护全局默认策略。渠道可以独立覆盖，所有设置经发布后生效。"
        actions={
          <Button icon={Check} variant="primary" onClick={save}>
            保存草稿
          </Button>
        }
      />
      <div className="settings-layout">
        <aside className="settings-nav">
          {[
            { id: "errors", label: "错误响应", icon: Code2 },
            { id: "routing", label: "调度与超时", icon: Route },
            { id: "logs", label: "日志与保留", icon: FileClock },
            { id: "access", label: "接入与数据库", icon: Database },
          ].map((i) => (
            <button
              key={i.id}
              className={tab === i.id ? "active" : ""}
              onClick={() => setTab(i.id)}
            >
              <i.icon size={17} />
              {i.label}
              <ChevronRight size={13} />
            </button>
          ))}
        </aside>
        <section className="card settings-main">
          {error && <Notice tone="error">{error}</Notice>}
          {tab === "errors" && (
            <div className="settings-body">
              <ErrorRulesWorkspace
                rules={value.errorRules}
                onChange={(rules) => update("errorRules", rules)}
                channels={channels}
                seed={ruleTestSeed}
                onEditingChange={setRulesEditing}
              />
              <Notice>
                规则先暂存在当前页面，保存草稿并发布后才影响新请求。原始错误、正文及认证头继续原值记录；测试不会执行重试或启停
                Key。
              </Notice>
            </div>
          )}
          {tab === "routing" && (
            <>
              <SectionHead
                title="调度与超时"
                description="仅明确欠费时切换 Key，所有尝试共用本次请求的总时长。"
              />
              <div className="settings-body">
                <Field label="欠费换 Key 尝试模式">
                  <select
                    value={value.attemptMode}
                    onChange={(e) =>
                      update("attemptMode", e.target.value as "limited" | "all")
                    }
                  >
                    <option value="limited">最多 N 个不同 Key</option>
                    <option value="all">全部初始可用 Key</option>
                  </select>
                </Field>
                {value.attemptMode === "limited" && (
                  <Field
                    label="最多尝试数量"
                    hint="包含首次。不会重复尝试同一个 Key。"
                  >
                    <input
                      type="number"
                      min="1"
                      value={value.maxAttempts}
                      onChange={(e) =>
                        update("maxAttempts", Number(e.target.value))
                      }
                    />
                  </Field>
                )}
                <div className="form-grid">
                  <Field label="连接超时（秒）">
                    <input
                      type="number"
                      min="1"
                      value={value.connectTimeout}
                      onChange={(e) =>
                        update("connectTimeout", Number(e.target.value))
                      }
                    />
                  </Field>
                  <Field label="首个有效响应超时（秒）">
                    <input
                      type="number"
                      min="1"
                      value={value.firstTimeout}
                      onChange={(e) =>
                        update("firstTimeout", Number(e.target.value))
                      }
                    />
                  </Field>
                  <Field label="流式无数据超时（秒）">
                    <input
                      type="number"
                      min="1"
                      value={value.idleTimeout}
                      onChange={(e) =>
                        update("idleTimeout", Number(e.target.value))
                      }
                    />
                  </Field>
                  <Field label="请求总超时（秒）">
                    <input
                      type="number"
                      min="1"
                      max="3600"
                      value={value.totalTimeout}
                      onChange={(e) =>
                        update("totalTimeout", Number(e.target.value))
                      }
                    />
                  </Field>
                </div>
                <Notice>
                  次数和时间只约束一次进入 PrismGate 的 HTTP 请求。Responses
                  连续会话固定原 Key，不能跨账号重试。
                </Notice>
              </div>
            </>
          )}
          {tab === "logs" && (
            <>
              <SectionHead
                title="日志与保留"
                description="成功请求仅元数据，失败时保留排查现场。"
              />
              <div className="settings-body">
                <dl className="detail-list">
                  <div>
                    <dt>请求日志保留</dt>
                    <dd>7 天</dd>
                  </div>
                  <div>
                    <dt>成功请求正文</dt>
                    <dd>不保存</dd>
                  </div>
                  <div>
                    <dt>失败请求 / 响应正文</dt>
                    <dd>各最多 32 KiB</dd>
                  </div>
                  <div>
                    <dt>失败头与认证信息</dt>
                    <dd>原值保存 · 不脱敏</dd>
                  </div>
                  <div>
                    <dt>单份失败快照总上限</dt>
                    <dd>160 KiB</dd>
                  </div>
                  <div>
                    <dt>操作审计</dt>
                    <dd>30 天</dd>
                  </div>
                </dl>
                <Notice>
                  此处展示已对齐的初始保留规则。原始快照仅通过管理员详情接口读取，超出大小标记截断。
                </Notice>
              </div>
            </>
          )}
          {tab === "access" && (
            <>
              <SectionHead
                title="接入与数据库"
                description="以下为部署时的启动配置，在管理页面中只读展示。"
              />
              <div className="settings-body">
                <dl className="detail-list">
                  <div>
                    <dt>上游接入槽位</dt>
                    <dd>
                      <code>upstream-a</code>
                      <code>upstream-b</code>
                    </dd>
                  </div>
                  <div>
                    <dt>管理员</dt>
                    <dd>独立管理员 Key</dd>
                  </div>
                  <div>
                    <dt>访问方式</dt>
                    <dd>HTTP · IP + 端口</dd>
                  </div>
                  <div>
                    <dt>单实例数据库</dt>
                    <dd>SQLite · 本地文件</dd>
                  </div>
                  <div>
                    <dt>多实例数据库</dt>
                    <dd>PostgreSQL · 共享数据库</dd>
                  </div>
                  <div>
                    <dt>数据库连接加密</dt>
                    <dd>
                      <Badge>默认关闭</Badge>
                      <code>sslmode=disable</code>
                    </dd>
                  </div>
                  <div>
                    <dt>数据库认证</dt>
                    <dd>独立账号与密码</dd>
                  </div>
                </dl>
                <Notice>
                  多实例的配置、Key 状态、固定 IP 和 Responses
                  关联共享。数据库连接默认不加密，下游是否 HTTPS
                  取决于渠道地址。
                </Notice>
              </div>
            </>
          )}
        </section>
      </div>
    </>
  );
}
function LogsPage({
  logs,
  channels,
  query,
  setQuery,
  onDetail,
}: {
  logs: RequestLog[];
  channels: Channel[];
  query: string;
  setQuery: (s: string) => void;
  onDetail: (l: RequestLog) => void;
}) {
  const [filter, setFilter] = useState("all");
  const shown = logs.filter(
    (l) =>
      `${l.id}${l.model}`.toLowerCase().includes(query.toLowerCase()) &&
      (filter === "all" ||
        (filter === "failed" && l.result === "error") ||
        (filter === "switched" && l.switched)),
  );
  return (
    <>
      <PageHead
        title="请求日志"
        description="从一次上游请求，追踪每次 Key 尝试与原始失败现场。"
        actions={
          <span className="retention-label">
            <Clock3 size={15} />
            保留 7 天
          </span>
        }
      />
      <div className="log-summary">
        <span>
          最近 24 小时<strong>82,469</strong> 次请求
        </span>
        <span>
          成功率<strong className="green-text">99.68%</strong>
        </span>
        <span>
          欠费切换成功<strong>128</strong> 次
        </span>
        <span>
          采集缺口<strong>0</strong>
        </span>
      </div>
      <section className="card">
        <Tabs
          items={[
            { id: "all", label: "全部请求" },
            { id: "failed", label: "失败请求" },
            { id: "switched", label: "换 Key 成功" },
          ]}
          value={filter}
          onChange={setFilter}
        />
        <div className="table-toolbar">
          <SearchInput
            value={query}
            onChange={setQuery}
            placeholder="搜索请求 ID、模型名称…"
          />
          <span className="date-chip">
            <Clock3 size={14} />
            2026-11-26<Badge>今天</Badge>
          </span>
          <span className="toolbar-count">展示 {shown.length} 条演示记录</span>
        </div>
        <RequestTable logs={shown} channels={channels} onDetail={onDetail} />
        <TableFooter count={shown.length} />
      </section>
      <div className="inline-tip">
        <Info size={14} />
        成功请求不保存正文。失败尝试保留原始请求、响应和认证头；换 Key
        后成功仍可查看前一次失败。
      </div>
    </>
  );
}
function LogDrawer({
  log,
  config,
  onClose,
  onCopy,
  onTestRule,
}: {
  log: RequestLog;
  config: Config;
  onClose: () => void;
  onCopy: (s: string) => void;
  onTestRule: (seed: RuleTestSeed) => void;
}) {
  const [attempt, setAttempt] = useState(1),
    [tab, setTab] = useState("response");
  const hasFailure = log.result === "error" || (log.switched && attempt === 1);
  const channel = config.channels.find((c) => c.id === log.channelId) ||
    baseConfig.channels.find((c) => c.id === log.channelId) || {
      ...baseConfig.channels[0],
      id: log.channelId,
      name: "已归档渠道",
      baseUrl: "https://archived.example",
    };
  const key = config.keys.find(
    (k) => k.id === (log.switched && attempt === 1 ? "key-1-3" : log.keyId),
  );
  const requestPath =
    log.protocol === "Gemini"
      ? `/v1beta/models/${log.model}:streamGenerateContent`
      : `/v1/${log.protocol === "Messages" ? "messages" : log.protocol === "Responses" ? "responses" : "chat/completions"}`;
  const requestBody =
    log.protocol === "Gemini"
      ? {
          contents: [
            {
              role: "user",
              parts: [{ text: "这是一条用于对齐日志界面的演示请求。" }],
            },
          ],
        }
      : log.protocol === "Responses"
        ? {
            model: log.model,
            stream: true,
            input: "这是一条用于对齐日志界面的演示请求。",
          }
        : {
            model: log.model,
            stream: true,
            messages: [
              { role: "user", content: "这是一条用于对齐日志界面的演示请求。" },
            ],
            ...(log.protocol === "Messages" ? { max_tokens: 1024 } : {}),
          };
  const inbound = {
    url: `http://prismgate.example:8080${requestPath}`,
    headers: {
      Authorization: "Bearer sk-demo-upstream-a-not-a-real-key",
      "Content-Type": "application/json",
    },
    body: requestBody,
  };
  const outbound = {
    url: `${channel.baseUrl}${log.protocol === "Gemini" ? requestPath.replace(log.model, log.targetModel) : requestPath}`,
    headers: {
      ...(log.protocol === "Messages"
        ? {
            "x-api-key": key?.token || "demo-only",
            "anthropic-version": "2023-06-01",
          }
        : log.protocol === "Gemini"
          ? { "x-goog-api-key": key?.token || "demo-only" }
          : {
              Authorization: `Bearer ${key?.token || "sk-demo-only-not-a-real-key"}`,
            }),
      "Content-Type": "application/json",
      ...(key?.ip ? { "X-Real-IP": key.ip, "X-Forwarded-For": key.ip } : {}),
    },
    body: {
      ...inbound.body,
      model: log.targetModel || log.model,
    },
  };
  const rawError = {
    status: log.errorKind === "other" ? 429 : 403,
    headers: {
      "content-type": "application/json",
      "x-request-id": "downstream-demo-824",
    },
    body: {
      error: {
        message:
          log.errorKind === "other"
            ? "当前模型请求频率超限，请稍后重试（渠道 7）"
            : "余额不足，当前余额 $0.12，本次预扣需要 $0.50（渠道 7）",
        type: log.errorKind === "other" ? "rate_limit_error" : "new_api_error",
        code:
          log.errorKind === "other"
            ? "rate_limit_exceeded"
            : "insufficient_user_quota",
      },
    },
  };
  const finalError = {
    source: "downstream" as const,
    category:
      log.errorKind === "other" ? ("rate_limit" as const) : ("quota" as const),
    status: rawError.status,
    code: rawError.body.error.code,
    body: JSON.stringify(rawError.body),
  };
  const resolution = resolveError(
    finalError,
    config.settings.errorRules,
    channel.errorRules || [],
    channel,
  );
  const upstreamError = {
    status: 503,
    replaced: resolution.replaced,
    rule_id: resolution.rule?.id || null,
    rule_name: resolution.rule?.name || null,
    rule_origin: resolution.origin,
    body: resolution.replaced
      ? errorEnvelope(log.protocol, resolution.message, resolution.code)
      : rawError.body,
  };
  const content =
    tab === "inbound"
      ? inbound
      : tab === "outbound"
        ? outbound
        : tab === "public"
          ? upstreamError
          : rawError;
  return (
    <Drawer title="请求详情" subtitle={log.id} onClose={onClose} wide>
      <div className="drawer-body log-detail">
        <div className="log-result">
          <Badge tone={log.result === "success" ? "green" : "red"} dot>
            {log.result === "success" ? "请求成功" : "请求失败"}
          </Badge>
          {log.switched && <Badge tone="blue">欠费切换成功</Badge>}
          <span>
            {log.time} · {log.duration}
          </span>
        </div>
        <dl className="detail-list two-col">
          <div>
            <dt>模型</dt>
            <dd>{log.model}</dd>
          </div>
          <div>
            <dt>协议</dt>
            <dd>{log.protocol}</dd>
          </div>
          <div>
            <dt>渠道</dt>
            <dd>{channel.name}</dd>
          </div>
          <div>
            <dt>上游槽位</dt>
            <dd>{log.upstream}</dd>
          </div>
          <div>
            <dt>首响应</dt>
            <dd>{log.first}</dd>
          </div>
          <div>
            <dt>输入 / 输出 Token</dt>
            <dd>{log.tokens}</dd>
          </div>
          <div>
            <dt>选中模型路由</dt>
            <dd>{log.routeId}</dd>
          </div>
          <div>
            <dt>实际下游模型</dt>
            <dd>{log.targetModel}</dd>
          </div>
        </dl>
        {log.result === "error" && (
          <section className="log-rule-summary">
            <div>
              <strong>最终错误响应规则</strong>
              <span className="badge">已发布配置演示</span>
            </div>
            <p>
              最终原因：
              {log.errorKind === "other"
                ? "最后一次下游限流"
                : "最后一次明确欠费，尝试预算耗尽"}
            </p>
            <p>
              命中：{resolution.rule?.name || "未命中，使用默认行为"} · 来源：
              {resolution.origin} · 规则 ID：{resolution.rule?.id || "—"}
            </p>
            <p>
              之前的失败不参与本次匹配；真实日志将固定记录请求使用的配置版本和规则快照。
            </p>
            <Button
              icon={FlaskConical}
              onClick={() =>
                onTestRule({
                  error: finalError,
                  channelId: log.channelId,
                  requestId: log.id,
                })
              }
            >
              带入规则测试
            </Button>
          </section>
        )}
        <h3 className="detail-heading">
          尝试链路<span>{log.attempts} 次尝试</span>
        </h3>
        <div className="attempt-chain">
          {Array.from({ length: log.attempts }, (_, i) => {
            const failed = log.result === "error" || (log.switched && i === 0);
            return (
              <button
                key={i}
                className={attempt === i + 1 ? "selected" : ""}
                onClick={() => setAttempt(i + 1)}
              >
                <span className={`attempt-node ${failed ? "failed" : ""}`}>
                  {failed ? <KeyRound size={15} /> : <Check size={15} />}
                </span>
                <span>
                  <strong>尝试 {i + 1}</strong>
                  <small>
                    {failed
                      ? log.errorKind === "other"
                        ? "限流 · 不停用、不换 Key"
                        : "明确欠费 · Key 已停用"
                      : "正常响应"}
                  </small>
                </span>
                <Badge tone={failed ? "amber" : "green"}>
                  {failed ? (log.errorKind === "other" ? "429" : "403") : "200"}
                </Badge>
              </button>
            );
          })}
        </div>
        {hasFailure ? (
          <>
            <div className="snapshot-head">
              <h3>原始失败快照</h3>
              <Badge>原值记录 · 演示凭证</Badge>
            </div>
            <Tabs
              value={tab}
              onChange={setTab}
              items={[
                { id: "response", label: "下游原始响应" },
                { id: "inbound", label: "入站请求" },
                { id: "outbound", label: "实际出站" },
                { id: "public", label: "对上游响应" },
              ]}
            />
            <div className="log-code">
              <div>
                <span>
                  {tab === "public"
                    ? "最终失败时的对外格式预览"
                    : "JSON · 未截断"}
                </span>
                <button
                  onClick={async () => {
                    await copyText(JSON.stringify(content, null, 2));
                    onCopy("已复制演示快照");
                  }}
                >
                  <Copy size={13} />
                  复制
                </button>
              </div>
              <pre>{JSON.stringify(content, null, 2)}</pre>
            </div>
            {log.errorKind === "other" && (
              <Notice>
                本次失败为限流，Key 保持启用，不换
                Key。最终对上游响应独立使用错误规则，尚未提交时为 HTTP 503。
              </Notice>
            )}
            {log.switched && (
              <Notice>
                此次整体请求已经成功。前一次欠费快照仍保留；“对上游响应”仅展示相同配置在最终失败时的格式。
              </Notice>
            )}
          </>
        ) : (
          <div className="success-no-body">
            <ShieldCheck size={27} />
            <h3>本次尝试成功，未保存正文</h3>
            <p>仅记录模型、Key 标识、耗时和可获得的用量。</p>
          </div>
        )}
        {log.protocol === "Responses" && (
          <Notice>
            Responses 连续会话关联：{log.channelId} / {log.routeId} /{" "}
            {log.targetModel} / {log.keyId}。后续 previous_response_id
            固定使用原 Key。
          </Notice>
        )}
      </div>
      <div className="drawer-footer">
        <span>
          <Clock3 size={14} />
          原始快照保留 7 天
        </span>
        <Button onClick={onClose}>关闭详情</Button>
      </div>
    </Drawer>
  );
}
function KeyDrawer({
  keyData: k,
  state,
  channel,
  live,
  onClose,
  onEnable,
  onSimulate,
  onRebind,
}: {
  keyData: PoolKey;
  state: KeyState;
  channel: Channel;
  live: boolean;
  onClose: () => void;
  onEnable: () => void;
  onSimulate: () => void;
  onRebind: () => void;
}) {
  return (
    <Drawer
      title={k.name}
      subtitle={`${channel.name} · ${k.id}`}
      onClose={onClose}
    >
      <div className="drawer-body">
        <div className="key-detail-status">
          <span
            className={`detail-key-icon ${state?.enabled ? "" : "disabled"}`}
          >
            <KeyRound size={26} />
          </span>
          <div>
            <h3>{state?.enabled ? "Key 已启用" : "Key 已停用"}</h3>
            <p>
              {live ? "已发布池成员" : "草稿成员，发布后参与转发"} · 状态
              revision {state?.revision}
            </p>
          </div>
          <Badge tone={state?.enabled ? "green" : "amber"} dot>
            {state?.enabled ? "Enabled" : "Disabled"}
          </Badge>
        </div>
        {!state?.enabled && (
          <div className="quota-reason">
            <span>
              <Clock3 size={16} />
              停用原因
            </span>
            <p>{state?.reason}</p>
            <small>{state?.disabledAt}</small>
          </div>
        )}
        <dl className="detail-list">
          <div>
            <dt>固定 IP</dt>
            <dd>
              {k.ip || (channel.ipRewrite ? "尚未绑定" : "渠道未开启替换")}
            </dd>
          </div>
          <div>
            <dt>创建时间</dt>
            <dd>{k.created}</dd>
          </div>
          <div>
            <dt>所属适配器</dt>
            <dd>{channel.adapter}</dd>
          </div>
          <div>
            <dt>调度方式</dt>
            <dd>渠道内 Round-Robin</dd>
          </div>
        </dl>
        <div className="form-section">
          <h3>固定 IP 绑定</h3>
          <p className="section-description">
            欠费停用和手动启用均保留原 IP。手动换绑保存到草稿，发布后生效。
          </p>
          <Button icon={Fingerprint} onClick={onRebind}>
            分配下一个未占用 IP
          </Button>
        </div>
        <div className="prototype-note">
          <FlaskConical size={16} />
          <div>
            <strong>交互演示</strong>
            <p>可以模拟一笔明确欠费，查看即时停用和日志变化。</p>
            <Button
              icon={Play}
              disabled={!state?.enabled || !live}
              onClick={onSimulate}
            >
              模拟欠费停用
            </Button>
          </div>
        </div>
      </div>
      <div className="drawer-footer">
        <span>启停立即生效，无需发布</span>
        {!state?.enabled && (
          <Button variant="primary" icon={Check} onClick={onEnable}>
            充值后启用
          </Button>
        )}
        <Button onClick={onClose}>关闭</Button>
      </div>
    </Drawer>
  );
}

function PublishModal({
  changes,
  version,
  onClose,
  onPublish,
}: {
  changes: string[];
  version: number;
  onClose: () => void;
  onPublish: (s: string) => void;
}) {
  const [note, setNote] = useState("");
  return (
    <Modal
      title={`发布配置 v${version}`}
      subtitle="确认更改后，新请求将使用这个版本。"
      onClose={onClose}
    >
      <div className="modal-body">
        <div className="publish-version">
          <Rocket size={25} />
          <div>
            <strong>一次发布，统一生效</strong>
            <span>{changes.length} 项草稿更改</span>
          </div>
          <Badge tone="green">v{version}</Badge>
        </div>
        <div className="publish-changes">
          {changes.map((c, i) => (
            <div key={i}>
              <Check size={15} />
              <span>{c}</span>
            </div>
          ))}
        </div>
        <Field label="发布说明（选填）">
          <textarea
            rows={3}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="简要描述这次调整，方便以后回溯…"
          />
        </Field>
        <Notice>
          Key 欠费停用和管理员手动启停状态保持不变。此操作仅模拟发布流程。
        </Notice>
      </div>
      <div className="modal-footer">
        <Button onClick={onClose}>继续编辑</Button>
        <Button variant="primary" icon={Rocket} onClick={() => onPublish(note)}>
          确认发布
        </Button>
      </div>
    </Modal>
  );
}
function ImportKeysModal({
  channels,
  onClose,
  onImport,
}: {
  channels: Channel[];
  onClose: () => void;
  onImport: (id: string, values: string[]) => void;
}) {
  const [channelId, setChannelId] = useState(channels[0]?.id || ""),
    [text, setText] = useState(""),
    [error, setError] = useState("");
  const values = text
    .split(/\r?\n/)
    .map((x) => x.trim())
    .filter(Boolean);
  return (
    <Modal
      title="导入 Key"
      subtitle="单个新增、批量粘贴或上传文本文件。"
      onClose={onClose}
    >
      <div className="modal-body">
        {error && <Notice tone="error">{error}</Notice>}
        <Field label="所属渠道">
          <select
            value={channelId}
            onChange={(e) => setChannelId(e.target.value)}
          >
            {channels.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </Field>
        <Field
          label="Key 列表"
          hint="每行一个 Key。相同渠道内自动去重，启用 IP 替换时自动分配空闲 IP。"
        >
          <textarea
            className="mono"
            rows={7}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={
              "sk-demo-only-first-not-a-real-key\nsk-demo-only-second-not-a-real-key"
            }
          />
        </Field>
        <div className="import-tools">
          <label className="file-button">
            <Upload size={15} />
            选择 .txt 文件
            <input
              type="file"
              accept=".txt,text/plain"
              onChange={async (e) => {
                const f = e.target.files?.[0];
                if (f) {
                  if (f.size > 1024 * 1024) {
                    setError("演示文件请控制在 1 MiB 内。");
                    return;
                  }
                  setText(await f.text());
                }
              }}
            />
          </label>
          <span>
            识别到 {values.length} 行 · {new Set(values).size} 个不同 Key
          </span>
        </div>
        <Notice>
          请使用演示 Key
          对齐流程。此页面不会发送或持久保存输入内容，刷新后恢复初始数据。
        </Notice>
      </div>
      <div className="modal-footer">
        <Button onClick={onClose}>取消</Button>
        <Button
          variant="primary"
          icon={Upload}
          disabled={!values.length || !channelId}
          onClick={() => onImport(channelId, values)}
        >
          导入到草稿
        </Button>
      </div>
    </Modal>
  );
}
const tokenPriceFields = [
  "input",
  "output",
  "cacheRead",
  "cacheWrite",
] as const;
type PriceField = (typeof tokenPriceFields)[number] | "callPrice";
const priceLabels: Record<PriceField, string> = {
  input: "输入报价",
  output: "输出报价",
  cacheRead: "缓存读取报价",
  cacheWrite: "缓存写入报价",
  callPrice: "按次报价",
};
function displayPrice(value: number) {
  return Number.isFinite(value)
    ? `$${value.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 6 })}`
    : "—";
}
function ModelsWorkspace({
  config,
  published,
  changes,
  onReview,
  onNew,
  onEdit,
  onRoutePreview,
  onEndpoints,
  onBatch,
  onSave,
}: {
  config: Config;
  published: Config;
  changes: string[];
  onReview: () => void;
  onNew: () => void;
  onEdit: (m: Model) => void;
  onRoutePreview: (m: Model) => void;
  onEndpoints: () => void;
  onBatch: (models: Model[], ids: string[]) => void;
  onSave: (models: Model[]) => void;
}) {
  type PriceEdit = Partial<Record<PriceField, string>> & {
    billing?: Model["billing"];
  };
  const [edits, setEdits] = useState<Record<string, PriceEdit>>({});
  const [channelId, setChannelId] = useState("all"),
    [query, setQuery] = useState(""),
    [billingFilter, setBillingFilter] = useState("all");
  const [selected, setSelected] = useState<string[]>([]),
    [error, setError] = useState("");
  useEffect(() => {
    setEdits({});
    setError("");
  }, [config.models]);
  const working = config.models.map((m) => {
    const e = edits[m.id];
    if (!e) return m;
    const next = { ...m, billing: e.billing || m.billing };
    for (const field of [...tokenPriceFields, "callPrice"] as PriceField[])
      if (e[field] !== undefined)
        next[field] = e[field]!.trim() ? Number(e[field]) : NaN;
    return next;
  });
  const dirtyIds = new Set(
    working
      .filter((m, i) => JSON.stringify(m) !== JSON.stringify(config.models[i]))
      .map((m) => m.id),
  );
  const shown = working.filter(
    (m) =>
      (channelId === "all" || m.channelId === channelId) &&
      (billingFilter === "all" || m.billing === billingFilter) &&
      `${m.name} ${m.routes.map((r) => r.target).join(" ")}`
        .toLowerCase()
        .includes(query.toLowerCase()),
  );
  const selectedIds = selected.filter((id) => working.some((m) => m.id === id));
  const hiddenSelected = selectedIds.filter(
    (id) => !shown.some((m) => m.id === id),
  ).length;
  const update = (id: string, field: PriceField | "billing", value: string) => {
    setEdits((p) => ({ ...p, [id]: { ...p[id], [field]: value } }));
    setError("");
  };
  const validate = () => {
    for (const m of working)
      for (const field of m.billing === "call"
        ? (["callPrice"] as const)
        : tokenPriceFields)
        if (!Number.isFinite(m[field]) || m[field] < 0) {
          setError(
            `${m.name} 的${priceLabels[field]}需要填写大于或等于 0 的金额。`,
          );
          return false;
        }
    setError("");
    return true;
  };
  const guardModelEdit = (action: () => void) => {
    if (dirtyIds.size) {
      setError("请先保存或放弃表格中的报价修改，再编辑模型路由或新增模型。");
      return;
    }
    action();
  };
  const toggleShown = (checked: boolean) =>
    setSelected((p) =>
      checked
        ? [...new Set([...p, ...shown.map((m) => m.id)])]
        : p.filter((id) => !shown.some((m) => m.id === id)),
    );
  const priceInput = (m: Model, field: PriceField, short: string) => (
    <label className="inline-price">
      <span>{short}</span>
      <input
        aria-label={`${m.name} ${priceLabels[field]}`}
        type="number"
        min="0"
        step="any"
        value={edits[m.id]?.[field] ?? String(m[field])}
        onChange={(e) => update(m.id, field, e.target.value)}
      />
      <span>{field === "callPrice" ? "/ 次" : "/ 1M"}</span>
    </label>
  );
  return (
    <div className="pricing-page">
      <PageHead
        title="模型与报价"
        description="按渠道维护模型报价。表格中直接修改，检查并保存草稿后再统一发布。"
        actions={
          <>
            <Button icon={Code2} onClick={onEndpoints}>
              同步接口预览
            </Button>
            <Button
              icon={Plus}
              variant="primary"
              onClick={() => guardModelEdit(onNew)}
            >
              新增模型
            </Button>
          </>
        }
      />
      <DraftBanner changes={changes} onClick={onReview} />
      <section className="pricing-channel-bar">
        <Field label="选择渠道">
          <select
            aria-label="报价所属渠道"
            value={channelId}
            onChange={(e) => {
              setChannelId(e.target.value);
              setSelected([]);
            }}
          >
            <option value="all">全部渠道</option>
            {config.channels.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </Field>
        <div className="pricing-channel-meta">
          <strong>
            {channelId === "all"
              ? "全部渠道的对外模型"
              : config.channels.find((c) => c.id === channelId)?.name}
          </strong>
          <span>一行一个对外模型 · 每个模型一份对上游报价</span>
        </div>
        <Badge>USD 美元</Badge>
      </section>
      {error && <Notice tone="error">{error}</Notice>}
      <section className="card pricing-workspace">
        <div className="pricing-workspace-toolbar">
          <div>
            <Button
              icon={SlidersHorizontal}
              disabled={!selectedIds.length}
              onClick={() => {
                if (dirtyIds.size) {
                  setError(
                    "表格里还有未保存的修改。请先检查并保存草稿，再执行批量定价。",
                  );
                  return;
                }
                if (validate()) onBatch(working, selectedIds);
              }}
            >
              批量定价
              {selectedIds.length > 0 && (
                <span className="selected-counter">{selectedIds.length}</span>
              )}
            </Button>
            <button className="text-link" onClick={() => toggleShown(true)}>
              选择当前筛选的模型
            </button>
            <button
              className="text-link muted"
              disabled={!selectedIds.length}
              onClick={() => setSelected([])}
            >
              清除选择
            </button>
          </div>
          <div>
            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder="搜索对外模型、下游目标…"
            />
            <select
              aria-label="筛选计费方式"
              value={billingFilter}
              onChange={(e) => setBillingFilter(e.target.value)}
            >
              <option value="all">全部计费方式</option>
              <option value="token">按 Token 计费</option>
              <option value="call">按次计费</option>
            </select>
          </div>
        </div>
        <div className="pricing-units">
          <span>
            对上游报价：
            <strong>
              Token 价格为 USD / 百万 Token，按次价格为 USD / 次。
            </strong>
          </span>
          <span>输入、输出和缓存价格分别填写；0 表示该项免费。</span>
        </div>
        <div className="table-scroll">
          <table className="model-table pricing-workbench-table">
            <thead>
              <tr>
                <th className="check-cell">
                  <input
                    type="checkbox"
                    aria-label="选择当前所有报价模型"
                    checked={
                      shown.length > 0 &&
                      shown.every((m) => selectedIds.includes(m.id))
                    }
                    onChange={(e) => toggleShown(e.target.checked)}
                  />
                </th>
                <th>对外模型</th>
                <th>计费方式</th>
                <th>对上游报价（USD）</th>
                <th>渠道 / 策略</th>
                <th>启用路由 / 总数</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {shown.map((m) => {
                const dirty = dirtyIds.has(m.id),
                  live = published.models.find((p) => p.id === m.id),
                  draftChanged =
                    !live ||
                    JSON.stringify(config.models.find((x) => x.id === m.id)) !==
                      JSON.stringify(live),
                  c = config.channels.find((c) => c.id === m.channelId);
                return (
                  <tr key={m.id} className={dirty ? "price-row-dirty" : ""}>
                    <td className="check-cell">
                      <input
                        type="checkbox"
                        aria-label={`选择报价模型 ${m.name}`}
                        checked={selectedIds.includes(m.id)}
                        onChange={(e) =>
                          setSelected((p) =>
                            e.target.checked
                              ? [...p, m.id]
                              : p.filter((id) => id !== m.id),
                          )
                        }
                      />
                    </td>
                    <td>
                      <div className="pricing-model-title">
                        <Sparkles size={16} />
                        <strong>{m.name}</strong>
                      </div>
                    </td>
                    <td>
                      <select
                        className="billing-select"
                        aria-label={`${m.name} 计费方式`}
                        value={m.billing}
                        onChange={(e) =>
                          update(m.id, "billing", e.target.value)
                        }
                      >
                        <option value="token">按 Token</option>
                        <option value="call">按次</option>
                      </select>
                    </td>
                    <td>
                      {m.billing === "call" ? (
                        <div className="inline-call-price">
                          {priceInput(m, "callPrice", "每次")}
                        </div>
                      ) : (
                        <div className="inline-token-prices">
                          {priceInput(m, "input", "输入")}
                          {priceInput(m, "output", "输出")}
                          {priceInput(m, "cacheRead", "缓存读")}
                          {priceInput(m, "cacheWrite", "缓存写")}
                        </div>
                      )}
                    </td>
                    <td>
                      <div className="workbench-route-summary">
                        <strong>
                          {c?.name.split(" · ")[0]}
                          <Badge
                            tone={
                              m.routingStrategy === "weighted"
                                ? "blue"
                                : "green"
                            }
                          >
                            {m.routingStrategy === "weighted"
                              ? "按权重"
                              : "轮询"}
                          </Badge>
                        </strong>
                      </div>
                    </td>
                    <td className="workbench-route-count">
                      {m.routes.filter((r) => r.enabled).length} /{" "}
                      {m.routes.length}
                    </td>
                    <td>
                      <Badge
                        tone={dirty || draftChanged ? "amber" : "green"}
                        dot
                      >
                        {dirty ? "未保存" : draftChanged ? "待发布" : "已发布"}
                      </Badge>
                    </td>
                    <td>
                      <div className="pricing-row-actions">
                        <button
                          className="text-link"
                          onClick={() => guardModelEdit(() => onEdit(m))}
                        >
                          编辑
                          <Pencil size={12} />
                        </button>
                        <button
                          className="text-link model-preview-link"
                          onClick={() => onRoutePreview(m)}
                        >
                          路由预览
                          <Play size={12} />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {!shown.length && <Empty />}
        </div>
        <div className="pricing-save-bar">
          <div>
            <span>
              已选择 <strong>{selectedIds.length}</strong> 个模型
              {hiddenSelected > 0 && `（含筛选外 ${hiddenSelected} 个）`}
            </span>
            <span className={dirtyIds.size ? "amber-text" : "muted"}>
              未保存修改：{dirtyIds.size} 个模型
            </span>
          </div>
          <div>
            <Button
              disabled={!dirtyIds.size}
              onClick={() => {
                setEdits({});
                setError("");
              }}
            >
              放弃修改
            </Button>
            <Button
              variant="primary"
              icon={CheckCheck}
              disabled={!dirtyIds.size}
              onClick={() => {
                if (validate()) onSave(working);
              }}
            >
              检查并保存草稿
            </Button>
          </div>
        </div>
      </section>
      <div className="inline-tip">
        <Info size={14} />
        表格编辑暂存在当前页面；保存为草稿后仍需发布，上游才会同步新报价。模型映射在“编辑
        → 下游模型路由”中维护。
      </div>
    </div>
  );
}
function BatchPriceModal({
  models,
  initialSelected,
  onClose,
  onSave,
}: {
  models: Model[];
  initialSelected: string[];
  onClose: () => void;
  onSave: (m: Model[]) => void;
}) {
  const [selected, setSelected] = useState(initialSelected);
  const scope = models.filter((m) => initialSelected.includes(m.id));
  const [field, setField] = useState<PriceField | "all">(
    scope.every((m) => m.billing === "call") ? "callPrice" : "output",
  );
  const [operation, setOperation] = useState("up"),
    [value, setValue] = useState("20");
  const targets: PriceField[] =
    field === "all" ? [...tokenPriceFields] : [field];
  const unit = field === "callPrice" ? "USD / 次" : "USD / 百万 Token";
  const eligible = (m: Model) =>
    field === "callPrice" ? m.billing === "call" : m.billing === "token";
  const active = scope.filter((m) => selected.includes(m.id) && eligible(m));
  const numeric = Number(value);
  let invalid =
    !value.trim() || !Number.isFinite(numeric) || numeric < 0
      ? "请输入大于或等于 0 的数值。"
      : operation === "down" && numeric > 100
        ? "下调幅度不能超过 100%。"
        : "";
  const adjust = (old: number) =>
    Number(
      (operation === "up"
        ? old * (1 + numeric / 100)
        : operation === "down"
          ? old * (1 - numeric / 100)
          : operation === "multiply"
            ? old * numeric
            : operation === "add"
              ? old + numeric
              : numeric
      ).toFixed(6),
    );
  if (
    !invalid &&
    active.some((m) => targets.some((k) => !Number.isFinite(adjust(m[k]))))
  )
    invalid = "计算结果超出可表示范围，请减小调整数值。";
  const valid = !invalid;
  const updated = models.map((m) => {
    if (
      !valid ||
      !selected.includes(m.id) ||
      !eligible(m) ||
      !initialSelected.includes(m.id)
    )
      return m;
    const next = { ...m };
    targets.forEach((k) => {
      next[k] = adjust(m[k]);
    });
    return next;
  });
  const changedItems = valid
    ? active.reduce(
        (n, m) => n + targets.filter((k) => adjust(m[k]) !== m[k]).length,
        0,
      )
    : 0;
  const changedModels = valid
    ? active.filter((m) => targets.some((k) => adjust(m[k]) !== m[k])).length
    : 0;
  const first = active[0];
  const label =
    field === "all"
      ? "输入、输出、缓存读取、缓存写入四项报价"
      : priceLabels[field];
  const description =
    operation === "up"
      ? `上调 ${value || "…"}%`
      : operation === "down"
        ? `下调 ${value || "…"}%`
        : operation === "multiply"
          ? `乘以 ${value || "…"} 倍`
          : operation === "add"
            ? `每项增加 ${displayPrice(numeric)}`
            : `每项统一设为 ${displayPrice(numeric)}`;
  const changeOperation = (next: string) => {
    setOperation(next);
    setValue(
      next === "up" || next === "down"
        ? "20"
        : next === "multiply"
          ? "1.2"
          : next === "add"
            ? "0.1"
            : "1",
    );
  };
  const formula = (old: number) =>
    operation === "up" || operation === "down"
      ? `${displayPrice(old)} × (1 ${operation === "up" ? "+" : "−"} ${value}%)`
      : operation === "multiply"
        ? `${displayPrice(old)} × ${value}`
        : operation === "add"
          ? `${displayPrice(old)} + ${displayPrice(numeric)}`
          : "统一设置";
  const delta = (old: number, next: number) =>
    next === old
      ? "不变"
      : `${next > old ? "+" : "−"}${displayPrice(Math.abs(next - old))}`;
  const allEligible = scope.filter(eligible);
  return (
    <Modal
      title="批量定价"
      subtitle={`只调整从报价表中选中的 ${scope.length} 个模型，结果保存为草稿。`}
      onClose={onClose}
      wide
    >
      <div className="modal-body batch-pricing">
        <div className="batch-basis">
          <span>
            <Layers3 size={16} />
            <strong>调整的是对上游的报价</strong>
          </span>
          <Badge>基于当前草稿报价</Badge>
        </div>
        <div className="form-grid three batch-controls">
          <Field label="调整哪项报价">
            <select
              aria-label="调整哪项报价"
              value={field}
              onChange={(e) => setField(e.target.value as PriceField | "all")}
            >
              <option value="input">输入报价</option>
              <option value="output">输出报价</option>
              <option value="cacheRead">缓存读取报价</option>
              <option value="cacheWrite">缓存写入报价</option>
              <option value="all">全部四项 Token 报价</option>
              <option value="callPrice">按次报价</option>
            </select>
          </Field>
          <Field label="怎么调整">
            <select
              aria-label="怎么调整"
              value={operation}
              onChange={(e) => changeOperation(e.target.value)}
            >
              <option value="up">在当前报价基础上，上调百分比</option>
              <option value="down">在当前报价基础上，下调百分比</option>
              <option value="set">统一设为一个价格</option>
              <option value="add">在当前报价上，加固定金额</option>
              <option value="multiply">当前报价乘以倍数</option>
            </select>
          </Field>
          <Field
            label={
              operation === "up"
                ? "上调幅度（%）"
                : operation === "down"
                  ? "下调幅度（%）"
                  : operation === "multiply"
                    ? "乘以多少倍"
                    : `金额（${unit}）`
            }
          >
            <input
              type="number"
              min="0"
              max={operation === "down" ? "100" : undefined}
              step="any"
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          </Field>
        </div>
        {invalid ? (
          <Notice tone="error">{invalid}</Notice>
        ) : (
          <div className="batch-explanation">
            <div>
              <Badge tone="green">本次操作</Badge>
              <strong>
                将所选模型的{label}
                {description}。
              </strong>
            </div>
            {first && (
              <p>
                <span>
                  例如 {first.name} 的{priceLabels[targets[0]]}：
                </span>
                <strong>
                  {formula(first[targets[0]])} ={" "}
                  {displayPrice(adjust(first[targets[0]]))}
                </strong>
                <span>（{unit}）</span>
              </p>
            )}
            <p>
              计算基准为当前草稿中的对上游报价。
              {field === "all" && "下面逐项展示四种 Token 报价。"}
            </p>
          </div>
        )}
        <div className="batch-preview-heading">
          <h3>
            核对调整结果 <span>{unit}</span>
          </h3>
          <span>
            选中 {active.length} 个适用模型 · 修改 {changedItems} 项报价
          </span>
        </div>
        <div className="preview-table table-scroll batch-preview-table">
          <table>
            <thead>
              <tr>
                <th className="check-cell">
                  <input
                    type="checkbox"
                    aria-label="选择全部适用模型"
                    checked={
                      allEligible.length > 0 &&
                      allEligible.every((m) => selected.includes(m.id))
                    }
                    disabled={!allEligible.length}
                    onChange={(e) =>
                      setSelected((p) =>
                        e.target.checked
                          ? [
                              ...new Set([
                                ...p,
                                ...allEligible.map((m) => m.id),
                              ]),
                            ]
                          : p.filter(
                              (id) => !allEligible.some((m) => m.id === id),
                            ),
                      )
                    }
                  />
                </th>
                <th>对外模型</th>
                <th>报价项</th>
                <th>当前草稿报价</th>
                <th>调整后报价</th>
                <th>变动金额</th>
              </tr>
            </thead>
            <tbody>
              {scope.map((m) => {
                const applicable = eligible(m),
                  chosen = applicable && selected.includes(m.id);
                return (
                  <tr key={m.id} className={chosen ? "" : "batch-row-skipped"}>
                    <td className="check-cell">
                      <input
                        type="checkbox"
                        aria-label={`批量选择 ${m.name}`}
                        checked={chosen}
                        disabled={!applicable}
                        onChange={(e) =>
                          setSelected((p) =>
                            e.target.checked
                              ? [...p, m.id]
                              : p.filter((id) => id !== m.id),
                          )
                        }
                      />
                    </td>
                    <td>
                      <strong>{m.name}</strong>
                      <small className="cell-small">
                        {m.billing === "call" ? "按次计费" : "按 Token 计费"}
                        {applicable && !chosen && " · 本次不修改"}
                      </small>
                    </td>
                    {!applicable ? (
                      <td colSpan={4} className="batch-inapplicable">
                        计费方式不适用，本次不修改。请选择
                        {m.billing === "call" ? "“按次报价”" : "Token 报价项"}。
                      </td>
                    ) : (
                      <>
                        <td>
                          <div className="batch-price-lines">
                            {targets.map((k) => (
                              <span key={k}>{priceLabels[k]}</span>
                            ))}
                          </div>
                        </td>
                        <td>
                          <div className="batch-price-lines mono">
                            {targets.map((k) => (
                              <span key={k}>{displayPrice(m[k])}</span>
                            ))}
                          </div>
                        </td>
                        <td>
                          <div
                            className={`batch-price-lines mono ${chosen && valid ? "green-text" : ""}`}
                          >
                            {targets.map((k) => (
                              <strong key={k}>
                                {!chosen
                                  ? displayPrice(m[k])
                                  : valid
                                    ? displayPrice(adjust(m[k]))
                                    : "—"}
                              </strong>
                            ))}
                          </div>
                        </td>
                        <td>
                          <div className="batch-price-lines batch-deltas">
                            {targets.map((k) => (
                              <span key={k}>
                                {!chosen
                                  ? "不修改"
                                  : valid
                                    ? delta(m[k], adjust(m[k]))
                                    : "—"}
                              </span>
                            ))}
                          </div>
                        </td>
                      </>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <p className="field-hint">
          保存到草稿后，还需要在“草稿与发布”中发布，上游才会同步新报价。
          {!active.length
            ? "当前没有选中适用的模型。"
            : valid && !changedItems
              ? "这些报价不会变化，请调整数值。"
              : ""}
        </p>
      </div>
      <div className="modal-footer batch-pricing-footer">
        <span>
          将修改 <strong>{changedModels}</strong> 个模型、
          <strong>{changedItems}</strong> 项报价
        </span>
        <Button onClick={onClose}>取消</Button>
        <Button
          variant="primary"
          disabled={!valid || !changedItems}
          onClick={() => onSave(updated)}
        >
          保存新报价到草稿
        </Button>
      </div>
    </Modal>
  );
}

function RoutePreview({
  model,
  channels,
  keys,
  states,
}: {
  model: Model;
  channels: Channel[];
  keys: PoolKey[];
  states: Record<string, KeyState>;
}) {
  const [selectedProtocol, setSelectedProtocol] = useState<Protocol>(
    model.protocols[0] || "OpenAI",
  );
  const [count, setCount] = useState(12);
  const protocol = model.protocols.includes(selectedProtocol)
    ? selectedProtocol
    : model.protocols[0] || "OpenAI";
  const result = previewRouting(model, protocol, channels, keys, states, count);
  const channel = channels.find((c) => c.id === model.channelId);
  return (
    <section className="route-preview" aria-label="模型路由分配预览">
      <div className="route-preview-head">
        <div>
          <FlaskConical size={16} />
          <strong>请求分配预览</strong>
          <Badge>草稿模拟</Badge>
        </div>
        <div>
          <select
            aria-label="路由预览协议"
            value={protocol}
            onChange={(e) => setSelectedProtocol(e.target.value as Protocol)}
          >
            {model.protocols.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </select>
          <select
            aria-label="模拟请求数量"
            value={count}
            onChange={(e) => setCount(Number(e.target.value))}
          >
            <option value={12}>模拟 12 次</option>
            <option value={24}>模拟 24 次</option>
            <option value={60}>模拟 60 次</option>
          </select>
        </div>
      </div>
      <p className="route-preview-caption">
        {model.name || "对外模型"} → {channel?.name || "未选择渠道"} → 按
        {model.routingStrategy === "weighted" ? "权重" : "轮询"}选目标模型 →
        渠道 Key 池轮询
      </p>
      <div className="route-distribution">
        {model.routes.map((r, i) => {
          const excluded = routeExclusion(
            r,
            channel,
            protocol,
            keys,
            states,
            model.routingStrategy === "weighted",
          );
          const share =
            excluded || !result.totalWeight
              ? 0
              : (model.routingStrategy === "weighted" ? r.weight : 1) /
                result.totalWeight;
          return (
            <div
              className={`route-distribution-row ${excluded ? "excluded" : ""}`}
              key={r.id}
            >
              <div>
                <span className="route-number">{i + 1}</span>
                <span className="distribution-model">
                  {r.target || "未填写模型名"}
                </span>
                <span>
                  {excluded || `${(share * 100).toFixed(1)}% 目标占比`}
                </span>
                <strong data-testid={`route-count-${r.id}`}>
                  {result.counts[r.id] || 0} 次
                </strong>
              </div>
              <div className="distribution-track">
                <i style={{ width: `${share * 100}%` }} />
              </div>
            </div>
          );
        })}
      </div>
      {result.sequence.length ? (
        <div className="route-sequence" aria-label="模拟选择顺序">
          {result.sequence.map((id, i) => (
            <span
              key={i}
              title={`第 ${i + 1} 次：${model.routes.find((r) => r.id === id)?.target}`}
            >
              {model.routes.findIndex((r) => r.id === id) + 1}
            </span>
          ))}
        </div>
      ) : (
        <div className="preview-unavailable">
          当前没有可选目标，请检查路由、渠道、协议及 Key 状态。
        </div>
      )}
      <p className="field-hint">
        每个数字对应上方目标序号。按权重使用平滑加权轮询，比例表示长期分配目标。此处不发送请求；Responses
        连续会话固定原目标模型与原 Key。
      </p>
    </section>
  );
}
function ModelModal({
  model,
  channels,
  keys,
  states,
  onClose,
  onSave,
}: {
  model?: Model;
  channels: Channel[];
  keys: PoolKey[];
  states: Record<string, KeyState>;
  onClose: () => void;
  onSave: (m: Model) => void;
}) {
  const [value, setValue] = useState<Model>(
    model
      ? clone(model)
      : {
          id: `model-${uid()}`,
          name: "",
          channelId: channels[0]?.id || "",
          routingStrategy: "roundRobin",
          routes: [
            {
              id: `route-${uid()}`,
              target: "",
              enabled: true,
              weight: 1,
            },
          ],
          protocols: channels[0]?.protocols.slice(0, 1) || ["OpenAI"],
          input: 0,
          output: 0,
          cacheRead: 0,
          cacheWrite: 0,
          billing: "token",
          callPrice: 0,
        },
  );
  const [tab, setTab] = useState("routes"),
    [error, setError] = useState(""),
    [showPreview, setShowPreview] = useState(false);
  const change = <K extends keyof Model>(k: K, v: Model[K]) =>
    setValue((p) => ({ ...p, [k]: v }));
  const updateRoute = (id: string, patch: Partial<ModelRoute>) =>
    setValue((p) => ({
      ...p,
      routes: p.routes.map((r) => (r.id === id ? { ...r, ...patch } : r)),
    }));
  const channel = channels.find((c) => c.id === value.channelId);
  const enabledRoutes = value.routes.filter((r) => r.enabled);
  const totalWeight = enabledRoutes.reduce(
    (n, r) =>
      n + (Number.isSafeInteger(r.weight) && r.weight > 0 ? r.weight : 0),
    0,
  );
  const save = () => {
    setError("");
    if (
      !value.name.trim() ||
      !channel ||
      !value.protocols.length ||
      value.protocols.some((p) => !channel.protocols.includes(p))
    ) {
      setError("请填写对外模型名、选择一个渠道及该渠道支持的协议。");
      return;
    }
    if (!value.routes.length || !enabledRoutes.length) {
      setError("至少需要一条启用的目标模型路由。");
      setTab("routes");
      return;
    }
    if (value.routes.some((r) => !r.target.trim())) {
      setError("请填写每条路由的下游目标模型名称。");
      setTab("routes");
      return;
    }
    if (
      new Set(value.routes.map((r) => r.target.trim())).size !==
      value.routes.length
    ) {
      setError("同一对外模型下，目标模型名称不能重复；请调整权重控制比例。");
      setTab("routes");
      return;
    }
    if (
      value.routingStrategy === "weighted" &&
      value.routes.some((r) => !Number.isSafeInteger(r.weight) || r.weight < 1)
    ) {
      setError("路由权重必须为正整数；如需排除目标，请关闭该路由。");
      setTab("routes");
      return;
    }
    if (
      ["input", "output", "cacheRead", "cacheWrite", "callPrice"].some(
        (k) =>
          !Number.isFinite(value[k as keyof Model] as number) ||
          Number(value[k as keyof Model]) < 0,
      )
    ) {
      setError("对外报价必须为非负数。");
      setTab("pricing");
      return;
    }
    onSave({
      ...value,
      name: value.name.trim(),
      routes: value.routes.map((r) => ({
        ...r,
        target: r.target.trim(),
        weight:
          value.routingStrategy === "roundRobin" &&
          (!Number.isSafeInteger(r.weight) || r.weight < 1)
            ? 1
            : r.weight,
      })),
    });
  };
  return (
    <Modal
      title={model ? "编辑模型与报价" : "新增模型映射"}
      subtitle="一个对外模型绑定一个渠道，在渠道内的多个目标模型之间分配请求。"
      onClose={onClose}
      wide
    >
      <div className="modal-body model-editor">
        {error && <Notice tone="error">{error}</Notice>}
        <div className="model-identity form-grid">
          <Field label="对外模型名称">
            <input
              value={value.name}
              onChange={(e) => change("name", e.target.value)}
              placeholder="例如：qwen3-max"
            />
          </Field>
          <Field label="绑定渠道" hint="所有目标模型均来自此渠道。">
            <select
              value={value.channelId}
              onChange={(e) => {
                const next = channels.find((c) => c.id === e.target.value)!;
                const keep = value.protocols.filter((p) =>
                  next.protocols.includes(p),
                );
                setValue((p) => ({
                  ...p,
                  channelId: next.id,
                  protocols: keep.length ? keep : next.protocols.slice(0, 1),
                }));
              }}
            >
              {channels.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </Field>
        </div>
        <div className="field">
          <span className="field-label">对外协议</span>
          <div className="protocol-checks">
            {(channel?.protocols || []).map((p) => (
              <label key={p}>
                <input
                  type="checkbox"
                  checked={value.protocols.includes(p)}
                  onChange={(e) =>
                    change(
                      "protocols",
                      e.target.checked
                        ? [...value.protocols, p]
                        : value.protocols.filter((x) => x !== p),
                    )
                  }
                />
                {p}
              </label>
            ))}
          </div>
        </div>
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { id: "routes", label: "下游模型路由", count: value.routes.length },
            { id: "pricing", label: "统一对外报价" },
          ]}
        />
        {tab === "routes" ? (
          <div className="model-tab-content">
            <div
              className="routing-strategies"
              role="group"
              aria-label="目标模型调度策略"
            >
              <button
                className={
                  value.routingStrategy === "roundRobin" ? "selected" : ""
                }
                aria-pressed={value.routingStrategy === "roundRobin"}
                onClick={() => change("routingStrategy", "roundRobin")}
              >
                <RefreshCw size={18} />
                <span>
                  <strong>轮询</strong>
                  <small>启用的目标模型依次接收请求</small>
                </span>
                <span className="strategy-radio" />
              </button>
              <button
                className={
                  value.routingStrategy === "weighted" ? "selected" : ""
                }
                aria-pressed={value.routingStrategy === "weighted"}
                onClick={() => change("routingStrategy", "weighted")}
              >
                <SlidersHorizontal size={18} />
                <span>
                  <strong>按权重</strong>
                  <small>按比例分配，权重越高请求越多</small>
                </span>
                <span className="strategy-radio" />
              </button>
            </div>
            <div className="route-list-heading">
              <div>
                <h3>渠道内目标模型</h3>
                <p>
                  {enabledRoutes.length} 条启用 · {value.routes.length} 条配置
                </p>
              </div>
              <Button
                icon={Plus}
                onClick={() =>
                  change("routes", [
                    ...value.routes,
                    {
                      id: `route-${uid()}`,
                      target: "",
                      enabled: true,
                      weight: 1,
                    },
                  ])
                }
              >
                添加目标模型
              </Button>
            </div>
            <div className="model-route-list">
              {value.routes.map((r, i) => (
                <section
                  className={`model-route-card ${r.enabled ? "" : "disabled"}`}
                  key={r.id}
                  aria-label={`目标模型 ${i + 1}`}
                >
                  <div className="route-card-head">
                    <span className="route-number">{i + 1}</span>
                    <strong>目标模型 {i + 1}</strong>
                    <span className="route-share">
                      {!r.enabled
                        ? "不参与路由"
                        : value.routingStrategy === "weighted"
                          ? `目标占比 ${totalWeight ? ((r.weight / totalWeight) * 100).toFixed(1) : "0.0"}%`
                          : "均等轮询"}
                    </span>
                    <Toggle
                      checked={r.enabled}
                      onChange={(v) => updateRoute(r.id, { enabled: v })}
                      label={`启用目标模型 ${i + 1}`}
                    />
                    <IconButton
                      icon={Trash2}
                      label={`删除目标模型 ${i + 1}`}
                      disabled={value.routes.length <= 1}
                      onClick={() =>
                        change(
                          "routes",
                          value.routes.filter((x) => x.id !== r.id),
                        )
                      }
                    />
                  </div>
                  <div
                    className={`route-fields ${value.routingStrategy === "weighted" ? "weighted" : ""}`}
                  >
                    <Field label={`目标模型 ${i + 1} 名称`}>
                      <input
                        value={r.target}
                        onChange={(e) =>
                          updateRoute(r.id, { target: e.target.value })
                        }
                        placeholder="下游实际接受的模型名"
                      />
                    </Field>
                    {value.routingStrategy === "weighted" && (
                      <Field label={`目标模型 ${i + 1} 权重`}>
                        <input
                          type="number"
                          min="1"
                          step="1"
                          value={r.weight}
                          onChange={(e) =>
                            updateRoute(r.id, {
                              weight: Number(e.target.value),
                            })
                          }
                        />
                      </Field>
                    )}
                  </div>
                </section>
              ))}
            </div>
            <div className="route-preview-toggle">
              <span>先选目标模型，再从此渠道的 Key 池轮询取 Key。</span>
              <Button icon={Play} onClick={() => setShowPreview((p) => !p)}>
                {showPreview ? "收起分配预览" : "模拟请求分配"}
              </Button>
            </div>
            {showPreview && (
              <RoutePreview
                model={value}
                channels={channels}
                keys={keys}
                states={states}
              />
            )}
            <Notice>
              模型路由和 Key 池是两层调度。明确欠费时停用当前
              Key，在选定目标模型下换 Key；Responses 连续会话固定原目标模型与原
              Key。此处修改保存草稿，发布后生效。
            </Notice>
          </div>
        ) : (
          <div className="model-tab-content">
            <div className="unified-price-note">
              <Layers3 size={18} />
              <div>
                <strong>一个对外模型，一份统一报价</strong>
                <p>
                  直接设置本模型对上游的报价，所有下游目标共用这份报价，不随路由结果改变。
                </p>
              </div>
            </div>
            <Field label="计价方式">
              <select
                value={value.billing}
                onChange={(e) =>
                  change("billing", e.target.value as Model["billing"])
                }
              >
                <option value="token">按 Token 计价</option>
                <option value="call">按次计价</option>
              </select>
            </Field>
            {value.billing === "token" ? (
              <div className="form-grid">
                {(
                  [
                    { k: "input", label: "输入报价" },
                    { k: "output", label: "输出报价" },
                    { k: "cacheRead", label: "缓存读取" },
                    { k: "cacheWrite", label: "缓存写入" },
                  ] as const
                ).map((f) => (
                  <Field key={f.k} label={`${f.label}（USD / 百万 Token）`}>
                    <input
                      type="number"
                      min="0"
                      step="0.01"
                      value={value[f.k]}
                      onChange={(e) => change(f.k, Number(e.target.value))}
                    />
                  </Field>
                ))}
              </div>
            ) : (
              <Field label="对外报价（USD / 次）">
                <input
                  type="number"
                  min="0"
                  step="0.001"
                  value={value.callPrice}
                  onChange={(e) => change("callPrice", Number(e.target.value))}
                />
              </Field>
            )}
            <Notice>
              批量定价和报价同步都针对对外模型；多个下游目标不会生成重复的对外模型或多份报价。
            </Notice>
          </div>
        )}
      </div>
      <div className="modal-footer">
        <span>
          <GitBranch size={13} /> 保存为配置草稿
        </span>
        <Button onClick={onClose}>取消</Button>
        <Button variant="primary" onClick={save}>
          保存草稿
        </Button>
      </div>
    </Modal>
  );
}

function IpImportModal({
  channel,
  onClose,
  onSave,
}: {
  channel: Channel;
  onClose: () => void;
  onSave: (ips: string[]) => void;
}) {
  const [text, setText] = useState(""),
    [error, setError] = useState("");
  const ips = [...new Set(text.split(/[\s,，]+/).filter(Boolean))];
  const validIp = (s: string) => {
    if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s))
      return s.split(".").every((n) => +n <= 255 && String(+n) === n);
    try {
      return s.includes(":") && new URL(`http://[${s}]/`).hostname.length > 2;
    } catch {
      return false;
    }
  };
  return (
    <Modal title="导入固定 IP" subtitle={channel.name} onClose={onClose}>
      <div className="modal-body">
        {error && <Notice tone="error">{error}</Notice>}
        <Field
          label="上传 IP 文本文件"
          hint="每行一个地址，最多 256 KiB；也可直接在下方粘贴。"
        >
          <input
            type="file"
            accept=".txt,text/plain"
            onChange={async (e) => {
              const file = e.target.files?.[0];
              if (!file) return;
              if (file.size > 256 * 1024) {
                setError("文件不能超过 256 KiB。");
                return;
              }
              try {
                setText(await file.text());
                setError("");
              } catch {
                setError("文件读取失败，请重新选择或直接粘贴地址。");
              }
            }}
          />
        </Field>
        <Field
          label="IP 地址列表"
          hint="支持 IPv4 / IPv6。每行一个地址，或使用空格、逗号分隔。"
        >
          <textarea
            rows={8}
            className="mono"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={"198.51.100.90\n198.51.100.91\n198.51.100.92"}
          />
        </Field>
        <div className="import-count">
          已有 {channel.ips.length} 个地址 · 本次识别 {ips.length} 个不同地址
        </div>
        <Notice>
          保留已有绑定。开启 IP 替换的渠道会给尚未绑定的 Key
          自动分配空闲地址。添加后请在渠道编辑中保存草稿，再统一发布。
        </Notice>
      </div>
      <div className="modal-footer">
        <Button onClick={onClose}>取消</Button>
        <Button
          variant="primary"
          disabled={!ips.length}
          onClick={() => {
            if (ips.some((ip) => !validIp(ip))) {
              setError("存在无效的 IP 地址，请检查后重新导入。");
              return;
            }
            onSave(ips);
          }}
        >
          添加到当前渠道
        </Button>
      </div>
    </Modal>
  );
}
function EndpointModal({
  config,
  version,
  onClose,
}: {
  config: Config;
  version: number;
  onClose: () => void;
}) {
  const [tab, setTab] = useState("models"),
    [copied, setCopied] = useState(false);
  const body =
    tab === "models"
      ? {
          object: "list",
          data: config.models.map((m) => ({
            id: m.name,
            object: "model",
            created: 1795660800,
            owned_by: "prismgate",
          })),
        }
      : {
          success: true,
          data: config.models.map((m) => ({
            model_name: m.name,
            quota_type: m.billing === "call" ? 1 : 0,
            model_ratio: m.input / 2,
            completion_ratio: m.input ? m.output / m.input : 0,
            cache_ratio: m.input ? m.cacheRead / m.input : 0,
            model_price: m.callPrice,
            enable_groups: ["default"],
          })),
        };
  return (
    <Modal
      title="同步接口预览"
      subtitle={`展示已发布配置 v${version}，草稿不会出现在这里。`}
      onClose={onClose}
      wide
    >
      <div className="modal-body">
        <Notice>
          这是接口格式演示，当前原型不提供真实 API 服务。silvermoon
          的最终字段以接口联调为准。
        </Notice>
        <Tabs
          value={tab}
          onChange={(v) => {
            setTab(v);
            setCopied(false);
          }}
          items={[
            { id: "models", label: "GET /v1/models" },
            { id: "pricing", label: "GET /api/pricing" },
          ]}
        />
        <div className="log-code endpoint-code">
          <div>
            <span>HTTP 200 · application/json</span>
            <button
              onClick={async () => {
                await copyText(JSON.stringify(body, null, 2));
                setCopied(true);
              }}
            >
              <Copy size={13} />
              {copied ? "已复制" : "复制 JSON"}
            </button>
          </div>
          <pre>{JSON.stringify(body, null, 2)}</pre>
        </div>
      </div>
      <div className="modal-footer">
        <Badge tone="green">当前发布版本 v{version}</Badge>
        <Button onClick={onClose}>完成</Button>
      </div>
    </Modal>
  );
}
function HelpModal({ onClose }: { onClose: () => void }) {
  return (
    <Modal
      title="欢迎使用 PrismGate 原型"
      subtitle="用真实的操作路径，对齐我们的网关设计。"
      onClose={onClose}
    >
      <div className="modal-body">
        <div className="help-step">
          <span>01</span>
          <div>
            <h3>先看运行情况</h3>
            <p>概览中的渠道、Key 池和最近请求都可以点击深入。</p>
          </div>
        </div>
        <div className="help-step">
          <span>02</span>
          <div>
            <h3>试试欠费停用与恢复</h3>
            <p>在 Key 详情中模拟欠费，再点击“充值后启用”。状态立即改变。</p>
          </div>
        </div>
        <div className="help-step">
          <span>03</span>
          <div>
            <h3>编辑并发布配置</h3>
            <p>
              修改渠道、错误消息、价格或 IP 列表，再到“草稿与发布”统一生效。
            </p>
          </div>
        </div>
        <Notice>
          所有指标、域名、IP 和 Key
          均为模拟数据。页面不连接真实网关或数据库，输入内容仅保留在内存中，刷新即重置。
        </Notice>
      </div>
      <div className="modal-footer">
        <Button variant="primary" onClick={onClose}>
          开始体验
          <ArrowRight size={15} />
        </Button>
      </div>
    </Modal>
  );
}
function LoginModal({
  onClose,
  onLogin,
}: {
  onClose: () => void;
  onLogin: () => void;
}) {
  const [key, setKey] = useState("");
  return (
    <Modal
      title="管理员登录"
      subtitle="独立管理员 Key，无需创建用户账号。"
      onClose={onClose}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (key.trim()) onLogin();
        }}
      >
        <div className="modal-body">
          <div className="login-symbol">
            <ShieldCheck size={30} />
          </div>
          <Field label="管理员 Key">
            <input
              type="password"
              autoComplete="off"
              value={key}
              onChange={(e) => setKey(e.target.value)}
              placeholder="输入任意演示内容"
            />
          </Field>
          <Notice>
            模拟登录，仅验证页面流程。不会请求服务器，不会保存输入内容。
          </Notice>
        </div>
        <div className="modal-footer">
          <Button type="button" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" variant="primary" disabled={!key.trim()}>
            进入控制台
          </Button>
        </div>
      </form>
    </Modal>
  );
}
function ResourceBar({
  label,
  value,
  percent,
}: {
  label: string;
  value: string;
  percent: number;
}) {
  return (
    <div className="resource-bar">
      <div>
        <span>{label}</span>
        <strong>{value}</strong>
      </div>
      <div className="resource-track">
        <i style={{ width: `${percent}%` }} />
      </div>
    </div>
  );
}
async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const t = document.createElement("textarea");
    t.value = text;
    t.style.position = "fixed";
    t.style.opacity = "0";
    document.body.append(t);
    t.select();
    document.execCommand("copy");
    t.remove();
  }
}
createRoot(document.getElementById("root")!).render(<App />);
