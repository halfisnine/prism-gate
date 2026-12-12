# ER-field-spacing：系统设置错误处理表单间距

2026-12-12，北京时间。用户指出渠道最终错误消息中的“欠费最终失败消息”标签与下拉框贴在一起。

- 根因：原有选择框样式仅匹配 `.settings-content > label > select`，嵌套在渠道/全局内容中的标签未获得布局间距。
- 修改 `settings.tsx`：渠道欠费响应方式与全局欠费渠道类型使用同一行内字段类，文字包在span；自定义消息使用纵向字段类。`styles.css` 仅作用于系统设置：文字与选择框gap12px，上下margin12/18px；自定义消息gap8px，最大640px。窄屏自动换成纵向排列，完整选项保留。
- 不修改状态/提交对象、保存流程、错误识别或规则执行；其他页面不受这组样式影响。
- AC：1440/1920同排文字及选择框居中且间距12px；390下允许控件另起一行但不贴文字、不产生页面溢出；消息框标签间距8px、下方规则工具栏留出间距；原导入/远程来源保存兼容性通过。
- 正式前端及随后内嵌Go构建通过，版本 `dev-535edd0-settings-spacing`；原有 `settings-error-source-save.spec.ts` 两项浏览器测试通过，覆盖三种响应方式中的自定义消息保存/重读、规则与价格来源保留，工件 `.dev/private/settings-field-spacing/ui/`。
- 无新增测试文件或依赖，访问使用本机工具及缓存，无代理切换或额外下载。本轮差异 `.dev/private/settings-field-spacing/task.diff`。

- 独立验收：`accept_overview_compact`，`gpt-6-luna/medium`，本轮1次增量，接受且无待修复项；未重跑程序，无可靠usage不估算费用。
- 更新前备份PostgreSQL、配置/数据并保留旧镜像，索引 `.dev/private/settings-field-spacing/backup-path`。现有预览 `prismgate-dev-prismgate-1` 更新至 `dev-535edd0-settings-spacing`，端口仍4181→8080。
- 真实只读浏览器1440/1920/390检查通过：两种行内字段标签与select间距均12px，桌面居中同行；390px渠道响应方式自动纵排且垂直间距12px；自定义消息间距8px，下方工具栏留白≥18px；无页面横向溢出、浏览器异常或配置写请求。
- 完整配置更新前后相同：revision48、6渠道/46模型/43报价；之前最近动态默认6条及挂载关闭保护修复随构建保留。
- 真实工件 `.dev/private/settings-field-spacing/live-verification.json` 及 `live-settings-{1440,1920,390}.png`，主线程已检查桌面和手机截图。虚拟机真实页面/就绪验证通过；用户家里Windows仍沿用现有标签页，未代执行客户端刷新。
- 源码未提交、未推送；预览交付完成。
