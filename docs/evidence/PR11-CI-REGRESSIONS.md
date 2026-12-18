# PR #11 渠道界面回归修复

基线为`45fa0b7`，原分支`codex/channel-quality`。用户提供两轮GitHub浏览器结果：5失败/207通过、6失败/206通过。最初两轮仅修复既有浏览器测试；后续模型列表刷新状态的产品修复另列于末节。配置、未保存保护、定价或转发策略不变，Silvermoon无改动。

## 复现与原因

- `.dev/private/ci-channel-regression/baseline.log`：六个目标用例本地复现五项失败，批量改名通过。
- 新渠道Key取消、渠道头/IP取消与409、手机IP取消、渠道样式图四项在编辑后点击取消，未处理真实confirm。Playwright默认拒绝，抽屉仍打开，后续点击被顶层dialog阻挡；trace与失败页面保存于baseline-results。
- 统一抽屉仍校验六个页签；已交付渠道质量后实际七个。
- 批量改名在用户一轮CI中失败，另一轮通过；用户提供的汇总不包含该项具体错误，公开GitHub日志下载需认证。本地基线与修复后均通过，暂不能确定该项CI根因，不凭猜测修改逻辑。

## 修复范围

- `web/tests/isolated-service.ts`增加仅供显式取消操作使用的确认函数：先监听真实dialog，校验confirm类型与未保存渠道配置文案，接受后断言抽屉关闭。不引入全局自动接受。
- 三个既有测试文件在有修改的取消场景使用该操作；未修改关闭仍沿用直接关闭。保留取消不写配置、409保留输入、拒绝切换及手机布局断言。
- 统一抽屉精确校验七个名称和顺序，并实际切换新增渠道质量页签。未移除失败用例、跳过检查、增加重试或延长超时。

## 验证

- `fixed.log`：原六个目标用例6通过/0失败，42.7秒；这是测试行为修正后的结果，不将批量改名归为已确定根因。
- `full.log`及`full-report.json`：完整212项全部通过，16.7分钟，0失败/0跳过/0重试后通过。
- `rename-repeat.log`及`rename-repeat-report.json`：原批量改名用例独立重复3次全部通过，28.3秒。结合基线、目标用例和全量共多次通过，但不能据此反推那次CI失败的具体原因。实际命令：`node node_modules/@playwright/test/cli.js test tests/model-batch-rename.spec.ts --repeat-each=3 --workers=1 --reporter=list,json --output=../.dev/private/ci-channel-regression/rename-repeat-results`。
- 浏览器使用本机已缓存`prismgate:browser-tools-fonts`、Playwright1.65.1、`/usr/bin/chromium`；每项通过既有isolated-service启动真实网关及独立临时SQLite库，不连接业务库或调用收费模型。容器2CPU/1536MiB、单worker。
- 全量命令在容器`/workspace/web`执行：`node node_modules/@playwright/test/cli.js test --workers=1 --reporter=list,json --output=../.dev/private/ci-channel-regression/full-results`；JSON报告写入同目录full-report.json，完整日志full.log。
- 主线程直接执行测试；accept_request_diagnostics对四文件最小diff及复现/目标用例证据聚焦审查，未发现阻断。独立验收复用accept_request_diagnostics（gpt-6.1-sol/high）：一次四文件聚焦审查及最终报告增量核读后接受；代理未跑测试，无可靠usage不估算Token费用。保留批量改名原CI原因未确认的边界，未把本地结果当作远端CI已通过。

上述纯测试修复时产品源码未变、预览无需重建；后续产品修复的预览更新另列。没有生产操作或业务配置写入。最终提交与远程检查结果以会话交接为准，不将本地测试通过等同于GitHub CI通过。

## 正则超时用例的速度依赖修正

