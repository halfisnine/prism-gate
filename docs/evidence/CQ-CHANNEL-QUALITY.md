# CQ-001 / CQ-002 渠道质量验收记录

日期：2026-12-16。分支：`codex/channel-quality`，从本轮已获取的 `origin/main`（f06d079）创建。此前分支与该main内容一致；本轮改动尚未提交/推送。

## 已交付

- 独立渠道质量来源配置、NewAPI旧/新性能统计格式、六档小时范围、缺失值/0区分、精确模型身份。
- 可选无认证、同源复用价格认证、独立加密请求头；只读candidate测试。
- 按范围保存快照、CAS/指纹/请求顺序保护、失败保留成功数据；分组与历史明细按需请求。
- 价格来源后的「渠道质量」Tab及目标映射质量列；紧凑单行表格、内部滚动、过滤分页、页签独立保存及关闭保护。
- 质量不参与定价、路由、Key启停。不包含Sub2API质量、CLI、自动轮询采集。

## 程序与真实浏览器证据

- `.dev/private/quality-backend.log`：7个SQLite/HTTP/解析/domain专项用例 +race通过。该命令中的PG项因未提供DSN跳过，不能算PG证据。
- `.dev/private/quality-postgres.log`：同一质量持久化用例在真实隔离PostgreSQL运行 +race通过；未使用业务库进行破坏性测试。
- `.dev/private/channel-quality/go-all.log`：`CGO_ENABLED=1 ... go test -race ./...`退出0；无DSN的其他PG专项按既有机制跳过。
- `.dev/private/quality-vet.log`：domain/adapter/store/httpapi四包vet通过；contracts生成及检查通过。
- `.dev/private/channel-quality/frontend-build.log`：正式前端类型检查与构建通过；沿用现有单包体积提示，不计为构建失败。
- `.dev/private/channel-quality/browser-report.json`：11个真实服务浏览器用例通过（3个本期、4个渠道关闭回归、4个模型定价回归），0失败/跳过。
- `.dev/private/channel-quality/final-browser-report.json`：最终4个本期用例通过，0失败/跳过；补覆盖独立请求头保存不回显、网络中断输入保留、面板关闭保护和390px目标质量详情。
- 当前真实哈基米公开接口：直接读取1小时summary解析219模型，并解析1个分组的detail；随后通过更新后的预览管理页面只读测试读取207模型。两次统计时间不同，模型数量随窗口变化；没有写入模拟指标。

## 独立验收

- CQ-001：gpt-6.1-sol/high，聚焦后端认证/CAS/并发边界，1次调用，接受。未重复跑全量测试。
- CQ-002：gpt-6-luna/medium，界面与浏览器证据，初审1次、同一关闭调用链问题增量核对2次、预览证据增量核对1次，最终接受。初审关闭保护误报在查证调用方与补浏览器证据后撤回；无需更改实现。
- 未取得可靠Token账单，不估算费用。

## 预览与数据保留

- 已备份项目PostgreSQL、私有配置及数据目录，保留旧镜像可恢复；备份仅在忽略的私有目录，未提交凭据/数据库。
- 更新既有 `prismgate-dev-prismgate-1`，沿用127.0.0.1:4181→8080及现有共享PG，未重建数据。
- 先正式前端构建，再编译内嵌Go二进制与预览镜像。版本：`dev-f06d079-channel-quality-dirty-084022`。
- 健康/就绪接口200；更新前后配置完全一致：revision94，6渠道、12模型、9正式报价。
- 1440/942/390px预览浏览器检查通过，无页面异常、无全局横向溢出、表格单行。
- 预览通过candidate只读测试真实供应商；未保存质量来源或快照，未进行收费拨测。登录按已实现规则产生登录审计。
- `.dev/private/channel-quality/preview-verification.json` 保存非敏感摘要；`preview-quality-{1440,942,390}.png`为本机预览截图。
- Codex打开预览工具返回queued；服务器及本机浏览器已验证，用户当前Windows入口尚未实测。

预览补充验收：同一界面验收代理仅复核新增预览记录与截图后接受；未重复运行测试或重审后端。

## 2026-12-16 用户反馈：测试结果的查看按钮无反应

原因：原界面以 `!tested && !dirty` 禁用了测试结果详情。修正为捕获成功测试的来源、请求头与表单签名，直接通过只读 `POST quality-detail/test` 获取详情；来源或认证输入变化时提示重新测试；原已保存GET明细路径保留。

- `test-detail-backend.log`：4个质量HTTP用例 +race通过，含新增未保存详情用例；候选URL、独立Cookie、完整前缀模型、范围、过期revision与无效来源校验，且配置/凭据/快照/审计均不写入。
- `test-detail-browser-report.json`：5项通过、0失败/跳过；913×901覆盖未保存直接展开详情、使用候选站点及认证、改配置提示重测、错误重试和零配置写入。
- `test-detail-build.log`及`test-detail-vet.log`：正式前端构建、契约检查和受影响包vet通过。
- 原后端验收代理gpt-6.1-sol/high仅做本缺陷增量验收1次，接受（该代理累计第2次调用）。没有重新运行无关全量测试。
- 预览再次更新前已备份；新运行版本 `dev-f06d079-channel-quality-dirty-091741`。从正式预览只读测试成功展开用户截图中的 `[满血A]gemini-3.8-flash`，返回1个分组及成功率、耗时、首Token耗时、吞吐数据。
- 更新前后配置保持revision94，6渠道/12模型/9报价；未保存质量来源/快照，无付费拨测。截图 `.dev/private/channel-quality/preview-test-detail-913.png`，记录 `test-detail-preview.log` 与 `preview-verification.json`。
- 用户的当前标签页保留原状态，需刷新加载修正后的前端。源代码仍未提交/推送。
