# ER-JSON-EOF 验证记录

2026-12-13，基线 `b043323`。范围与验收条件见[专项清单](../workstreams/json-error-recovery.md)。

## 诊断与实现

用户提供的下游request id与本机日志 `584d031e68de200793cf795162d9c7a4` 尝试快照完全一致。原响应503，头为text/event-stream，正文实际是完整218字节JSON，包含model_not_found；旧代码记录unexpected EOF并最终返回502 gateway_internal_error。SSE解析器对缺少事件结束标记的普通JSON也会生成此EOF，不能笼统归因于链路断开。

在未提交响应的尝试结束后，恢复受限的完整结构化HTTP错误JSON，再走原有分类、调度和最终错误规则。要求400～599、unexpected EOF、无取消/超时/协议或资源限制、无压缩、UTF-8与JSON有效、总正文不超过32KiB、现有适配器确实提取错误字段。SSE前缀捕获不完整则拒绝。原错误单独保留到Attempt.Error，日志仍存原正文、响应头及读取错误；不修改旧日志。

未新增错误/欠费匹配器，未改变已配置的故障切换触发项、预算、Key状态CAS、Responses续接或已提交流的禁止切换边界。

## 主线程测试

私有工件位于 `.dev/private/json-error-recovery/`，不提交配置、凭据、数据库或原始请求内容。

- targeted.log：`go test -race -count=1 -v ./internal/gateway -run 'Test(RecoveredJSONError|JSONErrorRecovery)'` 通过，五组专项、50个子用例。
- TestRecoveredJSONErrorFourProtocolsFailover：四协议×流式/非流式×错误SSE类型、普通JSON缺chunk结束、SSE类型缺chunk结束，24种真实HTTP组合；正确分类并进入备用渠道，未泄漏中间错误，不误停Key，证据保留。
- TestRecoveredJSONErrorFinalRulesAndExhaustion：legacy、关闭模型切换、候选耗尽、关闭规则；分别命中model_code、routing_exhausted或原文透传。耗尽时503 model_unavailable及用户自定义提示正确。
- TestJSONErrorRecoveryRejectsUnsafeBodies：18种边界，包括部分JSON、无错误封装、空错误、过大、仅采集前缀、多JSON文档、无效UTF-8、压缩、200状态、已提交流、取消/超时/各类限制及其他读取错误。
- TestRecoveredJSONErrorQuotaRequiresCompleteEvidence：完整且原规则确认欠费才停首Key并换Key；不完整正文保持502且不停Key、不重试。
- TestRecoveredJSONErrorResponsesContinuationKeepsOriginalRoute：流式与非流式续接仍固定原渠道、目标及Key；只调用一次，保留原模型错误分类。
- go vet与契约生成一致性检查通过；正式前端TypeScript/Vite构建通过，已有大包提示仍存在，无前端源码变更。

- go-race.log：`CGO_ENABLED=1 PRISMGATE_DEV_IMAGE_SOURCE=official .dev/run go test -race -count=1 ./...` 全包通过，包含gateway、httpapi、requestlog、store等；最后补充的两种Responses续接用例已单独以竞态方式通过。

独立验收：gpt-6.1-sol/high第1轮只读聚焦审查接受，未发现需修复项；检查完整diff、边界及测试日志，无重复全量测试。

## 预览交付

- 实现提交 `22e573f`；已更新原预览 `prismgate-dev-prismgate-1`，运行版本 `dev-22e573f-json-error-recovery`。
- 更新前已备份项目数据库、私有配置、数据和回滚镜像；更新前后完整业务配置相等，revision55、6渠道、51模型、48报价。未把上轮音频交付时的旧备份当成本轮基线。
- healthz/readyz均200；真实浏览器核对运行版本、批量映射桌面/390px、模型定价和请求日志页面通过，writes=[]、errors=[]。工件 live-verification.json、live-logs.png 等。
- 通过管理API复核原日志584d…7a4仍保留502及response_read_failed，未重算历史。修复只影响后续请求。
- 未为验证重放用户真实付费请求；错误返回与切换行为的动态证据来自模拟下游的真实HTTP/socket测试，不宣称已完成哈吉米生产请求复测。
- Codex已提交打开日志预览的请求；虚拟机服务与实际无头浏览器已验证，用户Windows侧转发未实测。

费用与网络：主线程直接执行程序测试；独立验收按专项清单使用gpt-6.1-sol/high及最小上下文。使用本机已缓存固定官方工具链与本地依赖，无新增外部下载或代理切换；无可靠账单不推测Token或金额。
