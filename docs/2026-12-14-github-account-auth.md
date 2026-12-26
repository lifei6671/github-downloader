# GitHub 账号授权与 Star 收藏导入技术方案

- 日期：2026-12-14
- 实施状态见[分阶段验收记录](2026-12-15-github-account-auth-verification.md)。第 3 节描述实施前基线，实际实现及平台验证范围以验收记录为准。
- 适用：GitTrove（Go 1.27.5、MyGo v1.0.0-beta.13、SQLite；以当前工作区 go.mod 为准）。
- OAuth 应用显示名称：Downloader for GitHub。

## 1. 目标与范围

用户可继续匿名查询、下载和管理公开仓库；账号连接为可选增强能力。通过系统浏览器完成 OAuth 授权，提高官方 REST API 额度，并选择性导入本人可见的公开 Star 仓库。也支持输入用户名导入其他用户公开收藏，无需授权。

本期采用单个活动账号、一次性导入及手动再次导入；本地应用库独立于远端 Star 列表。退出、远端 Unstar 或账号变化均不删除本地应用、分类、下载记录或文件。只支持 GitHub.com 公开资源；不请求私有仓库访问、Star/Unstar 写权限、邮箱或组织管理权限。不引入自建服务、遥测、PAT 配置或双向同步。GraphQL 仅用于[应用查询的发行筛选](2026-12-22-project-search.md)。命令行保持现有匿名基线。账号功能未配置时软件仍可正常构建和使用。

## 2. 选型与协议事实

主方案：OAuth App 授权码模式 + PKCE S256 + 动态 IPv4 回环回调。使用外部系统浏览器，纯客户端运行。GitHub 当前 OAuth App 授权码及该流程签发令牌的刷新要求 client_secret；PKCE 不能替代这一参数。桌面发行物中的该值可被提取，应按公共客户端标识材料对待，不能用于证明应用可信或保护自有服务。GitHub 官方允许原生公共客户端随应用分发该值，并建议用 PKCE 加固。设备流无需此值但增加人工输入及远程冒用风险；本期不启用。若未来要求客户端完全不含 client_secret，应另行选择设备流或服务端交换，不通过混淆伪造保密能力。

权限仅显式请求 offline_access（令牌生命周期能力），不请求 repo、public_repo、read:user 或 user:email。公开资料和公开收藏不需要额外业务 scope。避免省略 scope 造成复用历史授权权限；解析实际返回 scope，若包含超出本期白名单的业务权限，拒绝启用账号，提示用户在 GitHub 撤销旧授权再连接。只处理 public 仓库字段，不依赖 scope 作为唯一隐私边界。

官方文档说明自 2027-01-05 起新注册应用仅支持过期令牌；目前可通过 offline_access 主动启用。正常访问令牌约 8 小时、刷新令牌连续未用约 6 个月；实际截止时间以响应为准。刷新会轮换令牌对，旧对失效。本期要求 expiring token，缺失刷新令牌或有效期作为不兼容响应，提示重新授权或核查应用设置，不静默使用长期令牌。

## 3. 现有代码基线与接入点

以下为实施前工作区的审查结果，接口名称为当时的设计建议。

| 现有文件/符号 | 现状 | 接入决策 |
| --- | --- | --- |
| internal/app/app.go: Open、Close、App | 组装 Store、Network、GitHub、Library、Downloads；退出关闭下载、网络和存储 | 增加账号服务生命周期，先停止认证及账号绑定的后台工作，再关闭网络与数据库 |
| internal/network/network.go: Service.Do、validateRequest、do | 仅 GET/HEAD，官方 URL 校验、IP 优选、重试、观测、连接池 | 增加受限的专用 OAuth POST 和认证 API 路径；不放宽通用方法限制 |
| internal/network/budget.go、budget_store.go | 全局 8、单主机 3 并发；按主机冷却，API 余额 ≤15 时保护前台；冷却持久化 | 保持全局并发及服务冷却，增加按请求主体区分的主额度和预留状态 |
| internal/github/github.go: Client、Fetch、apiRequest | 通过 HTTPDoer 访问网络；API/官方网页/缓存路径 | 仅明确准入的 REST 请求使用账号令牌；保留公开元数据降级边界 |
| internal/github/library.go: Repository、RepositoryIfChanged、ListReleases、requestRelease | 仓库元数据、条件请求、发行版列表及在途合并 | 增加 CurrentUser、ListStars，校验公开性；合并键按主体隔离 |
| internal/library/library.go: Library.Add | 手动添加先查询官方仓库再调用 Store.AddRepository，Notify | 增加从官方 Star 页验证后的批量入口，不逐仓库重复查询 |
| internal/store/library.go: AddRepository、downloadEntry、RepositoryMetadataKey | 已有仓库 ID、稳定本地 ID、分类及元数据事务 | 复用身份归并规则，增加批量事务及跳过已有语义；不伪造下载历史 |
| internal/store/schema.go | 顺序迁移、事务提交 | 优先复用设置存储非秘密账号信息；确需新增表时按现有迁移框架 |
| internal/ui/settings.go、library.go、categories.go | 设置二级导航、应用库分类 | 新增账号设置及导入入口，保留顶部六项全局导航 |
| internal/ui/shell.go、window.go、storage.go | login/loginBusy 是开机启动相关状态 | 账号使用 githubAccount 等独立命名，避免复用开机启动状态 |

