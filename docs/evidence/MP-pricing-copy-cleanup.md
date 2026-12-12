# 定价文案与单位展示精简

范围与AC见 `docs/design/2026-12-11/pricing-copy-cleanup.md`。本轮前工作树私有基线 `.dev/private/pricing-copy-cleanup/baseline`，仅本轮diff为同目录 `changes.diff`。

实现：批量当前正式价使用统一四项价格组件，CNY展示为元，移除币种双写；按次正式价输入保留无障碍名称，去可见重复前缀。模型列表、行内编辑、定价标题/计费选项、路由预览同步精简。参与参考列只保留复选框，目标来源价标题和既有协议附注精简。输入/输出/缓存标签及未提供/0状态保留。保留旧美元真实单位及明确迁移机制，未改变金额、渠道换算、快照、保存或CAS。

前端和嵌入服务构建完成。浏览器回归24个不同用例已通过：批量映射6、缓存来源可见性2、模型定价工作台4、模型列表/编辑8、来源配置及换算2、视觉基线与目标拨测2。主轮23通过，路由预览1项仍断言旧“$2.5 / $10”显示；将断言同步为中文金额及单位后，定向重跑通过。验证包含按次无可见前缀、元单位只出现一次、Token四价保留、既有换算200比例下的精确结果、金额恢复/0与未提供/缓存开关、持久保存、409及失败输入保留、桌面及390px单行。工件位于 `.dev/private/pricing-copy-cleanup/ui` 与 `route-regression`，未增加逐字镜像实现的单元测试。

独立验收：gpt-6-luna/medium，一次，结论接受，无剩余可执行问题；审查仅本轮diff与必要截图，未重复跑测试或扩大重审。无可靠usage数据，不估算Token金额。

预览更新：`prismgate-dev-prismgate-1`，版本 `dev-535edd0-pricing-copy-cleanup`。更新前备份 `.dev/private/batch-display-deploy/backup-20261211-164112`；PostgreSQL备份目录校验152项、旧镜像保留回退标签。更新前完整draft核对通过，更新后与备份完全一致：revision 28、5渠道、40模型、37正式报价。

真实预览只读验证通过：按次当前正式价为金额+元/次、输入无可见按次前缀、Token四价及字段名保留、模型列表与定价标题/计费选项、1440/390px表格单行、页面无错误；healthz/readyz/admin均200，容器healthy。记录 `.dev/private/pricing-copy-cleanup/live-verification.json`，截图 `live-current-1440/390.png`、`live-input-1440/390.png`、`live-model-pricing.png`。复用用户原Codex预览标签页，本机验证不替代Windows端实测。

源码完成，本轮未提交或推送。使用现有依赖与固定镜像缓存构建，没有新增下载或代理调整，无未解决网络问题。
