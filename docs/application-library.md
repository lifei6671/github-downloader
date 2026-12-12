# 我的应用：下载历史聚合与版本跟踪

## 1. 目标与范围

「我的应用」允许手动添加 GitHub 公开仓库，也会在成功下载后按仓库自动收录，展示仓库名称、简介、Star、主要语言、最近下载版本、最新稳定版及检查状态，提供历史文件定位、版本查询和新版本下载入口。下载任务继续负责文件传输和逐任务记录；应用库是本地历史的仓库级视图，不表示软件已经安装。

保持 Go、MyGo 原生 UI、SQLite、纯客户端架构。网络优化仍是产品核心；应用库使用共享官方网络服务，不自建节点，不要求账号。首期以匿名请求为主，认证及 GraphQL 属于独立后续能力。

### 功能范围

| 优先级（本模块） | 功能 |
| --- | --- |
| P0 | 手动添加公开仓库、成功下载后自动收录；按仓库去重；本地历史迁移；卡片缓存展示 |
| P0 | 仓库基本信息、Star、最近下载版本、最新稳定版及来源/时效状态 |
| P0 | 自动低频检查、单项刷新、全部检查与停止、统一配额调度 |
| P0 | 搜索、排序、有新版本筛选、历史下载、查看版本、移除应用 |
| P1 | 暂停跟踪、收藏/置顶、应用内新版本通知、从下载包与仓库识别项目图标、自定义名称及图标 |
| P2 | 可选官方 API 认证及 GraphQL 批量查询 |

P0 是应用库自身验收范围，不改变网络优化、基础下载的全局研发优先级。无自动安装、系统软件扫描、后台常驻系统服务或云同步。

## 2. 当前工程接入点