遵守 [AGENTS.md](../AGENTS.md)、[系统架构](2026-12-11-architecture.md)、[网络优化](2026-12-11-network-optimization.md)、[通道与元数据](2026-12-11-source-manager.md)、[应用库](2026-12-12-application-library.md)、[UI 设计](2026-12-13-ui-design.md) 与 [编码规范](2026-12-11-coding-standards.md)。该文档描述经单独批准的可选认证扩展，不改变公开资源、纯客户端、不转发凭据的既有红线。

## 4. GitHub 应用注册与构建配置

注册入口：https://github.com/settings/applications/new

| 字段 | 值 |
| --- | --- |
| Application name | Downloader for GitHub |
| Homepage URL | https://github.com/lifei6671/github-downloader |
| Description | Open-source desktop app for downloading GitHub releases and managing starred repositories. |
| Authorization callback URL | http://127.0.0.1/oauth/callback |
| Wildcard matching | 关闭 |
| Enable Device Flow | 关闭 |
| Expire user access tokens | 若设置可用则开启；运行时仍显式请求 offline_access |

开发测试与正式发行使用独立 OAuth App，实际 Client ID/Secret 由维护者配置；不把真实值写入文档、源文件或测试夹具。CI 使用受保护的发布环境将其注入专用构建变量，示例为 go build -ldflags "-X '.../internal/auth/github.clientID=...' -X '.../internal/auth/github.clientSecret=...'"；按实际 MyGo 打包入口验证注入机制，避免命令回显及流水线日志泄露。外部贡献 PR 不提供发布凭据；普通开发构建允许未配置时关闭登录入口并提示配置原因，匿名导入仍可用。社区自构建可注册独立应用。Client ID 可公开；Client Secret 虽然随二进制可提取，仍不应无意传播或复用到其他服务。维护者应准备轮换、撤销、发布更新及旧版本失效提示。

## 5. 模块边界与职责

建议新增 internal/auth/github（仅授权协议、会话、凭据、刷新），保持其不依赖 MyGo、不依赖应用库。由 app 组装；网络层注入窄能力接口，避免 auth 与 network/github 相互依赖。

```mermaid
flowchart TD
    UI[MyGo 设置与导入] --> APP[应用服务]
    APP --> AUTH[账号服务]
    AUTH --> KEY[平台安全凭据]
    AUTH --> NET[共享 NetworkService]
    APP --> GH[GitHub REST 客户端]
    GH --> AUTH
    GH --> NET
    APP --> LIB[应用库服务]
    LIB --> DB[SQLite]
    NET --> OAUTH[官方授权端点]
    NET --> API[官方 REST API]
    DL[下载引擎] --> NET
    NET --> PUB[公开资源与已批准下载通道]
```

拟新增文件：internal/auth/github/session.go、pkce.go、callback.go、token.go、credential.go、errors.go；internal/network/auth.go（受限传输与预算）；internal/github/account.go、stars.go；internal/app/account.go；internal/library/import_stars.go；internal/store/import_stars.go；internal/ui/account.go、import_stars.go。依现有包规模可合并，不提前搭建通用插件框架。

业务接口示意（具体名称按代码约定调整）：

```go
type Account struct {
    ID int64
    Login string
    AvatarURL string
}
type AccountSnapshot struct {
    Account Account
    Status Status
    ExpiresAt time.Time
    Persistent bool
    Generation uint64
}
type CredentialStore interface {
    Load(ctx context.Context, key string) (TokenPair, error)
    Save(ctx context.Context, key string, pair TokenPair) error
    Delete(ctx context.Context, key string) error
}
```

账号服务对 UI 只暴露快照、连接、取消、断开及撤销入口；token provider 仅注入受控 API 请求路径，不向 UI、CLI、通用网络组件或下载器暴露令牌。快照不得包含凭据、授权 URL、code、state 或 verifier。取消、刷新、切换账号使用 generation 防止旧异步结果提交。

## 6. 授权流程

```mermaid
sequenceDiagram
    participant U as 用户
    participant A as 桌面客户端
    participant B as 系统浏览器
    participant G as GitHub
    U->>A: 连接账号
    A->>A: 监听 127.0.0.1:0，生成 state 和 verifier
    A->>B: 打开授权 URL
    B->>G: 用户登录并确认
    G-->>B: 302 至动态回环地址
    B->>A: GET callback（code、state）
    A->>A: 校验并独占消费会话
    A->>G: POST access_token（code、verifier、client 凭据）
    G-->>A: 访问令牌及刷新令牌
    A->>G: GET /user
    G-->>A: 用户身份
    A->>A: 保存凭据及账号快照
    A-->>B: 本地成功页面
    A-->>U: 更新连接状态
```

### 6.1 会话与 PKCE

