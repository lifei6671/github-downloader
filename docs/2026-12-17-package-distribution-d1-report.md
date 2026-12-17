# D1 验收与 D2 交接

2026-12-17 在 Windows AMD64 和隔离的 Debian AMD64 上完成本地预览验收。对应[实施计划](2026-12-17-package-distribution-d1-d2-plan.md)。本次客户端验证到共享读取入口 [catalog.Read](../internal/catalog/validate.go)，未接入桌面订阅、同步、下载及发布流程。

## 可复查的交付

主仓库本机目录 `build/registry-d1/` 保存原件和 `D1-handoff.zip`。该目录由 Git 忽略，换机前需单独保留压缩包。解压后的 `source/` 是冻结的元数据仓库输入，`samples/` 是协议夹具。`bin/` 存放工具，`preview-lock.json` 和 `bin/SHA256SUMS` 仅用于本次交接。禁止把工具、预览锁、候选文件或回放输入提交到源仓库。正式锁和公开取件留到 D2-01。

| 对象 | 可核对的基线 |
| --- | --- |
| 主仓库 | 1d94f0f95789442867149dcb8f2ffe07aadb305cfd40eac34088e9425882ee31 加工作区。起点已有方案、索引和本计划，未提交 |
| 元数据仓库 | d7ec02fb4d2b7aed1bcb7a27aa21f4a158cba01639f7d850f3be2dbf29e1cf23 加工作区。catalog_id 固定为 96893f84-8b64-4537-aec9-70cef06f4ec2 |
| 两仓工作区文件摘要表 inventory.json | `52ff72e82d6abd82d36f8a5688262b7b60f61f90e5856b7f67d9d37c4125ae0e`，包含 35 个主仓库代码及样本文件和 39 个元数据仓库文件。主仓库文档单独管理 |
| 工具 | `0.4.0-d1.preview`，来自 mygo.json 的 0.4.0。version 输出的 commit 为构建基线，dirty 见预览锁。单凭该提交无法复原未提交实现 |
| 兼容组合 | schema_version 1、match_version 1。此次 0.4.0 工作区支持 v1，源头省略最低版本。未验证已公开发行的旧客户端可直接使用 |
| 脱敏事实 facts.json | `86f92302fc6946d20a54f4f64c19b7a7d58be7097366d2a7c090e1ef34dab216` |
| 候选 catalog.json | revision 1，2026-12-17T10:07:23Z，35,390 字节，SHA-256 为 `2ed84716d58f87a4f57ef3982ebbbe5aa076b8b90fd97ff8bc4d8042446d896c` |

D2 固定使用上述候选字节。`artifacts.json` 列出交接数据和工具哈希。下载或解压后先从本记录独立比对目标平台文件 SHA-256，再赋予执行权限并运行 version。名称为 `github-downloader-registry-0.4.0-d1.preview-` 加下表后缀。

| 文件后缀 | SHA-256 | 验证 |
| --- | --- | --- |
| linux-amd64 | `4f9f3377d87435bdb74f413fb9788ffdd71b529e668dcf921c951c61ac65c49e` | WSL Debian x86_64 实跑。新网络命名空间断网，挂载遮蔽主仓库和 Windows 用户目录，无 Go |
| windows-amd64.exe | `7df3ad60b71266415e2de8a5611f48f60d6b92b436b06ffdc71fbecd32d43ccc` | Windows 实跑，含官方接口采集与容量验证 |
| darwin-universal | `a8fdda59109d6386c4faf03844aa031dbbe353634e7deed8230777ba58056810` | 交叉构建 amd64、arm64 并组装 Mach-O Universal，校验架构、偏移、对齐及两切片逐字节一致，未在 macOS 启动、签名或公证 |

使用 Go 1.27.5，CGO_ENABLED=0，针对各 GOOS/GOARCH 编译 `./cmd/registry`，参数 `-trimpath -buildvcs=false`。链接参数 `-s -w` 与 `-X main.toolVersion=... -X main.commit=... -X main.platform=...` 取上表值。Darwin 两个切片的 platform 均填 darwin-universal。没有注入桌面凭据或更新签名，检查制品未发现密钥模式、环境秘密值或 MyGo。沿用主仓库 go.mod 及 [第三方许可记录](../THIRD_PARTY_NOTICES.md)，无新增模块。共享网络和 GitHub 包仍间接链接 SQLite、系统密钥库等依赖，工具不打开桌面数据库或读取桌面账户。

## 工具运行约定

`version` 输出一组版本、提交、平台与兼容组合。`validate` 参数为源树根目录或完整清单。目录校验的 bytes 只合计紧凑源头及各单包，最终体积和摘要看 build 或完整清单校验。`resolve` 仅在显式传入 `--online` 时只读访问官方 API，可从进程环境读取 GITHUB_TOKEN。离线输入必须来自受信任的采集记录，不能凭投稿提供的事实证明官方身份。`build` 校验同源、前版摘要、各包定义及展示摘要，再回读完整文件。`diff` 比较头部、定义、展示与移除，忽略单独的观察时间变动。

命令成功在标准输出写一份 JSON。输入错误、身份核验失败阻断新包、输出路径已存在等情况向标准错误输出诊断并退出 1。未变更正常退出 0。临时失败和已确认的身份变化分别列在 retry、identity_changed。输出使用新文件名。初次聚合显式写 `--init`，后续 resolve 和 build 在同一参数位置传入相同的上版文件。轮检调度、持久游标及写 Git 的工作流在 D2 验收。