用户后续CI在`874839b`上211项通过、仅`bulk-workflow-discovery.spec.ts`一项失败：目录搜索期待“耗时过长”，但没有alert。旧用例通过让某个正则匹配特定文本来期待超过1秒；此条件会随浏览器引擎优化及机器速度变化，不是确定的超时前置条件。在限时内完成的搜索本来不应显示超时错误。

仅修改上述用例：在其独立page的初始化脚本中包装原生Worker，对安全标记查询不投递任务，其他查询及Worker创建/消息仍使用原生实现。由产品已有的真实1秒定时器终止该Worker并显示超时，测试同时断言：两个入口均提示、确实终止对应Worker、添加按钮禁用、正常查询恢复且错误清除。普通/非法正则、渠道内映射过滤、跨筛选勾选、单行和不写配置等原检查保留。移除依赖实际慢匹配的样本，不增加更大输入、不延长测试等待、不加重试；产品搜索和超时实现未变。

本轮证据位于`.dev/private/ci-regex-timeout/`：`repeat.log`及`repeat-report.json`为同一完整用例独立重复5次全部通过（52.9秒，0失败/0flaky/0跳过），每轮均验证发现与目录两种入口。容器、真实服务与独立SQLite测试方式沿用上轮；命令为`node node_modules/@playwright/test/cli.js test tests/bulk-workflow-discovery.spec.ts --repeat-each=5 --workers=1 --reporter=list,json --output=../.dev/private/ci-regex-timeout/repeat-results`。`related.log`及`related-report.json`为相关发现、会话缓存、候选选择与分组目录4项全部通过（29.7秒，0失败/0flaky/0跳过），命令为`node node_modules/@playwright/test/cli.js test tests/model-discovery-picker.spec.ts tests/discovery-selection.spec.ts tests/price-group-scope.spec.ts --workers=1 --reporter=list,json --output=../.dev/private/ci-regex-timeout/related-results`。独立验收复用accept_request_diagnostics（gpt-6.1-sol/high）一轮聚焦复核接受，代理未跑测试。本轮不把上一版本的212项本地通过当作修改后的完整重跑结果。


## 模型列表刷新状态与批量改名

用户后续提供8798ac4的具体失败：丢弃旧改名并刷新后，点击批量改名未出现预期dialog，selectOption等待到总时限60秒。GitHub同提交pull_request foundation成功、push foundation失败，必需检查整体未通过。发布镜像在功能分支为条件跳过，不作为服务检查成功依据。

实际发现并确定复现的页面缺陷：手动刷新读取draft时未设置加载状态，之后直接load列表，同时draft.revision变化的effect又延迟触发load，存在重复异步加载及中间放开按钮的窗口。`.dev/private/ci-model-refresh/baseline.log`在旧二进制下通过挂起配置GET确定复现批量操作仍enabled；没有取得原CI底层鼠标事件，不把推测的mousedown时序写为已观测事实。

产品改动仅`web/src/models.tsx`：独立refreshing与列表loading共同锁定操作；配置读取成功后使用reload触发统一列表effect，配置版本不变也可重读；debounce开始即失效旧请求序号并保持锁定，旧列表返回不能提前解锁；读取失败释放刷新状态且保留已有选择。行内报价及计费选择在busy期间禁用，避免刷新中产生dirty却跳过列表加载的状态死锁。没有后端、计费或配置契约修改。

同一批量改名测试文件增加受控响应回归：配置GET挂起、筛选先完成、最终列表GET挂起三阶段均保持锁定；完成后选中项保留并以最新名称打开弹窗；版本不变仍刷新；读取失败可恢复；行内报价解锁后可编辑/放弃、保存入口可用且放弃不写配置。原51模型跨页流程补明确等待旧弹窗关闭、刷新完成与新弹窗显示，没有增加重试或延长超时。

