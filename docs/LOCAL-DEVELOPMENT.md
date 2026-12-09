# 本机共享 PostgreSQL 部署

2026-12-09 本机部署使用共享开发 PostgreSQL 17.11，数据库为 `prismgate`，日常账号为 `dev`。应用通过已有 Docker 网络 `dev-shared` 访问 `dev-postgres:5432`，不依赖 Redis。

私有启动配置、数据库 DSN、两份随机上游接入 Key 和数据目录位于 `.dev/private/deployment/`，不提交。管理员凭据由用户指定，程序允许 6–512 字节；初始化命令仍默认生成随机长凭据。PostgreSQL 的加密主密钥位于私有数据目录，必须随数据库一起备份和保留。

启动及状态检查使用根 Compose 与共享网络覆盖文件：

```bash
docker compose --project-name prismgate-dev \
  --env-file .dev/private/deployment/compose.env \
  -f compose.yaml -f deploy/compose.shared-dev.yaml \
  up -d --no-build --wait

docker compose --project-name prismgate-dev \
  --env-file .dev/private/deployment/compose.env \
  -f compose.yaml -f deploy/compose.shared-dev.yaml ps
```

当前镜像为 `prismgate:dev`，程序版本 `8d84744-audit-names`，含管理员短凭据、请求日志历史实体名称、审计历史名称与紧凑布局的本地源码修改；对应 GitHub 发布镜像尚未包含这些修改。宿主机发布为 `127.0.0.1:4181`，容器内监听 `:8080`。浏览器访问需建立到该端口的 Work 或 SSH 转发；只读健康检查为 `/healthz`、`/readyz`，后台入口为 `/admin/`。

共享数据库分配登记于 `/opt/dev-services/connections.json`。项目维护不得停止共享 PostgreSQL/Redis、删除共享卷或重置其他项目的数据。应用配置和 DSN 仅挂载本项目私有文件，不挂载共享凭据目录。

## 本地演示数据

2026-12-09 按用户要求，通过正式管理 API 添加 4 个 `【测试】` 渠道、8 个 `demo-` 模型和 8 个测试 Key，其中 1 个渠道、1 个 Key 停用，5 个模型定价、3 个未定价。模拟响应和报价仅供界面体验，无真实服务商含义。

额外容器 `prismgate-demo-prismgate-demo-provider-1` 在 `dev-shared` 网络内提供固定模拟响应，未发布宿主机端口，使用已有镜像和 `unless-stopped`。配置及辅助脚本位于 `.dev/private/demo/`，模拟凭据不具备真实服务商权限。

已通过网关生成 38 条业务请求和 4 条模型拨测日志，覆盖四种协议、4 条流式请求、4 条故障切换成功记录、1 条超过 3 秒的慢请求及预期失败。新增前的数据库转储和加密主密钥保存在 `.dev/private/demo/backup/`；这些私有文件不提交。后续清理应按演示渠道和模型 ID 处理，不清空整个项目数据库，也不重置共享服务。
