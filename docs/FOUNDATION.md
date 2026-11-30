# 第一阶段交付：服务基础与正式后台

2026-11-30报价补充：缓存读/写以可空十进制价格表达独立启用；null为关闭，对上游报价省略对应缓存倍率，已填写0为启用零价。输入/输出或按次发布校验保持；见[本轮证据](evidence/UI-MODEL-015.md)。

2026-11-30当前登录行为已调整：当前标签页sessionStorage保留登录，刷新重验后恢复，退出/401清除，不写localStorage；下文PG-001原验收是历史记录，详见[本轮清单](workstreams/console-refinements-ui.md)。

后续进展：本文件保留 `d4eac39` 基础交付记录；新增业务 DTO、全局设置草稿写入和事务审计见 [PG-001](evidence/PG-001.md)，不按下方历史只读能力推断最新接口。

新增进展：PG-009请求日志与概览已独立验收，PG-010 Chat/Messages/Gemini JSON/SSE已独立验收；PG-011 Responses JSON/SSE及持久续接已独立验收（见对应证据）；共享PostgreSQL与同机集群已由PG-013独立验收，见文末。

PG-012新增已独立验收：正式渠道/模型发现选择、Key显式拨测、公开原生模型列表和silvermoon报价；活动版本/ETag与真实同步预览。见[evidence/PG-012.md](evidence/PG-012.md)，不以下方最初空集合描述推断当前行为。独立验收状态在证据中记录。

此前进展：PG-008最终错误规则与正式编辑器已独立验收（见对应证据）。Chat非流式已在PG-006验收；PG-007加入明确欠费自动停用及有限Key重试（见对应证据，独立验收状态单独记录）。下方为最初基础阶段的历史范围，不代表当前接口能力。

日期：2026-11-26。对应 `ALIGNMENT.md` 第 1 阶段；完整产品尚未完成，不应用于正式模型流量。

## 已实现

- Go 1.26.10 固定镜像工具链，通过项目自己的 `.dev/run` 运行。纯 Go SQLite，构建后二进制不依赖 CGO、Node 或数据库服务。
- `init-config`、`serve`、`healthcheck` 命令；严格 YAML 字段及单文档校验、随机凭证生成、配置保护参数校验、监听失败报错及 SIGTERM 排空。
- 两个固定上游槽位和一个管理员 Key。凭证要求各不相同、32–512 字节、无空白；摘要及恒定时间比较；多个不同认证值拒绝。管理端只接受 Bearer；上下游角色隔离。
- SQLite 单实例仓储：目录锁、两个数据库、WAL、schema 版本检查、初始草稿/配置版本、活动指针及重启恢复。业务实体仍为空，尚无修改操作。
- `master.key` 首次生成并保留；已有配置库缺失主密钥时拒绝启动。后续下游秘密加密尚未实现，当前没有下游 Key 导入/保存功能。
- 正式中文后台位于 `web/`，嵌入二进制；真实鉴权、只读数据加载、退出、刷新重新登录、紧凑八页导航和手机布局。尚未实现的配置页显示当前空库及功能状态。
- 系统资源每 30 秒采样并缓存，不做频繁轮询、不逐请求采集资源、不引入 Redis 或监控服务。这里只展示 Go 堆分配与协程数，不能将堆分配当作 RSS。

## 实际接口

管理接口统一为 `Authorization: Bearer <管理员 Key>`；成功 `{data: ...}`，失败 `{error: {code, message}}`。

| 路由 | 当前行为 |
| --- | --- |
| `GET /api/admin/session` | 验证管理员、返回角色和上游槽位名称，不返回凭证 |
| `GET /api/admin/draft` | 读取持久草稿 revision、基准版本、空实体集合及默认调度/超时 |
| `GET /api/admin/releases` | 真实版本列表，降序游标分页，默认 50、最大 100，末页 `next_cursor=null` |
| `GET /api/admin/overview` | 真实草稿数量及活动版本；请求指标为空 |
| `GET /api/admin/runtime` | 当前实例、活动版本和缓存资源；显式能力标志 |
| 其他管理写操作 | 验证管理员后 `501 feature_not_implemented`，没有写入副作用 |
| `GET /healthz` | 进程存活 `200`，不表示推理就绪或持久库正常 |
| `GET /readyz` | 第一阶段始终 `503 not_ready` |
| `GET /v1/models`、`GET /v1beta/models` | 上游认证后返回空集合；不是模型发现或转换实现 |
| `GET /api/pricing` | 公开返回初始空报价及活动版本；非最终 silvermoon 兼容报价契约 |
| `POST /v1/chat/completions`、`/v1/responses`、`/v1/messages`、`/v1beta/models/{model}:generateContent` 或 `:streamGenerateContent` | 上游认证后按 OpenAI/Anthropic/Gemini 对应错误结构返回 `501`；不调用下游 |
| `/admin/` | 内嵌静态入口；管理数据全部需认证 |

上游接受 Bearer、`x-api-key`、`x-goog-api-key` 或 Gemini query `key`；凭证冲突、非法 query 均拒绝。静态页面和管理数据不包含启动凭证明文。本阶段尚无推理快照；未来仍遵守用户已确认的原始错误、正文及认证头保存要求。

`docs/openapi.yaml` 定义当前管理读取契约、分页和错误。Money、草稿/即时状态条件更新是明确标记为 planned 的预留 schema；实体编辑、价格精度、发布/回滚及批量部分失败契约在第二阶段补齐，不能把这些 schema 视为已实现写接口。

## 运行与数据边界

