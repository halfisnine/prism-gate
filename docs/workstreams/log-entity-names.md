# LOG-NAMES · 请求日志实体名称

2026-12-09 用户反馈请求排障详情大量展示渠道、Key、关联及路由 ID，影响管理员维护。

## 验收范围

- 列表、详情、时间线及所选尝试报文说明优先显示渠道和 Key 的可读名称，下游目标沿用实际名称；接入槽位显示接入 Key A/B 或管理员拨测。
- 请求 ID 保留为排障入口；其他完整实体 ID 放在默认折叠的技术标识里，选中尝试的身份也可展开查看。CSV 增加名称并保留稳定 ID。
- Key 筛选改为名称与渠道的下拉选择，支持当前页出现的已归档 Key。
- 新记录将名称写入既有日志 JSON；已有记录只按对应的不可变历史版本补充名称。改名、删除、缺失历史版本、草稿及未保存编辑均不得借用当前名称；缺失或未命名时明确提示。
- 单个解析器只保留最近一个版本的简化名称结构；读补充不修改原始日志，写入复制事件，不修改日志生产者的对象。不增加数据库表或迁移。
- 运行 SQLite、隔离 PostgreSQL、既有日志接口与浏览器验证，包含实体改名/删除后的名称、默认折叠与移动端无溢出。更新现有本机应用并保留配置、主密钥及数据库。

## 验证状态

本地实现、独立验收和现有应用更新完成；源码集中交付于功能分支 `codex/log-entity-names`，远端 CI 结果以实际 GitHub 运行记录为准。本轮基于 `8d847442fd97303e4b23465b97c563097b0e96ed`，同时保留此前管理员短凭据及共享 PostgreSQL 部署的本地修改。

- 固定 Node 22.23.4 / Go 1.26.10 的前端类型检查、Vite 构建、契约生成校验及运行镜像构建通过。
- `TestHistoricalLogNamesAndStoredLabels` 在 SQLite 和真实 PostgreSQL 隔离测试库均通过，覆盖旧记录读补充、请求/尝试名称持久化、当前改名不影响历史、版本清理、草稿/编辑/未知版本、未命名 Key，以及生产者对象不被改写。临时 PostgreSQL 测试库由 fixture 清理。
- 既有 `TestLogStoragePersistenceTransactionAndUncleanShutdown`、`TestLogOverviewSevenDayBoundedWindows`，以及 httpapi 的 `TestLogged|TestLog|TestManagement` 范围通过。
- Chromium 运行 `log-names.spec.ts`、`zlogs.spec.ts`、`zzzzzzobservability-reference.spec.ts` 共 4 项通过；独立验收补出 compact 概览行遗漏后修复，新用例增加概览 Key 名称断言并再次通过。桌面和 390px 手机验证了名称、实体改名/删除、技术 ID 折叠/展开和无横向溢出。
- 独立验收：`accept_log_names`，`gpt-6-luna/medium`，1 个代理、首次审查及 1 次增量复核；compact 遗漏关闭后接受。未重复全量审查，不估算 Token/费用。
- 更新前备份现有 PostgreSQL、配置、DSN 和主密钥到忽略的 `.dev/private/log-name-check/backup/`，保留原运行镜像标签 `prismgate:before-log-names`。
- 运行容器 `prismgate-dev-prismgate-1` 已更新为 `prismgate:dev`，程序版本 `8d84744-log-names`，镜像 ID `sha256:d9320a94d73f4eb942a65edcdb712e027bfb19457ac028742fec2658c3d407a9`，状态 healthy。端口、共享数据库和现有配置保持不变。
- 实际 PostgreSQL 旧 42 条日志逐字段核对保持原值，仅增加名称；所有请求及其尝试均能解析名称。4 渠道/8 模型/8 Key 和主密钥保持不变。另发起 1 条本地模拟请求，并用只读 SQL 确认新日志 JSON 实际保存了名称。
- 对用户截图中同一条请求 `6f006a86f784281b8a85f30240f86fed`，实际运行服务的桌面及手机浏览器验证通过；最终渠道显示 `【测试】主渠道 · 四协议`，Key 显示 `测试 primary Key 01`，主要内容不再展示实体 ID。

实际页面截图与机器验证结果在忽略的 `.dev/private/log-name-check/`：`live-request-names-desktop.png`、`live-request-names-mobile.png`、`live-verification.json`。浏览器测试容器使用国内 APT 镜像准备 Chromium/中文字体；应用构建复用缓存和国内 Go 源，未使用代理，也未更改共享服务配置。上述本地验证不代表 GitHub CI 已通过或 Docker Hub 已发布新镜像。
