# MP-close-guard：新建/挂载模型未编辑关闭误报

2026-12-12，北京时间。用户从渠道点击“挂载模型”，未编辑直接关闭却出现放弃未保存输入提示。

## 原因与修复

`ModelEditor` 的映射脏状态使用 `!row || mappingSignature !== mappingBaseline`，将尚未创建的模型直接视作已修改。改为只比较当前映射签名与初始/最近保存基线；新建状态继续由定价工作区独立的 `!model` 检查阻止未保存映射的定价写入。

范围：仅修正新建普通编辑器的关闭误报，已保存模型基线、真实编辑确认、定价脏状态及保存逻辑沿用。默认未编辑、切换定价页签或查看报错不算修改；名称/目标/定价有真实修改时提示，取消放弃保留输入，恢复原值后不提示。同名追加紧凑表单的既有关闭逻辑未在本轮改变。

## 程序验证

- 修复前在真实隔离服务中复现渠道入口点击X就出现原提示，新增浏览器断言明确失败。工件 `.dev/private/model-close-guard/before-fix/`。
- 修复后正式前端构建及随后内嵌Go构建通过，版本 `dev-535edd0-model-close-guard`，无新增依赖。构建保留既有大包体提示。
- `model-close-guard.spec.ts` 最终2项通过：渠道挂载与模型页新增；X/遮罩/Escape/取消、定价页签后关闭均不误报；未创建模型仍阻止保存定价；名称与目标修改确认、取消后保留输入、恢复原值清除脏状态；定价开关改动同样受保护；390px关闭；完整配置及revision不变。
- 相关既有浏览器6项通过：`model-append.spec.ts` 1项、`model-pricing-workbench.spec.ts` 4项、`optional-pricing.spec.ts` 1项，覆盖同名追加、新建映射后保存定价、已有模型保存基线及409输入保留等。
- 新用例修复后首轮仅在“所有POST都是配置写入”的测试断言失败：聚焦目标选择器使用POST发现模型，其他关闭断言已通过。按实际接口分类仅允许 `/discover-models` 这项读取操作，并继续核对完整配置不变，最终2项通过；未跳过关闭保护断言。
- 本轮源码最小diff `.dev/private/model-close-guard/task.diff`，新增测试 `web/tests/model-close-guard.spec.ts`；最终工件 `ui-final/`。工具及依赖均本机缓存，无代理切换或新增下载。

## 独立验收与预览

- 独立验收：复用 `accept_overview_compact`，`gpt-6-luna / medium`，本轮1次最小增量验收，结论接受、无缺陷；未重跑程序，未扩大到其他分支。无可靠usage，不估算Token或金额。
- 更新前完成PostgreSQL、配置/数据备份及旧镜像保留，索引 `.dev/private/model-close-guard/backup-path`。更新现有 `prismgate-dev-prismgate-1`，端口仍 `127.0.0.1:4181 → 8080`，版本 `dev-535edd0-model-close-guard`。
- 真实预览只读浏览器：现有6个渠道逐一挂载打开后点击X，误报0次；哈吉米渠道再验证取消/Escape/遮罩/仅切定价关闭均无误报。修改名称及定价开关各触发1次真实保护，取消后输入保留，改回初始值均可无提示关闭。1440/390px截图及操作通过，无浏览器异常、无配置写请求。
- 同时确认概览底部读取时间行及空容器已移除。完整业务配置更新前后相同：revision48、6渠道/46模型/43报价；保留已有数据。
- 真实工件 `.dev/private/model-close-guard/live-verification.json` 和 `live-unchanged-{1440,390}.png`，主线程已检查桌面截图。虚拟机页面及就绪验证通过；家里Windows客户端未代执行，用户沿用现有预览标签页刷新。
- 源码未提交/未推送；本轮修复及预览交付完成。
