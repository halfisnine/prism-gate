# 存储维护、状态采样与恢复

适用PG-014。单实例SQLite、多实例共享PostgreSQL；不引入备份服务或监控容器。数据面、业务配置回滚、数据库灾难恢复是不同操作。普通模型配置回退使用后台版本回滚，不能用旧数据库覆盖即时Key状态。

## 保留与空间

请求元数据、尝试和失败正文保留7×24小时，操作审计保留30×24小时。以UTC时间为准，截止时刻及之前算过期。读取请求列表、详情和快照时就执行期限检查；尚未被后台物理删除的过期正文也不能读取，详情返回410 `log_expired`。Key当前启停状态及停用原因不随历史审计清除。

日志worker启动及每小时清理，每批最多200个请求及其关联正文/尝试，最多4批且共用2秒deadline；仍有积压或失败则1分钟后续做，避免每小时800条成为吞吐上限；审计每小时最多200条、与旧资源回收共用2秒。繁忙或超时留下下次再做，状态页显示时间与失败次数。清理积压大时物理删除可能延后，读取期限继续有效。没有整库VACUUM；SQLite执行有界检查点，未被读事务钉住时尝试截断WAL。临时正文文件只在本项目数据目录的`tmp/`下管理，结束/取消即释放，重启清理其遗留，不遍历其他项目。

启动项`limits.logs_database_bytes`默认536870912（512MiB）。SQLite限制主文件页数，写入worker计入已知主文件/WAL/SHM，允许复用已释放主文件页；长读事务钉住的WAL继续计费。预算为有界批次近似，不能宣称整个数据目录、文件系统或WAL在所有时刻都严格小于512MiB。清理释放页后可继续写，不执行整库压缩。应为配置库、临时文件、备份和文件系统本身预留额外空间。

PostgreSQL预算属于整个共享日志schema。短事务锁串行化预留，按序列化批次大小×2加每事件固定开销保守收费；60秒采样表和索引实际占用后重置预留。节点不能各自再获512MiB；已有预算采用参与节点的较小值，增大预算须在维护窗口明确调整所有节点及数据库预算记录。PostgreSQL旧版本行、TOAST、索引及后台回收会产生估计误差，因此不是物理硬上限，数据库管理员仍管理磁盘余量。日志失败丢弃当前有界批次并增加采集缺口，不回压同步推理。数据库整体失联时新推理仍按集群授权规则拒绝，不能因日志隔离而绕过配置权威。

## 轻量状态

系统状态页只在进入或手动刷新时读取；资源30秒、日志文件/schema估计60秒、cluster节点摘要30秒，standalone没有节点心跳。刷新仅取最新快照、连接池Stats及已有计数器；不重采样、不运行额外数据库探针、不全表COUNT或扫描文件树。审计查询单独按需分页。

CPU为两个采样点间的进程CPU时间/墙钟时间，100%等于一核；RSS为进程驻留内存，Go堆不等于RSS。资源65秒、磁盘125秒未更新即未知；单项失败不伪造零值。cluster摘要最多64个节点、一节点一行，90秒失联摘要过期。就绪展示允许低频采样延迟；实际`/readyz`和每次请求/发送的权威检查仍独立执行。页面显示正常不证明下游健康。

## SQLite全停备份与恢复

CLI只支持完全停止后的SQLite备份，运行中同目录锁会拒绝，不提供不一致的热复制。先将外层入口摘流，等待排空并停止服务，再运行同版本二进制。不要让重启策略在备份期间拉起旧实例。

```bash
# 所有路径均替换为本部署的实际路径；目标目录必须尚不存在。
prismgate backup --config /srv/prismgate/config.yaml \
  --output /srv/backups/prismgate-20261127 --include-logs=true
prismgate restore --source /srv/backups/prismgate-20261127 \
  --destination /srv/prismgate-restored
```

backup持有独占目录锁，将两库WAL完整checkpoint并关闭后，再以固定缓冲复制`config.sqlite`、`master.key`、`startup.yaml`和可选`logs.sqlite`。备份目录0700、文件0600，manifest记录SHA-256。失败删除仅本次创建的目标目录，不覆盖旧备份。备份仍包含原始失败认证头和凭证，应按私有数据保管。

