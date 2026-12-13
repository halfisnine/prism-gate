# 定价流程优化执行清单

以[已确认设计](../design/2026-12-12/pricing-workflow.md)为准，按 PW-001 → PW-002 顺序开发、自测、独立验收。

- PW-001：源码、自测及独立验收通过。5项真实管理API浏览器用例；适配器/领域/SQLite存储相关测试、正式前端和嵌入构建通过。未知类型不再使整份来源目录无法重新读取。gpt-6-luna/medium一次独立验收接受；未配置的PostgreSQL测试不计通过。证据 `.dev/private/pricing-workflow/pw001*.log`。
- PW-002：源码、自测及独立验收通过。118项浏览器整体回归通过，审查修复后11+1项定向复验通过；Go全套race、契约/vet、3项真实PostgreSQL及SQLite增量通过。gpt-6.1-sol/high两轮（首轮2问题均修复，第二轮必要增量接受）。原预览已备份并更新为dev-2aeb64d-pricing-workflow；健康与真实页面只读验证通过，revision48及6渠道/46模型/43报价保持一致。见[证据](../evidence/PW-002.md)。

基线核对：工作区干净；origin/main 2fad487 已包含 fcc9641，二者文件一致；本地main快进后新建 codex/pricing-workflow-simplification。
