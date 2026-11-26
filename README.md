# PrismGate · 棱镜网关

轻量模型网关的需求、详细设计与中文管理后台交互原型。目标部署环境为低资源 VPS，支持单实例及共享数据库的多实例部署。

仓库：https://github.com/halfisnine/prism-gate

## 当前交付

- [PRD.md](PRD.md)：已确认的需求和验收场景。
- [DESIGN.md](DESIGN.md)：待实现的后端、数据、协议、运维和接口设计。
- [REVIEW.md](REVIEW.md)：历史设计评审及处理状态。
- [ALIGNMENT.md](ALIGNMENT.md)：文档与原型对齐结果、演示差异及正式开发顺序。
- [prototype/](prototype/)：React/TypeScript 静态交互原型与浏览器验收。

当前已实现的是前端原型；Go 网关、数据库、真实下游转发、集群一致性和 Docker 服务端镜像尚未实现。原型中的请求、凭证、价格和资源数据均为演示值，刷新恢复初始状态，不访问真实下游。

当前可进入正式开发：需求及主要界面已对齐，先建立工程与接口契约，再逐步实现后端和正式后台。`prototype/` 保留为界面参考，不当作已经接好后端的生产前端；正式前端放入 `web/` 并通过真实管理 API 获取数据。具体依赖和验收条件见对齐记录。

## 本地构建与预览

使用 Node.js 22：

```bash
npm --prefix prototype ci
npm --prefix prototype run build
npm --prefix prototype run preview
```

访问 `http://localhost:4178`。构建产物 `prototype/dist/index.html` 自包含脚本与样式，也可离线打开。详细体验路径见 [原型说明](prototype/README.md)。

## 浏览器验收

```bash
npm --prefix prototype exec -- playwright install chromium
CI=true npm --prefix prototype run test:ui
```

CI 模式会自动启动预览服务，端口默认为 4178；可通过 `PRISMGATE_TEST_PORT` 指定独立验收端口，避免与已打开的预览冲突。其他模式可先运行预览，再执行 `npm --prefix prototype run test:ui`；使用已有浏览器时可设置 `PRISMGATE_BROWSER_PATH`。Linux 缺少系统依赖时使用 Playwright 的 `install --with-deps chromium`。

## 提交与构建

以本仓库作为后续开发入口。功能修改在 `codex/` 前缀分支完成，提交后通过 Pull Request 审阅并合入 `main`。需求变化同时更新 PRD、设计与原型；不以静态原型验收代替后端和真实客户端联调。

[Prototype checks](.github/workflows/prototype.yml) 在 push、Pull Request 或手动触发时安装依赖、执行类型检查及构建、运行浏览器验收。成功后上传 `prismgate-prototype` HTML 构建产物，失败时上传浏览器诊断；该流程不部署服务器，也不发布服务端镜像。

本地 `node_modules`、浏览器下载、构建产物、截图和测试结果不提交；实际配置、凭证和运行数据库由 `.gitignore` 排除。CI 从源码重新构建，GitHub Actions 是否成功以仓库实际运行结果为准。
