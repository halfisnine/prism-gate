# 请求中断持久诊断（2026-12-17）

用户确认三段链路关联、分阶段耗时、取消与读写事实、完整异常正文和用量依据。仅开发及隔离验证；不授权生产重启、部署或收费模型重放。Prism Gate沿用codex/channel-quality，Silvermoon从已核实合并的最新origin/custom/main建立20261217_request-diagnostics。

## 契约

- 各层生成自己的请求ID，记录入口关联ID、Silvermoon请求ID、Prism Gate请求ID及供应商响应ID。外部传入ID只作不可信关联值，长度/字符有界；不用于鉴权或替代本地身份。不向供应商转发内部关联头。
- 事件记录UTC时间和本进程单调耗时；有界保留开头和结尾，记录丢弃数。事件区分入站取消、本地deadline、供应商读取失败、调用方写入失败和主动清理；只记录本层观察，不推断客户动机。
- 记录读取正文、参数解析、Token计算、转发与连接、响应头、首次业务事件、首次非空白有效内容、最后收发、正常终止、usage及计费来源。心跳/角色/空格不当作实际文本；工具及多模态内容分别识别。
- 原始客户正文归Silvermoon，实际供应商正文归Prism Gate；异常时gzip二进制独立表保存，单份原文最多8MiB，超限拒绝行为保持。成功仅摘要；异常请求及异常attempt保存完整允许正文。结构化参数独立于32KiB历史片段。
- 诊断摘要和正文分开持久化、按ID精确关联，管理认证只读查询、no-store；旧快照API兼容。摘要不携带原始认证值；既有原始报文策略保持。查询压缩正文有解压上限及校验值核对。
- 请求记录与异常正文目标保留7天；总容量有独立预算，正文队列有界、压缩并发有界、预算不足显式状态；诊断故障不得改变转发、路由、Key或结算。普通日志不被大正文预算挤掉。清理不删除业务、配置和计费记录。
- 初期摘要数据库预算128MiB、正文数据库预算512MiB为可配置开发起点，生产须按流量及空间核算，不等同已保证7天容量。达到预算不静默丢失：保留摘要中的未保存状态及健康计数。

## 顺序与验收

1. RD-001 Prism Gate：事件/关联/流统计、gzip正文存储与独立预算、管理员查询、7天清理。SQLite与真实隔离PG验证全8MiB、尾部参数、持久化重开、过期、预算、损坏/越权；模拟SSE验证空白/工具、调用方取消/供应商断开/本地超时/慢写，已有调度语义保持。自测并独立验收后进入下一项。
2. RD-002 Silvermoon：入口中间件及各阶段埋点、内部关联头、完整客户JSON原文、结束与计费事实、持久化查询；SQLite/MySQL/PG新建及旧库升级/重复迁移矩阵，真实HTTP取消与异常写入测试。独立验收后进入集成。
3. RD-003 集成：Nginx配置模板及轮转、跨两应用隔离模拟链路、只读诊断工具、重启持久化/过期及存储失败验证，更新开发预览前备份业务数据。生产零改动；无供应商后台依赖，不声称能知道客户内部取消原因。

状态：RD-001、RD-002、RD-003开发、自测及独立验收均通过；两应用开发预览已备份更新并验证，生产未部署。实际证据记入docs/evidence/REQUEST-DIAGNOSTICS.md；通过前不勾选交付。

## 使用与部署边界

开发启用后，请求日志详情新增默认折叠的“持久诊断”；展开才读取当前网关的摘要，不把完整正文载入浏览器。表格行保持单行，窄屏在区域内横向滚动。旧记录不存在时明确提示采集缺口，不将缺失解释为请求成功。

跨层查询使用 `python3 scripts/request_diagnostics.py <请求ID> --prism-url <网关地址> --prism-token-file <私有凭据文件> --silvermoon-url <银月地址> --silvermoon-token-file <私有凭据文件>`。凭据文件要求0600；支持网关首次访问JSON中的prismgate_admin_key、Silvermoon JSON中的token或单独令牌。工具只读，不重放模型请求、不跟随重定向；普通输出是摘要。确需原文时增加`--body-dir <0700目录>`，下载后核对长度/SHA256，以0600独占创建，不覆盖已有文件。`--nginx-log <本地JSONL路径>`同时扫描对应轮转及.gz文件。原文可能包含客户敏感数据，gzip只压缩、不加密，应沿用受控磁盘、备份与管理员访问策略。

`.dev/diagnostics/nginx.conf.template`是本地隔离验证的完整配置，**不是可直接覆盖生产的配置**。生产需将log_format、专用access_log及覆盖X-Diagnostic-Trace-ID的规则合并到已有入口，保留原TLS、鉴权、路由及超时设置。Silvermoon现有响应ID头为X-Oneapi-Request-Id，Nginx从对应upstream头记录关联；不要求客户读取新头。轮转示例使用专用`/var/log/nginx/silvermoon-diagnostic.jsonl`，需同步调整access_log路径，合入现有轮转规则且避免重复匹配。只记录路径，不记录查询字符串、Authorization或Cookie。

默认两应用各有128MiB摘要/512MiB压缩正文逻辑配额；不包含索引、数据库页、WAL和备份开销，不是磁盘硬配额，也不保证任何流量下均留满7天。达到正文配额时保留明确未保存状态；摘要队列或摘要配额不足可能产生采集缺口，查询及健康计数需共同判断。Prism Gate配置`limits.diagnostic_summary_bytes`、`limits.diagnostic_body_bytes`；Silvermoon用`REQUEST_DIAGNOSTIC_SUMMARY_BYTES`、`REQUEST_DIAGNOSTIC_BODY_BYTES`。两边单份原文8MiB，gzip大小随内容变化，不承诺固定压缩率。

Silvermoon内部关联默认只信任精确peer origin `http://prism-gate:8080`；不同内部地址通过`REQUEST_DIAGNOSTIC_PEER_ORIGINS`逗号分隔配置完整origin。仅明确内部peer注入关联头，供应商请求无内部关联头。现阶段不提供远程Nginx日志拉取或部署操作；CLI的Nginx读取针对运维提供的本地日志文件。

历史中已经截断的原文无法补回；上线前的故障也不会自动生成这些记录。新采集能确定各层观察到的先后与中断事实，不能仅据此证明客户内部操作、供应商内部故障或网络设备根因。此次不调整重试、Key状态及计费决策。
