# PR #11 渠道界面回归修复

基线为`45fa0b7`，原分支`codex/channel-quality`。用户提供两轮GitHub浏览器结果：5失败/207通过、6失败/206通过。只修复既有浏览器测试，不更改产品代码、配置、未保存保护、定价或转发；Silvermoon无改动。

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

产品源码未变，现有开发预览无需重建；没有生产操作或业务配置写入。最终提交与远程检查结果以会话交接为准，不将本地测试通过等同于GitHub CI通过。

## 正则超时用例的速度依赖修正

用户后续CI在`874839b`上211项通过、仅`bulk-workflow-discovery.spec.ts`一项失败：目录搜索期待“耗时过长”，但没有alert。旧用例通过让某个正则匹配特定文本来期待超过1秒；此条件会随浏览器引擎优化及机器速度变化，不是确定的超时前置条件。在限时内完成的搜索本来不应显示超时错误。

仅修改上述用例：在其独立page的初始化脚本中包装原生Worker，对安全标记查询不投递任务，其他查询及Worker创建/消息仍使用原生实现。由产品已有的真实1秒定时器终止该Worker并显示超时，测试同时断言：两个入口均提示、确实终止对应Worker、添加按钮禁用、正常查询恢复且错误清除。普通/非法正则、渠道内映射过滤、跨筛选勾选、单行和不写配置等原检查保留。移除依赖实际慢匹配的样本，不增加更大输入、不延长测试等待、不加重试；产品搜索和超时实现未变。

本轮证据位于`.dev/private/ci-regex-timeout/`：`repeat.log`及`repeat-report.json`为同一完整用例独立重复5次全部通过（52.9秒，0失败/0flaky/0跳过），每轮均验证发现与目录两种入口。容器、真实服务与独立SQLite测试方式沿用上轮；命令为`node node_modules/@playwright/test/cli.js test tests/bulk-workflow-discovery.spec.ts --repeat-each=5 --workers=1 --reporter=list,json --output=../.dev/private/ci-regex-timeout/repeat-results`。`related.log`及`related-report.json`为相关发现、会话缓存、候选选择与分组目录4项全部通过（29.7秒，0失败/0flaky/0跳过），命令为`node node_modules/@playwright/test/cli.js test tests/model-discovery-picker.spec.ts tests/discovery-selection.spec.ts tests/price-group-scope.spec.ts --workers=1 --reporter=list,json --output=../.dev/private/ci-regex-timeout/related-results`。独立验收复用accept_request_diagnostics（gpt-6.1-sol/high）一轮聚焦复核接受，代理未跑测试。本轮不把上一版本的212项本地通过当作修改后的完整重跑结果。
