<div align="center">

<img src="https://raw.githubusercontent.com/Lorikein12138/VanillaAPI/98eb379c2427edf9b09fa891b6796194fa51bd8f/.github/assets/VanillaClub-rounded-square-1024.png" alt="VanillaClub" width="128" />

# VanillaStatus

[![Go](https://img.shields.io/badge/Go-1.25.0-00ADD8.svg)](https://go.dev/)
[![React](https://img.shields.io/badge/React-19-61DAFB.svg)](https://react.dev/)
[![SQLite](https://img.shields.io/badge/SQLite-3-003B57.svg)](https://www.sqlite.org/)
[![Docker](https://img.shields.io/badge/Docker-linux%2Famd64-2496ED.svg)](https://hub.docker.com/r/lorikein12138/vanillastatus)
[![License](https://img.shields.io/badge/License-MIT-2EA44F.svg)](https://github.com/Lorikein12138/VanillaStatus/blob/master/LICENSE)

**自托管服务器监控面板 · 自由选择向访客公开的监控数据**

</div>

## 项目概述

VanillaStatus 基于 [Komari](https://github.com/komari-monitor/komari) 二次开发。你可以在同一块面板上管理多台服务器，向访客展示节点是否在线、网络延迟和资源用量，同时把价格、到期日和剩余价值留给管理员查看。

> [!IMPORTANT]
> **首次公开站点前，请检查账单可见性。** 未配置时，VanillaStatus 沿用 Komari 的公开范围。如需隐藏账单，请在「系统设置 → 访客可见性」中点击「账单仅管理员可见」，再点击「保存访客可见性」。

## 核心功能

- **节点监控** · 查看各节点的在线状态、运行时间、CPU、内存和磁盘用量，回看历史负载。
- **网络监测** · 跟踪上下行速率、累计流量和限额使用比例，通过 Ping 任务查看延迟与丢包率。
- **事件通知** · 为节点设置离线通知和宽限期，按日、周或月接收流量报告。
- **账单管理** · 记录节点价格、币种、计费周期和到期日，查看剩余天数与剩余价值。
- **访客可见性** · 按类别或单个字段控制公开范围，匿名访客和临时分享链接的使用者遵循同一套字段规则。

## 技术栈

| 组件 | 技术 |
| --- | --- |
| 后端 | Go 1.25.0、Gin、GORM |
| 默认界面 | React 19、TypeScript、Vite |
| 主数据库 | SQLite |
| 监控数据 | 默认使用 SQLite，也可接入 MySQL 或 PostgreSQL |
| 容器镜像 | Docker Hub 和 GHCR，支持 Linux amd64 |

---

<a name="quick-start"></a>

## 快速部署

在已安装 Docker 和 Docker Compose 的 Linux amd64 主机上，新建一个目录，将以下内容保存为 `compose.yaml`。

```yaml
services:
  komari:
    image: lorikein12138/vanillastatus:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:25774:25774"
    volumes:
      - ./data:/app/data
```

镜像默认执行 `/app/komari server`，监听容器端口 `25774`。示例只允许从部署主机访问，远程安装时可使用 SSH 端口转发。

在 `compose.yaml` 所在目录拉取镜像，查看镜像摘要。

```bash
docker compose pull --policy always komari
docker image inspect lorikein12138/vanillastatus:latest --format '{{json .RepoDigests}}'
```

核对摘要与 [Container Release](https://github.com/Lorikein12138/VanillaStatus/actions/workflows/publish-container.yml) 对应版本的发布记录一致后，启动服务。

```bash
docker compose up -d --pull never komari
docker compose ps
docker compose logs --tail 50 komari
```

打开 `http://127.0.0.1:25774/install`，按向导创建管理员账号、填写站点信息并配置监控数据库。完成安装并确认访客权限后，再通过反向代理开放站点。

<a name="visitor-visibility"></a>

## 访客可见性

在「系统设置 → 访客可见性」中，可以一次开关整类数据，也可以只勾选需要公开的字段。保存后，用未登录的浏览器窗口检查实际展示效果。

| 类别 | 可单独控制的字段示例 |
| --- | --- |
| 节点资料 | 名称、地区、分组、系统、硬件、脱敏 IP |
| 运行状态 | 在线状态、运行时间、CPU、内存、磁盘、GPU、温度 |
| 网络 | 上下行速率、累计流量、流量限额、延迟、丢包率 |
| 账单 | 价格、币种、计费周期、到期日、剩余天数、剩余价值 |

服务端在返回监控数据前过滤字段。私有站点、隐藏节点和 IP 脱敏规则仍然生效。例如，即使勾选「脱敏 IP」，也需要在站点设置中允许向访客发送脱敏 IP。

### 主题

镜像仅包含默认界面。Glass 等第三方主题需在后台主题页单独安装和维护，文件保存在 `/app/data/theme`。升级时保留原有数据挂载。隐藏字段后，第三方主题是否收起对应的卡片或列取决于主题自身的实现。

<a name="upgrade"></a>

## 升级与回滚

### 升级

1. 记录当前容器的镜像 ID，保留旧镜像。停止服务后，备份 `compose.yaml` 和整个 `./data` 目录，包括已安装的主题。使用外部监控数据库时，请另行备份该数据库。

   ```bash
   docker inspect --format '{{.Image}}' "$(docker compose ps -q komari)"
   docker compose stop komari
   ```

2. 完成备份后，按[快速部署](#quick-start)中的命令拉取镜像、核对摘要并重建服务。沿用原有数据目录。
3. 再次记录镜像 ID，检查节点上报、历史数据和主题显示，并以访客身份核对可见字段。

### 回滚

暂停公网访问，停止服务，换回原来的 Compose 配置和主题。如需恢复数据，使用与旧版本匹配的备份。将下方的 `<旧镜像 ID>` 替换为升级前记录的值。

```bash
docker image tag '<旧镜像 ID>' lorikein12138/vanillastatus:latest
docker compose up -d --pull never komari
```

> [!WARNING]
> **回滚到原版 Komari 可能重新公开账单。** 如果账单需要保密，请先将回滚实例设为私有站点，撤销临时分享，确认访客无法读取账单后再恢复公网访问。

---

## 开发与构建

后端基于 [Komari 1.6.2](https://github.com/komari-monitor/komari/releases/tag/1.6.2)，对应提交 `ae1ae2a2e2df78dfdc262639f6d20734fd9dacbb`。构建脚本从 [komari-web 固定提交](https://github.com/komari-monitor/komari-web/tree/1dba84a866b326a47d549c3cbee3aa09e2d024cc) 获取前端源码，应用 `frontend/default-theme.patch` 后构建默认界面。

### 本地运行

在 Linux 或 WSL 中准备 Go（版本见 `go.mod`）、C 编译器、Node.js 24、npm、Git、tar 和 zstd。从仓库根目录执行以下命令。

```bash
bash scripts/build-default-theme.sh
go vet ./...
go test ./... -count=1 -timeout 10m
go build -o vanillastatus .
./vanillastatus server --listen 127.0.0.1:25774
```

<details>
<summary><strong>构建并导出离线镜像</strong></summary>

在联网的 Linux 或 WSL 构建环境中，从发布标签构建并导出镜像。以下以 `1.6.2-r2` 和 Linux amd64 为例。

```bash
version=1.6.2-r2
git switch --detach "$version"
docker build --platform linux/amd64 \
  --build-arg REVISION="$(git rev-parse HEAD)" \
  --tag "vanillastatus:$version" .
docker save "vanillastatus:$version" | gzip > "vanillastatus-$version-linux-amd64.tar.gz"
```

将压缩包传到目标主机。如需更换已有实例，请先完成升级前的备份。导入镜像后，直接使用本地镜像启动服务。

```bash
version=1.6.2-r2
docker load --input "vanillastatus-$version-linux-amd64.tar.gz"
docker image tag "vanillastatus:$version" lorikein12138/vanillastatus:latest
docker compose up -d --pull never komari
```

</details>

## 版本与发布

版本号采用 `<Komari 基线>-r<修订号>`。同一基线从 `r1` 开始递增，例如 `1.6.2-r1`、`1.6.2-r2`。升级 Komari 基线后从 `r1` 重新开始。

| 镜像仓库 | 固定版本示例 |
| --- | --- |
| [Docker Hub](https://hub.docker.com/r/lorikein12138/vanillastatus) | `lorikein12138/vanillastatus:1.6.2-r2` |
| GHCR | `ghcr.io/lorikein12138/vanillastatus:1.6.2-r2` |

代码通过 PR 合入 `master`。提交和 PR 标题采用 `type(scope): 中文说明`。

1. 发布前同步更新 `utils/version.go` 和 `Dockerfile` 中的默认版本。
2. 合入 `master` 后，在对应提交上创建与版本号同名的 Git 标签，并发布 [GitHub Release](https://github.com/Lorikein12138/VanillaStatus/releases)。
3. [Container Release](https://github.com/Lorikein12138/VanillaStatus/actions/workflows/publish-container.yml) 从发布标签构建镜像，将同一构建推送至两个仓库。只有 GitHub 最新正式版会更新两个 `latest` 标签。

如需补发镜像，可在 `master` 上手动运行同一工作流，填写已发布的版本标签。工作流仅接受包含 `1.6.2-r2` 对应提交的版本。

## Star History

<a href="https://www.star-history.com/#Lorikein12138/VanillaStatus&amp;Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Lorikein12138/VanillaStatus&amp;type=Date&amp;theme=dark" />
    <img alt="VanillaStatus GitHub Star 趋势" src="https://api.star-history.com/svg?repos=Lorikein12138/VanillaStatus&amp;type=Date" />
  </picture>
</a>

---

## 许可证

Komari 后端采用 [MIT 许可证](https://github.com/Lorikein12138/VanillaStatus/blob/master/LICENSE)。第三方声明见 [NOTICE](https://github.com/Lorikein12138/VanillaStatus/blob/master/NOTICE)。

---

<div align="center">

**如果 VanillaStatus 对你有帮助，欢迎给项目点个 Star！**

</div>
