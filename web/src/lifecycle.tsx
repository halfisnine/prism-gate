import { useState } from "react";
import { get, send } from "./api";
import type {
  IPReservation,
  ResourceCollection,
  VersionLifetime,
} from "./contracts";

export function ResourceLifecycle({
  credential,
  revision,
  onRefresh,
}: {
  credential: string;
  revision: number;
  onRefresh: () => void;
}) {
  const [versions, setVersions] = useState<VersionLifetime[] | null>(null),
    [result, setResult] = useState<ResourceCollection | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function read(before?: number) {
    setBusy(true);
    setError("");
    try {
      const next = await get<VersionLifetime[]>(
        `resources/lifetimes${before ? `?before=${before}` : ""}`,
        credential,
      );
      setVersions(next);
    } catch (e) {
      setError(e instanceof Error ? e.message : "读取失败");
    } finally {
      setBusy(false);
    }
  }
  async function collect() {
    setBusy(true);
    setError("");
    try {
      const r = await send<ResourceCollection>(
        "resources/collect",
        credential,
        "POST",
        { draft_revision: revision },
      );
      setResult(r);
      await read();
      onRefresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : "回收失败");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card">
      <h2>旧资源保留与回收</h2>
      <p className="hint">
        按旧版本最大请求时长及60秒余量保留；草稿、活动版本、在途请求及未过期会话仍引用的资源继续保留。最近30个历史版本保留配置记录，已释放资源的版本不能回滚。不自动刷新。
      </p>
      <div className="table-pagination">
        <button className="button" disabled={busy} onClick={() => void read()}>
          查看版本保留
        </button>
        <button
          className="button"
          disabled={busy}
          onClick={() => void collect()}
        >
          回收已到期资源
        </button>
      </div>
      {error && (
        <div role="alert" className="error">
          {error}
        </div>
      )}
      {result && (
        <p role="status">
          本批：释放版本{result.versions_released}，删除旧版本
          {result.versions_deleted}，释放IP{result.ips_released}，回收秘密
          {result.secrets_released}。未满足条件的资源继续保留。
        </p>
      )}
      {versions && (
        <>
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>版本</th>
                  <th>最大请求秒数</th>
                  <th>保留至</th>
                  <th>资源状态</th>
                </tr>
              </thead>
              <tbody>
                {versions.map((v) => (
                  <tr key={v.version_id}>
                    <td>v{v.version_id}</td>
                    <td>{v.max_seconds}</td>
                    <td>
                      {v.retain_until
                        ? new Date(v.retain_until).toLocaleString("zh-CN")
                        : "活动版本"}
                    </td>
                    <td>{v.resources_released ? "资源已释放" : "保留中"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="table-pagination">
            <button
              className="button"
              disabled={busy}
              onClick={() => void read()}
            >
              最新版本
            </button>
            <button
              className="button"
              disabled={busy || versions.length < 50}
              onClick={() => void read(versions.at(-1)?.version_id)}
            >
              更早版本
            </button>
          </div>
        </>
      )}
    </section>
  );
}
export function KeyReservations({
  credential,
  keyID,
}: {
  credential: string;
  keyID: string;
}) {
  const [items, setItems] = useState<IPReservation[] | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function load() {
    setBusy(true);
    setError("");
    try {
      setItems(
        await get<IPReservation[]>(`keys/${keyID}/reservations`, credential),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "读取失败");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section>
      <h3>IP占用与旧版本保留</h3>
      <button className="button" disabled={busy} onClick={() => void load()}>
        查看IP保留
      </button>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {items && (
        <>
          <p className="hint">
            最多显示200个；释放时间是最早边界，还须解除其他引用并完成回收。
          </p>
          {items.length === 0 ? (
            <p>暂无保留的IP。</p>
          ) : (
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <th>IP</th>
                    <th>占用原因</th>
                    <th>最早释放时间</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((v) => (
                    <tr key={v.address}>
                      <td>{v.address}</td>
                      <td>{v.reason}</td>
                      <td>
                        {v.release_after
                          ? new Date(v.release_after).toLocaleString("zh-CN")
                          : "引用解除后确定"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  );
}
