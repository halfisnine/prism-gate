# PrismGate 独立开发环境

参考相邻 upstream-gateway 的工具容器工作方式，仅复用已缓存的固定 Go 镜像，不引用其源码、业务规则、数据、凭证、缓存、开发端口或运行容器。

在任意当前目录均可通过本项目 `.dev/run` 路径执行命令：

```sh
.dev/run go version
.dev/run go mod download
.dev/run go test ./...
CGO_ENABLED=1 .dev/run go test -race ./...
.dev/run go vet ./...
.dev/run go build -o /artifacts/prismgate ./cmd/prismgate
```

Go 固定为 1.26.10，镜像及摘要见 `toolchains.lock.json`，不自动跟随 latest；`--pull=never` 使用已有镜像。移机时先按锁文件拉取镜像，再验证版本。海外可设置 `PRISMGATE_DEV_IMAGE_SOURCE=official` 使用相同摘要的官方入口。

容器最多 2 CPU / 2 GiB、无额外 swap，完整构建与其他项目错峰。依赖与编译缓存位于本项目 `.cache/dev/`，产物位于 `build/dev/`，均不提交。网络代理可单次设置 `GOPROXY`，不关闭 TLS 或校验和校验。

正式前端在 `web/` 构建，Go 测试及二进制构建前先执行 `npm --prefix web ci` 和 `npm --prefix web run build`。浏览器原型仍在 `prototype/` 独立构建。开发数据、临时凭证仅放本项目已忽略的 `.dev/private/` 下。

工具入口不发布端口、不启动或修改相邻服务。代码提交、CI 构建、镜像发布、生产部署是不同操作；Docker Hub发布目标和触发条件见`docs/workstreams/dockerhub-publishing.md`。本地开发命令不自动发布或部署。
