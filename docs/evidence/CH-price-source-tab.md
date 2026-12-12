# 渠道价格来源页签交付证据

范围：`docs/design/2026-12-11/channel-price-source-tab.md`。相对本轮开始前工作树的私有基线：`.dev/private/channel-pricing-tab/baseline`，仅本轮差异：同目录 `changes.diff`。

实现：来源独立弹窗移入渠道设置，保留独立保存/解析/快照；来源保存不关闭抽屉、不提交基本配置；页签切换保留输入，关闭确认，版本冲突保留输入。列表“挂载模型”“批量映射定价”及三个无图标按钮已落实。新建和非NewAPI来源提示，390px横向页签及表格单行。

主线程测试：正式前端和嵌入服务构建；专用页签浏览器4项通过，缓存来源展示2项通过。首次来源回归的2项失败为测试选择器错误（把现有strong当heading），已改为渠道卡片筛选并重跑；不作为产品通过证据。

回归：来源 Cookie / JSON 快照与独立正式价2项、新建渠道Key1项、同名挂载1项、渠道统一抽屉及并发保护3项、配置删除3项均通过；加专用页签4项及缓存来源2项，共16个不同浏览器用例通过。原删除回归仍等待旧版“模型保存自动关闭”，已改用现有保存提示及显式关闭助手，保留持久结果断言；来源卡片选择器已修复。最终来源及页签重跑6项通过位于 `.dev/private/channel-pricing-tab/json-guard`；JSON清空/空白边界定向1项通过位于 `json-clear`。其他回归重跑证据位于 `.dev/private/channel-pricing-tab/regression-fixed`，其他通过工件位于 `ui` 与 `regression`。`git diff --check`通过。

独立验收使用 gpt-6.1-sol/high，首次审查发现仅编辑JSON的关闭保护遗漏，主线程补充文本未导入标记与针对性用例；来源配置保存不清除该标记，成功保存快照后才清除。增量复验结论：接受，无剩余可执行问题；首次审查一次，随后围绕同一JSON输入保护问题做定向复验，未重复全量审查，不编造Token或金额。

预览已更新：`prismgate-dev-prismgate-1`，版本 `dev-535edd0-channel-pricing-tab`。更新前备份位于 `.dev/private/batch-display-deploy/backup-20261211-151819`，业务PostgreSQL自定义格式备份已用pg_restore目录校验（152项），旧镜像保留回退标签。更新前后完整draft相等：revision 28、5渠道、40模型、37价格，未写业务配置。

更新后真实预览只读浏览器核验：列表文案及图标、6页签顺序、来源持久字段、切换保留、1440/390px布局、关闭与页面无错误均通过；healthz/readyz/admin均200，容器healthy。工件与记录为 `.dev/private/channel-pricing-tab/live-verification.json`、`live-channel-actions.png`、`live-source-1440.png`、`live-source-390.png`。浏览器检查首次因检查脚本未转换容器中的备份路径失败，修复路径后重跑通过，未发生业务写入。用户原Codex预览标签页入口沿用；本机验证不等同于用户Windows浏览器实测。

源码已完成，本轮未提交或推送。构建使用已缓存固定镜像及现有依赖，未切换代理，无待解决网络问题。
