# 渠道 / Key 拨测模型选择（2026-12-15）

范围见[专项约定](../workstreams/probe-model-picker.md)。ProbeModal复用ModelTargetPicker，渠道测试、Key直接拨测及测试本次编辑统一支持下拉/搜索/手填。拨测入口展开时浏览完整渠道清单，输入后筛选；保留已有名称，不自动选值或发起拨测。沿用按渠道共享发现缓存，清单不构成当前Key可调用保证。拨测进行中锁定输入/箭头并关闭弹层；模型/协议/固定Key及candidate请求契约保持。

选择器增加可选disabled和browseAllOnOpen，默认映射入口行为保持。阻止选项点击在外层label上的默认激活，避免选择后再次展开。拨测表单选择器与协议选择框对齐，保持34px控件高度与原弹窗布局。

## 验证

- 新增4例正式浏览器真实隔离API/本地HTTP下游用例：渠道入口、Key直接入口、本次编辑入口的完整清单/输入搜索/鼠标与键盘选择/手填、请求模型名一致、busy锁定、缓存复用、1440/942/390布局；发现失败与空清单仍能手填拨测且刷新不覆盖输入。操作后生效配置保持。
- 相关回归6例通过：model-discovery-picker 2例（缓存/切换渠道/搜索滚动/会话等）、probe-chat 2例（流式/停止/多轮及关闭）、management-tests 2例（真实管理测试与日志隔离）。与新增4例合并报告10通过，0失败/跳过/不稳定。
- 最后增加协议/模型水平对齐断言后，重跑新增4例和显式Key拨测、未保存渠道配置拨测2例，6例通过。最终覆盖12个不同用例；保留前期首次运行发现的label重复展开缺陷及测试入口页签错误记录，不把首次失败记为通过。旧测试模拟下游补GET模型发现响应，与新增按需发现行为匹配，原拨测断言保留。
- 正式前端、内嵌Go与预览镜像构建通过；git diff --check通过。本项无后端业务代码修改，未重复前轮全量Go测试。构建复用已有包/镜像缓存，无需代理；自动拨测仅使用本地模拟下游，不执行付费推理。
- 工件位于忽略目录`.dev/private/probe-model-picker/`：baseline、review.diff、browser-first-report.json、regression-report.json、final-report.json、final-results及构建记录。

## 独立验收

按AGENTS安排1次gpt-6-luna/medium独立验收（accept_probe_model_picker，fork_turns=none），提供专项AC、3文件精确增量、相关测试报告，不复制历史会话或重审其他工作。结论接受，无可执行问题；代理只读检查，未陪跑测试。无可靠Token/费用数据，不编造消耗。

## 预览及提交

预览版本`dev-e3ea459-probe-model-picker-dirty-054822`，沿用prismgate-dev-prismgate-1及4181入口。部署前发现用户已更新配置，旧备份校验阻止更新；重新备份最新PostgreSQL与配置/数据及回退镜像后部署，未覆盖用户操作。部署前后完整生效配置保持revision92（5渠道、12模型、9报价）。随后用户继续操作至revision93，实际页面检查以93为基线，检查前后完整配置及Key状态相等。健康/就绪200；真实渠道发现200、6个模型，成功下拉选择并手填，1440/942/390弹层不越界、桌面对齐，取消退出后无配置变化。0页面错误、0意外写入、0付费拨测。见preview-verification.json及preview-picker-*.png；源码未提交、未推送，保留此前所有改动与暂存状态。
