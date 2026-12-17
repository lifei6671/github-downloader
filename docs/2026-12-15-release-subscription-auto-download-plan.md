# GitHub Release 订阅与自动下载执行计划

创建于 2026-12-15。功能边界和数据契约以[技术方案](2026-12-15-release-subscription-auto-download.md)为准。本文跟踪实现、测试和验收。

## 执行顺序

| 阶段 | 前置条件 | 交付结果 | 优先级 |
| --- | --- | --- | --- |
| [S1 规则与存储](#s1) | 可直接开始 | 可独立测试的匹配器、预览接口及数据库迁移 | P0 |
| [S2 原生配置与预览](#s2) | S1 通过 | 可编辑、保存和预览规则，尚不派发下载 | P0 |
| [S3 最新版订阅](#s3) | S2 通过 | 首次启用到文件落盘、异常恢复的完整流程 | P0 |
| [S4 全版本归档](#s4) | S3 通过 | 离线补档、断点续扫、总量确认和两种模式联验 | P0 |
| [S5 一次性历史批量](#s5) | S4 通过 | 无需长期订阅即可确认并执行历史计划 | P1 |

从 **S1-01** 开始。任务按编号推进，完成实现、通过该项验收并在[验收记录](#records)留下证据后，将对应的 `- [ ]` 改为 `- [x]`。进行中、受阻或待实测的任务保留空框，记录剩余工作。复测失败时重新打开对应项。

每阶段最后一项为阶段验收，须同时通过前面各项和[通用检查](#checks)。S4 通过才算 P0 完成。S5 仅覆盖一次性历史批量。全局订阅管理、模板、批量配置及 P2 高级规则另行安排。

<a id="s1"></a>
## S1 规则与存储

涉及 `internal/assetmatch`、`internal/store`、`internal/app`。对应技术方案第 4、7 节。

- [x] **S1-01 定义规则与输入校验**

  保存稳定规则 ID、启用状态、格式、包含词、排除词及匹配策略。验收时覆盖大小写、中英文逗号、去空白和去重。仅格式或仅包含词可保存，空规则、仅排除词和超出 32 条规则、每类 16 词、每词 128 个 Unicode 字符的输入被拒绝，边界值可保存。

- [x] **S1-02 实现附件匹配与预览接口**

  用技术方案第 4.2 节全部样例做表驱动测试。组内条件同时满足，组间取并集，同一 Asset ID 只计一次并保留所有命中原因。唯一策略多项命中时只挂起该规则，其他明确授权继续。切换宿主平台不改变结果，原有推荐测试通过。

- [x] **S1-03 迁移订阅、作业、发行版、附件及作业授权五张表**

  用全新库和含下载历史的旧库验证。升级后旧任务可解码，历史和偏好保留，已有仓库均未启用订阅。模拟迁移失败能回滚。通过 `entry_id` 查询完整资源身份时，`EXPLAIN QUERY PLAN` 命中新增联合索引，最近历史查询仍可用，缺 ID 的旧记录不误合并。

- [x] **S1-04 验收规则版本与共享资源的持久化**

  保存两版规则后重启，按发行时间选中正确版本，显式重匹配只更新选定范围。用两个作业写入同一附件，读回一份资源、两份独立授权。重复写入不增加记录，撤回一个来源不改变另一个来源。同一快照直接调用匹配器和通过预览接口调用时，候选、原因及总大小一致。

<a id="s2"></a>
## S2 原生配置与预览

涉及 `internal/ui`、`internal/app`、`locales`。对应技术方案第 3 节。

- [x] **S2-01 在应用详情增加自动下载配置**

  可增删、复制、停用规则并保存草稿。重开后内容一致。默认关闭、跟随全局频道、仅最新、从下次发行开始。高级选项收起后保留输入，未接通的下载模式无法启用。

- [x] **S2-02 从附件生成建议规则**

  选取 `App-2.5.1-arm64-v8a.apk`，建议保留格式和实际架构词，去掉明确对应的版本片段。用 `7zip`、`win11` 验证产品名数字不丢失。用户取消后不新增应用或订阅，未收录仓库须先确认收录和公开身份。

- [x] **S2-03 复用详情版本选择器做实时预览**

  使用下方样例核对文件名、大小、命中原因、冲突及合计。编辑时不发网络请求。切换历史版本不改变跟踪基准、搜索记录和队列。断网时显示快照时间和来源，缺页时只显示已知结果，不判定唯一或无匹配。

- [x] **S2-04 验收配置界面与草稿恢复**

  在 MyGo 实际窗口中对照原稿检查浅深主题、中英文、窄窗、缩放、键盘焦点、长列表滚动及减少动态效果。保存、取消、切换仓库和重启后草稿不串用，预览全过程新增下载任务数为 0。

### 共用验收样例

给同一发行版准备以下六个附件，每个 1 MiB，ID 各不相同。设置三条规则 `arm,dmg`、`v8a,apk`、`v7a,apk`，均排除 `debug`，匹配全部。后续 S3 使用相同输入核对实际入队和落盘。

| 文件名 | 预期 |
| --- | --- |
| `App-arm64.dmg` | 命中，arm 按字面子串匹配 |
| `App-aarch64.dmg` | 不命中，不扩展架构别名 |
| `App-arm64.dmg.sha256` | 不命中，实际后缀为 sha256 |
| `App-arm64-v8a.APK` | 命中，忽略大小写 |
| `App-armeabi-v7a.apk` | 命中，不受本机平台限制 |
| `App-v8a-debug.apk` | 排除 |

预期共 **3 个附件、3 MiB**。再加一条 `arm64,apk`，数量与大小不变，v8a 附件显示两条命中规则。

<a id="s3"></a>
## S3 最新版订阅

涉及 `internal/network`、`internal/github`、`internal/library`、`internal/app`、`internal/store`、`internal/downloader`、`internal/ui`。对应技术方案第 5、6、8、10、11 节。

- [x] **S3-01 接通官方 REST 查询和认证路径**

  在 `internal/network/account_test.go` 覆盖指定 Release、附件分页及后台第 101 页。非法 ID、重复参数、跨仓库或跨主机分页被拒绝，前台范围不扩大。仅公开仓库且数字 ID 一致时接受结果，账号切换后丢弃旧响应。限流不切匿名或第三方绕过。

- [x] **S3-02 识别附件快照完整性**

  用模拟响应区分 `unknown`、`partial`、`complete`。内嵌一项而次页还有命中时不能提前批准。缺页、上传未完、身份冲突、大小缺失或 null 均不入队，真实 0 字节有效。详情 304 不能为附件续期，缺缓存时在预算内获取 200 或等待。网页、旧摘要和第三方结果不触发自动下载。

- [x] **S3-03 建立启用基准与版本选择**

  分别验证仅未来、包含当前、无发行版、首次请求失败后恢复。最新正式版按官方 latest，含预发布版时按 GitHub 原始顺序取首个有效的非草稿版本，验证命中即停止翻页、跳过草稿和整页草稿后继续查询。时间证据缺失时不猜测。预发布转正不重复，降级和同 tag 重发等待确认。同 ID 改名保留订阅，同名换 ID 或移除后重新添加不继承授权。

- [x] **S3-04 接入统一调度与补传复查**

  按技术方案第 5.2 节逐行验证开关。仅关闭周期检查时主动检查仍可触发，暂停订阅后主动检查只刷新元数据。模拟首次发布缺包、重复检查、重启和限流。配额充足时满 30 分钟提前复查一次，冷却期间推迟，重启不重复。迟到附件只补新增项，新版取代旧版时不激活旧候选。

- [x] **S3-05 生成安全路径并执行限额**

  验证直接保存、按仓库、按仓库和版本三种布局。含斜杠的 tag、保留名、同名冲突和符号链接不越界、不覆盖。默认 10 个且合计 5 GiB 可通过，超过任一上限整版待确认。整数溢出拒绝，50 个非终态自动任务时保留后续计划。磁盘不足或目录离线不改存其他位置。

- [x] **S3-06 统一手动与自动入队**

  复用共享队列和启动流程。并发手动下载、重复检查和多规则命中同一资源时只建一个任务。提交前重核授权，暂停或规则变更使旧授权失效时不得提交。任务、意图与关联同事务保存，部分成功逐附件返回，已暂停任务不被启动。

- [x] **S3-07 完成传输、历史去重与异常恢复**

  用测试服务覆盖官方入口、重定向、传输、断点续传和校验。无可信摘要时不用第三方，校验失败不发布。对入队前、事务中、提交后启动前、发布后写历史前分别中断子进程，重启补偿后无丢失、无重复。取消不复活，失败沿原任务重试，清理队列或移走文件不触发重下。

- [x] **S3-08 展示任务来源与待处理结果**

  卡片标明订阅状态，详情显示最近结果和待确认原因。用户能处理歧义、超限、回退和替换，显式确认替换后使用新路径，不覆盖原文件。新 ID 同名或摘要变化不静默覆盖。任务来源与实际网络通道分别显示。后台多文件下载合并通知，不跳转或抢焦点，关闭订阅不取消已入队任务。

- [x] **S3-09 验收最新模式全流程**

  订阅在 v1.0 启用，离线期间依次发布 v1.1、v1.2、v1.3，均使用 S2 样例。恢复后只为 v1.3 创建 3 个任务，成功发布 3 个文件、写入 3 条历史。再次检查和重启均不新增任务。保存测试日志、文件清单与任务结果。

<a id="s4"></a>
## S4 全版本归档

在 S3 基础上扩展分页、调度、存储和进度界面。对应技术方案第 5.4、6.3、7.2、10.2 节。

- [x] **S4-01 持久化分页与断点**

  按页原子提交发现结果和游标。含全草稿页、乱序发布时间或已知 ID 时仍继续扫描。超过 100 页可续到第 101 页。响应超过 2 MiB 时按 20、10、5、1 缩页并重建边界，单项仍超限或分页循环时显示未完成及原因。

- [x] **S4-02 处理页漂移和配额竞争**

  按每仓每次最多 2 页复核、2 页推进、4 次详情或附件请求执行，受共享配额约束。模拟至少 5 页、每次仅 1 次请求、首页持续新增、删除、429 和重启。深页能推进，列表稳定后合格 ID 齐全且无重复。模拟时钟验证每 7 天完整复核，不把头部增量当作完整扫描。

- [x] **S4-03 接入范围切换和补档进度**

  验证指定历史起点包含该版及同时间合格版本，按发布时间从旧到新规划。从最新切到归档可选择切换后开始或补齐原范围。旧规则按生效时间应用，显式重匹配只改选定范围。暂停保留游标，恢复后可查看未完成原因、待补数量与确认入口。

- [x] **S4-04 按整次补档核算总量**

  固定 `recovery_id`、范围和候选指纹。按默认值验证各版均未超限、合计恰好 30 个且共 10 GiB 可通过，4 版各 8 个小附件或合计超 10 GiB 时首次入队前整批等待。分页、暂停、重启不重置计数。确认后新增或替换项需重新确认，已批准部分按队列余量推进。

- [x] **S4-05 联验两种模式并验收 P0**

  在独立干净库中复用 S3-09 的离线场景，各版本使用不同的 Release ID 和附件 ID。最新模式只落盘 3 个，归档模式落盘 9 个，重扫均新增 0 个。再模拟 100 和 300 个仓库同时到期并包含一个超长历史仓库，记录前后台请求次序、并发峰值与各仓进度，确认前台预留有效、后台无饥饿。

<a id="s5"></a>
## S5 一次性历史批量

复用 S4 扫描能力和 S3 共享队列。对应技术方案第 7.5、8、9 节。

- [x] **S5-01 创建独立历史计划**

  长期订阅关闭时可选最近 N 版、指定起点、时间范围或全部。显示已覆盖范围、版本数、附件数、总大小、已处理和冲突项。部分扫描只允许明确选择已完整确认的部分，预览不启用长期订阅、不入队。

- [x] **S5-02 冻结确认范围并分批执行**

  确认后保存规则、目录和资源指纹。新增版本、迟到或替换附件不自动扩入，已删除或权限变化的资源显示跳过原因。队列满后可续跑，暂停、重启和停止不丢进度，停止仅撤回该作业尚未提交的授权。

- [x] **S5-03 验证跨作业授权与去重**

  历史作业与订阅同时命中时共享任务，提交前出现不同目标目录先确认。撤回一方不影响另一方，全部撤回不入队。实际任务被取消后两方均不自动恢复，只有显式选择重新下载才生成新代次。

- [x] **S5-04 验收独立历史批量流程**

  在全局自动下载关闭时明确批准历史计划，执行中暂停、重启、恢复并停止剩余部分。逐项核对已完成、已关联、跳过、失败和未入队结果，确保每个候选均可追溯，已入队任务保留，长期订阅设置不变。

<a id="checks"></a>
## 通用检查

- 每项任务按受影响包执行 `gofmt`、`go test` 和 `go vet`，并发改动在支持的环境运行定向 `go test -race`。用 `httptest`、可注入时钟、临时 SQLite 和临时目录构造可重复样例，日常测试不依赖公网。
- 阶段验收按[研发与测试计划](2026-12-11-development-plan.md)执行全量检查。确认 `gofmt -l .` 无输出，运行 `go vet ./...`、`go test ./...`，在支持环境执行 `go test -race ./internal/...`。按[构建指南](2026-12-13-build-and-cli.md)验证 CLI 和 MyGo 桌面构建，记录平台、版本和结果。
- 有界面变更时按 [Stitch 索引](design/README.md)和[原生验收要求](2026-12-13-ui-design.md#acceptance)留存实际窗口截图及操作结果。Windows x64 和 macOS 分开记录。涉及网络与传输的阶段，另用公开项目抽验发行版查询、附件入口、重定向、实际 CDN 下载和续传，区分模拟与实测。
- 阶段结束时核对技术方案第 12 节对应场景，按实际变化更新产品、架构、应用库、下载模块、UI 和数据盘点文档。未验证的平台、外部条件和复现步骤写入记录，提交、打标签和发布另行处理。

<a id="records"></a>
## 验收记录

同次验证可覆盖多个编号。下表按执行时间追加，保留失败与复测结果。证据可填测试名称、命令输出摘要、脱敏日志或截图路径。

### 本轮验证范围

- 勾选表示对应功能在 Windows x64 上通过所列验证。开发构建使用 MyGo v1.0.0-beta.13，跳过安装器，未签名。截图与日志留在本地 `build/`，自动化测试随源码保留。
- 日常回归可运行 `go test ./internal/... -run 'Subscription|RuleTimeline|CandidateOwnership|ForegroundReserve' -count=1 -v`。Windows PowerShell 下先执行 `$env:GHD_SUBSCRIPTION_PREVIEW=Join-Path $PWD 'build/subscription-preview'` 可另存 UI 测试截图。
- 公网抽测只在显式设置 `GHD_LIVE_TEST=1` 时运行。用 `go test ./tests -run 'TestOfficialDownloadResume|TestLiveSubscription' -count=1 -v` 在独立临时目录复测。前者测试官方附件重定向和断点续传，后者按 `jq-linux-amd64` 匹配并验证摘要，再次检查不重复入队。
- 2026-12-15 公网实测，`TestLiveSubscription` 在 `jqlang/jq` 的 `jq-1.8.2` 选中附件 453012752，下载 2,267,912 字节，SHA-256 为 `b1c22172dd303f3be49e935aa56aa48a8b7a46e0bc838b4997d3bb451495870f`，与官方摘要一致，重扫新增 0。续传样例见 S3-07。
- macOS 尚未实测。在 macOS 原生窗口中分别用浅色和深色打开应用详情，切换发行版，核对规则编辑、历史批量预览与选择、暂停和恢复，再核对下载目录和重启后的去重。平台构建及安装验收另记。

### 问题与复测

- S3-07 强化事务中断样例后，已创建候选但未保存游标时出现空 JSON 解析错误。现将空游标视为未开始扫描，畸形 JSON 仍返回错误。四个子进程中断场景全部重测通过。
- S3-08 部分确认后，剩余文件数量可能落回自动限额内。现保留未授权项的待确认状态，复测只入队勾选项。
- S4-02 连续发布可能造成相邻两页相同。现在复核重复页原位置，区分漂移与分页循环。模拟 429、重启、发布和删除后，列表稳定时无遗漏或重复。

### 分项证据

| 日期 | 任务编号 | 环境与版本 | 验证步骤及实际结果 | 证据或阻塞原因 | 结论 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-15 | S1-01 | Windows x64，Go 1.27.5 | 规则序列化、去重、非法输入与 32/16/128 上下界符合预期 | TestNormalizeRules、TestRuleBounds，assetmatch 测试与 vet | 通过 |
| 2026-12-15 | S1-02 | Windows x64，Go 1.27.5 | 第 4.2 节样例、冲突与重叠、未知完整性和溢出处理通过，原推荐测试通过 | TestSubscriptionNames、TestSubscriptionUnion，assetmatch 测试与 vet | 通过 |
| 2026-12-15 | S1-03 | Windows x64，Go 1.27.5 | 新库及 v5 升级、故障回滚、任务与历史保留通过，查询计划命中 history_asset 和 history_recent | TestSubscriptionMigration，store 测试与 vet | 通过 |
| 2026-12-15 | S1-04 | Windows x64，Go 1.27.5 | 重启后按发布时间选择版本，重匹配只影响指定发行版，单方撤销后另一方授权保留 | TestRuleTimeline、TestCandidateOwnership，gofmt、全量测试与 vet、internal 全量 race、CLI 和 MyGo Windows x64 构建通过 | 通过 |
| 2026-12-15 | S2-01 | Windows x64，Go 1.27.5 | 中英文规则增删复制、保存重开、默认关闭、草稿取消和高级选项收展正常 | TestSubscriptionEditor，UI 定向测试和 vet | 通过 |
| 2026-12-15 | S2-02 | Windows x64，Go 1.27.5 | 从附件菜单建议 arm64、v8a 和 apk，取消无请求，确认收录后仅显式保存草稿 | TestSuggestRule、TestSubscriptionSuggestion，assetmatch 与 UI 测试及 vet | 通过 |
| 2026-12-15 | S2-03 | Windows x64，Go 1.27.5 | 共用样例命中 3 个文件 3 MiB，重叠规则显示两条原因。编辑无请求，历史预览未改卡片、最近搜索或队列 | TestSubscriptionEditor，UI 定向测试和 vet | 通过 |
| 2026-12-15 | S2-04 | Windows x64，Go 1.27.5 | Windows 原生隔离窗口截图核对中英文、浅深色及 820×600 窄窗，交互测试覆盖 150% 缩放、焦点、滚动、减少动效、跨仓库与重开数据库，新增任务为 0。未实测 macOS | build/subscription-preview/native-*.png、TestSubscriptionEditor，全量测试、vet、internal race、CLI 和 MyGo 构建通过，调整加载时机后复跑 UI 测试、定向 race 及桌面构建 | 通过 |
| 2026-12-15 | S3-01 | Windows x64，Go 1.27.5 | 后台按 ID 查询与第 101 页可用，前台范围不变，越界参数、私有仓库、同名换 ID、跨仓分页、账号切换被拒绝 | TestSubscriptionEndpoints、TestSubscriptionIdentity、TestSubscriptionLinks，network 与 github 测试和 vet | 通过 |
| 2026-12-15 | S3-02 | Windows x64，Go 1.27.5 | 逐页校验，内嵌列表与 304 不授权，缺失大小、非 uploaded、跨仓与重复页被拒绝，0 字节和完整空列表有效 | TestSubscriptionAssetPages，github 测试与 vet | 通过 |
| 2026-12-15 | S3-03 | Windows x64，Go 1.27.5 | 模拟首次故障与无版本、未来或包含当前、预发布转正、回退、同名换 ID、改名及移除重加，按预期选择或拒绝 | TestSubscriptionScope、TestSubscriptionActivation、TestSubscriptionFirstRelease，app 定向测试与 vet | 通过 |
| 2026-12-15 | S3-04 | Windows x64，Go 1.27.5 | 32 种开关组合通过。首次缺包只入队 2 项，第 29 分钟未触发，第 30 分钟只补 1 项，后续未重复，取消保持有效 | TestSubscriptionSwitches、TestSubscriptionRecheck，app 定向测试与 vet | 通过 |
| 2026-12-15 | S3-05 | Windows x64，Go 1.27.5 | 三种布局、保留名与路径冲突、Windows 目录联接、10 个与 5 GiB 边界、溢出及 50 个任务上限符合预期 | TestSubscriptionPathAndQuota、TestSubscriptionQueueCap、TestSubscriptionUnion，定向 race、测试与 vet | 通过 |
| 2026-12-15 | S3-06 | Windows x64，Go 1.27.5 | 并发共用一个任务，旧授权拒绝，3 项中 2 成功 1 失败，修正后仅补 1 项，暂停任务不启动 | TestSubscriptionManualRace / FinalAdmission / PartialAdmission / LinkPaused，定向测试、vet 与 race | 通过 |
| 2026-12-15 | S3-07 | Windows x64，Go 1.27.5 | 四处强制结束子进程后恰好 3 条历史，清队列及移走文件不重下。公网 jq-1.8.2.tar.gz 1,959,950 B，302 → 200，中断于 65,536 B，302 → 206，摘要一致 | TestSubscriptionCrashRecovery / Recheck / EndToEnd、TestInvalidRangeAndDigestNeverPublish、TestDigestMismatchRetryStartsFreshOnOfficial，定向测试、vet 与 race，公网 TestOfficialDownloadResume | 通过 |
| 2026-12-15 | S3-08 | Windows x64，Go 1.27.5 | 双语启停、提示和任务来源已核对，批准后新路径保留原文件，未选项不因其余文件入队后低于限额而自动放行 | TestSubscriptionEditor / Replacement / ApprovalAndStaleConfig，Windows 原生窗口截图 build/subscription-preview/native-*.png，全量测试及 race | 通过 |
| 2026-12-15 | S3-09 | Windows x64，Go 1.27.5 | 离线后仅 v1.3 的 App-arm64.dmg、App-arm64-v8a.APK 和 App-armeabi-v7a.apk 各 1 MiB 完成，历史 3 条，重启新增 0 | TestSubscriptionEndToEnd/latest，build/subscription-s3-tests.log，gofmt、vet、全量测试、内部包 race、CLI 和 MyGo Windows x64 构建 | 通过 |
| 2026-12-15 | S4-01 | Windows x64，Go 1.27.5 | SQLite 同事务保存页与游标，断点到 101 页，过滤全草稿页，超限依次请求 20、10、5、1，重复页报错 | TestSubscriptionPages / PageLimits / ResumePage，测试、vet 和 race | 通过 |
| 2026-12-15 | S4-02 | Windows x64，Go 1.27.5 | 单次放行一页后模拟 429，恢复时反序核对页面，新增和删除稳定后 9 页保留 8 个非草稿 ID。第 7 天完整复查发现迟到附件 | TestSubscriptionPages / WeeklyReview，测试、vet 和 race | 通过 |
| 2026-12-15 | S4-03 | Windows x64，Go 1.27.5 | 切换后只下载 3 项或补齐 9 项，历史起点 v1.2 起按旧至新 6 项，暂停重启后从第 3 页继续 | TestSubscriptionArchiveSwitch / Scope / ResumePage、TestRuleTimeline，测试、vet 和 race | 通过 |
| 2026-12-15 | S4-04 | Windows x64，Go 1.27.5 | 30 个共 10 GiB 放行，多 1 B 拦截。4 × 8 首次入队 0，批准 3 项后重启，新增项仍须确认，恢复 ID 保持 | TestSubscriptionArchiveLimits / QueueCap，测试、vet 和 race | 通过 |
| 2026-12-15 | S4-05 | Windows x64，Go 1.27.5 | 两种模式落盘 3 / 9，再扫均为 0。模拟 100 / 300 仓全部访问，长仓推进至第 6 页。先 9 次后台、1 次前台、再 198 / 598 次后台，串行峰值 1。配额预留另测 | TestSubscriptionSchedulerScale / EndToEnd、TestBackgroundWithoutHourlyCapsAndForegroundReserve，build/subscription-s4-tests.log，全量测试、vet、内部 race，Windows CLI 和 MyGo 构建 | 通过 |
| 2026-12-15 | S5-01 | Windows x64，Go 1.27.5 | 未启用订阅时最近 2 版、指定起点、起止日期各预览 6 项，全部 9 项，队列为 0。部分范围仅可确认已核对项 | TestSubscriptionHistoryPreview / HistoryFrozen / Suggestion，app/UI 测试、vet 与 race | 通过 |
| 2026-12-15 | S5-02 | Windows x64，Go 1.27.5 | 6 版中仅批准已核对的 4 版共 12 项，4 项被替换后只入队原有 8 项，新版和新增附件均未下载。满 50 个任务后腾出一个位置只补 1 项，移除资源与身份变化显示跳过 | TestSubscriptionHistoryFrozen / HistoryQueue / HistoryResults，全量测试、vet 与内部包 race | 通过 |
| 2026-12-15 | S5-03 | Windows x64，Go 1.27.5 | 同目录共用 3 个任务，异目录在选择前为 0 个。撤回历史作业后订阅可单独获准，全部撤回无任务。取消后重扫为 0，明确重下仅新增所选 1 个 | TestSubscriptionHistoryOverlap / HistoryRevokeBoth、TestCandidateOwnership，全量测试、vet 与内部包 race | 通过 |
| 2026-12-15 | S5-04 | Windows x64，Go 1.27.5 | 全局自动下载和定期检查关闭，18 项先入队 6 项，暂停重启仍为 6，恢复至 12 后停止，保留 12 项，6 项未入队，长期设置不变。另验 2 完成、1 失败、1 不可访问、1 主动跳过 | TestSubscriptionHistoryStandalone / HistoryResults / Suggestion，build/subscription-preview/s5-*.png、history.png，全量测试、vet、内部包 race、Windows CLI 和 MyGo 构建 | 通过 |
