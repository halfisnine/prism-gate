# UI-KEY-006：Key工具样式修正证据

基线 `3fe7d2b`，当期范围与AC见[工作清单](../workstreams/key-utilities-ui.md)。仅正式前端作用域样式和详情分区，后端无改动；测试模拟下游通过真实HTTP响应，不触及付费站点。

实现：修正统计strong继承的margin和基线；Key工具栏统一34px；详情按640px抽屉分区，32px动作按钮与独立间距；拨测760px视口约束、原值长错误换行/240px高滚动，保留原操作和文案。

正式TypeScript/Vite构建和固定Docker Go内嵌服务构建通过，`git diff --check`通过。受影响真实API浏览器11/11通过（36.2秒，0失败/跳过）；运行operations/ztools/统一渠道专项，过滤器也匹配了已有zoperations状态页用例。没有无理由重复后端测试。

新增断言覆盖6000字符不间断原值错误及末尾内容仍保留，桌面/390px报文框、内容区和弹窗不横向溢出；拨测控件34px、页脚32px；详情所有动作32px、替换行间隔>=10px；统计文本/数字中心差<2px；刷新/搜索/选择/导入均34px。继续验证真实导入/保存、启停及冲突、IP操作、取消保护、统一页签以及停用Key拨测后状态不变。5张桌面/手机图见 `.dev/evidence/ui-key006/`，摘要见[checks.json](artifacts/ui-key006/checks.json)。

独立验收：`key_utilities_acceptance`，1名 `gpt-6-luna/medium`，`fork_turns=none`，一次聚焦只读验收接受。核对4项AC、增量diff、5张修后截图及JSON，未重复运行程序、未审查后端算法。无可靠usage/账单，不估算Token或金额。预览更新见下。


## 4181预览

功能提交 `60c3661`，镜像 `prismgate:ui-key006-60c3661`，版本 `ui-key006-20261129`；固定Docker Go内嵌最终前端，复用原本地运行层，不代表完整Dockerfile网络重建或远端CI。停止原预览后对配置/data做0600私有备份，只替换本项目4181服务。

readyz及容器内显式健康检查通过，五个实际鉴权页面/七菜单只读检查通过；实际已有Key详情640px/动作32px、四项工具栏34px、统计标签数字对齐核验通过，没有拨测、保存或调用付费下游。更新前后草稿revision、活动版本、模型/渠道身份、Key启停/revision/IP、配置及主密钥摘要一致。

已请求在Codex右侧打开 `http://localhost:4181/admin/?ui=key006-60c3661#channels`（返回queued，不能据此认定用户已看到标签页）。本轮本地提交，未推送、未执行远端构建或生产发布。
