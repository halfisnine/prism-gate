# 请求中断诊断验证记录

## RD-001 Prism Gate（开发实现及独立验收通过）

基线25e9f1b；现有codex/channel-quality增量。新增独立诊断摘要与gzip二进制正文，单份8MiB、事件首尾保留、参数提取、内部关联头/供应商ID、HTTP连接及流/非流读写观察；管理员只读查询，7天清理，独立队列和逻辑存储配额。SQLite使用独立diagnostics.sqlite防止挤占旧日志预算；PG使用现有日志schema的独立表及预算，旧日志预算核算排除诊断表。

证据（均为本机忽略目录.dev/private，无生产数据）：
- request-diagnostics-initial.log：受影响requestlog/store/httpapi/gateway/bootstrap六包race通过，通用PG项未提供DSN跳过，不作为PG证据。
- request-diagnostics-targeted.log：完整8MiB/损坏/尾部参数、SQLite重开与预算/到期、管理接口无权限及零配置写入、取消/空白EOF/非流写失败、原生协议增量与usage、诊断失败不丢普通日志、清理追赶通过。
- request-diagnostics-postgres.log：真实隔离PG+race通过，覆盖新表重复初始化、完整正文、幂等与预算/清理；未接生产或业务库做破坏测试。
- request-diagnostics-write-fix.log：最终四项gateway+race通过，补首次失败重试后最终写失败仍保存最后实际请求。
- request-diagnostics-vet.log：受影响包vet通过。

独立验收accept_request_diagnostics（gpt-6.1-sol/high）第1轮发现Responses增量/嵌套usage、非流读写/最终正文、清理积压三处，修复补测；第2轮仅增量复验发现跨attempt保存标识未重置，修复补测；第3轮局部复验接受RD001。代理未陪跑测试，无可靠usage不估算费用。

RD001验收当时RD-002开发中、RD-003未开始；最终状态以以下章节为准。完整构建、联调与预览证据后续补充，不能将RD001作为全链路或生产已完成。

## RD-002 Silvermoon（开发实现及独立验收通过）

源码在相邻silvermoon-ai仓库20261217_request-diagnostics分支，基线ef0eee4d9（已确认上一分支合并后创建）。新增原始客户正文与独立SQL诊断表，入口/读取/模型解析/渠道选择/Token计算/网络/流及普通JSON观察，现有账单字段快照、管理JWT/PAT只读查询。原始认证值不加入诊断摘要；关联头无条件去除，仅明确内部peer且启用诊断才注入。

证据位于该仓库.dev/private/：
- request-diagnostics-three-db-matrix.log：SQLite、MySQL8.4.13、PG17.11新建及旧库升级六子项全部+race通过，无跳过；覆盖二次迁移、原消费日志保留、真实关闭重开、8MiB难压缩二进制、70KiB摘要、独立预算和过期清理；MySQL/PG双连接竞争最后一份正文配额。
- 同一日志还包含管理员JWT/PAT成功、匿名401/普通用户403、零配置写入、只读账单字段快照、正式HTTP传输/SSE正常及取消、非流异常写入和无诊断时头过滤验证。
- request-diagnostics-http-regression-fixed.log：上述HTTP专项、旧stream scanner及redirect相关回归+race全通过。前轮暴露旧logger计数竞态，已将计数和轮转标志改原子操作；新增诊断读流状态使用加锁快照。旧失败记录保留，不冒称首轮通过。

复用accept_request_diagnostics（gpt-6.1-sol/high）初审发现非流观察、心跳、未启用时过滤头、MySQL摘要容量四处，修复并补实际矩阵和回归；一次增量复验接受，共2轮。模型未代跑测试；无账单不估算Token费用。相关管理接口沿用现有AdminAuth和log:read，核对OWASP Authentication、Session Management（no-store）、Authorization（逐请求验证与默认拒绝）Cheat Sheets；未宣称ASVS认证。

