# GitHub 账号授权与收藏导入验收记录

2026-12-15，Windows amd64，基线 `1430a68`，Go 1.27.5，MyGo v1.0.0-beta.13。阶段划分见[专项方案](2026-12-14-github-account-auth.md#13-实施阶段与验收)。

**阶段 A、B、C 已通过。阶段 D 已完成 Windows 构建、原生离屏交互和独立窗口启动检查。** 真实 OAuth 在 A 使用专用工具验证，D 未再次申请用户授权。macOS 和 Linux 尚未实测。

## 实施前审查

| 位置 | 现状及需要处理的差异 |
| --- | --- |
| `internal/app/app.go:33,85` | 桌面和 CLI 共用组装入口。当前无账号服务。B 只在桌面启用账号生命周期，先取消账号任务再关闭共享服务。 |
| `internal/network/network.go:380,455`、`budget.go:62`、`asset_order.go:118` | 普通入口限制 GET/HEAD，克隆调用方请求头。Raw 重建头，附件回退另有限制。B 仍须在通用入口拒绝凭据并覆盖网页、下载、CDN 和第三方，不能直接把带 Bearer 的请求交给 Do。 |
| `internal/network/budget.go:141,194`、`budget_store.go:18` | 现有预留为单个时间戳，冷却按主机持久化。B 需要按匿名或账号数字 ID 和资源区分主额度，继续共享并发、次级限制及服务冷却，保留旧快照约束。 |
| `internal/github/library.go:81,262`、`github.go:265` | 在途请求键和缓存验证器没有账号代次。认证接入前须隔离主体并验证公开性。保留网页 HEAD 检查。 |
| `internal/library/library.go:407`、`internal/store/library.go:93,147` | Add 每次读应用库并查询仓库详情。C 应在事务内复用 ID 归并逻辑，重查分类、路径复用和已有记录，按批写入、合并通知和分散排程。 |
| `internal/ui/settings.go:120`、`shell.go:74`、`window.go:229` | login 是开机启动。D 需独立账号状态，保持六项导航、设置内分类和应用库添加入口。对照[设置 PNG](design/settings/general-light.png)、[HTML](design/settings/general-light.html)及[我的应用 PNG](design/my-apps/grid-light.png)、[HTML](design/my-apps/grid-light.html)。当前没有新增原生界面，未进行视觉验收。 |

## A 协议原型

- [回环服务](../internal/auth/github/callback.go)先绑定 IPv4 回环随机端口，再通过 MyGo 就绪后的系统浏览器发起授权。每次独立生成 state 和 S256 verifier。严格校验 Host、来源、路径、参数唯一性、state 和可选的 GitHub issuer。无效请求不消耗会话，有效回调只能消费一次。固定中英文页面不回显请求数据。
- [协议检查](../internal/auth/github/protocol.go)验证 Bearer、权限、有效期、完整令牌对及 /user 身份。刷新后要求主体一致且两个令牌都更换。此处仅验证协议，尚未实现 B 的并发刷新、断开竞态和持久恢复。
- [专用网络入口](../internal/network/account_transport.go)在原型阶段只支持固定令牌端点、本人身份和首屏收藏样本。复用共享网络服务的系统 DNS、地址检查、受限 TUN 及请求预算。独立 HTTP/1.1 连接保留原域名 TLS 验证，禁止跳转、第三方、自动重试、Cookie 和自定义请求头。原型在独立进程中串行使用内存预算，不接入业务缓存或 SQLite。
- [验收工具](../scripts/oauthprobe/main.go)仅在显式传入 `-live` 时读取根目录已忽略的 `.github-oauth.local.json`，字段为 `client_id` 和 `client_secret`。该文件只供维护者本机测试，不存账号令牌，不进入发布目录。使用独立随机凭据项，正常完成时删除并验证不存在。中途强制结束进程可能留下临时项，服务名为 `com.lifei6671.githubdownloader.oauth-probe`。
- 采用 [go-keyring v0.2.9](https://github.com/zalando/go-keyring/tree/v0.2.9) 复用系统凭据 API，无明文回退。Windows 使用 wincred，macOS 使用系统 security，Linux 使用 D-Bus Secret Service。调用同步且没有 context 参数，正式接入前须验证锁定、交互、取消和退出。许可证见[第三方声明](../THIRD_PARTY_NOTICES.md)。授权采用标准库，以固定传输目标、单次 POST 和脱敏错误为边界。

### 实测结果

| 项目 | 结果 |
| --- | --- |
| MyGo 浏览器及回环 | 已在 Windows 通过 App.WhenReady 唤起默认浏览器。测试应用最初回调不匹配，维护者按要求调整设置后，同一账号两次不同端口回调、PKCE 交换、身份核对均通过。设备流关闭，通配设置依据维护者确认。 |
| HTTPS | 初版克隆连接配置协商到 h2 而请求仅启用 HTTP/1.1，两个域名均复现 EOF。改由独立 Transport 负责 TLS 协商后恢复。匿名公开仓库请求 HTTP 200，响应确认 API 版本 2026-03-10。 |
| 令牌交换 | 首次 [incorrect_client_credentials](https://docs.github.com/en/apps/oauth-apps/maintaining-oauth-apps/troubleshooting-oauth-app-access-token-request-errors) 已通过维护者更新凭据解决。显式请求 offline_access，两次均未授予额外业务 scope。访问令牌约 8 小时，刷新令牌约 4368 小时。刷新后两个令牌均变化，用户数字 ID 一致，旧访问令牌返回 401。 |
| 本人收藏 | 认证 GET /user/starred 返回 API 版本 2026-03-10，解析到含 starred_at、数字 ID、private=false 和 visibility=public 的公开样本。未保存列表。 |
| 撤销 | 维护者在官方页面撤销测试账号授权后，GET /user 返回 401，刷新返回 bad_refresh_token。验收工具正常退出。 |
| Windows Credential Manager | `go run ./scripts/oauthprobe -storage` 通过。合成记录写入、覆盖至 2560 字节、读回、删除和删除后读取均符合预期。2561 字节在库层拒绝。两轮真实令牌对以及刷新后的令牌对均通过单记录写入、读回比较和删除检查。 |
| MyGo 构建注入 | 在独立源代码副本通过 MYGO_LDFLAGS 和两个占位值执行 MyGo build -skip-installer，Windows 程序启动自检确认两个变量均非空。未注入真实凭据，未签名，未生成安装器。 |
| 自动化验证 | gofmt、`go test ./...`、`go vet ./...`、`go build ./...` 通过。定向 `go test -race -count=1 ./internal/auth/github ./internal/network ./locales ./scripts/oauthprobe` 通过，验收脚本本身无测试文件。覆盖 RFC 7636 向量、动态回环、并发重复回调、拒绝、取消、超时、异常响应、权限扩大、模拟轮换、错误身份、测试 CA、错误证书、私网 DNS、重定向、正文上限及单次 POST。 |

### 复验步骤

1. 使用独立测试 OAuth App，确认保存的回调为 `http://127.0.0.1/oauth/callback`，关闭通配和设备流。核对同一应用的完整凭据。核对依据为 [GitHub OAuth 文档](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps)。offline_access 只影响生命周期，仍须检查实际业务权限。
2. 在根目录执行 `go run ./scripts/oauthprobe -live`。使用同一测试账号完成两次授权。工具检查真实有效期、实际权限、本人公开收藏样本、刷新轮换、旧访问令牌失效及系统凭据读回。只在 GitHub 授权管理页撤销该测试账号对该应用的授权，验证访问被拒绝、刷新失败。不要分享完整回调地址。
3. 只有所有真实检查通过后才进入 B。若严格回环或其他协议参数与官方文档不一致，停止并更新专项方案。macOS 和 Linux 未实测。

## B 账号服务及认证网络

2026-12-15，Windows amd64，通过。先执行认证和网络模拟契约测试，随后在桌面入口组装账号服务。CLI 不启用账号。默认未配置的开发构建保持匿名，显式 `-tags oauthdev` 的桌面构建才读取本机测试配置。发行构建预留 clientID、clientSecret 链接变量，不提供真实值。

- [账号服务](../internal/auth/github/service.go)管理单个授权会话、账号代次、待确认切换和断开。[凭据存储](../internal/auth/github/credentials.go)使用独立随机记录，SQLite 仅记录账号指针及清理状态。先保存新对再切换，删除失败不凭残留自动登录。
- [刷新](../internal/auth/github/refresh.go)按代次共享，等待者独立取消，轮换前将持久记录标记为不可恢复，结果未知要求重连。新对保存失败时保留在内存等待选择。401 最多重放一次，403/429 不刷新。
- [认证网络](../internal/network/account_transport.go)只开放固定 POST 和受限 REST GET。原型入口复用同一传输实现。匿名、网页、CDN、Raw、第三方均不携带账号凭据。主额度按账号数字 ID 分离，保留旧匿名预留，服务冷却和次级限流共享。认证查询发行信息会增加一次公开性核对，未启用认证变体验证器，网页 HEAD 仍匿名。
- 通过 gofmt、全量 go vet、go test、go build、go test -race。随后补充了账号代次、额度恢复及本地开发构建，复验全量测试、vet、`go build -tags oauthdev ./...` 和认证、网络、GitHub 包 race。覆盖 32 个等待者、取消和断开、重启、存储锁定和删除失败、轮换结果丢失、恶意目标、权限与限额。未实测其他平台的系统凭据交互、发行签名或安装包。

## C 收藏列表与批量导入

2026-12-15，Windows amd64，通过。先执行 GitHub、应用库、存储定向测试，再通过全量 go vet、go test、go build 和 go test -race。

- [列表](../internal/github/stars.go)分离本人和匿名用户名，仅投影公开仓库。真实匿名分页返回数字用户路径，按需额外核对一次用户名对应的数字 ID。后续请求只由本机重建，拒绝跳转、非预期路径和分页参数。预览随账号代次失效，取消或失败保留已加载部分，可从原页继续。
- [预览与提交](../internal/library/import_stars.go)按仓库 ID 去重，[事务](../internal/store/import_stars.go)分批复核已有身份、分类与路径冲突，保留原有记录，提交后合并通知，首次检查分散排程。模拟 0、1、100、101、1000 条分别请求列表 1、1、1、2、10 次。本机一次 1000 条写入耗时约 107 ms，10 批，无逐项详情或发行请求，首轮调度未追加请求。该时间只代表本地测试。
- 另覆盖重复、归档、私有、路径变更、并发添加、分类失效、回滚、取消恢复、账号失效与重启。未以真实账号做千条批量写入，匿名真实分页仅作协议抽查。此阶段尚未接入界面。

## D 桌面交互与平台验证

2026-12-15，Windows amd64。此次复验将协议工具、真实网络、MyGo 离屏渲染和系统窗口分开记录。

- [账号设置](../internal/ui/account.go)显示连接状态、首字母和实际额度。支持重开浏览器、取消、重新连接、切换确认、重试保存和显式选择仅本次运行。本机断开和管理远端授权分别操作。无配置时可匿名导入。切换待确认和存储待处理回调仅提示返回应用。
- [导入流程](../internal/ui/star_import.go)和[虚拟列表](../internal/ui/star_dialog.go)复用分类选择、创建、输入框与模态容器。支持搜索、过滤派生或归档项目、按范围选择、停止后继续、导入已选部分、核对结果和重试未提交部分。账号代次变化取消本人预览。仅用户点击查看分类时切换浏览上下文。
- 对照实施前审查列出的设置和应用库原稿，新增[原生视觉基准](design/README.md#github-账号与收藏)。英文小窗口搜索提示和滚动条边距经截图调整。原有 TestLibraryHeaderModes 发现添加与确认按钮错位 40 DIP，已将菜单移至添加按钮左侧，保留原断言并复验通过。
- [MyGo 离屏测试](../internal/ui/account_test.go)覆盖浅色中文、深色英文、组合输入时的原始 Enter、关闭恢复焦点、筛选和返回、多选、部分失败后继续、SQLite 选择性提交。六档窗口从 820×600 至 2560×1440，按 100%、125%、150%、200% 检查预览关键控件边界。预先构造 10000 条模拟行后，一次测量从默认勾选至两帧布局约 3.6 至 6.2 ms，进程累计分配增量约 2 至 3.6 MiB，不含网络和生成原始行的成本，不能推算整机峰值内存。
- [公开接口实测](../tests/metadata_live_test.go)在独立临时库查询 octocat，首屏 3 条，选 1 项写入，再次导入跳过该项，没有新增下载。设置环境变量 GHD_STARS_LIVE=1，执行 `go test -count=1 -v ./tests -run '^TestLivePublicStarImport$'` 可复验。日常 CI 默认跳过。
- gofmt、全量 `go vet ./...`、`go test ./...`、`go build ./...`、`go test -race ./...` 和 `go build -tags oauthdev ./...` 通过。MyGo beta.13 的 Windows amd64 构建使用 -skip-installer。隔离 APPDATA 与单实例目录，确认创建隐藏 MyGoWindow、未挂起、正常关闭并记录 shutdown。原有运行实例未关闭。普通构建未发现本地测试凭据或测试配置路径，变更文本未匹配本地应用凭据，Git 已忽略本机配置。

### 使用及待验证项

已配置测试应用的维护者可从仓库根目录运行 `go run -tags oauthdev ./cmd/desktop`。先正常退出旧实例，避免系统将第二次启动交给旧进程。普通构建不读取测试文件，未注入发行配置时禁用登录，仍可在我的应用中导入公开收藏。版本库和发行物不得包含本机测试文件。

本次未在最终桌面界面重复真人登录，未人工切换 Windows 系统 DPI、输入法或跟随系统主题，未实测 macOS Keychain、Linux Secret Service。正式 OAuth App、受保护发布配置、签名和安装器未验收。认证 REST 遇到重定向直接拒绝，仓库迁移需使用当前公开路径核对数字 ID。系统凭据库同步调用没有独立取消接口，其他平台的交互阻塞和退出行为仍须实测。

### 2026-12-15 导入反馈和登录后刷新

- 完成导入后关闭预览，底部 Toast 展示结果并可查看分类。写入失败或停止时保留预览，方便重试剩余项。已核对[浅色中文](design/github-account/result-light.png)与[深色英文](design/github-account/result-dark.png)原生渲染。
- 已连接时稳定版手动刷新和到期检查直接走账号 REST，保留公开性校验、预算和冷却。断开后恢复匿名轻量检查。用户名收藏、网页、下载和第三方通道继续不带凭据。
- 受影响包测试及 vet、定向竞态检测、Windows amd64 授权开发版构建和窗口启动检查通过。刷新路由以模拟账号验证，未对真实账号发起批量刷新。

### 2026-12-15 导入后的首次版本检查

- 更新阶段 C 的首次调度策略。有新增时唤醒桌面维护任务，登录成功后也唤醒。使用持久化的版本检查记录和已有错峰日期，按版本跟踪范围串行检查，每轮最多 20 个待确认的导入项。匿名首次普通失败后回到错峰策略，已登录时遵循常规退避。
- 模拟 1000 项导入仍只请求 10 页收藏，随后两轮分别检查 20 个不同仓库。覆盖重复导入、重启、匿名回退、账号切换后继续、前台额度预留、服务限流、预发布范围与暂停跟踪。通过受影响包测试、vet、定向竞态检测及 Windows amd64 授权开发版构建和启动检查。
- 实机匿名检查取得版本后触及前台预留。修正了本地预算拒绝被记为仓库失败的问题，复查未新增此类失败。未修改系统凭据或人工清除冷却。未实测登录状态下的大批量版本请求。

### 2026-12-15 账号头像与登录后的配额恢复

- 阶段 B、D 补充。已连接时按账号 ID 匿名加载头像，复用受限缩略图解码和 MyGo 圆形头像。Windows 实机取得并解码 96×96 图片，确认账号页由首字母切换成真实头像。浅色中文、深色英文离屏测试使用本地示例图，不保存用户照片。头像加载失败保留首字母。
- 阶段 C 补充。卡片和检查调度按当前身份重新判断 REST 配额。实机复核时匿名仍处于 15 次前台预留，登录账号有可用额度。新版在匿名重置前完成原先等待的 3 项检查，38 条应用记录保持不变。未手工修改数据库、凭据或配额。
- 网络、GitHub 客户端、认证、应用库、应用服务和 UI 包测试与 vet 通过。定向竞态检测覆盖请求隔离、账号配额、检查调度和界面。Windows amd64 授权开发版构建与启动通过。未在其他平台实测。

### 2026-12-15 v0.3.0 正式发布

- 原验收用 OAuth App 已转为正式应用。后续开发和撤销测试须使用独立测试应用。正式桌面版从 GitHub Actions 的 `release` 环境注入应用凭据，桌面二进制中的 Client Secret 可被提取。未打包本地配置文件，CLI 未注入正式应用凭据。
- [发布工作流](https://github.com/lifei6671/github-downloader/actions/runs/49495306519)通过 Windows 和 macOS 测试、竞态检测和打包验证。Windows 静默安装结果与 ZIP 的程序及关键资源一致，macOS 挂载 DMG 并验证临时签名及双架构。已下载并核对 [v0.3.0](https://github.com/lifei6671/github-downloader/releases/tag/v0.3.0) 的 16 个附件，包括校验清单、更新清单和差分包。
- 在 Windows 隔离目录用实际发行包验证从 v0.2.1 全量和差分升级、损坏补丁回退、损坏全量包拒绝。用独立测试进程模拟首次启动，未确认启动时可恢复原版程序。未启动正式版界面重新授权，未在 macOS 实测升级或 Keychain 交互。
