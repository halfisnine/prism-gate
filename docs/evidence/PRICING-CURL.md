# 在线价格来源 cURL 与请求头查看验收（2026-12-16）

用户要求完整浏览器cURL便捷配置在线价格来源，并能查看Cookie、Bearer等请求头。

## 交付

- 在线模式导入cURL：单个GET、Bash/CMD常见续行、URL及请求头、Cookie、UA、Referer；在浏览器内只解析文本，不执行命令、不读文件。限制命令128KiB、URL2048字符、请求头32项/16KiB，跳过传输专用头；解析失败保留原表单。
- 导入成功后一次替换URL/请求头并清除旧认证，保留分组与金额换算，先测试/再显式保存。
- 复制当前等效cURL：合并已保存与本次修改，处理删除/覆盖/全部清除，保持默认UA/Accept及Shell引用，固定--globoff防止花括号/方括号展开。跨源保留旧认证时阻止导出并提示。
- 主动显示/隐藏输入与已保存请求头；保存值经独立管理认证只读POST、两次revision核对、no-store返回，普通配置响应仍无明文，存储保持加密。显示不使表单变脏；明文只保留组件内存，隐藏/版本变化/卸载清理。

## 验证

- `.dev/private/pricing-curl/backend.log`：3个真实管理API+race用例通过；显式读取返回准确值、普通接口不泄漏、版本冲突/错误方法/不存在渠道/无认证拒绝，零版本/凭据/审计/快照写入。
- `acceptance-browser-report.json`：最终22项通过，0失败/跳过/重试；19个解析边界（引用/转义、CMD、Unicode、限制、原型属性名、URL globoff等），3个正式浏览器用例（NewAPI/Sub2API完整流程，认证查看/导出，删除覆盖/跨源保护，失败保留/重试，913/390px、未保存关闭保护）。
- `browser-report.json`：9项通过，包含既有来源/关闭保护回归；`final-browser-report.json`：9项通过，包含Sub2API与渠道定价Tab回归。两组含重复专项，不相加为独立用例数。
- `frontend-build.log`：正式前端类型检查和构建通过；contracts生成检查、相关包vet通过。未为此改动重复全量Go/全部浏览器检查。
- 复用原后端验收代理gpt-6.1-sol/high，先验收发现导出URL缺少globoff，修正后做一次该点增量复验，接受。预览仅对新增证据做增量核对；不重复全量审查，无可靠usage不估算费用。

## 预览

- 更新前备份本项目PostgreSQL、私有配置/数据及旧镜像；沿用原预览容器/共享PG，不迁移或重置业务数据。
- 先正式前端再内嵌Go编译，实际版本 `dev-f06d079-pricing-curl-dirty-142714`；管理页面和健康/就绪接口正常。
- 在正式管理页面主动查看已保存2项头，确认返回与复制cURL一致；随后以示例凭据导入/显示/截图。截图只含example-token/example-cookie，无真实凭据。
- 1440/913/390px无页面异常及全局横向溢出，表格数据保持单行。
- 业务配置完整比较不变：revision94，6渠道/12模型/9报价。未保存来源、未调用收费模型。登录产生既有登录审计。
- `preview-verification.json`/`preview-check.log`及`preview-pricing-curl-{1440,913,390}.png`为本机证据；本轮访问本机接口，未切换代理。
- 分支`codex/channel-quality`，包含前面渠道质量功能；本轮源码尚未提交或推送。
