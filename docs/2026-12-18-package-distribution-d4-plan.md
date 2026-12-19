# 软件源 D4 自动发现与投稿实施计划

创建于 2026-12-18。**已完成，30/30 项通过。** 依据[分发技术方案第 14 节](2026-12-15-package-distribution.md#14-分阶段实施及交付门禁)，接续 [D3 实施及验收](2026-12-18-package-distribution-d3-plan.md#records)和 [D2 发布基线](2026-12-17-package-distribution-d2-acceptance.md)。

D4 让维护者可以从一个公开仓库生成可供审核的单包文件，也可以定时发现候选。机器人只为符合条件的**新增软件**提出 PR。维护者能从审核页判断为什么选它、每版要下载哪个文件、实际匹配哪些附件、哪些平台没有覆盖。人工合并后沿用现有发布流程。

## 分工和顺序

| 工作段 | 负责仓库 | 交付结果 |
| --- | --- | --- |
| [01～04 基线与契约](#base) | 两仓 | 固定样本、策略、权限、工具输入输出 |
| [05～09 只读采集](#collect) | 主仓库 | 单仓和批量输入、搜索、配额、完整官方事实 |
| [10～14 规则与投稿预览](#rules) | 主仓库 | 确定目标、推导、历史回放、单包和差异报告 |
| [15～18 工具交接与试跑](#dry) | 主仓库交付，源仓库接入 | 新版锁、只读工作流、可信恢复、可选文案整理 |
| [19～22 投稿决策](#decisions) | 源仓库 | 历史对账、去重、人工决定、名额和只读试跑验收 |
| [23～26 受限投稿](#write) | 源仓库 | 独立校验、受保护环境、单包 PR、超时恢复 |
| [27～30 联合验收](#joint) | 两仓 | 拒绝和合并实测、离线消费、停用回退、交付记录 |

- **主仓库** [github-downloader](https://github.com/lifei6671/github-downloader) 在 [Registry CLI](../cmd/registry/main.go) 增加 `discover`。复用 [catalog](../internal/catalog)、[github](../internal/github)、[assetmatch](../internal/assetmatch) 及共享网络层。负责采集公开上游事实、生成和复核规则、构建独立二进制。CLI 最多写指定本地输出目录，无 Git 写入权限。
- **源仓库** [github-downloader-registry](https://github.com/lifei6671/github-downloader-registry) 管理搜索策略、调度、模型、状态、审核和写入。只使用校验过的主仓库二进制。自动化脚本不重新实现版本选择和附件匹配，不安装 Go，不检出主仓源码编译。
- **保持不变**。沿用 v1 协议、一个数字仓库 ID 对应一个包、`master` 审核和 `catalog` 分支根目录 `catalog.json` 分发方式。读者仍直接展示 `display`。不采集用户应用库，不增加桌面授权、后台发现、自动订阅、安装或下载。D5 的 `check`、健康检查、规则修复和签名不进入本阶段。
- **验收纪律**。前置编号均指已通过的任务。每项先填写[验收记录](#records)，再勾选并更新页首计数。失败保留复现条件，修复后复测。模拟、隔离联调和真实外部结果分列。D3 仅有开发分支验收记录，不能据此推定已合并或已发布。
- **启用顺序**。本地离线回放 → 本地只读采集 → 新工具正式锁定 → 受保护默认分支只读试跑 → 核对权限及人工处理 → 受限测试投稿 → 人工审核与发布验证。模型默认关闭。维护者可长期停留在只读模式。测试源写入、正式发布工具、配置 App 或保护规则、合并及开启定时写入分别按实际授权执行，本计划不授权对外变更。缺少实测条件时相应任务留空。

**2026-12-18 验收顺序调整。** 维护者明确允许以两次真实手动只读验收作为 D4-23～28 本轮限定测试的前置。仅限指定源仓和两条测试投稿，逐条保留人工决定。D4-22 于 12 月 19 日另行验收真实 schedule 事件。此例外不适用于长期定时写入。

前置关系约束验收顺序。等待正式工具或外部权限期间，源仓可以用受控预览制品、模拟 PR 历史和临时 Git 仓库开发及演练后续步骤。预览制品不得写入正式锁。只读试跑和授权测试投稿分别留存证据，完成测试不自动启用长期投稿。

<a id="base"></a>
## 01～04 基线与契约

- [x] **D4-01 固定两仓和发布样本**（两仓，无前置）

  从主仓 `115c48d`、源仓 `13d2bdf` 的 D3 成果核对实际实施分支、两仓默认分支及已发布目录。登记源仓数字 ID、源 UUID、两分支完整 SHA、修订、快照 SHA-256、工具锁与必需检查。保留可离线回放的 [D2 修订 2](https://github.com/lifei6671/github-downloader-registry/blob/7bec9fb2a87afef620f33b38274713b5fc0070ee7df9f380399c9dfbba5be69c/catalog.json) 和 D3 单包、维护目录、观察事实。另备未收录的四版完整样本、单版本、同名异 ID、改名、已拒绝、已合并未发布和社区待审样本。

  **验收**　原 v0.4.1 工具重放已支持的 validate、resolve、build、diff，固定清单 31 包及摘要与 D3-01 相同。重跑手工投稿、离线直显和定时轮转基线。记录本次实际输入与历史样本的差异。

- [x] **D4-02 确定 discover 的调用和交换契约**（主仓库，前置 01）

  按[工具约定](2026-12-15-package-distribution.md#102-registry-cli-的输入输出)定义本地生成、按策略批处理、固定样本离线回放和按指定单包复核四种用途。区分本地未查询 PR 历史的草稿与已完成投稿决策的候选。参数互斥、输入输出路径、覆盖行为、UTF-8、字节和条目上限、格式版本及错误分类写入工具说明，提供各一组输入和预期输出。

  | 产物 | 内容及用途 | 流向 |
  | --- | --- | --- |
  | 单包 JSON | 仅第 5.3 节允许的包定义，按规范路径生成 | 人工投稿或受限写入作业 |
  | 观察样本 | 数字身份、Release 与附件原始事实、分页完整性、获取时间、策略及样本指纹 | 离线重放和交叉核验 |
  | 候选报告 | 每仓状态、目标集合、命中差异、分类依据、缺口、预算和下一步 | 本地、运行摘要、审核页 |
  | 写入请求 | 新收录类型、源仓及上游 ID、基线、工具及策略摘要、单包摘要、样本指纹、运行标识 | 同一次可信运行，逐项复核 |
  | 恢复状态 | 搜索游标、待办与冷却，另存投稿对账进度 | 源仓短期 artifact，不能直接授权写入 |

  **验收**　结构化结果与诊断分离。正常无候选、单项延期、全局限流、参数错误、格式不兼容和产物不完整可区分。致命错误非零退出、禁止写入。离线缺数据时明确缺口且网络请求为零。非定义字段混入单包时拒绝。

- [x] **D4-03 固定策略、开关和预算**（源仓库，前置 01）

  新增受维护者审核的 `automation/policy.json`、对应 Schema、示例及校验。按[技术方案第 5.10 节](2026-12-15-package-distribution.md#510-定时发现与机器人投稿p1)管理主题轮换、排除 ID、主题到既有分类的映射、许可筛选、模型允许列表和预算。配置只引用凭据名。下表为起始值，实施时记录实际值与调整依据。

  | 项目 | 初始约束 |
  | --- | --- |
  | 搜索 | windows-app、macos-app、linux-app、android-app、ios-app、tauri、electron。热门、近 30 天新建、近期活跃轮换。500 Star 只用于同等条件排序 |
  | 分页与候选 | 每主题每轮至多 2 页，每页 100 项，全轮最多 12 页，至多处理 100 个去重候选 |
  | 采集 | 串行，每秒至多 1 次。按第 5.7 节先以每轮 500 次 REST、15 分钟、主额度预留 20% 为上界，编排、恢复、补查和重试计入。按实际限额缩减 |
  | 样本 | 当前正式版和最近 3 个同频道历史版，另加分界及精确例外。可选 GraphQL 从 25 仓、首屏 60 附件试测，另设点数和响应体上限 |
  | 投稿 | 初始 `dry_run=true`，每天按 UTC 新建至多 3 条，开放机器人 PR 至多 10 条，普通关闭冷却 30 天 |
  | 模型 | 初始禁用，每轮含重试最多 10 次，输入最多 4000 字符，中文简介最多 120 字。启用前指定费用上限和超时 |

  **验收**　测试缺失策略、未知键、重复 ID、非法分类、负值、超上限和配置变更。错误策略不能打开写入或模型。定时开关、写入开关和模型开关独立，关闭发现不影响发布。

- [x] **D4-04 建立信任边界和测试夹具**（两仓，前置 02、03）

  以[源仓审核说明](https://github.com/lifei6671/github-downloader-registry/blob/13d2bdf/automation/README.md)为基线。分别列出本地、只读发现、模型、候选复核、投稿、PR 校验、状态回报及发布作业能读取的输入和所需权限。明确流程只从受保护基线加载策略、工具和脚本。上游描述、README、PR 文本、模型结果和缓存均为数据。测试使用假凭据、可注入时钟、临时目录及受控官方响应。

  **验收**　保存权限对照表和正反样本。逐例标出 fork、非默认分支、旧运行、伪造来源、更换工具、未知事件、路径穿越与额外文件应在哪一步被拒绝。逐项核对采集、模型及验证作业的凭据清单，排除投稿私钥和发布凭据。运行时拒绝证据在 D4-22～26 补齐。

<a id="collect"></a>
## 05～09 只读采集

依据[候选发现约定](2026-12-15-package-distribution.md#58-候选发现与投稿草稿p1)。以下工作在主仓库完成，源仓库提供策略和样本。

- [x] **D4-05 实现受限的官方请求和计量**（前置 04）

  现有 [RegistryReader](../internal/network/registry.go) 只接受限定的 GET。为发现用途列出仓库、搜索、Release、附件、树及 README 的固定官方路径、允许参数、响应上限及只读认证范围。复用 NetworkService 和现有身份核验。将可选 GraphQL 固定只读查询隔离在维护端。禁止放开任意 URL、任意查询、桌面账号或第三方回退。

  **验收**　逐项核对请求计数、身份、重定向和超时。REST 主额度、搜索额度、GraphQL 点数分别记账，共享总时限。模拟匿名低额度、403、404、429、5xx、取消和重试。遵守 Retry-After、重置时间和轮询间隔，二级限流无提示时至少等待 60 秒后有界退避，长冷却保存后退出。不得靠切换身份继续采集。

- [x] **D4-06 统一单仓、名单和 Radar 输入**（前置 05）

  支持 `owner/repo`、公开 GitHub 仓库地址、批量名单和 GitHub Radar 导出的公开仓库列表。先以实际脱敏导出样本固定可接受列、编码、版本与错误行定位。只提取仓库定位，忽略外部提供的身份、下载地址及命令。按规范名称初筛，再向官方确认公开性、数字 ID 和规范路径。

  **验收**　同一仓库的大小写、重复行和旧名只产生一个候选。同名不同 ID、私有、伪造域名、含凭据的 URL 和非仓库路径不进入投稿。坏行可定位，无法识别的整份格式拒绝。显式指定归档、派生及许可待核实的项目可查看原因。

- [x] **D4-07 落实搜索、去重和排序**（前置 06）

  依次轮换主题、搜索组和页码，保留未处理位置，包括已取回但未处理的页内候选。先与默认分支定义、发布清单、排除名单、已知投稿对照，再筛选公开性、归档、派生、许可、正式版与安装附件。按平台缺口、样本完整性、活跃度和可验证程度排序，以稳定 ID 解决同分。已有包仅生成差异。

  **验收**　覆盖主题交叉、同页重复、低 Star 新项目、空集、漏页、排序变化、额度中断及第 101 个候选。两次续跑能轮到末尾主题。记录去重前后数、过滤原因、待补查及未覆盖范围。搜索缺失不得撤包或改写手工定义。

- [x] **D4-08 补齐可选批量预取和资料线索**（前置 07）

  先完成纯 REST 路径。启用 GraphQL 时仅使用固定查询和变量，分仓核对别名、缺失节点、部分错误和数字 ID。按成本、响应体和超时缩批。非限流缺口在预算内经官方 REST 补查。资料排在身份和附件后，图标优先平台资源、应用图标与根 logo，降低示例、测试和夜间构建目录优先级。截图只记录 README 内仓库相对图片路径、替代文字与依据。

  **验收**　关闭预取仍可完成。模拟部分错误、错误节点 ID、超时、超量和限流，已成功节点不重复请求。外站链接、内嵌资源、命令、绝对路径及越界路径均不跟随。无 README 或图片不阻塞规则推导，图片、Star 和采集时间不进入定义摘要。

- [x] **D4-09 固定完整的发行版和附件样本**（前置 08）

  复用 [Package.Samples](../internal/catalog/editor.go)、OfficialRelease 与[分界检查](../internal/catalog/boundaries.go)。按官方选择语义重新确定版本，用 REST 读取每个版本的完整附件分页。记录 Release ID、原始 tag、频道、附件 ID、原名、大小、上传状态、更新时间及可用的官方摘要。按仓库和 Release 共享样本。分页不全、读取期间附件变化及历史不足分别标记。

  **验收**　首屏第一个命中、第 61 个附件再次命中时识别歧义。缺页、上传中、同 tag 换附件、历史不足和预算用尽不能给出唯一结论。限额内可重新核验竞态，仍不完整则延期。多个模板不重复拉取同一份完整事实。

<a id="rules"></a>
## 10～14 规则与投稿预览

依据[模板推导与历史验证](2026-12-15-package-distribution.md#59-下载模板推导与历史验证)及[发行版订阅方案](2026-12-15-release-subscription-auto-download.md)。以下工作在主仓库完成。

- [x] **D4-10 建立独立的目标附件集合**（前置 09）

  人工模式接受用户明确选择的附件。自动模式先用 ParseFeatures 识别复合后缀、平台、架构、产品、安装格式及构建类型，再在每个版本内独立确认组内唯一的正式安装包。保留原始名称和 ID，分离源码、符号、调试、签名和校验文件。目标不能由待验证规则自己的命中结果倒推。

  **验收**　同仓 Editor 与 Viewer、安装与便携版、Darwin 与 Windows、x64 与 x86_64、arm64-v8a 与 armeabi-v7a、ARM 与 RISC-V、未知架构均有正反样本。打乱附件顺序结果不变。未注明架构不推定 universal，产品归属不明转人工。

- [x] **D4-11 推导可由 v1 表达的稳定模板**（前置 10）

  复用 [InferRules](../internal/assetmatch/inference.go)、Samples.Suggest 及 [MatchProfile](../internal/catalog/match.go)。按产品、系统、架构、格式、构建拆分稳定 profile，去掉可证实的版本变量，保留架构数字和区分产品的文件名片段。将实际导出规则送回公共匹配器。名称、平台标签和候选特征不能代替可执行的约束。

  **验收**　覆盖 `win` 误中 `darwin`、多后缀、同架构不同产品和命名冲突。无法无损表达的条件列入人工处理。禁止通过放宽约束、依赖首项或把 unique 改为 all 消除歧义。同仓独立版本策略不能塞入一个包，手动选择和现有订阅推导不退化。

- [x] **D4-12 逐版回放并给出准入结论**（前置 11）

  依真实 tag 选择规则组，对当前版、三个历史版和适用的分界两侧、精确例外分别计算目标、命中、多选（命中减目标）和漏选（目标减命中），逐一列出 ID、文件名及理由。跨版本改名确需分段时提出 release_rules 草稿并补采边界。固定版按锁定身份人工核验，不作为自动新增的捷径。

  **验收**　回放方案中的 v1.9、v2.0 产品改名和 v2.1 新增调试包，另补足第四版验证自动路径。缺任一必需样本、对应关系不明、边界重叠、零命中或多选漏选非空的模板不进入自动投稿。仅单版时明确“仅当前版验证”。未通过的平台单列，不隐去证据。

- [x] **D4-13 生成单包、差异和审核报告**（前置 12）

  复用[单包与目录校验](../internal/catalog/export.go)，按官方名称、合规原简介、已审核主题映射形成无模型结果。新包至少有一个完整验证的模板、分类唯一且属于源内分类、满足必填字段才可自动投稿。无可靠模板时允许维护者显式选择浏览型条目。已有包保留人工文案、分类、标签、版本策略和规则，仅显示变化。

  **验收**　将单包放入隔离的目标树，校验规范小写路径、ID 唯一、引用关系、版本、模板限制和最终含 display 的大小。沿用源仓 256 KiB 单包限制、1000 包、8 MiB 总量和 80% 预警。覆盖恰好上限及超一项或一字节。重复生成字节稳定，仅版本、Star、下载次数、截图或时间变化无新增投稿。

- [x] **D4-14 交付本地工具和离线复核样本**（前置 13）

  提供本地操作说明、正反样本和结构化错误说明。相同事实分别交给 D3 桌面作者端、discover 及现有 validate、resolve、build、diff。离线复核仅从指定输入读取样本，重新推导命中，不能信任传入的通过标记。记录相同输入下应当一致的字段及允许不同的运行标识。

  **验收**　验证新包可交给手工 PR，已有包只显示差异。逐项比较 Release、组、附件 ID 集合、包摘要及展示结果。断网、无桌面账号、无模型、无投稿 App 的条件下完成离线回放。原命令、手工规则编辑和本地导入仍可独立执行。

<a id="dry"></a>
## 15～18 工具交接与试跑准备

- [x] **D4-15 交付带 discover 的独立二进制并升级锁**（两仓，前置 14）

  当前[工具锁](https://github.com/lifei6671/github-downloader-registry/blob/13d2bdf/automation/tool-version.json)为 v0.4.1，现有命令不含 discover。先用隔离制品联调。依[工具交付约定](2026-12-15-package-distribution.md#103-工具构建版本锁与升级)从 mygo.json 确认实施时实际版本，按授权构建和发布 Windows AMD64、macOS Universal、Linux AMD64 独立附件及 SHA256SUMS。源仓通过维护 PR 审核版本锁，保持同一把锁服务发现、校验和发布。

  **验收**　各平台核对实际附件、SHA-256、构建提交、平台、版本、协议组合及 discover 行为。无 Go 环境下用新旧工具回放相同目录，解释差异。错误摘要、错平台、旧工具缺命令、缓存被替换和投稿自带锁均失败。只有预览制品时单列本地结果，不勾选正式交接。

- [x] **D4-16 建立默认只读的 discover.yml**（源仓库，前置 15）

  在受保护默认分支引入 `.github/workflows/discover.yml` 及维护脚本。限定源仓 ID、分支、事件、固定工作流和受审核策略。支持手动只读试跑，定时入口显式开启后每日 UTC 00:17（北京时间 08:17）触发。按源串行、不取消进行中的任务。固定 Action 完整提交，关闭凭据持久化。复用[验锁和取件](https://github.com/lifei6671/github-downloader-registry/blob/13d2bdf/automation/registry.py)，分离发现、可选整理、复核及写入。

  **验收**　冷启动只授予所需内容、PR 和运行记录读取权限，写入作业默认跳过。手动试跑不能用参数打开写入或指定任意地址、分支、脚本和模型。模拟延迟、漏跑、停用后重启、定时与手动重叠。发现失败不阻塞 `publish.yml`，不改 `CATALOG_ACTIVE` 及轮转检查点。

- [x] **D4-17 保存和恢复发现状态**（源仓库，前置 16）

  `discovery-state.json` 记录格式版本、源仓 ID、源 UUID、基线与目录修订、工具及策略摘要、运行序号与尝试、主题和分页位置、剩余候选、下一次评估、最后成功时间与全局冷却。只从同仓指定可信工作流、受保护默认分支、允许事件的已完成运行恢复。校验制品来源和时间，限制文件名、数量及解压后实际大小。初始按方案采用 14 天、状态 5 MiB、报告 1 MiB，超量优先舍弃可重建缓存。

  **验收**　首跑、过期、伪造、超限、取消、乱序重跑、策略变更及上传中断分别验证。仅有效成功检查点推进游标，可信失败记录中的更晚冷却仍生效。状态缺失时有界重建，未完成项保留，不把空报告当完成。日志、摘要和公开制品中无令牌、完整 README、本机路径或签名 URL。

- [x] **D4-18 接入可选简介与分类整理**（两仓，前置 13、16）

  按[可选 AI 约定](2026-12-15-package-distribution.md#512-ai-生成中文简介与分类可选)，源仓只对确定性筛选后的新候选调用允许的模型，先扣除调用和费用预算。仅传官方名称、简介、主题、截断后的 README 功能段和完整分类表，超量先缩正文再跳过。模型无工具和写权限。主仓工具只接收清洗后的 `description` 和 `category_id`，重新校验并生成最终定义。以 null 表示分类证据不足。

  **验收**　以受控响应验证一至两句、最多 120 字、已有分类或 null。拒绝重复键、附加字段、链接、命令、控制字符、未知分类和错误类型。人工字段优先，明确主题冲突转人工。按仓库 ID、输入及分类表摘要、模型、提示版本复用有效结果。注入指令、超时、限流、费用用尽及第 11 次调用均不越权。可回退原简介和唯一主题映射，标明中文待补，缺少必要依据时只报告。关闭或缺凭据时模型调用为零，完整投稿路径仍通。真实付费调用单独记载，不作为默认路径前提。

<a id="decisions"></a>
## 19～22 投稿决策与只读试跑验收

以下工作在源仓库完成。试跑要能说明每个候选为什么会被提交、跳过或延期，整个过程不申请写令牌。

- [x] **D4-19 建立真实 PR 历史与仓库 ID 的对应关系**（前置 17）

  按数字仓库 ID 维护投稿记录，包含 PR 编号、类型、作者身份、分支、base/head、路径、定义摘要、关闭时间、原因、维护者标签、UTC 创建时间和最后同步位置。正常运行增量拉取并重新核对今日和所有开放项。状态丢失时按页恢复。依据可信机器人身份、源仓、目标分支、实际变更和维护者决定判断，社区投稿同样按定义身份查重。

  **验收**　验证改名、同名异 ID、标题伪造、冒用分支前缀、社区 PR、已合并待发布、跨日关闭，以及旧状态晚到。丢弃全部缓存后能按真实历史恢复相同决定。无法读取变更、历史缺页或无预算时停写，只生成候选报告。

- [x] **D4-20 落实人工决定与重复投稿抑制**（前置 19）

  | 实时证据 | 决定 |
  | --- | --- |
  | 已在默认分支、已发布、已合并待发布 | 跳过新增。定义差异只供维护者查看 |
  | 有同包社区或机器人开放 PR，包括草稿 | 关联原 PR，不新建、不改写人工内容 |
  | 维护者关闭并标记 `rejected` | 立即暂停。长期拒绝和撤包 ID 通过维护 PR 进入排除表。拒绝标记和策略排除均解除后才可重评 |
  | 普通关闭 | 从实际关闭时间冷却 30 天。维护者提前重开时继续沿用原 PR |
  | 默认分支已撤包、发布尚未追上或身份冲突 | 暂停，提示检查撤包历史与排除表，禁止由搜索再次加回 |
  | 只有工作分支、PR 创建结果未知 | 进入 D4-26 恢复流程，不另建分支 |

  **验收**　逐行验证正反例，包含去掉一个拒绝条件但另一个仍存在、冷却截止前后、主动重开、名单变化和跨轮采集。候选消失再出现不能抹除拒绝。过期状态、模型和 Star 排名均不能推翻人工决定。

- [x] **D4-21 统一名额、串行写入和中断对账**（前置 19、20）

  为发现和将来的修复预留同一个串行投稿组及名额统计，不启动修复工作流。按真实机器人 PR 创建时间统计 UTC 当日新增，已关闭或合并也不退还当日名额，开放数另算。手动重跑、定时任务及恢复共用计数。昂贵采集和模型调用前检查余量，写入前逐项重查。对待确认的写请求先查清结果再继续。

  **验收**　覆盖日内第 3、4 条，开放第 10、11 条，跨 UTC 午夜、重复运行、并发到达及写入期间出现社区 PR。只读试跑只报告预计名额，不占真实配额。未完成对账、额度耗尽和身份不符时新建数为零。

- [x] **D4-22 完成默认分支只读试跑**（前置 18、21）

  在获得运行权限的测试源使用新锁，先手动试跑，再观察一次受控定时只读运行。分别记录无模型、带受控模型输出、无候选和部分失败。摘要按输入、去重、过滤、完整核验、待补查、人工处理、可投稿、延期及已投稿统计，列出逐项理由、下一游标、名额、API 用量和模型费用。对照两次运行之间的缓存和冷却。

  **验收**　核对运行 URL、受保护分支 SHA、真实触发事件、检查点和报告。确认没有获取 App 写令牌、推送分支、建 PR、改标签或调用发布。对比原有轮转作业日志，区分同期正常发布。复核 D4-19～21 的拒绝、超限、恢复和去重结果。常规情况下未通过本项不得开启测试投稿。本轮授权例外见文首。

<a id="write"></a>
## 23～26 受限投稿

依据[社区审核](2026-12-15-package-distribution.md#54-社区投稿与维护者审核)和[定时投稿](2026-12-15-package-distribution.md#510-定时发现与机器人投稿p1)。以下工作在源仓库完成，先完成写入前复核和收件端校验，再开放受限身份。

- [x] **D4-23 从可信基线重建拟提交内容**（前置 22）

  仅接收本次可信运行的受限数据，校验任务类型、运行 ID 与尝试、源仓和上游身份、工具和策略、基线、定义与样本摘要。重新取得当前 master、已发布清单及开放投稿。由校验过的同版 CLI 在隔离目录复核官方证据、重算路径、校验单包并模拟聚合。锁定最终候选字节及父提交，基线变化时废弃旧计划并重新评估。

  **验收**　只允许新增一个普通 `100644` 文件 `packages/<owner>/<repo>.json`，整棵树差异恰好一项。拒绝修改已有包、外部补丁、路径碰撞、符号链接、子模块、额外工作流、替换锁、跨运行产物、伪造通过标记及超限目录。拒绝路径中不取写令牌。

- [x] **D4-24 让必需检查独立复核机器人投稿**（源仓库负责，主仓库提供复核入口，前置 23）

  扩展现有 [validate.yml](https://github.com/lifei6671/github-downloader-registry/blob/13d2bdf/.github/workflows/validate.yml) 和基线校验脚本。以可信作者身份、目标仓库和分支识别机器人新增，身份与分支矛盾时拒绝降级。`pull_request_target` 仅用受保护基线脚本、锁和只读权限，固定 base/head 读取单包数据，不执行投稿代码。重新取得正式版和必要历史样本，重建目标并比对提交时证据。证据定位依赖可信运行及提交绑定，不采信可编辑的 PR 正文。

  **验收**　只在最新基线及当前 head 都一致时由独立回报作业写 `registry/validated`。替换附件、历史缺失、证据过期、基线前移、新推提交、普通反馈伪报成功均不得通过旧结果合并。测试证据过期后从当前基线重新采样、复核和审核的完整流程。社区手工投稿、浏览型包及维护 PR 仍走原审核路径，无需机器人或模型。

- [x] **D4-25 核验 App、分支保护和写入开关**（前置 24）

  经授权仅向测试源安装投稿 GitHub App。Contents 与 Pull requests 读写，App ID 用变量，私钥限受保护默认分支专用环境。投稿身份不带审核绕过、状态写入、工作流修改或发布授权。核查 master 需 PR、最新必需检查、人工审核及变更后重审，catalog 仅允许独立发布身份及 `registry/publication`。权限同时用安装范围、分支规则与写入步骤约束，不把路径限制假定成令牌能力。

  **验收**　记录脱敏安装范围、规则与允许事件。验证非目标仓、fork、非默认分支、模型和 PR 校验作业无法取得投稿凭据。用隔离测试及规则核验确认机器人不能直推保护分支、绕过校验、自批或合并。先保持只读，待维护者核对试跑结果并授权后才允许限定候选测试写入。

- [x] **D4-26 创建单包 PR 并实现幂等恢复**（前置 25）

  在串行区复查 D4-19～23 的决定和剩余预算。仅最终写入步骤取得短期安装令牌。由可信代码构造 `bot/discover/<数字ID>` 和单文件提交，按预期父提交推送。提交前后核对分支与目标身份。标题为“收录”加规范仓库名，正文列出官方链接、数字 ID、许可证、原简介与建议、分类依据、实际样本、每组目标和命中、遗漏与多选、未覆盖平台及风险。转义外部文本及提及，不拼接命令。

  **验收**　模拟取令牌失败、推送前后断线、PR 已建但响应超时、创建被拒、作业取消及运行重试。按源仓、head、base 查回真实 PR。仅确认没有 PR、分支归属、父提交和内容完全匹配且仍有名额时补建。分支冲突、关闭后遗留旧分支或人工改动转维护者，不强推、不覆盖、不自动删除。每个上游仓库至多一条待审投稿。

<a id="joint"></a>
## 27～30 联合验收和交付

- [x] **D4-27 真实测试源验证投稿与人工拒绝**（源仓库，前置 26）

  在授权范围内选一项未收录的真实公开候选，保持模型关闭，用受审策略和专用环境将本轮测试限定为该数字 ID、最多一条。记录投稿前 master、catalog 和名额。检查 App PR 的真实作者、单文件差异、必需检查是否自动启动并绑定正确 head。维护者查看实际匹配证据，按约定关闭测试 PR 并标记拒绝。随后重跑一次试跑，丢弃本地缓存再恢复一次。

  **验收**　两次均找回同一人工决定且不重新投稿。待审、拒绝、无效校验及失败重跑均不得将该定义写入已发布清单。核对凭据隔离和剩余额度。作业未启动时记录触发或权限问题，不能据此宣称负例通过。

- [x] **D4-28 真实测试源验证人工合并与一次有效发布**（两仓，前置 27）

  另选有收录价值、未被拒绝且四版证据完整的候选，复核余量后走一次 App 投稿、独立校验、人工审核与授权合并。跟踪 master push 触发的 [publish.yml](https://github.com/lifei6671/github-downloader-registry/blob/13d2bdf/.github/workflows/publish.yml)。记录 PR、检查与发布 URL，前后 master、catalog 提交、修订、包数、文件大小和摘要，单列同期上游变化。

  **验收**　合并前读者看不到候选。合并后只发布一次该有效变更，同一批事实重跑无新增修订。受控发布失败保留上一快照，恢复后无重复收录。新数据目录同步后逐字段核对展示，断网重启、搜索、筛选和多源对照的上游请求及本地版本、附件解析调用均为零。以作者复核和读者主动准备下载作正对照，已有订阅、任务及历史不变。

- [x] **D4-29 验证停用、故障隔离和回退**（两仓，前置 28）

  先关写入并检查正在执行的作业和已发出的请求，核清远端分支与 PR，再分别停用模型、定时发现和 App 访问。保留人工审核上下文。对状态过期、全局冷却、策略错误、新工具不兼容和制品缺失逐项演练。退锁前先验旧工具能读取当前定义和目录，经维护 PR 回退。不兼容时保留上次发布并修复工具。错误收录通过人工更正或撤包 PR 和排除表处理。

  **验收**　停用后没有新写入，社区投稿、D3 本地制作、既有定时轮转、离线浏览与官方核验仍可用。更正通过更高修订发布，不重置历史。重新开启从只读对账开始，拒绝决定、当日名额和冷却均保留。记录隔离演练与真实环境各自的开关终态。

- [x] **D4-30 完成工程检查和交付复核**（两仓，前置 29）

  主仓按[研发计划](2026-12-11-development-plan.md)执行 gofmt、受影响包测试、`go vet ./...`、`go test ./...` 和支持环境的 `go test -race ./internal/... ./cmd/registry`。构建桌面、下载 CLI、Registry CLI，核对全部目标平台工具实物。源仓执行 `python3 -m unittest discover -s automation`、策略及 Schema 正反例、无 Go 互验、工作流权限和状态恢复测试。复查两仓差异、固定常量、日志脱敏、相对链接和操作说明。

  **验收**　把实际版本、锁摘要、平台、只读与写入运行记录、模型使用情况、拒绝与合并证据、回退结论及启用状态写入验收记录。同步主仓技术方案、工具说明和源仓维护、投稿及故障处理文档。对照第 13 节逐行核销下表。未授权的外部步骤、未运行平台和未验证功能单列，不能用本地模拟或旧阶段结果代签。长期定时写入由维护者另行决定。

### 验收覆盖对照

| 场景 | 任务 | 关键判定 |
| --- | --- | --- |
| 搜索漏页、排名下降、人工字段冲突 | 06～08、13、18 | 不删除、不改写，覆盖缺口可见 |
| GraphQL 部分失败、分页不全、第 61 个附件 | 05、08、09、12 | 部分错误隔离，缺页不判唯一 |
| 多产品、平台混淆、调试包、乱序、跨版改名 | 10～14 | 逐版精确比较 ID 集合，保留未覆盖项 |
| 单版、无发行版、浏览条目、仅观察信息变化 | 09、12～14、24 | 不自动投稿，不破坏手动流程 |
| 轮转中断、缓存失效、并发和当日名额 | 16、17、19～22、26 | 可续跑，缺证据不写入 |
| README 注入、模型越权、费用耗尽 | 04、18、22 | 只影响缺省文案或分类，下载规则不变 |
| 伪造产物、基线变化、越权修改、重复建 PR | 23～27 | 每个上游至多一条待审，重新核验当前 head |
| 人工拒绝、真实合并、发布中断、停止发现 | 27～30 | 拒绝可恢复，发布只发生有效变更，原路径可用 |

## 验收基线与实测记录

- D3 主仓 `115c48d2d6f82e2a7eb0c3bbb08f86f7f4c3aef5cb4a91bda56dc2253f5938aa` 经 [PR #6](https://github.com/lifei6671/github-downloader/pull/6) 合入 `09459287d1b017a8741416e0c54d27e9c23a0815f5319632bd54ac58c672586d`。源仓 `13d2bdf150e5164619feb98d519a31357732a0b0b3028c55a8ca58038574651d` 经 [PR #5](https://github.com/lifei6671/github-downloader-registry/pull/5) 合入 `f190a66c09e183ade40b612e12866047b89e9772d1904052336300776a16e27a`。
- 源仓 ID `1500376503`，目录 UUID `96893f84-8b64-4537-aec9-70cef06f4ec2`。初始 catalog 为 `7bec9fb2a87afef620f33b38274713b5fc0070ee7df9f380399c9dfbba5be69c`，修订 2，31 包，35415 字节，SHA-256 `356f0b203073a3e913ebc9f4aea67ab31af583b2a80a79d206e80f0c3e9b3e2d`。v0.4.1 Windows 工具 SHA-256 `ff785cb802befa5b80f7bc66d885d790a54ea53b3e614a68b45fad4e6ce57bc5`。
- 主仓 [PR #7](https://github.com/lifei6671/github-downloader/pull/7) 的 [Windows、macOS 检查](https://github.com/lifei6671/github-downloader/actions/runs/50215792631)通过后合入 `51993dda4c3e9b4c52982dcc388cdd8ec2c75c12af91d6ba8a9da3119b97e756`。本地只读采集 gum 和 glow，26 次请求，MIT，四版回放。两项初始候选不代表已投稿或批准。
- [发布运行](https://github.com/lifei6671/github-downloader/actions/runs/50217940314) 首轮 macOS 的 TestSubscriptionCrashRecovery 在 transaction、queued 子进程写出标志后正常退出。原标签重试通过该测试和竞态检查。另由 [PR #8](https://github.com/lifei6671/github-downloader/pull/8) 在测试中等待终止信号送达并修正重复关闭，Windows 本地 10 轮、竞态 2 轮、覆盖率构建及 [Windows、macOS CI](https://github.com/lifei6671/github-downloader/actions/runs/50219164856) 通过。`a0dbc55c541a585f7355d923426636058c085deff9b878251727677ccb27f45f` 与标签只有两个测试文件不同。
- 本地隔离验证用修订 2 与在线 glow，verify、resolve、build、diff 构建 32 包、43811 字节。只新增 `github:219616873` 及对应展示。未向测试源发布此模拟清单。
- [v0.4.2 正式版](https://github.com/lifei6671/github-downloader/releases/tag/v0.4.2) 于 2026-12-18 04:10:58 UTC 公开。19 项制品，schema_version 和 match_version 均为 1。三平台运行 version、离线 discover 和 replay、旧命令回放，三个实际附件均与 CI 及 SHA256SUMS 相符。Windows AMD64 `1a39f6cf8624aed27e545809e20429401519ec10721d41e1616f0a78539dac64`，macOS Universal `044558a1ad2b24b3093a302125e5cc45fdaa462d67615b9b14bbae24130c8c04`，Linux AMD64 `70c08f3ae31e6ef280025ba98b696648d5f5822e9dd2c56de0398600a5445fb3`。
- [源仓 #6](https://github.com/lifei6671/github-downloader-registry/pull/6) 单独升级工具锁。[维护审核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50222894619)绑定 94f3810，合入 `052ae7b5c71ffcb78f8e509593a58924cd3831d6c37ffc900709f9c377ac693c`。锁文件 SHA-256 `d993351cd46bc68f5c3fce975a9ae1921f78a93d5a79787ce8871f5cd6960138`。
- [源仓 #7](https://github.com/lifei6671/github-downloader-registry/pull/7) 通过[维护复核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50223188205)后合入 `dfd57881e1e5926e3ed7f8623e325a92959f1b8263120a36cdfa84c008dab646`。策略摘要 `51ab016047b97899b244115d6ed57c60a18e8d5134e89de656532263aa8feb91`。指定两项测试候选，同时采集一页真实主题供验证轮转。临时增加 12 月 18 日 UTC 04:23 只读时段。
- [首次手动试跑](https://github.com/lifei6671/github-downloader-registry/actions/runs/50223262214)在上述 master 运行，29 项隔离测试、scan 和 review 成功，模型和 submit 跳过。检索 95 项，许可过滤 39，保留 56，游标 1。7 条历史 PR 对账完整，3 个名额，计量 71 次，冷却 0，模型调用和费用 0，投稿 0。下载复核报告 149578 字节、状态 30108 字节。gum 和 glow 各 16 个入选模板，每个四版目标与命中集合一致。同期 [工具锁合并](https://github.com/lifei6671/github-downloader-registry/actions/runs/50222975684)和[脚本合并](https://github.com/lifei6671/github-downloader-registry/actions/runs/50223255760)分别触发原有发布流程，均跳过 attest 和 publish，修订仍为 2。
- [补充审核 #8](https://github.com/lifei6671/github-downloader-registry/pull/8) 经[新 head 复核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50232126442) 合入 `59c161772e35270d5cd6e61dc4bbf5990e467d4a8e6d0ae721fec43ac397ba85`，新增模型限流即停及预留费用统计。UTC 04:23 长时间未触发，另加当天 UTC 05:43、06:23 只读时段。[第二次手动只读](https://github.com/lifei6671/github-downloader-registry/actions/runs/50232248065) 中 30 项测试通过，读取上一轮检查点，游标 1 → 2，队列 56 → 119。检索 97、重复 12、许可过滤 22、核验通过 2、对账 8 条、剩余名额 3。计量 66 次，冷却、模型费用、投稿均为 0。模型和投稿作业均跳过。两次手动结果均不能代替 schedule 事件。
- App 安装范围仅为测试源，Contents 和 Pull requests 读写、Metadata 只读，Webhook 关闭。discovery-submission 仅允许 master。master 要求 PR、最新 registry/validated、维护者审核及新推重审。catalog 禁强推和删除，要求 GitHub Actions 独立回报 registry/publication。GitHub 拒绝把内置 Actions 添加为新增更新限制规则的绕过主体（422），未修改现有规则。专用投稿 App 无绕过、工作流及状态写权限。
- [测试策略 #9](https://github.com/lifei6671/github-downloader-registry/pull/9) 经[维护审核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50245604454)合入 `841b6a97534d13679fa0aeacdb5d2e0c86acc56c7f3200ad31fe4016a76a7eb9`，移除临时时段，定时发现关闭。投稿前 catalog 为 7bec9fb，开放 PR 和机器人分支均为 0。App 的公开指纹已与下载件比对，通过安装接口确认仅 Contents 和 Pull requests 写、Metadata 读。密钥只存入限 master 的专用环境，使用隔离用例和远端规则验证禁止直推与越权，不对受保护分支发起破坏性探测。
- [首次提交尝试](https://github.com/lifei6671/github-downloader-registry/actions/runs/50246737028) 在写入前因 REST 前缀列表响应 X-Poll-Interval 300 暂停。核对无分支和 PR 后，[维护修复 #10](https://github.com/lifei6671/github-downloader-registry/pull/10) 改为精确查询远端引用，保留配额、证据和分支所有权检查。主线 `4ae324b002c14ab221a4e2e456f0a8a8f160e0e3a29968d58b33c01f76dbc680` 上重新采样。
- [gum 投稿运行](https://github.com/lifei6671/github-downloader-registry/actions/runs/50247491704) 只选 502193049，提交前 3 个名额，模型调用 0。[PR #11](https://github.com/lifei6671/github-downloader-registry/pull/11) 由专用 Bot 创建，[独立必需检查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50247892487) 绑定 `cde820d30f3ab495bf3aa0c90f1583bd1751c8c4dcf7563e76cfec335a053657` 成功。实际 Git 树仅新增普通文件 packages/charmbracelet/gum.json，定义摘要 `0dab9c34140e6336e9d3603596e9dc4b46fadb1f23dd3b95a7aa7b7831c04f68`，未进入修订 2，任务结束后关写。
- 维护者拒绝 gum 后，源仓所有者标记 rejected 并关闭。[远端只读复查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50248153526) 计量 37 次，本地空缓存读取 11 条 PR、26 次请求，均找回拒绝，剩余名额 2，未再投稿。
- [glow 投稿](https://github.com/lifei6671/github-downloader-registry/actions/runs/50248380140) 只选 219616873，计量 47 次，模型调用 0，提交前可用 2 个名额。[PR #12](https://github.com/lifei6671/github-downloader-registry/pull/12) 仅新增普通文件 packages/charmbracelet/glow.json，SHA-256 `2591bbeecca8eef8d3e01ac567c6e076ceb861f648e2dbafadf654b4a50b6586`。MIT，16 个模板匹配 v3.1.0、v3.0.0、v2.1.2、v2.1.1，覆盖 macOS、Linux 和 FreeBSD，未覆盖 Windows。[草稿检查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50248729636)及[转待审后检查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50248897022)通过，维护者对 `23ea4151be180a267eabf41de7f1750a89c5ee5e392e101c7afba9eee0082837` 明确批准，GitHub 审核记录绑定同一提交。源仓 master 从 `4ae324b` 合入 `4c5967a8a6e38a49f5908685e4cdaf4a710e680b2e2af76e1ab4d98368d5f2f2`。
- [合并触发发布](https://github.com/lifei6671/github-downloader-registry/actions/runs/50249209783)在 resolve 阶段报告 OAuth request failed or result unknown，未产生冷却制品，远端仍为修订 2。日志无法区分具体传输原因。按恢复流程在同一 master [新建运行](https://github.com/lifei6671/github-downloader-registry/actions/runs/50249419446)，关闭初始化，3 次请求后只发布一个提交 [aa69464b2cdf1d3315e8ee74610788a495e5ded653c536d2ab98d7959a901f49](https://github.com/lifei6671/github-downloader-registry/commit/aa69464b2cdf1d3315e8ee74610788a495e5ded653c536d2ab98d7959a901f49)。修订 3，32 包，43811 字节，SHA-256 `b351aef6225062181da5b489beb812ff4d0e2c5a0825a83e24deb2043395fa64`。相对 7bec9fb 仅新增 github:219616873 的定义与展示，无其他上游变化或删除。[同基线重跑](https://github.com/lifei6671/github-downloader-registry/actions/runs/50249630999)解析请求 0，字节一致，跳过 attest 和 publish。独立临时 Git 远端注入两次 push 失败，旧快照保留，恢复并重复执行仅增加一个提交。
- Windows 新目录读取真实修订 3，4 次源请求，32 份定义和展示逐字段相同，上游请求和新任务均为 0。断网重启 32 项、请求 0。搜索、筛选、多源隔离及 20 源 1000 包测试中 ComparableTag、selectRelease、OfficialRelease、SelectGroup、MatchProfile、MatchSubscription、ParseFeatures 均未执行。作者复核和主动下载对照组七项均执行，jq-1.8.2 经官方 302、CDN 200 和 206 从 65536 字节恢复，2267912 字节校验成功。订阅、任务、历史隔离及修订回退测试通过。
- 写入关闭后，[手动只读对账](https://github.com/lifei6671/github-downloader-registry/actions/runs/50249638357)读取修订 3，12 条历史完整，27 次请求，glow 已收录，名额剩 1，冷却 0，模型与提交作业跳过。独立空缓存重建计 29 次请求，gum 为 rejected、glow 为已合并，两条已用名额未返还。两条 bot/discover 分支保留原 head，均无开放 PR。停止定时发现和模型，核清在途作业后暂停 App 安装，删除环境内的投稿密钥和仓库临时测试 ID，保留审核记录与正常发布开关。
- 退锁只在临时副本演练。以 f190a66 取回 v0.4.1 锁，校验两个 Windows 工具各自摘要、版本及提交，空 PATH 下读取相同 32 个定义和修订 3，validate 和 diff 一致。旧工具不提供 discover，公开源保留 v0.4.2。无 Go 环境互验通过三组投稿、15 个反例及桌面交接样本。过期状态、全局冷却、策略错误、工具不兼容、制品缺失和发布中断均用隔离输入验证，未向公开源注入错误包或降级工具。
- [恢复只读策略 #13](https://github.com/lifei6671/github-downloader-registry/pull/13)仅修改 automation/policy.json。单包入口拒绝维护文件，[维护审核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50250165476)绑定 `34f754b` 通过，合入 `0a2dddd3d97a10616553ce2358175f317938806d7715689cad8af1219993fe3f`。策略 SHA-256 `ee7aae669c4a9e5aad2285c7b6750b7f1afcbac3d6247f378e6cb69d55bc76e0`。dry_run 为 true，test_ids 为空，DISCOVERY_WRITE 和 DISCOVERY_ACTIVE 均为 false，AI 关闭，CATALOG_ACTIVE 为 true。无开放 PR。[原发布流程](https://github.com/lifei6671/github-downloader-registry/actions/runs/50250344427)成功，仍为 aa69464、修订 3。临时副本从修订 3 演练撤包，工具仅报告移除 github:219616873，生成修订 4、31 包，未推送。
- 工程复核以主仓 838e44a、源仓 0a2dddd 为基线。Windows x64 的 gofmt、go vet ./...、go test ./...、go test -race ./internal/... ./cmd/registry、桌面及两个 CLI 构建通过。发布工具平台与摘要见上文。源仓 python -m unittest discover -s automation 共 31 项通过，actionlint 通过。核对第 13 节对应场景、状态和工作流权限，检查变更范围、常量、脱敏、工具说明、投稿与故障手册及 102 个相对链接。D5 健康检查、自动修复和签名不在本轮范围。

### 定时只读验收

**派发延迟与作业跳过。** 两份工作流都已启用，仓库事件策略允许 schedule。发现工作流在 12 月 18 日 UTC 04:15 才合入 master，当天的常规 00:17 时段已过。先前三个临时时段在预定时点均存在，但短期内没有运行记录。同仓[正常发布 50121534689](https://github.com/lifei6671/github-downloader-registry/actions/runs/50121534689)的日志记录 `47 12 * * *`，GitHub 在 12 月 17 日 18:04:46 才创建该运行，较计划时间晚 5 小时 17 分 46 秒。[GitHub 说明](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule)指出定时事件可能延迟或被丢弃。旧运行未记录具体 cron，不能倒推出每个缺失时点的内部原因。开关在作业级求值，关闭后迟到的事件即使派发，也不会完成只读检查。

[源仓 #18](https://github.com/lifei6671/github-downloader-registry/pull/18) 合入受保护 master `efb25030c92623904ee27dfd69d7cf1e7e780ab8616ea0df0a19115f642cd13b`，临时只读时段绑定该提交。以下均为 2026-12-18 UTC 的真实 `schedule`、首次尝试。沿用主仓 `22878cf` 发布的 v0.4.3，锁文件 SHA-256 `eb2680e3a8fa4301603fa44ce1cf9947fd60d6783961ad32acb4d83e7bb53911`。合并触发的正常发布 [50303078990](https://github.com/lifei6671/github-downloader-registry/actions/runs/50303078990) 仅更新 Neovim nightly 展示，32 个定义未变，修订 3 升至 4，目录 `c2d7be82e879bc8fc0f7d1a7ac675c858670162d55e35d6489d0220e53025448`。

截至 UTC 07:43，早期三个临时时段尚无派发记录。延长观察后，手动只读 [50291992469](https://github.com/lifei6671/github-downloader-registry/actions/runs/50291992469) 的游标 12、队列 708、已评估 1 项被后续定时检查接续。三轮缓存条目及全局冷却均为 0，已评估记录逐轮保留。表中摘要依次为报告、状态的 SHA-256。

| 运行 | 检索、过滤与核验 | 恢复与用量 | 摘要 |
| --- | --- | --- | --- |
| 18:13:53 [50358099875](https://github.com/lifei6671/github-downloader-registry/actions/runs/50358099875) | 检索 1188，重复 161，许可过滤 374，本批 100，人工 1，待处理 99，核验 1 | 游标 24，队列 1360，已评估 2，API 72 | `5bfecee84a75106ac8870e9c938ba16cd6bbaa2987d6b981928208e2fd15919c`、`31e861ef31814646ace67be1114ed285204c6fe88d50edd1a955653138f867b2` |
| 22:14:58 [50399667298](https://github.com/lifei6671/github-downloader-registry/actions/runs/50399667298) | 检索 95，重复 22，许可过滤 14，本批 100，人工 1，待处理 99，核验 1 | 游标 25，队列 1418，已评估 3，API 61 | `095a3f26aeba00df787dd88fb63252ca1f56ba5413f34d5e2e6b7e3130b7c706`、`b27b42c1e26cfd7cb6a43a9a507bb55a7869da158cedaa97418f032000109bcb` |

两轮各产生 1 份可复核建议，完整对账 18 条 PR，#11 保持拒绝、#12 保持合并，剩余 1 个名额。scan、review 成功，model、submit 跳过，模型调用、费用和投稿均为 0。比对观察前后 PR、标签和远端引用，只有维护 #18 的合并及其正常目录发布发生变化。同期普通轮转 [50354417695](https://github.com/lifei6671/github-downloader-registry/actions/runs/50354417695)、[50378020230](https://github.com/lifei6671/github-downloader-registry/actions/runs/50378020230) 与次日 [50421416946](https://github.com/lifei6671/github-downloader-registry/actions/runs/50421416946) 均为独立事件，未再变更目录。

本机监测进程中断，未按预定的首次成功或四小时上限关停。12 月 18 日 UTC 13:16 开启，19 日 01:19 复核并关闭，窗口约 12 小时。已关闭 DISCOVERY_ACTIVE、HEALTH_ACTIVE，移除 READ_ONLY_OBSERVATION，回读确认。DISCOVERY_WRITE 保持 false，未恢复投稿凭据，CATALOG_ACTIVE 保持 true。

[源仓 #19](https://github.com/lifei6671/github-downloader-registry/pull/19) 经[维护审核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50425196536)合入 `6e0c1a5`。恢复常规 cron，运行标题显示原始时段和运行序号。新的[单次只读开关](https://github.com/lifei6671/github-downloader-registry/blob/6e0c1a5/automation/health.md#schedule)绑定完整 master SHA 和工作流序号，不依赖本机轮询关停。该开关通过 41 项表达式用例覆盖，未在 GitHub 另开新一轮单次授权。源仓 47 项测试与 actionlint 通过。合并后的[正常发布](https://github.com/lifei6671/github-downloader-registry/actions/runs/50425314678)未增加修订，[发现](https://github.com/lifei6671/github-downloader-registry/actions/runs/50425334865)和[健康检查](https://github.com/lifei6671/github-downloader-registry/actions/runs/50425431148)手动回归均通过，单独记录，不计入上述定时结果。

12 月 19 日 UTC 01:27:33 的[迟到事件](https://github.com/lifei6671/github-downloader-registry/actions/runs/50425334410)在已删除临时 cron 的 `6e0c1a5` 上仍带有 `3-53/10 * * * *`。运行序号 8，作业跳过。另有[健康事件](https://github.com/lifei6671/github-downloader-registry/actions/runs/50425019914)在停用后跳过。说明旧时段可能在更新工作流后才送达，不能用当时的 master 文件倒推所有历史触发时段。

<a id="records"></a>
## 验收记录

每项完成后追加一行。跨仓交接记录两端完整提交、协议、工具版本和 SHA-256。外部运行需保留可复查链接、关键计数和脱敏摘要，避免证据只存于短期 artifact。单独记录试跑、真实投稿和最终开关状态。没有执行的数据留空。

| 日期 | 任务编号 | 两仓提交及工具 | 环境与输入 | 预期与实际 | 测试或运行证据 | 结论及未完成项 |
| --- | --- | --- | --- | --- | --- | --- |
| 2026-12-18 | D4-01 | 见验收基线 | Windows x64 | 重验 v0.4.1 摘要和 revision 2，31 包 35415 字节。TestRotate、TestAuthorRoundTrip、TestPublishedCatalogOffline 以及源仓 examples/check.py 3 正 15 反通过。四版及历史样本见 discovery.json、discovery-review.json | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-02 | 见验收基线 | Windows x64 | cmd/registry/README.md 约定四种模式，TestDiscoveryInputs、TestDiscoveryProof 验证互斥参数、结构与离线零请求 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-03 | 见验收基线 | Windows x64 | 源仓 automation/test_policy.py 验证默认值、关闭写入、分类、预算和非法 JSON。源仓根目录执行 7 项通过 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-04 | 见验收基线 | Windows x64 | 源仓 automation/discovery.md 权限和负例对照，examples/discovery-review.json 模拟身份及审核状态。实际权限验证另记 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-05 | 见验收基线 | Windows x64 | TestDiscoveryURL、TestDiscoveryInputs、TestRotate 验证固定路径、GraphQL 只读、429 冷却与计量。真实 inspect 两仓共 15 次请求 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-06 | 见验收基线 | Windows x64 | 核对 github-radar 1844c19 的 internal/api/repos.go 和 collection.go。TestDiscoveryInputs 回放脱敏 items/fullName/htmlUrl，凭据 URL、重复键和 101 条均被拒绝 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-07 | 见验收基线 | Windows x64 | 源仓 Candidates.test_pages 固定 101 个候选，12 页跨主题、每标签至多两页，101 项保留 100 项入批，空页和中断不抹除待办。真实轮转另验 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-08 | 见验收基线 | Windows x64 | TestDiscoveryInputs 模拟 GraphQL 部分错误，成功节点复用、其余 REST 补查。真实 glow 关闭 GraphQL 后采集成功。TestDiscoveryInterrupted 拒绝越界路径 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-09 | 见验收基线 | Windows x64 | TestLivePagination、TestDiscoveryBoundary、TestDiscoveryInterrupted 区分缺页、上传中、第 61 个附件、真实历史不足与中途断线。匿名预留触发时 gum 和 glow 返回 deferred | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-10 | 见验收基线 | Windows x64 | TestDiscoveryProof 使用四版双产品、调试包和乱序。TestStructuredFeatures、TestRealReleaseSets 与全量 assetmatch 测试通过。APK 无 Android 标记时转人工 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-11 | 见验收基线 | Windows x64 | TestDiscoveryBoundary 验证同组重复不推导，另一个产品仍可用。TestDiscoveryProof 确认输出只有两个独立模板，实际集合逐版相同 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-12 | 见验收基线 | Windows x64 | TestDiscoveryProof 跨版改名回放 4 个正式版、8 条记录，旧命名命中 previous 分组。单版和缺页分别转人工与延期，TestBoundaryNeighbours 通过 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-13 | 见验收基线 | Windows x64 | 隔离目录合并 31 包旧源与新单包，validate、resolve、build、diff 仅单包及对应 display 变化。32 包 36862 字节，最终 SHA-256 7b78319d792db6ea00181535583dca5e8e78f5aa45798bc03a59b341c4cf7218。Capacity 与 PublishBoundaries 通过 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-14 | 见验收基线 | Windows x64 | TestDiscoverReplay、TestCommands 和 D3 作者回归通过。空 PATH 两次离线生成一致，单包摘要 898c1f8ce8fad5e96c1c53b442cb9bf7ad08c11628c42648a85aa4d14cb3787e | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-15 | 见验收基线 | Windows x64 | 三平台 v0.4.2 工具独立交接。空 PATH 的 examples/check.py 3 正 15 反，原目录与 v0.4.1 结果一致。仅新工具有 discover。源仓 test_tool_gate 和 test_pr 覆盖损坏、错平台和替换锁。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-16 | 见验收基线 | Windows x64 | 源仓 #7 在受保护 master 启用无参数只读入口，actionlint 通过。首次手动试跑无令牌作业，复用原锁。调度延迟及重叠通过检查点、串行组及独立发布运行核对。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-17 | 见验收基线 | Windows x64 | Checkpoints 验证首跑、取消、乱序、过期、伪造、超限、跨工作流冷却及策略变动，History.test_partial_resume 验证部分恢复。真实制品无凭据和完整 README。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-18 | 见验收基线 | Windows x64 | ModelTest、Approval.test_model_conflict 和 test_manual_dry_run 复核隔离建议、冲突、缓存、超时、限流、费用上限、无凭据和第 11 次调用。无真实付费推理。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-19 | 见验收基线 | Windows x64 | History 测试与首次手动试跑均通过。按实际文件、数字 ID、作者和维护者事件关联，重建七条真实 PR。缺页和未对账时停写。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-20 | 见验收基线 | Windows x64 | Candidates.test_history、History.test_rebuild、test_community_and_missing_evidence 验证重开、跨日、30 天界限、撤包、排除及拒绝。真实拒绝另见 D4-27。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-21 | 见验收基线 | Windows x64 | test_limits、test_reconcile、test_partial_resume 核对第 3/4 条、10/11 条、跨日和并发。只读报告剩余 3 条，新增 0。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-23 | 见验收基线 | Windows x64 | 两次只读运行分别独立构建 32 包临时目录，差异仅新增一个定义及 display。test_reject_before_write、test_pr、test_scope 覆盖路径、已有文件、外来锁、跨运行、样本和摘要篡改，测试无写令牌。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-24 | 见验收基线 | Windows x64 | test_bot_check_freshness、test_attestation 和 test_pr 核对基线与 head、来源、身份、证据过期与重采样、缺页和替换。独立状态回报复查实时 PR，真实 App PR 结果在 D4-27 单列。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-25 | 见验收基线 | Windows x64 | test_scope、test_bot_check_freshness 与真实安装、环境、规则查询一致。机器人不在绕过名单，master 需严格检查与推送后重审，catalog 要求独立 Actions 才能回报的状态。附加更新规则受限情况见实测记录。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-26 | 见验收基线 | Windows x64 | 真实 App 单文件草稿、基线和独立检查一致。31 项回归覆盖孤立分支、断线、旧分支、取消及重复投稿。补测无令牌时零写入，创建遭拒不重发。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-27 | 见验收基线 | Windows x64 | 维护者明确拒绝 #11，远端 labeled 与 closed 事件的 actor 均为源仓所有者。Actions 50248153526 只读回查及本地空缓存重读 11 条 PR 均找回 rejected，剩余 2 名额。仅一条已关闭 PR，catalog 仍为修订 2。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-28 | 见验收基线 | Windows x64 | #12 人工批准，修订 2 → 3，31 → 32 包。首次失败未污染目录，恢复后只发布 glow，重跑不变。真实同步、离线、解析计数和官方续传对照通过。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-29 | 见验收基线 | Windows x64 | App 暂停，环境移除测试密钥，源仓 #13 恢复只读。独立发布保持修订 3，冷启动找回两项决定和当日名额。临时退锁、撤包与故障演练通过。 | 见本行及实测记录 | 通过 |
| 2026-12-18 | D4-30 | 见验收基线 | Windows x64 | 工程检查、构建、工具交接、源仓 31 项测试、工作流检查及文档复核通过。D4-22 当时待验，后续证据见定时只读验收。 | 见本行及实测记录 | 通过 |
| 2026-12-19 | D4-22 | 22878cf / efb2503 / v0.4.3 | 受保护 master 只读定时检查 | 真实事件、两轮游标推进、历史决定、额度、模型与写入隔离均通过 | 50358099875、50399667298，见定时只读验收 | 通过 |