依赖下载：国内镜像小流量清单校验相同摘要后仍出现大层403/停滞；使用现有ctr --local按命令代理获取相同AMD64摘要，保留完整已下载层，临时namespace导出并docker load；一次匿名认证EOF重试后可用，中途短读复用已完成层继续。没有修改全局代理或Docker配置，没有切换ON-DEMAND节点；少量候选延迟测试不作为吞吐证据。测试MySQL为独立临时容器，无公网端口，PG使用共享dev账号新建专属测试库，不接生产。

RD-003隔离联调与工具开发中，未部署生产。

## RD-003 集成与工具（开发实现及独立验收通过）

新增`scripts/request_diagnostics.py`跨两应用只读查询、可选原文校验下载和本地Nginx轮转日志读取；新增正式请求日志抽屉的折叠诊断入口。`.dev/diagnostics/`含固定摘要Nginx配置、轮转示例及可重复运行的假供应商隔离链路。Silvermoon使用真实传输/SSE/持久化代码，但fixture固定测试鉴权、没有账单结算，不冒充正式认证和计费端到端；正式JWT/PAT及账单字段快照由RD002专项验证。

最终证据（gateway仓库.dev/private）：
- `request-diagnostics-cli-tests.log`：Python unittest七项通过，覆盖私有凭据/URL校验、禁止重定向携带认证、响应上限、正文长度与SHA、0600独占创建不覆盖、关联查询有界/过期明确、JSONL及.gz轮转精确匹配。
- `request-diagnostics-chain-ui-final/summary.json`及三个`*-diagnostics.json`：固定摘要Nginx→Silvermoon正式传输/SSE→Prism Gate正式服务→本地供应商，正常完成、客户断开、上游EOF无终止三种真实socket行为均通过。每请求1,540,172字节，异常客户原文逐字节一致，尾部stop/xhigh参数可检索；供应商恰好三次调用、下游模型正确且内部关联头缺失。没有收费请求。
- 同目录`nginx-validation.log`：实际`nginx -t`通过；记录的trace由入口覆盖外部伪造值，X-Oneapi-Request-Id与两应用关联一致。
- 同目录`browser-summary.json`、`browser.log`和`diagnostics-1440.png`/`diagnostics-390.png`：正式内嵌前端、真实管理API，默认不读诊断，展开才读、重读及模拟旧记录404提示、表格/按钮单行和无全局横向溢出通过。页面无异常及业务写入。
- `request-diagnostics-final-frontend.log`：正式前端TypeScript/Vite构建通过；保留既有bundle大小提示，不作为失败或性能保证。
- `request-diagnostics-contract-check.log`、`request-diagnostics-final-vet.log`：契约生成一致及受影响六包vet通过。Silvermoon的`request-diagnostics-final-auth.log`包含PAT路由权限、单次身份解析和日志轮转回归+race通过，`request-diagnostics-final-vet.log`为受影响包vet通过；两应用正式内嵌二进制构建成功。

联调早期暴露测试模板错用X-Request-ID（实际为X-Oneapi-Request-Id）；浏览器脚本误拦登录POST、筛选框label和404别名匹配亦已纠正。保留早期失败记录，最终仅以上述最终目录作为通过证据。查看窄屏截图后修正诊断重读按钮的flex挤压，并区分整次请求大小/调用方写出与单次上游接收/终止标记，避免整次记录未聚合的0值误导。

复用accept_request_diagnostics（gpt-6.1-sol/high），RD003一次代码审查并补最终浏览器证据后接受；随后对上述UI小增量一次局部复验接受。未要求模型代跑测试或重复全量复审；无可靠usage不估算费用。

## 数据库版本及覆盖边界

本轮实际版本：SQLite3.50.4（Silvermoon固定Go驱动`SELECT sqlite_version()`）、MySQL8.4.13（独立固定摘要容器）、PostgreSQL17.11（共享服务的本任务专属隔离库）。Silvermoon三数据库每种新建/已有消费日志表升级两种场景、重复迁移、关闭重开、完整8MiB难压缩正文、70KiB摘要、正文预算竞争/过期验证均由`controller/request_diagnostic_test.go`的`TestRequestDiagnosticDatabaseMatrix`执行；全部六子项+race通过，无跳过。升级fixture保护基线消费日志，不声称验证所有历史版本数据库。新表追加到主SQL数据库，不修改可选ClickHouse消费日志路径。Prism Gate单独验证SQLite及真实PG，不支持或宣称新增MySQL后端。

