# Sub2API 价格来源接入验证

日期：2026-12-14。源码为当前 `codex/pricing-workflow-simplification` 工作树，本项未单独提交。

## 已完成的程序验证

- `go test ./internal/adapter ./internal/domain ./internal/store ./internal/httpapi -count=1`：四包通过。新增解析测试覆盖单位换算、专属倍率、零价、缺项、范围、科学计数、复杂计费拒绝、分组ID/唯一名称/歧义、显式模型倍率回落、重复模型和响应格式。
- 新增真实管理API用例覆盖Sub2API候选只读测试、在线获取、JSON内容导入、加密头不外泄、快照、参考计算、CAS冲突和切换回NewAPI后旧快照失效。使用隔离SQLite；本项没有声称对外真实推理或新增PostgreSQL双进程验收。
- `go vet` 上述四包通过；正式前端类型检查与构建通过；契约已重新生成。
- 正式浏览器：新增Sub2API用例与 `reference-pricing.spec.ts` 两个NewAPI回归，共3项通过。验证分组列表与选择、每百万Token/按次金额、复杂行提示、来源保存与快照不改报价、JSON导入不发外网请求、1440px/390px表格单行。工件位于忽略目录 `.dev/private/sub2api-pricing/browser-results/`。

## 真实公开接口验证

虚拟机直连获取，不使用代理、不登录、不使用推理Key。来源为网站公开页面实际调用的 `/api/v1/model-plaza`，并核对公开上游源码的模型广场处理逻辑。

| 网站 | 获取结果 | 当前固定价格能力的解析结果 |
| --- | --- | --- |
| BingShanShan | 成功，21个分组 | 157条模型分组记录中24条固定价格可用，其余明确需手动定价 |
| 爱坤API | 成功，6个分组 | 82条记录均涉及复杂维度或缺少必要价，不会冒充固定价格同步成功 |
| ApiPros | 接口返回404，未开启模型广场 | 当前无法在线获取，不尝试管理接口或绕过登录 |

BingShanShan分组48、`MiniMax-M3.1-Flash`：原输入每Token `0.000001`、输出 `0.000004`、缓存读 `0.0000001`，分组倍率0.15；在人工配置换算及页面系数均为1时，解析为每百万输入0.15、输出0.6、缓存读0.015、缓存写明确0。该断言验证解析口径，不表示该分组或推理Key已实际拨测成功，也不自动认定用户充值汇率为1。

原始公开响应及聚合结果保存在 `.dev/private/sub2api-pricing/`；无用户认证信息进入提交文档。

## 交付状态

独立验收通过：使用1个 `gpt-6.1-sol / high` 验收代理进行聚焦初审与增量复核；初审发现的稳定分组ID及类型往返旧快照问题已修复，源码/测试无剩余阻塞。没有可靠账单数据，不报告Token或金额。

增量回归：完整store/httpapi再次通过（7.281s/35.776s）；最终正式浏览器3项通过（16.5s），新增覆盖唯一分组名称规范为ID后保存、导入切回在线必须重新发请求、404明确报未开放模型广场。最终类型检查/构建、契约检查、OpenAPI解析及差异空白检查通过。

预览已备份并更新：`prismgate-dev-prismgate-1`，服务版本 `dev-0eb3ca4-sub2api-pricing-dirty-114223`。项目数据库备份及回退镜像记录在忽略目录 `.dev/private/sub2api-pricing/backup-20261214-193915/`。更新前后revision79、3渠道、5模型、4报价完全一致；`healthz`/`readyz`均200。虚拟机内正式浏览器检查现有渠道设置及价格Tab可打开、Sub2API类型可选、无脚本错误、无管理写入；结果见 `.dev/private/sub2api-pricing/preview-verification.json`。本轮未重新实测Windows端的已有转发入口。

现有业务渠道类型、认证、换算与正式报价未自动修改；源码尚未提交或推送。
