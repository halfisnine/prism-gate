# 前端英文品牌显示调整

2026-12-03，基线07af49b，用户要求将前端Prism Gate/PrismGate改为Silver Moon Gate。

实现覆盖共用登录/侧栏Brand、浏览器标题与模型预算说明；增加单行和侧栏14px适配。原中文副标题、内部存储键/事件、接口及CSV文件名保留。

主线程证据位于`.dev/private/silver-moon-brand/`：正式前端构建后编译内嵌Go通过；既有foundation.spec.ts六项登录/导航/会话检查通过（5.4s）；diff --check通过。未为文案新增重复测试，未运行无关完整后端回归。

复用gpt-6-luna/medium验收代理，一次最小上下文独立核对四个前端文件，接受；未重审历史实现、不运行测试。无可靠账单，不报告Token或金额。

正式Docker镜像`prismgate:silver-moon-brand-8e559de`已按前端→内嵌Go顺序构建并更新原预览容器，沿用4181→8080及原挂载。更新前备份至`.dev/private/preview-silver-moon-brand/backup/`；13张关键表、3张日志表及配置/主密钥指纹完全一致，healthz/readyz=200、Docker healthy。

`browser.log`和`.dev/private/preview-silver-moon-brand/browser.json`证明：真实预览登录页/侧栏/浏览器标题均为Silver Moon Gate，1440px及390px不溢出，名称单行适配；业务写入0、provider调用0、页面错误0、活动配置前后一致。主线程查看运行预览桌面截图。原Codex映射标签页沿用，无需新入口，刷新即可。

状态：修改、构建、相关检查、一次独立验收及预览更新完成。实现提交8e559de，代码本地提交，不推送或合并；本轮无远端CI结论。
