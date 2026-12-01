# 部署与发布

正式运行镜像内嵌中文React后台，不需要Node、Go、Redis或监控容器。默认单实例SQLite，HTTP IP/端口入口；下游HTTPS仍验证域名和证书。首期完整交付仍受[PG-015证据](evidence/PG-015.md)中的外部联调门槛约束。

## 本地构建与单实例

从干净源码构建，Dockerfile分别安装锁定前端依赖、验证Go模块、构建前端和Go，最终scratch层仅含程序及系统CA。构建阶段不会复制本地配置、数据库、.dev/private或聊天数据；无需把主机`web/dist`当作构建输入。Node/Go基础镜像均固定摘要，Go为1.26.10，Node为22.23.4。

```bash
docker compose build
# root执行目录准备；普通用户可用sudo执行此行。
install -d -m 0700 -o 10001 -g 10001 \
  deploy/local/config deploy/local/config/data deploy/local/data
docker run --rm --user 10001:10001 \
  -v "$PWD/deploy/local/config:/config" \
  prismgate:local init-config --config /config/config.yaml
docker compose up -d --no-build
docker compose ps
```

`init-config`生成两枚上游Key及一枚管理员Key，0600文件不输出凭证且不覆盖原文件。管理员从本机私有配置读取，浏览器访问`http://服务器IP:8080/admin/`；silvermoon填写`http://服务器IP:8080`及其中一枚上游Key。端口/IP通过`PRISMGATE_BIND`/`PRISMGATE_PORT`设置；访问防火墙由VPS侧维护。

生成配置中相对`data_dir: data`解析为容器`/config/data`，这正是独立可写持久挂载；`/config`本身只读。`deploy/local/config/data`只是子挂载占位，实际数据在`deploy/local/data`。使用自定义绝对data_dir时必须同步调整挂载，不能把数据库写进临时层。改变UID/GID时将配置及数据权限同步到`PRISMGATE_UID`/`PRISMGATE_GID`，默认10001。健康命令读取私有Unix socket，不是数据库探针。持久化主密钥在数据目录中，不得每次重建。

默认每容器0.75CPU/160MiB、GOMEMLIMIT96MiB、16并发8排队；这是一组已测受限容器起点，不代表16路任意大小正文可同时执行，也不保证任意共享512MiB机器容量，见[资源证据](evidence/PG-014.md)。Docker自身日志有界轮转；日志库保留/预算另见[OPERATIONS.md](OPERATIONS.md)。

已配置Docker Hub发布目标`vidbin/prism-gate`，准备步骤和验收边界见[DP-001](workstreams/dockerhub-publishing.md)。可用`PRISMGATE_IMAGE`指定明确构建/验证的本地镜像或仓库摘要。服务器本地`docker build`不会自动推送镜像或部署生产。开发网络可显式覆盖Dockerfile的NODE_IMAGE/GO_IMAGE/GOPROXY，保持相同摘要；不要关闭TLS/模块校验。

## 多实例与前置Nginx

`deploy/compose.cluster.yaml`提供同机两个独立应用容器示例，数据库由运维提供共享PostgreSQL；跨VPS时每台运行一个实例，并改Nginx后端为对应受控IP端口。各实例本地数据目录必须独立；不能共用或复制SQLite模拟集群。默认示例后端仅绑定回环，同机Nginx可访问；跨VPS需显式调整监听和防火墙。

每节点`deploy/local/node-a/config/config.yaml`（以及node-b对应文件）：

```yaml
server:
  listen: ":8080"
auth:
  admin_key: REPLACE_WITH_SHARED_ADMIN_KEY
  upstream_keys:
    - { id: upstream-a, value: REPLACE_WITH_SHARED_UPSTREAM_A }
    - { id: upstream-b, value: REPLACE_WITH_SHARED_UPSTREAM_B }
storage:
  driver: postgres
  data_dir: data
  dsn_file: pg.dsn
cluster:
  id: prismgate-production
  instance_id: node-a
  auth_epoch: 1
```

替换全部占位凭证；node-b只改变instance_id。每节点配置目录的`pg.dsn`须0600，URL显式带`sslmode=disable`（按本项目默认关闭数据库TLS）；默认仍要求数据库密码认证。每节点数据目录内复制**同一份**32字节master.key，0700目录/0600文件；首次由运维生成一次后分发，不能节点各自生成。DSN、凭证摘要、auth_epoch及主密钥一致性和轮换见[CLUSTER.md](CLUSTER.md)。跨主机网络需由部署方提供可达的共享数据库地址；关闭TLS不取消下游HTTPS校验。

```bash
PRISMGATE_IMAGE=prismgate:local docker compose -f deploy/compose.cluster.yaml up -d
```

Nginx片段在`deploy/nginx/prismgate.conf`，放入`http{}`上下文并替换后端地址。明确`proxy_next_upstream off`、`proxy_cache off`及响应/请求缓冲关闭；3750秒代理超时覆盖3600秒启动保护上限及余量。若提高启动上限，同时提高代理读/写/发送超时；Nginx这些是IO间隔超时，网关业务总期限仍独立约束。入口body上限也要与业务限制一致。

