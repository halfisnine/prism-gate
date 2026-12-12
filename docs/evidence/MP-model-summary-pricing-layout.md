# 渠道模型摘要与权重定价布局证据

设计：`docs/design/2026-12-11/model-summary-pricing-layout.md`；本轮基线与范围位于 `.dev/private/model-summary-pricing-layout/baseline`、`changes.diff`。此前交付的其他工作树修改不属于本轮范围。

渠道摘要默认只显示两个模型标签，长名称省略并提供完整名称/配置比例悬停提示；“展开 · 本页 N 个”明确沿用当前模型分页范围。数量按钮及原箭头同步展开/收起完整明细，展开区最高460px并单独滚动。长渠道地址单行省略并保留完整提示。权重定价两组参数使用标签与控件并排、窄屏整组换行，控件120×34px且内边距4×8px，未改计算及保存。

正式前端构建、内嵌Go构建和diff空白检查成功。最终浏览器回归7/7通过，工件 `.dev/private/model-summary-pricing-layout/ui-final`。新增用例通过真实管理API创建24个模型，验证1440px/390px下两个摘要、完整标题、头部限高、展开24项并滚动至末项、两入口同步收起、仅浏览后完整draft不变。定价回归验证两组标签与控件同排居中，以及控件可用高度足够容纳文本。Chromium原生select返回normal行高，测试以canvas实际字体高度测量，未忽略失败。既有保存/409/输入保留/重新定价提示/Token四项公式及目标拨测回归通过。

初轮两个失败已处理：新增测试fixture遗漏routing_strategy已补齐；控件高度测试错误地将normal行高转为NaN已改为实际字体测量。末次细化地址省略并等待移动导航动画结束后重跑全部7项通过。桌面及390px截图已生成，源码变更仅正式前端展示与相关测试/文档。

预览更新前备份 `.dev/private/batch-display-deploy/backup-20261211-202658`，业务库归档目录验证152项，保留配置/数据及旧镜像回退标签；revision28、5渠道、40模型、37报价。

独立验收：gpt-6-luna/medium，一次，结论接受；查阅仅本轮差异、设计、证据及桌面/390px截图，未重复运行测试。记录一个既有、非阻断的可访问性改进：原箭头展开后的名称仍为“展开模型渠道”，其aria-expanded与图标正确；新增数量入口亦正确同步展开状态。本轮未扩大范围修改原按钮命名。

预览已更新至 `dev-535edd0-model-summary-pricing-layout`，容器 `prismgate-dev-prismgate-1` running/healthy。更新前后完整draft相等，revision28、5渠道、40模型、37报价。真实预览只读验证了关联32个模型的渠道：桌面摘要头部74px、390px头部188px；展开区约459px，全部目标可滚动查看，两入口同步；定价标签同排、控件文本高度充足。无业务写请求、无页面错误，healthz/readyz/admin均200。工件 `.dev/private/model-summary-pricing-layout/live-verification.json`、`live-channel-1440/390.png`、`live-expanded-1440/390.png`、`live-pricing-controls-1440/390.png`。已请求在Codex重新打开原预览服务；用户Windows端显示未代为实测。

源码、构建及预览完成，本轮未提交或推送；使用已有镜像与依赖，无新增资源下载或代理调整。
