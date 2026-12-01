# DP-001 · Docker Hub 构建与发布

2026-12-01，用户同意参考 silvermoon-ai 的 Docker Hub 工作流；仅只读参考该项目的公开工作流，不复制凭证或业务数据。目标镜像为 `vidbin/prism-gate`，GitHub 默认分支已确认是 `main`。

## 验收标准

- 保留现有前端、Go/真实PG、浏览器、镜像双实例和Compose验证。发布job依赖全部验证成功，复用当次tar工件，不重新构建另一个镜像。
- main推送自动发布提交标签和latest；合法vMAJOR.MINOR.PATCH标签推送发布版本与提交标签，不改变latest；手动勾选publish时允许main或codex分支，codex仅发布candidate标签。PR、fork、普通功能分支推送不得发布。
- 校验下载工件两项SHA256、来源commit、加载后的image ID/修订标签及linux/amd64平台。记录Docker Hub manifest digest，用于精确拉取；不自动部署生产。
- 凭证只来自本仓库DOCKERHUB_USERNAME/DOCKERHUB_TOKEN Secrets，通过stdin登录、使用临时Docker配置，完成后清理。普通验证job不读取发布凭证。
- 发布串行；较旧main运行不得回退latest。版本标签与候选标签不得提升latest。
- 正式npm锁文件使用公共HTTPS下载地址；保留版本、依赖图和integrity，不引入升级。记录旧GitHub运行仅确认前端步骤失败，不能把地址调整冒充已取得完整失败根因。
- 主线程直接验证事件/工件/发布行为与干净Docker构建；指定gpt-6-luna/medium一次最小上下文独立验收。有问题仅增量复验。
- GitHub实际绿色运行及真实Docker Hub推送须有外部结果；仓库/Secrets未准备时保留待验证，不能以本地mock替代真实发布。

## 用户准备

1. Docker Hub：创建`vidbin/prism-gate`仓库，按需求选择公开或私有。
2. 创建有推送权限的访问令牌；如账号支持限定仓库，仅授权目标仓库。
3. PrismGate GitHub仓库 → Settings → Secrets and variables → Actions → Repository secrets：添加`DOCKERHUB_USERNAME=vidbin`和`DOCKERHUB_TOKEN`。令牌不发到聊天或写入源码。
4. main默认分支已经配置。无需服务器部署凭证、无需GHCR或GitHub额外写权限。

## 状态

本地实现、自测和独立验收通过；真实GitHub完整运行及Docker Hub发布待验证，依赖用户准备Docker Hub仓库与本仓库Secrets。尚不关闭需要外部证据的验收项。

## 本轮验证记录

- `python3 -m unittest discover -s scripts -p 'test_dockerhub_publish.py' -v`：4项通过，覆盖事件矩阵、篡改/来源检查、发布标签、旧main不提升latest、凭证stdin与临时认证清理、错误image ID在登录前拒绝。测试中的登录/推送为mock，不代表真实远程发布。
- YAML解析、发布依赖及串行约束检查通过；`.dev/run go fmt ./...`及`git diff --check`通过。npm锁文件125个下载地址改为公共HTTPS，依赖图、版本、integrity与基线一致。
- 根Dockerfile完整构建通过：正式npm干净安装、TypeScript/Vite前端、Go内嵌编译及运行镜像。开发网络采用相同固定镜像摘要的镜像源；未改变官方CI工具链。镜像为`prismgate:dockerhub-candidate`，业务源码基线`1f4f315fa3c5402e139c961a6fee7ee993fcfabc`，不是已发布版本。
- 候选镜像隔离启动通过：临时配置/数据、非root、只读文件系统、0.75CPU/160MiB；healthz/readyz/admin均200、私有健康socket和认证版本接口正常。未发起服务商调用，未修改现有预览配置或数据。
- 真实Docker save/load/inspect/tag与两项hash/来源/image ID校验通过；登录、push和发布结果读取在此往返检查中被替代，零远程仓库写入。另以实际Buildx 0.30.1只读检查固定Node镜像，确认`{{json .Manifest}}`顶层包含可读取的`digest`。
- 本地详细证据位于已忽略的`.dev/private/ci-build-inspection/`：`dockerhub-candidate-build.log`、`dockerhub-candidate-check.json`、`publisher-artifact-check.json`、`real-imagetools-manifest.json`。不把本地mock、构建或只读registry检查记为Docker Hub推送成功。
- 独立验收：`accept_dockerhub_publish`，指定`gpt-6-luna/medium`，最小上下文、1个代理共2轮（首次审查及一个问题的增量核对）。首次对摘要字段的疑问经实际工具输出核对后撤回，本地实现接受；未重复全量审查。无可靠账单，不估算Token/金额。
- 历史main运行`46644617281`只确认正式前端安装/构建步骤失败，详细日志未获访问；本次修正已知npm下载地址可移植性问题，不宣称查明唯一根因或远程CI已经修复。CI变更未改变业务行为，本地不重复整个业务测试套件；远程工作流仍保留全部既有检查。