restore先检查文件白名单、大小受限manifest和校验和，复制时再校验，然后校验数据库schema、主密钥匹配及活动版本。新目录中的`config.yaml`将数据目录指向恢复位置，保留原监听和接入凭证；先在隔离监听/端口检查，避免和旧部署同时接流量。恢复验证至少包括：

1. 活动版本与备份前一致，草稿可读，Key状态revision/停用原因不丢失。
2. 下游Key能够解密（使用项目测试环境拨测或受控模拟下游；真实付费拨测另行授权）。
3. 包含日志时请求/失败快照可读且仍受7天期限限制，未包含时初始化空日志库。
4. `healthcheck --config ...`及`/readyz`通过，再恢复入口。启动项/外部证书文件如有单独挂载，需独立保留并核对。

不要手工复制运行中的`.sqlite`；不能忽略WAL，也不要用`restore`覆盖运行目录。本项目自动恢复演练包含真实配置、加密Key、停用原因和失败快照，错误主密钥/损坏校验和/已有目标均拒绝。

## PostgreSQL一致备份与恢复

SQLite备份CLI会拒绝PostgreSQL。使用与数据库兼容的官方`pg_dump`/`pg_restore`，一次dump同一数据库中的两个schema，获取同一MVCC一致快照。数据库工具在运维环境按需执行，无需常驻附属容器。认证通过权限0600的service/pass文件或数据库运维现有方式提供，不把密码写入shell历史。

为了让数据库、节点启动项、凭证代次及共享主密钥一致，建议采用维护窗口：进入维护→所有节点摘流/排空/停止→保存各节点启动配置、DSN文件及同一份master.key→dump。维护/凭证操作见[CLUSTER.md](CLUSTER.md)。`pg_dump`本身支持在线一致快照，但不能保证同时手工复制的配置文件属于同一凭证代次。

```bash
# service配置由管理员预先建立，示例不包含密码。
umask 077
PGSERVICE=prismgate-backup pg_dump --format=custom \
  --schema=prismgate_config --schema=prismgate_logs \
  --file=/srv/backups/prismgate.dump
# 由数据库管理员预先创建隔离的全新恢复数据库及角色。
PGSERVICE=prismgate-restore pg_restore --exit-on-error --single-transaction \
  --no-owner --no-privileges --dbname=prismgate_restored \
  /srv/backups/prismgate.dump
```

备份校验和、工具/服务端版本、活动版本、auth_epoch和备份时间一并记录。源和目标角色、数据库创建及权限由数据库管理员维护，dump不代替角色/集群级备份。恢复到隔离数据库，不清空原库；只在匹配的共享主密钥、三个接入凭证摘要、auth_epoch和不同instance_id配置下启动节点。维护快照恢复后仍处维护状态，先核对`cluster-status`、活动版本、Key状态/秘密、Responses关联和日志，再按维护流程退出；重启两节点确认ready后恢复入口。失败保留原库，不在新旧数据库同时处理同一Key池。

本项提供一致步骤；自动同机共享数据库故障验证见PG-013/PG-014证据。真实生产备份、跨VPS恢复和外部客户端联调仍需部署环境，不能把本文命令写出当作已执行。

## 资源测量边界

运行`scripts/resource-smoke.py`使用200渠道×10模型、每渠道4个Key和本地模拟下游；固定16并发/8队列、0.75CPU/160MiB、GOMEMLIMIT96MiB。原始数据在`docs/evidence/artifacts/pg014/`。宿主机配置及共驻容器摘要一并记录。

512MiB/1GiB标签场景都只约束本应用容器，其余352/864MiB仅是部署预算分配，**不是**实际512MiB/1GiB宿主机或对邻居施加内存压力的实验。不能由此承诺在任意共享小VPS同样可用。默认建议仍是低配单实例SQLite；多实例容量须加上所有应用、PostgreSQL、Nginx和共机应用。
