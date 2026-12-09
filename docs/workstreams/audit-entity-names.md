# AUDIT-NAMES · 审计名称与紧凑记录

2026-12-09 用户反馈审计对象使用实体 ID、操作类型使用代码，按钮与记录留白过大。

## 验收范围

- 审计表与概览最近动态统一使用中文操作类型及对象名称，覆盖渠道、Key、模型/报价、配置、系统设置、集群及资源维护。
- 新审计在原事务中保存 `entity_name`，改名记录使用修改后的名称，删除记录保留删除前的名称；Key 启停在状态变更事务内保存当时的 Key 标签。
- 旧记录按明确历史版本补充，旧状态记录仅按此前记录的发布事件追溯版本；无可靠记录时标示缺失，不借用当前标签。新字段只扩展既有 JSON，不迁移表、不修改历史原值。
- 标题、按需读取说明与按钮同行；按钮28px，常规单行记录约32px；对象 ID、审计 ID、操作代码及详细版本置于默认折叠区。
- 保留按需读取、每页20条、更早分页、保留30天、错误反馈及手机表格滚动；不改变权限、CAS、事务回滚或共享服务。
- 测试 SQLite/隔离 PostgreSQL 的历史名称、状态事务与原子性；真实浏览器验证名称、折叠、分页及按钮/行高、手机无页面溢出。备份后更新当前运行服务并保留数据。

## 状态

本地实现、独立验收与现有运行服务更新完成，源码集中交付于功能分支 `codex/log-entity-names`，远端 CI 结果以实际 GitHub 运行记录为准。基线为 `8d847442fd97303e4b23465b97c563097b0e96ed` 加本工作树此前已交付修改。

- 固定 Node 22.23.4 / Go 1.26.10：正式前端类型检查、Vite 构建、生成契约校验及候选镜像构建通过。
- `TestAuditNamesSurviveRenameDeletionAndLegacyReads` 的 SQLite/PostgreSQL × 草稿/即时保存四组通过，涵盖变更前后名称、删除保留、即时 Key 名称、旧事件回溯，以及读补充不修改历史 JSON。PG 使用测试 fixture 新建并自动删除的隔离库。
- 既有草稿/审计失败回滚、审计分页/时间边界、SQLite/PostgreSQL 即时保存及未知提交测试通过；domain 全包通过；HTTP 的网络/IP原子审计、Key状态批量CAS/审计/重启和设置写入权限三项通过。
- Chromium `audit-names.spec.ts`、`zoperations.spec.ts` 共2项通过，覆盖中文对象、改名/删除后历史名称、技术代码折叠、分页、按钮和记录行高、390px手机无页面溢出、保留按需读取行为。
- 独立验收：`accept_audit_names`，`gpt-6.1-sol/high`，针对名称捕获及原事务边界的一次聚焦审查接受，未发现可行动问题；未重跑测试或重复全量审查，无可靠账单不估算 Token 或费用。
- 升级前 PostgreSQL、配置、DSN 和主密钥备份于忽略的 `.dev/private/audit-check/backup/`，原镜像保留为 `prismgate:before-audit-names`。
- 当前应用 `prismgate-dev-prismgate-1` 已更新为 `prismgate:dev`，程序版本 `8d84744-audit-names`，镜像 ID `sha256:3c5f0ab825b453a6a364e6ae87aec79c44f605ee79236124db6cc567a581f260`，状态 healthy。共享服务及监听地址未改动。
- 实际 PostgreSQL 的39条旧审计均解析到名称，除新增响应字段外原字段逐一核对一致；43条请求日志、业务配置与主密钥全部保持不变，无需重置或迁移数据。
- 真实运行服务桌面及手机浏览器检查通过：按钮实测28px，单行记录实测33px（包含边框），更早19条与最新20条分页正常，完整ID/操作代码可展开查看。

实际页面截图及验证结果位于忽略的 `.dev/private/audit-check/`：`live-audit-desktop.png`、`live-audit-mobile.png`、`live-verification.json`。本轮复用镜像、依赖与浏览器工具缓存；所需Go依赖使用国内镜像，无代理及共享基础服务配置变更。上述本地验证不代表GitHub CI已通过或Docker Hub已发布新镜像。
