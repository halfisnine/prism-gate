# 管理员登录审计 · LA-001

日期：2026-12-15。基线：`codex/pricing-workflow-simplification` 的 `d190d23` 后工作树。约定见 [admin-login-audit.md](../workstreams/admin-login-audit.md)。

## 实现与验证

- 主动登录改用已认证POST session，事务落库 `admin.login` 后成功；GET session保持只读，刷新/会话恢复/普通请求不写入登录审计。
- 连接来源只取socket peer IP，不存端口、不读未信任转发头、不记录Key/认证头。审计页中文操作、对象、来源、时间沿用四列及标识详情。
- 审计写入不改变配置/草稿/Key版本；失败返回503、不保存前端登录态。无效/缺失/上游凭证无成功事件，未改鉴权算法或引入服务端会话。
- 前端正式构建、内嵌Go构建和生成契约检查通过。
- domain/store/httpapi三包race测试，初轮402个测试事件通过，新增SQLite持久化用例因同时打开第二个独立实例触发目录独占锁而失败（子用例与父用例各一次失败事件）。测试改为实际关闭重开验证；聚焦重跑含SQLite/PostgreSQL共3个测试事件全部通过。按最后结果404个不同测试事件全部通过，0未解决失败、0跳过。
- PostgreSQL使用现有共享服务上的随机独立测试库，跨两个store连接验证持久审计、无配置变更和集群身份失配拒绝写入；不写现有预览业务库。SQLite验证真正关闭重开，HTTP注入审计写入失败后回滚及重试。
- 浏览器10个用例全部通过、0失败/跳过，真实API和每例隔离SQLite。含新增2例、既有foundation/审计分页/状态页，覆盖错误Key、主动登录、刷新、退出重登、网络/503失败、重试、配置不变、分页及1440/390截图与nowrap。
- 随后CI修复及旧测试登录请求契约调整完成后，全部176项浏览器回归通过、0失败/跳过，见 [PR-10-BROWSER-FIXES.md](PR-10-BROWSER-FIXES.md)。

工件：`.dev/private/login-audit/` 的 `go-race.jsonl`、`go-race-summary.json`、`store-recheck.jsonl`、`go-final-summary.json`、`browser-report.json`，截图 `results/`。早期测试基础设施失败保留，不计为通过；使用修复后逐项最终结果。

## 独立验收与交付

独立验收 `gpt-6-luna / medium`，1轮，只读核对代码与既有证据，结论接受；未执行测试、未扩展账号/失败登录/代理信任功能。无可靠usage，不估算Token或金额。

预览已备份原PostgreSQL、私有配置/数据和旧镜像，并更新为 `dev-d190d23-pr-ci-audit-fixes-dirty-112748`。实际浏览器主动登录新增一条审计、刷新无重复；1440/942/390宽度单行显示，日志页可访问、页面无JS错误；除有意的登录审计外未进行写入/收费拨测。完整配置与更新前一致，revision93、5渠道/12模型/9报价。连接经容器代理显示172.20.0.1，符合只记录连接来源的边界。工件 `.dev/private/pr-ci-audit-fixes/preview-verification.json` 和 `preview-login-audit-*.png`。应用打开预览请求返回queued，不冒充已实测Windows入口。上述验证完成时尚未提交、推送。
