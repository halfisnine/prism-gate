# ER-REQUEST-ID 验证记录

2026-12-13 UTC，基线 `0eb3ca4`，分支 `codex/pricing-workflow-simplification`。约定与验收条件见[专项清单](../workstreams/error-request-id.md)。

## 实现

推理引擎在最终分类、规则选择及重试结束之后，调用 `finalerror.WithRequestID` 将现有日志ID加入错误根对象 `request_id`，并在协议消息末尾追加 `（请求编号：ID）`。本期无X-Request-ID。普通JSON、引擎内入站失败、本地错误及流式最终事件使用相同编号。原生错误仅编辑消息和根request_id，其他字段原文保留；下游原来的request_id留在原始证据中。

SSE只替换错误事件data，多行JSON压缩成一条data行，保留事件名、id、retry、comment和LF/CRLF/CR边界；Responses生成事件保留sequence_number并携带request_id。新增装饰内存预留及不足时的有界错误返回，已提交状态/成功前缀、取消和写失败边界沿用。分类、停Key、重试与Responses身份选择不使用装饰后的正文。

## 主线程自动测试

私有工件目录 `.dev/private/error-request-id/`，未提交凭据、数据库、原始业务快照或临时脚本。

- `focused.log`：竞态模式下四协议×7种错误位置，共28种HTTP组合通过；分别覆盖原生JSON、规则JSON、入站、本地、提交前原生SSE、提交后原生SSE和提交后规则SSE。测试明确断言实际协议，Responses验证序列号；正文ID与Metadata一致，原始错误与最终快照保持各自事实，不新增Key状态变化。
- 同文件覆盖可查询日志/历史不变、原生字段和数字原文、下游request_id替换及重复/转义键、Responses根/嵌套error、无效/成功正文保护、SSE三种换行及装饰内存耗尽。后续补充的多行JSON压缩断言包含在以下全量运行中。
- `go-race.log`：`CGO_ENABLED=1 PRISMGATE_DEV_IMAGE_SOURCE=official .dev/run go test -race -count=1 ./...` 全部包通过，退出码0，包括gateway、httpapi、requestlog、snapshot、store。原有欠费/故障切换/续接、大原生JSON/SSE及资源释放检查通过；旧原文比较先严格检查且去除本期两项新增内容，再继续逐字节断言，未放宽其他原文要求。
- `vet.log`、`contracts.log`：Go vet及契约生成一致性检查通过，退出码0。OpenAPI YAML可解析，五个推理接口说明已补正文编号与范围。
- `frontend.log`：正式前端TypeScript/Vite构建通过；无前端源码变更，沿用已有大包提示。后端及预览内嵌本次正式构建。

独立验收：`gpt-6.1-sol/high`，最小上下文，第1轮接受，未发现当期AC问题；查阅相关diff、新文件、上述证据和资源/流式保护，未重复全量测试。结论覆盖源码及自动测试，以下预览由主线程执行。

## 预览交付

- 已备份项目PostgreSQL数据库、私有配置/数据及回滚镜像；更新前后完整业务配置相等，revision55、6渠道、51模型、48报价。
- 已更新 `prismgate-dev-prismgate-1`，版本 `dev-0eb3ca4-request-id-dirty-160807`，虚拟机入口继续为127.0.0.1:4181。healthz/readyz均200。
- 在运行中的预览发送一次已认证的无效JSON，本地返回400，实际下游调用次数0。正文request_id为 `83b636af0ab901b1feeb17f490330b54`，可见提示带同一编号，响应头无X-Request-ID。
- 通过实际管理API用上述ID筛选出唯一记录，详情attempts=0、status=400，最终快照upstream_response与用户收到的正文完全相同。证据 `live-error.json`。
- 实际无头浏览器在正式日志页输入此ID并筛选，打开唯一详情、核对编号与复制入口；无页面错误、无管理写操作，业务配置再次比对相等。证据 `live-verification.json`、`live-log-detail.png`。
- 未重放任何真实付费推理调用；下游错误、切换与协议组合来自本地模拟服务HTTP测试，不宣称完成Silvermoon客户端生产端到端验证。原Windows客户端转发未另行实测，沿用原预览映射。

源码及预览已更新，本次变更尚未提交或推送。网络使用本机缓存的固定官方工具链、镜像和已有依赖，无新增下载或代理切换；独立验收1次，无可靠账单不推测Token数或费用。
