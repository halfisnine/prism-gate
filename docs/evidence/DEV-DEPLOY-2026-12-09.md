# 2026-12-09 本机 PostgreSQL 部署验证

以下为首次部署时的验证记录；后续源码交付和运行更新见[本机部署说明](../LOCAL-DEVELOPMENT.md)及专项记录。

## 部署对象

- 源码基线：`8d847442fd97303e4b23465b97c563097b0e96ed`，另含允许管理员 6–512 字节凭据的本地修改；上游接入 Key 保持 32–512 字节。未提交、未推送该修改。
- 本地运行镜像：`prismgate:dev`，镜像 ID `sha256:f5d00f71765ad80fdbe9fefdb9b5d09244b8ae3bac00695ee54566c365aab64e`；程序版本 `8d84744-local-admin`。不同于此前 GitHub 发布工件。
- Compose 项目 `prismgate-dev`，容器 `prismgate-dev-prismgate-1`，根配置与 `deploy/compose.shared-dev.yaml` 合并；本次启动复用已构建镜像，未拉取或重建镜像。
- 共享 PostgreSQL 17.11，账号 `dev`，新建数据库 `prismgate`；库创建前已确认不存在，不变更其他业务库。配置/日志分别使用 `prismgate_config`、`prismgate_logs` schema。
- 使用已有 external 网络 `dev-shared`，数据库入口 `dev-postgres:5432`。未接入 Redis；共享数据库分配已登记 `/opt/dev-services/connections.json`。
- 宿主机回环 `127.0.0.1:4181` 映射容器 `8080`；非 root、只读根文件系统、持久化私有配置与主密钥，重启策略 `unless-stopped`。
- 配置、DSN、主密钥及 Compose 环境文件均放在 `.dev/private/deployment/`，验证已被 Git 忽略；凭据文件 0600，配置/数据目录 0700，容器文件属主 10001。

## 已执行检查

- 固定 Node 22.23.4、Go 1.26.10 Docker 构建通过，包括正式前端构建、模块完整性与契约检查、内嵌后端编译。
- `internal/bootstrap` 全部测试通过；新增管理员/上游凭据长度与非法值用例含 9 个子测试。
- `TestCredentialBoundariesAndConflicts` 的 16 个鉴权/参数边界子测试通过；原有 `TestAuthenticatedChatEntryUsesPublishedConfiguration`、`TestAuthenticatedChatQuotaRetryUsesRealStateAndPublishedSupplement` 通过。
- 最终运行容器显示 `healthy`；`/healthz`、`/readyz`、`/admin/` 均 HTTP 200，HTML 引用的两项 JS/CSS 资源均可读取。
- 使用用户指定的管理员凭据调用实际 `/api/admin/live/session` 返回 200；匿名、错误凭据及上游 Key 调用该接口返回 401；管理员凭据不能用于 `/v1/models`。
- `/api/admin/live/runtime` 确认 `database=postgres`、`mode=cluster`、`identity_matches=true`；配置、渠道、模型与概览接口均返回 200。
- 使用 `dev` 账号对 `prismgate` 执行只读 SQL：确认数据库/账号、18 个配置表、10 个日志表，以及应用名为 `prismgate` 的实际数据库连接。
- 仅重启应用容器后，再次确认管理员登录、健康和管理页正常；活动配置版本与加密主密钥保持一致。
- `git diff --check` 通过。

## 独立验收与范围

按项目验收规则使用 `gpt-6-luna/medium`，代理 `accept_admin_deployment`，1 次最小上下文调用，限定源码、鉴权及部署配置审查接受，未发现可行动问题。运行验证由主线程直接执行；未要求代理重复运行测试。无可靠账单，不估算 Token 或费用。

本次已验证虚拟机服务。应用浏览器打开工具返回 queued，未据此确认 Work 端口转发或 Windows 浏览器可达；Windows 可通过公司本地 SSH 或家里云中转 SSH 建立本地转发。尚未执行真实服务商调用或完整浏览器交互测试，当前新库无业务渠道配置。本轮不声称 GitHub 已构建或发布这次本地修改。

构建复用本地 Node/Go 镜像，Go 依赖采用国内镜像源；未使用代理或变更共享服务配置。