最终证据（`.dev/private/ci-model-refresh/`）：
- `fixed-final.log`/`fixed-final-report.json`：原流程与新增回归各重复3次，共6次全部通过（40.1秒），0失败/flaky/跳过。
- `related-final.log`/`related-final-report.json`：模型列表、定价、追加、批量删除、未定价、多渠道、晚到列表与真实CAS等19项全部通过（106.1秒），0失败/flaky/跳过。当前新增1项用例，全套为213项；本轮未重新跑全部213，不将此前212项结果算作新源码全量结果。
- 正式前端`npm --prefix web run build`及固定Go容器内嵌编译通过。前端保留既有bundle体积提示，不声称性能测试通过。
- 独立验收复用accept_request_diagnostics（gpt-6.1-sol/high）：初审发现刷新中可编辑行内报价的死锁边界，补输入锁定与回归后增量复核接受；代理未代跑测试，不估算未知Token费用。
- 备份`backup-20261218-141427`包含开发PG dump、配置/数据及旧镜像引用。仅更新现有网关开发预览，版本`dev-8798ac4-model-refresh-dirty-061815`；`preview-check.json`确认真实页面刷新锁定/解锁、批量改名、选择保留，1440/390px无整体溢出，无页面错误及写请求。配置revision108及7渠道/15模型/13报价保持不变，服务健康。未改Silvermoon或生产。

两轮程序测试均为本地假凭据/独立测试库；预览检查只读既有开发配置，不回放客户请求或调用收费模型。最终提交/推送及新一轮CI状态以会话交接为准。

## 保存后列表与编辑快照统一

用户在bcd547c后续CI提供协议选择用例的具体失败：服务端已保存4种协议，关闭重开后未找到“+2”，213项中1失败。此前仅处理manual refresh，保存回调仍直接load并与配置revision effect重复触发，本轮补齐这条路径。

增量仅模型页面和原有models测试：集中adoptSavedDraft处理已确认保存响应，先使旧读失效，再将当前分页已有行的模型、价格与draft_revision/active_version从同一响应一起替换；已显示更高版本时不回退。后台列表由统一effect重读，保存弹窗不再等待列表网络结束。行内价格保存成功不提前解锁，失败仍保留输入。rowsForDraft复用原有选择模型构造逻辑；未修改后端、协议选择规则、价格计算或CAS校验。

新增受控回归先挂起真实旧列表响应，在该窗口编辑并保存4协议；保存确认后，在所有列表仍挂起时关闭重开必须显示+2，释放旧读后再次重开仍为+2，最后配置不再写入。旧二进制在此条件下保存后窗口无法关闭，见`.dev/private/ci-model-save/baseline.log`（1失败）；这证明保存确认仍等待列表的窗口，不等同于已取得原CI底层事件trace。

`fixed.log`/`fixed-report.json`覆盖原协议用例、旧的晚到列表真实409用例、新回归各3次，共9次全部通过（42.7秒，0失败/flaky/跳过）。编辑器仍冻结打开时的数据和CAS版本；原断言保留，不加重试、不延长等待。正式前端与内嵌二进制构建通过。`full.log`/`full-report.json`为修改后完整214项全部通过（993.9秒，16.6分钟），0失败/0flaky/0跳过。独立验收复用accept_request_diagnostics（gpt-6.1-sol/high），此前聚焦审查无阻断，最终报告增量核读后接受；代理未代跑测试，不估算未知Token费用。此前手动刷新及正则等证据仍分别属于各自版本，不混算本轮结果。

开发预览更新前备份`backup-20261218-144839`（PG dump、配置/数据与回滚镜像），仅重建网关开发应用，版本`dev-bcd547c-model-save-dirty-070655`。服务ready通过，`preview-check.json`确认刷新操作锁定/解锁、批量改名、选择保留、模型协议摘要与已保存协议一致；1440/390px无整体溢出，无页面错误和管理写请求。完整配置保持revision108、7渠道/15模型/13报价不变。未修改Silvermoon或生产，未回放客户请求或调用收费模型。本节为本地证据；新提交的GitHub两项foundation及其他检查结果以会话交接为准。