## 开发预览更新与交接

- 更新前在`request-diagnostics-preview/backup-20261217-234520`备份两个开发库的pg_dump、网关配置/数据、Silvermoon开发卷/运行凭据与旧二进制，并保留旧网关镜像标签。私有备份不提交。
- 网关`prismgate-dev-prismgate-1`及Silvermoon`silvermoon-ai-dev-app-1`依次更新，均健康；五个页面/健康/就绪入口HTTP200。网关revision108，7渠道/15模型/13报价与更新前完全一致；Silvermoon原有2用户/1渠道/1令牌/8消费日志/20选项数量不变，新诊断预算表初始化成功。`request-diagnostics-preview/update-summary.json`为程序核对结果。
- Silvermoon开发环境追加精确内部origin `http://prismgate:8080`，与当前开发渠道一致；未更改任何业务渠道配置、路由、价格或Key状态。保留原凭据。
- `request-diagnostics-preview/smoke-summary.json`：以确定不存在的模型验证本地拒绝路径，实际供应商尝试0次，异常正文和摘要持久化可查，配置未变。它是开发诊断记录，不是客户请求或真实供应商失败证据。
- `request-diagnostics-preview/browser-summary.json`：更新后的真实预览验证诊断展开/单行布局、渠道/模型页面及Silvermoon首页，1440/390px截图通过，无页面异常及业务写入。已调用Codex打开现有服务4181请求日志入口；虚拟机HTTP及浏览器自动化已验证，未将其等同于用户Windows转发已实测。
- 仅移除本任务的临时MySQL容器、`silvermoon_diag_4dd713fe01`测试库及两份已导入的镜像导出归档；缓存镜像、共享数据库/Redis及其他项目服务保留。镜像取得方式见RD002网络记录，无待解决下载问题。

开发预览首次交付时，源码分别位于`codex/channel-quality`与`20261217_request-diagnostics`，诊断增量尚未提交、推送或新建PR；先前25e9f1b已在网关远程分支。当时按用户要求先完成修改。用户随后授权将两仓改动分别提交并推送，再由用户合并；实际提交ID与远程结果以会话最终交接为准。没有GitHub CI成功声明。**生产未部署、未重启、未回放客户请求**；Nginx只交付合并模板，后续生产实施需沿用原TLS与访问控制。旧故障被截断的原文无法恢复，本功能用于上线后事件取证，不改变计费决策且不声称已经修复客户取消的根因。

后续复现入口（先重新建立专属MySQL/PG测试资源并更新0600的matrix.env；已清理的数据库不能直接复用）：在Silvermoon根目录，以固定Go容器、`dev-shared`网络和`--env-file .dev/private/request-diagnostics-matrix.env`注入TEST_MYSQL_DSN/TEST_POSTGRES_DSN后执行`go test -race ./controller -run '^TestRequestDiagnostic' -count=1 -v`；矩阵明确跳过任何数据库时不得据此声明三库通过。本轮实际输出为上述three-db-matrix日志六子项全通过。认证回归实际执行`CGO_ENABLED=1 DEV_IMAGE_SOURCE=official .dev/run go test -race ./middleware -run 'TestUserAuthAppliesAccessTokenRouteRules|TestAccessTokenIdentityAndSingleLookup|TestAccessAndPanicLogsFollowLogRotation' -count=1`通过。

Gateway最终集成实际命令：`python3 .dev/diagnostics/verify-chain.py --silvermoon-root /opt/dev-workspace/silvermoon-ai --artifacts /opt/dev-workspace/silvermoon-gateway/.dev/private/request-diagnostics-chain-ui-final --browser-script /opt/dev-workspace/silvermoon-gateway/.dev/diagnostics/verify-browser.cjs`；CLI实际执行`python3 -m unittest discover -s scripts -p test_request_diagnostics.py -v`七项通过。Go检查使用两项目各自`.dev/run`固定容器及official同摘要镜像，前端各使用本项目npm/Bun锁定依赖；没有临时安装新工具链。
