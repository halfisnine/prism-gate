# 模型追加按钮对齐与预览间距

2026-12-08用户截图反馈：同名模型追加弹窗的添加目标/下游发现按钮不齐，路由预览贴紧上方卡片。沿用codex/optional-pricing-model-merge，基线9c1a523。本次只调整该弹窗布局：两按钮置于flex行、间隔8px、统一30px高度及居中；卡片下的预览操作增加12px上间距，窄屏允许自然换行。

主线程：.dev/private/append-button-spacing/build.log正式前端→内嵌Go构建通过；ui.log现有model-append.spec.ts真实API浏览器测试1项通过，桌面及390px截图append-desktop/mobile.png已核对。保留发现选择、候选拨测、同名追加与409行为，没有新增镜像实现的测试。下游为本地模拟HTTP，无付费调用。

独立验收：accept_append_button_spacing，gpt-6-luna/medium、fork_turns=none，1代理1轮；检查两文件diff和两张截图，接受，未重跑测试。预览构建更新结果随后追加。
