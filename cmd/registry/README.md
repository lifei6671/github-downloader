# Registry CLI 的候选发现

`discover TREE REQUEST RESULT` 读取维护目录和 UTF-8 JSON 请求。RESULT 是不存在的新目录，父目录须存在。成功时标准输出为摘要，详细结果在 report.json，完整样本可复用为 replay.json，核验通过的单包按 packages/owner/repo.json 分开保存。拒绝覆盖、无效结构、未知格式、越界参数、协议不兼容及无法完整落盘的输出，非零退出且不能提交。stderr 仅用于诊断。输入和报告各最多 8 MiB，单包 256 KiB。不要在源仓生产目录内生成结果。

| 用途 | 请求字段 | 行为 |
| --- | --- | --- |
| 本地 | version 为 1，mode 为 inspect，repositories 为公开仓库定位数组 | 支持 owner/repo 和完整 https://github.com/owner/repo。也可用 UTF-8 文本名单或 Radar 的 JSON 列表（items 中的 fullName 或 htmlUrl，忽略 id、nextCursor 和其余字段）作为 CLI 输入。未核对投稿历史 |
| 批量 | mode 为 search，topic、page 和 order 分别指定一个主题、页码和 stars、created、updated，另可传 since 日期 | 只返回候选元数据，源仓负责调度、去重和名额。inspect 每轮最多 100 个仓库 |
| 回放 | mode 为 replay，samples 是观察样本数组 | 完全离线。从各版官方附件独立选择目标并复核实际命中。样本缺口保留，不能当成官方凭证 |
| 复验 | mode 为 verify，repositories 仅一个，candidate 为单包定义，同时传入审核过的 category_id。采用整理文案时还要传入 description | 重新联网采集、核验数字身份、定义和命中证据。由源仓再比较基线、历史状态和 evidence 指纹 |

空结果正常退出。单项 manual、existing、deferred、invalid 均不得自动投稿。ready 仍须通过源仓对账。cooldown 为全局下次可尝试的 Unix 时间。只有完整四版并通过逐版集合比较的模板可以自动投稿。category_id 是维护者选定的已有分类。topics 映射缺失时不猜测分类。选填 description 只用于已校验文案。本地指定 asset_ids 或 browse 仅供人工审核。ready 仅说明单包通过，自动投稿还须用发布基线执行 resolve、build 和 diff 校验最终含 display 的容量。不能把上游命令、下载 URL、缓存凭据或 PR 内容传给执行环境。

