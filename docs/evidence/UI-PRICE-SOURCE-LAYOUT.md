# UI-PRICE-SOURCE-LAYOUT · 价格来源界面整理

日期：2026-12-14。候选：`codex/pricing-workflow-simplification`，基于`0eb3ca4`的工作树；本次变更基线单独保存于忽略目录，不能把该分支的其他历史变更算成本次。

## 本次范围

- 新增`web/src/price-group-picker.tsx`，替换来源Tab原生datalist。
- `reference-pricing.tsx/.css`整理连接、分组、换算、折叠说明/认证及底栏。
- 更新`sub2api-pricing.spec.ts`、`reference-pricing.spec.ts`以验证新交互；无后端改动。

## 主线程验证

- `npm --prefix web run build`通过，包含TypeScript检查；现有Vite大包提示仍存在。
- 固定Go工具链构建正式内嵌服务通过。
- 正式页面接临时SQLite服务及模拟来源HTTP，三个Playwright测试全通过（20.0秒）：Sub2API来源布局/分组/在线导入与快照，NewAPI认证保存/删除及手动报价独立性。
- 1440、942、390px验证浮层不超过260px高/480px宽、不越视口；26个候选可滚动，名称与ID/倍率同行，长名称省略。覆盖搜索、鼠标/键盘选中、Escape不关闭渠道窗口、点外部关闭、仅查看后关闭无未保存误报、底栏按钮单行等高、页面无横向溢出及价格表不换行。
- 测试工件：`.dev/private/price-source-layout/browser-results/`，仅为隔离测试数据，不能当作真实下游价格。
- `git diff --check`通过。

## 独立验收与预览

- 一次独立验收：`accept_price_source_layout`，`gpt-6-luna / medium`，1轮，结论“接受”。查阅本次窄范围diff、新选择组件、证据及390px截图，未重跑测试、未审查历史功能或真实下游价格。无可靠Token/账单数据，不报告估算金额。
- 备份当前项目PostgreSQL、自有配置及回滚镜像后更新现有`prismgate-dev-prismgate-1`；备份位置`.dev/private/price-source-layout/backup-20261214-200129/`。
- 预览版本`dev-0eb3ca4-price-source-layout-dirty-120108`，`/healthz`与`/readyz`均200。更新前后revision80、3渠道/5模型/4报价及完整配置一致。
- 浏览器在虚拟机访问现有4181服务，对实际BingShanShan渠道验证1440/942/390px来源Tab、候选浮层边界、Escape及折叠认证；无页面异常、无管理写入，关闭后配置保持。未重新请求真实下游价格，未实测用户Windows浏览器入口。截图`.dev/private/price-source-layout/preview-price-source-{width}.png`，核对结果`preview-verification.json`。
- 源码保持当前功能分支工作树，未提交、未推送。本次仅使用已有依赖与缓存工具镜像，无新增境外资源下载或代理切换。
