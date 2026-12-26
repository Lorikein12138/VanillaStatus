# VanillaStatus

VanillaStatus 是以 [Lite 2.4.0](https://github.com/nuomiiiii/Lite/releases/tag/2.4.0) 为基线的自托管服务器监控项目。Lite 提供节点状态、历史指标、流量与成本统计，以及延迟监测和告警。

## 开发基线

- Lite 后端基线为 [`01bf90c5`](https://github.com/nuomiiiii/Lite/commit/01bf90c55d8a53891ae778bdda2205dba880bcf4)。系统管理界面使用配套的 [Lite Web 2.4.0](https://github.com/nuomiiiii/Lite-web/tree/2.4.0)，公开状态页使用 [Lite Theme 1.3.1](https://github.com/nuomiiiii/Lite-theme/tree/v1.3.1)。
- 访客可见性功能随本次 PR 提供，尚无包含该功能的发布版本。
- 后续二开版本沿用 `<基线>-r<修订号>`。Lite 2.4.0 上的首个 VanillaStatus 正式版本将从 `2.4.0-r1` 开始。

## 访客可见性

在管理后台的「站点设置 → 访问设置」中，每个开关单独保存。管理员登录后可查看完整信息，临时分享链接仍使用访客权限。升级时沿用原有公开范围，IP 默认关闭，开启后仅向访客返回掩码地址。

| 开关 | 公开权限键 | 受控内容 |
| --- | --- | --- |
| 硬件配置与操作系统 | `hardware` | CPU、系统、虚拟化、GPU 设备和各项容量 |
| 部分 IP 地址 | `ip` | 主题接口的 IPv4 和 IPv6 掩码 |
| 实时与历史负载 | `load` | 资源使用、进程、连接数和上下行速率 |
| 回程线路 | `return_route` | 回程线路、关联任务和阻断标记 |
| 套餐带宽 | `bandwidth` | 节点套餐带宽 |
| 流量用量 | `traffic` | 累计值、增量、限额和重置时间 |
| 账单价格 | `price` | 金额、币种和计费周期 |
| 到期时间 | `expiry` | 到期时间、时区和自动续费 |

第三方主题可从 `/api/public` 的 `data.visibility` 或 RPC `common:getPublicInfo` 的 `visibility` 读取当前调用者的有效权限。公开 API 会省略受限字段，受限回程与指标序列返回空数组。剩余价值要求价格与到期时间均可见。需避免按速率估算流量时，同时关闭负载和流量。名称、普通标签、公开备注和自定义 HTML 中的自由文本请自行核对。

已安装的官方 1.3.1 若匹配原版文件指纹，将优先使用内置适配资源，保留本地文件与主题设置。同版定制主题和较新版主题需自行适配缺失字段。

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

准备 Go（版本见 `go.mod`）、C 编译器、Git、Bash 和 Node.js 24。在仓库根目录运行以下命令。前端脚本校验固定的上游提交，应用 `patches/` 下的补丁，再测试并生成 Go 嵌入的管理界面和默认主题。

```bash
bash scripts/build-frontend.sh
go vet ./...
go test ./... -count=1 -timeout 10m
go build -o Lite .
./Lite server -l 127.0.0.1:27777
```

Dockerfile 使用预先编译的 `Lite-<操作系统>-<架构>` 可执行文件。构建各目标平台二进制文件前也需先运行前端脚本，确保两套界面已嵌入。

## 许可证

Lite 及其上游归属见 [MIT 许可证](LICENSE) 和 [NOTICE](NOTICE)。
