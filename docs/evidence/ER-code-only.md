# 可信欠费业务码独立识别证据

设计/AC：`docs/design/2026-12-11/quota-code-only.md`。本轮基线 `.dev/private/quota-code-only/baseline`，仅本轮差异 `changes.diff`；此前工作树改动保留，不纳入本轮验收。

实现允许至少一个有效业务错误码与空消息组合。消息空时跳过消息匹配和正则编译；非空消息继续沿用长度/正则限制及AND，空消息和捕获组组合返回422。无业务码又无消息返回missing_evidence，禁止仅HTTP状态配置。界面说明、规则摘要、禁用无效消息选项、清空消息时移除捕获组及中文错误同步。默认规则和已有业务配置不自动改写。缺订阅、结构化完整JSON和证据大小边界保留，原Key CAS/重试和最终错误改写未改。

验证：正式web构建、内嵌Go构建（版本dev-535edd0-quota-code-only）、生成契约check成功，diff空白检查通过。直接运行domain/adapter/gateway/httpapi四个受影响包；最终按包/测试名去重605个测试及子测试通过，9个既有PostgreSQL场景未提供专用测试DSN而跳过，不记通过，详见 `.dev/private/quota-code-only/go-summary.json`。首次新增API测试错误地混用旧草稿revision与live版本而失败，已更正为f.live读取并定向重跑通过，其他失败为0。工件 `go-tests.jsonl`、`go-recheck-final.jsonl`。新增覆盖空/变化消息、错码/大小写精确/错状态/关闭、消息AND、原正则/捕获组、仅HTTP拒绝、无消息码拒绝、畸形/超界/缺订阅保护；gateway扩展真实模拟下游HTTP，命中可信码后仅当前Key停用并换Key，目标/配置身份不变、重新生成认证/IP。

正式浏览器共9个不同用例最终通过（首轮8通过、新用例中fixture默认IP头与表单默认值不同导致整对象相等失败，补齐测试创建时的规范默认头，定向重跑1/1通过，保留完整字段比较）。新增隔离服务用例涵盖仅HTTP暂存422、含捕获组正则清空消息、控件禁用、1440/390无页面溢出截图、纯预览不改完整draft、空/变化消息命中与错码/错状态不命中、真实保存重读、无关渠道字段相等、消息AND及取消不写入。原8例覆盖预置/关闭无后门、规则校验、409与网络失败保留、最终错误消息、集中入口和嵌套弹窗/在途结果隔离。工件 `.dev/private/quota-code-only/ui`、`ui-recheck`。

独立验收：gpt-6.1-sol/high，一次聚焦检查自动停用风险，结论接受，无实质待修复项。代理核对本轮diff、设计/证据、规则编译/适配器/界面上下文、两份Go事件工件去重结果及1440/390截图；未重复执行测试，无可靠usage不估算Token费用。

预览已更新至 `dev-535edd0-quota-code-only`，容器 `prismgate-dev-prismgate-1` running/healthy。首次备份后检测到用户更新配置，部署前重新备份至 `.dev/private/batch-display-deploy/backup-20261211-210104`（PostgreSQL归档目录152项，配置/数据和回退镜像保留）；更新前后完整draft相等，revision32、6渠道、46模型、43报价。

真实预览在系统设置的欠费识别中只暂存一条本地测试规则并执行纯预览，未保存配置、未调用服务商、不实际启停Key。空消息和变化消息的可靠码样本命中，错码和错状态不命中；规则编辑说明与禁用选项1440/390验证通过。完整draft与部署备份一致、业务写请求0、页面错误0，healthz/readyz/admin均200。工件 `.dev/private/quota-code-only/live-verification.json`、`live-code-only-1440/390.png`。沿用现有Codex映射入口，用户Windows端显示未代为实测。

源码、构建、独立验收和预览更新已完成；本轮未提交/推送，复用现有依赖及固定镜像，无新增资源下载或代理调整。
