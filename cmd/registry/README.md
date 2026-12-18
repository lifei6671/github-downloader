# Registry CLI 的候选发现

`discover TREE REQUEST RESULT` 读取维护目录和 UTF-8 JSON 请求。RESULT 是不存在的新目录，父目录须存在。成功时标准输出为摘要，详细结果在 report.json，完整样本可复用为 replay.json，核验通过的单包按 packages/owner/repo.json 分开保存。拒绝覆盖、无效结构、未知格式、越界参数、协议不兼容及无法完整落盘的输出，非零退出且不能提交。stderr 仅用于诊断。输入和报告各最多 8 MiB，单包 256 KiB。不要在源仓生产目录内生成结果。

| 用途 | 请求字段 | 行为 |
| --- | --- | --- |
| 本地 | version 为 1，mode 为 inspect，repositories 为公开仓库定位数组 | 支持 owner/repo 和完整 https://github.com/owner/repo。也可用 UTF-8 文本名单或 Radar 的 JSON 列表（items 中的 fullName 或 htmlUrl，忽略 id、nextCursor 和其余字段）作为 CLI 输入。未核对投稿历史 |
| 批量 | mode 为 search，topic、page 和 order 分别指定一个主题、页码和 stars、created、updated，另可传 since 日期 | 只返回候选元数据，源仓负责调度、去重和名额。inspect 每轮最多 100 个仓库 |
| 回放 | mode 为 replay，samples 是观察样本数组 | 完全离线。从各版官方附件独立选择目标并复核实际命中。样本缺口保留，不能当成官方凭证 |
| 复验 | mode 为 verify，repositories 仅一个，candidate 为单包定义，同时传入审核过的 category_id。采用整理文案时还要传入 description | 重新联网采集、核验数字身份、定义和命中证据。由源仓再比较基线、历史状态和 evidence 指纹 |

空结果正常退出。单项 manual、existing、deferred、invalid 均不得自动投稿。ready 仍须通过源仓对账。cooldown 为全局下次可尝试的 Unix 时间。只有完整四版并通过逐版集合比较的模板可以自动投稿。category_id 是维护者选定的已有分类。topics 映射缺失时不猜测分类。选填 description 只用于已校验文案。本地指定 asset_ids 或 browse 仅供人工审核。ready 仅说明单包通过，自动投稿还须用发布基线执行 resolve、build 和 diff 校验最终含 display 的容量。不能把上游命令、下载 URL、缓存凭据或 PR 内容传给执行环境。

测试四版样本见 [discovery.json](../../internal/catalog/testdata/discovery.json)。在项目根目录用 `go run ./cmd/registry discover ../github-downloader-registry internal/catalog/testdata/discovery.json build/preview` 离线生成。生产作业只用已验锁的正式二进制。
