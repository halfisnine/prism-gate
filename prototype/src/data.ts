import { defaultRules, type ErrorRule } from "./error-rules";
export type Page =
  | "overview"
  | "channels"
  | "keys"
  | "models"
  | "logs"
  | "releases"
  | "settings"
  | "runtime";
export type Protocol = "OpenAI" | "Responses" | "Messages" | "Gemini";
export type Channel = {
  id: string;
  name: string;
  adapter: string;
  baseUrl: string;
  enabled: boolean;
  protocols: Protocol[];
  ipRewrite: boolean;
  ips: string[];
  headers: { name: string; value: string }[];
  removeHeaders?: string[];
  attemptMode: "inherit" | "limited" | "all";
  maxAttempts: number;
  totalTimeout: number;
  errorRules?: ErrorRule[];
  errorMode: "inherit" | "custom" | "off";
  errorMessage: string;
};
export type PoolKey = {
  id: string;
  channelId: string;
  name: string;
  token: string;
  ip: string;
  created: string;
};
export type KeyState = {
  enabled: boolean;
  reason: string;
  disabledAt: string;
  revision: number;
};
export type ModelRoute = {
  id: string;
  target: string;
  enabled: boolean;
  weight: number;
};
export type Model = {
  id: string;
  name: string;
  channelId: string;
  routes: ModelRoute[];
  routingStrategy: "roundRobin" | "weighted";
  protocols: Protocol[];
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
  billing: "token" | "call";
  callPrice: number;
};
export type Settings = {
  attemptMode: "limited" | "all";
  maxAttempts: number;
  totalTimeout: number;
  connectTimeout: number;
  firstTimeout: number;
  idleTimeout: number;
  errorRules: ErrorRule[];
};
export type Config = {
  channels: Channel[];
  keys: PoolKey[];
  models: Model[];
  settings: Settings;
};
export type RequestLog = {
  id: string;
  time: string;
  model: string;
  protocol: Protocol;
  channelId: string;
  keyId: string;
  routeId: string;
  targetModel: string;
  attempts: number;
  result: "success" | "error";
  duration: string;
  first: string;
  tokens: string;
  detail: string;
  upstream: string;
  errorKind?: "quota" | "other";
  switched: boolean;
};
export type Audit = {
  time: string;
  title: string;
  detail: string;
  kind: "config" | "runtime" | "release";
};

