# PrismGate · 棱镜网关

2026-12-29 修正模型异步生成报价时的正式报价输入锁，并补强真实 409 后手工金额保留的确定性回归；不改变计费或保存语义。见[修复记录](docs/workstreams/pricing-generation-input-lock.md)。

2026-12-28 请求日志新增 Silvermoon 请求 ID 完整值精确筛选，复用已有诊断关联索引，与现有条件组合分页；不新增日志存储或改变保留期。见[专项约定](docs/workstreams/log-caller-request-id.md)。

2026-12-25 请求日志保留期改为管理员在系统设置动态维护，默认7天、可设1～365天，统一作用于日志/失败快照/持久诊断及已保存正文；缩短需确认，超期停止展示并分批清理，延长不恢复已删除数据，审计仍30天。见[专项约定](docs/workstreams/log-retention.md)。

2026-12-25 请求日志模型名筛选默认支持前缀，并可切换精确匹配；历史对外名称、分页、组合筛选及本页CSV保持一致，旧API未传匹配方式时仍精确匹配。见[专项约定](docs/workstreams/log-model-prefix.md)。

2026-12-24 用户要求模型与报价的公开模型名称列支持升降序，便于集中查看相近名称并勾选删除；在分页前排序，保留原默认顺序、跨页选择与未保存保护，详见[专项约定](docs/workstreams/model-name-sort.md)。

