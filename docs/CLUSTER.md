# 共享PostgreSQL与维护操作

PG-013提供单机双进程真实数据库一致性能力。跨VPS、Nginx和Compose交付由PG-015验证。默认单实例继续使用SQLite；不能共享或复制SQLite文件模拟集群。

每个节点启动文件使用相同三份auth接入凭证、cluster.id/auth_epoch及32字节data_dir/master.key；cluster.instance_id唯一，data_dir各自独立。master.key和DSN文件权限0600。修改启动配置需要重启，业务配置仍由共享草稿发布。

```yaml
storage:
  driver: postgres
  data_dir: /var/lib/prismgate
  dsn_file: /run/prismgate/postgres.dsn
cluster:
  id: prismgate-main
  instance_id: node-a
  auth_epoch: 1
```

postgres.dsn内容形如`postgres://prismgate:REPLACE_PASSWORD@DB_HOST:5432/prismgate?sslmode=disable`。示例为占位值，不能原样部署。默认不加密数据库连接，仍需账号密码认证；可明确配置verify-full及CA，但不隐式变更sslmode。池上限配置/状态3个、日志1个。集群各节点使用共享主库，不接受只读副本作为即时状态权威。

维护/轮换使用独立本地运维目录和相同主密钥/DSN，避免与运行节点的数据目录进程锁冲突。以下路径均为占位示例。先在运行配置外准备旧代次ops.yaml与下一代next.yaml；下一代只改三个凭证、auth_epoch+1，保持集群及主密钥。

1. `prismgate cluster-maintenance --config ops.yaml --expected-auth-epoch 1 --enabled=true`。确认各节点readyz=503并停止新尝试；管理状态仍可查看。
2. 实际排空并停止全部服务/容器。心跳缺失不能代替停止确认。
3. `prismgate cluster-rotate --config ops.yaml --expected-auth-epoch 1 --next-config next.yaml`。事务结果不明确先`prismgate cluster-status --config ops.yaml`查权威代次，禁止盲目再推进。
4. 各节点同步新凭证和epoch后重启；仍在维护中。错误文件不会覆盖共享登记。部署失败保持维护，修复文件；需要恢复旧凭证时显式提交下一代，不能回写旧代次。
5. `prismgate cluster-maintenance --config next.yaml --expected-auth-epoch 2 --enabled=false`。确认就绪后恢复入口。业务配置回滚不会轮换接入凭证。

旧资源可在系统状态页手动回收，需当前草稿revision；Key详情可查看IP保留原因。CLI `prismgate resources-collect --config ops.yaml`使用相同事务保留屏障。保留时间到期仍有草稿/活动或会话引用时继续占用，不会提前改绑；资源释放后的历史版本只能查看，不能回滚。最近30版本是历史元数据保留，不是30份常驻快照。发现/拨测的每页发送也确认维护及原草稿revision；草稿独有秘密/IP按该工具原剩余期限+60秒余量保守保留，结束后不立即释放，每Key一条持久截止，不依赖心跳。

仓储测试显式指定私有测试DSN：`PRISMGATE_TEST_POSTGRES_DSN_FILE=/workspace/.dev/private/pg013/dsn-container CGO_ENABLED=1 .dev/run go test -race -count=1 ./internal/store`。每项创建并删除独立随机库，测试账号需CREATEDB。未提供DSN会明确skip，不算PostgreSQL验收。双进程故障脚本为scripts/cluster-smoke.py，要求项目专用容器prismgate-pg013-test、回环15438端口、.dev/private/pg013/dsn；会暂停这个测试容器，勿与仓储测试并发运行。无外部站点或生产数据库输入。
