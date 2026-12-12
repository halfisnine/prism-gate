# 批量定价列宽收紧证据

设计与AC：`docs/design/2026-12-11/pricing-compact-widths.md`。本轮私有基线 `.dev/private/pricing-compact-widths/baseline`，仅本轮差异 `changes.diff`。

表格改为内容宽度，取消强制最小表宽及正式报价列最小宽度，权重56px、金额80px；保留全行不折行及长金额完整值。正式前端与嵌入服务已构建。8个不同浏览器回归用例通过：批量映射/定价6项、缓存价格可见性2项。主轮7通过，1项沿用旧“移动输入框宽度大于100px”断言失败，已同步为新72～88px范围并定向重跑通过；其余金额/状态断言保留。复用现有用例验证权重48～64px、金额72～88px、短来源列小于150px、按次报价列小于300px；同时验证长金额完整输入、筛选/重新选择保留、桌面与390px单行、四价、保存、恢复与409/失败保留。工件为 `.dev/private/pricing-compact-widths/ui` 和 `compact-regression`。

独立验收：gpt-6-luna/medium，一次，仅审本轮差异与桌面/390px截图，结论接受，无剩余可执行问题。未重复运行测试，无可靠usage数据不估算Token费用。

预览已更新至 `dev-535edd0-pricing-compact-widths`，容器 `prismgate-dev-prismgate-1`。更新前备份 `.dev/private/batch-display-deploy/backup-20261211-184156`，PostgreSQL备份目录校验152项，旧镜像保留回退标签。更新前后完整draft相等，revision 28、5渠道、40模型、37报价。

真实预览验证使用已有快照计算，不拉取下游、不保存业务配置。1440与390px实测一致：价格权重输入56px、金额输入80px，短来源价列约78px、按次正式报价列约220px。来源金额保持一致，数据行不折行、页面无错误，healthz/readyz/admin均200。工件与记录 `.dev/private/pricing-compact-widths/live-verification.json`、`live-compact-1440/390.png`、`live-quote-1440/390.png`。沿用用户Codex预览标签页，未代替用户Windows浏览器实测。

源码及预览完成，本轮未提交或推送。复用现有固定镜像与依赖缓存，无新增下载或代理调整，无未解决网络问题。