**项目已上线。** 后续开发、配置指导、排障与交付须考虑现有生产调用、数据兼容、即时生效范围及备份回退；开发和预览验证不等于生产发布或验证。具体长期要求见 [已上线项目的生产约束](AGENTS.md#已上线项目的生产约束)。下文历史待部署/待验证记录保留当时语境，不代表当前尚未上线，也不因已上线自动转为验收通过。

2026-12-24 已实现“诊断正文增强与 Key 自动停用保护”：异常响应保留头16KiB／尾48KiB预览，8MiB以内按条件gzip保存，日志详情支持按需全文搜索、字节定位、复制与原文下载；单Key可保存“禁止自动停用”，默认关闭，人工启停与原有有限切换继续。范围、验证及开发预览交付状态见[版本开发文档](docs/workstreams/diagnostic-bodies-key-protection.md)。

2026-12-24 已映射目标选择后自动载入当前渠道对应的对外模型、正式报价和参考参数；多对外映射分别列出，重复添加保留本次编辑，保存沿用原配置保护。见[CMF-003](docs/workstreams/channel-mapping-search.md#cmf-003-已映射目标带入已有配置2026-12-24)。

2026-12-23 渠道模型发现／价格目录增加“仅看已映射”，限定当前渠道；渠道管理增加对外名／本渠道下游名搜索，分页前组合筛选，搜索自动展开、清空恢复。见[专项设计与验收](docs/workstreams/channel-mapping-search.md)。

2026-12-23 已确认心跳阶段保留故障切换：合法心跳首次以HTTP 200／SSE发送；仅心跳阶段沿用既有触发与预算，业务事件输出后固定调用；日志区分HTTP提交与业务输出。开发及验证进度见[专项对齐与实施记录](docs/workstreams/sse-heartbeat-failover-alignment.md)，覆盖前一日“心跳发出即禁止切换”的边界。

2026-12-22 用户确认 SSE 心跳立即转发并 Flush，心跳不取消首业务超时，输出后禁止重放；兼容心跳后完整裸 JSON 错误并进入既有分类/文案链路。见[专项约定](docs/workstreams/sse-heartbeat-errors.md)。

2026-12-15 操作审计增加操作类型/时间范围筛选及首页、上一页、下一页，使用真实筛选游标，保持紧凑单行与30天保留。见[专项约定](docs/workstreams/audit-query.md)。

2026-12-15 用户新增管理员登录审计：主动成功登录由服务端记录，刷新及会话恢复不重复记录，沿用操作审计入口。见[专项约定](docs/workstreams/admin-login-audit.md)。

2026-12-15 用户确认可选报价项按来源、正式报价与本次编辑按需显示，明确0保留，支持“添加报价项”；阶梯按整表并集保留列，仅调整展示。见[专项设计](docs/workstreams/optional-price-visibility.md)。

2026-12-15 用户确认多时长缓存写作为正式报价，普通/1小时/12小时分别保留、分别同步，旧统一价保持；覆盖旧缓存写参考单选规则。见[专项设计](docs/workstreams/cache-write-durations.md)。

2026-12-15 渠道 / Key 拨测的下游模型改为可搜索下拉并保留手工输入，沿用渠道模型发现缓存，已有值可直接展开完整清单换选；拨测中锁定模型。见[专项约定](docs/workstreams/probe-model-picker.md)。

2026-12-15 用户确认缓存参考默认读首项、写末项；已保存的手选优先，阶梯统一采用共同可用的末项，见[来源默认规则](docs/workstreams/sub2api-pricing.md)。

2026-12-15 用户确认将阶梯作为正式报价能力，覆盖来源解析、逐档手动/权重定价、保存与银月条件表达式同步；固定报价兼容，保留整次分档语义及上下文指标。已按[专项设计与顺序验收](docs/workstreams/tiered-pricing.md)完成TP-001～003开发、自测和逐项独立验收，现有预览已更新；本轮尚未提交推送。

2026-12-14 Sub2API 不同缓存写入时长价格改为分别展示，已识别固定价保留；逐模型明确选择缓存写参考档位，选择随来源保存并纳入快照指纹，未确认时阻止自动生成报价。渠道/Key 分组沿用现有手工拆渠道方式，见[专项约定](docs/workstreams/sub2api-pricing.md)。

2026-12-14 新增 Sub2API 模型广场价格来源，支持按分组 ID/唯一名称获取、专属倍率、每 Token 单位换算、固定按量/按次和 JSON 导入；复杂计费逐行提示手动定价，沿用快照、正式报价及认证保护。实施和验证边界见[专项设计](docs/workstreams/sub2api-pricing.md)。

2026-12-14 各报价来源支持独立倍率，先乘来源倍率再按价格权重加权；统一倍率仅批量填入各来源，旧配置计算保持。见[本次设计](docs/workstreams/source-multipliers.md)。

2026-12-14 渠道管理与模型与报价增加跨分页“全选筛选结果”和批量删除；一次确认、一次事务保存生效，版本冲突或任一对象无效整批不删除。渠道删除保留模型报价及其他关联，模型删除保留渠道和Key，历史继续保留。见[专项设计与清单](docs/workstreams/bulk-delete.md)。

2026-12-14 用户确认日志筛选区紧凑美化及请求ID前缀检索：前几位/完整ID均可查，兼容大小写和首尾空格，匹配多条正常分页；时间范围直接展示，原筛选、导出和详情保留。见[专项清单](docs/workstreams/log-filter-prefix.md)。

2026-12-13 用户确认错误定位先在正文中提供网关请求编号：结构化 `request_id` 与可见错误提示使用同一日志ID，覆盖已进入推理引擎的普通/流式最终错误；保留原始证据及调度语义，本期不新增响应头。见[专项清单](docs/workstreams/error-request-id.md)。

2026-12-13 用户确认音频来源、可选正式报价及银月 ai/ao 表达式同步；旧报价保持、缺项不补零、表格保持单行，见[设计](docs/design/2026-12-13/audio-pricing.md)与[实施清单](docs/workstreams/audio-pricing.md)。

2026-12-12 用户确认优化模型选择→映射→定价→保存流程；来源价与参与计算分离，发现增加渠道计费方式与筛选，单目标显式一键生成报价、多目标保留参考规则、默认保留报价/新模型未定价。以[本次设计](docs/design/2026-12-12/pricing-workflow.md)和[实施清单](docs/workstreams/pricing-workflow.md)覆盖旧批量按钮/必填替换流程，其他业务保护延续。

2026-12-12运行概览：最近请求隐藏请求ID并保持紧凑单行，最近动态文字和时间同行；请求趋势改为带刻度及悬停/聚焦/点选数字的折线图。见[本轮约定](docs/workstreams/overview-compact-trend.md)。

2026-12-11 用户确认完整报价链路：下游兼容旧倍率/按次及可识别固定价格表达式，统一为元参考报价；正式报价直接以银月推荐的计费表达式同步，按当前实际站点比例1保证对应价格一致。移除出口换算界面，复杂表达式明确手动定价，保留历史币种与数据。覆盖历史出口换算及零输入限制，见[专项设计](docs/design/2026-12-11/pricing-sync.md)。


2026-12-11 用户确认按渠道类型设置全局欠费规则，渠道可选全局＋本渠道、仅本渠道或关闭识别；旧渠道默认保持原行为，本渠道优先，命中来源留存日志。见[专项设计](docs/design/2026-12-11/global-quota.md)。

2026-12-11 用户确认可信欠费业务错误码可独立识别：配置业务码时消息可留空，已有状态/非空消息条件仍AND；禁止仅HTTP状态判欠费，既有Key状态/重试及证据保护沿用。见[专项设计](docs/design/2026-12-11/quota-code-only.md)。


2026-12-11 用户已确认目标映射与统一定价设计：基本信息下设置“目标映射/定价”Tab，目标映射完整沿用现有内容/样式，仅移出报价，各Tab分别提供保存操作；定价Tab支持手动/权重定价及唯一正式报价。映射变化影响参考依据时提示重新定价，保留旧价和来源保护。同时细化五种批量处理及模型组定价，按MP-001→MP-002逐项交付；MP-001与MP-002均已通过开发、自测和独立验收，现有预览已更新并完成本机页面验证，见[本次设计文档](docs/design/2026-12-11/model-pricing-workbench.md)。

2026-12-11 批量处理方式澄清：跳过即本批不处理，追加到已有模型仅增加本行渠道/目标，报价按编辑意图更新；混合新建/跳过可直接采用建议价，需要时自动使用已有快照计算。见[行内定价增量](docs/design/2026-12-10/batch-inline-pricing.md#2026-12-11-混合处理方式下采用建议价)。

2026-12-10 批量定价追加确认：取消“明确写入”及行下展开表单，改为全屏表格内编辑计费方式和正式报价；价格操作固定在表格上方，支持批量设置与本行恢复，保存流程自动完成必要校验。见[行内定价设计](docs/design/2026-12-10/batch-inline-pricing.md)。源码、自测及独立验收已完成，预览交付证据见[IP-001](docs/evidence/IP-001.md)；数据行桌面/手机均保持单行，通过横向滚动查看。

2026-12-10 用户确认 NewAPI 批量文本替换映射及人民币参考定价：小数权重仅同类加权平均，建议价与手工正式价分离，同名逐行跳过/追加；支持来源自定义请求头并使用已确认的浏览器User-Agent；渠道与Silvermoon出口金额换算分开。已按用户确认设计完成两项源码开发、自测及独立验收；预览更新状态见专项证据。见[设计文档](docs/design/2026-12-10/batch-reference-pricing.md)及[专项清单](docs/workstreams/batch-reference-pricing.md)；覆盖旧“无渠道参考价格/分组折算”范围约束。

2026-12-09 操作审计改为中文操作类型与历史对象名称，完整 ID 和操作代码折叠保留；标题工具栏、28px 按钮和约32px记录行同步压缩。见[专项记录](docs/workstreams/audit-entity-names.md)。

2026-12-09 请求日志的列表、排障详情和执行时间线优先展示历史渠道/Key 名称，完整技术 ID 默认折叠，Key 筛选按名称选择；历史名称不随当前改名或删除变化。见[专项记录](docs/workstreams/log-entity-names.md)。

2026-12-08目标模型名称支持渠道级缓存搜索选择及手工输入；系统设置缓存默认20分钟，30项虚拟窗口可滚动全部清单，过期后台刷新并共享批量发现结果。以[MD-001](docs/workstreams/model-discovery-picker.md)为准。

2026-12-08渠道列表新增“启用状态”列，以开关代替开启/关闭文字按钮；确认后立即生效，停用范围为整个渠道。列表移除名称下次要说明，状态/操作列名与实际控件左对齐，普通行最小56px，展开箭头在按钮内居中，分页底栏参照模型页压缩为34px；阶段超时数字框和欠费规则按钮同步紧凑化。见[CS-001](docs/workstreams/channel-enable-switch.md)。

2026-12-08模型编排状态码字段紧凑化：状态码输入与恢复按钮同为30px并对齐，窄屏保留换行；匹配/调度规则保持；移除Token上限的勾选说明单独排在按钮行下，避免开关跳行。见[专项增量](docs/workstreams/model-composer-density-ui.md#2026-12-08-状态码输入与按钮对齐)。

2026-12-08模型页工具与底栏调整：刷新/定价筛选/报价同步预览上移，选中才显示批量改价；仅调整已定价模型，统计/分页底栏紧凑化。同时精简模型列表冗余统计、渠道入口改为“渠道设置”。见[专项计划](docs/workstreams/model-pricing-toolbar.md)。

2026-12-07用户补充渠道管理：同名追加紧凑表单补下游发现选择；定价仅开启后显示字段；新建渠道可在Key页签暂存凭据并随渠道原子保存；删除渠道一次完成模型解绑和Key成员移除，保留历史/日志/必要资源。以[专项计划](docs/workstreams/channel-management-refinements.md)为准，覆盖旧引用阻止删除规则。


2026-12-07用户确认可选定价（新增默认关闭，未定价可调用/发现，报价同步跳过）与渠道入口同名模型追加（保留首次公共配置及两层调度；新增权重1，优先级追加末尾）。按[专项计划](docs/workstreams/optional-pricing-model-merge.md)顺序交付；本条优先于历史价格必填要求。


2026-12-03前端产品英文显示名改为 **Silver Moon Gate**，覆盖登录/导航品牌、浏览器标题和预算说明；导航按长名称保持单行。内部标识、登录存储键及接口保持原契约。

2026-12-03用户确认同渠道目标优先级切换：模型的渠道关联可配置切换HTTP状态码（默认429/500/502/503/504）及移除输出Token上限；按优先顺序尝试，保留欠费/预算/流式与会话边界，JSON/SSE统一公开模型标识。范围及顺序验收见[专项清单](docs/workstreams/priority-targets.md)。 已完成后端与正式页面的逐项验收，原4181预览已更新并保留数据，见[交付证据](docs/evidence/PT-002.md)。


2026-12-02默认User-Agent更新：网关向服务商的请求默认使用用户指定的Windows Edge 158完整字符串；渠道自定义覆盖规则保留。范围、精确值及验证见[UA-001](docs/workstreams/default-user-agent.md)。

2026-12-02用户补充删除入口：渠道列表及模型与定价列表直接提供删除，编辑窗口共用确认弹窗；模型连同报价/路由关联移除，渠道存在模型或Key成员引用时阻止并明确列出处理方式。删除立即生效，沿用活动版本CAS、历史/日志与资源保留。执行及证据见[CD-001](docs/workstreams/config-delete.md)。

2026-12-02用户确认对话式拨测：渠道/Key与对外模型支持真实流式、多轮文本追问、停止及每轮诊断；关闭窗口清空会话，每轮日志继续保留。保留非流式与本次编辑/当前生效区别，执行与验收见[MT-003](docs/workstreams/streaming-probe-chat.md)。本条优先于历史单轮/非流式拨测描述。

2026-12-01用户确认Docker Hub发布：目标`vidbin/prism-gate`，全部检查及镜像验证成功后发布当次工件；main、版本标签、手动候选的规则与Secrets准备见[DP-001](docs/workstreams/dockerhub-publishing.md)。工作流实现不等于实际推送成功，真实结果以该项证据为准。

2026-12-01用户确认保存即生效：正式管理页面取消全局草稿/二次发布，保留内部版本与恢复；旧待发布内容单独保留，测试区分本次编辑与当前生效配置。当前执行见[IC-001](docs/workstreams/immediate-config.md)，优先于下文历史草稿/发布说明。


2026-12-01草稿测试已交付：渠道沿用已保存草稿拨测；对外模型增加草稿/已发布选择，默认草稿。草稿按已保存路由真实调用，保留有限切换，但不发布、不改变实际Key启停或写Responses会话；版本与日志明确区分。见[MT-002](docs/workstreams/management-testing.md#mt-002-对外模型草稿测试)。

2026-11-30请求日志筛选补充：桌面七项条件与操作按钮保持单行，按钮文字不换行；正式页面默认“全部请求”，切换来源立即筛选、重置恢复全部，使拨测记录直接可见。管理API缺省仍为业务请求，测试继续排除业务统计，见[MT-001增量](docs/workstreams/management-testing.md#日志筛选入口增量)。

2026-11-30管理测试已交付：渠道及已发布对外模型文本拨测、真实回答和原始响应、带来源的测试日志及业务统计隔离；相关测试、独立验收通过并更新原预览，见[MT-001](docs/workstreams/management-testing.md)。2FA另立需求。

2026-11-30请求详情密度补充：“耗时与TOKEN核算”改为紧凑指标行，缩小区块/卡片间距及数值字号，保留全部耗时与Token信息，见[专项增量](docs/workstreams/log-row-density-ui.md#请求详情耗时与token区块增量)。


2026-11-30请求日志密度补充：缩小日志表记录行的上下留白及双行间距，保留现有字段、字号、详情和手机横向浏览，见[日志紧凑布局](docs/workstreams/log-row-density-ui.md)。


2026-11-30规则测试弹窗补充：最终错误消息的“测试规则”改为独立对话框，沿用场景/协议/匹配结果；关闭保留样本并丢弃旧在途结果，渠道及日志带入入口同步，见[ER-UI-004增量](docs/evidence/ER-UI-004.md#规则测试弹窗增量)。


2026-11-30错误规则布局修正：网关原因说明独占一行，五项最终失败原因集中分组、桌面双列/手机单列，避免说明文字与选项混排。匹配语义不变，见[ER-UI-004增量](docs/evidence/ER-UI-004.md#网关原因选项布局增量)。


2026-11-30错误处理入口追加确认：系统设置统一使用“错误处理”，并列展示“欠费识别 / 最终错误消息”；按渠道管理欠费规则，最终消息可选全局或渠道。两类规则新增/编辑统一使用弹窗，渠道抽屉入口保留。已完成正式浏览器自测、1轮独立验收并构建更新原4181预览，配置数据保留，见[ER-UI-004](docs/workstreams/error-processing.md#er-ui-004-集中入口与弹窗编辑)。


2026-11-30错误处理配置化已授权：欠费识别预置条件外置到渠道规则；最终错误消息简化为服务商原始条件/网关原因，保留高级旧分类与模型故障切换边界。已按[专项计划](docs/workstreams/error-processing.md)完成三项顺序开发、自测和独立验收；最终46项正式浏览器、去重478项Go测试/子测试及真实PG双进程验证通过。代码已本地提交；随后按用户授权更新现有4181预览并保留数据，见[预览更新证据](docs/evidence/ER-PREVIEW.md)。

2026-11-30报价开关与对齐补充：模型编辑中缓存读/写报价独立开关；关闭保存null并省略上游cache_ratio/create_cache_ratio，0仍表示显式零价；输入/输出报价仍需完整，计费方式留出标签间距，渠道头控件居中对齐，见[专项清单](docs/workstreams/model-cache-price-ui.md)。

2026-11-30模型编辑密度补充：压缩模型编排弹窗标题/表单/路由卡片/报价与预算区间距，身份输入与协议框34px、主要按钮30px、目标输入26px；全部功能和原配色保留，见[专项清单](docs/workstreams/model-composer-density-ui.md)。

2026-11-30模型协议选择补充：模型编辑中的“上游支持协议”改为多选下拉，收起时最多显示两个已选协议，其余按“+N”汇总；展开保留四个协议勾选，草稿保存与Responses提示保持，见[专项清单](docs/workstreams/model-protocol-select-ui.md)。

2026-11-30 Key卡片三列补充：名称/ID与选择保持左列，状态和开关居中列，“验证”“编辑”同行放右列；编辑沿用原详情/凭证替换/退役功能，手机按行折叠，见[专项清单](docs/workstreams/key-card-columns-ui.md)。

2026-11-30渠道抽屉切换补充：删除首页“全部 Key”按钮和Key卡片的成员/revision/固定IP说明；切换具体渠道或全部渠道保留同一抽屉，仅重置对应表单和列表，未保存保护继续生效，详情保留完整信息，见[专项清单](docs/workstreams/channel-switch-ui.md)。

2026-11-30抽屉内容密度补充：渠道配置与凭据池继续压缩Key卡片、基本配置字段/协议选项及固定底栏；输入框34px、底栏按钮32px，保留全部字段和操作，见[专项清单](docs/workstreams/channel-drawer-density-ui.md)。

2026-11-30后台交互补充：渠道聚合巡检默认收起；登录在当前标签页sessionStorage保留，刷新重验后恢复，退出/401清除，不写localStorage；渠道/Key抽屉页签统一13px；删除小眼睛弹窗英文括注及模型页顶部模型发现按钮，保留渠道/编辑内发现入口，见[专项清单](docs/workstreams/console-refinements-ui.md)。

2026-11-30渠道页密度调整：以模型与定价页的13px正文为参照，缩小首页标题/渠道名称、统计卡片、筛选区、行高及间距，恢复共用导航字号；保留全部操作与抽屉，详见[专项清单](docs/workstreams/channel-density-ui.md)。

2026-11-29模型预览追加调整：删除全量拓扑矩阵入口/界面及更多操作菜单；小眼睛按最新图展示单模型渠道与目标映射和理论份额，顶部控件同行对齐，原报价/同步工具移至页底，见[专项清单](docs/workstreams/model-eye-preview-ui.md)。


2026-11-29 Key工具界面修正：拨测长错误限制在报文框内换行，详情紧凑分区，Key池统计同行对齐和工具栏统一高度；功能及生效规则保持，见[专项清单](docs/workstreams/key-utilities-ui.md)。


2026-11-29运行概览/请求日志追加确认：按用户三图调整正式界面字体、配色与布局，详情按实际尝试展示渠道/目标/Key变化及四类原始报文；只使用真实时序，保持轻量刷新与历史原值，见[本轮设计](docs/design/2026-11-29/observability-revision/README.md)和[验收清单](docs/workstreams/observability-reference-ui.md)。本轮独立验收及4181预览更新已完成，证据见[UI-OBS-005](docs/evidence/UI-OBS-005.md)。


2026-11-29渠道交互追加确认：渠道卡片的Key池与基本设置合并为“配置与 Key 池”；同一抽屉固定五页签，切换保留输入，继续保留即时Key状态及草稿发布边界，见[统一抽屉计划](docs/workstreams/channel-unified-tabs.md)。

2026-11-29渠道管理按用户三图调整，范围见[渠道页计划](docs/workstreams/channels-reference-ui.md)，功能及验证见[专项记录](docs/evidence/UI-CHANNEL-003.md)；移除渠道页模型发现按钮和紧凑列表模式，保留模型页发现能力。34项正式浏览器及1轮独立验收通过，4181预览已更新并保留原数据/凭证。同日按用户补充要求细化[字体、字号、字重和配色](docs/design/2026-11-29/channels-revision/typography.md)，后续增量验证与预览状态单列于专项记录。

2026-11-28模型页追加确认：按用户最新三张截图还原对外模型透视、宽编排弹窗及渠道巡检；原图、完整AC与兼容边界见[本轮界面计划](docs/workstreams/models-reference-ui.md)。可选友好别名只供后台展示/搜索，沿用草稿发布；保留精确报价、四项模型预算、Responses限制及现有转发规则。正式实现及1轮独立验收已通过，证据见[专项记录](docs/evidence/UI-MODEL-002.md)；4181运行预览已于2026-11-29更新为本轮代码。


面向低资源 VPS 的多协议模型网关，使用 Go 服务与 React/TypeScript 中文后台，目标支持单实例及共享数据库的多实例部署。

仓库：https://github.com/halfisnine/prism-gate

## 当前进度

2026-11-28后续需求已确认：模型级跨渠道故障切换、模型基本配置中的可编辑尝试预算及 Responses 就地限制提示，详见[专项设计](docs/MODEL-FAILOVER-DESIGN.md)。设计已通过一次聚焦独立语义评审，并拆为[3项顺序issue](docs/issues/model-failover/README.md)。FO-001模型策略契约/schema5兼容/发布保护已独立验收，见[证据](docs/evidence/FO-001.md)；FO-002跨渠道执行/四协议与会话边界/实际日志已独立验收，见[证据](docs/evidence/FO-002.md)；FO-003正式预算/提示界面、真实日志及联合交付已完成主线程验证（31项正式浏览器、449项Go测试/子测试、真实PG双进程及候选Compose/Nginx），已通过独立验收，见[证据](docs/evidence/FO-003.md)；不改变运行预览。

2026-11-28界面纠正：用户指出下述五页的视觉和点击方式仍与原设计差距明显。原验收仅证明相应功能路径，不代表设计还原获认可；已按 [UI-FIX-001](docs/workstreams/ui-fidelity.md)对照原图及HTML交互修正，28项浏览器与独立视觉/交互验收通过，4181预览已更新；最终视觉认可仍由用户实际预览确认。

2026-11-28：新五页正式界面及N:M多渠道后端已逐项独立验收，开发分支为 `codex/multi-channel-ui`。对外模型可关联多个渠道，每个渠道关联内保留多目标；渠道与组内目标分别支持轮询/平滑加权，Key池归入渠道管理。详见 [多渠道实现](docs/MULTI-CHANNEL-PLAN.md) 与 [本轮计划及验证](docs/workstreams/multi-channel-ui.md)。

正式后台依据[新设计参考](docs/design/2026-11-28/README.md)实现渠道管理、模型与报价、请求日志、草稿与发布、运行概览；保留系统设置和系统状态，共七项导航。界面连接真实API；`prototype/`仍是独立静态演示。概览默认手动刷新，可选60秒，支持24小时/7天有界聚合；日志和差异展示保留真实历史与原值。联合回归及独立集成验收已通过，现有4181正式预览已更新并保留原数据和凭证；验证结果及外部边界见本轮计划。

PG-001至PG-014已通过逐项独立验收：可运行Go/SQLite基础、渠道与Key草稿管理、凭证加密、模型多目标映射、精确报价/批量调价、请求头与固定IP、即时Key启停及对应正式React页面。原子发布、回滚与系统设置页面已通过验收，Chat非流式转发、资源限制与调度已独立验收，明确欠费停用及有限Key重试已独立验收，最终错误规则与正式编辑器已独立验收，PG-009轻量日志、失败快照与概览已独立验收；PG-010 Chat、Messages、Gemini原生JSON/SSE已独立验收；PG-011 Responses及固定身份持久续接已独立验收。

PG-012模型发现、活动公开模型/报价及显式Key拨测已独立验收（见对应证据）；不含付费站点联调。

**当前开放Chat、Responses、Messages、Gemini的JSON/SSE；PG-011 Responses单实例持久续接已独立验收。** 模型与报价、渠道、Key池、草稿与发布及系统设置页面已经连接真实管理API；PostgreSQL共享存储和同机双进程已通过PG-013独立验收；PG-015已实现运行镜像、Compose与Nginx模板，并完成本地部署/排空及同机双容器故障测试；真实客户端、跨VPS与GitHub实际构建仍待外部证据，首期尚未整体验收。已开放协议使用已发布模型与真实下游；Token计数及文件/批任务辅助接口返回协议适用`501`。`/readyz`校验快照/状态健康及排空状态，不代表所有协议已完成。

- [PRD.md](PRD.md)：需求与验收场景。
- [DESIGN.md](DESIGN.md)：完整目标设计；未标为完成的能力仍待实现。
- [ALIGNMENT.md](ALIGNMENT.md)：原型对齐、已知差异和五阶段开发顺序。
- [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)：镜像构建、单/多实例Compose、Nginx与排空操作。
- [docs/DELIVERY-COVERAGE.md](docs/DELIVERY-COVERAGE.md)：首期覆盖索引和外部验证边界。
- [docs/FOUNDATION.md](docs/FOUNDATION.md)：第一阶段实际能力、接口与验证边界。
- [docs/openapi.yaml](docs/openapi.yaml)：已实现管理接口，引用 Go 生成的业务 schema；见 [PG-001 实现证据](docs/evidence/PG-001.md)。
- [docs/issues/README.md](docs/issues/README.md)：原首期 V3 执行清单（15项），明确当期验收与后续集成责任，保留既有功能要求。
- [web/](web/)：正式 React 后台，使用真实 API。
- [prototype/](prototype/)：独立的静态交互原型，只用于对齐页面和操作流程。
- [REVIEW.md](REVIEW.md)：历史设计评审及处理状态。

## 开发与构建

Go 使用 Docker 中固定版本 **1.26.10**，无需在宿主机安装 Go。工具镜像摘要固定，缓存与产物仅使用本项目目录；详细说明见 [.dev/README.md](.dev/README.md)。Node.js 使用 22。

本机使用共享 PostgreSQL 的开发部署、私有配置位置和管理命令见 [本机部署说明](docs/LOCAL-DEVELOPMENT.md)。2026-12-09 部署支持管理员 6–512 字节登录凭据，上游接入 Key 保持 32–512 字节。

```bash
# 首次先按 .dev/toolchains.lock.json 拉取工具镜像；已缓存时无需重复拉取
.dev/run go version
make deps
make check
make build
```

`build/dev/prismgate` 包含正式后台，可直接运行，不需要 Node.js 作为运行依赖。工具容器的 2 CPU / 2 GiB 是开发构建限额，不是应用运行要求。

```bash
mkdir -p .dev/private
build/dev/prismgate init-config --config .dev/private/config.yaml
# 在该文件中设置 server.listen，例如 127.0.0.1:4181
build/dev/prismgate serve --config .dev/private/config.yaml
```

浏览器访问 `http://127.0.0.1:4181/admin/`，输入生成文件中 `auth.admin_key` 的值。`init-config` 生成三份不同的随机凭证，文件权限为 `0600`；不会覆盖已有文件，也不会把凭证打印到终端。相对数据目录以配置文件所在目录为基准。

驻留配置快照预算通过启动配置 `limits.snapshot_bytes` 调整，默认16MiB。采用保守对象估算，发布同时计入活动、在途及待发布快照；预算不足返回503，释放在途引用后可再试，不驱逐在途版本。

Responses关联启动项`responses.retention`默认`24h`、`responses.capacity`默认`50000`；容量满不驱逐未过期记录，未登记资源/失效关联明确拒绝。续接不依赖进程内会话缓存，仍只使用原Key/原目标/原渠道身份。成功正文不因关联额外落入日志。

默认监听 `:8080`，默认使用 SQLite。共享PostgreSQL及维护轮换/旧资源保留已通过PG-013独立验收，启动项和操作说明见 [集群操作](docs/CLUSTER.md)；不能让多个实例共用或复制 SQLite 文件来模拟集群。

前端独立开发可使用 `npm --prefix web run dev`，默认 `127.0.0.1:4182/admin/`，API 代理到 `127.0.0.1:4181`。

存储保留、低频系统状态及SQLite离线备份/恢复的操作与限制见 [运维说明](docs/OPERATIONS.md)。PG-014已通过独立验收，资源实测与边界见其[证据](docs/evidence/PG-014.md)，不能以本地启动代替低配或真实客户端交付。

## 验证

```bash
make check       # 前端类型/构建、Go vet、Go race 测试
make smoke       # 构建真实二进制并验证初始化、鉴权、锁、重启和 SIGTERM
npm --prefix web exec -- playwright install chromium
make test-ui     # 每个测试独立真实服务 + 临时 SQLite + 随机空闲端口 + 浏览器
```

已有浏览器可通过 `PRISMGATE_BROWSER_PATH` 指定。正式后台用例统一从 `web/tests/isolated-service.ts` 导入 `test`，每个用例自行准备配置、历史记录和请求数据，不依赖其他用例的执行顺序或清理。测试数据位于 `.dev/private/` 的临时目录，用后清理，不借用生产数据库。单独运行 `scripts/test-server.py` 时仍可通过 `PRISMGATE_UI_TEST_PORT` 指定监听端口。

## 静态原型

```bash
npm --prefix prototype ci
npm --prefix prototype run build
npm --prefix prototype run preview
```

默认访问 `http://localhost:4178`；原型构建产物 `prototype/dist/index.html` 可离线打开。原型仍使用演示数据，和正式后台分别构建、分别验收，详细体验路径见 [原型说明](prototype/README.md)。原型浏览器测试命令为 `CI=true npm --prefix prototype run test:ui`，可用 `PRISMGATE_TEST_PORT` 指定端口。

## 提交与 CI

功能分支使用 `codex/` 前缀。需求变化同步更新 PRD、设计和交付记录；提交、推送、GitHub 构建、镜像发布和生产部署分别记录。

[Service and delivery checks](.github/workflows/service.yml) 配置 Go/真实PostgreSQL检查、正式前端构建、进程检查、真实API浏览器、同机双实例故障、运行镜像及Compose/Nginx/排空验证；成功后上传二进制、镜像tar及校验和。[Prototype checks](.github/workflows/prototype.yml) 单独验证并上传静态原型。当前两者均不发布服务镜像、不执行部署；实际 GitHub 执行结果须以推送后的工作流为准。

依赖、缓存、浏览器、构建产物、测试结果和私有开发配置不提交。

2026-11-28：当前按[五页正式界面与多渠道计划](docs/workstreams/multi-channel-ui.md)逐项开发；Key 池并入渠道管理，五页新设计优先于旧菜单布局。N:M及新界面须有单独证据，历史验收不代表本轮完成。

渠道质量（NewAPI）：渠道设置 → 价格来源后的「渠道质量」Tab，启用后保存设置并刷新，可按1/3/6/12/24小时或7天查看供应商公布指标。来源与认证可折叠；目标映射展示精确目标的已保存质量，详情按需获取。该功能不改变路由、Key或报价，见[专项设计](docs/workstreams/channel-quality.md)。

在线价格来源可通过「导入 cURL」粘贴浏览器请求并填入URL、Cookie、Bearer等请求头；核对分组/金额换算后测试与保存。「显示请求头值」可核对已保存内容，「复制 cURL」可复制当前有效请求。导入本身不保存或发出价格请求。

2026-12-17 批量操作优化：名称以当前结果显式连续应用文本替换/前缀；发现与价格目录默认排除当前渠道已映射目标，支持普通/正则搜索；定价支持逐来源精确加减金额与多选价格项，缺项不补零，全部阶梯/缓存时长/音频同步计算；模型列表增加已选模型原子批量改名。实现范围、验收和预览状态以[专项清单](docs/workstreams/bulk-workflow.md)为准。

2026-12-17 请求中断诊断已获开发授权：关联ID、阶段耗时、取消/读写事实与完整异常正文（单份8MiB、gzip二进制、独立预算、7天），先Prism Gate后Silvermoon及入口集成；不改变转发、调度和计费，不部署生产。见[专项设计与验收](docs/workstreams/request-diagnostics.md)。