本轮开发已接入 [App.Library](../internal/app/app.go)、[收录与版本比较](../internal/library/library.go)、[调度器](../internal/library/scheduler.go) 和 [MyGo 应用库](../internal/ui/library.go)。SQLite 升级至 v2。实际表名和设置键以[数据盘点](ui-data-inventory.md#storage)为准，下文保留设计目标及验收标准。[实施记录](implementation-status.md#library-v2)单列尚未交付的部分。

桌面端退出时先取消并等待后台工作，再关闭下载、网络及数据库。CLI 共享偏好与历史，不启动定时检查。

## 3. 数据获取：轻量检查和完整信息分离

| 数据 | 官方入口 | 默认策略 |
| --- | --- | --- |
| 仓库 ID、名称、简介、Star、语言、许可证、默认分支、归档状态 | GET https://api.github.com/repos/{owner}/{repo} | 首次按需获取，默认 7 天刷新，复用 default_branch |
| 应用图标 | 用户指定、本地安装包、同仓库 README、常用路径和项目配置 | 仅可见缺图项低优先级补齐，不额外调用 REST |
| 最新稳定发行标签 | https://github.com/{owner}/{repo}/releases/latest | 每 12 小时轻量检查，可配置 6/12/24 小时 |
| 可信完整发行信息 | GET https://api.github.com/repos/{owner}/{repo}/releases/latest | 发现标签变化、用户打开版本详情或每 7 天完整核对 |
| 指定版本及附件 | GET https://api.github.com/repos/{owner}/{repo}/releases/tags/{tag} 或现有查询流程 | 用户按需查询 |
| 发行活动（可选） | https://github.com/{owner}/{repo}/releases.atom | 后续研究，不能作为最新稳定版唯一判断依据 |
| 本地下载历史 | 已持久化成功发布任务 | 完成后即时更新 |

仓库基本信息一次请求整体更新，不对 Star、语言、简介分别请求。先显示本地字母图标，已有项目图标时直接使用缓存。图标识别详见下文第 3.3 节。GitHub 原始简介不依赖在线翻译。GitHub 的 latest 指官方定义的最新正式发行版，并不保证是最大语义化版本。

### 3.1 Latest 网页轻量检测

独立于完整 Client.Fetch 的轻量检查，只请求官方固定 latest 页面。优先验证 HEAD 重定向是否可靠；不支持 HEAD、响应缺少有效 Location 时在有限预算内使用 GET，设置响应体大小限制并及时关闭。具体 HEAD/GET、相对 Location、仓库迁移及无稳定版行为以原型实测为准。

重定向必须经共享网络层逐跳安全校验；只接受明确的官方 GitHub 主机、正确仓库及 /releases/tag/ 路径，支持编码标签、相对 Location，限制跳转次数。可在网络服务增加经过审查的停止跟随重定向机制，或在已有安全重定向链路上读取最终 URL；不得另建绕过 TLS/地址验证的客户端。对跨仓库迁移、非预期路径、登录页、普通 releases 列表、404、403、429 或结构变化，返回待确认/错误而非猜测标签。官方网页不存在稳定版的结论须有可靠依据；不明确时保持未知。

检测到标签与已知正式版本相同：仅更新 tag_checked_at，不刷新完整元数据的 fetched_at、可信摘要或附件状态。标签改变：记录候选变化（待确认），安排低优先级官方 REST 确认；在确认之前可以显示「发现版本变化，待确认」，不能声称已验证新版本。无法获得 API 配额时保留候选标签，允许用户进入正常版本查询流程。每 7 天完整确认用于识别同标签重新发布、附件变更、最新版本回退等情形。

### 3.2 REST 和条件请求

复用现有 github.Client、元数据缓存和 NetworkService，补充 Repository 数据类型及 Release ID、published_at、prerelease、draft 等字段，保留缺失字段的未知语义。对 repo、latest、tag 等资源分别保存 ETag、Last-Modified、提供者及成功检查时间。304 仅在存在相同资源、相同来源的有效缓存时更新对应确认时间；不从未认证 304 推断免费配额。合法 User-Agent、响应大小限制、JSON 校验及来源隔离沿用现有客户端。

当前第三方通道已核验的是带可信完整摘要的附件回退，不是 API/网页元数据服务。应用库后台检查限定官方连接；官方网络故障时缓存降级，不调用附件中转服务，也不以网页检查规避 API 限流。现有前台 Release 查询的官方网页降级仍遵循 source-manager.md；后台轻量检查是独立正常低频用例，而不是限流后的补偿抓取。

<a id="logo"></a>

### 3.3 识别应用图标

卡片和详情共用同一张图，用户指定的图标优先。先显示缓存，再按需从本地下载文件、同仓库 README、常用路径和项目配置依次识别。均未命中时显示首字母。所有者头像和社交分享图均不直接当作应用图标。识别失败不改变应用版本、收录状态或最近检查时间。

Windows 选取下载历史中最近一份仍在本地且大小相符的 EXE 或 MSI。EXE 仅按数据文件映射并读取首组图标资源，MSI 只读查询 `ARPPRODUCTICON` 指向的图标流。不运行文件、不启动安装会话。支持 ICO 内的 PNG 和带透明度的 32 位未压缩位图，优先取较大的方形帧。以下载任务、摘要、大小及修改时间识别文件变化，复用提取结果，文件删除后仍保留缓存图标。其他平台直接使用仓库识别流程。

1. **按需发现。** 复用正常仓库资料刷新取得的 `default_branch`，首次读取根目录 `README.md`。不猜 main/master，不调用额外 REST 接口或枚举文件树。README 未找到合适图标时，按已知主语言只试一个常用路径。Rust 试 `src-tauri/icons/icon.png`，JavaScript 和 TypeScript 试 `build/icon.ico`，其他已知语言试 `assets/icon.png`。仍未找到时，前两类项目分别读取 `src-tauri/tauri.conf.json` 或 `package.json` 中的打包图标配置，最多 64 KiB，只试一张显式声明的图片。限流后从待请求路径继续。
2. **先筛选再取图。** 读取开头至首个正文小节，最多 64 KiB。识别 Markdown 图片、引用式图片和 HTML 的 img、picture，忽略注释及代码块。优先标题附近、alt 匹配项目名、文件名含 icon 或 logo 的候选。排除 CI、版本、下载量、赞助、商店按钮、横幅、截图和预览图。多个候选难分时保留占位。每轮最多取一张 README 候选图，缺失或格式不支持时再试常用路径。
3. **限制来源。** 相对路径以 README 所在目录解析，仓库根路径从当前仓库解析。只接受同一公开仓库及已知 ref 的静态文件，拒绝越界路径、外站、跨仓库、带凭据或签名的 URL。仅为只读图标资源引入 Raw 主机，须先扩展共享 NetworkService 的用途限制、地址及逐跳校验，并保持 TLS 和官方域名身份。不交给第三方通道，不执行 README 中的 HTML 或脚本。已由 NetworkService.DoIcon 单独开放，常规请求仍拒绝 Raw。
4. **验证与显示。** PNG、JPEG 按实际格式检查，压缩体最多 1 MiB，解码前限制宽高各不超过 2048 像素，短边至少 32 像素，宽高比介于 0.8 和 1.25。后台解码、等比缩小、保留透明度，主线程只更新对应卡片。横版字标不强裁。同仓库的静态 SVG 最多 128 KiB，使用 MyGo 原生绘制，允许文档内部引用，禁止脚本及外部资源。矢量图沿用比例和最大尺寸约束，缩放至最长边 128 像素，忽略滤镜。空白、无法解析或不支持的图标回退到首字母。仅缓存 PNG 缩略图。用户指定图标始终覆盖自动结果。
5. **缓存与失效。** 复用 settings 的 `library_icon/<entry_id>` 和本地缩略图目录。记录来源、仓库身份、ref、README 与图片相对路径、分别对应的 ETag / Last-Modified、缩略图内容哈希、检查时间、下次允许请求时间和缺图原因。按仓库去重，建议成功 30 天后按需复查，明确无候选 7 天后再试。旧版未扫描 SVG 的无候选记录首次可见时重新读取 README 一次，超时或限流按统一退避。README 未变时图片仍可能原址替换，图片独立按期验证。离线、限流或临时失败保留旧图。仓库身份变化时丢弃晚到结果，不将图标交给复用旧路径的新仓库。

**2026-12-12 公开样本核对。** 另以 [Arke](https://github.com/Koimsurai/Arke) 的 `crates/app/assets/brand/arke.svg` 验证了默认分支 README 发现、Raw 取图及卡片展示。下表记录原型六个仓库默认分支根 README 的检查。两张 PNG 已通过匿名请求读取文件头确认尺寸。其余判断基于引用位置、文件类型和路径，未做完整渲染验收。

| 仓库 | 观察到的首部内容 | 首轮处理 |
| --- | --- | --- |
| [Motrix](https://github.com/agalwood/Motrix/blob/main/README.md) | `./public/app-icon.png`，512 × 512 | 高可信候选 |
| [Clash Verge Rev](https://github.com/clash-verge-rev/clash-verge-rev/blob/dev/README.md) | `./src-tauri/icons/icon.png`，512 × 512，默认分支 dev | 高可信候选 |
| [Neovim](https://github.com/neovim/neovim/blob/master/README.md) | 另一仓库的 `neovim-logo-300x87.png` | 跳过跨仓库横版字标 |
| [RustDesk](https://github.com/rustdesk/rustdesk/blob/master/README.md) | `res/logo-header.svg` | 仅当静态渲染和比例检查通过时显示 |
| [LocalSend](https://github.com/localsend/localsend/blob/main/README.md)、[Zed](https://github.com/zed-industries/zed/blob/main/README.md) | 开头为状态或版本徽章 | 使用占位，不下载徽章 |

参考官方文档：
- https://docs.github.com/en/rest/repos/repos#get-a-repository
- https://docs.github.com/en/rest/releases/releases#get-the-latest-release
- https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api
- https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api
- https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases

<a id="budget"></a>

## 4. 全局请求预算和调度

按 [GitHub 限流规则](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api)，匿名 REST 通常每出口 IP 每小时 60 次，常规用户认证后一般为每小时 5,000 次。共享出口可能早有消耗。首期保持匿名，不把认证作为使用条件。现有 Release 客户端已有条件请求，集中预算和后台调度已接入。

| 场景 | 优先路径 | 何时消耗 REST |
| --- | --- | --- |
| 打开、滚动、搜索、切主题 | 本地 SQLite 和缩略图，按资源合并在途请求 | 这些动作本身为 0 次。过期数据由统一调度器处理 |
| 后台查稳定版 | 官方网页 `HEAD /{owner}/{repo}/releases/latest`，检查首跳有效 Location 即可停止 | 同标签通常为 0 次。首次缺信息、标签改变、到期完整核对时才用 latest API。完整核对到期与轻量检查重叠时直接合并为一次完整查询 |
| 主动查版本、选附件 | 先显示匹配缓存，复用新鲜或在途结果。需要重新核实时仍按官方 API 优先，按需加载版本列表下一页 | 缓存缺失、明确刷新或需要核实身份和摘要时调用。前台结果回写应用库，后台不重复查 |
| 获取仓库资料 / Logo | 仓库资料一次取齐，图标走本地和按需 Raw | 资料到期用一次仓库 API，Logo 本身额外 REST 为 0 次 |
| 下载附件 | 已获可信身份时从官方公开下载 URL 起步，按需续传 | 文件流不走 REST 元数据查询。资源身份变化需重新核实 |

网页和 Raw 是独立于 REST 的公开访问路径，GitHub 未承诺无限流量。遵守[可接受使用政策](https://docs.github.com/en/site-policy/acceptable-use-policies/github-acceptable-use-policies)，限定并发、频次和字节数。受到限制时暂停相应请求，不临时改走其他路径补量。根据[条件请求说明](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)，只有正确授权且收到 304 才按免主额度处理。匿名 304 按一次请求预算。优先读正常响应的配额头。`GET /rate_limit` 不消耗主额度，仍可能触发次级限制，仅用于明确的诊断。

2026-12-12 匿名 HEAD 抽查 [LocalSend](https://github.com/localsend/localsend/releases/latest) 和 [Zed](https://github.com/zed-industries/zed/releases/latest)，均从 latest 返回 302 到同仓库的 tag 地址。客户端已支持受控读取首跳并验证目标。无有效跳转不直接判定无更新。手动检查遇到标签查询超时、DNS 或连接错误、连接提前关闭时，可通过共享的官方 latest API 补查一次，复用配额、条件请求和在途合并。补查已确认版本时不再次请求。自动检查、用户取消、HTTP 拒绝、限流与异常跳转均不触发此补查。

### 4.1 初始策略

| 参数 | 初始设计值 |
| --- | --- |
| 后台 REST | 滚动 60 分钟最多 20 次实际 HTTP 请求 |
| 前台预留 | 已知 Remaining 小于等于 15 时暂停后台 REST |
| 后台并发 | 1，前台请求优先；不占满共享网络预算 |
| 后台网页与 Raw | 共享每滚动小时 30 次实际 HTTP 请求，并发 1。Logo 仅用空闲预算，另设每小时最多 6 次请求的子限额 |
| 调度检查 | 每分钟检查到期项，不代表每分钟请求 GitHub |
| 失败退避 | 5 分钟起，指数增加至 6 小时，附随机抖动 |
| 版本标签检查 | 12 小时 |
| 仓库信息 / 完整发行核对 | 各 7 天 |

这些为待实测的工程初值，不是 GitHub 承诺的网页限额。计数包括重试、分页、实际发送的条件请求及相关 HTTP 重定向；API 配额口径与客户端网络流量计数分别记录。网络层重试必须在实际请求发送处申请预算，避免只对一次逻辑 Fetch 计数。不能因 IP 优选而将不同目的 IP 视作独立 API 额度，也不能通过更换出口、Token 或第三方通道规避限制。

从官方响应采集 X-RateLimit-Limit、X-RateLimit-Remaining、X-RateLimit-Reset、Retry-After，识别 primary/secondary rate limit；403 不统一视为限流，区分权限、政策及其他错误。限流时停止受影响请求，按明确 Retry-After 或重置时间等待；缺少指示时采用保守退避。网页同样遵守 HTTP 限流、访问政策和响应指示，不增加频率补偿 API 阻塞。手动检查可以提高队列优先级，但不能越过配额、冷却和安全上限。

### 4.2 队列与优先级

1. 用户正在进行的版本查询、附件选择及下载所需元数据。
2. 用户指定单应用检查。
3. 用户主动全部检查（按可用预算逐步执行）。
4. 可见且到期的应用版本检查。
5. 其他到期版本检查、完整核对、Star 和仓库基本信息更新。
6. 可见卡片的缺失或过期图标。本地提取不消耗请求额度。README、配置和图片每次实际请求均计数，包括 404。预算不足时保存下次可请求时间和已发现的候选路径。缺图卡片保持可见时，到期自动继续，仍遵守共享预算。离开页面或回收卡片时取消等待，再次显示时沿用已保存的时间。

按规范仓库身份 + 资源类型 + 提供者合并同类请求，复用正在进行的请求与缓存。前台加入的后台请求若因本地后台额度或预留额度被拒绝，前台可在原 API 时限内用自己的额度重新申请一次。服务端限流和主机冷却对前后台同时生效。前台查询结果可直接回写应用库。高优先级不能永久饿死到期任务，使用到期时间和等待时长排序。后台 worker 不占据前台所需并发。持久化 next_due_at、last_attempt_at、last_success_at、failure_count 和 cooldown；重启恢复调度，不重新全量突发请求。首次收录分散排程，刷新周期带小幅随机抖动。

### 4.3 触发与批次

- 应用启动：先加载 SQLite 卡片，再调度到期项。
- 进入页面：仅提升可见过期项优先级，不强制刷新。
- 下载完成：本地收录立即生效，已有查询数据复用，缺字段才入队。
- 点击检查更新：建立有限的仓库 ID 批次快照，优先检查版本标签，基本资料按各自有效期刷新；显示已完成/总数、失败、等待及发现版本数。
- 手动检查期间移除应用时，跳过该项并继续检查批次中的其他应用。
- 手动检查结束后，若有失败或受限项，仅显示一次 Toast，列出未完成数量、一个受影响仓库及原因，冷却中显示该仓库的重试时间。保留上次确认版本，不持久化原始网络错误。主动停止和后台检查不弹出批次通知。
- 停止检查：取消该手动批次尚未执行及仅属于该批次的在途工作，不取消其他消费者共享的前台请求；保留已完成结果。常规到期任务按配置继续，暂停自动检查则停止后台调度。
- 网络恢复：在现有冷却和配额范围内继续，不立即重放全部任务。

手动全量检查不保证即时完成；预算不足时显示「部分应用等待检查，将自动继续」。无网络时仍可浏览和搜索缓存，不阻塞下载。

### 4.4 预算算例

100 个仓库若每天 4 次 REST 版本查询、1 次仓库信息查询，理论 500 次 REST/日。采用每日两次网页标签检查、7 天一次仓库信息及完整核对，并假设 5% 仓库每日发现变化，则理论 REST 约 100/7 + 100/7 + 5 = 34 次/日；另有约 200 次网页逻辑检查/日。实际还包括初始化、重试、重定向、前台查询及运行时长影响。网页实际 HTTP 次数受独立预算制约，应用只运行少量时间时刷新可能跨天延迟；不承诺全部卡片都在固定周期内更新。数据界面显示真实更新时间及待检查状态。

首次打开 100 个应用时不发起 100 个图标请求。若前 3 个可见应用各需 1 次 README、1 次图片读取，首小时已用完 6 次图标子额度，其他卡片继续显示占位。预热后再次打开不重复取图。300 个仓库每日两次检查即 600 次逻辑检查，在 30 次/小时的上限下即使每项只需一跳、没有其他请求，也至少需要 20 个运行小时。积压时按到期和可见性排队，不补跑错过的每一轮，不增加请求频率。

## 5. 持久化与迁移

采用 SQLite 增量 schema 迁移，保留既有 settings、tasks 数据与任务前缀恢复契约。以下为新增查询责任，不要求在未验证实际需求前建立复杂关系表。

| 逻辑数据 | 字段/约束 |
| --- | --- |
| library_entries | 本地稳定 ID；可空 GitHub numeric repository_id（非零时唯一）；canonical_owner/repo、normalized_path（不区分大小写）；added_at、tracking、removed_at、last_download_task_id |
| repository_metadata | 本地仓库 ID、provider、name、description、stars（可空）、language、license、default_branch、owner_avatar_url、archived、fetched_at、etag、last_modified |
| library_icon | 每应用一份图标缓存描述和缩略图引用，具体字段见第 3.3 节。可重新生成，不另建关系表 |
| library_release_cache | 本地仓库 ID、稳定版频道、release_id（可空）、tag、published_at、provider、fetched_at、tag_checked_at、confirmed_at、候选变化标签；与现有完整 Release 缓存共用或引用，不复制整套附件 |
| refresh_state | 本地仓库 ID + resource_kind + provider 唯一；next_due_at、last_attempt_at、last_success_at、last_error、failure_count、cooldown_until |
| 下载历史索引 | 任务 ID 唯一；仓库、release ID/tag、asset ID、completed_at；引用现有 tasks；必要时保存最小不可变历史字段用于任务记录被删除后的历史保留 |

以实现阶段真实查询量决定物理表；库条目、刷新状态及历史索引适合新增关系表，已有 settings 中的 Release 缓存继续使用，必要时迁移为统一缓存但不能双写两个事实来源。迁移事务及 schema 版本可重入，未知字段不虚构；失败不破坏旧数据目录。

新任务创建时从经过验证的 GitHub 查询携带可选 repository_id、规范路径、release_id、tag、asset_id；保留原始 URL 与可信摘要。Task 增加可空 completed_at，只在文件发布完成时首次写入，不在进度回调、重试或重复保存时改变。旧任务缺时间显示未知，不用迁移时间冒充下载日期。

仓库 ID 优先去重；未取得 ID 时以规范化 owner/repo 作为临时身份。官方确认 ID 后事务合并临时条目、历史索引与刷新状态，保留用户配置和最近记录；同一路径被不同仓库 ID 复用时不得合并。路径重命名及转移根据可信官方身份更新。直链标签有歧义时只保留可可靠解析的仓库和原始 URL，版本未知待补齐。

已知仓库移除后，同路径的新下载如果缺少仓库 ID，先单独收录为临时条目。官方确认 ID 相同时合并并恢复原历史，ID 不同时保留独立历史。移除前已完成的任务延迟补录时仍归入已移除的记录。

确认路径复用后，按规范路径保存当前仓库 ID，隔离 REST、网页、版本列表缓存和在途请求。新仓库首次核对版本失败时，卡片显示版本未知，直到前台查询或后台核对取得新记录。同一仓库后续刷新失败仍保留上次确认的结果。

## 6. 手动添加、自动收录及历史一致性

用户可输入 `owner/repo` 或 GitHub 仓库地址。通过官方仓库 API 确认身份后，按仓库 ID 复用或创建条目，同时保存仓库资料和确认时间。没有下载记录时标记为「尚未下载」，不生成任务或历史，不计入可更新应用。重复添加不新建条目，重新添加已移除仓库恢复原有历史。首次缺少正式版缓存时执行单项检查。

仅在文件已安全发布且 Completed 已持久化后自动收录；失败、取消、校验失败、仅查询均不收录。官方下载完成但无官方摘要时仍可收录，保留未验证标记；不得改变已有第三方回退必须具有可信完整摘要的限制。

GitHub 生成的标签源码归档（ZIP、tar.gz）与发行附件共用历史索引。按原始 `github.com/{owner}/{repo}/archive/refs/tags/...` 地址核对仓库和标签，保留已知 Release ID。清理已归档任务时保留历史与本地文件。

现有 Engine.publish 写入 Completed 后，应用层通知 LibraryService；不要在 Engine 内发 GitHub 查询，也不要让应用库错误导致已完成下载变成失败。通知只是加速更新，启动及进入应用库时对已持久化 Completed 任务执行幂等补偿扫描，覆盖进程在发布后收录前崩溃、通知丢失、重复回调及旧版本迁移。旧任务记录的仓库与附件 URL 不一致时，补偿扫描保留任务、跳过收录，继续处理其他记录。需要时由 Store 在同一事务写入完成记录与历史索引；无事务集成时以补偿为保证，不能宣称跨文件系统原子性。

应用库移除不删除已下载文件或任务。记录移除标记及已处理历史任务 ID/水位，补偿扫描不能把旧历史重新收录；后续一次新的成功下载可重新收录。历史任务记录删除与应用移除、磁盘文件删除分别定义；库的历史索引需保留必要记录并明确文件是否存在。文件存在性检查在后台按需执行，打开目录前验证实际路径，外部文件删除不改变已发生的历史事实。未安装软件不需要扫描系统安装列表。

## 7. 版本判定与状态模型

使用两个独立维度：

- version_state：unknown、latest_downloaded、newer_available、different_release、asset_changed、no_stable_release。
- refresh_state：idle、queued、checking、fresh、stale、failed、rate_limited（可加 tracking_paused）。

优先比较已确认官方 Release ID；同一 ID 且最近一次成功检查确认标签一致，表示该发行版已下载（不等于所有附件已下载或已安装）。应判断历史是否已经下载过当前最新发行版，不能仅用最近一次下载版本决定有无更新；最近一次下载可能是降级或另一平台安装包。卡片的最近下载版本仍独立显示。

对于不同 ID，标准语义化版本使用正确解析（可处理 v 前缀和预发行语义）；不对任意标签做字典序比较。仅当官方 latest 高于下载历史中最高的可比较稳定版时，才标记有新版本。降级下载不降低比较基准；官方 latest 指向更旧版本、非标准标签无法排序、历史下载版本未知等情况显示 different_release 或 unknown。发布时间可辅助判定，不能单独证明语义版本大小。预发行版不参与默认稳定版更新判断；后续可选频道另行定义。

下载任务和历史保留官方 `prerelease` 标记。即使标签形如 `v3.0.0`，明确标为预发行的记录也不参与最高稳定版本比较。仅在 Release ID 和标签一致时，才将原地转正的预发行记录视为已下载该正式版。旧记录没有官方标记时沿用标签判断。

同一发行版按每个 Asset ID 最近一次下载的记录核对附件。任一已下载附件被移除、updated_at 或官方摘要变化时标记 asset_changed。重新下载同一附件后不再用更早的记录判断该附件变化。没有完整信息时不作判断。网页标签变化仅为候选线索，不能覆盖已确认状态。REST 核对失败保留上次成功结果和时间。缓存过期或检查失败时卡片标题使用「上次已知版本」，既不将旧值标为实时最新，也不丢失之前确认的新版本提示。

## 8. UI 与交互

「我的应用」位于顶部胶囊导航第四项，在下载任务之后。IP 地址库和备用通道归入应用设置。页面以 [Stitch 网格稿](design/my-apps/grid-light.png)和[详情稿](design/my-apps/detail-light.png)为准，主题与紧凑布局遵循 [UI 设计规范](ui-design.md)。

卡片网格参考用户已提供的浅色、深色设计：宽屏三列、紧凑两列、窄屏单列，按实际内容宽度而非 DPI 像素判定。使用共享主题、组件和本地化；卡片为本页有明确语义的仓库单元。简介最多显示三行，不足三行时保留空白，版本区域和底部操作对齐，应用图标不随刷新状态改变。卡片以缓存立即渲染，滚动/筛选/排序不触发无条件全量查询；按仓库 ID 更新可见卡片，保持焦点和滚动位置。

默认字段：应用名、owner/repo、简介、Star（未知显示未知而非 0）、主要语言、最近下载版本、最新稳定版/上次已知版本、检查状态、新版本发布时间或最后成功检查时间。普通用户不需要看到 API 配额、ETag、内部错误栈。顶部摘要显示应用数、已确认新版本数及最近检查；批次进行时显示进度。可筛选全部、有新版本或收藏应用，搜索应用名和仓库标识。默认按添加时间从新到旧排序，收藏置顶优先，同一时间添加时按本地编号倒序排列。手动添加和下载后自动收录使用同一时间字段。重复下载保留原添加时间，移除后重新加入按本次加入时间排序。也可按 Star、名称或最新发布时间排序。未知值排序规则固定且稳定。

卡片标题和更多按钮打开「详情」，「查看版本」打开「更新日志」，「下载新版本」打开「发行附件」。三个标签共用当前应用的详情弹窗。没有更新日志时直接查看附件。详情保留下载历史、打开目录、收藏、图标、跟踪及移除操作。附件使用[版本查询页的识别规则](../internal/assetmatch/match.go)和现有下载目录设置，操作不改变版本查询页的输入和结果。

最新稳定版的正文、附件和官方摘要复用 SQLite 中同一份已确认的 Release 快照。打开弹窗和切换标签只读取本地数据。手动检查与定期刷新继续遵循共享配额和冷却期，失败时保留上次确认的信息。

## 9. 模块接口示意

以下为设计接口，不要求改动现有 API 命名或直接复制。UI/CLI 调用应用服务，调度器统一管理后台工作。

```go
type LibraryService interface {
    Snapshot(ctx context.Context, filter LibraryFilter) (LibrarySnapshot, error)
    ReconcileCompleted(ctx context.Context) error
    CheckOne(ctx context.Context, id LibraryID) error
    CheckAll(ctx context.Context) (BatchID, error)
    StopCheck(ctx context.Context, batch BatchID) error
    History(ctx context.Context, id LibraryID) ([]HistoryRecord, error)
    Remove(ctx context.Context, id LibraryID) error
}

type MetadataRefresh interface {
    Enqueue(ctx context.Context, job RefreshJob) error
    Shutdown(ctx context.Context) error
}
```

批次操作异步入队后及时返回；后台 context 由服务拥有，停止时等待释放。卡片快照包含版本及检查两个状态、字段来源和时间；事件合并后在 MyGo 主线程更新，不在 UI 绘制函数中访问数据库或网络。

## 10. 可选认证扩展

首期无需 GitHub 登录或令牌。确有大规模用户需求时再支持用户自愿配置最小权限认证凭据，使用平台安全存储；认证 REST 通常为每小时 5000 次，具体额度以响应为准。GraphQL 需要认证，按查询成本计点，可批量读取 repository 的 nameWithOwner、description、stargazerCount、primaryLanguage、latestRelease 等字段；先以 20 个仓库一批验证节点数、响应体、rateLimit cost 和部分错误。GraphQL ID 与 REST numeric ID 不混用，建立明确身份映射。认证客户端只能访问官方 API，不能发送凭据给网页或第三方。匿名默认路径不受认证功能失败影响。

## 11. 实施顺序及验收

L1：增量迁移、完成历史收录、缓存卡片与详情；复用现有 Task/Store 并补齐身份、完成时间；本地库可离线浏览，历史去重和移除正确。

L2：官方仓库信息、轻量 latest 网页检测、完整 Release 确认、共享预算及队列；先在模拟服务验证重定向、限流及状态，再对少量真实公开仓库核对。网页行为不可靠时采用低频 REST + 缓存方案，而不是无限轮询。

L3：MyGo 卡片、搜索筛选排序、批次反馈、跳转版本及历史详情；浅深主题、窗口缩放、空状态、离线状态验收。

| 场景 | 验收结果 |
| --- | --- |
| 首次/重复下载同仓库、不同版本及平台 | 单卡片，多条历史，最近下载正确 |
| 旧任务缺版本 ID/完成时间 | 保留未知字段，不伪造 |
| Completed 后崩溃、重复通知、移除再启动 | 补偿无丢失或重复；旧历史不复活已移除卡片 |
| 仓库重命名/转移、同路径不同 ID | 官方身份合并正确，无错误关联 |
| latest 同标签、变化、编码标签、无效重定向、404、登录页 | 轻量状态准确；不明确时待确认 |
| API 200/304/403/429、超时、共享配额 | 缓存有效性、失败分类、预算及冷却正确；前台优先 |
| 100/300 个仓库同时到期、反复进入页面、重启 | 请求有界、持久化调度、不会突发全量刷新 |
| 缓存新鲜、匿名 304、同标签 HEAD、批次与前台重叠 | 命中缓存无额外请求，匿名 304 计预算，无变化不触发额外 REST，相同查询只执行一次 |
| 图标候选、徽章、外部链接、超大图片、离线与同路径换仓库 | 不取徽章或外站资源，拒绝超限输入，缓存可离线显示，不串图，不阻塞版本查询或下载 |
| 版本非标准、预发行、降级、已下载较新版本后下载旧版、附件重新发布 | 不误报更新或安装状态 |
| 刷新失败或过期、候选变化待确认 | 保留旧数据与已确认版本状态 |
| 停止批次、关闭应用、前台共享请求 | 取消语义明确，无 goroutine/连接泄漏 |
| 卡片搜索排序、长简介、未知数据、跨主题、高 DPI、大量卡片 | 无布局溢出、保持滚动焦点、局部更新正确 |
| 删除本地文件、移除应用、清理缓存 | 历史和文件操作语义独立，不误删文件 |

测试使用 httptest、注入时钟/拨号器及临时 SQLite；模拟配额及断网，CI 不依赖公共站点。真实网页及 API 行为、默认周期、并发与 MyGo 布局仍需 L2/L3 实测；本文件为待实现设计，不代表功能已经开发完成。
