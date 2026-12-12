# 系统设置保存带价格来源渠道的错误规则修复

用户在系统设置新增欠费规则并保存时报“JSON 字段或格式无效”。原因是settings将Channel读取对象剔除少数字段后整体展开，包含pricing_source，而ChannelWrite不接收此字段，严格解析在规则校验前返回400。本轮基线 `.dev/private/settings-error-save/baseline`，只审 `changes.diff`，保留此前工作树改动。

修复仅位于正式前端settings保存逻辑：用生成契约ChannelWrite显式构造允许写入的字段，不提交pricing_source、id、route_identity_id、请求头/IP读取数据；网络配置按原服务端省略保留语义维护。保留必要渠道基本信息、调度/超时、欠费规则、最终规则与欠费响应覆盖。共享保存逻辑同时修复欠费识别和最终错误消息；未放松后端严格JSON、修改识别/重试/CAS或添加迁移。

验收：带import/remote来源的渠道均可从系统设置新增第8条可信业务码规则并保存/重读；最终错误规则及欠费消息亦可独立保存/重读；完整来源对象（含请求头secret_ref/名称）、已导入快照、渠道其他字段、请求头/IP绑定与Key配置保持相等；无来源原流程、409/网络失败输入保留不回归。用真实管理API和正式浏览器验证，不用模拟成功替代持久化。

正式前端及内嵌Go已构建（dev-535edd0-settings-error-save），diff空白检查成功。新增import用例在修复前真实复现400及原文错误，工件 `.dev/private/settings-error-save/before-fix`；修复后7/7浏览器测试通过，无跳过，工件 `ui`：新增import/remote两项、可信码独立识别一项、集中错误处理四项。新增两项每项分别保存欠费规则与最终错误消息两次，检查请求字段、API持久化/重新打开及全量无关配置和快照相等；来源使用测试请求头和一条已绑定IP的Key。既有四项含390px截图、冲突/失败、模态焦点和在途结果保护。无后端业务代码变更，不重复执行无关Go全量测试。

独立验收：gpt-6-luna/medium，一次，仅审本轮差异、契约、服务端省略保留语义和证据，结论接受，无实质待修复项；未重复执行测试，无可靠usage不估算费用。

预览已更新至 `dev-535edd0-settings-error-save`，沿用 `prismgate-dev-prismgate-1` 及用户现有转发入口。更新前备份 `.dev/private/batch-display-deploy/backup-20261211-212027`，业务库归档目录验证152项，配置/数据和旧镜像回退标签保留。部署前后完整draft相等，revision32、6渠道、46模型、43报价。

实际预览选择用户已有价格来源的渠道，分别从欠费识别和最终错误消息触发本地保存，浏览器在网络发送前拦截两份PATCH，不把测试修改提交服务端。捕获的实际请求均不含pricing_source/只读/网络/IP字段，并用真实后端domain.DecodeStrict反序列化为ChannelWrite及欠费规则编译验证通过。实际持久化和重读由前述隔离服务的真实API测试证明；此处不把拦截请求当作实际业务保存。1440/390px无页面溢出/页面错误，未发出其他业务写请求，完整draft与备份一致；healthz/readyz/admin均200。工件 `.dev/private/settings-error-save/live-verification.json`、`live-quota/messages-1440/390.png`、私有捕获请求及validate-capture.go。保留用户原标签页的未保存输入，没有强制刷新；用户Windows显示未代为实测。

源码、构建、独立验收和预览更新完成，本轮未提交/推送，使用已有依赖与固定镜像，无新增资源下载或代理调整。
