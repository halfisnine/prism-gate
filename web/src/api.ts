export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}
export async function get<T>(path: string, key: string): Promise<T> {
  const response = await fetch(`/api/admin/${path}`, {
    headers: { Authorization: `Bearer ${key}` },
    credentials: "omit",
    cache: "no-store",
    signal: AbortSignal.timeout(10000),
  });
  const body = await response.json();
  if (!response.ok)
    throw new ApiError(
      response.status,
      body.error?.message || "请求失败，请稍后重试。",
    );
  return body.data as T;
}
export type Draft = {
  revision: number;
  base_version_id: number;
  config: {
    channels: unknown[];
    keys: unknown[];
    models: unknown[];
    prices: unknown[];
    settings: {
      attempt_policy: { mode: string; max_attempts: number };
      timeouts: {
        connect_seconds: number;
        first_response_seconds: number;
        stream_idle_seconds: number;
        total_seconds: number;
      };
    };
  };
};
export type Runtime = {
  version: string;
  go_version: string;
  mode: string;
  database: string;
  database_tls: boolean;
  uptime_seconds: number;
  heap_alloc_bytes: number;
  goroutines: number;
  active_version_id: number;
  sampled_at: string;
  admin_ready: boolean;
  inference_ready: boolean;
  max_request_duration_seconds: number;
};
export type Release = { id: number; created_at: string; note: string };
