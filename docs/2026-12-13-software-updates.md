# 桌面软件更新

## 客户端行为

- 仅桌面程序检查自身更新。启动 8 秒后检查，SQLite 的 `desktop_update_feed` 保存上次检查时间和最近一次成功读取的平台清单。24 小时内再次启动时在本地重新比较版本。手动检查跳过缓存，仍遵守服务端冷却。检查失败保留上一次可用清单。
- 由 [go.mod](../go.mod) 锁定的 MyGo 根据构建目标选择清单。Windows x64 读取 `https://github.com/lifei6671/github-downloader/releases/latest/download/update-windows-amd64.json`。macOS Universal 构建读取同一路径下的 `update-darwin-universal.json`，两种处理器共用清单和更新包。归档与补丁使用同一仓库下 `releases/download/vX.Y.Z/` 的版本固定地址。客户端不调用仓库元数据查询，不启用预发布或标签前缀筛选。
- v0.7.1 仍从 `lifei6671/github-downloader` 检查更新。[更新客户端](../internal/app/software_update.go)经共享 NetworkService 逐跳校验，只接受 GitHub 上 `lifei6671/github-downloader` 和 `lifei6671/gittrove` 的 `releases/latest/download/`、`releases/download/` 路径，以及重定向后的官方附件域名。更新清单可跳转至新路径，清单中的全量包和差分补丁也可直接使用新路径。缓存按初始清单路径保存，不持久化短期重定向地址。拒绝 API、第三方地址及其他仓库，失败不会切换到 API。
- [关于软件](../internal/ui/software_update.go)在当前版本下方显示新版本。「查看更新内容」仅打开更新日志，用户可以在关于页或日志弹窗中点击「下载更新」开始后台安装。MyGo 优先下载从当前版本直接升级到目标版本的 `.delta`，用内置的 Ed25519 公钥验证文件摘要、应用标识、平台、文件类型、目标和起始版本。在旁边的临时目录还原新版本并校验文件。缺少补丁、补丁损坏或本地基线不符时，改用同样需要验签的全量包，进度随之重置。取消操作不会触发全量回退。
- Windows 在程序运行时将旧文件改名并放入新版文件，保留回滚副本。关闭更新弹窗不取消下载，安装后当前进程继续运行，下次启动生效，无需弹出安装向导。有运行或排队任务时「重启使用新版」会提示先完成或暂停任务。应用目录及其父目录须可写。
- 更新后的程序首次成功显示窗口或正常退出时，MyGo 确认新版本。若首次启动在确认前异常结束，下一次启动时尝试恢复旧版并跳过失败版本。该机制只覆盖程序文件，不撤销数据库迁移，也无法处理操作系统在进程启动前就阻止执行的情况。

## Windows x64 与 macOS 本地打包

[打包命令](../scripts/release/main.go) 从 `go.mod` 读取 MyGo 版本，从 [mygo.json](../mygo.json) 读取应用版本。请在仓库根目录运行，选择一个新输出目录。由主机选择平台，两种构建均不上传文件。

| 命令 | 产物 |
| --- | --- |
| `go run ./scripts/release -out build/preview` | Windows 生成当前用户 NSIS 安装器和桌面 ZIP，macOS 生成 Universal DMG。两者各带独立 CLI ZIP 和 SHA256SUMS |
| `go run ./scripts/release -signed` | 输出到 `build/release`，另含签名更新归档、平台清单及可用的差分补丁 |

在 Mac 上构建时，MyGo 负责生成和签署 Universal 应用并制作 DMG。脚本用 `lipo` 合并两种架构的 CLI 并临时签名。请将应用复制到可写位置再启动，避免从只读磁盘映像执行更新。

签名构建需要在进程环境中提供与现有公钥匹配的 `MYGO_UPDATER_PRIVATE_KEY`。私钥保存在仓库外并安全备份，不写入命令参数、配置、制品或日志。保留现有密钥，避免已安装客户端失去信任。

## 准备版本说明

