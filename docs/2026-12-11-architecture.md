# 系统架构设计

## 1. 技术栈与模块原则

Go、MyGo 1.0 系列原生 UI（预发布版本风险由 M0 原型评估，锁定具体版本）、net/http、net、crypto/tls、context、database/sql + modernc.org/sqlite（建议纯 Go）、log/slog、crypto/sha256。MyGo 具体版本、最低 Go/系统版本、主线程 API 与打包能力在 M0 核实；只有原型发现关键能力无法满足时才重新评估 UI 框架。

网络优化服务是共享基础能力；Release 业务与自研下载模块是使用方。路由策略不散落于 UI、API 客户端和下载器；连接优选与任务分块是不同层级。首版 internal 优先，不提前承诺公共库接口。

## 2. 架构

```mermaid
flowchart TD
    UI[MyGo 原生 UI] --> APP[应用服务]
    CLI[CLI 诊断及测试] --> APP
    APP --> META[Release 查询与元数据]
    APP --> DL[自研基础下载模块]
    APP --> DIAG[网络诊断与设置]
    META --> NET[共享 GitHub NetworkService]
    DL --> NET
    DIAG --> NET
    NET --> ROUTE[直连优先路由策略]
    ROUTE --> IP[官方域名 IP 优选]
    IP --> HOSTS[HelloGitHub 映射优先 / 系统 DNS 补充]
    ROUTE --> FALL[DevSidecar 式规则回退]
    IP --> OFF[GitHub 官方服务]
    FALL --> THIRD[合规第三方资源服务]
    NET --> HEALTH[地址缓存与健康记录]
    META --> DB[SQLite]
    HEALTH --> DB
    DL --> DB
    DL --> FS[本地临时文件与校验]
```

元数据模块决定提供者顺序；路由服务只在当前提供者授权范围内应用域名策略、连接预算、来源信任及失败分类。官方 API 和官方网页请求关闭自动第三方回退；第三方元数据请求明确指定提供者。附件下载启动时快照 `Preferences.AssetOrder`，路由层按保存的顺序串行尝试。默认顺序为第三方服务组、IP 优选、系统 DNS。附件中转仅对已授权且有官方可信 SHA-256 的公开附件生效。已交付的响应流出现错误时，由下载模块先停止写入、确认续传条件后重新请求。

## 3. 目标目录

```text
github-downloader/
├── cmd/
│   ├── desktop/
│   └── cli/
├── internal/
│   ├── app/
│   ├── network/
│   │   ├── resolver/      # HelloGitHub 快照、应用内解析及候选缓存
│   │   ├── probe/         # TCP/TLS/HTTP 诊断
│   │   ├── transport/     # 域名安全传输及连接池
│   │   ├── router/        # 官方优先、失败分类与回退
│   │   └── health/        # 状态、网络环境与退避
│   ├── source/            # 域名路径匹配、转发模板、备选服务及政策
│   ├── github/            # Release 查询、解析、可信身份
│   ├── asset/             # 附件匹配
│   ├── downloader/        # 基础传输、检查点、状态及校验
│   ├── store/             # SQLite、事务、迁移
│   ├── config/
│   ├── platform/
│   └── ui/
│       ├── theme/         # 深浅主题及设计变量
│       ├── icons/         # 本地嵌入的 Remix 操作图标
│       ├── components/    # 共享控件与交互
│       ├── pages/         # 业务页面
│       └── state/         # 展示快照与交互状态
├── locales/               # 简体中文与英语资源
├── resources/
│   ├── sources.json
│   └── icons/             # 应用打包图标
├── tests/
└── docs/
```

这是责任划分的目标结构，不是初始化时必须创建的目录清单。首轮只创建实际使用的包；network 的 resolver、probe、transport、router、health 可先作为同一包内的文件，出现明确复杂度或复用需求后再拆分。先通过 CLI 完成官方查询、附件下载、中断续传与校验，再验证第三方回退和完整原生 UI。

## 4. 模块契约