- 启动配置通过私有本地文件提供；相对路径以配置文件目录为基准。当前监听 HTTP，下游 HTTPS 与数据库连接尚无实现。
- `config.sqlite` 保存初始版本及草稿；`logs.sqlite` 当前只初始化 schema 版本，尚无日志记录/清理能力。
- 主密钥、数据库和健康检查 Unix socket 采用私有文件权限。SQLite 同一目录重复进程拒绝启动；文件锁不等于共享数据库的多实例能力。
- 仓储接口与 SQL 实现隔离；PostgreSQL 配置语法可校验，但服务明确拒绝该驱动，待第 5 阶段实现并验收。
- 默认资源及超时保护值已进入启动配置，推理相关限制尚未执行；业务初始策略为 3 Key、5/180/120/900 秒，当前仅供读取，不能据此宣称调度/超时引擎已完成。
- 尚未提供生产镜像和 Compose；Docker 当前用于工具链以及二进制隔离启动检查。

## 本地验证记录

以下均对当前源码/实际二进制完成，GitHub 工作流尚未执行：

- 正式前端 TypeScript 检查及 Vite 生产构建通过。
- 管理 OpenAPI 3.1 经 Redocly 校验有效；5 项提示对应未实现操作无成功响应及未使用的第二阶段预留 schema，未伪造成功接口消除提示。
- Go `vet`、`test -race -count=1 ./...` 通过；覆盖配置与凭证边界、SQLite/WAL/权限/锁/重启、较新 schema 拒绝、版本分页、协议错误结构及状态缓存。
- 真实二进制进程检查通过：独占生成配置、健康 socket、受保护 API、内嵌页面、重复进程拒绝、重启主密钥/草稿保留、SIGTERM、退出后清理 socket。
- 正式后台两个 Playwright 联调用例通过，使用真实 Go 服务和临时 SQLite；覆盖错误登录、上下文读取、刷新退出、无持久凭证、移动端导航及未实现能力响应。
- 在 `1 CPU / 512 MiB`、无网络、只读根文件系统的工具容器内，实际二进制初始化、启动、健康检查及正常退出通过。这是空服务启动检查，不是 512 MiB 与其他应用共存或并发流式压力的证明。
- 静态原型保持独立，本次未修改其代码；先前 23 项原型验收不作为服务端验收依据。

## 下一阶段

依次实现有明确 DTO 和服务端校验的渠道、Key 导入、模型与精确报价、请求头/IP、草稿及原子发布/回滚、即时状态 revision 和审计，再接 Chat 非流式欠费闭环。其余 SSE、Responses、Messages、Gemini、silvermoon 同步、共享 PostgreSQL、资源压力与 Compose 按既定阶段验收。

## PG-013已验收

共享PostgreSQL、跨节点权威版本/状态确认、维护凭证轮换、旧版本/IP/秘密保留回收与正式页面已实现，已独立验收。详见 [PG-013证据](evidence/PG-013.md) 与 [集群操作](CLUSTER.md)。单机双进程证据不代表跨VPS、部署或性能结论；这些保留给PG-014/PG-015。


## PG-014：资源与恢复

本项已通过独立验收（`b14f274`），见PG-014证据。新增请求/失败正文7天、审计30天读取边界与有界清理；SQLite日志页/WAL预算、PostgreSQL共享预算；离线`backup`/`restore`及校验；低频资源、磁盘、节点摘要与按需审计正式页面。配置schema8、日志schema3，旧版本不得忽略版本号降级运行。操作及限制见[OPERATIONS.md](OPERATIONS.md)。资源实验仅为本应用受限容器，不能声称是实际512MiB/1GiB共享主机或跨VPS验证。

## PG-015：部署包与最终联调边界

运行镜像、单/双实例Compose、Nginx不重放模板及操作说明已实现，见[DEPLOYMENT.md](DEPLOYMENT.md)。本地干净镜像构建、6组实际Compose/Nginx/排空、9组同机双容器真实PostgreSQL故障和完整25项正式UI通过；证据及独立审查状态见[PG-015](evidence/PG-015.md)。下方早期“尚无生产镜像”等陈述仅为第一阶段历史。真实silvermoon/指定客户端全链路、跨VPS及GitHub实际运行仍缺外部证据，不声明首期全部完成或生产可用。

2026-11-28更新：UI-001～005五页前后端已逐项独立验收；当前导航七项，Key池并入渠道管理。数据schema4兼容旧版本，N:M分层调度、Responses稳定关联、实际路由日志、可展开有界草稿原值差异、24小时/7天轻量概览已实现。实际策略和证据见[MULTI-CHANNEL-PLAN.md](MULTI-CHANNEL-PLAN.md)与[本轮计划](workstreams/multi-channel-ui.md)；旧阶段状态不代表当前能力上限。联合回归和预览交付结果单独记录，不改变PG-015外部验证缺口。

2026-11-28模型故障切换更新：FO-001～003已逐项独立验收。业务schema5（区别于配置库schema8/日志库schema3）支持每模型四预算、legacy显式迁移、跨渠道执行、四协议SSE/Responses固定身份，以及真实日志/最终请求和实际尝试分开统计。正式模型基本配置与Responses提示、错误规则及手机交互已交付，见[FO-003证据](evidence/FO-003.md)。运行4181预览仍为旧镜像，候选仅隔离验证；外部交付边界不变。

2026-11-30错误处理配置化ER-001～003已顺序独立验收：schema6渠道欠费规则包含可编辑预置、关闭无后门、旧配置迁移；正式双分区/无副作用规则测试/日志带入及全局最终消息简化已交付。最终Go去重478项通过、正式浏览器46项通过、进程smoke及真实PG双进程9组通过，见[专项清单](workstreams/error-processing.md)与[联合证据](evidence/ER-003.md)。本地提交，未推送；用户随后授权更新原4181预览，已构建替换同名容器并验证数据保留和实际页面，见[ER-PREVIEW](evidence/ER-PREVIEW.md)。
