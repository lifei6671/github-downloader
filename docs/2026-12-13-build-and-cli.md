# 构建与命令行指南

想直接使用桌面应用？请前往 [GitHub Releases](https://github.com/lifei6671/github-downloader/releases/latest) 下载安装包。首次在 Mac 上打开时，见 [安装说明](../README.md#安装与首次打开)。

从源码开发时，请先阅读[设计基准](../DESIGN.md)、[界面规范](2026-12-13-ui-design.md)和[技术文档索引](README.md)。界面参考 [Stitch 视觉稿](design/README.md)，各阶段的实测范围见[实施记录](2026-12-13-implementation-status.md)。

## 软件源维护工具

`cmd/registry` 与下载命令行分开交付。维护者从[软件源正式发行页](https://github.com/lifei6671/github-downloader-registry/releases)下载版本锁指定的 `github-downloader-registry-<版本>-<平台>`。平台为 linux-amd64、darwin-universal 或 windows-amd64，Windows 文件加 .exe。核对 SHA256SUMS、[版本锁](https://github.com/lifei6671/github-downloader-registry/blob/master/automation/tool-version.json)和 version 输出后再运行。客户端无需安装此工具。Linux 附件仅用于目录维护。

在主仓库根目录可以用已验工具离线重放内置样本。下面以 Linux 为例，将附件放在当前目录，确认摘要后授予执行权限。

```sh
tool=./github-downloader-registry-0.4.11-linux-amd64
data=internal/catalog/testdata
out=$(mktemp -d)
"$tool" version
"$tool" validate "$data/source"
"$tool" resolve "$data/source" --init "$data/facts.json" "$out/rows.json"
"$tool" build "$data/source" --init "$out/rows.json" 2026-12-15T12:00:00Z "$out/catalog.json"
"$tool" validate "$out/catalog.json"
"$tool" diff "$data/catalog.json" "$out/catalog.json"
```

当前源码的 `cmd/registry` 支持在单包定义里选填 `icon_url`。只接受 GitHub 仓库文件的 HTTPS 地址，例如 `https://github.com/owner/repo/blob/main/assets/icon.png`。发布器把地址转换为 GitHub Raw 路径，不携带凭据或跟随重定向。外站图片须经维护者核对后收录到源仓库的 `icons/<仓库数字 ID>.png` 或同名静态 SVG，再引用 GitHub 地址。

本地验证使用从当前源码构建的工具，先执行 `validate <源目录>`，再设置 `REGISTRY_ICON_SOURCE` 为同一源目录，执行 `icons <catalog.json> <上次完整图标包或 --init> <输出路径>`。指定图标优先，远程获取失败时保留已有图标，缺图时继续自动查找。输出为未裁剪的完整包。超过 1 MiB 时由商城源在写入阶段生成索引、分片和旧版兼容文件。下一轮必须按索引还原完整包，不能用裁剪过的兼容文件代替。客户端只使用发布提交内的图像数据。`icon_url` 不进入 v1 发布清单，也不触发版本重查。

### 生成单包投稿

使用当前源码构建的 Registry CLI，或已发布且经源仓库工具锁核验的支持版本。工具必须同时支持 `add` 与 `icon_url`。在软件源工作副本根目录执行下列命令，或以 `--tree` 指定源目录。

```sh
registry add --help
registry validate .
registry add https://github.com/OWNER/REPO
registry add owner/repo --category development --tags editor,cli --yes
```

默认跟踪最新稳定版，预览最新一版和三版历史附件。选择分类时优先匹配分类 ID，输入 `#1` 可直接选择列表第一项。输入 `e` 编辑，再输入 `y` 保存。编辑时回车保留原值，简介、标签或图标输入 `-` 可清空该字段。清空图标后恢复自动采集。等待输入时可按 Ctrl+C 取消。

仅保存核验过的模板，可用 `--profiles` 提供逗号分隔的模板 ID。可用 `--name`、`--description`、`--icon-url` 覆盖对应字段。历史不足或无可靠命中时停止，明确加 `--browse` 才生成仅浏览定义。使用 `--yes` 跳过确认时，有分类的源须指定 `--category`。

标准输出返回投稿相对路径、包 ID 和模板数，诊断和交互预览写入标准错误。`--pr` 额外返回 `issue_url`，只预填公开仓库身份。由用户在 GitHub 确认提交后，官方源工作流独立核验并生成草稿 PR。要保留本地自定义内容，请直接通过 Git 提交生成的单包文件。两条路径无需重复操作。

正式采集、权限分离与故障恢复见[源仓库维护手册](https://github.com/lifei6671/github-downloader-registry/tree/master/automation)。

## 开发与构建

依赖锁定为 Go 1.27.5、MyGo v1.0.0-beta.19、modernc.org/sqlite v1.64.0。Windows 构建面向 x64。macOS 使用 Universal 包，包含 Apple Silicon 和 Intel 两种架构，本机运行验证见[验收记录](2026-12-13-implementation-status.md)。

### 桌面发布版商城快照

`go run ./scripts/release` 默认匿名读取[官方商城发布分支](https://github.com/lifei6671/github-downloader-registry/tree/catalog)，按同一提交获取目录、图标和发行资料。存在分片索引时逐片校验并还原完整包，仅在没有索引时读取旧版 `icons.json`。身份、摘要、目录或附件信息校验失败会中止打包。发布快照中的图标和发行资料均不得整组为空，允许个别应用缺少图标或资料。

发布工作流先执行 `go run ./scripts/release -prepare-market build/registry-snapshot.zip`，用新数据库验证断网启动，再由 Windows 和 macOS 使用同一份 `-market build/registry-snapshot.zip` 构建。两条命令均通过 Git 读取 Registry 受保护分支 `catalog-signatures` 的 `record.json`，要求签名原文匹配最新已确认记录。签名过期、存在待确认记录、没有累计撤销版本或通道正文与描述符不符时停止。首次 P1 正式构建前须先完成 Registry 的签名历史初始化和首份含撤销记录的发布。签名续期后重新准备快照。

手动复用时仅使用可信构建生成的快照，输出文件须尚不存在。构建脚本临时将快照放入 `cmd/desktop`，编译结束后移除，并核对桌面可执行文件包含相同字节。CLI 单独嵌入签名入口、根和适用的通道正文。随包材料不提交到版本库。

直接使用 Go 或 MyGo 进行开发构建时无需访问商城源，未嵌入快照的开发版沿用首次在线同步。

### Android

配置好 [Android 工具链](2026-12-26-android-m01.md)、`jq` 和 `patch` 后，从仓库根目录执行 [Android 构建脚本](../scripts/build-android.sh)。默认输出在 `build/android/`，可传入其他输出根目录。

```sh
./scripts/build-android.sh
```

MyGo beta.19 直接用顶层 `name` 生成 Android 应用名称。脚本只在临时副本中改用桌面显示名 GitTrove，保留桌面更新依赖的文件名。包名、版本和图标仍取自根目录的 `mygo.json`。需要内置商城时，按 [M1 构建步骤](2026-12-26-android-m1.md#构建与证据) 指定快照目录。

Android x86_64 必须通过上述脚本打包。SQLite 依赖的 `modernc.org/libc` 在该架构上复用 Linux 实现，清理数据库日志时直接调用 `unlink` 会触发 Android 的 `SIGSYS`。脚本在临时副本中应用 [x86_64 文件操作补丁](../scripts/libc-android-amd64.patch)，使用 `*at` 接口。直接运行 `mygo build` 会跳过补丁。更新 SQLite 或 libc 后，在装有 `strace` 的 Linux amd64 环境执行 `CHECK_ANDROID_SQLITE=1 ./scripts/build-android.sh`，检查[数据库迁移、写入与重开](../tests/android_sqlite.sh)时的实际系统调用，再用 x86_64 Android 冷启动、保存设置并重启核对。

MyGo beta.19 的 Android 下拉刷新默认使用悬浮圆盘。构建脚本在临时目录中复制锁定版本的 MyGo，应用[下拉刷新补丁](../scripts/mygo-android-refresh.patch)，并为 Android 注册[列表指示器](../cmd/desktop/refresh_android.go)。列表顶部随下拉距离展开，松手后回弹。桌面构建和全局模块缓存不受影响。直接运行 `mygo build` 会沿用框架默认的下拉样式。升级 MyGo 时需检查补丁和历史版本弹窗内的慢速下拉手势。

Android 导航宿主的 Kotlin 源码内嵌在 MyGo 命令中。脚本在同一临时副本中应用[导航转场补丁](../scripts/mygo-android-navigation.patch)，重新编译构建命令，不替换全局安装。直接用原版 `mygo build` 会跳过此补丁。

MyGo beta.19 已在导航栈弹出页面时取消未结束的动画，也会在再次点击已聚焦的输入框时请求显示软键盘。项目直接使用这两项上游实现，保留[触摸和键盘补丁](../scripts/mygo-android-press.patch)中的回归测试。弹层内慢速下拉的手势处理放在 `dragsPress`，只在已按下的弹层与内部列表争用手势时让列表优先处理刷新。

升级 MyGo 时，在 Linux 构建环境执行 `CHECK_MYGO_PATCHES=1 ./scripts/build-android.sh`。Android CI 同样在打过补丁的 MyGo 副本中验证弹层内下拉刷新、短按反馈、再次唤起软键盘和密码框避让。应用仓库的 `go test ./...` 使用原版依赖，无法覆盖这些补丁。

2026-12-31 升级到 [MyGo beta.19](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.19) 时，在隔离源码副本中通过全量 Go 测试和静态检查。Windows x64 构建已核对依赖版本与更新文件清单。Android 通过 6 项补丁测试和 SQLite 检查，生成 ARM64、x86_64 双架构 APK 与 AAB，APK 通过调试签名和 16 KB 对齐检查。本次未验证 macOS、Android 真机或正式签名发布。

页面栈使用 [Material 3 主题的缓动和时长](https://github.com/material-components/material-components-android/blob/master/docs/theming/Motion.md)。[系统关闭动画](https://developer.android.com/reference/android/animation/ValueAnimator#areAnimatorsEnabled())时跳过位移。升级 MyGo 时，在浅色和深色下录屏核对以下路径。

- 冷启动后依次切换三个底部标签，并在关闭系统动画时进入设置。检查新页面首帧就绪前仍显示上一页，避免只剩导航栏或标题栏。
- 从商城、搜索结果、我的应用和下载列表进入详情再返回。按压反馈仅出现在点击处，筛选项不变灰，底部导航随列表滑出，返回后保留原有搜索词、选项和列表位置。
- 从设置进入二级页面再返回。检查标题栏在转场结束时不变色，快速连点只进入一层，转场中按系统返回可以恢复上一页。

### macOS

在安装了 Xcode Command Line Tools 的 Mac 上，从仓库根目录执行以下命令。

```sh
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.19 build -platform darwin/universal -skip-dmg
open "build/darwin-universal/GitHub Downloader.app"
```

用 `⌘,` 打开设置。启用「关闭窗口后在菜单栏保持运行」后，关窗不会中断下载，单击菜单栏图标可恢复窗口，`⌘Q` 退出应用。默认下载目录为 `~/Downloads/GitTrove`，状态保存在 `~/Library/Application Support/GitHubDownloader/state.db`。

运行 `go run ./scripts/release -out build/preview` 可在新目录中生成 DMG、独立的 Universal CLI ZIP 和 `SHA256SUMS`。打开 DMG 后将应用拖到「应用程序」，从可写位置启动。当前使用临时签名，未做 Developer ID 签名或公证。构建目标为 macOS 13.0 起，旧系统和 Intel 实机兼容性待验证。

### Windows x64

```powershell
go test ./...
go vet ./...
go test -race ./internal/...
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.19 build -skip-installer
go build -o build/github-downloader-cli.exe ./cmd/cli
```

原生程序输出为 `build/windows-amd64/GitHub Downloader.exe`。MyGo 使用 `mygo.json` 的 `name` 生成可执行文件和 macOS 应用包的文件名。Windows 更新器按原路径重启，因此固定保留旧文件名，平台显示名单独配置为 GitTrove。状态默认保存在系统用户配置目录下的 `GitHubDownloader/state.db`；Windows 对应 `%APPDATA%/GitHubDownloader/state.db`。CLI 可通过 `--data-dir` 使用独立状态目录。

### Windows x64 打包

在仓库根目录执行 `go run ./scripts/release -out build/preview`，使用 [MyGo 官方工具](https://github.com/egoist/mygo/tree/v1.0.0-beta.19/cmd/mygo) 生成 NSIS 安装器、桌面免安装 ZIP、独立 CLI ZIP 和 `SHA256SUMS`。请选择尚不存在的输出目录。该命令仅在本地打包，不上传文件。

推荐使用安装器按当前用户安装。免安装版需将整个目录解压到可写位置，保留 `.mygo-files` 及资源文件。默认两个版本共用用户配置和下载记录。

### Windows 便携模式

完全退出应用后，在 EXE 同级新建 `data` 文件夹。下次启动时，桌面端和 CLI 分别检查各自的可执行文件目录，忽略快捷方式的起始位置和终端工作目录。CLI 显式指定的 `--data-dir` 优先。同一数据目录仍由一个进程独占。

- 有 `data` 文件夹时使用 `data\state.db`。程序不会自动迁移普通配置。切换目录前先退出程序，迁移时复制整个目录，保留数据库及配套文件。
- 没有该文件夹或只有同名普通文件时，继续使用 `%APPDATA%\GitHubDownloader`。已选择的便携目录无法打开时，启动报错，原用户配置保持不变。
- 下载目录和已有任务的文件路径保持原值。系统保存的 GitHub 和代理凭据不随目录迁移。

## 软件更新

桌面程序每 24 小时检查一次自身更新，也可以在「应用设置 → 关于软件」手动检查。检查和下载直接使用 GitHub Releases 发行附件，不消耗 GitHub REST API 配额。看到「新」徽章时，在关于页选择「查看更新内容」阅读更新日志，或直接选择「下载更新」原地更新程序。下载任务完成或暂停后再重启。应用库与仓库查询仍采用各自的版本检查策略。

更新优先下载与当前版本匹配的签名补丁，无法应用时自动改用完整更新包。下次启动使用新版，无需重新运行安装器。签名构建、GitHub Actions 草稿流程与验收见[桌面更新说明](2026-12-13-software-updates.md)。

## CLI

在 [Releases](https://github.com/lifei6671/github-downloader/releases/latest) 下载文件名含 `-cli-` 的对应平台 ZIP，解压即可使用。也可以从源码构建。桌面程序和 CLI 不能同时打开同一状态目录，请先退出桌面程序，或通过 `--data-dir` 指定独立目录。

CLI 读取同一数据目录中由桌面「网络优化 → 自定义代理」保存的出口。启用代理时，联网命令不能与 `--system-dns` 同用，`hosts` 映射刷新也会暂停。代理不可用时不会自动直连，仍可用 `tasks` 查看本地任务。独立的 `cmd/registry` 不读取桌面代理凭据。

下例使用 Windows 可执行文件路径。macOS 可执行 `go build -o build/github-downloader-cli ./cmd/cli`，将示例中的程序路径换成 `./build/github-downloader-cli`。全局参数放在子命令之前。

```powershell
build/github-downloader-cli.exe hosts
build/github-downloader-cli.exe release jqlang/jq
build/github-downloader-cli.exe release https://github.com/jqlang/jq/releases/tag/jq-1.8.2
build/github-downloader-cli.exe download <原始附件URL> <新文件路径> [官方SHA256]
build/github-downloader-cli.exe tasks
build/github-downloader-cli.exe resume <任务ID>
build/github-downloader-cli.exe --system-dns release jqlang/jq
```

`download` 可用 Ctrl+C 暂停，之后用同一状态目录中的任务 ID 恢复。只接受原始公开 GitHub Release 附件入口；临时签名地址不持久化。手动传入的摘要应来自独立可信来源。CLI 会用它校验文件，并区分用户提供的摘要和官方摘要。

已准入的官方域名及已启用的备用服务可经系统 DNS 返回的 `198.18.0.0/15` 尝试 TUN 连接，仅限原域名 HTTPS 443，保留证书校验。其他特殊地址仍拒绝。若当前映射或 TUN 不可用，可显式配置已验证的公网候选。

```powershell
build/github-downloader-cli.exe candidate github.com <公网IP>
build/github-downloader-cli.exe candidate release-assets.githubusercontent.com <公网IP1> <公网IP2>
```

本地候选与 HelloGitHub 快照分开保存，一小时过期，仍使用原始域名和正常 TLS 验证。程序不修改系统 DNS、Hosts、代理或证书。候选地址应按当前网络验证。文档中的实验 IP 仅适用于当时的网络环境。

## 验证与范围

普通测试不依赖互联网。以下命令会访问公开 GitHub 资源，验证实际下载和续传。

```powershell
$env:GHD_LIVE_TEST = '1'
go test ./tests -run TestOfficialDownloadResume -v -count=1
```

需要本地候选时，可通过 `GHD_LIVE_CANDIDATES` 提供测试专用的主机到 IP 数组 JSON；不会修改用户配置或系统网络。验收只读取官方公开元数据和附件，不执行下载文件。

本轮进度、实际网络限制及未验证部分见 [实施与验收记录](2026-12-13-implementation-status.md)，完整设计见 [技术文档](README.md)。M2 能力及边界见 [核验记录](2026-12-11-m2-verification.md)。不同运营商和地区的表现可能不同。

## 附件回退

桌面端和 CLI 的新库默认开启第三方通道、预选内置组。总开关和内置组均开启时自动应用签名更新。升级保留总开关、原站禁用项和已有排序。自定义通道仍在「下载通道 → 添加自定义通道」配置，新增和更换地址后默认关闭。[更新规则](2026-12-30-relay-discovery-and-publication.md#51-p0-内置通道整体授权与旧设置迁移)也适用于同一数据目录中的 CLI。

| 命令 | 行为 |
| --- | --- |
| `fallback [on\|off]` | 查看或仅修改总开关。`sources` 按显示顺序列出一个内置组和各自定义项，`enabled` 表示单项预选，`updates` 表示总开关和内置组均已启用 |
| `relay-builtin [on\|off]` | 查看或修改内置组开关。更新跟随启用状态，无需另行确认 |
| `relay-refresh` | 单次刷新签名入口及撤销，仅在授权允许时补取通道文件。关闭软件推荐也可主动刷新，不下载商城主体。返回实际状态、已装清单版本和最新版本 |
| `relay-test builtin` | 总开关和组均开启后检测一个合格站点。无合格项或使用旧内置 ID 时不出站且非零退出 |
| `relay-test CUSTOM_ID` | 只检测指定的自定义通道，允许测试未开启的项，保持开关不变 |

旧脚本应改用 `builtin` 作为内置组 ID，移除逐站循环。任务和诊断只展示组级来源，内置组的主机、IP 和政策地址留空。内部恢复仍使用原始身份。

```powershell
build/github-downloader-cli.exe fallback
build/github-downloader-cli.exe fallback on
build/github-downloader-cli.exe relay-builtin on
build/github-downloader-cli.exe relay-refresh
build/github-downloader-cli.exe relay-test builtin
build/github-downloader-cli.exe fallback off
```

采用官方优先顺序时，仅在官方连接或传输故障、允许回退的服务错误后切换通道。官方 401/403/404/429 不触发回退。只有从官方 API 或官方网页取得可信 SHA-256 的附件才能使用第三方通道。CLI 手动提供的摘要用于最终文件校验，不单独授予第三方下载权限。恢复带有官方摘要的任务时沿用当前通道设置。`--system-dns` 对照模式当次不使用回退，不更改已保存开关。

若服务域名的系统路由连接失败，可用现有 `candidate <服务主机> <公网IP>` 命令显式配置一小时候选，仍核验服务域名 TLS。不要使用未经当前网络核验的长期固定 IP，也不要关闭证书或特殊地址校验。
