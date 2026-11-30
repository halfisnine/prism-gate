# UI-DRAWER-010：渠道抽屉内容密度

基线 `ab95d35`，AC见[专项清单](../workstreams/channel-drawer-density-ui.md)。只改渠道/Key共用CSS及已有浏览器断言，不修改业务组件或后端。Key标题13px/ID11px/元信息及操作12px，卡片10px上下留白、图标28px；基本字段标签12px、内容14px/34px高，协议选项13px；底栏8px上下留白/32px按钮/12px提示，实际常见底栏48px。

前端类型/生产构建及固定Docker Go内嵌构建通过。首次受影响浏览器12项中11通过/1失败：operations的旧“sessionStorage全空”断言与UI-CONSOLE-009已确认的管理登录会话冲突；改为仅允许 `prismgate.admin.session`，下游凭据仍不得存浏览器，原业务断言保留。该用例单项复测1/1通过（4.4秒），其余11项不无理由重跑。最后核对底栏按钮边框后显式固定32px，再前端/Go重建，最终受影响渠道专项3/3通过（8.9秒）。不声称首次12项全部通过。

真实API交互覆盖渠道字段/头IP/启停/取消/409、Key单批文件导入/即时启停/冲突、手机IP/绑定、200渠道分页、显式拨测、五页签/未保存保护/导入CAS及五页原稿流程。新增尺寸检查：常见启用无备注Key卡片≤120px、桌面底栏≤50px、字段34px/14px、保存/取消/删除按钮32px；开关40×22保持。390px无页面/抽屉溢出。截图 `.dev/evidence/ui-drawer010/` 为隔离测试库，主线程已核对桌面及手机截图。

独立验收：`channel_drawer_density_acceptance`，指定 `gpt-6-luna/medium`、`fork_turns=none`，1次聚焦审查接受。核对4条AC、限定diff、测试记录和四张桌面/手机截图，不重复跑程序。无可靠usage/账单，不估算Token或费用。4181预览状态待补；无后台修改，不扩大Go功能/性能测试。
