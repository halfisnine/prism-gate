# UI-MODEL-014 移除Token上限提示布局增量

基线b2ccb58。轮询/按权重的说明从开关容器移至添加/发现按钮行之后，优先级说明仍留在原开关容器；复用同一提示元素，长字段可断行。只改展示，无后端或状态契约变化。证据目录.dev/private/output-limit-layout/，正式前端构建后内嵌Go构建成功（build.log）；现有优先级浏览器回归2/2通过（ui.log，6.7秒），覆盖上限配置保存、关联隔离、取消及CAS等。使用本地模拟下游，无付费模型调用。独立验收及实际预览布局证据待补。


## 独立验收与实际预览交付

- 源码cedc419。独立验收gpt-6-luna/medium，fork_turns=none，一次聚焦审查接受；查阅指定TSX/CSS/AC及构建回归证据，未重跑测试，未审范围外业务；未编造Token用量。
- 根Dockerfile正式前端→内嵌Go镜像构建成功（docker-build.log）。预览更新为prismgate:output-limit-layout-cedc419，沿用原容器和4181入口。
- 实际预览1440px/390px × 轮询/按权重/按优先级共6组：勾选前后checkbox相对卡片坐标差均0px；桌面轮询/权重与添加按钮同行对齐，说明位于动作行下；无弹窗横向溢出。取消后live配置及旧未发布内容一致，API写入0、页面错误0、付费下游调用0，服务静态资源与正式构建一致。证据preview/browser.json及6张截图。浏览器缺少中文字库，截图仅作为几何布局证据，不声称中文字形视觉验收。
- 更新前已停止服务并完整备份config.yaml和data到私有证据preview/backup；配置文件/主密钥、活动配置、Key、请求/尝试/错误日志核验保留，未重置数据。现有版本保留任务清理1条过期历史config_versions（原记录在完整备份中），新增1条运行审计；业务日志删除0。详见preview/deployment.json。
- 健康与就绪HTTP均200，容器状态healthy。原Codex映射预览标签页刷新即可。当前仅本地提交，未推送。