export const channelColors = ["#3f9c7a", "#7995d4", "#b58ad2", "#dba56b"];
export const baseConfig: Config = {
  channels: [
    {
      id: "ch-01",
      name: "北辰 · OpenAI 主通道",
      adapter: "NewAPI",
      baseUrl: "https://api.beichen.example",
      enabled: true,
      protocols: ["OpenAI", "Responses"],
      ipRewrite: true,
      ips: Array.from({ length: 12 }, (_, i) => `198.51.100.${21 + i}`),
      headers: [{ name: "User-Agent", value: "PrismGate/1.0" }],
      attemptMode: "inherit",
      maxAttempts: 3,
      totalTimeout: 900,
      errorMode: "inherit",
      errorMessage: "",
    },
    {
      id: "ch-02",
      name: "星河 · Claude 专线",
      adapter: "Sub2API",
      baseUrl: "https://claude.xinghe.example",
      enabled: true,
      protocols: ["Messages", "Responses"],
      ipRewrite: true,
      ips: Array.from({ length: 8 }, (_, i) => `203.0.113.${41 + i}`),
      headers: [{ name: "anthropic-version", value: "2023-06-01" }],
      attemptMode: "limited",
      maxAttempts: 5,
      totalTimeout: 1200,
      errorMode: "inherit",
      errorMessage: "",
    },
    {
      id: "ch-03",
      name: "远山 · Gemini 通道",
      adapter: "NewAPI",
      baseUrl: "https://gemini.yuanshan.example",
      enabled: true,
      protocols: ["Gemini", "OpenAI"],
      ipRewrite: false,
      ips: [],
      headers: [],
      attemptMode: "all",
      maxAttempts: 3,
      totalTimeout: 900,
      errorMode: "inherit",
      errorMessage: "",
    },
    {
      id: "ch-04",
      name: "南风 · 备用通道",
      adapter: "NewAPI",
      baseUrl: "https://api.nanfeng.example",
      enabled: true,
      protocols: ["OpenAI", "Messages"],
      ipRewrite: true,
      ips: ["192.0.2.81"],
      headers: [],
      attemptMode: "inherit",
      maxAttempts: 3,
      totalTimeout: 900,
      errorMode: "inherit",
      errorMessage: "",
    },
  ],
  keys: [],
  models: [
    {
      id: "m1",
      channelId: "ch-01",
      name: "gpt-4o",
      routingStrategy: "weighted",
      routes: [
        {
          id: "m1-r1",
          target: "gpt-4o-2024-08-06",
          enabled: true,
          weight: 3,
        },
        {
          id: "m1-r2",
          target: "gpt-4o-latest",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["OpenAI", "Responses"],
      input: 2.5,
      output: 10,
      cacheRead: 1.25,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m2",
      channelId: "ch-01",
      name: "gpt-4o-mini",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m2-r1",
          target: "gpt-4o-mini",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["OpenAI"],
      input: 0.15,
      output: 0.6,
      cacheRead: 0.075,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m3",
      channelId: "ch-01",
      name: "gpt-4.1",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m3-r1",
          target: "gpt-4.1",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["OpenAI", "Responses"],
      input: 2,
      output: 8,
      cacheRead: 0.5,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m4",
      channelId: "ch-02",
      name: "claude-sonnet-4-5",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m4-r1",
          target: "claude-sonnet-4-5-20250929",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["Messages", "Responses"],
      input: 3,
      output: 15,
      cacheRead: 0.3,
      cacheWrite: 3.75,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m5",
      channelId: "ch-02",
      name: "claude-opus-4-5",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m5-r1",
          target: "claude-opus-4-5-20251101",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["Messages"],
      input: 5,
      output: 25,
      cacheRead: 0.5,
      cacheWrite: 6.25,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m6",
      channelId: "ch-02",
      name: "claude-haiku-4-5",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m6-r1",
          target: "claude-haiku-4-5-20251001",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["Messages"],
      input: 1,
      output: 5,
      cacheRead: 0.1,
      cacheWrite: 1.25,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m7",
      channelId: "ch-03",
      name: "gemini-2.5-pro",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m7-r1",
          target: "gemini-2.5-pro",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["Gemini", "OpenAI"],
      input: 1.25,
      output: 10,
      cacheRead: 0.125,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m8",
      channelId: "ch-03",
      name: "gemini-2.5-flash",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m8-r1",
          target: "gemini-2.5-flash",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["Gemini", "OpenAI"],
      input: 0.3,
      output: 2.5,
      cacheRead: 0.03,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m9",
      channelId: "ch-04",
      name: "deepseek-v3.2",
      routingStrategy: "roundRobin",
      routes: [
        {
          id: "m9-r1",
          target: "deepseek-v3.2",
          enabled: true,
          weight: 1,
        },
      ],
      protocols: ["OpenAI"],
      input: 0.28,
      output: 0.42,
      cacheRead: 0.028,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
    {
      id: "m10",
      channelId: "ch-04",
      name: "qwen3-max",
      routingStrategy: "weighted",
      routes: [
        {
          id: "m10-r1",
          target: "qwen3-max",
          enabled: true,
          weight: 3,
        },
        {
          id: "m10-r2",
          target: "qwen3-max-2025-09-23",
          enabled: true,
          weight: 1,
        },
        {
          id: "m10-r3",
          target: "qwen3-max-latest",
          enabled: true,
          weight: 2,
        },
      ],
      protocols: ["OpenAI"],
      input: 1.2,
      output: 6,
      cacheRead: 0.24,
      cacheWrite: 0,
      billing: "token",
      callPrice: 0,
    },
  ],
  settings: {
    attemptMode: "limited",
    maxAttempts: 3,
    totalTimeout: 900,
    connectTimeout: 5,
    firstTimeout: 180,
    idleTimeout: 120,
    errorRules: structuredClone(defaultRules),
  },
};
const counts = [10, 6, 5, 3];
baseConfig.channels.forEach((c, ci) => {
  for (let i = 0; i < counts[ci]; i++)
    baseConfig.keys.push({
      id: `key-${ci + 1}-${i + 1}`,
      channelId: c.id,
      name: `${["beichen", "xinghe", "yuanshan", "nanfeng"][ci]}-${String(i + 1).padStart(2, "0")}`,
      token: `sk-demo-only-${ci + 1}-${String(i + 1).padStart(2, "0")}-not-a-real-key`,
      ip: c.ipRewrite ? c.ips[i] || "" : "",
      created: "2026-11-24 10:32",
    });
});
export function initialStates(): Record<string, KeyState> {
  return Object.fromEntries(
    baseConfig.keys.map((k) => [
      k.id,
      {
        enabled: !["key-1-3", "key-1-8", "key-2-4"].includes(k.id),
        reason:
          k.id === "key-2-4"
            ? "预扣额度不足：余额 $0.12，所需 $0.50"
            : "insufficient_user_quota · 账户余额不足",
        disabledAt: "今天 14:26:38",
        revision: 4,
      },
    ]),
  );
}
export const seedLogs: RequestLog[] = [
  {
    id: "req_a8f24c7e",
    time: "14:32:48",
    model: "claude-sonnet-4-5",
    protocol: "Messages",
    channelId: "ch-02",
    keyId: "key-2-2",
    routeId: "m4-r1",
    targetModel: "claude-sonnet-4-5-20250929",
    attempts: 1,
    result: "success",
    duration: "2.34 s",
    first: "628 ms",
    tokens: "2,406 / 586",
    detail: "",
    upstream: "upstream-a",
    switched: false,
  },
  {
    id: "req_b9c51d20",
    time: "14:32:46",
    model: "gpt-4o",
    protocol: "OpenAI",
    channelId: "ch-01",
    keyId: "key-1-4",
    routeId: "m1-r1",
    targetModel: "gpt-4o-2024-08-06",
    attempts: 2,
    result: "success",
    duration: "1.86 s",
    first: "412 ms",
    tokens: "1,820 / 342",
    detail: "第一次尝试明确欠费，已停用 Key 并切换成功。",
    upstream: "upstream-b",
    switched: true,
  },
  {
    id: "req_c12e8f43",
    time: "14:32:42",
    model: "gemini-2.5-pro",
    protocol: "Gemini",
    channelId: "ch-03",
    keyId: "key-3-1",
    routeId: "m7-r1",
    targetModel: "gemini-2.5-pro",
    attempts: 1,
    result: "success",
    duration: "3.12 s",
    first: "846 ms",
    tokens: "3,124 / 924",
    detail: "",
    upstream: "upstream-a",
    switched: false,
  },
  {
    id: "req_d6a31b92",
    time: "14:32:39",
    model: "gpt-4.1",
    protocol: "Responses",
    channelId: "ch-01",
    keyId: "key-1-2",
    routeId: "m3-r1",
    targetModel: "gpt-4.1",
    attempts: 1,
    result: "success",
    duration: "1.42 s",
    first: "386 ms",
    tokens: "984 / 256",
    detail: "",
    upstream: "upstream-a",
    switched: false,
  },
  {
    id: "req_e38b9c15",
    time: "14:32:35",
    model: "claude-opus-4-5",
    protocol: "Messages",
    channelId: "ch-02",
    keyId: "key-2-4",
    routeId: "m5-r1",
    targetModel: "claude-opus-4-5-20251101",
    attempts: 3,
    result: "error",
    duration: "0.92 s",
    first: "—",
    tokens: "—",
    detail: "余额不足，当前余额 $0.12，本次预扣需要 $0.50",
    upstream: "upstream-b",
    switched: false,
  },
  {
    id: "req_f72d0a68",
    time: "14:32:31",
    model: "deepseek-v3.2",
    protocol: "OpenAI",
    channelId: "ch-04",
    keyId: "key-4-1",
    routeId: "m9-r1",
    targetModel: "deepseek-v3.2",
    attempts: 1,
    result: "success",
    duration: "1.08 s",
    first: "264 ms",
    tokens: "1,240 / 368",
    detail: "",
    upstream: "upstream-b",
    switched: false,
  },
  {
    id: "req_limit_demo",
    time: "14:32:29",
    model: "gpt-4o",
    protocol: "OpenAI",
    channelId: "ch-01",
    keyId: "key-1-1",
    routeId: "m1-r1",
    targetModel: "gpt-4o-2024-08-06",
    attempts: 1,
    result: "error",
    duration: "0.24 s",
    first: "—",
    tokens: "—",
    detail: "当前模型请求频率超限",
    errorKind: "other",
    upstream: "upstream-a",
    switched: false,
  },
  {
    id: "req_g4a92b10",
    time: "14:32:28",
    model: "gpt-4o-mini",
    protocol: "OpenAI",
    channelId: "ch-01",
    keyId: "key-1-5",
    routeId: "m2-r1",
    targetModel: "gpt-4o-mini",
    attempts: 1,
    result: "success",
    duration: "0.76 s",
    first: "218 ms",
    tokens: "642 / 188",
    detail: "",
    upstream: "upstream-a",
    switched: false,
  },
];
export const seedAudits: Audit[] = [
  {
    time: "14:26",
    title: "Key 因预扣额度不足自动停用",
    detail: "xinghe-04 · 原 IP 绑定已保留",
    kind: "runtime",
  },
  {
    time: "13:48",
    title: "配置版本 v12 已发布",
    detail: "新增 Gemini 通道与 2 个模型映射",
    kind: "release",
  },
  {
    time: "11:32",
    title: "批量导入 10 个 Key",
    detail: "北辰 · 自动分配固定 IP",
    kind: "config",
  },
];
export const clone = <T>(value: T): T => structuredClone(value);
export const formatPrice = (value: number) =>
  value.toLocaleString("en-US", { maximumFractionDigits: 5 });
export const protocolNames: Protocol[] = [
  "OpenAI",
  "Responses",
  "Messages",
  "Gemini",
];
