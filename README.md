# VanillaStatus

VanillaStatus 是以 [Lite 2.4.0](https://github.com/nuomiiiii/Lite/releases/tag/2.4.0) 为基线的自托管服务器监控项目。Lite 提供节点状态、历史指标、流量与成本统计，以及延迟监测和告警。

## 开发基线

- Lite 后端基线为 [`01bf90c5`](https://github.com/nuomiiiii/Lite/commit/01bf90c55d8a53891ae778bdda2205dba880bcf4)。系统管理界面使用配套的 [Lite Web 2.4.0](https://github.com/nuomiiiii/Lite-web/tree/2.4.0)，公开状态页沿用基线内置的 Lite Theme。
- 本轮只切换基线。原 Komari 版 VanillaStatus 的访客可见性等定制未迁移，也未发布基于 Lite 的 VanillaStatus 镜像。既有 VanillaStatus `latest` 属于原 Komari 发行线。
- 后续二开版本沿用 `<基线>-r<修订号>`。Lite 2.4.0 上的首个 VanillaStatus 正式版本将从 `2.4.0-r1` 开始。

## 试用上游基线

在隔离环境使用 [Lite 官方镜像](https://github.com/nuomiiiii/Lite/pkgs/container/lite)，并为测试实例创建独立的数据目录。

```yaml
services:
  lite:
    image: ghcr.io/nuomiiiii/lite:2.4.0
    ports:
      - "127.0.0.1:27777:27777"
    volumes:
      - ./lite-data:/app/data
```

运行 `docker compose up -d` 后，在本机访问 `http://127.0.0.1:27777`。既有 VanillaStatus 的数据库、Agent 与主题需另行验证迁移兼容性。部署和 Agent 配置参见 [Lite 使用手册](https://nuomiiiii.github.io/Lite-document/)。

## 从源码构建

准备 Go（版本见 `go.mod`）、C 编译器、Git 和 Node.js 24。在仓库根目录运行以下命令。

```bash
git clone --depth 1 --branch 2.4.0 https://github.com/nuomiiiii/Lite-web.git ../Lite-web-2.4.0
(
  cd ../Lite-web-2.4.0
  npm ci
  VITE_SYSTEM_UI_BUILD=1 VITE_BASE_URL=/system-assets/ npm run build
)
cp -R ../Lite-web-2.4.0/dist web/public/systemUI/
go vet ./...
go test ./... -count=1 -timeout 10m
go build -o Lite .
./Lite server -l 127.0.0.1:27777
```

## 许可证

Lite 及其上游归属见 [MIT 许可证](LICENSE) 和 [NOTICE](NOTICE)。