- Candidate：host、IP、family、origin、expires_at、验证状态。
- RoutePolicy：用途、公开资源标识、提供者范围（官方 / 指定第三方 / 附件允许回退）、建立连接预算与共享截止时间。
- Response：HTTP 响应、路由类型、来源、可信度、连接诊断。
- ReleaseResult：发行元数据、字段来源与获取时间。
- Resource：原始 URL、Asset ID（可未知）、预期大小、可信摘要及来源。
- Task：资源、状态、generation、保存路径、已提交字节、错误、校验结果。
- Checkpoint：任务代次、committed_offset、prefix_sha256、验证器、来源身份；仅代表连续前缀 [0, committed_offset)。

NetworkService 与 AddressProvider 契约见 [2026-12-11-network-optimization.md](2026-12-11-network-optimization.md)，元数据及第三方提供者见 [2026-12-11-source-manager.md](2026-12-11-source-manager.md)，下载生命周期与接口见 [2026-12-11-download-engine.md](2026-12-11-download-engine.md)。

网络层不解析 Release、不写磁盘附件；元数据层编排提供者但不直接拨号或实现独立传输；下载器不自行扫描 IP，不依赖 MyGo。应用启动时组装共享网络服务、资源解析器与存储。提供者切换和重试共享查询预算，不各自重置截止时间或重复计算重试额度。响应流所有权由调用方负责关闭；任务暂停/取消等待工作协程终止。

### 4.1 软件源

[Registry CLI](../cmd/registry) 与桌面端共用 [catalog](../internal/catalog)、github 和 assetmatch。元数据仓库只运行固定版本的独立程序，按审核后的定义生成目录。客户端的 catalog-read 通过 NetworkService 匿名读取公开仓库、分支和指定提交的根文件。提交前核对仓库及所有者，SQLite 事务再核对代次、身份和修订。列表与详情从索引读取展示信息。官方源发布时用 `registry icons CATALOG (--init|PREVIOUS_ICONS) OUTPUT` 采集图标。官方商城长期保持 v1 基础清单和附件匹配规则。可选展示数据用独立文件演进，旧客户端可以忽略。

