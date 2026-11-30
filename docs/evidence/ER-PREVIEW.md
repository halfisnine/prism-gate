# ER-PREVIEW 现有预览更新

2026-11-30，用户明确授权。代码分支codex/multi-channel-ui，部署源码b3186b8；功能ER-001～003已顺序独立验收，本项仅验收部署增量。

## 构建与部署

1. `npm --prefix web run build`正式前端构建通过；固定`.dev/run go run ./cmd/contracts -check`通过，再编译内嵌前端Go服务，版本error-processing-b3186b8。
2. 沿用前次部署的增量运行镜像方式：基于原prismgate:ui-model015-cb6829c只替换/app/prismgate并更新版本标签，生成prismgate:error-processing-b3186b8。容器内二进制sha256与本次构建一致，非仅替换源码。
3. 使用根compose.yaml、相同project/service更新同名容器prismgate-preview-prismgate-1。端口仍为127.0.0.1:4181→8080，原配置目录只读挂载和data目录读写挂载、用户10001及资源限制保留。没有compose down -v或初始化/恢复数据库操作。
4. 替换前停止服务并保留完整配置/数据副本于项目私有preview-error-processing/backup，不输出凭证。原镜像保留供回退。更新前后13张关键业务表行数和完整内容摘要一致，包括原始草稿、历史配置版本、active指针、Key秘密/状态、IP、路由身份、会话关联、业务审计等；配置文件及master.key摘要一致。浏览器验证后再核对仍一致，不保存草稿、不启停Key。业务schema6为读取迁移，未重写旧配置原文。

## 实际预览验证

- 容器running/healthy，内置healthcheck退出0；HTTP /healthz及/readyz均200。
- 实际管理API运行版本为error-processing-b3186b8。
- 实际4181预览浏览器9项通过：版本；全局最终消息入口；内置欠费编辑器简化；普通原始条件/高级分类；现有渠道双分区及规则保留；默认样本欠费命中；非欠费不命中；390px无溢出；无配置/状态写入及浏览器异常。
- 仅用实际预览管理员凭证在程序内登录，未打印/提交凭证。所有测试编辑取消，允许的POST仅为无副作用规则预览/模板/分配ID。
- 本聊天调用Codex打开原地址`http://127.0.0.1:4181/admin/`，返回queued，threadId为当前聊天01a22b81-cfb1-74b3-9e60-eacf76fa190a。服务地址未变，原映射可继续刷新；已请求应用打开同一地址，不能把queued说成用户已看到新标签。

公开统计[preview-update.json](artifacts/error-processing/preview-update.json)；原始校验值、备份、浏览器脚本/截图/日志仅存在`.dev/private/preview-error-processing/`，不提交业务数据。

## 验收

gpt-6-luna/medium完成1次聚焦部署验收，结论建议接受、无阻塞问题，最小上下文，不重复此前478后端/46浏览器的功能验收，无代理陪跑测试。无可靠usage/账单不报告Token或金额。

验收代理仅检查证据与部署/页面检查脚本逻辑，未重跑或查看私有业务校验文件。容器healthy/二进制一致及浏览器后数据指纹由主线程直接检查并记录。文档收尾提交不改变部署源码b3186b8；未推送。
