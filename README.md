# GitHub Downloader

面向 GitHub 公开 Release 的 Windows 原生客户端。当前交付覆盖 M0/M1 原型与 M2 官方网页、附件回退闭环，支持应用内官方域名映射、Release 查询、单流下载、暂停续传、SHA-256 校验及 SQLite 状态恢复。桌面界面采用融合标题栏和可折叠、可调宽的左侧导航，默认进入连接概览，提供 Release、下载任务、网络诊断、上游 IP 地址库、代理通道状态及应用设置。面板风格和交互约定见 [DESIGN.md](DESIGN.md)。

## 开发与构建

依赖锁定为 Go 1.27.5、MyGo v1.0.0-beta.11、modernc.org/sqlite v1.64.0。Go module 的最低语言版本为 1.27.3；本轮验证平台为 Windows x64。

```powershell
go test ./...
go vet ./...
go test -race ./internal/...
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.11 build -skip-installer
go build -o build/github-downloader-cli.exe ./cmd/cli
```

原生程序输出为 `build/windows-amd64/GitHub Downloader.exe`。状态默认保存在系统用户配置目录下的 `GitHubDownloader/state.db`；Windows 对应 `%APPDATA%/GitHubDownloader/state.db`。CLI 可通过 `--data-dir` 使用独立状态目录。

## CLI

全局参数放在子命令之前：

```powershell
build/github-downloader-cli.exe hosts
build/github-downloader-cli.exe release jqlang/jq
build/github-downloader-cli.exe release https://github.com/jqlang/jq/releases/tag/jq-1.8.2
build/github-downloader-cli.exe download <原始附件URL> <新文件路径> [官方SHA256]
build/github-downloader-cli.exe tasks
build/github-downloader-cli.exe resume <任务ID>
build/github-downloader-cli.exe --system-dns release jqlang/jq
```

`download` 可用 Ctrl+C 暂停，之后用同一状态目录中的任务 ID 恢复。只接受原始公开 GitHub Release 附件入口；临时签名地址不持久化。显式提供的摘要需来自独立可信来源；CLI 不把用户输入的摘要来源自动认证为 GitHub 官方。原生界面从官方资产 API 获取摘要并关联资产身份。

特殊地址默认拒绝。在系统 DNS 返回 fake-IP、或现有映射对当前网络不可用时，可显式配置经过验证的公网候选：

```powershell
build/github-downloader-cli.exe candidate github.com <公网IP>
build/github-downloader-cli.exe candidate release-assets.githubusercontent.com <公网IP1> <公网IP2>
```

本地候选与 HelloGitHub 快照分开保存，一小时过期，仍使用原始域名和正常 TLS 验证。程序不修改系统 DNS、Hosts、代理或证书。候选地址应按当前网络验证，不把文档中的实验 IP 作为永久配置。

## 验证与范围

普通测试不依赖互联网。手动开启真实公开资源验收：

```powershell
$env:GHD_LIVE_TEST = '1'
go test ./tests -run TestOfficialDownloadResume -v -count=1
```

需要本地候选时，可通过 `GHD_LIVE_CANDIDATES` 提供测试专用的主机到 IP 数组 JSON；不会修改用户配置或系统网络。验收只读取官方公开元数据和附件，不执行下载文件。

本轮进度、实际网络限制及未验证部分见 [首轮实施记录](docs/implementation-status.md)，完整设计见 [技术文档](docs/README.md)。M2 能力及边界见 [核验记录](docs/m2-verification.md)。完整管理页面、M3 完善和多运营商对照仍按后续阶段推进。

## 附件回退

默认关闭。在代理通道页或 CLI 显式启用已核验的 GH-Proxy 主站/CDN/EdgeOne 和 GHProxy.net，支持有序回退、同运营方共享限流、实际来源显示及逐项分段检测。清单和实测见 [DevSidecar 通道融合](docs/devsidecar-proxies.md)：

```powershell
build/github-downloader-cli.exe fallback
build/github-downloader-cli.exe fallback on
build/github-downloader-cli.exe relay-test ghproxy-net
build/github-downloader-cli.exe fallback off
```

只在官方连接/传输故障或允许的服务错误后回退，官方 401/403/404/429 不触发回退。首批仅支持已有可信 SHA-256 的附件，最终匹配才保存。CLI 下载使用独立可信来源提供摘要；桌面查询可从官方 API 或官方网页取得摘要。`--system-dns` 对照模式当次不使用回退，不更改已保存开关。

若当前网络为服务域名返回 fake-IP，可用现有 `candidate <服务主机> <公网IP>` 命令显式配置一小时候选，仍核验服务域名 TLS。不要使用未经当前网络核验的长期固定 IP，也不要关闭证书或特殊地址校验。GUI 和 CLI 共用状态目录时互斥打开，配置时先退出 GUI，或通过 `--data-dir` 使用独立目录。
