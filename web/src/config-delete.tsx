import { useRef, useState } from "react";
import { Trash2 } from "lucide-react";
import { ApiError, send } from "./api";
import type { Draft } from "./contracts";
import { modelBindings } from "./model-bindings";
import { Modal } from "./ui";

type Entity = { kind: "channel" | "model"; id: string; name: string };

export function ConfigDeleteModal({ entity, draft, revision, credential, onClose, onDeleted, onError }: {
  entity: Entity;
  draft: Draft;
  revision: number;
  credential: string;
  onClose: () => void;
  onDeleted: (next: Draft) => void | Promise<void>;
  onError: (error: unknown) => void;
}) {
  // Capture the revision shown when confirmation opens; a background refresh
  // must never authorize a delete the administrator has not reviewed.
  const expectedRevision = useRef(revision);
  const pending = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const models = entity.kind === "channel"
    ? draft.config.models.filter(m => modelBindings(m).some(b => b.channel_id === entity.id)) : [];
  const keys = entity.kind === "channel" ? draft.config.keys.filter(k => k.channel_id === entity.id) : [];

  const label = entity.kind === "channel" ? "渠道" : "模型与报价";
  const close = () => { if (!pending.current) onClose(); };
  async function remove() {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError("");
    try {
      const next = await send<Draft>(`${entity.kind === "channel" ? "channels" : "models"}/${entity.id}`, credential, "DELETE", {
        draft_revision: expectedRevision.current,
      });
      await onDeleted(next);
    } catch (e) {
      setError(e instanceof ApiError && e.status === 409
        ? "生效配置已变化，本次未删除。请关闭弹窗并刷新列表，核对后重试。"
        : e instanceof Error ? e.message : "删除失败，请稍后重试。");
      onError(e);
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }
  return <Modal title={`删除${label}`} onClose={close} className="config-delete-dialog">
    <div className="dialog-body">
      <p>确认删除{label} <strong className="delete-entity-name">{entity.name}</strong>？</p>
      {entity.kind === "model" && <p>将同时移除该对外模型的渠道与目标关联，以及对应报价；渠道和 Key 保留。删除立即生效，新请求将无法再使用该模型。</p>}
      {entity.kind === "channel" && <div className="delete-references">
        <p>确认后一次移除渠道、关联目标，以及该渠道的 {keys.length} 个 Key，无需再逐个解绑。</p>
        {!!models.length && <><p>受影响模型（{models.length}）：</p><ul>{models.map(m => <li key={m.id}>{m.public_name} — {modelBindings(m).length === 1 ? "保留为未关联渠道，暂不可调用" : "移除此渠道，保留其他关联"}</li>)}</ul></>}
        <p>保留模型的名称、定价和公共配置。这些 Key 将从当前 Key 池中移除。</p>
      </div>}
      <p className="hint">历史配置及请求日志继续保留。已有 Responses 续接固定原模型、渠道和 Key；删除可能使续接不可用，不能自动切换。</p>
      {error && <p className="error" role="alert">{error}</p>}
    </div>
    <div className="dialog-footer">
      <button className="button" disabled={busy} onClick={close}>取消</button>
      <button className="button danger" disabled={busy} onClick={() => void remove()}><Trash2 size={14}/>{busy ? "删除中…" : "确认删除"}</button>
    </div>
  </Modal>;
}