内置商城通过[签名发布入口](2026-12-11-source-manager.md#market-files)确认提交和根索引摘要。入口优先从官方 Raw 读取，经授权的第三方站点可在允许回退时传输同一份签名文件。客户端用内置公钥验签，再按固定提交读取根索引 `catalog-index.json`，逐级校验清单及扩展文件的 SHA-256。仅从未接受过签名且入口暂不可用的客户端可通过旧版官方网页确认提交。旧版根索引缺失或遇到可恢复的传输故障时，可从同一提交的官方图标索引取得清单摘要。

图标后台任务读取 `icons-index.json`，仅图标索引不存在时读取同一提交的 `icons.json`。索引绑定目录 UUID 和清单原始字节 SHA-256。客户端按编号构造文件名，最多并发读取 3 片，共至多 64 片，每片最多 1 MiB，整体限时 90 秒。相同位置且摘要一致的分片复用本地字节。验证各片长度和 SHA-256、完整包摘要、目录绑定及内容结构后才替换缓存，展示时按仓库和发行身份匹配。缺失、损坏或不匹配时仍可使用目录。浏览商城列表不访问各应用仓库。打开详情或快捷下载时优先复用本地数据，版本或文件缺失时按[版本缓存规则](2026-12-11-source-manager.md)自动补查一次。官方源轮询复用仓库与 Release 响应。发布器用同一次公开仓库响应生成 `stats.json`，包含 Star、主要语言、Topics 和采集时间。清单索引的 `extensions.stats` 只声明版本、长度和 SHA-256。新客户端独立验证和缓存统计。图标包保留旧版使用的 Star、语言、检查时间和附件，不向旧版严格解析的文件增加字段。未轮到或失败的包保留相同仓库和版本的上次数据。兼容旧客户端的单文件视图可能省略图标和附件清单，完整包超过预算则停止发布，保留原提交。单个应用的手动刷新经当前登录账号或匿名通道读取上游。

[应用商城](../internal/app/market.go)使用目录存储。启动或重新启用应用商城时优先读缓存。没有官方目录时，桌面后台主动同步，无需打开商城页。界面和后台共享首次请求，核对仓库 ID、所有者 ID 和目录 UUID 后写入，再通知界面读取。首次写入独立于用户待确认的预览。关闭商城后取消自动读取。桌面端只自动同步内置官方源，保留旧的自定义源数据，不再自动访问这些仓库。

D3 使用 [v9 迁移](../internal/store/catalog_v9.go) 保留旧源 ID 和外键，将远程源去重约束限定在远程记录上。本地源不参与刷新。目录服务保留按到期顺序刷新和同源请求合并能力，所有来源共享额度。作者在[独立草稿](../internal/app/catalog_author.go)上复用发布工具的采集、解析和构建逻辑。完整清单先保存待写字节，再发布文件并提交修订。写入受阻时按原字节恢复。

## 5. 数据存储

SQLite 使用迁移版本、foreign_keys=ON、WAL、busy_timeout、事务与受控写入。网络健康数据为可丢弃缓存，任务检查点须满足崩溃一致性。

| 表 | 主要字段 |
| --- | --- |
| catalog_sources | 单源身份、代次、提交、协议、修订、原始快照、摘要、条件请求及调度状态 |
| catalog_packages | source_id 和 package_id 联合主键、定义、展示、两项摘要、核验关联 |
| hosts_snapshot | source_url、fetched_at、last_confirmed_at、etag、last_modified、content_sha256、payload |
| host_candidates | host、ip、family、origin、expires_at |
| host_health | host、ip、last_success、latency、success_rate、cooldown_until |
| metadata_cache | resource_key、provider_id、payload、etag、fetched_at、provenance |
| tasks | id、resource_json、state、generation、temp_path、final_path、error_code、final_size、final_sha256 |
| checkpoints | task_id（主键）、generation、committed_offset、prefix_sha256、source_id、validator |
| settings | key、value |

每个任务仅有一条当前检查点，不建立区间表、历史代次表或独立清理调度器。文件 Sync 后提交连续前缀；恢复验证前缀并截断未提交尾部，具体协议见下载模块。临时文件名含任务 ID、代次，位于最终目标文件系统。候选及健康记录属于缓存，按 TTL 清理；网络变化后清除冷却或降低历史权重，首版不持久化多套网络画像。

原四项由 NetworkService 固定定义。旧偏好只存原四项和自定义项，组选择另存 `relay.group.v1`。签名根与撤销、最后完整证明和激活标志保存在 `relay.checkpoint.v1`，与旧版关闭位同事务提交。已安装商城证明独立保存。主服务和绑定网络共用授权、请求名额及服务方退避，短期网络质量按网络环境隔离。详见[通道方案](2026-12-30-relay-discovery-and-publication.md)。

## 6. 配置、UI 与安全边界

桌面端在打开数据库前申请 MyGo 单实例锁。再次启动时由原进程显示、还原并聚焦主窗口，保留当前页面和任务。主窗口尚未创建时，待窗口就绪后再显示。桌面端与 CLI 仍通过数据目录独占锁防止同时恢复同一批任务。

Windows 桌面端和 CLI 在打开数据库前检查各自 EXE 同级的 `data` 目录，CLI 显式指定的数据目录优先。便携模式下，应用数据库、缓存和日志都使用该目录，桌面端同时重定向 MyGo 的用户数据、缓存及日志路径。保留原有单实例行为、下载目标和系统凭据存储。详见[便携模式](2026-12-13-build-and-cli.md#windows-便携模式)。

HelloGitHub 为固定默认映射数据源，由独立 HTTPS 客户端刷新；数据仅进入应用内部解析器。首版使用经验证的内置清单和简单本地配置，支持候选与第三方服务的启停、参数覆盖及离线导入；不做通用规则编辑器或远程配置分发。远程签名包作为后续能力单独实施，核心功能无自有服务依赖。

后台任务合并为不可变状态快照，每 250 ms 推送主线程；具体 MyGo 派发 API 依据锁定版本；主题、公共组件及交互遵循 [UI 设计规范](2026-12-13-ui-design.md)，实现与验证遵循 [编码规范](2026-12-11-coding-standards.md)。UI 展示官方路径及第三方状态，不在组件内运行网络算法。日志默认本地，脱敏令牌、Cookie、临时签名查询及非必要路径。

官方、第三方客户端隔离，不共享认证头与连接池。仅访问明确支持的 HTTPS 公开资源，校验每跳重定向、DNS/IP 与证书。拒绝内网、本机及特殊地址。系统 DNS 对已准入主机返回的 `198.18.0.0/15` 只按[受限 TUN 路由](2026-12-11-network-optimization.md)处理。如未来支持用户自有局域网镜像，须独立显式授权和隔离策略。

### 桌面备份与恢复

[备份服务](../internal/app/backup.go)与桌面维护任务共用生命周期。[存储层](../internal/store/backup.go)在同一个 SQLite 事务内写入分类、应用、自定义排序和选中的偏好。备份不包含数据库文件、凭据或下载任务。[WebDAV 客户端](../internal/backupdav/client.go)只访问用户指定的 HTTPS 端点，与 GitHub 请求和代理通道完全隔离。详见[备份策略](2026-12-29-webdav-backup.md)。

## 7. 应用库扩展

[介绍服务](../internal/readme)由 App 创建并共享。UI 负责解析 Markdown 和原生排版，服务负责语言发现、内容缓存、图片解码与翻译调度。GitHub 客户端核验仓库身份，NetworkService 隔离 Raw、REST 和翻译请求。缓存位于应用数据目录下的 `readme/`，可单独清理。

「我的应用」使用 App 组装的共享 Store、GitHub Client、NetworkService 和下载完成记录。新增仓库级历史视图与统一元数据刷新调度；以现有 settings/tasks JSON 存储为迁移基线，按实际查询需求新增表，不改变连续前缀检查点协议。仓库 ID 优先去重。SQLite v8 的业务表全部采用非空列，未知值编码见[数据盘点](2026-12-12-ui-data-inventory.md#storage)。应用库后台刷新采用官方 latest 网页轻量检查、低频 REST 核对、缓存优先及共享请求预算，当前附件回退服务不承担元数据请求。生命周期、迁移、版本状态及接口见 [我的应用](2026-12-12-application-library.md)。

### 可选 GitHub 账号与收藏导入

桌面入口在组装 App 后启用 [账号服务](../internal/auth/github/service.go)。CLI 保持匿名。服务持有一个活动账号和代次，负责回环授权、系统凭据及按需刷新。UI 只读取状态和配额快照。SQLite 保存非秘密账号指针、待清理标记及预算。断开仅结束本机授权，不移除应用库数据。

官方认证 REST、令牌交换和普通请求共用 NetworkService 的准入与并发预算，使用隔离的连接。GitHub 客户端只向应用库提供已验证的公开数据。收藏经会话内预览和明确选择后按批写入。详见[账号专项方案](2026-12-14-github-account-auth.md)。

## 8. 外部资料

- https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/about-githubs-ip-addresses
- https://docs.github.com/en/rest/releases/releases
- https://docs.github.com/en/rest/releases/assets
- https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api
- https://pkg.go.dev/net/http
- https://www.rfc-editor.org/rfc/rfc9110
- https://sqlite.org/wal.html

## 2026-12-15 发行版订阅与自动下载

`internal/assetmatch` 负责纯本地匹配，`internal/github` 通过共享网络层核实公开仓库、发行版与附件分页。`internal/app` 在应用库的检查锁内调度订阅和已批准的历史作业，按 SQLite 游标继续。`internal/downloader` 统一处理手动与自动任务，`internal/store` 在入队事务中复核授权并绑定任务。界面只接收结果和发起操作。

详见[技术方案](2026-12-15-release-subscription-auto-download.md)和[执行计划与验收记录](2026-12-15-release-subscription-auto-download-plan.md#records)。