Nginx关闭重放只约束Nginx自身；silvermoon或客户端重新发送仍是另一个HTTP请求，可能重新执行/计费。对上游配置重试0与正数的真实调用计数是交付联调项，不能由代理测试推断。手动修改Nginx后先`nginx -t`再按实际部署方式reload；本项目测试脚本只启动项目专用临时Nginx，不改现有站点。

## 发布、排空与回退

1. 记录源码commit、镜像ID/摘要及二进制校验和；备份数据库和主密钥。数据库恢复与普通业务版本回滚分开操作。
2. 单实例执行`docker compose stop`会关闭监听、排空在途请求；最长120秒排空加5秒日志刷新，Docker宽限135秒。超过排空期限的长流会被关闭，不能承诺单实例零停机或所有长流无条件完成。
3. 多实例先从Nginx摘除一个后端，再向该容器SIGTERM，等待排空并替换。确认真实`/readyz`后重新加回，再处理下一节点。Nginx开源配置不提供本项目自动摘流控制器。
4. 部署前比较数据库schema兼容性。当前配置schema8/日志schema3，旧程序不得忽略版本拒绝。涉及不兼容schema/凭证变更必须全停维护；不能靠`compose up`宣称安全滚动。
5. 应用镜像回退仅在旧程序兼容当前schema时执行；否则走维护窗口和经验证的恢复方案，不能自动降级数据库。失败时保持入口摘流并保留原数据以便诊断。

`healthcheck`检查进程本地健康；流量接入仍看`/readyz`及独立数据面授权，低频状态页不是摘流依据。备份/恢复命令见[OPERATIONS.md](OPERATIONS.md)。纯Docker部署可在停止应用后挂载相同路径执行（备份父目录须先准备为UID10001可写；backup目录必须尚不存在）：

```bash
docker compose stop
install -d -m 0700 -o 10001 -g 10001 deploy/local/backups
docker run --rm --user 10001:10001 \
  -v "$PWD/deploy/local/config:/config:ro" \
  -v "$PWD/deploy/local/data:/config/data" \
  -v "$PWD/deploy/local/backups:/backups" \
  prismgate:local backup --config /config/config.yaml --output /backups/backup-20261127
```

恢复同样使用image的`restore --source ... --destination ...`，目标必须是新挂载父目录中的**新子目录**，不能传Docker已创建的挂载根目录。恢复产生的新config.yaml含容器内绝对路径，切换挂载时必须核对data_dir，先隔离验证再接流量；不要直接覆盖原目录。

## 构建产物与GitHub

Service工作流执行真实PG仓储/双进程故障、全部正式UI、干净镜像、Compose/Nginx/排空测试，上传二进制、镜像tar、镜像ID及SHA256SUMS。独立publish job仅在全部检查成功及发布条件满足时，下载并复核当次工件，向Docker Hub推送同一镜像，不自动部署服务器。

| 触发 | Docker Hub标签 |
| --- | --- |
| push main | `sha-完整提交号`；仍是当前main时更新`latest` |
| push合法`v1.2.3`等版本标签 | 版本标签及`sha-完整提交号`，不更改latest |
| 手动运行main，勾选publish | 同main推送 |
| 手动运行codex分支，勾选publish | 仅`candidate-完整提交号` |
| PR、fork、普通开发分支推送或未勾选的手动运行 | 只验证，不发布 |

在本GitHub仓库Actions Secrets配置`DOCKERHUB_USERNAME`和`DOCKERHUB_TOKEN`。目标仓库`vidbin/prism-gate`由用户创建并选择公开/私有。镜像公开时可直接`docker pull vidbin/prism-gate:latest`；私有时需先在部署机登录。正式部署优先使用Actions摘要中登记的`vidbin/prism-gate@sha256:...`精确引用。发布凭证仅作用于publish步骤，使用临时Docker认证目录，任务结束清理。

源码SHA、GitHub run URL、job结论及registry digest必须来自实际运行；只配置workflow、本地模拟push通过，均不能称GitHub或Docker Hub已发布成功。当前实际发布状态见[DP-001](workstreams/dockerhub-publishing.md)。缺少外部客户端等既有门槛仍在PG-015保留blocked_external。

## 模型故障切换版本升级

本轮业务配置schema5与数据库schema版本分开管理；当前配置库schema8/日志库schema3保持不变。集群所有节点均升级到支持业务schema5的程序后，才能发布新业务配置；旧二进制不得继续承接新配置流量。相关能力及验证见[FO-003证据](evidence/FO-003.md)。

读取schema1–4历史模型时按兼容原策略运行。管理员在“模型与报价→编辑→基本配置”明确选择“跨渠道故障切换”，设置本模型的四项预算并保存草稿、发布后，才对新请求生效；新建模型默认3渠道/每渠道2Key/共6次调用/900秒。设置中的旧次数及总时长只约束兼容模式，连接/首响应/流式无数据阶段超时继续适用。业务回滚产生新活动版本，保留即时Key停用状态；业务回滚不等于二进制降级。

Responses已有状态的续接固定原渠道、原目标和原Key，不因调大预算而切换身份。Nginx保持`proxy_next_upstream off`，避免代理层叠加重放。本轮未更新运行4181预览；候选镜像为`prismgate:fo003-candidate`，验证结果不代表镜像已推送或生产已部署。
