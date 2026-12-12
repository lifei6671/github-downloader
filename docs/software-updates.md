# 桌面软件更新

## 客户端行为

- 仅桌面程序检查自身更新。启动 8 秒后检查，SQLite 的 `desktop_update_feed` 保存上次检查时间和最近一次成功读取的平台清单。24 小时内再次启动时在本地重新比较版本。手动检查跳过缓存，仍遵守服务端冷却。检查失败保留上一次可用清单。
- 由 [MyGo v1.0.0-beta.12](https://github.com/egoist/mygo/tree/v1.0.0-beta.12) 根据构建目标选择清单。例如 Windows x64 读取 `https://github.com/lifei6671/github-downloader/releases/latest/download/update-windows-amd64.json`。归档使用同一仓库下 `releases/download/vX.Y.Z/` 的版本固定地址。此流程不调用仓库元数据查询，不启用预发布、标签前缀筛选和增量包。
- [更新客户端](../internal/app/software_update.go)经共享 NetworkService 发送每一跳，只允许本项目发行附件和重定向后的官方附件域名。拒绝 API、第三方地址及其他仓库，失败不会切换到 API。短期重定向地址不持久化。
- [关于软件](../internal/ui/software_update.go)的「有新版本」按钮打开弹窗，用户可查看目标版本及更新日志。点击「下载更新」后，MyGo 用内置的 Ed25519 公钥验签，签名覆盖归档 SHA-256、应用标识、平台、版本与文件类型。验证通过后原地替换应用文件，无需运行安装器。关闭弹窗不取消下载，用户可稍后重启，正在进行的任务不会被自动中断。
- 更新后的程序首次成功显示窗口或正常退出时，MyGo 确认新版本。若首次启动在确认前异常结束，下一次启动时尝试恢复旧版并跳过失败版本。该机制只覆盖程序文件，不撤销数据库迁移，也无法处理操作系统在进程启动前就阻止执行的情况。

## 生成发行附件

1. 以 [mygo.json](../mygo.json) 为版本来源。发布正式版使用 `vX.Y.Z` 标签，在根目录 `CHANGELOG.md` 中用 `## X.Y.Z` 编写对应更新日志，MyGo 会写入平台清单。没有该文件时不生成日志正文。
2. 私钥只保存在仓库外，管理员需安全备份。发布构建时，给构建进程设置 `MYGO_UPDATER_PRIVATE_KEY`，内容为与配置中公钥配对的 MyGo 私钥。普通开发构建和 PR 测试无需私钥。不要重新生成密钥覆盖已有密钥，旧客户端不会信任替换后的密钥。
3. 在目标系统运行 `go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.12 build`。先核对各平台的版本与签名清单，再将 `update-<平台>-<架构>.json`、对应的 `.tar.gz`、安装程序与汇总后的 `SHA256SUMS` 一并附到同一正式 Release，保留原文件名并标为 Latest。缺少清单时客户端会提示无法找到更新，不会误报已是最新版。
4. 在隔离安装目录验证旧版升级、损坏包拒绝、启动与回滚。首次引入新更新机制需要手动安装带公钥的客户端。应用安装位置须可写。

## 系统签名

项目更新密钥可自行生成，与平台代码签名独立。当前未配置 Windows Authenticode 证书、Apple Developer ID 或公证。Windows 下载的程序可能触发 [SmartScreen](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation)。macOS 在 Mac 上使用 MyGo 默认的临时签名，跨机器分发仍受 [Apple 的安全检查](https://support.apple.com/zh-cn/102445) 限制。不要将未在 Mac 上签名和验证的跨平台构建作为 macOS 自动更新包发布。