每次升级 [mygo.json](../mygo.json) 的版本号时，在下面两个文件的顶部各增加一个 `## X.Y.Z` 章节。版本号不带 `v` 或日期，二级标题只用于分隔版本。

- [UPDATE_NOTES.md](../UPDATE_NOTES.md) 供应用内「查看更新内容」使用。建议用 5 到 8 条短句说明主要变化和升级注意事项。MyGo 按 `updates.changelog` 读取此文件，在两个平台的更新清单中写入摘要和历史版本摘要。
- [CHANGELOG.md](../CHANGELOG.md) 保存 GitHub Release 完整说明。先概述亮点，再用三级标题按功能分组，写清操作入口、适用条件、修复和升级影响。使用指向当前版本的下载链接。macOS 首次安装说明由工作流追加。

在仓库根目录运行 `go run ./scripts/release -notes` 可预览当前版本的完整正文，无需签名或打包。运行 `go test ./scripts/release` 检查两份说明是否齐全。当前版本的章节缺失、重复或为空时会报错。签名打包还会逐平台核对清单中的 `notes` 与摘要是否一致。

MyGo 构建时读取已发布的清单与历史归档，为最近三个可用正式版本分别生成直达新版本的补丁。首次发行、没有可用基线、历史包下载或校验失败、补丁不小于全量包时可能只有全量更新。检查构建日志和清单中的 `deltas`。保留旧 Release 及原始文件名，以便后续生成补丁。[签名校验](../scripts/release/updates.go)检查清单版本、地址、大小、两种 Ed25519 签名和对应文件，只收集清单引用的更新文件。

## GitHub Actions

- [发布工作流](../.github/workflows/release.yml)复用 [CI](../.github/workflows/ci.yml)。手动运行只生成预览制品，不读取签名私钥，也不创建 Release。Windows 运行器静默安装后核对安装目录与 ZIP 中的程序及资源。macOS 运行器只读挂载 DMG，检查应用资源、应用和 CLI 的签名及双架构，再以隔离数据目录执行 CLI。
- 准备正式版时，将已有更新私钥配置为仓库 Actions Secret `MYGO_UPDATER_PRIVATE_KEY`。限制版本标签的创建权限。仅推送与配置匹配的 `vX.Y.Z` 标签才会进入签名打包并创建草稿。缺少密钥、版本不一致、验签失败或构建失败均不创建草稿。
- 标签打包使用 `release` 环境中的变量 `OAUTH_CLIENT_ID` 和密钥 `OAUTH_CLIENT_SECRET`，通过 `MYGO_LDFLAGS` 仅注入桌面版。构建后检查两项是否已写入、是否误用开发配置读取器。配置缺失或校验失败会停止发布。桌面客户端中的 OAuth 应用凭据可被提取，开发测试应使用独立 OAuth App。手动预览使用 `preview` 环境，不注入正式凭据。
- 仅草稿任务有仓库写权限。它分别复验两个平台的 `SHA256SUMS`，合并制品和校验清单并再次校验。草稿正文使用只读准备任务从该标签的 `CHANGELOG.md` 提取的完整说明，末尾追加 macOS 首次安装和「仍要打开」操作说明。正文文件不加入公开下载附件。草稿不会触发已安装客户端的更新。
- 发布前在隔离目录验证升级、损坏补丁回退、损坏全量包拒绝、重启和回滚。检查同一草稿内的安装器、DMG、ZIP、`update-windows-amd64.json`、`update-darwin-universal.json`、对应的 `.tar.gz`、全部清单引用的 `.delta` 与 `SHA256SUMS`。经确认后再手动公开为 Latest。

## 系统签名

项目更新密钥可自行生成，与平台代码签名独立。当前未配置 Windows Authenticode 证书、Apple Developer ID 或公证。Windows 下载的程序可能触发 [SmartScreen](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation)。macOS 在 Mac 上使用 MyGo 默认的临时签名，跨机器分发仍受 [Apple 的安全检查](https://support.apple.com/zh-cn/102445) 限制。不要将未在 Mac 上签名和验证的跨平台构建作为 macOS 自动更新包发布。
