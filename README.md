# VanillaStatus

VanillaStatus 是基于 [Komari](https://github.com/komari-monitor/komari) 二次开发的自托管服务器监控面板。

## 开发基线

- 后端源码来自 [Komari 1.6.2](https://github.com/komari-monitor/komari/releases/tag/1.6.2)，对应提交 `ae1ae2a2e2df78dfdc262639f6d20734fd9dacbb`。
- 默认主题由 CI 从 [komari-web 固定提交](https://github.com/komari-monitor/komari-web/tree/1dba84a866b326a47d549c3cbee3aa09e2d024cc) 构建。前端源码在上游的独立仓库。

## 版本与发布

VanillaStatus 使用 `<Komari 基线>-r<修订号>` 作为项目版本。同一基线上的每次发布递增修订号，例如 `1.6.2-r1`、`1.6.2-r2`。升级 Komari 基线后从 `r1` 重新开始。

发布前同步更新 `utils/version.go` 和 `Dockerfile` 中的默认版本。变更合入 `master` 后，在同一提交上创建同名 Git 标签并发布 GitHub Release。工作流从发布标签构建 Linux amd64 镜像，并把同一构建推送到 Docker Hub 和 GHCR。只有 GitHub 的最新正式发布会更新两个仓库的 `latest` 标签。

- Docker Hub 使用 `docker.io/lorikein12138/vanillastatus:<版本>`。
- GHCR 使用 `ghcr.io/lorikein12138/vanillastatus:<版本>`。

从 [Container Release](https://github.com/Lorikein12138/VanillaStatus/actions/workflows/publish-container.yml) 开始发布镜像。自动触发点是 GitHub Release 正式发布。已发布版本可以在 `master` 上手动运行同一工作流，填写版本标签补发。

## 开发与验证

准备 Go（版本见 `go.mod`）、Node.js 24、Git、tar 和 zstd。在 Linux 或 WSL 中，从仓库根目录运行：

```bash
bash scripts/build-default-theme.sh
go vet ./...
go test ./... -count=1 -timeout 10m
go build -o vanillastatus .
./vanillastatus server
```

代码通过 PR 合入 `master`。提交和 PR 标题采用 `type(scope): 中文说明`。

## 访客可见性

管理员可在后台的「系统设置 → 访客可见性」调整全站访客字段。未配置时沿用 Komari 基线的公开范围。只向管理员展示账单时，关闭「账单」整类并保存。既有的私有站点、隐藏节点与 IP 脱敏规则会继续限制访客访问。

## 镜像与部署

生产 Compose 使用 `image: docker.io/lorikein12138/vanillastatus:latest`。切换前备份 Compose 和持久化目录，并记录当前容器的镜像 ID。用 `docker compose pull komari` 拉取后，核对镜像摘要与发布工作流记录一致，再用 `docker compose up -d --pull never komari` 重建服务。回滚时可将保留的旧镜像重新标记为 `docker.io/lorikein12138/vanillastatus` 的 `latest`，并用同一条重建命令启动。

需要离线交付时，可以在 Linux 或 WSL 中从发布标签构建。以下以 `1.6.2-r2` 和 Linux amd64 为例。

```bash
version=1.6.2-r2
git switch --detach "$version"
docker build --platform linux/amd64 \
  --build-arg REVISION="$(git rev-parse HEAD)" \
  --tag "vanillastatus:$version" .
docker save "vanillastatus:$version" | gzip > "vanillastatus-$version-linux-amd64.tar.gz"
```

离线部署时，可以导入镜像并赋予生产 Compose 使用的镜像名。

```bash
version=1.6.2-r2
docker load --input "vanillastatus-$version-linux-amd64.tar.gz"
docker image tag "vanillastatus:$version" docker.io/lorikein12138/vanillastatus:latest
```

镜像沿用 `/app/data` 持久化目录、`25774` 容器端口和 `server` 启动命令。镜像随附项目的默认界面。Glass 等第三方主题由站点在后台主题页独立安装和维护，已安装的主题保存在 `/app/data/theme`，升级镜像时沿用原有数据挂载。第三方主题是否收起隐藏字段对应的界面元素取决于主题本身，访客响应始终由服务端按权限过滤。

升级前备份持久化数据、Compose 配置和现有主题。回滚时换回原镜像和原主题。旧版 Komari 会按其原有规则向访客返回数据，可能重新公开账单。需要维持账单保密时，先将回滚实例置于私有站点模式并撤销临时分享，再恢复公网流量。

## 许可证

Komari 后端按 [MIT 许可证](LICENSE) 提供。第三方声明见 [NOTICE](NOTICE)。
