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
  const blocked = models.length > 0 || keys.length > 0;
  const label = entity.kind === "channel" ? "渠道" : "模型与报价";
  const close = () => { if (!pending.current) onClose(); };
  async function remove() {
    if (blocked || pending.current) return;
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
      {entity.kind === "channel" && !blocked && <p>删除立即生效，渠道将从当前配置中移除。</p>}
      {blocked && <div className="delete-references" role="alert">
        <strong>此渠道仍有引用，暂时无法删除。</strong>
        {!!models.length && <><p>关联模型（{models.length}）：请先在模型编排中移除此渠道关联，或删除不再需要的模型。</p>
          <ul>{models.map(m => <li key={m.id}>{m.public_name}</li>)}</ul></>}
        {!!keys.length && <p>Key 池仍有 {keys.length} 个成员：请先在“配置与 Key 池”中退役这些 Key。关闭 Key 仍会保留成员关系。</p>}
      </div>}
      <p className="hint">历史配置及请求日志继续保留。已有 Responses 续接固定原模型、渠道和 Key；删除可能使续接不可用，不能自动切换。</p>
      {error && <p className="error" role="alert">{error}</p>}
    </div>
    <div className="dialog-footer">
      <button className="button" disabled={busy} onClick={close}>取消</button>
      <button className="button danger" disabled={busy || blocked} onClick={() => void remove()}><Trash2 size={14}/>{busy ? "删除中…" : "确认删除"}</button>
    </div>
  </Modal>;
}
