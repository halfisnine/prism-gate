# RP-001 / RP-002 预览更新交付证据

2026-12-10（北京时间），分支codex/batch-reference-pricing。两项已按顺序完成开发、自测、独立验收，之后进行本次备份与更新。

## 源码和验证

- a638eb3：NewAPI价格来源、自定义请求头/浏览器UA、参考计算、手工人民币正式价及统一出口设置。
- 6a38dbb：批量普通文本替换映射、同名逐行追加/跳过、批量手工报价、并发与手动兜底修复。
- 最终源码`go test ./...`、`go vet ./...`及生成契约检查通过；Node22正式前端构建、Go固定工具链构建通过。
- 最终7项真实API浏览器组合回归全部通过（38.3秒）：批量映射、排除来源/当前规则/改名确认、同名追加、模型发现两项、可选定价、参考及手工正式价；包含桌面与390px。
- SQLite及共享PostgreSQL隔离随机测试库的事务回滚/并发校验通过，PostgreSQL -race通过；测试库清理，未借用业务表作写入测试。
- 两项独立验收各使用gpt-6.1-sol/high、1个代理2轮（初审及聚焦修复复核）；具体问题与关闭证据见RP-001、RP-002。无可靠usage，不报告Token数或费用。

## 备份与镜像

- 业务数据库仍为共享PostgreSQL中的prismgate，未更换账号、数据库或共享服务。
- 更新前备份目录（本地忽略、受保护）：`.dev/private/reference-pricing-deploy/backup-20261210-173418/`。包含一致性PostgreSQL自定义归档、配置与数据密钥文件；运行锁与Unix健康套接字不作为恢复数据。归档目录已用pg_restore --list验证。
- 保留旧镜像回退标签：`prismgate:before-reference-pricing-20261210-173418`。
- 正式前端先构建，再编译嵌入二进制，版本`dev-6a38dbb`；使用实际测试过的二进制及固定Go镜像中的CA构建开发运行镜像。未将私有配置或备份加入镜像上下文，未发布Docker Hub。
- 候选标签`prismgate:reference-pricing-candidate`；运行标签`prismgate:dev`；镜像ID/本机摘要`sha256:5716c53b6c0dd38f6259a8ebc73e3981cb1ad9620b8a7f50afc1de8fcfb2604b`。

## 更新后实际检查

- 仅重建`prismgate-dev-prismgate-1`，沿用根Compose与deploy/compose.shared-dev.yaml及私有配置。监听仍为虚拟机回环127.0.0.1:4181→8080。
- 容器healthy；/healthz及/readyz均200，容器内healthcheck命令通过；运行版本为dev-6a38dbb。
- 更新前后活动配置完整JSON相同，revision仍为13：4渠道、8模型、5报价；公开报价仍输出5条。未自动配置E、未迁移旧金额、未追加测试业务数据。
- 在虚拟机浏览器对实际4181服务完成管理员登录、渠道页、新价格来源弹窗/默认浏览器UA、批量文本替换弹窗、模型参考定价弹窗验证；无浏览器页面异常。只读打开和关闭，验证后配置与备份仍一致。
- 截图和机器验证JSON保存在`.dev/private/reference-pricing-deploy/`，未包含登录框凭据或回显认证值。
- 共享PostgreSQL、Redis、Silvermoon及演示provider均保持原运行状态，无重启、清库或卷删除。

## 客户端与证据边界

已请求Codex在原4181地址打开/复用预览，应用工具返回queued，不能称为Windows客户端已实测可达；可刷新原已建立的预览标签页。虚拟机服务与虚拟机浏览器均已实测，不把虚拟机localhost当成Windows浏览器localhost。

真实Silvermoon钱包扣费端到端尚未验证。正式人民币报价的出口E及各渠道D/U需管理员按真实单位设置并预览；不擅自采用7.3或更改现有价格。固定解析契约与金额算例不替代该外部证据。
