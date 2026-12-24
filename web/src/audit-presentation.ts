import type { AuditAction } from "./contracts";

export const auditActions: Record<AuditAction, string> = {
  "admin.login": "管理员登录",
  "config.discard": "放弃草稿", "config.publish": "发布配置", "config.rollback": "恢复配置",
  "key.protection": "修改 Key 自动停用保护", "key.enable": "启用 Key", "key.disable": "停用 Key", "key.import": "导入 Key",
  "key.retire": "退役 Key", "key.update": "修改 Key", "ip.rebind": "重新分配 IP",
  "channel.create": "新增渠道", "channel.update": "修改渠道", "channel.delete": "删除渠道",
  "settings.update": "修改设置", "model.update": "保存模型", "price.update": "修改报价",
  "cluster.maintenance": "切换维护状态", "cluster.rotate": "轮换集群凭据", "resources.collect": "清理历史资源",
};

export function auditAction(action: string) {
  return auditActions[action as AuditAction] || "其他操作";
}

export function auditObject(item: { entity_name?: string; entity_id: string }) {
  if (item.entity_name) return item.entity_name;
  const system: Record<string, string> = { admin: "管理控制台", config: "业务配置", settings: "系统设置", cluster: "网关集群", resources: "历史配置资源", prices: "模型报价" };
  if (system[item.entity_id]) return system[item.entity_id];
  const kind = item.entity_id.startsWith("model_") ? "模型" : item.entity_id.startsWith("ch_") ? "渠道" : item.entity_id.startsWith("key_") ? "Key" : "对象";
  return `历史${kind}（名称未记录）`;
}