1. 单进程同一时刻只允许一个交互授权会话；重复点击聚焦现有状态，不再创建监听器。会话整体超时建议 5 分钟（可调整），单次 HTTPS 请求建议 15 秒以内，遵循现有网络预算。
2. 先 net.Listen("tcp4", "127.0.0.1:0") 成功后获取实际端口，构造 http://127.0.0.1:{port}/oauth/callback。不得监听 0.0.0.0、任意外部地址或注册通配回调。动态端口是 GitHub 对回环地址的官方例外；路径固定。
3. 使用 crypto/rand 生成独立 32 字节 state 和 verifier，base64.RawURLEncoding 编码。verifier 长度 43 字符，challenge = Base64URL(SHA256(verifier))，method=S256。不得复用、持久化或输出这些值。
4. 使用 net/url.Values 构造官方授权 URL；只在用户主动触发时打开系统默认浏览器。失败提供打开浏览器重试/复制授权链接的明确入口（告知链接属于当前会话，勿分享）；不可自行接收 GitHub 密码。

请求：

```http
GET https://github.com/login/oauth/authorize
  ?client_id=CLIENT_ID
  &redirect_uri=ENCODED_LOOPBACK_URI
  &scope=offline_access
  &state=RANDOM_STATE
  &code_challenge=CHALLENGE
  &code_challenge_method=S256
```

redirect_uri 在授权与交换阶段使用同一字符串。code 有短暂有效期（官方说明 10 分钟），仍受本地会话超时约束。

### 6.2 回调服务

使用独立 http.Server 和已建立 listener，不使用默认全局 ServeMux；仅处理 GET /oauth/callback。检查 Host 等于 127.0.0.1:实际端口、远端为回环、路径完全匹配、query 长度（建议 8 KiB）及参数唯一性。拒绝重复 state/code、同时存在 code 与 error、缺失 state、非法 method、错误 Host、非回环来源；恒定时间比较 state。无效请求不消费有效会话；只有匹配 state 的授权成功或拒绝才原子地终结/进入交换。使用互斥锁或 CAS，保证有效 code 最多交换一次；并发重复回调返回通用状态，不能触发第二次交换。

配置 ReadHeaderTimeout、ReadTimeout、WriteTimeout（覆盖有界交换及身份核验）、IdleTimeout、MaxHeaderBytes，且根 context 控制所有 handler 生命周期。处理器响应仅固定本地化 HTML，禁止回显 query/error_description 或任何用户输入。响应头包括 Cache-Control: no-store、Referrer-Policy: no-referrer、Content-Security-Policy（默认禁止外部资源）、X-Content-Type-Options: nosniff。可用固定本地路径返回最终状态以减少地址栏保留授权码的时间，但不依赖浏览器自动关闭或清除历史；禁止任何第三方字体、脚本、分析代码。成功必须发生在令牌交换、GET /user 验证及选定保存方式提交之后。

退出、取消、超时、成功、拒绝、交换失败均关闭 listener、等待服务收敛，清除会话引用。不得在正在响应的 handler 内同步等待自身 Shutdown；由会话所有者协调，在响应发出后优雅关闭，超时强制关闭。授权中切换页面不创建第二次会话。应用退出取消所有任务。

### 6.3 令牌交换

```http
POST https://github.com/login/oauth/access_token
Content-Type: application/x-www-form-urlencoded
Accept: application/json

client_id=...&client_secret=...&code=...&redirect_uri=...&code_verifier=...
```

按表单编码传输，不把凭据放 URL 查询。响应解码仅允许必要字段：access_token、token_type、scope、expires_in、refresh_token、refresh_token_expires_in、error。检查状态码和 OAuth error（包括 HTTP 200 错误对象），限制正文大小（建议 64 KiB），检查非空令牌、Bearer 类型、允许 scope、正数 TTL、合理时间范围。错误只返回枚举及安全状态码。不要把原始响应、错误描述、请求表单或 URL 写入日志。初期可使用标准库（crypto/rand、sha256、net/http、encoding/json）；若采用 golang.org/x/oauth2，必须显式控制专用 HTTP client、刷新轮换持久化及错误脱敏，验证库不会隐式重试或泄露错误正文。依赖须按现有工程规范锁定和验收。

交换与刷新均为具有副作用的单次请求；不得复用 Service.do 的 GET/HEAD 自动重试逻辑，不自动重放授权码，不自动重试结果未知的刷新请求。传输明确未发送与结果不确定须区分；无法证明未发送时停止并提示重新授权。

### 6.4 身份验证

GET https://api.github.com/user，携带 Bearer。只解析 id（正整数）、login（合法账号名）。以 numeric id 作为稳定主体。每次新授权必须重新查询，不以浏览器现有用户名、回调参数、令牌前缀推断身份。若用户从已有账号重新登录且返回不同 ID，显示确认切换，旧会话和旧凭据在确认与新凭据成功保存前保持隔离。

