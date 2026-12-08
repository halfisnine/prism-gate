# UI-MODEL-014 状态码输入增量

2026-12-08，基线c140b88。仅调整web/src/models-design.css中的模型编排状态码区域：清除标签8px底部外边距、输入默认11px内边距；输入/恢复按钮30px，底部对齐；600px以下仍换行。未改JS/后端/匹配/调度。

证据目录.dev/private/target-status-density/：build.log正式前端→内嵌Go构建通过；ui.log现有2项优先级真实API浏览器测试通过，覆盖状态码默认/自定义/显式空/恢复、候选及生效拨测、顺序与关联参数持久化、取消、CAS、桌面和390px截图。下游为本地HTTP模拟，付费服务商调用0。没有新增测试。独立验收accept_status_field_density使用gpt-6-luna/medium、fork_turns=none，1代理；布局/交互范围接受，首轮指出证据文件尚未写入，补齐后仅对链接与文件做一次增量核对通过。未重跑测试，实际预览由主线程后续验证。


预览交付：源码bb1d4a5，根Dockerfile完成正式前端→Go服务镜像构建（docker-build-final.log，使用现有固定工具镜像及国内Go代理；首次默认海外依赖下载停滞后取消该次构建），镜像prismgate:target-status-density-bb1d4a5。沿用原容器与127.0.0.1:4181→8080，更新前停服完整备份配置及数据；preview/deployment.json验证配置/凭据不变、13张关键表及3张日志表保留，未重置，过期删除0，健康/就绪均200。

实际预览preview/browser.json：桌面输入/按钮均30px，顶部和底部差0px；390px均30px且自然换行，无弹窗横向溢出；自定义输入、恢复默认和取消通过，API写入0、页面错误0、付费服务商调用0，活动及旧待发布配置不变，实际提供的前端工件与测试构建一致。desktop.png/mobile.png核对布局（测试浏览器环境缺中文字体，中文像素外观不据此宣称全量视觉验收）。沿用原Codex映射标签页刷新。代码及记录本地提交，未推送。