在解压目录中，令 `tool` 指向已验的可执行文件，使用新输出文件名做离线复核。无需检出主仓库、安装 Go 或登录。

```sh
"$tool" version
"$tool" validate source
"$tool" resolve source --init facts.json replay.json
"$tool" build source --init replay.json 2026-12-17T10:07:23Z replay-catalog.json
"$tool" validate replay-catalog.json
"$tool" diff catalog.json replay-catalog.json
cmp catalog.json replay-catalog.json
```

重新采集使用 `resolve source --init --online new-facts.json new-rows.json`，会读取当时的真实版本，不能覆盖固定样本。原始附件地址、凭据、API 正文、用户资料和本机路径不进入快照。包摘要取按 Go v1 结构字段顺序紧凑重编码的定义，不带换行。展示摘要同理，先将 observed_at 设为空串，保留键。文件摘要包含末尾单个 LF。独立复核脚本最初删掉观察时间键，发现差异后按置空约定重算，全部 31 项一致，未改动原样本。

## 实测覆盖

`facts.json` 按包记录官方仓库定位、策略、UTC 观察时间、版本、完整附件及可用的官方摘要。`rows.json` 对应每个模板的命中、冲突、未命中、去重结果和字节数。`comparison.json` 列出 31 个项目的逐项结果。核验 27 个 stable、3 个 include_prerelease、1 个 pinned。共 609 个附件，30 个 ready、1 个 no_release，53 个模板中 49 个 matched、3 个 ambiguous、1 个 no_match。

| 场景 | 实测或模拟记录 |
| --- | --- |
| 平台与格式 | ripgrep 的 aarch64 macOS 压缩包、OBS Studio 的 Windows x64、fzf 的 linux_amd64、Termux 的 arm64-v8a APK。jq 的无后缀文件保留空 format |
| 产品与构建 | LocalSend 分开桌面和 CLI，ShareX 区分便携和安装，OBS 排除 PDBs，Termux 显式调试构建。归档规则不收校验旁件 |
| 歧义 | NewPipe 两种签名 APK、PowerShell 三种 Linux x64 压缩包、KeePassXC 两个 AppImage 均保留冲突，没有猜选 |
| 发行策略 | scrcpy v5.1 固定 Release 478997326，锁定附件 867802951。Neovim 取 nightly 精确组。另只读核对 v0.10.3 的 nvim-linux64.tar.gz 与 v0.10.4、v0.11.0 的 nvim-linux-x86_64.tar.gz。日期及非标准 tag 按原文保留 |
| 空值和截取 | torvalds/linux 无发行版。AntennaPod 确认零附件并显示 no_match，coturn 有发布无模板，GoogleTest 仅浏览。yq 的 24 个归档只展示 3 项 |
| 故障注入 | TestLivePagination 模拟次页冲突、上传未完成、缺大小、超时和身份替换。TestLock 覆盖删除、替换、改名、大小、摘要冲突。TestChannel 模拟草稿跨页与中断。以上异常未计入真实项目数 |
| 交接失败 | linux-gate.log 中错误摘要的 FAILED 为故意注入，缺文件和错误摘要均未运行工具。平台、版本、协议、提交不符只运行 version。非法定义、大小写冲突、链接及 FIFO 被拒绝 |
| 重放 | linux-replay.log 记录倒序重建目录、同版再次构建、失败无部分文件。initial.json 记录首次差异，diff.json 为无变化。两端 rows 字节一致 |

三方对照使用同一份公开事实，重建离线 HTTP 响应，运行从基线归档提取的旧 GitHub 与 assetmatch 包、当前包和实测工具。旧入口没有版本组和锁定集合，输入投影按人工核对的 nightly 组与 scrcpy 允许范围提供。`inputs.json` 和 `compare.go` 可复查投影与对照，before.json、current.json 字节相同。逐项检查版本 ID 和 tag、附件 ID、冲突、漏选与字节数，未发现未解释差异。真实输入保留已选版本，不含历史整页，跨页顺序使用独立固定测试。`readback.go` 调用共享读取入口，回读后再核对分类、包 ID、样例及三类摘要。这些 Go 辅助文件仅供主仓库验收，元数据仓库回放无需使用。

| 计量 | 结果 |
| --- | --- |
| 紧凑包定义加展示 | 平均 1,123.32 字节，最大 LocalSend 1,717 字节。按整份文件均摊为 1,141.61 字节 |
| 包数 | 799 无预警，800 预警，1,000 接受，1,001 拒绝。容量分别测试，见 capacity.log |
| 字节数 | 600 包紧凑合成文件，6,710,886 无预警，6,710,887 预警，8,388,608 接受，8,388,609 拒绝。见 compact.log |

`gofmt -l .` 无输出，`go vet ./...`、`go test ./...`、`go test -race ./internal/... ./cmd/registry` 和 FuzzRead 短时模糊测试通过。Windows 下载 CLI 和 MyGo beta.13 桌面 `build -skip-installer` 通过，输出放在独立 regression 目录。未下载、安装或执行任何上游附件，未创建远程分支、提交、推送或发布制品。
