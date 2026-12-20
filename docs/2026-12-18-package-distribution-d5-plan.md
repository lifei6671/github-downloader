# 软件源 D5 维护与信任实施计划

创建于 2026-12-18。**主线 32/32 项通过。** D5-17 已通过真实定时验收，详见[调度观察与开关终态](#调度观察与开关终态)。可选签名单独评审，尚未启用。依据[分发技术方案第 14 节](2026-12-15-package-distribution.md#14-分阶段实施及交付门禁)，承接 [D4 验收记录](2026-12-18-package-distribution-d4-plan.md#records)。

D5 要让维护者回答三个问题。哪些已发布软件的下载规则失效了？哪些故障有足够证据提交一个小范围修复？人工合并后，原来的下载目标是否真的恢复了？先交付能独立停用的只读检查，再接入修复建议和人工审核。发布者签名另行决定。

## 分工和交付顺序

| 工作段 | 主仓库 github-downloader | [元数据仓库 github-downloader-registry](https://github.com/lifei6671/github-downloader-registry) | 通过后可做什么 |
| --- | --- | --- | --- |
| [01～04 基线与契约](#base) | 固定输入、样本、输出及错误语义 | 确认权限、状态来源、现有工作流边界 | 两仓可以用相同样本独立开发 |
| [05～11 检查与报告](#check) | 实现 Registry CLI 的 check、调度、诊断与离线回放 | 提供已发布清单和报告消费样例 | 维护者可在本地只读检查 |
| [12～17 只读运行](#health) | 发布可锁定的三平台工具，提供轮转观测 | 验锁、恢复、手动及定时健康检查 | 可长期停留在只读状态 |
| [18～22 修复建议](#proposal) | 重建目标、限制规则差异、回放、独立复验 | 确认故障来源，准备审核材料 | 只生成建议，不开 PR |
| [23～27 受限投稿](#write) | 交付含修复复验能力的工具 | 共享额度、审批、受限写入与独立检查 | 经授权可提交单包草稿 |
| [28～32 联合验收](#joint) | 验证发布结果、离线消费与用户配置隔离 | 组织人工决定、复查、停用和回退 | 按实际证据交付，记录未验证项 |
| [S01～S04 可选签名](#signing) | 协议验证、信任确认及客户端回退 | 独立签名、密钥管理及发布 | 通过独立评审后才可启用 |

**实施顺序。** 编号约束验收依赖。本地回放、维护脚本和隔离测试可并行准备。D5-12 与 D5-13 可并行准备，先确认观测格式再冻结工具版本。检查与修复能力可同版交付，分版则每次都重新验锁和回放。只读验收无需配置投稿 App。定时触发未实测时继续独立开发，标明未验收项，不用手动结果替代。

**执行边界。** 计划不授予远端操作权限。提交推送、版本发布、工具锁变更、远端运行、App 与环境配置、真实投稿、审核决定、合并和长期启用按实际授权执行。D4 两条测试投稿已经结束，不沿用其写入授权。每次临时写入在本轮结束、异常或中止时立即关停并对账，不等待 D5-31。D4-22 已独立取得真实发现调度证据，D5 的健康检查与其分别取证，不互相代签。

**验收纪律。** 每完成一项，先在[验收记录](#records)填写可复查证据，再勾选任务并更新页首计数。部分通过、未获授权、等待真实样本或运行失败均留空，写明已核实范围和剩余条件。签名不计入主线分母。

<a id="base"></a>
## 01～04 固定基线与两仓契约

- [x] **D5-01 复核交付基线和读写开关**（两仓）

  从 D4 交付记录起步。主仓 `3938941`，源仓 `0a2dddd`，工具 v0.4.2，schema_version 与 match_version 均为 1。源仓 ID `1500376503`，catalog_id 为 `96893f84-8b64-4537-aec9-70cef06f4ec2`。本地已取回 catalog 提交 `aa69464`，修订 3、32 包、43811 字节，SHA-256 `b351aef6225062181da5b489beb812ff4d0e2c5a0825a83e24deb2043395fa64`。

  **验收**　实施时重新核对两仓默认分支、固定发布分支、清单和工具锁。列出与上述记录的差异。确认 D4 结束时的发现与写入关闭、App 暂停、正常发布独立开启等状态是否仍成立。留存一份只读回归输入，避免用历史包数限制后续合法更新。

- [x] **D5-02 划清数据流与权限**（两仓，前置 01）

  对照[健康检查设计](2026-12-15-package-distribution.md#57-软件源健康检查与增量维护p1)、[规则修复设计](2026-12-15-package-distribution.md#511-规则自动修复p1)和源仓 [维护说明](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/README.md)，明确每个作业的输入、身份、输出和停止条件。

  | 入口 | 允许的操作 | 隔离要求 |
  | --- | --- | --- |
  | publish.yml | 按审核后的 master 和上一目录增量解析、发布，提供可复用的只读观测 | 唯一更新 catalog 的流程，不等待检查报告 |
  | health-check.yml | 读取已发布目录、恢复检查状态、调用 check、上传报告 | 仅 contents 读和所需 actions 读，无 App、模型、写令牌与签名密钥 |
  | repair.yml 复核作业 | 读取可信故障索引，核对当前基线，重新采集并回放 | 默认只读，不能应用报告提供的脚本或补丁 |
  | repair.yml 投稿作业 | 从当前可信运行重建一份已存在的包文件，创建草稿 PR | 单独环境、受限 App，不能直推受保护分支、回报状态、批准或合并 |
  | validate.yml | 从可信基线独立复验 PR 的实际差异与当前证据 | 只读检查和状态回报分离，不执行 PR 代码 |

  **验收**　逐条画出数据来源和授权路径，验证诊断失败、停用和无凭据时，D2 发布、D3 制作与社区投稿、D4 手动发现及客户端读取仍有独立入口。健康检查不成为发布、订阅或普通 PR 的必需检查。

- [x] **D5-03 固定检查和修复的数据契约**（主仓定义，源仓消费，前置 02）

  在 [CLI 说明](../cmd/registry/README.md)约定 check 的到期批次、指定包重检和离线回放输入。区分清单原始字节摘要、定义摘要、展示摘要、规则摘要、官方附件事实指纹及诊断指纹。将维护用格式版本、检查器版本和工具构建提交与清单协议分开。修复建议和复验沿用同一二进制，具体命令形式随契约固定。

  **验收**　双方认可最小合法输入、正常空批次、部分完成、协议不支持、输入非法及写出失败的样例和退出规则。结构化摘要与诊断分流。状态、报告和候选均写指定临时目录，缺失或半写文件不能作为成功产物。v1 的 catalog.json、单包格式和旧命令保持兼容。

- [x] **D5-04 建立确定性样本和反例**（两仓，前置 03）

  主仓在 [catalog 测试样本](../internal/catalog/testdata)补充同一包多次观测、时间推进、分页、规则分界及官方响应。源仓保存输入摘要、预期计数、文件范围与工作流事件样本。使用受控时钟、测试服务器和临时 Git 仓库。公开上游实测与离线样本分开登记。

  **验收**　至少覆盖正常升级、同 tag 补发和替换、固定附件变化、浏览包、改名、平台停发、首次异常到恢复及首次异常到再次确认。复用技术方案第 5.9.3 节 Editor 例子，补足故障版之前三个同频道版本和精确例外，另留缺样本反例。相同输入在断网环境可稳定回放。

<a id="check"></a>
## 05～11 交付主仓只读检查与诊断

- [x] **D5-05 接入 check 和已发布名单校验**（主仓，前置 03、04）

  在 [Registry CLI](../cmd/registry/main.go)接入命令。校验源仓及所有者数字身份、固定 catalog 提交、根文件、catalog_id、修订、字节摘要及双版本。联网模式只接受受信任源配置和该清单中的 package_id。指定包先去重并限制数量。离线回放不具备投稿资格。

  自 v0.4.4 起，在线 check 和 repair 在工作流内用只读 GITHUB_TOKEN 核验固定源仓身份、catalog 引用及对应提交的清单，和上游检查共用请求预算及冷却。认证失败、重定向或限流时停止，不切换身份。未配置令牌的本地运行仍可匿名访问。桌面端读取软件源不携带登录凭据。

  **验收**　拒绝未知 ID、任意上游 URL、未发布的 master 新包、PR 文件、跨源输入、摘要冲突和不支持的版本。无效名单在上游请求前失败。合法空批次请求数为零。缺失发布分支时不改查 master，不发起初始化。

- [x] **D5-06 复用到期队列并核算总预算**（主仓，前置 05）

  复用 [轮转](../internal/catalog/rotation.go)和[请求控制](../internal/catalog/poll.go)。按 next_due_at 和稳定包 ID 排序，新包和变更包优先但给普通到期包保留位置。常规成功间隔至少 24 小时。人工指定可提前重检，仍受冷却、服务端轮询间隔和总预算约束。

  **验收**　以 0、1、100、101、150、151、1000 包回放，验证同一轮不重复、跨轮无饥饿、截止时保留未处理项。按下表验证最后一个允许请求和第一个被拒请求，分页、重试、304、状态恢复及工具取件的实际 API 请求均记账。

  | 起始上限 | 验收口径 |
  | --- | --- |
  | 每轮 150 包、500 次 REST、15 分钟 | CLI 最多 470 次、13 分钟，编排先预留 30 次和 2 分钟。实际剩余更低时缩批或停止 |
  | 串行、每秒至多一次 | 共享身份下按实际剩余额度再保留约 20% 主配额，不与发布重复消耗同一份余额 |
  | 目录 1000 包、8 MiB | 超限明确拒绝，不拆仓规避限制，不承诺每日扫完 |

- [x] **D5-07 统一官方访问与失败分类**（主仓，前置 06）

  复用 [RegistryReader](../internal/network/registry.go)、[官方版本选择](../internal/catalog/online.go)与现有共享网络层，仅对允许的官方 REST 路径做 HTTPS GET。核对公开性、规范仓库名和数字 ID，按现有频道、latest、pinned 语义选择。检查过程不下载附件，不读取桌面账号，不走第三方或 GraphQL。

  **验收**　同 ID 改名只提示调整路径，原路径换 ID 立即停止。区分无正式版、权限不明、403、404、429、5xx 和网络故障。遵守 Retry-After、X-RateLimit-Reset、X-Poll-Interval。无明确等待时间的二级限流至少冷却 60 秒，有限退避并加抖动。长冷却持久化后退出，不换令牌或通道继续请求。

- [x] **D5-08 逐页验证官方事实与缓存**（主仓，前置 07）

  仓库、Release 和附件列表分别保存验证器。缓存绑定数字仓库 ID、路径、查询参数、页码、API 表示及认证作用域。优先 ETag，其次 Last-Modified。完整读取附件 ID、名称、大小、状态、更新时间和可用官方摘要，检测跨页重复、页面变化和上传中条目。

  **验收**　Release 返回 304 仍单独验证附件列表。同 tag 新增、替换、删除均能识别。无对应完整缓存的 304 只在预算内补读。缺页、分页竞态或未上传完毕时不得断言健康、零命中或唯一命中。复测最后一页出现第二个候选和预算中途耗尽。

- [x] **D5-09 用公共解析器判定实际结果**（主仓，前置 08）

  沿用 [版本选择](../internal/catalog/selection.go)、[规则组及锁定条件](../internal/catalog/groups.go)、[profile 匹配](../internal/catalog/match.go)和 [assetmatch](../internal/assetmatch)。按当前定义和完整官方事实重算。定义、协议、匹配语义或检查器变化使旧结论失效。display 中的有限样例不能代表完整命中集合。

  **验收**　同样本与 resolve、作者预览和读者主动核验逐项对齐 Release、规则组、目标 ID 集合与原因。覆盖正式版、预发布、非规范标签、精确例外、区间边界和默认组。pinned 只检查原锁定对象，不能因新版出现而告警。无规则浏览包只检查适用的可用性。

- [x] **D5-10 定义问题生命周期和双次确认**（主仓，前置 09）

  以包、profile、规则组、问题类别和相关规则及资源事实生成稳定指纹。保留最近成功的目标依据、首次发现、最近实际确认、下次到期和恢复时间。区分“持续异常”和“可以提议修复”。

  | 观察 | 允许的状态变化 |
  | --- | --- |
  | 正常升级且目标仍正确 | 更新成功记录，原问题经完整复查后标为恢复 |
  | 曾稳定命中的动态规则出现零匹配、unique 多选或可证实漂移 | 首次记录，下一次独立到期检查完整确认同一故障才进入修复复核 |
  | 重复运行、提前手查、同一次发布观测重复导入 | 可以展示现状，不能累计为第二次到期确认 |
  | 缺页、冷却、身份不明、样本不足 | 留下未确认原因，不累计、不报恢复，不据此提交 |
  | 规则或相关目标实质变化 | 旧指纹失效，重新核验，不能继承旧故障次数 |
  | 无适用规则组、产品不明、固定资产变化、平台停发 | 交人工调查，不放宽条件或自动撤包 |

  **验收**　用可控时钟回放故障持续、重跑、限流、恢复、再发生及规则变更。无可信成功基准时只给诊断。相同问题不重复发通知或建 Issue，合并 PR 本身不能消除告警。

- [x] **D5-11 输出可核对的状态与报告**（主仓，前置 10）

  生成 `health-state.json`、`health-report.json` 与 `health-report.md`。按技术方案第 5.7.4 节保存源、包、时间、进度、冷却和最小缓存。报告按问题类别、包 ID 排序，列出修订、实际检查时间、最后成功时间、官方仓库和定义路径、Release、profile、适用组、真实文件名、证据缺口及建议动作。

  **验收**　总数按健康、异常、未确认、延期、未到期及本次未选范围互斥核算，已检查数和完整覆盖率另列分子分母。空批次、局部失败、全局冷却与旧修订均清楚可辨。起始限制为状态 5 MiB、每份报告 1 MiB、每包缓存 256 个附件事实。超限先舍弃可重建缓存或截短展示，保留进度和缺口标记。证据不全不能流向写入。报告不证明软件安全。

<a id="health"></a>
## 12～17 在源仓接入只读健康检查

- [x] **D5-12 交付检查工具并单独升级版本锁**（两仓，前置 11）

  按[工具交付约定](2026-12-15-package-distribution.md#103-工具构建版本锁与升级)由主仓构建 Windows AMD64、macOS Universal、Linux AMD64 独立工具。用下一获批版本交付，不覆盖 v0.4.2。源仓通过维护 PR 更新 [tool-version.json](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/tool-version.json)，新工作流另行审核。

  **验收**　三平台实物运行 version、check 离线样本和旧命令回归。对照构建提交、平台、双版本、SHA256SUMS 及实际文件摘要。源仓移除 Go 环境后仍可调用。缺件、错平台、摘要或版本不符立即失败，不使用 latest 或临时编译。记录旧工具能否读当前定义和清单。

- [x] **D5-13 共享发布观测，隔离进度写入**（两仓，前置 11）

  检查 [publish.py](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/publish.py) 的 rotation 产物。仅复用可信发布运行已成功发布或确认无变化、且与当前快照和包绑定一致的完整观测。显式关联观测来源、采集时间、页完整性、请求量及冷却。现有游标或展示样例不够时，由 CLI 输出最小只读观测，缺失或过期才补查。

  **验收**　同一有效观测只计一次，完整可用时对应上游请求为零。发布与诊断共用到期计划和配额，发布优先。并发或余额不确定时诊断推迟补查，不占用发布写锁。失败候选不提供成功进度，可信限流截止仍生效。诊断不能回写发布游标、发布输入或 catalog，关闭诊断不改变原轮转。

- [x] **D5-14 恢复可信检查点**（源仓，前置 03、13）

  复用 [D4 状态恢复经验](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/discovery_state.py)。检查进度仅从本源受保护 master 上指定 health-check 工作流已完成的可信运行恢复。核对事件、运行与尝试、工作流身份、提交、产物名、源及内部时间，按运行顺序防倒退。D5-13 的发布观测只作独立只读输入。

  **验收**　保留期初设 14 天。拒绝 fork、其他仓库或工作流、旧重跑覆盖、路径逃逸、额外文件、解压超限、未来时间和伪造源。首次、过期、损坏或取消时从上次有效状态或有限冷启动继续。新包与变更包重新排期，移除包清理，未变包复用合法事实。不得因状态缺失补造首次确认或清除已知冷却。

- [x] **D5-15 配置手动和定时入口**（源仓，前置 12～14）

  新增 `health-check.yml` 与受审策略。仅允许授权源仓默认分支的 workflow_dispatch 和显式启用的 schedule。手动输入仅接受有限已发布 ID 或到期批次。固定 Actions 完整提交、同源固定并发组、运行中不取消、15 分钟作业超时。小源每日一次，101～1000 包按每三小时一次规划，结合发布观测选择非整点时段。

  **验收**　检查默认关闭、越权仓库、非默认分支、错误事件、非法参数和并发触发。确认无写权限、私钥或模型凭据。Job Summary 与下载报告同源，展示覆盖、上次成功、下次到期、配额和延迟。未触发、跳过、取消和成功空批次可区分。手动恢复不追补所有错过时段。

- [x] **D5-16 真实手动只读验收**（源仓，前置 15）

  在授权测试源先选当前目录中的动态包和浏览包，若有固定包则一并核对，再执行到期批次和一次恢复。记录每次运行 URL、触发事件、master 与 catalog 提交、锁、报告、状态摘要和实际请求数。人工提前重检不伪造到期时间。

  **验收**　从空状态到有检查点可复查，区分发布复用、条件请求、实际补查和未检查项。核对检查前后分支、PR、标签和源清单，排除同期独立发布。没有真实类型样本时另列隔离验证。检查失败不影响原有发布。

- [x] **D5-17 验证真实调度及跨轮恢复**（源仓，前置 16）

  获得授权后短期启用受控只读调度。取得一次实际 schedule 运行，核对触发配置、恢复来源和实际覆盖。通过隔离样本补验长冷却、漏跑跨日、运行中目录更新、500 次预算耗尽和上传失败。

  **验收**　真实事件与手动入口使用同一锁，旧报告保留原修订，下一轮只处理到期和变更项。调度未触发时记录观察窗口、最后运行和开关终态并留空。不得以手动运行、模拟事件、D4 发现或普通发布代签。不为保活提交空改动。

<a id="proposal"></a>
## 18～22 从故障生成可复验的修复建议

- [x] **D5-18 选择可处理故障**（两仓，前置 10、11、14）

  修复入口只接受同源受保护 master 上指定健康检查成功运行、未过期且可验证的报告和状态。源仓按报告定位问题，主仓核对两次独立到期观测、最后成功目标及故障指纹。重读当前发布修订、源身份、默认分支目标包、工具锁和匹配语义，再查官方完整附件。

  **验收**　篡改报告、首次异常、重复观测、过期证据、已恢复、同路径换仓、定义与已发布包不一致、已合并待发布均无候选。运行期间基线变化则停止并排入复查。报告中的下载地址、文件路径、规则片段不能直接成为操作指令。

- [x] **D5-19 重建原目标并保留人工定义**（主仓，前置 18）

  复用 [D4 目标推导](../internal/catalog/discovery_rules.go)及历史对应能力，以最近成功版本的真实目标为基准，保持产品、系统、架构、格式及构建类型一致。仅为可证明一一对应的动态目标提议修复。优先稳定关键词和排除词，仅在真实命名分界需要时拆分版本区间。

  **验收**　验证 Editor 与 Viewer、win 与 darwin、ARM 与其他架构、正式包与 debug、不同格式及附件乱序。没有唯一对应、平台停发、固定版本或锁定资产变化、原目标不清时返回人工原因，不凭文件顺序、名称相似度或模型猜测。

- [x] **D5-20 强制字段差异白名单**（主仓，前置 19）

  只允许在同一包的故障 profile 内改 `rules` 和 `release_rules`。以已审核定义重建候选，逐字段比较前后结构并给出变更路径。保持其他 profile、产品、构建类型、平台、架构、匹配策略、仓库和包身份、渠道、锁定条件、人工文案及协议版本。

  **验收**　拒绝 unique 改 all、删除平台限制、无条件全选、借调整区间覆盖无关版本、丢失精确例外、增加新模板、修改来源和夹带字段。配置表面合法但实际扩大下载范围时仍由下一项拒绝。不能用完整 discover 新包替换原定义。

- [x] **D5-21 逐版本比较目标与命中集合**（主仓，前置 20）

  对故障版、同频道最近三个可用历史版、每个受影响分界两侧和已有精确例外取并集。逐版读取完整事实，分别运行旧、新规则，列出 tag、Release ID、规则组、目标 ID、两套实际 ID、额外命中和漏选。以独立目标为基准，不能用新规则自身的结果定义正确答案。

  **验收**　Editor v2.1 旧规则选中正式包与 debug，新规则只选正式包，v2.0、v1.9 和补充历史版正确目标不变。另验零匹配、命中数不变但目标漂移、跨版改名、精确例外和预发布。必要样本不足、分页不全、历史映射不明或新增误选均只报告。完整集合按 ID 比较，附件排序变化不影响结论。

- [x] **D5-22 输出候选、差异与独立复验入口**（主仓，前置 21）

  单独输出候选单包、结构化新旧差异和样本指纹，绑定任务类型、源与发布提交、修订、工具、旧包和新包摘要、故障及两轮证据。复验入口接收实际候选和可信基线，独立重新采集、核算允许差异和样本结果。CLI 不推送 Git 或创建 PR。

  **验收**　离线样本输出可重复，联网复核发现目标、附件或定义变化后旧建议失效。对候选执行 validate、resolve、build、diff，确认只有目标包定义变化，无删除，原有展示变化单独解释。聚合超限、结果写出不全和无有效差异均不能投稿。

<a id="write"></a>
## 23～27 接入受限修复投稿

- [x] **D5-23 建立默认只读的修复工作流**（两仓，前置 12、16、22）

  核对锁定工具具备 D5-22 能力，缺失时按 D5-12 重新交付。源仓新增 `repair.yml`，仅接受受审默认分支的手动或显式启用的定时事件。将定时复核、真实写入和受限测试名单分别控制。先运行只读复核，检查当前包、报告来源和预算，输出候选或逐项跳过原因。

  **验收**　无凭据时能完成回放与试跑，普通手动入口不能请求写令牌。健康诊断无权限启动任意写入。错误工作流、旧提交、超预算和试跑模式下均无分支、PR 或标签变化。关闭发现不阻断修复试跑，开启修复也不启用发现。

- [x] **D5-24 扩展共享投稿历史与去重**（源仓，前置 18、23）

  扩展 [discovery_state.py](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/discovery_state.py) 的真实 PR 对账。区分新增与修复，按数字仓库 ID 关联社区 PR、机器人分支、实际文件、维护者决定、规则和故障指纹。为关闭后冷启动保留能从可信 GitHub 历史核实的指纹依据，不能只依赖短期 artifact 或可编辑正文。

  **验收**　发现与修复共用 `registry-submissions` 串行组，合计每 UTC 日最多新建 3 条、同时最多 10 条待审，手动也计入。已有同包投稿或待发布变更时停止。修复关闭后抑制同规则同故障，相关规则或附件实质变化后才重评，不套用新增的 30 天重试。验证冷启动、跨日、重开、并发、缺页及人工改动，历史不足只读。保留 D4 的拒绝和排除规则。

- [x] **D5-25 为修复 PR 增加独立必需检查**（源仓，前置 22、24）

  在 [registry.py](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/registry.py) 和 [submit.py](https://github.com/lifei6671/github-downloader-registry/blob/0a2dddd/automation/submit.py) 区分现有新增流程与修复流程。按真实 App 身份、同仓分支和实际 Git 树确认仅修改一份既有普通 JSON。读取受保护基线工具和定义，重新执行 D5-22，独立回报与最新 head 绑定的 `registry/validated`。

  **验收**　覆盖冒用 bot 分支、外来仓库、改名删除、软链接、额外文件、替换工具、修改其他模板、篡改回放、审核中基线变化及新推提交。拒绝后无成功状态。旧批准不能覆盖新 head。普通社区 PR、D4 新包和维护 PR 仍走各自路径，修复没有维护豁免。

- [x] **D5-26 限制写入权限及处理不确定结果**（源仓，前置 25）

  写入前核对受限 App 的安装范围、专用环境、分支保护、必需检查和最新对账。只对本次可信运行重建的文件、允许的 `bot/repair/<数字仓库 ID>` 分支及目标 master 建草稿。只读阶段不接触 App 私钥。创建前再次比较当前 master、catalog、目标包、额度、样本与已审候选摘要。

  **验收**　模拟推送前中止、推送成功但响应丢失、PR 创建超时、重复触发、孤立分支和人工更新。先查实际引用与所有相关 PR，仅完全一致且确认从未建 PR 的孤立分支可补建。旧分支冲突交人工处理，不强推、不删除、不重复建单。App 无状态回报、规则绕过、自动批准或合并能力。

- [x] **D5-27 审核材料和受限试跑**（源仓，前置 26）

  标题采用“修复规则”加规范仓库名。正文列出来源、许可证、受影响模板、故障首次与再次确认、最近成功目标、两套规则逐版命中、漏选与误选、未覆盖平台、风险和证据链接。转义外部文本，链接由经核验的身份构造。设计维护者拒绝、要求修改、批准及发布后重检的操作说明。

  **验收**　用隔离仓库或模拟接口走完双次确认、复核、草稿、独立检查、人工决定和超时恢复。再在授权源执行只读试跑。无真实故障时正常报告零候选。检查报告、日志和制品无密钥、令牌、签名下载参数或本机隐私。记录是否达到真实写入条件。

<a id="joint"></a>
## 28～32 联合验收、停用与交付

- [x] **D5-28 验证真实拒绝和重复抑制**（源仓，前置 27，独立源经授权与 17 分开验收）

  获单独授权后，选择限定测试源中已有且满足两次到期确认的动态模板。写入仅限一个数字 ID 和一条草稿，记录开关、剩余名额及发布前摘要。核对实际 App 作者、单文件差异和独立检查。由维护者决定是否关闭，之后进行正常和空缓存两次只读对账。

  **验收**　真实关闭后，相同规则和故障不会再次投稿，冷启动仍可解释抑制原因，已用名额不返还，发布目录无该变更。若维护者选择其他处置，按实际决定记录。无合适样本时可使用另行批准的隔离测试源，不故意破坏公开目录，也不把模拟拒绝记作真实验收。

- [x] **D5-29 验证人工合并、发布和独立恢复确认**（两仓，前置 27，独立源经授权与 17 分开验收）

  选另一项可证实故障或已发生实质变化的新指纹，独立核对授权范围和名额。维护者查看实际证据并明确批准对应 head 后才可合并。跟踪 master push 触发 publish.yml，记录发布前后提交、修订、包数、字节数、摘要及同期上游变化。下次独立健康检查重新获取官方事实。

  **验收**　审批前读者仍见旧定义。合并后仅有效差异产生新修订，同事实重跑无新增提交。发布失败保留前次快照，恢复不重复提交。只有新定义已发布且复查目标正确才标记恢复。无合适故障或未获批准时保留待验，不把 D4 新包发布算作修复发布。

- [x] **D5-30 验证桌面直显和既有用户选择**（主仓，前置 29）

  在隔离数据目录用修复前后两版清单逐字段对照读者列表与详情。断网重启、搜索、筛选、多源切换，再以作者复核、读者主动预览和官方附件下载作正对照。模拟预览后包定义变更，检查正在下载的任务、历史、用户保存的订阅规则及自动下载开关。

  **验收**　读者浏览只使用已发布 display，上游请求、版本选择与附件匹配调用均为零，无额外下载任务。定义变化使相关未提交预览失效，已入队任务身份不变。源内修复不覆盖用户规则或开启自动下载。下载仍核验官方身份与可信摘要。维护报告不进入目录，不新增客户端后台巡检。

- [x] **D5-31 分别验证停用和回退**（两仓，前置 28～30）

  先关修复写入并核查在途作业、远端引用、PR 与名额，再停用修复调度和专用 App 访问。按授权单独关闭健康检查，不修改正常发布开关。演练状态丢失、工具不兼容、发布失败、错误规则和恢复启用。退锁先验证旧工具可读当前目录并停用依赖新命令的工作流，实际更换通过维护 PR。

  **验收**　停用后无新增投稿，D2 轮转、D3 手动维护、D4 只读发现和读者同步仍可用。错误规则经人工更正 PR 发布更高修订，不回退 catalog 引用。重新启用先只读对账，保留决定、名额和冷却，证据不足重新观察。分别记录演练环境、真实开关、凭据终态及残留 PR。

- [x] **D5-32 工程检查及交付复核**（两仓，前置 31）

  按[研发计划](2026-12-11-development-plan.md#6-工程门禁与发布)执行 gofmt、受影响包测试、`go vet ./...`、`go test ./...` 和支持环境的 `go test -race ./internal/... ./cmd/registry`。复核固定常量、错误分类、日志脱敏、依赖、桌面与两套 CLI 构建和三平台工具实物。源仓运行 `python3 -m unittest discover -s automation`、actionlint、策略和 Schema 正反例、无 Go 互验及权限测试。

  **验收**　逐项核对下表和技术方案第 13 节。更新主仓方案、命令说明、源仓维护、人工审核和故障手册。记录两仓差异、发布锁、未运行平台、待验外部步骤、残留风险和最终开关。长期定时修复与签名分别决策，不能因主线验收自动启用。

<a id="signing"></a>
## S01～S04 可选的发布者签名

依据[信任分层](2026-12-15-package-distribution.md#73-信任分层)。见[签名协议与兼容评审稿](2026-12-18-package-distribution-d5-signature-review.md)。默认沿用当前未签名的 v1 读取方式。以下为独立工作包，先评审再决定是否实施。未启用时不得宣称已验证发布者。

- [ ] **D5-S01 评审签名协议与兼容方案**（两仓，独立决策）

  明确独立发布者 Ed25519 密钥、版本化封装、签名覆盖的原始字节或精确定义的摘要、源身份、目录 ID、修订及密钥 ID。评估现有 catalog 分支只含一个根文件、严格解码、客户端固定读取入口和旧工具验证的约束。比较兼容发布方式，明确同一修订如何关联签名与目录，避免自引用和非原子更新。

  **验收**　提交兼容矩阵、测试向量、首次信任、轮换、撤销、失钥恢复和停用方案，记录评审决定。未获批准前不修改 v1、生成正式密钥或改变发布分支布局。

- [ ] **D5-S02 隔离发布签名和密钥操作**（源仓，前置 S01 获批）

  仅对已审核且已核对身份、父提交及摘要的候选签名。签名身份与桌面自更新、投稿 App、诊断和验证作业分离。明确独立可信指纹的交付、交接和应急撤销责任。

  **验收**　用专用测试密钥演练错源、错修订、替换文件、签名失败和产物不同步。失败不发布不完整组合，密钥不进入仓库、日志、缓存或测试样本。

- [ ] **D5-S03 客户端验签和信任确认**（主仓，前置 S01 获批）

  按经评审的协议在新快照生效前验证签名。独立渠道确认指纹并绑定源，区分普通源与已固定签名的源。清单自带公钥不能建立信任。验签失败保留上次有效快照并明确提示，不静默降级。

  **验收**　覆盖陌生密钥、缺签、错误签名、跨源重放、同修订异内容和旧修订回放。已有未签名源按兼容约定工作。界面变更遵循[原生界面验收](2026-12-13-ui-design.md#acceptance)。签名不替代上游官方摘要或授权执行。

- [ ] **D5-S04 联合验证轮换、撤销和恢复**（两仓，前置 S02、S03）

  演练正常轮换、旧密钥撤销、离线客户端跨过轮换、密钥丢失、错误撤销及独立重新确认。验证旧客户端行为和回退时的信任边界。

  **验收**　撤销后的旧密钥不能授权新快照，信任材料不足时停止更新。恢复后客户端可验证新的更高修订。保留演练证据和实际启用决定，未经单独授权不部署。

## 主线验收覆盖对照

| 技术方案第 13 节场景 | 任务 | 核对结果 |
| --- | --- | --- |
| 到期队列、千包轮转、超时、取消、调度漏跑 | 06、13～17 | 实际覆盖率、未处理项、配额及下次时间可追溯 |
| 同 tag 补发、分页、304、协议或规则变化 | 07～11 | 事实与结论分别失效，缺页不判唯一 |
| 浏览包、固定附件、身份变化、403/404/429 | 07～10、18 | 类别准确，不能自动换源、改锁或删除 |
| 伪造状态、旧修订、越权作业、报告超限 | 11、14～18、25～27 | 拒绝不可信输入，不发生写入 |
| 动态规则失效、目标漂移、分界和历史回放 | 04、10、18～22 | 两次到期确认，故障消失且历史正确目标不变 |
| 并发投稿、关闭、名额、审核中变化、响应丢失 | 23～29 | 可恢复人工决定，每个上游至多一条待审 |
| 发布失败、停用诊断、恢复、离线阅读与下载 | 13、29～32 | 只发布有效变更，客户端继续直显与独立核验 |

## 两仓交接与真实运行

主仓 [PR #11](https://github.com/lifei6671/github-downloader/pull/11) 合并为 `22878cfefe13027a22ce63d2d985d8d1bc0d17f53d35ee04841e88422a8951c2`，由 [v0.4.3 构建](https://github.com/lifei6671/github-downloader/actions/runs/50258049631)交付。源仓 [PR #14](https://github.com/lifei6671/github-downloader-registry/pull/14) 仅升级工具锁，合并为 `f6587a8e267895b1e90562ea74de1084676c1830c20aec8c928a87efb596bb0f`。[PR #15](https://github.com/lifei6671/github-downloader-registry/pull/15) 接入工作流，合并为 `4753b9d7e9dd59fd03ba4a62f6c2b673486893ab3e201f4585e21a2e046e0653`。两次均按维护流程审核，普通单包门禁按预期拒绝维护文件。两次 master push 的[发布检查一](https://github.com/lifei6671/github-downloader-registry/actions/runs/50262789395)和[发布检查二](https://github.com/lifei6671/github-downloader-registry/actions/runs/50263170320)均未产生新修订。

| v0.4.3 工具平台 | [锁定 SHA-256](https://github.com/lifei6671/github-downloader-registry/blob/f6587a8/automation/tool-version.json) |
| --- | --- |
| windows-amd64 | 3ccab0c6387ff651f05092e9a3bc2a95e270c5cbc7d573a25a1ca0541295f13d |
| darwin-universal | d883c143d47d40ee9c71443776916a2bbbe59ccd8499d58827cb586772d89743 |
| linux-amd64 | ebe7699e201e8928d55928b73d3b453d67420fe6b0fba4feb6b3dd7057ddbf6a |

### 测试源实测

下表运行于 2026-12-18，均为源仓 master 4753b9d 的首次尝试，工具为 v0.4.3。健康检查仅读取 contents 和 actions。catalog 提交 `aa69464b2cdf1d3315e8ee74610788a495e5ded653c536d2ab98d7959a901f49`，修订、包数、字节数和 SHA-256 与 D5-01 一致。请求数按工具和含编排的总计分别列出，冷却均为 0。目录核验每次占 4 个请求。恢复了发布轮转 50263170320，旧轮转没有可直接复用的完整观测。本次未实测 304，条件请求另以隔离测试覆盖。

| 运行与事件 | 处理范围和结果 | CLI / 总请求 | 报告 JSON 与状态 JSON 的 SHA-256（依次） |
| --- | --- | --- | --- |
| [50263353334](https://github.com/lifei6671/github-downloader-registry/actions/runs/50263353334) workflow_dispatch | 首次指定 scrcpy、glow、Linux，3/32 正常，其余未选 | 12 / 21 | b0459037b84358329f11733911a05876b7560c66f59e2778a357c86ef4b43bb9<br>78c5233e7c48648eac033b109a4453b9bce0fd6c4e235064fd06dc39ec340942 |
| [50263485027](https://github.com/lifei6671/github-downloader-registry/actions/runs/50263485027) workflow_dispatch | 恢复上轮，29/32 完整，其中 25 正常、4 异常，3 未到期 | 91 / 102 | 661ecddb67584b8124af9826a9c13d9ddb22fe4aaa5c53703eaa449794ef5718<br>99a3241a5c53c4819896174e12955f4b23de6f5798b48fb4347e57bfb7e03411 |
| [50263871551](https://github.com/lifei6671/github-downloader-registry/actions/runs/50263871551) workflow_dispatch | 恢复上轮，0/32 到期，全部逐包状态原样保留 | 4 / 15 | 11bfa2596cdd78eba2f75a2e5f2ad7747290223daa4281c41b3cd89f603ef07f<br>2310feec6d47f6a7f9e356fdb0b43490a5567da5a9e545a00b5e249ce78a6960 |

四项首次异常均无已确认成功目标。NewPipe v0.29.3 的 android-any 命中两个 APK，PowerShell v7.7.1 的 linux-amd64 命中三个压缩包，KeePassXC 2.8.0 的 linux-amd64 命中两个 AppImage，AntennaPod 3.13.0 没有附件。[只读修复试跑](https://github.com/lifei6671/github-downloader-registry/actions/runs/50264071588)为 workflow_dispatch 首次尝试，另有 PR、Issue 读取权限。使用恢复运行 50263871551，0 个已确认候选，未上传建议，submit 跳过。逐包状态仍有四项异常，不能因空批次将其判为恢复。

### 调度观察与开关终态

D5-17 单独验收。2026-12-18 UTC 09:13～09:47 开启 HEALTH_ACTIVE，观察包含 UTC 09:17 的每日时段。截止 09:47 未查到 health-check.yml 的 schedule 事件，最后一次成功运行仍是手动的 50263871551。同期源仓可见的最后一次定时事件是 UTC 01:00 的普通发布，不能代替本项。隔离测试覆盖长冷却、跨日延迟、旧修订、500 次预算和上传失败。已关闭 HEALTH_ACTIVE 并回读 false。

CATALOG_ACTIVE 保持 true。DISCOVERY_ACTIVE 与 DISCOVERY_WRITE 均为 false，发现环境无密钥。未创建 repair-submission 环境，REPAIR_ACTIVE 和 REPAIR_WRITE 均未设置，repair-policy.json 保持 dry_run 和空名单。正式源未申请投稿令牌或更改保护规则。独立源测试期间，App 在暂停状态下切换安装范围，结束后已还原并继续暂停。无开放 PR、无 bot/repair 分支或在途修复。保留 D4 已关闭和已合并两条发现分支。

第二轮观察从 UTC 10:05 开始。[源仓维护 PR #16](https://github.com/lifei6671/github-downloader-registry/pull/16) 仅增加当日观测使用的 UTC 10、11 时第 23、43 分时段，沿用原工具锁、权限及到期策略。正常发布 [50273499917](https://github.com/lifei6671/github-downloader-registry/actions/runs/50273499917) 无有效变化。至 UTC 12:05 未收到健康检查定时事件，12:05:16 已关闭 HEALTH_ACTIVE 并回读 false。[恢复 PR #17](https://github.com/lifei6671/github-downloader-registry/pull/17) 通过[维护审核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50286694121)并合入 `2ba4014`，目录树与 `4753b9d` 完全相同。两个只允许单包的检查按预期拒绝了工作流变更。恢复后的[正常发布](https://github.com/lifei6671/github-downloader-registry/actions/runs/50291748096)返回 unchanged，仍为修订 3。[手动只读发现](https://github.com/lifei6671/github-downloader-registry/actions/runs/50291992469)完成扫描和复核，模型和投稿均跳过。

第三轮在 UTC 12:06～12:47 临时开启 HEALTH_ACTIVE 与 HEALTH_LARGE，覆盖已有的 12:17 时段。UTC 12:47:48 关闭 HEALTH_ACTIVE 并移除 HEALTH_LARGE，已回读确认。至 UTC 12:48，三轮共六个时点均未收到 health-check.yml 的 schedule 事件，最后一次仍是手动 50263871551。D5-17 当时留空。未启用长期健康检查或修复投稿。

[源仓 #18](https://github.com/lifei6671/github-downloader-registry/pull/18) 合入受保护 master `efb25030c92623904ee27dfd69d7cf1e7e780ab8616ea0df0a19115f642cd13b`，临时只读时段绑定该提交。以下均为 2026-12-18 UTC 的真实 `schedule`、首次尝试。沿用主仓 `22878cf` 发布的 v0.4.3，锁文件 SHA-256 `eb2680e3a8fa4301603fa44ce1cf9947fd60d6783961ad32acb4d83e7bb53911`。合并触发的正常发布 [50303078990](https://github.com/lifei6671/github-downloader-registry/actions/runs/50303078990) 仅更新 Neovim nightly 展示，32 个定义未变，修订 3 升至 4，目录 `c2d7be82e879bc8fc0f7d1a7ac675c858670162d55e35d6489d0220e53025448`。

修订 4 的 SHA-256 为 `162897bbb617333bc08fe8ffce57a2126caec3206f48d691e972dda605f586d7`。与手动 50263871551 的修订 3 报告分开保存。三轮均为默认到期模式，CLI 4 次、含编排 15 次请求，冷却 0，32 项未到期。逐项对比 32 份状态与手动基准完全相同，原四项异常未消失。仅上游展示更新不会令未到期且定义未变的包重新解析。

| 定时运行 | 恢复健康 / 发布轮转 | 报告、状态 SHA-256 |
| --- | --- | --- |
| 15:49:56 [50330951561](https://github.com/lifei6671/github-downloader-registry/actions/runs/50330951561) | 50263871551 / 50303078990 | `051138aaa5144a3bbf67f9536e4eb050b3a5161a750698c7eb57a2c25233316f`、`bad918aac9c86e0877d6f7cdd759f31a8144a0e045f2eb02b85415c5c73cca70` |
| 18:13:12 [50357975107](https://github.com/lifei6671/github-downloader-registry/actions/runs/50357975107) | 50330951561 / 50354417695 | `7783e687a535c092e30bd0cb0801699551eb84b7ef9ccebb54bf50f82e007d41`、`981b869c88469f82c67847d03460227bcb10aacc225663ae7757d98f95393754` |
| 22:11:21 [50399103883](https://github.com/lifei6671/github-downloader-registry/actions/runs/50399103883) | 50357975107 / 50354417695 | `7bda5ae80f498b4f17bb7242835b8d3ba10355c422fcd47cdfc31bf42f250c59`、`37d863ee9e4af81debee5406a08eb31b6438bb6e003899a0da46bc970e18e8e9` |

同仓[延迟证据和判断边界](2026-12-18-package-distribution-d4-plan.md#定时只读验收)见 D4。健康检查的第一次成功派发距本轮开启已有 2 小时 33 分钟。另有 [50352748578](https://github.com/lifei6671/github-downloader-registry/actions/runs/50352748578) 和 [50398587636](https://github.com/lifei6671/github-downloader-registry/actions/runs/50398587636) 收到事件但作业跳过，未计入成功。本机监测进程中断，未按预定的首次成功或四小时上限关停。12 月 18 日 UTC 13:16 开启，19 日 01:19 复核并关闭，窗口约 12 小时。已关闭 DISCOVERY_ACTIVE、HEALTH_ACTIVE，移除 READ_ONLY_OBSERVATION，回读确认。DISCOVERY_WRITE 保持 false，未恢复投稿凭据，CATALOG_ACTIVE 保持 true。

恢复常规时段及单次只读开关的回归证据见 [D4 定时验收](2026-12-18-package-distribution-d4-plan.md#定时只读验收)。

### 独立测试源与授权范围

2026-12-18 经维护者授权，使用[独立公开测试源](https://github.com/lifei6671/github-downloader-registry-d5-test)模拟失效。仓库 ID `1501858042`，目录 ID `f48ed0a9-9bdb-4fe4-9c38-a5be90dd976c`。只包含模拟的 Editor，Windows AMD64 ZIP 内仅有 README.txt。测试源独立允许两条真实修复草稿，人工决定逐个绑定 head。测试投稿不使用正式源目录、访问权限或共享额度。

测试基线 `ce1f38ec65c217dc9fa3a676f78fea16f6c289a7`。由于 v0.4.3 校验固定源地址，[隔离构建](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50273033725)从主仓 `22878cf` 仅替换 ProjectCatalog 常量，单独锁定 Linux 测试工具 SHA-256 `9bc2de10fc189cfce9fa2d1f57bcb0953e8ede71a45184f683892c57bf98a97b`。测试工具使用短期 Actions 产物，不替换正式工具或发布附件。仅独立源的手动检查可将上轮观测和到期时间前移 24 小时，保留真实网络冷却及服务端限制，每轮重新采集上游。以下双次确认均采用此测试时钟，真实经过时间不满 24 小时。

| 阶段 | 独立源运行与证据 |
| --- | --- |
| [初始化](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50273761686) | catalog `21db4dd906ab74058dfff785266cd70684207085`，修订 1，1 包，1359 字节，SHA-256 `47066ca786f147a197bf7a4e569bde4df4b8f046a43d8524e05a06573e1a36e0` |
| [成功基准](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50274071242) | v2.0 唯一目标为 `editor-2.0-windows-amd64.zip`，附件 ID 900496980 |
| [首次异常](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50274272631)与[独立确认](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50274431913) | 三次检查各 7 个工具请求。v2.1 新增 debug ZIP，首次未确认，第二次相同故障才确认。指纹 `3a1f42e1878902fbacd48590964325c99b93faca23f46b2ce5cd4b682170cf98` |
| [只读建议](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50274576485) | 仅增加 debug 排除词，v2.1 从 900517227、900517233 收窄为 900517233。v2.0、v1.9、v1.8 的目标不变，分别为 900496980、900496755、900496527。投稿作业跳过 |
| [第一次投稿](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50283161791)与[独立检查](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50283695851) | App 仅授权本测试仓，令牌可见仓库数为 1。首次运行 50282763851 在复验时收到 403，未创建引用或草稿。冷却后重跑创建 [#1](https://github.com/lifei6671/github-downloader-registry-d5-test/pull/1)，作者 ID 370553769，head `e788b1915c24634a7a3bb1fd9f11be862ed8a114`。已停写、清空专用密钥并暂停 App。默认事件策略拦截 50283404775，测试仓策略 35682 仅放行 validate.yml 的 pull_request_target，经授权转待审再恢复草稿。原提交的单包语义差异和 registry/validated 均通过 |
| [拒绝后复查](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50283989259)与[再次复查](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50284069503) | 维护者拒绝 #1，UTC 11:16:33 关闭，未合并。两次均报告 previous decision on this failure，跳过写入。另从 GitHub 重建空缓存并复用账本再查，均保留 1 条决定、剩余 1/2 名额。目录仍是 `21db4dd`，字节和摘要未变。按维护者单独授权，以 `d5-rejected-1` 标签归档原 head 并核对后，仅删除已关闭的旧测试分支 |
| [变更后首检](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50284239536)、[再次确认](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50284371823)与[只读回放](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50284512226) | v2.1 新增 ID 900738875 的 debug-extra ZIP。两次各 7 个请求。指纹 `e55a40caad221ff45734b10e9f880313922a5b3c74fcad3be8e00cb74e69a7ef` 首次未确认，次轮确认。排除 debug 后，3 个命中仅剩 900517233，旧三版各保留原目标。删除旧分支后从空缓存仍恢复第一次决定和 1/2 剩余额度 |
| [失败演练](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50284520458) | 仅在独立源请求重复初始化。生成阶段按预期拒绝 catalog already initialized，stage、attest、publish 均跳过，远程目录仍为 `21db4dd` |
| [第二次投稿](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50284716861)、[独立检查](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50285046514)和[转待审复验](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50285298422) | [#2](https://github.com/lifei6671/github-downloader-registry-d5-test/pull/2) 仅改同一包排除词。作者 ID 370553769，head `7f7b84d170b6d5a6e43ca3afc0e86af0836f6992`。已停写、清空环境密钥、暂停 App，剩余 0/2 名额。维护者批准该提交，审核记录 6409610462。两次必需检查通过，合并前目录仍是 `21db4dd`。UTC 11:26:16 合并为 `dac7beb5b853e0c5db9ba14796e1808cd1a116a9` |
| [合并发布](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50285530076)与[相同事实重跑](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50285783648) | master push 成功，目录 `913f2d167b41e5a8099136c824c420835ec03578` 直接承接 `21db4dd`。修订 2，1 包，1388 字节，SHA-256 `c043d3b2d2795a7b6987e15ddb3405c16ee8c7be55595ac8a5a356483ae466fa`。同期仅上述模拟 Release 和附件变化，v2.0 更新至 v2.1，唯一附件 900517233。再跑返回 unchanged，未再发布 |
| [独立健康复查](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50285928628)和[停写后只读对账](https://github.com/lifei6671/github-downloader-registry-d5-test/actions/runs/50286080371) | 修订 2 重新请求 7 次，1 包正常，最新成功目标 `editor-2.1-windows-amd64.zip`，无故障指纹。修复只读复查为 0 个已确认故障，写入跳过。冷启动保留一关一合、剩余名额 0，无开放 PR 或在途任务。保留 #2 已合并分支及 #1 标签 |

### 联合验收结果

- D5-28、29 使用上表独立源实测。维护者于 2026-12-18 明确同意 D5-28～32 独立验收。D5-17 独立使用真实定时事件验收，手动、模拟时钟和其他工作流均不能代替。
- D5-30 已验证正式源修订 3 和独立源修订 1、2。Windows 隔离目录实际读取 32 包，上游请求和新增任务均为 0。断网重启无请求。20 源千包切换和隔离通过，浏览时版本选择、规则组和附件解析覆盖均为 0。作者复核和主动下载有正向覆盖，jq 1.8.2 的 Linux AMD64 附件实际经 302、200、206 从 65536 字节续传，文件共 2267912 字节，SHA-256 为 `b1c22172dd303f3be49e935aa56aa48a8b7a46e0bc838b4997d3bb451495870f`。[主仓 PR #13](https://github.com/lifei6671/github-downloader/pull/13) 增加该项回归，Windows、macOS CI 通过。对独立源真实修订 1、2 执行 `go test -race ./internal/app -run '^TestPublishedRepair$' -count=1` 通过。历史 v2.0 和队列中的 v2.1 均经官方校验，后者 SHA-256 为 `7beba13d811fc0ea1a164244f889d06f214b888584af3112b85881b6bdcaed99`。旧预览失效，历史和队列身份不变，离线重启后保留两条历史、原订阅和关闭的自动下载开关。
- D5-31 已在隔离环境验证状态丢失、工具不兼容、发布失败和 v0.4.2 退锁兼容。未实施线上退锁。失效规则由人工审核 #2 后发布更高修订，未回退引用。独立源的 REPAIR_WRITE、CATALOG_ACTIVE 已回读 false，已移除 REPAIR_TEST_ID 和专用密钥，五个临时工作流全部停用。App 在 UTC 11:23:26 暂停，删除测试仓授权并恢复原两仓选择，全程保持暂停直至还原完成。
- D5-32 按主仓 `790563e` 及其已发布基线验收，源仓 `2ba4014` 与 `4753b9d` 树相同。主仓本地 gofmt、go vet ./...、go test ./...、go test -race ./internal/... ./cmd/registry、桌面与两套 CLI 构建通过。新增 TestRepairRecheck 以受控官方响应验证从首次成功到双次故障、独立复验和附件替换失效。源仓 47 项 Python 测试、actionlint、工具交接正反例通过。复查独立源 17 份 JSON，未检出令牌、私钥、签名参数或本机用户目录。签名仅提交评审材料，不计入主线。

<a id="records"></a>
## 验收记录

按任务追加记录。两仓交接保留完整提交、工具版本及 SHA-256。远端运行注明 URL、事件、运行与尝试、实际权限及开关。检查记录注明修订、覆盖分母、请求与冷却，修复记录注明故障指纹、两次观测、样本差异、人工决定和恢复证据。分开标记本地模拟、隔离仓库与真实源，关键结论不只保存在短期 artifact。

| 日期 | 任务编号 | 两仓基线及工具 | 环境与输入 | 预期与实际 | 命令、运行或 PR 证据 | 结论及未完成项 |
| --- | --- | --- | --- | --- | --- | --- |
| 2026-12-18 | D5-01 | 3938941 / 0a2dddd，v0.4.2 | Windows x64，公开源 1500376503，所有者 3665700 | 两仓远端 master、catalog aa69464 与上述基线一致，32 包，修订 3。锁 SHA-256 d993351cd46bc68f5c3fce975a9ae1921f78a93d5a79787ce8871f5cd6960138 | git ls-remote、锁定工具 validate、GitHub 安装和环境查询。App 已暂停，写入与发现关，发布开，环境无密钥 | 通过 |
| 2026-12-18 | D5-02 | 3938941 / 0a2dddd | 两仓入口与权限逐项复核 | 发布、社区验证、发现、桌面读取无健康检查依赖，新增两条工作流的最小权限及禁止路径见 D5-02 表 | 检查现有 workflow permissions、registry.py 与客户端读取入口。运行期负例在 15、25、26 复核 | 通过 |
| 2026-12-18 | D5-03 | 主仓 CLI 与源仓交接约定 | v1 输入、状态、重检、回放、修复 | 读者协议与旧命令不变，独立目录输出，逐项判定部分完成 | cmd/registry/README.md 与 D5-02 对照，实物兼容在 12 验证 | 通过 |
| 2026-12-18 | D5-04 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 固定 Editor 五版、历史缺失、双轮异常与恢复样本，离线无请求；源仓记录摘要和预期 | TestHealthRepair、TestRepairDriftAndMissing、TestHealthLimitsAndExceptions、TestCheckReplay | 通过 |
| 2026-12-18 | D5-05 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 只接受已绑定的清单和名单。重放 0 请求，非法参数拒绝；真实 aa69464 核实成功 | TestHealthBinding、TestCheckReplay，手动 select 12 请求含源校验 | 通过 |
| 2026-12-18 | D5-06 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 0、1、100、101、150、151、1000 包分批，未处理项下轮优先，预算不足不判成功 | TestHealthBudget、TestRotate；编排预留在 15 验收 | 通过 |
| 2026-12-18 | D5-07 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 真实 scrcpy 固定版本、glow 动态包、Linux 浏览包均确认。错误与限流分别处理 | TestHealthChecks、TestRotate、TestHealthLimitsAndExceptions，公开目录只读 3/3 | 通过 |
| 2026-12-18 | D5-08 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 304 逐页验证，缓存作用域隔离、缺页、上传中、身份替换不误判健康 | TestHealthLimitsAndExceptions、TestPageBoundaries、TestHealthChecks、TestRotate | 通过 |
| 2026-12-18 | D5-09 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 复用实际版本与匹配语义，浏览包无 Release 合法，固定附件替换告警 | TestHealthLimitsAndExceptions、TestHealthRepair、internal/catalog 全包 | 通过 |
| 2026-12-18 | D5-10 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 首次、提前重检、独立到期确认、恢复、再现及漂移回放，重复运行不累计 | TestHealthRepair、TestRepairConstraints、TestRepairDriftAndMissing、TestHealthPublished | 通过 |
| 2026-12-18 | D5-11 | D5 主仓 v0.4.3 候选 / 源仓 0a2dddd | Windows x64 | 状态与两份报告输出完整，超限丢缓存保进度、截断标记、32 包手动选择覆盖 3 包 | TestHealthBounds、TestCheckReplay、TestHealthBudget，真实摘要 3 healthy、29 outside | 通过 |
| 2026-12-18 | D5-13 | 1365d1e / 源仓 health.py | 增量发布模拟与只读队列 | 完整观测零次上游请求且只计一次，保留失败冷却。发布作业优先，健康检查不写发布游标 | TestHealthPublished、TestHealthLimitsAndExceptions、Health.test_resume 及工作流权限核对 | 通过 |
| 2026-12-18 | D5-14 | 1365d1e / 源仓 health.py | 隔离模拟成功、失败与旧尝试 | 跨源、过期、乱序、额外文件、超限、错误工具拒绝，最新冷却未丢失 | Health.test_sources、test_resume、test_artifact，36 项自动化与 actionlint | 通过 |
| 2026-12-18 | D5-18 | 22878cf / 源仓 repair.py | Windows 隔离回放 | 同源、同尝试和当前修订必需。首次、提前重查、过期、缺失、基线变化及恢复不生成候选 | Repairs.test_evidence、test_changed_publication、TestHealthRepair | 通过 |
| 2026-12-18 | D5-19 | 22878cf / 源仓 repair.py | Windows 隔离回放 | 独立重建 Editor 目标，产品、构建、系统、格式和架构不明时停止 | TestHealthRepair、TestDiscoveryProof、TestRepairDriftAndMissing、TestRepairConstraints | 通过 |
| 2026-12-18 | D5-20 | 22878cf / 源仓 repair.py | Windows 隔离回放 | 从有效建议再篡改平台、策略、构建、精确例外、来源或其他模板均被拒绝，只回填故障模板规则 | TestRepairConstraints、Repairs.test_rebuild | 通过 |
| 2026-12-18 | D5-21 | 22878cf / 源仓 repair.py | Windows 隔离回放 | v2.1 排除 debug，三版历史及 portable 精确例外保持正确。缺样本拒绝，零命中与等量漂移另验 | TestHealthRepair、TestRepairDriftAndMissing、TestDiscoveryBoundary、TestBoundaryNeighbours | 通过 |
| 2026-12-18 | D5-22 | 22878cf / 源仓 repair.py | Windows 隔离回放 | 独立复验候选摘要与样本指纹相同。validate、resolve、build、diff 仅改变目标定义与展示，无删除，重复生成不增修订 | TestHealthRepair、TestRepairRecheck、TestPublishBoundaries、Repairs.test_independent_validation，真实投稿另验 | 通过 |
| 2026-12-18 | D5-12 | 22878cf / f6587a8 | [发行构建](https://github.com/lifei6671/github-downloader/actions/runs/50258049631)与[单独锁定](https://github.com/lifei6671/github-downloader-registry/pull/14) | 三平台实物 version、check、discover、resolve、build、diff 通过。19 附件，三份工具摘要与实物一致。新旧版空 PATH 复现相同目录，均可读 32 包 | [v0.4.3](https://github.com/lifei6671/github-downloader/releases/tag/v0.4.3)、源仓 test_tool_gate、维护审核 50262648257、发布 50262789395 无变化 | 通过 |
| 2026-12-18 | D5-15 | 22878cf / 4753b9d | [工作流 PR](https://github.com/lifei6671/github-downloader-registry/pull/15) | 手动仅维护者 master 首次尝试，定时默认关闭，15 分钟、串行、仅内容和运行只读，摘要与可下载 Markdown 同源 | 47 项测试与 actionlint，Health.test_permissions、test_list、test_publish_priority，维护审核 50262973852 | 通过 |
| 2026-12-18 | D5-16 | 22878cf / 4753b9d | 真实 workflow_dispatch 三次，运行和摘要见上方交接表 | 分批 3+29 项，28 正常、4 异常。恢复后 32 项均未到期，逐包状态不变。前后 refs、PR 和标签相同 | 50263353334、50263485027、50263871551，CLI 分别 12、91、4 次请求 | 通过 |
| 2026-12-18 | D5-23 | 22878cf / 4753b9d | [只读复核](https://github.com/lifei6671/github-downloader-registry/actions/runs/50264071588) | 读取 50263871551，review 成功，submit 跳过。没有令牌申请、候选文件或引用变更 | Repairs.test_scope、test_evidence、repair-policy.json 保持 dry_run、空名单 | 通过 |
| 2026-12-18 | D5-24 | 22878cf / 4753b9d | 模拟及真实 API 冷启动 | 恢复 15 条 PR、32 个包。D4 的 #11 拒绝、#12 合并仍可辨认。UTC 当日 3 条已占 2 条，剩 1 条；未占用修复名额 | ledger、test_closed、test_partial_resume、test_limits、统一 registry-submissions | 通过 |
| 2026-12-18 | D5-25 | 22878cf / 4753b9d | 独立复验和可信检查隔离测试 | 冒名、错误父提交、来源、票据或摘要不符、软链接、多文件和 head 变化拒绝。单包检查仍与维护审批分离 | Repairs.test_independent_validation、test_changed_publication、test_pr、TestRepairRecheck。真实 bot 修复见 28、29 | 通过 |
| 2026-12-18 | D5-26 | 22878cf / 4753b9d | 模拟写入、核对真实关停配置 | 仅重建文件，先复查实际分支再建草稿。旧决定、孤立分支冲突、超时后已有单均停止。无强推、自动审核或合并 | test_branch、test_write、test_scope、test_disconnect。5 条保护规则保持有效，未恢复 App | 通过 |
| 2026-12-18 | D5-27 | 22878cf / 4753b9d | 隔离投稿与真实只读复核 | 审核正文转义、失效再核验、单文件草稿、关闭抑制与断线恢复通过。真实检查 4 项异常均无历史目标，复核 0 候选，提交作业跳过 | 50264071588。9 份状态及报告文件、4 份作业日志未检出令牌、私钥、签名参数或本机用户目录，refs 和 PR 未变 | 通过 |
| 2026-12-18 | D5-28 | 22878cf / 独立源 ce1f38e | 模拟失效，真实 App 与人工拒绝 | #1 仅改一包，独立检查通过。关闭后两轮均抑制同一指纹，空缓存与已有记录一致，名额 2→1，目录未变 | 50283161791、50283695851、50283989259、50284069503，归档 d5-rejected-1 | 通过 |
| 2026-12-18 | D5-29 | 22878cf / 独立源 dac7beb | 同 tag 新附件与新指纹，人工批准 #2 | 两次确认后复验。合并前仍为修订 1，失败演练保留旧版，发布修订 2 后重跑无变化。独立检查重新确认唯一目标 900517233 | 50285298422、50284520458、50285530076、50285783648、50285928628，摘要见上表 | 通过 |
| 2026-12-18 | D5-30 | 790563e / 独立源 21db4dd→913f2d1 | Windows 隔离数据，真实下载，断网重启 | 无解析直显。原预览失效，任务身份和订阅不变，自动下载仍关闭，两条历史均通过官方摘要验证 | TestPublishedRepair -race 通过，主仓 #13，续传与多源覆盖见联合验收结果 | 通过 |
| 2026-12-18 | D5-31 | 790563e / 2ba4014 / 独立源 dac7beb | 停写、隔离回退与只读恢复 | 正式源正常发布开启，健康与投稿关闭。独立源五个工作流停用、无环境密钥和在途任务，App 已暂停。两条决定可恢复，无开放 PR | 50286080371、50291748096、50291992469。TestAuthorRoundTrip、TestAuthorRecovery、TestAuthorIndependence 与离线、多源及修订测试通过 | 通过，未实际退锁 |
| 2026-12-18 | D5-32 | 790563e / 2ba4014 / v0.4.3 | 工程门禁、交付对照、开关回读 | 三平台工具与锁一致，Go 测试、竞态、构建、源仓 47 测试、actionlint 及文档核对通过。真实修复联验仅在独立源执行 | 见 D5-12、联合验收结果、源仓 automation/health.md 和主仓方案第 13 节 | 通过。经授权 D5-17 单独验收，签名未实施 |
| 2026-12-19 | D5-17 | 22878cf / efb2503 / v0.4.3 | 三次 master 定时检查，跨修订恢复 | 32 个未到期状态逐项一致，旧报告保留原修订。长冷却、跨日、预算与上传失败见隔离测试 | 50330951561、50357975107、50399103883 | 通过 |
