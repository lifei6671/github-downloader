# UI 数据表、设置与外部接口盘点

盘点日期为 2026-12-12。范围包括 [Stitch 的 27 组界面](design/README.md)、当前 MyGo 桌面端和共用的 Go 服务。浅深主题、弹窗、折叠状态和平台标题栏共用业务数据。本版已接入 SQLite v2、桌面偏好、应用库、发行版本分页、图标发现与请求预算。真实联网验证及剩余缺口见[本轮实施记录](2026-12-13-implementation-status.md#library-v2)。

快速跳转：[页面对照](#pages) / [数据库](#storage) / [配置字典](#settings) / [接口清单](#interfaces) / [操作与验收](#checks)

<a id="pages"></a>

## 1. 从页面查依赖

页面链接指向代表性 HTML。接口编号对应第 4 节。「现有」指源码已有相应路径，「待补」指实现设计稿所缺的能力，「后置」指已超出当前交付范围。具体范围以[产品需求](2026-12-11-product-requirements.md)和[研发计划](2026-12-11-development-plan.md)为准。

| 页面 | 数据从哪里来 | 触发的接口与待补能力 |
| --- | --- | --- |
| [连接概览](design/overview/light.html)、[macOS](design/overview/macos-light.html)、[Windows](design/overview/windows-light.html) | 映射快照、连接观测、检测结果、回退偏好和任务快照 | 全部检测 D1，立即更新 H1。待补最近 30 分钟曲线、实际路由和最近任务摘要。平台差异仅涉及窗口控件 |
| [版本查询](design/release-query/light.html) | Release 缓存、最近查询、设备系统与架构 | G1–G3、W1、F1。已接入历史版本、发布时间、更新日志、最近查询、附件筛选与本机推荐。校验清单及源码归档见 F2 |
| [下载任务](design/downloads/light.html) | 任务及检查点、传输采样、目录和卷容量 | F1，满足条件才使用 R1。已接入队列、批量暂停和继续、失败重试、速度、剩余时间、校验进度及磁盘余量检查。待补回退详情 |
| [我的应用](design/my-apps/grid-light.html)、[应用详情](design/my-apps/detail-light.html) | 按仓库汇总完成历史、仓库资料、跟踪范围内的版本、刷新进度、本地图标和分类 | 优先缓存，稳定版通过 W2 轻量检查，包含预发布版时通过 G3 检查，按需 G1、G2、G4。I1 低优先级补图。下载新版本回到版本查询选择附件。详情可调整分类、收藏置顶、停止跟踪、改图标或移除 |
| [网络诊断](design/diagnostics/collapsed-light.html)、[展开详情](design/diagnostics/expanded-light.html) | 单次检测批次、阶段耗时、连接与证书信息 | D1、D2，显式检测通道使用 R2。已接入符合条件的双路径对照、分段耗时、复制报告与清空结果。阶段图待补 |
| [常规设置](design/settings/general-light.html) | 主题、语言、启动与窗口选项。快捷入口读取同一份网络和下载偏好 | 无远程请求。启动和托盘操作依赖平台支持 |
| [网络优化](design/settings/network-light.html) | IP 优选、回退、更新周期、超时与重试 | H1。与概览、IP 地址库、备用通道共享开关。已接入周期调度，超时与重试仍为固定策略 |
| [IP 地址库](design/settings/ip-library-light.html) | 上游映射、手动候选、系统解析、实际连接 IP、健康记录 | H1、D1。支持优先使用候选、手动输入公网 IP 及恢复自动，单地址测试待补 |
| [备用通道](design/settings/channels-light.html) | 内置服务、总开关、顺序、逐项启停、最近检测及冷却 | R1、R2。支持逐项或全部检测、排序与逐项偏好。自定义通道后置 |
| [下载与应用](design/settings/downloads-light.html) | 保存目录、并发、限速、校验规则、应用库刷新策略 | 选择目录走本地对话框。调度器按周期调用 W2、G1、G4 |
| [数据与日志](design/settings/data-light.html) | 缓存大小、应用数、历史数、文件占用、本地日志及脱敏摘要 | 无远程请求。清理和重置的保留范围见第 5 节 |
| [关于软件](design/settings/about-light.html) | [mygo.json](../mygo.json)、[许可证](../LICENSE)、[第三方声明](../THIRD_PARTY_NOTICES.md) | 软件更新 G5 支持自动检查和手动安装。主页和反馈为外部链接 |

<a id="storage"></a>

## 2. 数据库与数据归属

### 2.1 已建表和实际键名

[App.Open](../internal/app/app.go) 默认打开 `os.UserConfigDir()/GitHubDownloader/state.db`，指定数据目录时使用该目录下的 `state.db`。[Store.Open](../internal/store/store.go) 使用[事务迁移](../internal/store/schema.go)升级至 `user_version=8`、WAL、外键和单连接。下列 BLOB 存储 JSON。新库创建 [v7 基础表](../internal/store/schema_v7.go)后执行 v8 增量迁移，旧库在同一事务中迁移数据、自增序列、索引与触发器。迁移失败时保留旧版本。所有业务表字段均有 `NOT NULL` 约束。可选 ID 用 0，缺省文本和二进制分别用空字符串与零长度 BLOB。时间存 UTC 纳秒，缺失时保留最小有符号 64 位整数，0 仍表示 Unix 纪元。JSON 内部的可选属性沿用原协议。

升级前若 `settings.key`、`tasks.id` 或 `download_history.task_id` 为 SQL NULL，[主键修复](../internal/store/legacy_keys.go)会逐行保留原始内容。缺少任务或历史主键时，迁移检查全部任务快照的 ID。仅当 ID 唯一、存储键未被占用且与已有历史无冲突时才恢复任务主键。旧二进制任务键转为文本时，如果同名文本键已存在，保留原二进制记录，恢复时以文本键为准。

缺键历史仅与双向唯一匹配的已完成任务关联。仓库、发行版和附件 ID 必须为正，文件路径和完成时间必须已知，这些字段及文件大小都要相同，双方已有的最终摘要也必须一致。其余缺键记录按表和旧 rowid 生成 `legacy-null:setting:`、`legacy-null:task:` 或 `legacy-null:history:` 开头的独立键，重名时追加冒号。缺键配置不自动套用，历史保留在原应用下，无法确认身份的任务快照保留在原表中，不参与下载引擎恢复。修复和表重建一起提交或回滚。

| 表及主键 | 目前内容 | 读取与写入 |
| --- | --- | --- |
| `settings(key TEXT PRIMARY KEY NOT NULL, value BLOB NOT NULL)` | 用户偏好、网络快照和元数据共用的键值表 | `Store.Get/Put`，不同种类必须按键处理 |
| `tasks(id TEXT PRIMARY KEY NOT NULL, payload BLOB NOT NULL)` | 每任务一份完整快照，含当前代次唯一的连续前缀检查点 | `Store.Tasks/SaveTask`，下载引擎负责写入和恢复 |

| `settings.key` | 值、时效和用途 | 代码入口 |
| --- | --- | --- |
| `preferences` | 外观、语言、目录、映射、周期、并发、应用库和四个通道的启用状态及顺序 | [Preferences](../internal/app/preferences.go) |
| `library_categories_seeded` | 首次预置时与分类一并写入版本 2。旧标记 true 在补齐内置图标后升级，删除分类仍保留标记 | [SeedCategories](../internal/store/categories.go) |
| `network_request_budget` | 主机冷却和前台配额预留截止时间 | [RestoreBudget](../internal/network/budget_store.go) |
| `attachment_fallback` | 布尔，缺省关闭。用户授权公开附件自动回退 | [App.SetFallback](../internal/app/app.go) |
| `candidate_overrides` | 按主机存 `IPs[]`、`ExpiresAt`，有效 1 小时。与上游映射分开 | [Hosts.Override](../internal/network/hosts.go) |
| `hosts` | `entries`、`fetched_at`、`confirmed_at`、`etag`、`last_modified`、`sha256`。304 只更新确认时间，当前候选只使用确认后 2 小时内的快照 | [Hosts.Refresh](../internal/network/hosts.go) |
| `release/<完整 API endpoint>` | 按 latest 或指定 tag 保存官方 Release 与附件，含来源、获取时间、ETag 和 Last-Modified | [Client.Fetch](../internal/github/github.go) |
| `release/<完整 API endpoint>/web` | 官方网页解析结果。允许降级时从两个来源选较新的缓存，显示来源和时间 | [Client.fetchPage](../internal/github/page.go) |

[下载任务](../internal/downloader/engine.go)的 `Resource` 已有 URL、Size、SHA256、AssetID、UpdatedAt、DigestSource。任务已有 ID、Path、TempPath、Generation、State、Committed、PrefixSHA256、Validator、FinalSHA256、Error、Source。已增加仓库与版本关联、创建和完成时间。失败和校验详情仍需完善。

| 用途 | 建议补充 | 写入时机 |
| --- | --- | --- |
| 仓库与版本关联 | 可空 `repository_id`、规范 owner/repo、`release_id`、`tag` | 创建时从已验证的查询结果带入。直链有歧义时保留原始 URL，未知项留空 |
| 排序与历史 | `created_at`、`completed_at` | 入队记录创建时间，安全发布成功并持久化 Completed 时首次记完成时间。旧数据缺失显示未知 |
| 失败与校验详情 | 稳定错误码、重试次数、最后回退原因。批量复验如需跨重启展示，另记复验时间和结果 | 状态变化时写入脱敏摘要。文件复验不改变当初的下载事实。实时速度、每次连接和校验已读字节留在内存 |

现有 `Source` 为官方或实际备用入口 ID，不能单靠它判断官方优选 IP 或系统 DNS。需要在请求执行时把任务、代次和连接观测关联起来。文件 Sync 后才提交连续偏移和前缀摘要。遵循[下载恢复协议](2026-12-11-download-engine.md)，不另建分块表、代次历史表或第二份检查点。

#### 软件源与任务来源

[v8 迁移](../internal/store/catalog.go) 将原始字节、绑定、提交及调度保存在 catalog_sources。catalog_packages 以源 ID、包 ID 为联合主键，分别保存定义和展示 JSON、两项哈希及独立的 verified_repo。重建索引直接回读已有展示。清理普通网络缓存不影响订阅。历史表增加 catalog_origin 与 expected_sha256，空字符串表示没有软件源来源或维护者摘要。

### 2.2 应用库增量表

[迁移脚本](../internal/store/schema.go)中的关系表用于去重、关联历史及到期调度。

| 实际表 | 最小字段和约束 | 支持的界面行为 |
| --- | --- | --- |
| `library_categories` | `id` 自增主键，`name` 唯一，`icon` 为本地图标名，`color` 为空字符串或颜色标识（预设名或 `#RRGGBB`、`#RRGGBBAA` 色值），`sort_order` 持久排序 | ID 0 为内置未分类，用户分类列表排除该行。删除分类后由外键恢复默认值 0 |
| `library_entries` | 本地 `id` 主键，`repository_id` 为正时唯一，未知时为 0，`repo` 存 owner/name 并按 NOCASE 比较，另有 `added_at`、`removed_at`、`tracking`、`pinned` 和非空外键 `category_id` | 一仓库一卡。未知 ID 按规范路径临时聚合。官方 ID 相同可合并，路径复用但 ID 不同须分开 |
| `download_history` | `task_id` 唯一，`entry_id` 关联库条目，release ID/tag、预发行标记 `prerelease`、asset ID、完成时间、文件名、路径、大小、来源与校验依据。按 `(entry_id, completed_at DESC, task_id)` 索引 | 按任务幂等收录，支持详情和最近下载。允许清除任务行时保留最小历史记录，不对任务删除做级联删除 |
| `refresh_state` | `(entry_id, kind)` 唯一，`next_due_at`、`last_attempt_at`、`last_success_at`、`last_error`、`failure_count`、`cooldown_until`。按应用和资源类型查询，调度器批量读取 | 标签、完整发行、仓库资料分开调度。重启恢复退避，卡片能区分上次成功、待刷新、失败、限流 |

目前在 `settings` 存以下小型数据，查询量增大后再评估独立表。每类数据只保留一个权威写入位置。

| 逻辑数据与实际键 | 内容 |
| --- | --- |
| `recent_queries` | 最近 6 个仓库标识，忽略大小写去重，按最近查询顺序排列。只保存成功的公开查询，不保存原始剪贴板、带参链接或签名地址 |
| `repository_metadata/<entry_id>` | 名称、简介、Star、主要语言、默认分支、归档标志、更新时间及条件请求头。未知 Star 留空 |
| `library_icon/<entry_id>` | 图标来源、仓库身份、ref、README 和图片路径、各自的缓存验证器、缩略图哈希、下次检查时间及缺图原因。缩略图存本地文件，用户指定的缩略图单独保存在 `library_icon_local/<entry_id>`。详见[识别规则及样本](2026-12-12-application-library.md#logo) |
| `candidate_tag/<entry_id>` | 网页候选标签，以 `refresh_state` 成功时间和 `release/…` 缓存时间判定是否待确认，不覆盖上一次确认结果 |
| 现有 `release/…` 扩展 | 保存发行 ID、发布时间、正文、预发行和草稿标志。版本列表用 `release-page/<endpoint>` 分页缓存摘要 5 分钟，详情与附件复用现有查询 |

`Store.Open` 按版本顺序执行事务升级。保留旧键和任务 JSON，迁移可重复运行。只有已发布且已持久化的 Completed 才收录，启动和进入应用库时按任务 ID 补漏。移除时保留标记及已处理任务，旧历史不复活，新成功下载才重新收录。最近一次下载与是否下载过当前最新发行版分别计算。

### 2.3 无需单独建表的数据

| 数据 | 建议来源与统计口径 |
| --- | --- |
| 连接曲线、成功率、诊断结果 | [网络观测](../internal/network/network.go)保留最近 100 条诊断记录，另行保存最近 30 分钟的官方请求。[曲线](../internal/ui/charts.go)按分钟汇总有响应的请求耗时。成功率和平均耗时按窗口内的请求逐条统计，无响应的请求计入总数，不计入平均耗时 |
| 优选 IP、检测与冷却 | 上游快照、临时候选、系统 DNS 结果、短时失败缓存和最近实测组合。域名数与地址条数分开计。通道是否启用和是否检测通过分开显示 |
| 下载和存储 | [任务页](../internal/ui/tasks.go)每秒记录正在下载任务的速率总和，保留最近 60 秒。剩余时间依赖已知总量和有效速率。校验有独立进度。[存储面板](../internal/ui/storage.go)在下载页约每 10 秒查询首选目录所在卷，未指定时用系统下载目录。数据页按历史与已完成任务的文件路径去重，统计可访问的普通文件大小及不可用数量，不扫描整个目录 |
| 交互状态 | 搜索、筛选、排序、已选版本、展开项、滚动位置、刷新批次进度和设置分类保留在会话。[本地识别](../internal/assetmatch/classify.go)按文件用途、平台、架构、同版附件和版本说明给出推荐。匹配结果与分组状态均不入库 |
| 资源与日志 | 应用版本、许可证、内置通道定义来自随包资源或代码。[本地日志](../internal/app/diagnostics.go)只记录时间、级别、操作及结果分类。用户可打开日志目录或复制脱敏摘要，不自动上传 |

[系统架构](2026-12-11-architecture.md)中的 `hosts_snapshot`、`host_candidates`、`host_health`、`metadata_cache`、`task_checkpoints` 是目标职责。当前分别由上述 JSON、内存状态和任务快照承担。通道清单目前编译在 Go 代码中，尚无运行时 `resources/sources.json`，无需为每个页面重复建表。

<a id="settings"></a>

## 3. 设置配置字典

下表点号键是设计文档中的逻辑名称。除单独列出的兼容键，实际以 `settings.preferences` 一条 JSON 保存，字段为 `Theme`、`Language`、`Directory`、`Mapping`、`RefreshMinutes`、`MaxActive`、`Library.{Auto,CheckHours,MetadataDays}`、`Relays`。主题枚举使用 `theme_` 前缀。

`attachment_fallback` 和 `candidate_overrides` 仍使用独立 SQLite 键。持久化偏好通过应用服务写入 `settings`，同一开关只写一份。原型选中值不作为后台默认值的依据。

### 3.1 常规、网络与通道

| 控件 / 键 | 类型、选项与默认值 | 现状与生效范围 |
| --- | --- | --- |
| 主题 `ui.theme` | 枚举 system / light / dark，默认 system | [原生设置](../internal/ui/settings.go)立即应用，启动恢复 |
| 界面语言 `ui.language` | 枚举 zh-Hans / en，默认 zh-Hans | [桌面初始化](../internal/ui/desktop.go)切换立即更新，启动恢复 |
| 开机启动 | 布尔，读取系统注册状态 | MyGo OpenAtLogin / SetOpenAtLogin，切换后回读，不在 SQLite 保存副本。仅当 WasOpenedAtLogin 为真且关闭到托盘已启用、托盘可见时隐藏启动窗口。手动启动始终显示主窗口 |
| 关闭到托盘 `CloseToTray` | 布尔，默认关闭 | Windows 托盘和 macOS 菜单栏图标随应用启动，退出时移除。仅当此选项开启且图标可见时，关闭窗口才隐藏至托盘。左键打开主窗口，右键面板复用延迟、速率和下载快照，支持暂停、继续、打开下载页或设置及退出 |
| 自动 IP 优选 `network.mapping_enabled` | 布尔，桌面默认开启 | 持久化开关，作用于新连接。概览、网络优化、IP 地址库同步。CLI 系统 DNS 对照模式独立 |
| 映射更新周期 `network.hosts_refresh_minutes` | 整数分钟，建议 30，原型有 30 / 60 / 360 / 0（手动） | 桌面运行期间按期检查，支持手动刷新。选 6 小时或手动也不能延长 2 小时有效期，过期走系统 DNS |
| 手动优先 IP `candidate_overrides` | 主机到 IP 列表及过期时间，缺省空，单主机 1–8 个公网地址 | CLI 和界面可设置，限时 1 小时，支持按域名撤销。首期只提供允许的业务域名 |
| 自动启用备用通道 `attachment_fallback` | 布尔，**默认关闭** | 已持久化。网络优化和备用通道共用。开启仅表示允许合格附件按需回退，检测不改开关 |
| 逐项启用和顺序 `network.relay_preferences` | 有序列表，每项含内置 ID 和 enabled。建议缺省沿用四入口原顺序，总开关优先 | 已接入。校验 ID 唯一且在内置清单中。关闭的入口不可被最近成功偏好重新选中，同运营方仍共享限制 |
| 高级模式 `network.mode` | 枚举 auto / custom，建议 auto | 当前使用代码固定策略，原型的动态调整尚未实现。自定义修改只影响后续连接 |
| TCP 超时 `network.tcp_timeout_s` | 当前 3 秒，原型 5 / 10 / 15 秒 | 待补。保留自动模式实际值 |
| TLS 超时 `network.tls_timeout_s` | 当前 5 秒，原型 5 / 10 / 15 秒 | 待补。不得关闭证书校验 |
| HTTP 响应头超时 `network.header_timeout_s` | 当前 10 秒，原型 10 / 15 / 30 秒 | 待补。与建立连接总预算取更严格值 |
| 传输空闲超时 `network.idle_timeout_s` | 当前 15 秒，原型 15 / 30 / 60 秒 | 待补。收到有效数据重新计时，低速本身不切源 |
| 重试档位 `network.retry_profile` | 原型为 2 次 / 1 秒、3 次 / 1.5 秒、5 次 / 2 秒 | 待定。当前官方服务错误最多 2 次尝试，下载传输循环最多 3 次尝试。须区分首次与重试，禁止各层重复放大预算 |
| 并发测速 `network.parallel_probe` | 布尔，原型开启，当前候选顺序尝试 | 后置。并发探测须服从共享预算，不能触发第三方竞速 |

高级通道管理只给出了检测、分段和完整校验入口，未定义可调字段。样本、摘要、运营方分组、允许域名及传输校验由程序维护。自定义通道和任意 URL 模板不列入首版设置。

### 3.2 下载与应用库

| 控件 / 键 | 类型、选项与默认值 | 现状与生效范围 |
| --- | --- | --- |
| 下载目录 `download.directory` | 可空本地路径。原型示例为用户下载目录下的 GitHub 子目录 | 未设置时使用系统下载目录下的 `GitHub Downloader`，设置后直接使用指定目录。更改不迁移已有文件和在途任务 |
| 最大并发 `download.max_active` | 整数，2 / 3（默认）/ 0（不限制） | 满额进入 FIFO 队列，调低不强停已有任务。不限制任务数时仍执行网络预算 |
| 全局限速 `download.rate_limit_bytes_per_sec` | 整数字节/秒，0 不限 | 输入 MiB/s 后换算为字节/秒，所有任务和重试共享总限额 |
| 文件完整性 | 只读策略，无配置键 | 有可信摘要强制比较，缺失时标记未获官方验证且仅走官方。校验失败禁止发布 |
| 自动检查新版本 `library.auto_check` | 布尔，设计建议开启 | 已接入。关闭时停止后台调度，仍允许手动检查。单仓库停止跟踪存条目自身 |
| 版本检查周期 `library.check_hours` | 整数小时，6 / 12 / 24，建议 12 | 已接入。「仅手动」映射到关闭自动检查，保留上次周期，避免两个配置互相矛盾 |
| 仓库信息周期 `library.metadata_days` | 整数天，3 / 7 / 14，建议 7 | 已接入。控制简介、Star、主要语言。完整稳定版核对按独立 7 天基线 |
| 版本跟踪范围 `Library.IncludePrereleases` | 布尔值，默认关闭 | 仅稳定版或稳定版和预发布版。手动与自动检查共用，关闭自动检查时仍可选择 |

数据与日志页的清理、复制、打开目录、恢复默认，以及关于页的检查更新均为动作。日志轮转、容量上限、单文件大小、磁盘余量与请求预算属于工程策略。当前单文件写入上限为 20 GiB，目标卷按[下载设计](2026-12-11-download-engine.md)预留 256 MiB。数据目录下的 `logs/desktop.log` 达到 1 MiB 后，在下一次写入时轮转并保留一份备份。

<a id="interfaces"></a>

## 4. 外部接口清单

GitHub 业务请求走共享 [network.Service](../internal/network/network.go)，保留官方 Host、SNI 与证书验证，逐跳校验 HTTPS 和目标地址。HelloGitHub 使用独立客户端。首期匿名访问公开资源，原型的 Tailwind CDN、Google Fonts、示例仓库和图标不构成原生程序的运行依赖。

### 4.1 GitHub 官方元数据

「我的应用」中的软件源通过匿名 REST 先查公开仓库身份，再查 `refs/heads/catalog`。提交变化时取该提交的 `catalog.json` 原始表示，入库前再查身份。无变化通常 2 次，变化通常 4 次，重试另算。搜索、分类、平台筛选与详情不发请求。

下表 G1–G4 的基址为 `https://api.github.com/repos/{owner}/{repo}`，路径参数按原始身份编码。字段依据 [GitHub Releases](https://docs.github.com/en/rest/releases/releases)、[Release Assets](https://docs.github.com/en/rest/releases/assets) 和 [Repositories](https://docs.github.com/en/rest/repos/repos#get-a-repository) 核对。

| 编号与状态 | 方法和路径 | 调用方、结果与边界 |
| --- | --- | --- |
| G1 现有 | `GET /releases/latest` | 版本查询和稳定版确认。已读 tag_name、name、html_url、assets、id、published_at、body、draft、prerelease。最新稳定版以官方 latest 为准 |
| G2 现有 | `GET /releases/tags/{tag}` | 指定版本。附件读 id、name、size、browser_download_url、digest、updated_at。优先使用有效的官方 sha256 摘要。若需独立分页补齐附件，评估 `GET /releases/{release_id}/assets` |
| G3 现有 | `GET /releases?per_page={n}&page={p}` | 用户打开版本下拉时按需取分页列表并缓存，区分正式和预发行，排除草稿。普通 Git tag 不代表 Release。更新日志取所选发行的 body |
| G4 现有 | `GET` 仓库基址 | 首次收录或资料到期时取 id、full_name、description、stargazers_count、language、archived、default_branch。一次取回，不按字段单发请求 |
| G5 已接入 | `lifei6671/github-downloader` 的平台更新清单及签名归档 | [桌面软件更新](2026-12-13-software-updates.md)通过共享网络层直读发行附件，每 24 小时检查一次，用户可手动刷新。独立于 G1，不访问 GitHub API。用户确认后由 MyGo 验签并安装 |

[现有客户端](../internal/github/github.go)前台查询总预算 24 秒，API 子预算 8 秒。可重试网络故障或允许的服务错误才降级至 W1，再按规则使用缓存。当前没有第三方元数据提供者。条件请求按资源和来源隔离，304 只可复用匹配缓存。权限拒绝、可信不存在和限流不能通过换源绕过。

| 编号与状态 | 官方网页或附件入口 | 用法 |
| --- | --- | --- |
| W1 现有 | `GET https://github.com/{owner}/{repo}/releases/latest` 或 `…/releases/tag/{tag}`，再取页面给出的 `…/releases/expanded_assets/{tag}` | [官方网页降级](../internal/github/page.go)。验证同仓库片段和标签，按行绑定附件与摘要。结构变化须报解析错误 |
| W2 已接入 | 对官方 latest 网页先验证 HEAD，必要时有界 GET | 应用库低频确认同仓库跳转标签，不抓完整附件片段。标签变化仅作候选，交 G1 确认。无法可靠判断时保留上次结果 |
| I1 已接入，项目图标 | `GET https://raw.githubusercontent.com/{owner}/{repo}/{ref}/{path}` | Windows 优先读下载包图标。仓库识别依次检查 README、一个常用路径和受支持的项目配置，均未找到时用首字母占位。无需新增 REST 请求。Raw 只开放给受限的 DoIcon |
| F1 现有 | `GET https://github.com/{owner}/{repo}/releases/download/{tag}/{file}`，跟随官方重定向 | 使用官方返回的原始附件 URL 或合法直链。实际下载可到 `release-assets.githubusercontent.com`、`objects.githubusercontent.com`。续传核对 Range、If-Range、206 和 Content-Range。签名地址只用于当前请求 |
| F2 | GitHub 标签源码 ZIP 和 tar.gz、独立 checksums 文件 | 源码归档链接由仓库和标签生成，单独分组，只允许匹配的 `codeload.github.com` 官方跳转。校验清单可作为普通附件下载，首版不自动提取其内容作为可信摘要 |

应用库先查本地，再按期用 W2 比较标签，变化、缺资料或完整核对到期才用 REST。前台查询与后台合并同资源请求。[应用库预算](2026-12-12-application-library.md#budget)在已知 Remaining ≤ 15 时暂停后台 REST。后台 REST 和后台网页（含 Raw）各并发 1，均不设置本地小时次数上限。根据 X-RateLimit-* 和 Retry-After 按[官方建议](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)退避。以上为客户端上限，网页和 Raw 均无无限流量保证。

### 4.2 映射和诊断

| 编号与状态 | 接口 | 触发条件和返回含义 |
| --- | --- | --- |
| H1 现有，外部映射源 | `GET https://raw.hellogithub.com/hosts.json` | [Hosts.Refresh](../internal/network/hosts.go) 使用独立 5 秒客户端、条件请求。解析 IP 与域名二元数组，256 KiB、2048 条、单域 8 个候选上限。失败保留上次有效快照，不修改系统 DNS 或 Hosts |
| D1 现有，官方 HTTPS 检测 | `HEAD https://github.com/`、`GET https://api.github.com/rate_limit`、`HEAD https://release-assets.githubusercontent.com/`、`HEAD https://objects.githubusercontent.com/` | [CheckEndpoint](../internal/network/diagnostics.go) 逐项或全部检测，每项 8 秒。记录时间、总耗时、状态、错误。rate_limit 不占 REST 主额度，仍受次级限制，不为每次刷新额外调用。CDN 根路径 404 仅说明收到 HTTPS 响应 |
| D2 已接入，官方路径对比 | 同一目标分别走系统 DNS 与应用内优选，采集 DNS / TCP / TLS / HTTP 首字节 | 命中映射时以独立连接池对照，API 和受限请求不进行重复探测，避免改变运行中的全局偏好。记录实际 IP、地址来源、证书、连接复用和阶段错误，复用连接时缺失阶段显示未知。仅两侧都成功的目标参与延迟改善计算 |

当前允许的官方域名为 github.com、api.github.com、release-assets.githubusercontent.com、objects.githubusercontent.com。四个域名均有 D1 检测入口。原型中的 raw.githubusercontent.com、codeload.github.com 和「6 个业务域名」不能直接写入支持清单。系统 DNS 由本机解析器提供，无需另接公共 DNS 服务。

### 4.3 第三方附件服务

[RelaySources](../internal/network/relay.go) 的固定清单如下。当前优先级还会受最近完整传输成功、并发槽位和冷却影响。服务政策和过往验证见[通道融合记录](2026-12-11-devsidecar-proxies.md)。

| 初始顺序 | 服务 ID | HTTPS 主机 | 运营方组 |
| --- | --- | --- | --- |
| 1 | `gh-proxy` | `gh-proxy.org` | gh-proxy |
| 2 | `gh-proxy-cdn` | `cdn.gh-proxy.org` | gh-proxy |
| 3 | `gh-proxy-edgeone` | `edgeone.gh-proxy.org` | gh-proxy |
| 4 | `ghproxy-net` | `ghproxy.net` | ghproxy-net |

- **R1 自动回退**使用 `https://{主机}/{原始公开 GitHub Release 附件 URL}`，保留编码，下载用 GET。必须同时满足总开关已开、已有可信完整 SHA-256、官方连接或传输失败或出现允许的 500/502/503/504，且调用预算仍可用。遵守 Retry-After。同运营方共享单流和冷却。官方正常时不竞速，401/403/404/429 不切源。禁止发送令牌、Cookie、私有资源或临时签名 URL。
- **R2 显式检测**用同一入口 GET 固定样本 `jqlang/jq/releases/download/jq-1.8.2/jq-1.8.2.tar.gz` 的 `bytes=0-16383`。检查 206、Content-Range、长度和分段摘要，结果仅表示分段可读。可在总开关关闭时由用户触发，不改变授权。完整文件验证需要真实下载并比对可信全文件摘要。
- 原型的 MirrorFly、Cloudflare Edge 是示例。未接入第三方元数据、第三方 Raw 文件或任意自定义中转。DevSidecar 仅作机制参考，程序不远程执行其脚本。

主页、反馈、发布页和条款交给系统浏览器按用户操作打开。原型的 `github-downloader/app` 和 `v1.4.2` 是占位信息。当前版本以 [mygo.json](../mygo.json) 为准，项目主页及 Issues 链接应随正式仓库确认。文件选择、打开目录、剪贴板、启动注册和托盘均为本地平台能力。

<a id="checks"></a>

## 5. 操作与验收边界

| 操作 | 应改变 | 应保留或核对 |
| --- | --- | --- |
| 清空诊断 | 当前检测批次和详情 | 映射、手动候选、正常业务观测、通道冷却和任务 |
| 清理网络缓存 | 原型范围为上游映射和临时测速。同步清理数据库对应键和内存快照 | 手动偏好、服务限流、应用库与发行缓存、历史和已下载文件。不能清空整张 settings |
| 恢复默认 | 按确认范围重置外观、网络、下载偏好，自动回退恢复关闭 | 保留应用库条目、历史、已下载文件和在途任务。应用库刷新偏好恢复默认，临时手动候选保留至过期或手动撤销 |
| 清理已完成任务 | 仅清理指定任务记录，先确保成功历史已收录 | 不删除文件、不丢应用库历史、不清理活动任务检查点 |
| 移除应用 / 删除文件 | 前者只移除库条目并停止跟踪，后者须明确选择目标文件并核验路径 | 分开操作。文件丢失不抹除历史，移除应用不删除文件与任务 |
| 复制诊断 / 打开日志 | 在后台生成脱敏摘要或定位本地目录 | 不包含认证头、完整个人路径或签名查询串，不自动上传 |

建议开发时按三条路径验收。先验证跨页设置一致、重启恢复和清理隔离，再验证查询、下载、发布、历史收录与移除，最后验证断网、限流、缓存过期、无摘要、分段检测与完整校验的不同展示。所有原型中的统计数字、文件路径、服务状态均应由真实数据产生。

## 2026-12-15 发行版订阅与自动下载

SQLite v6 增加 `release_subscriptions`、`subscription_scan_jobs`、`subscription_releases`、`subscription_assets`、`subscription_job_assets`。保存规则生效时间、扫描断点、计划范围、确认指纹与共享任务关联。偏好 `PauseSubscriptions` 控制全局自动下载。后台通过官方 REST 核对公开仓库、最新或指定 Release、发行版列表及附件分页，预览编辑不发送关键词。

详见[技术方案](2026-12-15-release-subscription-auto-download.md)和[执行计划与验收记录](2026-12-15-release-subscription-auto-download-plan.md#records)。
