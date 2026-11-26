#!/usr/bin/env python3
"""Render the single current execution list; --check performs a read-only drift check."""
import json
from pathlib import Path
import sys
ROOT=Path(__file__).resolve().parents[1]
D=ROOT/'docs/issues'
b=json.loads((D/'backlog.json').read_text())
outputs={}
status_names={'verified_existing_baseline':'既有范围已验收（7007d29）','verified':'已独立验收','planned':'计划中，尚未实现验收','implemented_pending_independent_acceptance':'实现及自测完成，待独立验收','needs_fix':'验收发现待修复','blocked_external':'外部证据阻塞'}
for i in b['issues']:
 verified=i['status'] in {'verified_existing_baseline','verified'}
 lines=[f'# {i["id"]} · {i["title"]}', '', '清单版本：V3。验收编号包含 V3；历史证据中的无 V3 编号不能直接当作本版编号。', '',
 f'状态：{status_names[i["status"]]}。用户已恢复开发；严格逐项验收后推进。', '',
 '## 交付目标', '', i['goal'], '', '## 开始条件与输入', '',
 '前置任务：'+('、'.join(i['dependencies']) or '无')+'。前置任务必须先开发、自测并独立验收通过。', '', i['setup'], '',
 '## 本项验收边界', '', i['boundary'], '',
 '当前期望全部完成才能关闭本项。下方“后续集成责任”不用于阻止本项关闭，也不能因本项通过就标记后续责任已通过。发现缺失依赖或无法当期执行的标准时，应报告清单缺陷，由主线程修订责任；验收代理不能自行删标准或把fixture升格为业务通过。', '',
 '## 原型与正式页面', '',i['prototype'], '',
 '原型仅作为菜单、页内内容、表格和交互参考。涉及页面交付时，使用真实管理API验证保存、重读、错误和冲突；同时核对桌面及390px布局。新增设计差异依ALIGNMENT.md补齐在现有菜单中。', '',
 '## 当期验收标准', '']
 for ac in i['acceptance']:
  lines.append(f'- [{"x" if verified else " "}] **{ac["id"]}** {ac["expect"]}')
 lines+=['', '## 验证方法与证据', '', i['verification'], '',
 '每条AC使用[EVIDENCE_TEMPLATE.md](EVIDENCE_TEMPLATE.md)记录输入、命令/测试ID、预期、实际、基线和证据类型。服务/仓储测试、模拟下游HTTP、正式浏览器、真实客户端、同机双节点、跨VPS及性能测量分别标注。只运行结构检查或静态原型不能关闭功能。', '',
 '## 后续集成责任', '']
 if i['handoffs']:
  for h in i['handoffs']:
   owner=h['owner'];task=owner[:6]
   lines.append(f'- **[{owner}]({task}.md)**：{h["reason"]}')
 else:lines+=['本项未拆出额外的延期子标准；最终整体验证仍由PG-015执行。']
 lines+=['', '## 独立验收与关闭', '',
 '主线程完成开发及相关程序测试后，只提交本项AC、必要接口/文件、变更基线和精简证据给验收代理。常规核对优先gpt-6-luna/medium；状态、重试、会话和集群按实际风险选择gpt-6.1-sol/high。代理不得要求未列为本项AC的未来功能提前实现。缺陷修复后复用同一代理做增量复验。', '',
 '仅本项全部必需AC通过、独立验收通过后，才能进入下一个issue；外部必需证据缺失保持blocked_external。按照用户授权完成本项后自动推进下一项。']
 if i['status']=='verified_existing_baseline':
  lines+=['', '既有证据：[PG-001实现验收记录](../evidence/PG-001.md)。V3-AC01～11分别对应该记录的原AC01～11；本次只澄清既有能力边界，没有新增实现结论。30天清理和真实业务生产端审计仍由上方后续责任验收。']
 if i.get('evidence_path'):
  lines+=['',f'实现证据：[{i["id"]}]({i["evidence_path"]})。']
 outputs[i['id']+'.md']='\n'.join(lines)+'\n'