遇到 GitHub 未识别的许可（`NOASSERTION` 或 `Other`）或 MITNC-1.0 标识时，inspect 和 verify 通过同一请求预算读取仓库的 `/license`。仅当全文匹配[冻结的 MITNC-1.0](https://github.com/the-shop/mitnc/blob/main/versions/MITNC-1.0/LICENSE) 时，标为 `LicenseRef-MITNC-1.0`，将原始文件的 `license_sha256` 纳入复验。仅允许替换单行版权年份及署名、LF/CRLF 和末尾换行。MITNC 是有使用限制的源码可见许可，与 MIT 分开处理。读取失败、其他版本和改写条款均不自动放行。

测试四版样本见 [discovery.json](../../internal/catalog/testdata/discovery.json)。在项目根目录用 `go run ./cmd/registry discover ../github-downloader-registry internal/catalog/testdata/discovery.json build/preview` 离线生成。生产作业只用已验锁的正式二进制。

## 已发布目录的检查和修复

`check` 和 `repair` 在线核验项目源时，从第一次请求起使用工作流传入的只读 `GITHUB_TOKEN`。只访问固定仓库、`catalog` 分支引用及按完整提交号定位的 `catalog.json`。本地未提供令牌时使用匿名额度。认证失败、限流或重定向均不会改用其他身份重试。离线回放和桌面端不使用此凭据。

在线解析、发现、检查和修复的只读 GET 遇到临时 DNS 故障、超时、连接重置、连接被拒、断管或响应提前中断时最多重试一次。每次都消耗原有预算，沿用每秒一次的节奏和任务截止时间。HTTP 错误、限流、证书验证失败、调用方取消、大小超限和 GraphQL POST 不触发该重试。stderr 为失败尝试输出 `attempt`、`elapsed_ms`、`stage`、`cause` 和 `status`，`status=0` 表示没有收到 HTTP 状态。即使重试成功也保留首次诊断，不输出原始错误文本、URL、令牌或响应正文。

目录核验失败时，先看 stderr 中的 `authenticated` 和 `requests`。若有 `cooldown_until`，按该 Unix 时间等待，并结合 HTTP 状态和可用的 `remaining` 判断是否触及配额预留线。启动时的 `restored cooldown_until` 来自当前输入或历史检查点。仅有 `official request budget exhausted` 不能推断已用完 500 次工作流预算。

`check CATALOG REQUEST OUTPUT` 使用已经取回的 catalog.json。OUTPUT 必须为不存在的新目录。成功时最后写入 health-report.json，同时提供 health-state.json、health-report.md 和标准输出摘要。入口拒绝未知字段、重复键、空白 ID、错误基线或部分写出，失败时丢弃整个输出目录。单包未知或延期属于部分完成，调用方按逐包结果和覆盖率判断，不凭退出码断言健康。

- REQUEST 为 v1 JSON，必填 version、mode、source_repo_id、owner_id、catalog_id、catalog_commit、revision 和 snapshot_hash。数字身份为十进制字符串，revision 为整数。snapshot_hash 为目录原始字节 SHA-256。工具、schema_version、match_version 与检查状态分别版本化。维护者本地和源仓都按固定身份复核发布输入，不接受任意远端地址。
- mode 为 due 时按到期时间调度。mode 为 select 时传 package_ids，最多 150 条已发布 ID。仅指定的包提前复查，不重复累计确认。可传 budget 降低请求上限，cooldown 为全局冷却截止 Unix 秒。REGISTRY_STATE 指向上次健康状态，REGISTRY_ROTATION 仅指向已确认发布的轮转状态。无状态时不设置变量。
- mode 为 replay 时传 facts，格式与 resolve 的离线事实相同，必须与本次选择一一对应。可传 package_ids 选择子集。回放禁止网络，结果不能转为在线历史。健康状态保存定义摘要、最后完整观测、下次到期和故障指纹。展示摘要仍由 diff 排除采集时间后计算。规则摘要绑定 profile，故障证据绑定相关实际资源，报告不是授权凭证。
- `repair CATALOG REQUEST OUTPUT` 独立读取 REGISTRY_STATE，mode 为 propose 或 verify，package_ids 只能指定一个 ID，另传 profile_id、fingerprint。verify 另传 candidate 完整包。重新联网对比最新与历史目标，输出 repair.json，候选只包含原包及受限规则差异。无资格、过期、样本不足不写候选。不得使用回放状态或局部样例作为写入依据。

## D6 本地候选兼容性

| 输入 | 0.4.5 | 0.4.6 本地候选 |
| --- | --- | --- |
| 原 v1 请求 | 支持 | 保持原输出格式 |
| inspect 或 verify 的 quality 为 true | 不传 | 按需另写 quality-input.json，未采集或中断不补零 |
| replay 或 verify 的 tags | 不传 | 非空数组，最多 16 项，英文小写字母、数字和单连字符分段。去前后空白、转小写、排序、去重。人工包定义保留原标签 |
| 自动简介 | 沿用上游 description | 相同。人工请求覆盖限 120 字，原文按包定义上限 1024 字校验，不强制翻译或截短 |

动态计数只随独立的 version 1 文件输出。rows 按 repository_id、observed_at 与同轮 replay.json 对齐，created_at 取仓库创建时间。releases 和 assets 按 release_id 和 asset_id 关联。download_count 缺失代表未知，零是有效值。文件不进入单包或公开目录，不单独作为可投稿凭证。旧工具锁未更新前不传新字段。
