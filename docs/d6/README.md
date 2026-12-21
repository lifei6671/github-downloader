# D6 离线验收

## 恢复方式

按 baseline.json 的 main.head、registry.head 和 catalog.commit 分别读取 Git 对象，工具和工作流 SHA-256 按 Git 原始字节复核。main 与 registry_existing 的 preexisting 是开始时已改文件的工作区字节摘要，null 表示已删除。本机主仓 Git 私有目录下的 d6-main-start.zip 和 d6-registry_existing-start.zip 仅保存对应原文件，恢复时在临时副本中对照，不覆盖当前工作区。软件源原分支未参与开发。独立工作树以 registry.head 为起点。

catalog-v9.json 是公开目录原件，包含全部定义、发布策略、附件模板和 display。migration.json 以数字 ID 字符串索引差异，browse_only 表示没有安装模板。对照时先检查 ID 唯一和集合差，再比较 owner/name 识别转移，最后检查其他字段。变动项需另审。

## 判定协议 v1

decisions.json 第一项演示修订 9 已收录的 CodeNomad，第二项是虚构候选。资格、分类建议、质量、投稿动作分别产出。策略摘要绑定基线，分类字典单独绑定。分类分只用于判断分类，质量分只用于同一版本、同一次扫描中技术合格且证据完整的候选排序。人工已审核项不计分。只出报告永远不能写入。排序键为质量降序、可比平台增量降序、达到 500 Star 优先、十进制数字 ID 升序。

扫描开始时间固定为 UTC 秒，缺失用 null，真实 0 保留。缺项只报已知区间，不能进入排序。自动标签先去首尾空白、小写化和同义词归并，再去重按 ASCII 升序排列，最多 16 项。人工标签原样保留。结果摘要排除自身 result_sha256，键递归排序，UTF-8 JSON 不转义中文，无多余空白或结尾换行，数值仅整数。仅内部报告使用这些字段，公开目录保持 v1。

## 本地回放

在主仓根目录运行 `python docs/d6/replay.py`。加 `--preview 新文件路径` 可输出仅在内存替换分类和标签后的 v1 测试目录。该文件沿用基线修订，仅供离线验证，禁止发布。三项历史算例只采用原方案记录的观测时刻、创建日、近期维护范围、三项代表计数、发布日期数和全覆盖结论，没有虚构逐附件 ID 或精确时间。[切换矩阵](modes.md)适用于两仓。

## Windows 商城验收

- `go test -tags catalogwindow ./internal/ui -run TestNativeMarketClasses` 的 [修订 9 重新分组预览](preview/catalog-windows-zh-Hans-market-preview.png) 和 [全类压力样本](preview/catalog-windows-en-market-all.png) 均使用 Windows MyGo 原生窗口。第二份为人工分配的 18 类布局测试，不代表真实分类。应用主图缺失时显示首字母。
- 设置 STITCH_PREVIEW 为本目录下 preview 的绝对路径，运行 `go test ./internal/ui -run TestMarketClassLayout`。内容区宽度等于窗口扣除左右边距。[简中浅色 125% 宽栏](preview/market-preview-zh-Hans.png)、[窄菜单](preview/market-menu-zh-Hans.png)、[英文深色 150% 宽栏](preview/market-all-en.png)、[窄菜单](preview/market-menu-en.png) 使用 MyGo 测试器，未改操作系统缩放。1000 DIP 显示 208 DIP 侧栏、36 DIP 行，999 DIP 使用可滚动菜单。长名称省略，计数完整。聚焦分类后 Enter 选择，窄菜单方向键与 Esc 关闭保留原选择。TestCatalogViews 验证滚动后进出详情的位置。
- Windows 受影响四包 go test 与 go vet 已通过。macOS 尚未运行，发布前需单独复查。没有把离线预览写入用户缓存或正式软件源。

## 阶段 1～5 交付记录

2026-12-20 在 Windows 本地验证。源仓使用独立工作树 `../github-downloader-registry-d6`，HEAD 保持 [09ecbf4](https://github.com/lifei6671/github-downloader-registry/tree/09ecbf43baeee9084ffe43c16de68ec402f3d7da8bf68dd6d4b15d99b7a63b43)。原软件源工作区的 32 条已有变动原样保留。两个开发工作区均未暂存、提交或推送。

| 范围 | 本地验证 | 结果 |
| --- | --- | --- |
| 主仓 | 对 `./cmd/... ./internal/... ./locales/... ./scripts/... ./tests/...` 依次执行 go vet、go build、go test | 五个源码目录全部通过。直接运行 `go vet ./...` 会扫描到 Git 忽略的 build/registry-refresh-1220，里面的两个旧临时测试文件包名不同，故明确列出源码目录，保留旧文件 |
| 竞态 | `go test -race` 定向覆盖 app、ui、store、catalog、github、network、cmd/registry | 商城、快照切换、恢复个人分类、发现回放、证据隔离、分页及预算测试通过 |
| 软件源 | 在独立工作树运行 `python -m unittest discover -s automation` | 69 项通过。使用模拟 GitHub 交互，无实际写入。工作流文件未修改 |
| 版本兼容 | [0.4.5 与本地候选版的比较](compatibility.json) | 锁定 Windows 实物按 SHA-256 和 version 复核，候选标识 dev。7 组命令和输出文件逐项比较，健康检查排除工具标识并以运行开始为相对时间基准 |
| 跨仓 | [联调脚本](integration.py) | 四版、双产品、长英文简介、规范标签、v1 校验与构建、质量 95 分和排序均通过。使用合成计数和时间，未请求真实上游或调用模型 |

### 复现联调

在主仓根目录运行以下 PowerShell 命令。输入固定为主仓测试样本，独立软件源工作树提供审核策略与分类规则。临时定义和目录只在测试目录生成。

```powershell
go build -o build/d6/candidate.exe ./cmd/registry
python docs/d6/replay.py
python docs/d6/integration.py build/d6/candidate.exe ../github-downloader-registry-d6
```

### 当前边界

主任务 32/48。[阶段 6](stage6.md)已完成 0.4.6 正式发布、软件源工具锁升级、双 report 上线与手动只读试跑。2026-12-21 首轮定时运行时，软件源已迁移 34 份定义，分类生效，评分仅出报告。#17 搜索不完整，未生成对照报告和草稿 PR，D6-33 未通过，有效观察日 0。尚未完成独立盲审和 macOS 原生窗口验收。质量排序仍待观察和审批。自动翻译、自动修复、自动合并均未启用。
