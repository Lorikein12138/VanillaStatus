<div align="center">

<img src="https://raw.githubusercontent.com/Lorikein12138/VanillaAPI/98eb379c2427edf9b09fa891b6796194fa51bd8f/.github/assets/VanillaClub-rounded-square-1024.png" alt="VanillaClub" width="128" />

# VanillaStatus

[![Go](https://img.shields.io/badge/Go-1.26.10-00ADD8.svg)](https://go.dev/)
[![React](https://img.shields.io/badge/React-19-61DAFB.svg)](https://react.dev/)
[![SQLite](https://img.shields.io/badge/SQLite-3-003B57.svg)](https://www.sqlite.org/)
[![Docker](https://img.shields.io/badge/Docker-Docker%20Hub-2496ED.svg)](https://hub.docker.com/r/lorikein12138/vanillastatus)
[![License](https://img.shields.io/badge/License-MIT-2EA44F.svg)](LICENSE)

**自托管服务器监控面板 · 自由选择向访客公开的监控数据**

</div>

## 项目概述

VanillaStatus 基于 [Lite 2.4.1](https://github.com/nuomiiiii/Lite/releases/tag/2.4.1) 二次开发。你可以在同一块面板上查看服务器状态、历史负载和网络质量，并决定是否公开套餐带宽、流量、价格和到期时间。

> [!IMPORTANT]
> **首次公开站点前，请检查访客可见性。** 升级默认沿用 Lite 的公开范围。如需隐藏账单，请在后台「站点设置 → 访问设置」分别关闭「账单价格与计费周期」和「到期时间与自动续费」。每项开关修改后即时保存。

## 核心功能

- **节点监控** · 查看在线状态、CPU、内存和磁盘用量，回看历史指标。
- **网络监测** · 跟踪上下行速率、流量用量和限额，通过 Ping 任务查看延迟和丢包，并查看已配置的回程线路。
- **事件通知** · 配置离线告警和流量报告。
- **账单管理** · 记录节点价格、币种、计费周期和到期时间，查看剩余价值。
- **访客可见性** · 独立控制八类信息。匿名访客和临时分享用户遵循同一套字段规则。

## 技术栈

| 组件 | 技术 |
| --- | --- |
| 后端 | Go 1.26.10、Gin、GORM |
| 管理界面 | Lite Web 2.4.1、React 19、TypeScript、Vite |
| 公开状态页 | Lite Theme 1.3.2 |
| 主数据库 | SQLite |
| 监控数据 | 默认使用 SQLite，也可接入 MySQL 或 PostgreSQL |
| 容器部署 | Docker Compose、Docker Hub |

---

<a name="quick-start"></a>

## 快速部署

> [!NOTE]
> 使用镜像前，请在 [GitHub Releases](https://github.com/Lorikein12138/VanillaStatus/releases) 核对版本。也可按[开发与构建](#开发与构建)生成项目镜像，使用本地镜像启动。

在已安装 Docker 和 Docker Compose 的主机上，将以下内容保存为 `compose.yaml`。

```yaml
services:
  vanillastatus:
    image: lorikein12138/vanillastatus:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:27777:27777"
    volumes:
      - ./data:/app/data
```

使用仓库镜像时，先拉取并核对摘要，再启动服务。使用自行构建的本地镜像时，可直接执行后半段启动命令。

```bash
docker compose pull --policy always vanillastatus
docker image inspect lorikein12138/vanillastatus:latest --format '{{json .RepoDigests}}'
```

```bash
docker compose up -d --pull never vanillastatus
docker compose ps
docker compose logs --tail 50 vanillastatus
```

打开 `http://127.0.0.1:27777/install`，按向导创建管理员账号并配置监控数据库。确认访客权限后，通过反向代理开放站点。Agent 安装和连接参见 [Lite 使用手册](https://nuomiiiii.github.io/Lite-document/)。

<a name="visitor-visibility"></a>

## 访客可见性

在「站点设置 → 访问设置」按需切换以下开关。管理员登录后可查看完整信息，临时分享链接沿用访客权限。隐藏节点和私有站点的规则继续生效。

| 开关 | 公开权限键 | 受控内容 |
| --- | --- | --- |
| 硬件配置与操作系统 | `hardware` | CPU、系统、虚拟化、GPU 设备和各项容量 |
| 部分 IP 地址 | `ip` | IPv4 和 IPv6 掩码，默认关闭 |
| 实时与历史负载 | `load` | 资源使用、进程、连接数和上下行速率 |
| 回程线路 | `return_route` | 回程线路、关联任务和阻断标记 |
| 套餐带宽 | `bandwidth` | 节点套餐带宽 |
| 流量用量 | `traffic` | 累计值、增量、限额和重置时间 |
| 账单价格 | `price` | 金额、币种和计费周期 |
| 到期时间 | `expiry` | 到期时间、时区和自动续费 |

公开 API 会省略受限字段，受限回程与指标序列返回空数组。剩余价值要求价格与到期时间均可见。如需避免访客按速率估算流量，可同时关闭负载和流量。公开备注、标签和自定义 HTML 中的自由文本由站点管理员维护。

### 主题

默认 Lite Theme 根据实际可见的字段渲染。已安装的官方 Lite Theme 1.3.1、1.3.2 如匹配原版文件指纹，会使用内置适配资源，并保留本地主题文件和 PWA 配置。

第三方主题可通过 `/api/public` 的 `data.visibility` 或 RPC `common:getPublicInfo` 的 `visibility` 读取当前有效权限，并按字段处理缺失值。Glass 等独立主题在后台安装和维护，文件位于 `/app/data/theme`。

<a name="upgrade"></a>

## 升级与回滚

### 升级

Lite 2.4.1 已移除从 Komari 直接迁移的向导、旧数据库和备份接管，以及 `KOMARI_*` 环境变量支持。从 VanillaStatus 2.4.0 升级时，继续使用现有的 Lite 数据目录。全新安装默认关闭远程管理和 MCP。

1. 记录当前镜像 ID，并保留旧镜像。停止服务后备份 Compose 配置和整个数据目录。使用外部监控数据库时也请单独备份数据库。

   ```bash
   docker inspect --format '{{.Image}}' "$(docker compose ps -q vanillastatus)"
   docker compose stop vanillastatus
   ```

2. 按[快速部署](#quick-start)拉取、核对镜像摘要并重建服务，保留原有数据挂载。
3. 检查节点上报、历史数据和主题。退出登录后再核对访客能读取的字段。

### 回滚

暂停公网访问，停止服务，更换为升级前的 Compose 配置和镜像。如需恢复数据，使用与旧版本匹配的备份。

```bash
docker image tag '<旧镜像 ID>' lorikein12138/vanillastatus:latest
docker compose up -d --pull never vanillastatus
```

> [!WARNING]
> **旧版本可能沿用原有公开范围。** 若已通过本版本隐藏监控或账单数据，恢复公网访问前，请先检查私有站点与临时分享设置，并用访客身份复核接口。

---

## 开发与构建

后端基线为 Lite 2.4.1 的 [`b5945633`](https://github.com/nuomiiiii/Lite/commit/b59456338f964258423bd041f01fa48fd372e7b0)。前端脚本校验固定的 [Lite Web 2.4.1](https://github.com/nuomiiiii/Lite-web/tree/2.4.1) 与 [Lite Theme 1.3.2](https://github.com/nuomiiiii/Lite-theme/tree/v1.3.2) 提交，应用 `patches/` 下的补丁，然后测试并生成 Go 嵌入资源。

### 本地运行

在 Linux 或 WSL 中准备 Go（版本见 `go.mod`）、C 编译器、Node.js 24、npm、Git 和 Bash，从仓库根目录执行以下命令。

```bash
bash scripts/build-frontend.sh
go vet ./...
go test ./... -count=1 -timeout 10m
go build -o Lite .
./Lite server -l 127.0.0.1:27777
```

<details>
<summary><strong>构建并导出离线镜像</strong></summary>

在 Linux amd64 构建环境中先生成嵌入资源和配套二进制文件，再打包镜像。

```bash
bash scripts/build-frontend.sh
CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -trimpath -o Lite-linux-amd64 .
docker build --platform linux/amd64 --tag lorikein12138/vanillastatus:latest .
docker save lorikein12138/vanillastatus:latest | gzip > vanillastatus-linux-amd64.tar.gz
```

在目标主机导入镜像，使用上面的 Compose 配置启动。

```bash
docker load --input vanillastatus-linux-amd64.tar.gz
docker compose up -d --pull never vanillastatus
```

</details>

## 版本与发布

版本号采用 `<Lite 基线>-r<修订号>`。同一基线从 `r1` 开始递增，例如 `2.4.1-r1`、`2.4.1-r2`。更换 Lite 基线后重新从 `r1` 开始。已发布版本以 [GitHub Releases](https://github.com/Lorikein12138/VanillaStatus/releases) 为准。

代码通过 PR 合入 `master`。提交与 PR 标题沿用 `type(scope): 中文说明`。

PR 检查沿用 [Lite 官方二进制构建矩阵](https://github.com/nuomiiiii/Lite/blob/01bf90c55d8a53891ae778bdda2205dba880bcf4/.github/workflows/build.yml)，覆盖 Windows 和 Linux 的八个目标。前端只测试和构建一次，后端测试和各目标共用该产物。访客可见性改动另由双前端回归、服务端权限回归和相关 Go 包的竞态检查覆盖。二开功能新增或修改时，随同 PR 更新相应回归覆盖。

## Star History

<a href="https://www.star-history.com/#Lorikein12138/VanillaStatus&amp;Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Lorikein12138/VanillaStatus&amp;type=Date&amp;theme=dark" />
    <img alt="VanillaStatus GitHub Star 趋势" src="https://api.star-history.com/svg?repos=Lorikein12138/VanillaStatus&amp;type=Date" />
  </picture>
</a>

---

## 许可证

Lite 及其上游采用 [MIT 许可证](LICENSE)。第三方声明见 [NOTICE](NOTICE)。

---

<div align="center">

**如果 VanillaStatus 对你有帮助，欢迎给项目点个 Star！**

</div>