进入账号页时用已确认的数字 ID 构造固定头像地址，通过[独立匿名图片入口](2026-12-11-network-optimization.md#账号请求与配额)加载。加载中或失败时显示首字母。头像仅在当前会话内存中复用，离开页面取消未完成的请求，切换或断开账号时清除旧图并丢弃过期结果。

## 7. 令牌生命周期与持久化

令牌对记录包含 access、refresh、expires_at、refresh_expires_at、scope、account_id、client_id、版本号。基于接收响应时间和服务端 TTL 计算截止时间；保留约 2 分钟安全裕量，避免请求途中到期。访问令牌仅在需要请求时惰性刷新，后台刷新必须有到期任务，不做定时空转。

存储候选：Windows Credential Manager、macOS Keychain、Linux Secret Service。评估跨平台 Go 库（如 zalando/go-keyring）的锁定版本、许可证、数据尺寸限制、线程/交互特性。每个账号的完整令牌对作为单个凭据记录替换，避免 access 与 refresh 分别写入产生撕裂；Windows 凭据大小限制必须用真实令牌最大长度验证。使用应用专属 service 名及 client ID + numeric account ID 的 key；非秘密账号信息可存 SQLite settings，不能含令牌或 verifier。不在普通配置、诊断、数据库备份、崩溃报告或剪贴板保留令牌。

恢复：启动读账号指针与凭据记录，校验版本、账号和客户端匹配；若记录缺失/损坏，显示需重新连接，匿名功能可用。登录新凭据先成功写安全存储，再提交活动账号指针，最后清理旧凭据；任一步失败保持旧活动状态，清理候选记录。首期只保留一个活动账号；处理崩溃遗留候选记录的方式须有界且不删除其他安装的凭据。

无可用系统凭据存储时显示明确原因并允许用户选择仅本次运行连接；不自动明文降级。仅会话模式退出时清除内存引用，重启未登录。运行时无法保证 Go 内存中字符串被安全擦除，最小化复制和存活时间，禁止记录及内存诊断输出。

### 7.1 刷新与并发

```http
POST https://github.com/login/oauth/access_token
Content-Type: application/x-www-form-urlencoded
Accept: application/json

client_id=...&client_secret=...&grant_type=refresh_token&refresh_token=...
```

每账号、每 generation 仅一个刷新任务。采用互斥锁和可等待结果，或经评估的 singleflight；等待者各自可取消，单个等待者取消不得误取消所有仍需要结果的任务。刷新任务由账号生命周期控制，有独立截止时间。不要在持锁时执行 UI 更新或阻塞 I/O。刷新成功后核对 scope/主体/代次，先持久化新令牌对，再发布新快照。用户断开或切换时 generation 递增，旧任务不得重新写回凭据或提交数据。

刷新是远端轮换，不能与本地安全存储实现真正跨系统原子事务。若收到新对但保存失败，旧对可能已经失效：保持新对仅在受控内存、暂停认证后台任务、提供重试保存或明确会话模式；崩溃或状态未知后重新授权，不将旧对标记可用。若请求响应丢失且无法确认是否轮换，停止循环刷新并要求重新连接。bad_refresh_token、过期或撤销不重试；网络临时失败采用有界冷却及用户主动重试，不误判账号已被撤销。

API 返回 401 时仅对当前代次且当前令牌尝试一次受控刷新，GET 最多重放一次；若其他请求已更新令牌可使用新快照一次。仍失败则需要重新授权。403/429 不触发刷新，先区分权限、主限额、次级限额和服务冷却。禁止刷新风暴。

刷新失败后的一分钟冷却期保留原始错误分类。仅当访问令牌到期或即将到期，且主动刷新请求确认尚未发出时，前台版本列表和指定标签详情可在原截止时间内使用匿名额度读取官方公开 API。此路径不重发刷新请求，不携带凭据，不将匿名列表写入账号订阅预览。收到 401 后的刷新、限流、刷新结果未知、凭据保存失败和后台检查均不适用。

### 7.2 断开与撤销

断开本机连接：先停止认证请求，清除活动指针和本地凭据，切换匿名。凭据删除失败时立即停止使用并提示清理失败，启动恢复不能因残留重新登录。数据保留。撤销 GitHub 授权作为独立操作，首期打开 https://github.com/settings/connections/applications/{client_id} 让用户在官方页面管理；不使用公共客户端密钥执行高风险远程应用管理操作。界面明确本地断开与远端撤销的区别。远端撤销后下次使用按 401/刷新错误进入需连接状态。

## 8. 网络层：用途隔离、重试与凭据边界

[README 软件介绍](2026-12-23-app-discovery-and-release-reminders.md#7-p0-5-readme-软件介绍)沿用公开父仓核验。登录态仅为明确绑定到该仓库、分支和路径的 README 与 Contents GET 放行账号读取，不扩展 OAuth 权限。Raw 和翻译服务均不携带账号凭据。切换账号时撤销旧代次。

共享 NetworkService 是统一业务网络入口。账号请求使用独立的 HTTP/1.1 连接，仅向固定端点发送 POST，不把 Authorization 挂在全局 HTTP client 或通用 Transport。授权模块不自行拨号、不借助第三方，不修改系统配置。

OAuth 授权码交换、令牌刷新和账号 API 在开启 IP 优选时按域名依次使用本机首选、仍有效的已验证备用地址、系统 DNS、有效的 HelloGitHub 映射。关闭 IP 优选时只用系统 DNS。启动可复用同一网络下未过期的验证结果。后台优选独立运行，账号请求不主动发起 DoH，不采用手动覆盖。仅通过 TLS 握手的 API 地址不纳入本机优选。受限 TUN 地址只允许来自系统 DNS。任何地址都须保留原 Host、SNI 和证书校验。

各路径串行共享原请求期限，跨来源跳过已经拨过的 IP。存在后续路径时，当前路径最多使用 3 秒，并按剩余时间为后续路径及 HTTP 交换预留时间。系统 DNS 的解析、拨号和握手共用该路径的时间。更换地址前复查 IP 优选开关和候选有效性。

地址切换只发生在获取 HTTPS 连接期间，令牌表单在单次 HTTP 请求中最多发送一次。拿到连接后的响应丢失、重定向、HTTP 拒绝和限流都不触发地址切换。桌面日志使用 `oauth_connect` 和 `account_api_connect` 区分令牌和 API 连接失败，按本机优选、系统解析和映射区分失败阶段，不记录地址、账号、请求参数及响应正文。

| 路径 | 允许的方法及目标 | 凭据与回退 |
| --- | --- | --- |
| OAuth 交换/刷新 | POST，https://github.com/login/oauth/access_token | 仅表单凭据；拒绝任何重定向，无自动重试 |
| 发行筛选 | 仅固定只读 POST，https://api.github.com/graphql | 专用构造器限制仓库、分页与字段，不开放任意查询。沿用账号代次、凭据刷新及作用域校验，独立记录 graphql 额度，拒绝重定向 |
| 官方认证 REST | GET，https://api.github.com 的明确白名单 | 每请求注入 Bearer；不自动跟随重定向，需支持仓库改名时只允许同源 HTTPS 的明确路径、逐跳校验并共享预算 |
| 桌面应用查询 | 仅 GET，`https://api.github.com/search/repositories` | 匿名不携带凭据，已连接时由受限传输注入 Bearer。固定参数与[搜索网络约束](2026-12-11-network-optimization.md#桌面应用查询)一致，拒绝重定向 |
| 匿名 REST | 现有公开 API + 用户公开收藏端点 | 永不携带令牌；保持现有缓存和限流策略 |
| 官方网页、Raw 图标、下载及 CDN | 现有公开资源合同 | 永不携带 OAuth 凭据 |
| 第三方通道 | 现有批准公开资源合同 | 禁止凭据、Cookie、账号专属 URL 和响应、私有数据 |

认证 REST 白名单至少含 /user、/user/starred、/rate_limit、/search/repositories、现有公开仓库及 releases 查询路径。验证 HTTPS、精确主机（非后缀判断）、端口 443 或默认、无 userinfo/fragment/opaque、请求路径编码、Host 与 URL 一致、受控查询参数。认证路径和匿名/第三方采用独立 client/连接池。已核验账号的只读 REST GET 与固定的发行筛选 GraphQL 查询可在同一账号、同一代理出口内复用 HTTPS 连接。账号 ID 或出口变更、网络路由刷新及服务关闭时丢弃旧池。令牌交换、刷新和登录前身份探测仍使用单次连接。不直接接收 API 返回的任意 URL 为后续认证请求；分页 Link 需验证路径、参数、主体，优先根据已知页号构造后续 URL。禁止通过通用客户端的 cookie jar、自动重定向或用户提供的 header 传播凭据。

对普通 Do、DoIcon、第三方和下载入口增加凭据拒绝/剥离回归测试。日志、诊断、HTTP trace 只保留允许的域名、用途、状态、耗时、分类错误；不得记录认证路径中可能含个人信息的查询、响应正文、Authorization、表单或原始 url.Error。测试使用可注入 DNS/拨号与测试 CA；禁止生产 InsecureSkipVerify。

### 8.1 额度与调度

匿名 REST 通常按出口 IP 60 次/小时，认证通常按用户 5000 次/小时；用户其他应用请求共享其额度。以 GitHub 响应头为准。现有 host 冷却和并发控制必须保留。主限额状态按 anonymous 或 account numeric ID + API resource（core、search）分别维护，不按访问令牌字符串或目标 IP 划分。匿名出口变化不用于规避限流。全局、主机并发、次级限流及服务级 Retry-After 对全部相关路径生效。旧 budgetSnapshot 只含主机状态，迁移时保守视为匿名/服务级已知冷却，不丢弃正在生效的服务限制；认证主体的主限额首次由真实响应建立。

读取 X-RateLimit-Limit/Remaining/Used/Reset/Resource、Retry-After；根据错误正文有限解析区分次级限制和权限错误。core 在认证和匿名模式下均为前台预留，现有 ≤15 阈值作为最小预留，认证模式建议 min(limit, max(15, ceil(limit*0.05)))，待压力测试调整；阈值未知时采用保守串行批次。304 在正确授权条件下可能免主额度，仍遵循并发与次级限流；匿名 304 继续计预算。GET /rate_limit 仅启动连接完成后按需诊断或用户手动刷新，不频繁轮询。

API 认证失效后默认保持功能可用，可对后续明确公开的操作进入匿名模式；不要在同一受限请求中换主体或通道规避限流。主体/代次写入请求合并键，防止旧账号响应进入新会话。保留现有公共仓库 ID 缓存策略；仅经公开性验证、去除敏感字段的元数据允许进入共享缓存。认证专属 Star 结果按 account ID 隔离且默认只保留当前导入会话内存，不持久化原始列表；匿名列表不复用认证结果。既有公开缓存和 ETag 不直接跨认证变体使用，除非证实表示相同并按主体管理验证器。

特别注意：现有 CheckLatest 走官方网页 HEAD，认证不会增加网页或 CDN 限额；不为使用认证额度而将所有轻量检查改成 API。认证 API 的新增能力仍由现有调度策略控制。

[应用查询](2026-12-22-project-search.md)无需新增授权范围。登录、退出或切换账号时撤销在途搜索，清除在线结果与搜索缓存，按新主体重新提交后再联网。仅允许明确公开的仓库进入结果和缓存。搜索主额度不受 core 预留或余额影响，也不改变设置中 core 的含义。受限时按资源提示可重试时间，遵守共享冷却，不切换身份或自动重试。

## 9. Star 收藏导入

### 9.1 数据获取

- 匿名：GET /users/{username}/starred?per_page=100&page=1&sort=created&direction=desc。
- 已连接本人：GET /user/starred，参数同上，使用认证 API 专用路径。
- Accept: application/vnd.github.star+json 获取 starred_at 与 repo；普通仓库列表形状仅在明确使用对应媒体类型时解析，不能将异常结构当空列表。
- User-Agent、X-GitHub-Api-Version 复用项目现有固定 API 版本策略；与官方支持版本通过契约测试确认。官方响应 Link rel=next 决定分页，解析并验证同端点；不信任绝对链接任意跳转。
- 串行分页，初始建议 100/页、100 页/会话软上限、每页 16 MiB 正文上限、最多 10000 个唯一记录；参数可按实际样本与内存测试收敛。达到上限、限流或错误标记部分结果，不伪造完成。记录已读取数量和页号，不能把未知总数显示为准确进度。
- username 输入接受合法 GitHub 登录名或规范主页链接，清理空白，拒绝任意 URL/路径/查询。私密资料匿名可能返回空列表，提示无法区分无收藏与不可见，允许本人授权后再试；不通过爬网页绕过隐私设置。
- 仅保存必要字段：repository ID、full_name、description、language、default_branch、stargazers_count、archived、starred_at；确认 private=false，visibility 若存在须为 public，拒绝字段缺失或矛盾的可见性表示。丢弃私有/internal、权限、邮件、临时 token、任意下载链接及原始响应。已归档默认不选，可筛选查看；fork 不默认排除，可供用户筛选。

分页期间远端收藏变化可能造成遗漏/重复；按 ID 去重，明确这是一次导入快照而非一致性同步。再次导入可补齐遗漏，不根据本次缺失删除本地记录。

### 9.2 导入预览和本地提交

用户先浏览结果、搜索、勾选、选择目标分类，最后明确确认写入。已有仓库标注「已收录」且不可重复导入，默认仅选择未收录、未归档项目；支持取消全选、选中当前筛选、全选全部（明确范围）。分类沿用现有一级分类及未分类语义；默认当前分类（全部视图则未分类），不自动生成大量分类。

现有 Library.Add 会逐仓库做官方查询，批量导入不得循环调用该方法。增加 Library.ImportStars(ctx, selection, categoryID)，输入只能来自本次已验证的预览数据，不接受 UI 任意构造的仓库快照。新增 Store 批量方法复用 downloadEntry、仓库身份确认、缓存索引及刷新状态写入语义，将 AddRepository 的事务内核心提炼为可复用函数。以 numeric repo ID 判断重复，兼容改名/迁移与路径复用；同路径不同 ID 不静默合并，按现有身份冲突机制处理。先在预览中展示，提交时事务内重新检查已有记录及分类存在性，防止并发手动添加和分类删除。

建议按最多 100 条一个事务，批次失败回滚该批，已提交批次明确报告，取消仅停止未提交批次。报告新增、跳过、冲突、失败及取消数量；支持对失败批重试，幂等性以仓库 ID 和现有身份规则保证。已有应用分类、置顶、跟踪设置、历史及可信元数据不覆盖。无下载记录的应用按现有「无下载记录」显示；不创造下载任务或历史。批量写入完成合并一次/有界次数 Notify，不逐条刷新 UI。

Star 页的官方公开元数据可作为仓库基础快照，FetchedAt 记录真实获取时间，不把列表页 ETag 当仓库详情 ETag。导入写入过程不逐项请求 Release、图标或仓库详情。源自 Star 的本地收录属于用户本地数据，不代表远端 Star 状态持续同步。

有新增或登录成功时立即唤醒桌面后台检查，使用当前账号和版本跟踪范围。每轮串行处理最多 20 个待确认版本的导入项，优先处理尚未尝试的仓库。已登录时通过认证 REST 核对公开性并获取版本，失败遵守正常退避。匿名时每个仓库先尝试一次，普通失败后保留原定的错峰检查时间及冷却。首次尝试按版本跟踪范围持久记录，重启可继续。关闭自动检查或暂停跟踪时跳过。额度不足时暂停本轮，本地预算拦截不计入仓库失败，服务端限流遵守冷却。手动检查可跳过首次错峰等待，仍须遵守冷却。

## 10. UI 与交互

保持 MyGo 原生 UI、现有顶部六项导航、设置内部分类栏、Remix Icon、浅/深主题及中英本地化。

### 10.1 设置 → GitHub 账号

- 未连接时显示「登录 GitHub 并授权」，说明 API 额度、系统浏览器授权、公开资源范围和本机凭据存储。构建未配置 OAuth 时禁用登录并显示原因。
- 授权中：按钮原位切换状态，提供「重新打开浏览器」「取消」；不阻塞全应用，不强制模态。重复点击复用会话。浏览器登录成功自动刷新账号卡片；MyGo 窗口激活若平台支持则温和恢复，不强抢焦点。
- 已连接时显示头像或首字母、登录名、额度余额与重置时间（未知显示未知），提供切换账号、断开连接、管理 GitHub 授权入口。
- 需重新连接：保留本地账号显示与说明，提供重新连接；匿名下载不受影响。
- 会话模式：明确「仅本次运行」，允许重试安全保存。

### 10.2 我的应用 → 导入收藏

「导入 GitHub 收藏」只在「我的应用」标题栏的「添加应用」左侧提供。点击后在标题行内展开来源表单。未连接可输入 GitHub 用户名或主页链接，也可连接本人账号。已连接默认勾选本人收藏，取消勾选可匿名导入其他用户的公开收藏。用户名或主页链接无效时使用共享 Toast 提醒，保留输入内容。点击「预览收藏」或在输入框按 Enter 后才弹出列表。

预览筛选菜单分别以网格、添加文件夹、箱子和分支图标表示全部、未收录、已归档和派生仓库。每行展示仓库 Star 数量，悬停查看精确值。默认最近收藏在前，可切换 Star 从高到低或从低到高。仅对已读取的结果本地排序，同数保持收藏顺序，未知数量始终排在末尾。新页到达后按当前顺序合入，搜索、筛选和排序保留按仓库 ID 记录的勾选。

整行共用一个复选框，点击行内任意位置或聚焦后按空格切换选中。已收录、路径冲突及正在写入时禁止勾选。语言菜单列出已加载仓库的 GitHub 主语言和各自数量，支持多选及未标明语言。任一所选语言均可匹配，同时应用搜索和仓库状态筛选。切换语言只改变可见范围，点击「仅选筛选结果」后才以当前可勾选的匹配项替换选择。重置语言保留已有勾选。整个过程无需额外网络请求。

预览和确认导入共用一个弹窗。返回时恢复行内表单，对同一来源再次预览时保留列表、筛选和选择。关闭弹窗后焦点回到导入按钮。分页中保留已加载结果，取消或限流时允许明确导入已选的部分结果或继续获取。若账号切换或注销，取消认证导入会话并清空其预览，迟到结果不得写入。写入停止或失败时留在预览页，可重试未提交项。完成后自动关闭弹窗，使用共享 Toast 显示新增数和非零的跳过、冲突数。有新增时提供「查看分类」，仅点击后切换浏览上下文。

网络与 SQLite IO 在后台，UI 使用不可变快照及项目已有主线程派发；每 250ms 合并高频更新。大列表优先使用锁定 MyGo 的虚拟化能力或分页渲染，避免一次创建上万组件。设置与导入界面按 DESIGN.md 及对应 Stitch 基准核对，新增界面须补视觉基准。全部文案进入 locales/zh-Hans.json 与 locales/en.json。

## 11. 状态与错误合同

| 状态 | 含义及可执行操作 |
| --- | --- |
| Unconfigured | 缺少 OAuth 应用配置；允许匿名导入 |
| Disconnected | 未连接，可发起授权 |
| Authorizing | 等待回调，可取消或重新打开浏览器 |
| Exchanging | 交换并验证账号，可取消；不得重复提交 |
| Connected | 可用，按需刷新 |
| Refreshing | 合并认证请求等待；可断开 |
| SessionOnly | 当前运行可用，可选择安全保存 |
| ReauthRequired | 凭据失效/结果未知/权限不符，可重新连接 |
| StorageError | 安全存储失败，可重试或显式进入会话模式 |

业务错误使用 errors.Is/As 或明确类型：配置缺失、端口绑定失败、浏览器启动失败、拒绝、超时、取消、回调校验失败、交换失败、令牌响应错误、scope 不符、身份错误、凭据存储失败、刷新结果未知、主额度不足、次级限流、导入部分失败、身份冲突。UI 映射本地化文本；安全错误说明操作路径，不把原始错误请求回显。后台网络失败不反复弹窗；前台显示可执行重试或匿名路径。授权会话与导入任务各自有 context 和代次。

## 12. 安全威胁与门禁

| 风险 | 控制 |
| --- | --- |
| 回调抢占与伪造 | 先监听、随机端口、精确回环、state + PKCE、单次消费 |
| 本地恶意网页发起请求 | Host/来源/路径校验、随机 state、无 CORS、固定响应 |
| OAuth 应用冒用 | 公共客户端风险明确；独立应用、固定回调、关闭设备流和通配匹配 |
| 凭据跨域泄露 | 专用传输、严格白名单、拒绝不安全跳转、独立连接池 |
| 私有信息进入公开缓存 | scope 最小化、公开性验证、字段白名单、账号结果隔离 |
| 刷新竞争与崩溃 | 单飞刷新、原子替换本地凭据记录、generation、结果未知时重新授权 |
| 多账号状态混淆 | numeric ID、代次、取消旧任务、事务内校验 |
| API 滥用 | 共享并发、主体额度、冷却、分页上限、前台优先 |
| 发布凭据误入日志 | 受保护构建、脱敏、假凭据测试、发布审计 |

不把本地恶意进程、受控操作系统或失陷浏览器视作可由 PKCE 完全防御。OAuth 登录不是软件安装、签名或文件完整性认证；保持现有 SHA-256 和下载信任合同。

## 13. 实施阶段与验收

### A. 协议原型（发布前硬门禁）

维护者注册测试 OAuth App，使用系统浏览器与动态回环地址完成至少两次不同端口授权；验证实际 scope、本人公开 Star、offline_access、expires_in、refresh_token_expires_in、刷新轮换，以及撤销后行为。确认真实 API 版本、GitHub 应用设置、MyGo 浏览器唤起、系统凭据存储和打包注入能力。测试记录只保存脱敏状态及结论。若真实 GitHub 对任一参数行为与文档不符，停止集成并更新方案，不能关闭 PKCE、TLS 或回调校验绕过。

### B. 账号服务及认证网络

实现会话、凭据存储、刷新、受限传输与主体预算；模拟 HTTP 契约测试通过后接入 App。未配置、匿名路径、旧数据库启动、现有 CLI 和下载行为须保持正常。

### C. Star 导入与应用库事务

实现匿名及本人列表、分页校验、公开字段投影、预览模型、批量提交与调度。先做业务和存储测试，再做 UI。导入 1000 项约需 10 次列表请求（边界以分页 Link 为准），写入阶段不逐个调用仓库详情或 Release。另测提交后的分批检查、匿名首次失败回退和限流暂停。测试 0/1/100/101/1000 条、重复、私有/归档、账号更换、仓库迁移和路径复用、分类并发删除、事务失败、取消及重启。

### D. 界面与真实平台验收

设置账号、导入预览、选择性提交、错误恢复及双语。Windows 首先完整测试，macOS、Linux 在实际支持的系统环境验证；没有环境时标记未验证。检查焦点、中文输入法、缩放、深浅主题、大列表内存与响应时间。发布前更新架构、应用库、网络、产品范围、UI、编码及研发计划中对应契约，并记录依赖许可证；不得将拟实施设计误标为已完成。

## 14. 测试矩阵

| 类别 | 必测行为 |
| --- | --- |
| PKCE | RFC 7636 S256 向量、随机性、无填充、每会话不同 |
| 回调 | 动态端口、错误 Host/state、重复参数、路径、非 GET、拒绝、并发双回调、超时、取消、退出、无效请求后合法回调 |
| OAuth HTTP | HTTP 200 error、异常 JSON/超限、scope 扩大、缺少刷新字段、重定向、超时、拒绝 POST 重试 |
| 账号 | GET /user ID 校验、账号切换、迟到结果、未配置、重启、凭据存储锁定/失败、仅会话模式 |
| 刷新 | 多并发只刷新一次、旧对失效、保存失败、响应丢失、过期、401 一次重试、403/429 不刷新、断开竞态 |
| 安全 | 凭据不进入匿名网页/Raw/下载/CDN/第三方；恶意跳转、伪造 DNS、无效 TLS、日志/诊断/备份脱敏 |
| 限流 | 匿名与账号按 core、search 分别隔离主额度、共享次级冷却、前台预留、重启恢复、304、请求合并主体隔离 |
| 导入 | 真实/模拟分页、恶意 Link、部分结果、私密用户空列表、私有数据拒绝、重复导入、身份冲突、批次回滚、分类失效 |
| 回归 | 公开查询、下载续传、第三方完整性合同、现有应用库历史、更新检查、CLI 匿名、软件自更新 |
| UI | 登录取消、返回焦点、筛选多选、选择范围、空状态、部分结果、窗口缩放、语言切换 |

使用 httptest、测试 CA、模拟时钟、假凭据存储与可注入浏览器启动器。常规 CI 不使用真实账户或真实令牌。按 AGENTS.md 执行 gofmt、定向 go test、go vet，支持环境执行 go test -race。完整构建及真实授权按发布门禁执行。

## 15. 官方参考

协议事实截至 2026-12-14；开发前再次核对官方文档和真实应用设置。

- [GitHub OAuth 应用授权](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps)
- [GitHub OAuth 安全最佳实践](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/best-practices-for-creating-an-oauth-app)
- [OAuth scope](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps)
- [Star REST API](https://docs.github.com/en/rest/activity/starring)
- [REST API 限流](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api)
- [REST API 最佳实践](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)
- [RFC 8252：原生应用 OAuth](https://www.rfc-editor.org/rfc/rfc8252)
- [RFC 7636：PKCE](https://www.rfc-editor.org/rfc/rfc7636)
- [RFC 9700：OAuth 安全最佳实践](https://www.rfc-editor.org/rfc/rfc9700)
