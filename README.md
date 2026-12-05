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

## 许可证

Komari 后端按 [MIT 许可证](LICENSE) 提供。第三方声明见 [NOTICE](NOTICE)。
