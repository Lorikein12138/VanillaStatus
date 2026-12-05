# VanillaStatus

VanillaStatus 是基于 [Komari](https://github.com/komari-monitor/komari) 二次开发的自托管服务器监控面板。

## 开发基线

- 后端源码来自 [Komari 1.6.2](https://github.com/komari-monitor/komari/releases/tag/1.6.2)，对应提交 `ae1ae2a2e2df78dfdc262639f6d20734fd9dacbb`。
- 默认主题由 CI 从 [komari-web 固定提交](https://github.com/komari-monitor/komari-web/tree/1dba84a866b326a47d549c3cbee3aa09e2d024cc) 构建。前端源码在上游的独立仓库。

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

### 镜像和 Glass 主题

以下命令在 Linux 或 WSL 的仓库根目录运行。按目标主机架构设置 `--platform`，然后将构建的镜像导入部署主机。

```bash
docker build --platform linux/amd64 \
  --build-arg REVISION="$(git rev-parse HEAD)" \
  --tag vanillastatus:1.6.2-vanillastatus.1 .
docker save --output vanillastatus-image.tar vanillastatus:1.6.2-vanillastatus.1
docker load --input vanillastatus-image.tar
```

镜像沿用 `/app/data` 持久化目录、`25774` 容器端口和 `server` 启动命令。Glass 安装包位于镜像内的 `/usr/share/vanillastatus/Glass.zip`。运行新版镜像后，从容器复制安装包并在后台主题页上传。已经安装的旧 Glass 需要同步升级，才能根据字段是否可见收起卡片和图表。主题保留 `Glass` 标识，如原目录有额外静态资源，升级前先备份并按需恢复。

升级前备份持久化数据、Compose 配置和现有主题。回滚时换回原镜像和原主题。旧版 Komari 会按其原有规则向访客返回数据，可能重新公开账单。需要维持账单保密时，先将回滚实例置于私有站点模式并撤销临时分享，再恢复公网流量。

## 许可证

Komari 后端按 [MIT 许可证](LICENSE) 提供。第三方声明见 [NOTICE](NOTICE)。
