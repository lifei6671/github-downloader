# D6 阶段 6 本地验收与线上记录

2026-12-20，Windows。对应[联合实施计划](../2026-12-20-market-classification-quality-plan.md#stage-6)的 D6-31 至 D6-33。候选版演练与正式发行分别记录。手动试跑不计入定时观察日和盲审。

## 0.4.6 候选版

发行工作流从 mygo.json 读取统一版本。与客户端最低版本判断同步更新，继续接受 0.4.0 至 0.4.5，目录和匹配协议仍为 1。下表使用未提交工作区，候选工具输出的 commit 为 `local-93e7f09-dirty`，不能写入正式锁。文件位于 Git 忽略的 `build/d6/local-0.4.6/`。

| 平台 | 本次验证 | 本地文件 SHA-256 |
| --- | --- | --- |
| Windows amd64 | 原生 version、validate、离线跨仓联调 | `de80084d860ff5c98060c4a7802556ff487dc9a209dfc1efda0c2272393fc959` |
| Linux amd64 | WSL Ubuntu 22.04 执行 version 和 validate | `a61d20f665e08d9da041bd4fbf3fa282fbf6b736952278f428dd5a9d7a99283e` |
| macOS amd64 | 仅交叉编译 | `d5a1857054fe7ab9f8e73e229f211b2e6372dd99dedd38fd7a32fb584f2f38c4` |
| macOS arm64 | 仅交叉编译 | `ac0fb4f3a9aa40e28c4be509789c8319305bd1bf6fa8230ad160e69e3f3fba46` |

从 [v0.4.5](https://github.com/lifei6671/github-downloader/releases/tag/v0.4.5) 重新下载 Windows 实物，执行前核对 D6 锁中的 SHA-256 `93fcf0bd39fbab6d44d93557d7339ac23a1c6b131cb213f38b314e7ffca4ad08`。version 的 commit 与锁一致。旧版与新候选均读出修订 9 的 34 个包，目录摘要为 `14d440f883a3c2fc3254a07a9abf6ba232c56a85c6b95e1e241633b6a6f420fc`。两个 Windows 版本也分别通过 D6 工作树的 34 个源定义校验。

## 只读验证

- 在独立软件源工作树的 `automation/test_comparison.py` 中，固定扫描、复验与历史输入。关闭、分类报告、质量报告和双报告的候选顺序、审核结果、剩余请求、队列和写入条件一致。报告不含 plans 或 pool，不经由 submit。负下载量、文本、小数或溢出值按计数缺失处理，真实零值保留。分类冲突仍单独标记待人工确认，质量名次不代表投稿资格。整份采样缺失时不推算排名，独立分类计算异常时原审核仍可复查。
- [离线联调](integration.py)使用 0.4.6 生成定义、回放四版命中、解析并试聚合，再由软件源对目录副本做拟迁移。两个合成项目 987654321 和 987654322 都由原规则归为 cli，模拟分类均为 editors。原序分别为 75 和 95 分，模拟顺序反转，原报告保持逐字段相等。下载计数、创建时间及候选身份是测试输入，没有真实投稿或 API 观测。
- 新增的只读作业 compare 与 submit 分别依赖 review。只读作业无投稿凭据，也不写生产状态。正式手动 discover 即使有合格项也输出 ready=false。连续模拟成功的定时与手动运行，恢复定时游标、队列及 evaluated，保留较晚的真实冷却。
- 主仓五个源码目录的 go test、go vet 和 go build 通过，internal/github、internal/catalog 和 cmd/registry 的竞态测试通过。软件源 91 项测试及 actionlint 通过。在内存中模拟升级后的工具版本及已迁移分类字典，off、report、active 两两组合各执行 91 项。34 款开发回放仍为自动 24 款、正确 24 款、仅建议 7 款、未决 3 款。

## 复现与正式交付边界

在主仓根目录用 PowerShell 复现 Windows 候选。软件源使用同级独立工作树，构建命令不会更改任何正式锁。

```powershell
$v = (Get-Content mygo.json -Raw | ConvertFrom-Json).version
$sha = "local-$(git rev-parse --short HEAD)-dirty"
$tool = "build/d6/local-$v/github-downloader-registry-$v-windows-amd64.exe"
$env:CGO_ENABLED = "0"
go build -trimpath -buildvcs=false -ldflags "-s -w -X main.toolVersion=$v -X main.commit=$sha -X main.platform=windows-amd64" -o $tool ./cmd/registry
& $tool version
& $tool validate docs/d6/catalog-v9.json
python -B -X utf8 docs/d6/integration.py $tool ../github-downloader-registry-d6
Push-Location ../github-downloader-registry-d6
python -B -X utf8 -m unittest discover -s automation
python -B -X utf8 automation/market_replay.py
actionlint .github/workflows/discover.yml
Pop-Location
```

## 31c 正式发布和兼容验证

2026-12-20 北京时间 22:08，主仓 [PR #19](https://github.com/lifei6671/github-downloader/pull/19) 合入的 `2f6650088acc9a740ec363617806d54cd861c7b8de347d8fbbb7e5779bc2a817` 已发布为 [v0.4.6](https://github.com/lifei6671/github-downloader/releases/tag/v0.4.6)。只包含 CLI、配套依赖、版本及回归测试。商城客户端改版和分类迁移继续独立验收。

[发布流水线](https://github.com/lifei6671/github-downloader/actions/runs/50633357112) 8 个作业通过。草稿 19 项附件逐件核对，18 项内容与 SHA256SUMS 一致，两个平台完整更新包及从 0.4.3、0.4.4、0.4.5 升级的增量包均通过双签名验证。macOS 为临时签名，未经 Apple 公证。正式发布后回下载三平台 CLI，分别与草稿、构建记录、发布摘要及 SHA256SUMS 核对。

| 平台 | SHA-256 |
| --- | --- |
| windows-amd64 | `aa37e337bba6afd441cd56fbedbc5b80908034db3936540299d23b516db25678` |
| linux-amd64 | `f133a5bd461f8f6e1c1e66e188d2e94ebb6feee969e1d909f452fa13dbb9cfc8` |
| darwin-universal | `f0f6a6d9376636d0345b1d6fa81f0ba5d422918f31885c34aa42c63cc2a2b23f` |

Windows 下对比两版正式 CLI 的源定义、目录、样例、回放、构建与差异结果，均一致。Linux 实物在 WSL 验证版本、提交和目录。macOS 由发行作业验证，另核对通用版两种架构。v1 目录 revision 9 共 34 包，52,139 字节，SHA-256 为 `14d440f883a3c2fc3254a07a9abf6ba232c56a85c6b95e1e241633b6a6f420fc`。

[软件源 PR #27](https://github.com/lifei6671/github-downloader-registry/pull/27) 仅更新工具锁。51 项测试通过，独立审查 1/1。[维护校验](https://github.com/lifei6671/github-downloader-registry/actions/runs/50635521715) 绑定该 PR 的完整提交。合入 `2e478dc2` 后的[目录构建](https://github.com/lifei6671/github-downloader-registry/actions/runs/50635594023)中 generate、stage 成功，changed=false，按设计跳过 attest、publish，未写入新目录。

## 33b 线上报告

[软件源 PR #28](https://github.com/lifei6671/github-downloader-registry/pull/28) 在正式锁上进行独立复审，覆盖 29/29 个文件。92 项测试、actionlint、34 款回放和正式 CLI 四版联调通过。普通投稿检查要求单包变更，两个维护 PR 均由专用流程核验。[维护校验](https://github.com/lifei6671/github-downloader-registry/actions/runs/50635852406) 通过后，默认分支合入 `e97626ae742955c06f8ea063571e6a5e6f958199f783cebc59ca479a59cfd3a5`。分类与质量模式均为 `report`。保留原投稿条件、名额和顺序。未开启模型调用、自动修复或自动合并。

[合并后的目录构建](https://github.com/lifei6671/github-downloader-registry/actions/runs/50635936372)成功，changed=false，仍为修订 9。试跑前后 master 与 catalog 提交保持不变。

### 默认分支手动试跑 #13

北京时间 2026-12-20 22:14:40 至 22:19:45，[Discover packages #13](https://github.com/lifei6671/github-downloader-registry/actions/runs/50636034035)，workflow_dispatch，首次运行。未指定测试 ID。scan、review、compare 均成功，逐步确认无隐式失败。model、submit 均跳过。累计 206 次请求，剩余 264，无冷却，无模型调用，无新增 PR。试跑前后最新 PR 均为 #28。

- 策略 SHA-256 为 `a6f146b385c03774cb287b9efc047b2823acb5fb254601420a29875fcc436a1a`。工具锁 SHA-256 为 `682fc97377c67cb484d6f5bf086dd1f5f7c46016580e6732ae05a6172d21ace6`。
- 目录提交为 `989352c4a7f7cd6f985b23340a3357be155acf63aa7544eff9d5c3a20dc66312`，冻结快照与 31c 的目录摘要一致。已复核 34 个已收录 ID、28 条 PR 历史记录。
- 搜索返回 1,150 条，队列输入 100 个。实际检查 6 个，1 个暂缓，2 个转人工，3 个复验通过，剩余 94 个。5 份有分类输入的样本中 2 个自动给类，其余证据不足。该批没有独立人工真值，不能据此推算准确率。
- 逐条验证 3 份定义的摘要、原分类证据、试聚合和四版附件单一命中，共 96 项模板与版本组合。正式计划保持原顺序，不附带模拟分数。下表按正式计划顺序列出，只读对照均有完整观测。评分与分类分别判断。

| 候选 | 原分类 | 模拟分类 | 质量分 | 模拟结果 |
| --- | --- | --- | ---: | --- |
| [Real](https://github.com/RazinAleksandr/real-app) | development | ai | 58 | 观察 |
| [spotatui](https://github.com/LargeModGames/spotatui) | cli | audio | 100 | 第 2 |
| [SimpMusic](https://github.com/maxrave-dev/SimpMusic) | mobile | 待人工确认 | 100 | 第 1，仅按质量排名 |

原流程中 scoreable 为 0，分数只保存在 discovery-comparison，未写入正式 plans。报告不替代收录决定。Real 本次未上架，原定时投稿仍可能生成草稿。

### 产物和恢复

下载全部 5 个归档，逐项比对 GitHub 返回的 SHA-256。本地保存在 Git 忽略的 `build/d6/online-50636034035/`，含 manifest.json、discovery-scan、discovery-state、discovery-report、discovery-comparison、model-input 五份 ZIP。仅有模型输入文件，未调用模型。核对扫描、报告、状态及对照的运行标识、工具、策略和目录。回放使用上述合入提交的 Git 原始 LF 字节，Windows 导出时为单次 git archive 命令设置 `-c core.autocrlf=false -c core.eol=lf`。独立重算 comparison.json 与线上结果逐字节一致，SHA-256 为 `b9eeae171615c90e6844a100e39aaee2fa2c4b30965a92e88ab48a175d135752`。

用正式恢复函数读取真实 GitHub 检查点，模拟下一次运行的恢复步骤。手动游标 12，恢复为 0，未继承手动队列、已评估 ID 或历史。新锁和策略尚无匹配的定时检查点。手动试跑不占用投稿名额，不计有效观察日。

### 首轮真实定时运行 #17 未通过

北京时间 2026-12-21 13:44:47 至 13:47:11，[Discover packages #17](https://github.com/lifei6671/github-downloader-registry/actions/runs/50737562500) 由 master 的 `17 0 * * *` 触发，事件为 schedule，attempt 1。#14～#16 均为手动运行，未计入定时验收。首次定时任务使用 [#30 迁移后的 34 款应用](https://github.com/lifei6671/github-downloader-registry/pull/30) 和 [#31 的分类策略](https://github.com/lifei6671/github-downloader-registry/pull/31)，分类已生效，质量评分仅出报告。

| 核验项 | 结果 |
| --- | --- |
| [扫描](https://github.com/lifei6671/github-downloader-registry/actions/runs/50737562500/job/156565155927) | 搜索请求返回 `attempt=1 elapsed_ms=3 stage=dns_failed cause=other status=0`，未收到 HTTP 响应。具体 DNS 失败原因未记录。扫描标记 `incomplete_pages=1`、`incomplete=1`，请求预算剩余 378，无冷却 |
| [复验](https://github.com/lifei6671/github-downloader-registry/actions/runs/50737562500/job/156565892135) | 输入、分类决策、复验通过数均为 0，无可用的应用分类结果。游标 0，已评估 ID 为空 |
| [质量对照](https://github.com/lifei6671/github-downloader-registry/actions/runs/50737562500/job/156566020613) | `automation/comparison.py:59` 拒绝不完整输入，报 `ValueError: incomplete scan`，没有 discovery-comparison 产物。作业配置了 `continue-on-error: true`，因此整个工作流显示成功 |
| 草稿投稿 | submit 跳过，plans 为空，submitted 为 0。GitHub 最新 PR 仍为 #31，未生成草稿，3 个名额均未使用。模型作业跳过 |

已下载并核对 GitHub 提供的 4 个 ZIP 摘要，保存在本地 `build/d6/online-50737562500/`，含 manifest.json、discovery-scan、discovery-state、discovery-report 和 model-input。用该提交与原始扫描、复验文件离线回放，复现相同的 incomplete scan，未生成评分或排名。

| 绑定项 | 值 |
| --- | --- |
| 软件源提交 | `c53c81df656ef736ba8633acf48733dd077bf0b468f1643614328bf6a5c96218` |
| 策略 SHA-256 | `546897828b9c625aeaf7e1827a86359a896a367f005e6f1f3de31cc2b83939ca` |
| 0.4.6 工具锁 SHA-256 | `682fc97377c67cb484d6f5bf086dd1f5f7c46016580e6732ae05a6172d21ace6` |
| 目录修订 11 快照 SHA-256 | `04b7c1ce2d7a234f49106ebcbfa7e85f0ec9027f7b40bd219c487511eafc48b7` |

本轮不计有效观察日。D6-33 和 33b-3 保持未勾选。后续需用新的真实定时运行核对分类和评分，再逐包比对正式 plans 与实际草稿 PR。手动运行和重跑旧任务均不能替代。

### 0.4.7 修复与上线

2026-12-21。[主仓 #20](https://github.com/lifei6671/github-downloader/pull/20) 和 [v0.4.7](https://github.com/lifei6671/github-downloader/releases/tag/v0.4.7) 修复只读 GET 的 DNS 重试分类。#17 的旧日志不能确定解析器返回了哪一种错误。0.4.6 对未标记临时、超时或域名不存在的解析器错误和无可用地址都可能记录 other，未命中重试条件。0.4.7 分别记录 resolver_error 和 no_usable_address。两者沿用原请求间隔、截止时间、冷却和最多两次尝试，每次都过滤地址。域名不存在、取消、证书错误不重试。

- 主仓 Windows 本地 go vet、完整测试、构建和网络、目录、CLI 定向竞态测试通过。[双平台 CI](https://github.com/lifei6671/github-downloader/actions/runs/50741430788) 和[正式构建](https://github.com/lifei6671/github-downloader/actions/runs/50743183796)通过。19 项草稿附件、完整与三个来源版本增量包双签名核对通过。三平台 CLI 正式下载摘要与构建日志和 SHA256SUMS 一致，0.4.6 与 0.4.7 回读修订 11 的 34 款应用及离线回放结果一致。
- [软件源 #32](https://github.com/lifei6671/github-downloader-registry/pull/32) 在 review 保存产物后确认完整性，失败时阻止后续投稿并显示原因。独立对照作业失败会使工作流标红，仍需单独核对投稿。软件源 94 项测试、actionlint、34 应用回放通过。复用 #17 报告时退出码为 1，显示搜索分页不完整。使用 #13 完整报告时退出码为 0。
- [软件源 #33](https://github.com/lifei6671/github-downloader-registry/pull/33) 仅升级工具锁，合入 `e0377066669b537ffb0580064b56e24785922d7adb7afa72a7ac32d1baa0d859`，锁 SHA-256 为 `9f461b587e2a4dcee00740bb7c5ed9c06576f1ee05eea6ef7bd16b4efe151232`。[发布任务](https://github.com/lifei6671/github-downloader-registry/actions/runs/50746060458)成功，目录修订 11 未变化。上述验证不计入有效观察日。
