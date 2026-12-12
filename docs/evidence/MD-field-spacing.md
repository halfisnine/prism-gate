# 模型发现设置字段间距

2026-12-12，基于535edd0当前工作树的小幅增量；仅修改模型发现设置字段的标记及样式，保留其他未提交工作。

字段新增专用类及文字span，grid gap8px，上方margin12px；数字框width160px/max-width100%，标题/文字/输入框不再紧贴。输入值和保存逻辑保持。

现有 `model-discovery-picker.spec.ts` 增加942/1440/390px几何与截图检查，继续验证0分钟拒绝、5分钟保存及重读、缓存过期失败保留与失效等原行为。

正式前端及内嵌Go构建通过（前端既有bundle体积提醒保留）；`model-discovery-picker.spec.ts` 共2项浏览器回归通过，942/1440/390px截图和几何检查通过，主线程已检查942及390截图。

独立验收：复用 `accept_channel_close_guard`，gpt-6-luna/medium，1轮最小上下文验收接受实现，未重跑程序；无可靠Token或账单数据。

预览更新完成，版本 `dev-535edd0-discovery-field-spacing`，健康检查通过。更新前备份 `.dev/private/batch-display-deploy/backup-20261212-191944`；部署前后及实际页面只读检查后完整配置一致，revision48、6渠道/46模型/43报价。实际942/1440/390px分别测得标题下间距12px、文字/输入框间距8px、框宽160px，无页面横向溢出、无管理写请求、无浏览器异常。Windows客户端未代测，沿用原已使用预览标签页刷新。

工件目录 `.dev/private/discovery-field-spacing/` 包含task.diff、ui截图、live-verification.json及preview-discovery-field.png。依赖及镜像使用本地缓存，未额外下载或切换代理。源码未提交/未推送。