lines=['# PrismGate 当前执行清单 · V3', '', '日期：2026-11-26。共15项。旧清单已移除，历史仅保留在Git中；此目录只使用本版。', '',
 '**用户已恢复开发，当前按backlog.json的active_issue逐项推进。** 每项完成开发、自测和独立验收后才进入下一项。PG-001既有代码和基线7007d29的实际验收证据保留。', '',
 '## 使用顺序', '',
 '一次只执行一个issue：开发 → 程序测试 → 修复 → 子代理独立验收 → 必要增量复验 → 记录通过 → 下一个。当前活动版本为V3，AC编号形如PG-002-V3-AC01；不要把历史无V3编号当成本版验收项。', '',
 '每项正文给出交付目标、已具备输入、当期AC、证据层级和后续集成责任。声明接口或服务级fixture只能证明对应基础能力；真实业务审计、实际下游调用、流式提交、跨节点行为都有各自明确门槛。', '',
 '| 任务 | 交付 | 前置依赖 | AC数 | 状态 |', '| --- | --- | --- | --- | --- |']
for i in b['issues']:
 lines.append(f'| [{i["id"]}]({i["id"]}.md) | {i["title"]} | {"、".join(i["dependencies"]) or "无"} | {len(i["acceptance"])} | {status_names[i["status"]]} |')
lines+=['', '## 防止验收范围混淆', '',
 '- 基础审计在PG-001；业务入口自动审计分别随渠道/Key、状态/IP、模型报价、发布及规则保存交付。',
 '- 发布前的草稿隔离先用真实持久数据证明；实际流量隔离在PG-006接通后验证。',
 '- 头/IP和状态CAS先验证服务；出站头在PG-006、欠费换Key在PG-007，跨节点旧资源在PG-013验证。',
 '- 错误生成器可独立测试四协议；Chat链路在PG-008，SSE/Messages/Gemini在PG-010，Responses在PG-011验证。',
 '- 日志快照采集器分片测试与真实流式失败接线分别属于PG-009、PG-010。',
 '- PG-012实现发现/报价/拨测及固定silvermoon解析契约；完整客户端与跨VPS外部验证统一由PG-015负责，缺环境不得记通过。', '',
 '## 文档入口', '',
 '- [COVERAGE.md](COVERAGE.md)：41个PRD场景、12项正式实现差异和八页面的责任。',
 '- [ACCEPTANCE.md](ACCEPTANCE.md)：开发/验收边界、模型费用规则及代理输入格式。',
 '- [EVIDENCE_TEMPLATE.md](EVIDENCE_TEMPLATE.md)：每项可复现证据记录。',
 '- [REVIEW.md](REVIEW.md)：本次清单重写的结构检查和独立语义评审结果。', '',
 '`backlog.json`是本版机器事实源，包含144条既有执行要求的来源摘要及新责任映射，用于防止遗漏；它不是另一套旧执行清单。`scripts/render-issues.py`生成正文/索引/覆盖矩阵，`make check-backlog`验证同步、引用及责任完整性。结构通过不代表语义或实现通过。', '',
 '所有页面以prototype/为视觉及交互参考；正式web/接真实API，保留紧凑表格与现有八菜单。始终不引入下游报价、告警、Redis、空回续写或通用协议转换。']
outputs['README.md']='\n'.join(lines)+'\n'
lines=['# 本版需求与页面责任矩阵', '', '仅列当前V3责任；多个AC共同覆盖一个场景时，应全部获得相应证据后才能判该场景通过。机器映射不代替语义评审。', '',
 '## PRD第8节', '', '| 场景 | 当前验收门槛 |', '| --- | --- |']
for k,v in b['prd_acceptance'].items():lines.append(f'| {k} | '+ '、'.join(f'[{a}]({a[:6]}.md)' for a in v)+' |')
for title,key in [('正式实现差异','alignment'),('原型八页面','prototype_pages')]:
 lines+=['',f'## {title}', '', '| 项目 | 负责issue |', '| --- | --- |']
 for k,v in b[key].items():lines.append(f'| {k} | '+ '、'.join(f'[{a}]({a}.md)' for a in v)+' |')
outputs['COVERAGE.md']='\n'.join(lines)+'\n'
failed=[]
for file,text in outputs.items():
 p=D/file
 if '--check' in sys.argv:
  if not p.exists() or p.read_text()!=text:failed.append(file)
 else:p.write_text(text)
if failed:raise SystemExit('Generated issue drift: '+', '.join(failed))
print(f'{"Checked" if "--check" in sys.argv else "Rendered"} {len(outputs)} current issue documents.')
