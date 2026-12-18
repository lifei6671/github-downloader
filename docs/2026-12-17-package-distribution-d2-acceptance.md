# 软件包分发 D2 联合验收

**2026-12-18 结论**　测试源通过，正式源待启用。主仓 v0.4.1 已公开发行。[公开测试源](https://github.com/lifei6671/github-downloader-registry/tree/catalog)当前为修订 2，共 31 包。首次同步和断网重启均可直接展示，未运行本地版本选择或附件匹配。用户主动查询实时或历史版本、准备下载时，才按需核验所选上游的发行版与附件。

范围见[实施计划](2026-12-17-package-distribution-d1-d2-plan.md)和[技术方案第 13 节](2026-12-15-package-distribution.md#13-测试和验收)。[D1 报告](2026-12-17-package-distribution-d1-report.md)保留了原始解析基线、样本和预览版本。本文分开记录固定输入与公开网络结果。

## 客户端与构建

[主仓 PR #4](https://github.com/lifei6671/github-downloader/pull/4) 补充长列表滚动、详情返回和键盘搜索回归。[完整检查](https://github.com/lifei6671/github-downloader/actions/runs/50062922175)及[三平台原生检查](https://github.com/lifei6671/github-downloader/actions/runs/50062926190)均通过。与发行版的差异仅为测试和文档。

[主仓 PR #3](https://github.com/lifei6671/github-downloader/pull/3) 包含账号刷新修复 `1d94f0f`。合并提交 `27e895ec03a01a4dd443926fa26b841b0388419894654ad55c2ed20f11648f8c` 与通过校验的 `5d77cba` 文件树一致。v0.4.1 的实现和版本号取自该合并提交。后续键盘与滚动回归只改测试。

- Windows x64 本地执行 `gofmt -l .`、`go vet ./...`、`go test ./...`、`go test -race ./internal/... ./cmd/registry`、下载 CLI 构建和 MyGo 1.0.0-beta.13 桌面构建。全部通过。本地构建跳过安装包与更新签名。一次临时回放文件放在 build 下被 vet 当成独立包，移出 Go 包扫描范围后完整复跑通过。
- [Windows 和 macOS CI](https://github.com/lifei6671/github-downloader/actions/runs/50040562953) 通过，包括竞态检查和桌面构建。[三平台窗口作业](https://github.com/lifei6671/github-downloader/actions/runs/50040562960) 每端生成 20 张原生窗口截图与 6 张组件预览，测试数据为固定样本。窗口测试 `TestNativeCatalogWindow`，组件交互 `TestCatalogViews`，模拟目录选择 `TestCatalogConfirmDialog`。后者验证取消无任务、确认后完成并写入历史。作业截图保留期为 7 天。
- 中文浅色常规窗口和英文深色 820 × 600 窗口均检查列表、详情、空源、加载、限流、身份变化、协议不兼容、保留旧数据、无匹配和歧义。组件覆盖 150% 缩放、减少动态效果和 300 项长列表。滚动返回与键盘输入通过 MyGo 测试事件验证。

| 平台 | 实际覆盖 | 边界 |
| --- | --- | --- |
| Windows x64 | 本地与托管运行器上的 MyGo 渲染，核对中英文列表与详情、交互和异常状态 | 真实传输使用隔离应用服务，系统目录选择使用测试替身 |
| macOS | 托管运行器启动 MyGo 原生窗口并捕获界面，检查列表、详情与状态截图 | 首次系统 Bash 空数组报错，改用按平台调用的函数后通过。未验 Intel 实机 |
| Linux | Ubuntu、Xvfb 和 D-Bus 下启动原生窗口并核对两种语言 | 首次缺中文字体，安装 Noto CJK 后重验。未发布 Linux 桌面安装包 |

## 功能与异常

| 范围 | 实际验证 |
| --- | --- |
| 协议与选择 | D1 样本、TestCapacity、TestTree、TestProtocol、TestBoundaryNeighbours、TestLivePagination。覆盖 1000 包、8 MiB、80% 预警、超限、缺页、原始标签、边界和重复引用 |
| 增量与失败 | TestRotate、TestPollBudget、TestPageBoundaries。覆盖 403、429、无缓存 304、同标签替换、零字节、身份冲突、撤回、失败保留旧观察时间与预算中止 |
| 读取与持久化 | TestReadCatalog、TestCatalogCommit、TestCatalogMigrationRollback、TestCatalogOffline。未变 2 次、变化 4 次。拒绝同名标签和非提交对象，核对请求的原始文件表示。升级至 SQLite v8 或回滚，事务内保留一致的快照与索引 |
| 更新与并发 | TestCatalogShared、TestStalePreview、TestCatalogTimeoutBackoff、TestCatalogOwnerChange、TestCatalogRevisions、TestCatalogReleaseRollback。覆盖晚到结果、移除重绑、暂停、超时、换主、修订倒退、同修订不同摘要与协议不兼容 |
| 收录与确认 | TestCatalogInteractive、TestCatalogConfirmation。核对所选仓库身份，按官方 ID 收录，不覆盖已有分类和设置。版本前移、附件替换或定义改变须重新选择。仅其他包或展示变化保留原选择 |
| 下载恢复 | TestCatalogDigests、TestCatalogExitResume、TestCatalogRecoverLock、TestCatalogInteractive。两种摘要分别核对，拒绝冲突和同尺寸篡改，仅维护者摘要不升级信任。入队后移除源不撤销任务，删除已完成任务后仍可读历史 |

以上只覆盖 D1、D2。多源管理、本地草稿与导出、自动投稿、独立健康检查留给后续阶段。

## 正式工具交付

[发行作业](https://github.com/lifei6671/github-downloader/actions/runs/50042071289)首轮两项 macOS 打包任务因托管容量不足在排队后取消。重试缺失的作业后全部成功。下载 [v0.4.1](https://github.com/lifei6671/github-downloader/releases/tag/v0.4.1) 草稿的 19 个文件核对 GitHub 记录、大小和 SHA256SUMS。桌面更新清单的版本、URL、归档大小和签名字段匹配，未引用维护工具。Windows 安装包与 ZIP 内容比对、macOS DMG 挂载和双架构检查、原下载 CLI 与各平台工具样本执行均通过。macOS 为临时签名，无 Apple 公证。

| [正式版本锁](https://github.com/lifei6671/github-downloader-registry/blob/42f94b3c8e323659b9faa2997a8a85f9ed90711553834e6ad42a10c416b29764/automation/tool-version.json)对应的文件 | SHA-256 |
| --- | --- |
| github-downloader-registry-0.4.1-windows-amd64.exe | `ff785cb802befa5b80f7bc66d885d790a54ea53b3e614a68b45fad4e6ce57bc5` |
| github-downloader-registry-0.4.1-darwin-universal | `413760887e49a0d50b0bd116e064250c161c2a3b89d6c6bc34398fa2716be3bc` |
| github-downloader-registry-0.4.1-linux-amd64 | `021691135c4d20c8d6dafeca5b671e648bd25bec6c72db00947d365fe8265438` |

公开后匿名重取三份附件，核对对应构建产物、公开文件、版本锁三方摘要，schema_version 与 match_version 都为 1。Linux 无 Go、无主仓检出、断网的隔离目录先验摘要再执行。缺文件、错误摘要在执行前停止，错版本、平台、提交、协议在读取输入前停止。拒绝非法字段、符号链接、FIFO 和大小写冲突。内置样本重复生成 1573 字节相同清单。Windows 用正式工具重放 D1 全部 31 包，未联网，差异为空，35390 字节，SHA-256 为 `2ed84716d58f87a4f57ef3982ebbbe5aa076b8b90fd97ff8bc4d8042446d896c`。

## 固定输入的升级和回滚演练

使用 [testdata](../internal/catalog/testdata) 中单包及 facts.json。依次替换原始标签为 v2.0、v2.1、v2.1、v2.0，发行 ID 取 42420、42421、42421、42420，附件 ID 为发行 ID 加 10。观察时间为 2026-12-15 UTC 11:50 至 11:53，每分钟一次，构建时间为同日 UTC 12:00 至 12:03。每轮使用上一轮正式输出作输入。下表提交来自本地隔离的 SHA-256 Git 仓库，未向公开源提交模拟数据。

D1 Windows 工具 `0.4.0-d1.preview` 的 SHA-256 为 `7df3ad60b71266415e2de8a5611f48f60d6b92b436b06ffdc71fbecd32d43ccc`，D2 Windows 正式工具见上表。每轮两个工具的 resolve、build、validate 都成功，生成文件逐字节一致。源定义 master 始终为 `e923fe5f728b82e96eba52a863de9f3b161b645d527571f4e74eb3c1dad7be05`，package_hash 始终为 `fd158e947ed24e0969ee6d756a5a3cc850cd1a6b101b9e05780a5cc9ab5b5097`。

| 轮次 | 客户端实际显示 | 修订 | 模拟 catalog 提交 | display_hash | 文件 SHA-256 |
| --- | --- | --- | --- | --- | --- |
| 1 | v2.0 | 1 | `bcc029de4cd1dc8a9ba373bc65c4ebfcf4d0524ead57fe0a1992a5229549d9f7` | `762da103ee154829ab9ab04f90872be47d40338e73818442b8e0473a8c41d7c6` | `24906942cfddad72293e3d056dabd0488bb271b8c2df33f09668b041774f3cce` |
| 2 | v2.1 | 2 | `5e72e3d194cd9808e7abf671b02bf6d0ef66a8513b413a1f37740806eca260ae` | `75e1cff45a51ed6ccc7ff87f7a8f8552aa4ae4cf650b4a757b4ffa24aa5170b0` | `e38534a821b1bf4f5ec2e14d6368adc2d4d9b27bfc8f011ff090f8ddfb92f6b3` |
| 3 | v2.1 | 2 | `5e72e3d194cd9808e7abf671b02bf6d0ef66a8513b413a1f37740806eca260ae` | `75e1cff45a51ed6ccc7ff87f7a8f8552aa4ae4cf650b4a757b4ffa24aa5170b0` | `e38534a821b1bf4f5ec2e14d6368adc2d4d9b27bfc8f011ff090f8ddfb92f6b3` |
| 4 | v2.0 | 3 | `7269c2cdc74da67099fb14aa02123199f31f9ed1f0e87fde34c80f40445cb641` | `762da103ee154829ab9ab04f90872be47d40338e73818442b8e0473a8c41d7c6` | `5bbfc772fba2ba53d27ca3850917a3ed3efeb1ef096fa33ce96b9a16d2e45282` |

通过临时 Go 测试覆盖文件，将四份输出和模拟提交依次送到客户端预览、确认及刷新路径。逐次核对已保存字节、SHA、提交和展示标签，任务数始终为零。两版工具均拒绝 match_version=2 的清单，回退时不能继续发布。正常回退可读当前定义和快照，恢复旧内容使用更高修订。固定输入与线上源的提交、修订和哈希彼此独立。

## 公开测试源

[源仓库](https://github.com/lifei6671/github-downloader-registry) 的所有者 ID 为 3665700，仓库 ID 为 1500376503，catalog_id 为 `96893f84-8b64-4537-aec9-70cef06f4ec2`。两个快照均有 31 个包，30 个 ready，1 个 no_release。客户端与固定版本工具均以发布提交上的根文件为准。

| 事件 | master | catalog | 修订 | 字节 | SHA-256 |
| --- | --- | --- | --- | --- | --- |
| [手动初始化](https://github.com/lifei6671/github-downloader-registry/actions/runs/50050104854) | `2b7ecc3e032b46c770e2244df1913405ada205797e9fe813a027eaf10069715b` | [`2a6dcc7daeca22b00185d3ed86dca2a51099e83a1e5c54d6af9a7bff1e4119ed`](https://github.com/lifei6671/github-downloader-registry/blob/2a6dcc7daeca22b00185d3ed86dca2a51099e83a1e5c54d6af9a7bff1e4119ed/catalog.json) | 1 | 35390 | `c2bb67e02c02e927d7d55b016e0212f216e5500545f2033746e4db3917730fca` |
| [单包合入](https://github.com/lifei6671/github-downloader-registry/actions/runs/50051157274) | `ba74c01c8544dd116d6c750d8978705d18e11868580b0409d294d14c0a17c8ae` | [`7bec9fb2a87afef620f33b38274713b5fc0070ee7df9f380399c9dfbba5be69c`](https://github.com/lifei6671/github-downloader-registry/blob/7bec9fb2a87afef620f33b38274713b5fc0070ee7df9f380399c9dfbba5be69c/catalog.json) | 2 | 35415 | `356f0b203073a3e913ebc9f4aea67ab31af583b2a80a79d206e80f0c3e9b3e2d` |

1. [引导 PR #1](https://github.com/lifei6671/github-downloader-registry/pull/1) 批量引入工作流、锁和 31 个包，单包反馈按设计失败，独立复审后采用单人维护 PR 例外。合入后立即启用严格的 registry/validated 必需状态，再显式指定初始化提交。首次采集 92 次请求，无重试或身份冲突。匿名验收通过后删除 INIT_COMMIT，启用测试源刷新。
2. [PR #2](https://github.com/lifei6671/github-downloader-registry/pull/2) 的[第一次启动](https://github.com/lifei6671/github-downloader-registry/actions/runs/50050695080)被公开仓库的默认事件策略拦截。对照 [GitHub 说明](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target)，为本仓配置事件策略 35014，只允许使用中的五项事件。验证作业检出可信 base，只读候选单包的数据。状态作业只能写检查结果。
3. 候选 `e67f7df0ea496901ca11b6e9bca76b378366a112897f25c6dd6e8bbe74d7cd43` 的普通反馈成功，但[可信校验](https://github.com/lifei6671/github-downloader-registry/actions/runs/50050879173)拒绝错误 ID 212613050。更正为 212613049，候选 `7c357fb43d7f25ab6955421b4796ddc71e1dc296a4628039857ebfd3617b344b` [重新校验](https://github.com/lifei6671/github-downloader-registry/actions/runs/50051013303)通过。独立核对 cli/cli 正式版 v2.108.0 和两个 x64 附件后，最终只合并使用说明的一行变化。合并前、合并后发布完成前都读到修订 1。
4. 增量作业从初始化记录恢复，3 次请求，diff 只有 github:212613049 的定义变化。快进发布后匿名接口短暂仍指向完整的修订 1，响应声明 60 秒缓存。随后读到完整修订 2，与工作流实际发布哈希一致。读取按提交绑定，不保证发布瞬间所有缓存立刻切换。
5. [手动重跑](https://github.com/lifei6671/github-downloader-registry/actions/runs/50051394989)拒绝旧版检查点，恢复修订 2 后没有上游请求，文件摘要未变。stage 返回无变化，attest 和 publish 跳过。未重复产生提交。

## 可信轮转与恢复

真实制品列表曾按 17116685269、17116242377、17115862742 返回，实际最新记录在最后。旧版在两个快照相同的情况下可能恢复更早的进度。回归先复现错误选择，随后通过[维护 PR #3](https://github.com/lifei6671/github-downloader-registry/pull/3) 修复。该变更涉及三个维护文件，由普通单包校验拒绝，独立审核后使用[专用维护工作流](https://github.com/lifei6671/github-downloader-registry/actions/runs/50052055266)核对作者、同仓分支、master 和完整 head 后回报必需状态。

[维护变更后的发布检查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50052190284)使用 master `4206224287b3e333276c87c4e751c562c5cee3e4fbdd32d8d4ccab9b9d9fb4c3`，恢复最近的运行 50051394989、制品 17115862742。没有访问上游包，修订 2 和摘要保持不变。按运行号降序查 12 次以内的已完成运行，最多读 5 个状态包。旧快照、超期、取消、重复执行和来源不符的记录不得推进游标。失败候选的限流截止时间仍然有效。只允许已确认发布或确认无变化的状态提供进度。

源仓执行 `python -m unittest discover -s automation -v`，六项通过。覆盖延迟后的到期补查、缺件、错误摘要、错误平台、替换版本锁、工作流越界、符号链接、不完整 diff、过期 head 或 base、并发变更、推送被拒、响应丢失、丢失发布分支、伪造或乱序检查点和失败冷却。Schema 使用 Draft 2020-12 核对正式锁、源头及 31 份定义。恢复步骤见[维护手册](https://github.com/lifei6671/github-downloader-registry/tree/master/automation)。

## 公开目录与真实附件

在 Windows 上用项目内[实测入口](../internal/app/catalog_live_test.go)，设置 `GHD_CATALOG_LIVE=1`，清空 `GHD_CATALOG_FIXTURE`。两次测试各用新的临时数据库，不登录、不读取既有上游缓存。按包逐项对照解码后的定义和展示。请求拦截器限定仓库路径并拒绝 Authorization 和 Cookie。普通浏览不会按包拉取图标。

| 步骤 | 源请求 | 上游 API | 新任务 | 观察结果 |
| --- | --- | --- | --- | --- |
| 首次预览与确认 | 4 | 0 | 0 | 项目源修订 2，31 项，逐项一致 |
| 断网重启、重建、搜索及筛选 | 0 | 0 | 0 | 31 项不变，按名称、分类和各模板平台匹配 |
| 独立对照，同步后主动查询并确认 jq | 4 | 6 | 1 | 上游只允许 jqlang/jq，确认前零任务，移除源后继续下载 |

两次实测分别使用 `-covermode=count -coverpkg=./internal/assetmatch,./internal/catalog,./internal/github`。首次同步到离线重启的整段，ComparableTag、selectRelease、OfficialRelease、SelectGroup、MatchProfile、MatchSubscription、ParseFeatures 语句计数全部为零。主动查询对照中前六项均有调用。jq 的规则直接匹配，无须推导特征，另用 TestStructuredFeatures 验证 ParseFeatures 正对照覆盖率 83.7%。覆盖率只用于判断是否执行，不能衡量网络性能。

| 项目 | 真实结果 |
| --- | --- |
| 包与快照 | github:5101141，观察于 2026-12-17T12:14:29Z，package_hash `6164d8bdc40e2f982530145d260c6119fa6beea655eff2eb1aa90effdecdb600`，display_hash `463f3dcf5ca6968437bceb68df12170bf4daec82d3c002b83bd2a0c127e57d40` |
| 官方资源 | [jq-1.8.2](https://github.com/jqlang/jq/releases/tag/jq-1.8.2)，Release ID 342331441，Asset ID 453012752，jq-linux-amd64，2267912 字节 |
| 传输 | github.com 302 → release-assets.githubusercontent.com 200。已提交 65536 字节时中断，恢复后 302 → 206，代次不变，无第三方请求 |
| 最终结果 | Completed，官方 SHA-256 `b1c22172dd303f3be49e935aa56aa48a8b7a46e0bc838b4997d3bb451495870f` 与独立回读及成功历史一致。1 个应用、1 条历史，来源保留，未创建自动订阅。测试文件存入隔离目录，未运行或安装 |

复测时分别执行 `go test ./internal/app -run '^TestPublishedCatalogOffline$' -count=1 -v` 和 `go test ./internal/app -run '^TestPublishedCatalogTransfer$' -count=1 -v`。计数检查须加上面的覆盖参数和独立 `-coverprofile`，用 `go tool cover -func` 核对。未开启实测变量时用例会跳过。公开源及上游今后可有新修订，以上结果对应本次实测的提交。

## 定时刷新

下表时间均为北京时间，触发事件均为 GitHub 的 schedule，使用源仓 master 提交 c0ba682。首次主时段原计划为 12 月 17 日 20:47，实际晚约 5 小时 18 分钟。

| 实际创建时间 | 运行 | 检查点及结果 |
| --- | --- | --- |
| 2026-12-18 02:04:46 | [每日轮转](https://github.com/lifei6671/github-downloader-registry/actions/runs/50121534689) | 从 50062594431 恢复，运行锁定的 Linux CLI。31 包均未到期，上游请求为 0，修订 2 和文件摘要均未变 |
| 2026-12-18 03:59:13 | [补查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50144545988) | 从 50121534689 恢复，无到期包，跳过采集 |
| 2026-12-18 09:00:02 | [补查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50197327805) | 同一有效进度，无到期包，跳过采集 |

三次运行后匿名复核 refs/heads/catalog 仍为 7bec9fb。按该完整提交重新取件并用正式 CLI 校验，通过 31 包、35415 字节与修订 2 的 SHA-256 检查。真实定时记录覆盖未到期路径。实际联网采集见首次初始化及单包增量作业，到期切换由真实检查点配合可控时钟验证。

测试源主时段为 UTC 12:47。2026-12-17 首个时段过去半小时仍未出现 GitHub 调度记录。[GitHub 对 schedule 的说明](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule)指出运行可能延迟或丢弃。任务判断以真实运行事件为准。

[维护 PR #4](https://github.com/lifei6671/github-downloader-registry/pull/4) 经[维护审核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50062431207)保留原有 cron，并让小源在其他三小时时段只补查已到期项。如果昨天执行偏晚，今天准点时尚未满 24 小时，下一时段可以补齐。没有可信进度的小源仍在主时段重建。用运行 50052190284 的 31 条记录模拟时间，到期前一秒跳过，恰好到期时允许检查。[合入后的工作流](https://github.com/lifei6671/github-downloader-registry/actions/runs/50062594431)在 `c0ba682410e501494fdb61405e98d20ef2e9a92ca2fad238dbdc78b21fbc0d79` 上从上一次成功运行恢复，未重新查询上游，修订和摘要不变。
