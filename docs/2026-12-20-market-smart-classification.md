# 商城分类体系与智能分类

2026-12-20，待评审。范围为官方商城、软件源发现和投稿审核。当前没有迁移线上数据，也没有启用新分类器。

**建议每款应用只占一个主分类，用途标签补充检索，系统和架构沿用现有筛选。** 预设 18 类，按当前目录展示 15 类。现有 34 款应用中 27 款变更主分类，7 款沿用原 ID。分类由维护者最终确认，质量评分只决定审核优先级。

- [分类与图标预览](#icons)
- [34 款应用迁移清单](#migration)
- [智能分类判定](#rules)
- [与收录质量评分配合](#quality)
- [交付顺序与验收](#rollout)

## 1. 现状和设计目标

基线为[官方目录修订版 9](https://github.com/lifei6671/github-downloader-registry/blob/989352c4a7f7cd6f985b23340a3357be155acf63aa7544eff9d5c3a20dc66312/catalog.json)和[本次核对的维护策略](https://github.com/lifei6671/github-downloader-registry/blob/09ecbf43baeee9084ffe43c16de68ec402f3d7da8bf68dd6d4b15d99b7a63b43/automation/policy.json)。

| 当前位置 | 观察 | 对应决策 |
| --- | --- | --- |
| 软件源 | 命令行工具 13、开发工具 6、网络与传输 5、系统工具 5、移动应用 3、多媒体 2。34 款均未提供包级标签 | 按用户想完成的任务分类。例如用 yt-dlp 下载视频，从下载工具找到它，同时可以搜 CLI |
| 候选发现 | 7 条 Topic 映射只覆盖 6 类，多个不同结果转人工。搜索主题和分类词典用途不同，模型当前关闭 | 搜索继续广泛召回。只用可解释的用途证据确定主分类，冲突不强猜 |
| 桌面端 | [宽栏及窄菜单](../internal/ui/market_filters.go)和[卡片元信息](../internal/ui/market.go)共用 `box-3`。包本身的图标另有来源 | 按分类 ID 选择本地线性图标。应用 Logo、分类符号、个人分类三条路径保持独立 |

[Stitch 列表稿](design/app-store/grid-light.png)和[对应 HTML](design/app-store/grid-light.html)使用横向分类按钮。按[当前 UI 规范](2026-12-13-ui-design.md)保留实际宽栏、窄菜单和详情弹窗，复用稿件的视觉层级，不恢复批量收录。只改商城内部筛选，不新增全局导航。

<a id="icons"></a>

## 2. 分类字典与图标预览

初版迁移后新增「教育与学习」，分类字典共 19 类。下表数量仍按修订版 9 的 34 款应用统计。小马错题本归入 `education`，用途标签为 `mistake-notebook`。自动分类将 `wrong-notebook` 识别为同一用途。

表中顺序就是拟发布顺序。分类 ID 为稳定英文键，中英文为客户端资源建议。图标列直接引用仓库里的 [Remix Icon 4.8.0](../internal/ui/icons/icons.go) 源文件，供辨认轮廓。显示色由原生主题决定。为避免新增依赖，部分前期建议的图形用现有素材替代，例如代码编辑器用笔形、截图用相机、远程控制用显示器。

| 预览 | 中文 / English | ID | 本地图标键 / Radix 色阶族 | 数量 | 分类边界 |
| --- | --- | --- | --- | ---: | --- |
| <img src="../internal/ui/icons/robot-2-line.svg" alt="AI 工具" width="20" height="20"> | AI 工具 / AI Tools | `ai` | `robot-2` / Violet | 1 | 以生成、推理或智能体交互为主。仅支持 MCP 不算 |
| <img src="../internal/ui/icons/code-s-slash-line.svg" alt="开发工具" width="20" height="20"> | 开发工具 / Development | `development` | `code-s-slash` / Blue | 6 | 开发环境、构建、测试、版本管理和结构化数据处理 |
| <img src="../internal/ui/icons/edit-line.svg" alt="代码编辑器" width="20" height="20"> | 代码编辑器 / Code Editors | `editors` | `edit` / Cyan | 2 | 以编辑代码为核心，终端形态也归此类 |
| <img src="../internal/ui/icons/terminal-line.svg" alt="终端与命令行" width="20" height="20"> | 终端与命令行 / Terminal & Shell | `cli` | `terminal` / Indigo | 4 | 终端、Shell、提示符与通用管道交互。仅有 CLI 不算 |
| <img src="../internal/ui/icons/settings-3-line.svg" alt="系统工具" width="20" height="20"> | 系统工具 / System Tools | `system` | `settings-3` / Slate | 2 | 操作系统、桌面管理与系统维护 |
| <img src="../internal/ui/icons/folder-line.svg" alt="文件管理" width="20" height="20"> | 文件管理 / File Management | `files` | `folder` / Amber | 5 | 文件浏览、定位、内容检索与目录导航 |
| <img src="../internal/ui/icons/folder-transfer-line.svg" alt="文件传输与同步" width="20" height="20"> | 文件传输与同步 / File Transfer & Sync | `transfer` | `folder-transfer` / Teal | 3 | 在设备或存储之间发送、同步和备份文件 |
| <img src="../internal/ui/icons/download-line.svg" alt="下载工具" width="20" height="20"> | 下载工具 / Download Managers | `downloads` | `download` / Blue | 1 | 从链接或内容站点保存资源 |
| <img src="../internal/ui/icons/global-line.svg" alt="网络工具" width="20" height="20"> | 网络工具 / Networking | `network` | `global` / Cyan | 1 | 网络服务、协议、代理与诊断 |
| <img src="../internal/ui/icons/computer-line.svg" alt="远程控制" width="20" height="20"> | 远程控制 / Remote Access | `remote` | `computer` / Indigo | 2 | 控制另一台设备或远程桌面，含手机投屏控制 |
| <img src="../internal/ui/icons/shield-check-line.svg" alt="安全与隐私" width="20" height="20"> | 安全与隐私 / Security & Privacy | `security` | `shield-check` / Green | 1 | 密码管理、身份验证和隐私保护 |
| <img src="../internal/ui/icons/music-2-line.svg" alt="音乐与音频" width="20" height="20"> | 音乐与音频 / Music & Audio | `audio` | `music-2` / Pink | 1 | 音乐、音频处理与播客 |
| <img src="../internal/ui/icons/movie-2-line.svg" alt="视频与直播" width="20" height="20"> | 视频与直播 / Video & Streaming | `video` | `movie-2` / Violet | 2 | 视频播放、制作和直播 |
| <img src="../internal/ui/icons/camera-line.svg" alt="截图与录屏" width="20" height="20"> | 截图与录屏 / Screen Capture | `capture` | `camera` / Orange | 1 | 屏幕截图、短录制、标注与分享 |
| <img src="../internal/ui/icons/palette-line.svg" alt="图像与设计" width="20" height="20"> | 图像与设计 / Graphics & Design | `design` | `palette` / Pink | 0 | 图像编辑、绘画和视觉设计 |
| <img src="../internal/ui/icons/file-text-line.svg" alt="办公与文档" width="20" height="20"> | 办公与文档 / Office & Documents | `documents` | `file-text` / Blue | 2 | 办公文档、阅读、排版与 Markdown 渲染 |
| <img src="../internal/ui/icons/speed-up-line.svg" alt="效率工具" width="20" height="20"> | 效率工具 / Productivity | `productivity` | `speed-up` / Orange | 0 | 启动器、剪贴板、任务和工作流自动化 |
| <img src="../internal/ui/icons/book-open-line.svg" alt="教育与学习" width="20" height="20"> | 教育与学习 / Education & Learning | `education` | `book-open` / Teal | 0 | 错题整理、练习复习和教学辅助 |
| <img src="../internal/ui/icons/gamepad-line.svg" alt="游戏与娱乐" width="20" height="20"> | 游戏与娱乐 / Games & Entertainment | `games` | `gamepad` / Green | 0 | 游戏、模拟器与游戏管理 |

### 2.1 使用同一套图形

- 在商城 UI 包内按稳定 ID 查名称资源、图标键和主题色。宽栏、窄菜单、卡片、详情分类标签共用。图标键省略 `-line.svg`，交给现有本地加载器。图标表只对已确认的官方源启用，远端只能提供分类 ID 和名称，不能指定 SVG 路径或任意颜色。
- “全部”用 `apps-2`。旧版 `mobile`、`media` 快照分别用 `android`、`play` 和原分类名。旧版 `network`、`cli` 与新字典共用 ID 但名称变化，先核对源名称，旧快照按旧含义展示。未知合法 ID 使用源名称和 `box-3`，未指定 ID 用本地化“未分类”。无效引用仍由目录校验拒绝。
- 侧栏与菜单图标 16 DIP，卡片与详情 13 DIP，光学居中，图形不可压缩，文字和计数分别对齐。默认图标采用对应 Radix 浅深主题第 11 阶，文字保持现有主题前景。选中项保留蓝色底和强调前景，菜单保留选中标识。宽度不足时优先保留图形和计数，名称截断后可看全名。图标随文字一起提供操作标签，不重复朗读。
- 卡片沿用中性分类标签。建议有 Star 或语言时也显示同一小图标，统一当前仅两者都缺失时才显示图标的分支。优先保留名称，极窄时允许隐藏标签内图形。实施时同步修订 UI 规范，避免固定高度卡片产生换行。应用主图仍优先用原图，缺图时沿用首字母，不以分类图案冒充应用图标。
- 分类超过可见高度时仅内部滚动。保留现有 208 DIP 栏宽、36 DIP 行高和小于 1000 DIP 切换窄菜单的规则。切换宽窄布局时保留选择、查询条件与列表位置，聚焦项滚动到可见位置。不引入新的装饰动效。

### 2.2 筛选与计数

先从完整快照建立可见分类集合，隐藏全目录没有应用的分类。按搜索、系统、架构、已收录状态过滤后计算各主分类数量，再应用当前主分类筛选。局部结果为 0 时保留该分类及当前选中状态，允许清除筛选，防止项目突然消失或跳到“全部”。辅助标签不重复计数。菜单与侧栏复用同一结果，两个入口的“全部”计数均等于筛选后各主类之和。

目录更新时按 ID 保持仍有效的选项，废弃或全局空分类回到“全部”，不猜测拆分类别的去向。更新失败继续使用上一份完整快照。已打开的下载确认和详情仍遵循原快照绑定。通过商城书签添加应用时保持[个人库导入规则](../internal/store/import_stars.go)，不自动新建或改写个人分类。

<a id="migration"></a>

## 3. 修订版 9 的逐包迁移

以数字仓库 ID 为准，完整包键为 `github:<ID>`。表中“用途标签”是拟写入 `tags` 的首个规范词，可增加少量经审核的次要用途词。旧分类 `mobile` 按用途拆到视频、终端和音频，`media` 拆到视频和截图。保留四个原有 ID，新增十四个，退役两个。图像与设计、效率工具、游戏与娱乐暂为空。

| 仓库 ID | 应用 | 原 ID | 新 ID | 用途标签 | 依据 |
| --- | --- | --- | --- | --- | --- |
| 1087925615 | CodeNomad | development | ai | `ai-coding` | OpenCode 会话及智能体工作区 |
| 1475861404 | Devtop | development | development | `local-development` | 本地开发服务管理，MCP 是附加能力 |
| 193526915 | Delta | cli | development | `git-diff` | 代码差异查看 |
| 212613049 | GitHub CLI | cli | development | `repository-management` | 管理仓库、议题与 PR |
| 39840932 | GoogleTest | development | development | `unit-testing` | C++ 单元测试 |
| 43225113 | yq | cli | development | `structured-data` | 处理 YAML 和 JSON |
| 5101141 | jq | cli | development | `structured-data` | 处理 JSON |
| 16408992 | Neovim | development | editors | `code-editor` | 代码编辑 |
| 268424739 | Helix | development | editors | `code-editor` | 终端代码编辑 |
| 13807606 | fzf | cli | cli | `fuzzy-finder` | 对任意文本流进行交互式筛选 |
| 178991158 | Starship | cli | cli | `shell-prompt` | 跨 Shell 提示符 |
| 44804216 | Termux | mobile | cli | `terminal-emulator` | Android 终端环境 |
| 49609581 | PowerShell | system | cli | `shell` | 命令行和脚本环境 |
| 184456251 | PowerToys | system | system | `desktop-utilities` | 桌面实用工具集 |
| 2325298 | Linux | system | system | `operating-system` | 内核源码，保留原浏览策略 |
| 130464961 | bat | cli | files | `file-viewer` | 带高亮的文件查看器 |
| 245166720 | zoxide | cli | files | `directory-navigation` | 按历史切换目录 |
| 53631945 | ripgrep | cli | files | `file-search` | 递归查找文件内容 |
| 671832156 | eza | cli | files | `directory-listing` | 浏览目录内容 |
| 90793418 | fd | cli | files | `file-search` | 按文件名和条件查找 |
| 14712850 | Syncthing | network | transfer | `file-sync` | 跨设备目录同步 |
| 17803236 | rclone | network | transfer | `file-sync` | 云存储同步和传输 |
| 578822531 | LocalSend | network | transfer | `file-transfer` | 局域网文件分享 |
| 307260205 | yt-dlp | cli | downloads | `video-downloader` | 保存音视频资源 |
| 39242894 | coturn | network | network | `turn-server` | TURN 和 STUN 网络服务 |
| 111583593 | scrcpy | system | remote | `device-control` | 投屏并控制 Android 设备 |
| 299354207 | RustDesk | network | remote | `remote-desktop` | 远程桌面 |
| 52729242 | KeePassXC | system | security | `password-manager` | 密码库管理 |
| 5244445 | AntennaPod | mobile | audio | `podcast-player` | 播客订阅与播放 |
| 13233158 | OBS Studio | media | video | `live-streaming` | 场景制作和直播为主，兼顾录屏 |
| 41889031 | NewPipe | mobile | video | `video-player` | 视频播放，Android 是平台 |
| 13428264 | ShareX | media | capture | `screenshot-tool` | 截图、录屏与分享 |
| 210702427 | Typst | development | documents | `typesetting` | 文档排版 |
| 219616873 | glow | cli | documents | `markdown-viewer` | 阅读 Markdown 文档 |

34 款定义都会增加标签。对 7 款主类不变的应用也要检查包摘要变化。迁移补丁仅允许改变源分类表和单包的 `category_id`、`tags`。名称、简介、仓库身份、发布策略、附件模板、仅浏览状态都保持原值。Real 不在基线清单，不能借迁移收录，也不由此写入永久拒绝名单。

### 3.1 标签与检索

1. 使用现有 [v1 类型](../internal/catalog/types.go)，不改公开协议。分类上限 64，每包标签上限 16。本方案的官方包建议 1 至 3 个用途词，另可附 `cli`、`gui` 等形态词。名称、小写英文键和中英文检索别名由同一个受审词表关联。既有第三方自由标签原样可搜，不进入官方评分。
2. 用途词可跨分类重复，但必须能说明具体任务。按 `file-sync`、`video-downloader` 等粒度校对，禁止把 `windows-app`、`tauri`、`rust` 或泛化的 `tools` 当用途。只有实为命令行程序才加形态词，例如 yt-dlp 使用 `video-downloader` 和 `cli`。平台和架构始终由实际附件或既有规则判定。
3. 复用[当前应用搜索](../internal/app/catalog.go)中的名称、简介、仓库和标签匹配，为商城增加本地分类名与用途词别名检索。比如“文件同步”命中 Syncthing 和 rclone，“播客”命中 AntennaPod。每次换快照或语言时构建一次查找表，不在滚动时逐行解析。首期无需在卡片堆叠标签或增加第二行筛选器。

<a id="rules"></a>

## 4. 智能分类判定

### 4.1 四级判定与证据

| 顺序 | 输入与决策 | 是否可自动带入草稿 |
| --- | --- | --- |
| P0 已审核定义 | 已合并包和人工投稿的分类、标签、简介优先。重新发现只报告差异。修改现有包须由维护者明确发起 | 不创建重复草稿，不覆盖人工值 |
| P1 精准主题 | 逐项精确匹配 GitHub Topics，归并同义词。只有一个明确用途且没有其他强冲突时直接选中 | 可以，仍要通过原有技术验证 |
| P2 多项证据 | 使用规范化后的主题、仓库短名和上游原始简介。按下节权重比较，低分或小分差转复核 | 符合门槛且无冲突才可以 |
| P3 可选模型 | 只为未决项给出已有分类 ID、用途词和引用短语，允许返回未知。未启用、超预算或建议冲突时继续人工核查 | 首期只写审核报告，不能单独授权投稿 |

**输入边界。** 搜索页仅用于候选排序。进入检查后以同一数字 ID 的最新官方元数据重判。对仓库短名、主题和简介分别规范化大小写及空白，英文按单词和连续短语匹配，保留 `C++` 等明确词组，中文使用词表中的完整短语。主题不做任意子串匹配，`cli` 不命中 `client`。框架、语言和平台只能充当辅助信息。README 内容不进入首期自动判定，避免把示例、依赖和安装命令当作产品功能。

下表为建议的首批强主题样例，按用途归并后参与计算。每个词只指向一个主类，同义词不能重复加分。主题映射与第 3 节用途标签分开维护，例如单独的 `shell` 是弱信号，但经审核的 PowerShell 可以带 `shell` 用途标签。

| 分类 | 精准 Topic 示例 | 分类 | 精准 Topic 示例 |
| --- | --- | --- | --- |
| ai | ai-coding、coding-agent | remote | remote-desktop、screen-mirroring |
| development | local-development、unit-testing | security | password-manager、authenticator |
| editors | code-editor、text-editor | audio | music-player、podcast-player |
| cli | terminal-emulator、shell-prompt | video | video-player、live-streaming |
| system | system-utilities、operating-system | capture | screenshot-tool、screen-recorder |
| files | file-manager、file-search | design | image-editor、vector-graphics |
| transfer | file-transfer、file-sync | documents | typesetting、markdown-viewer |
| downloads | download-manager、video-downloader | productivity | app-launcher、clipboard-manager |
| network | network-monitor、turn-server | games | game-launcher、game-emulator |

### 4.2 冲突、阈值与反例

**阶段 5A 本地补充。** 规则只在本地验证，未启用。软件源通过 `purpose_categories` 给共享字典的 45 个用途分配主类，允许较宽的检索词只用于搜索。复用为分类证据时须显式登记且含义相同。对英文常见词形和分隔符归一化，中文按完整短语匹配，保留原始片段，插件、库和否定语境转人工。自动投稿的上游简介不变。

P2 增加 `corroboration`。每个用途列出可替代的 Topic 组，同一组内全部精确命中、且原始简介出现对应任务短语时，主题组给该类 3 分，每类只算一组，已用主题不再计弱分。简介仍按下文计分。组内多个主题合计为一种来源。组合证据与明确的其他用途发生跨类冲突时转人工。单独出现 `cli`、`shell` 或平台名不能直接给类。

P1 记为高，P2 为较高。只有未达标且用途唯一时，才把原始短语或经限定的类比表述作为中档建议。其余为低档，不提供建议。中、低档均不自动填类或生成标签。建议来自本地规则，P3 仍关闭。分类对照只保留公开输入、引用和审核依据，人工标注后按 ID 复盘。新词必须人工审核，不自动改规则。详见[阶段 5A 回放](d6/classification.md)。


- 同一主类精确主题出现一次或多次记 8 分。弱主题如 `developer-tools`、`cli`、`shell`、`networking` 每个独立概念 1 分，单类最多 2 分。`android-app` 只提供平台线索，`multimedia` 无法区分音频、视频与截图，两者均不直接定主类。
- 命中明确用途词的仓库短名加 3 分，上游简介中的具体任务短语每个 3 分、最多 6 分。某一来源内同义词只计一次，重叠片段取最长项。相同词不能同时记作强弱主题。每类独立累计，未出现的次选类别按 0 分计。
- 两类以上强主题同时命中，或唯一强主题与另一类明确名称、简介证据相抵触，必须人工复核。否则唯一强主题走 P1。无强主题时走 P2，首选至少 6 分、领先次选至少 3 分、且至少两个独立来源支持才采用。阈值是待评审的规则参数，不是统计概率。不得按分类排列顺序解开平局。
- 规则名称、词典、阈值和冲突原因随受审策略版本化。每项输出仓库 ID、建议分类、规范标签、来源、规则号、原始命中短语、分项、次选、分差、冲突原因及策略摘要。只留必要的引用片段，按现有 PR 转义规则展示。人工确认后以合并的包定义为准。

| 输入样例 | 判定过程 | 结果 |
| --- | --- | --- |
| CodeNomad | `ai-coding` 和 `coding-agent` 是同一主类的强主题，合计 8 分。`developer-tools` 只给开发工具 1 分 | P1 选 AI 工具，保留 OpenCode 依赖说明 |
| Devtop | `local-development` 直接表明用途。`mcp`、`claude-code` 表示可集成的工具，不单独触发 AI 分类 | P1 选开发工具 |
| ShareX | `screen-recorder` 指向截图与录屏。简介同时提到上传，`file-upload` 单独不足以断定文件同步 | P1 选截图与录屏，分享能力可供维护者补标签 |
| 构造样例 `note-launcher` | 短名完整词 `launcher` 加 3，简介 `application launcher` 加 3，两个来源，次选 0 | P2 选效率工具。若只有简介则待核查 |
| 构造样例 `video-player` 和 `video-downloader` | 两个强主题分别指向播放和下载 | 报告列出双方证据，人工确定主要用途，不用热门程度打破冲突 |

### 4.3 人工收录与自动投稿的简介规则

| 收录方式 | 简介处理 |
| --- | --- |
| 人工收录 | 维护者可根据项目实际功能编写中文简介，也可保留上游原文。中文不作为收录条件 |
| 自动发现并投稿 | 使用 GitHub 仓库的 `description` 原文，沿用[采集器](../internal/catalog/discovery_online.go)的空白整理。保留原语言和内容，不翻译、不摘要、不按卡片行数截短。上游没有简介时留空，不从 README 补写 |
| 人工审核机器人草稿 | 仅批准合并时沿用原文。若要改为中文，按人工投稿流程修改并重新校验，不绕过机器人草稿的定义摘要检查 |
| 已收录应用 | 分类迁移、质量评分和版本轮检都不重写已有简介。上游文案变化仅供维护者参考 |

本阶段不启用[分发方案第 5.12 节](2026-12-15-package-distribution.md)中的可选 AI 翻译或中文简介生成。P3 仅预留分类建议能力，当前保持关闭。后续如单独启用分类模型，须先将其输出与简介写入分离。分类器按上游资料判定用途，词语规范化仅用于匹配，不回写到简介。

[ShareX 的上游简介](https://github.com/ShareX/ShareX)说明了快捷键、指定区域截图或录屏以及上传多种内容。[首批定义](https://github.com/lifei6671/github-downloader-registry/blob/2d71d36dbba9556e275e84129ff9652c35a5d3a6da9d3beb3f4659bb6fcf7474/packages/sharex/sharex.json)已经写成“屏幕截图和录制工具”。它是收录时编写的用途摘要。当前[列表](../internal/ui/market.go)最多显示三行，[详情](../internal/ui/market_detail.go)最多两行，截断时提供完整文本提示。两处都读取同一份包简介。

审核报告展示上游原文，人工另写中文时再并排展示两份文案。ShareX 若由自动流程首次发现，将保留 GitHub 上的英文简介。当前已收录的中文简介继续保留。

<a id="quality"></a>

## 5. 与收录质量评分配合

遵循[收录质量评分方案](2026-12-20-package-quality-scoring.md)的资格、评分与人工决策分工。两项方案可以独立关闭。分类规则分只解释用途判断，不加入质量总分，不因某个分类冷门、使用 AI 或平台较多就提高质量分。

| 阶段 | 分类提供什么 | 评分及投稿如何使用 |
| --- | --- | --- |
| 搜索与去重 | 暂定用途和来源，保留未知项 | 相同数字 ID 优先去重。沿用主题轮转与队尾检查机会，不因低 Star 或暂时缺标签排除 |
| 官方核验 | 明确主类、用途词、待确认原因 | 未决分类进入人工候选，不占草稿名额。确认后仍须通过许可、历史、四版附件和试聚合检查 |
| 质量比较 | 同类应用及可比平台集合 | 五项质量分保持 100 分。80 分起优先审核，65 至 79 分常规审核，更低观察。缺失关键计分数据依评分方案单列 |
| 投稿及人工决定 | 说明用途、次选、同类差异和未覆盖平台 | 同分按同类平台缺口、500 Star 参考档、数字 ID 依次比较。复验并重新对账后只能创建草稿 PR，合并后才发布 |

**同类比较。** 用同一已发布目录修订，先按主类过滤，再要求至少一个已审核用途标签完全相同，按交集大小降序、数字 ID 升序展示前三项。计算缺口时使用全部可比应用。平台、架构、框架和 `cli` 形态词不参与用途交集。去除重复目标和未知架构，通用 macOS 包拆为 x64 和 ARM64，客户端与服务端隔离。无可比用途数据时标记未知，不把无数据视为平台全缺。

**算例。** Syncthing 与 rclone 都属于 `transfer`，共享 `file-sync`。LocalSend 同属 `transfer`，但只带 `file-transfer`，不进入同步工具的对照组。假设同分的两款同步候选中，一款新增可核验的 Linux ARM64 客户端，另一款仅覆盖已知平台，前者优先。若另一款质量分更高，先按质量分排，不用缺口抵消分差。

两项机制共用一份用途词表、一个扫描时间和一份候选报告。先保留原投稿顺序，仅记录建议差异。评分方案开启扩大候选池后，按剩余名额 K 检查至多 `min(2 × K, 6)` 个待复核对象，最终最多提交 K 个。沿用每个 UTC 日最多新建 3 条、同时开放最多 10 条机器人 PR 的共享限制。预算、补查和对账不重复计算。分类器不额外逐仓访问 GitHub，模型沿用原独立预算与授权，默认关闭。

<a id="rollout"></a>

## 6. 实现边界、迁移与回退

### 6.1 两仓契约

| 位置 | 拟议职责 |
| --- | --- |
| 软件源 `catalog.source.json` 与 `packages/` | 源头维护分类 ID、中文名称和顺序，单包维护一个 `category_id` 和辅助 `tags`。使用现有 v1 字段，不向分类对象追加图标、颜色或评分 |
| 软件源 `automation/policy.json`、Schema、`policy.py` | 受审的分类策略统一维护强弱词、阈值、模式和评分共用的用途词表。检查引用 ID，拒绝同一强词跨类、重复别名、未登记用途词及未知策略版本。策略摘要覆盖词表 |
| 软件源 `candidates.py`、`discover.py`、`submit.py` | 搜索预判、正式判定、写入前复核和可信基线验证调用同一分类函数。同步替换多处独立的 Topic 唯一命中判断。保留原始证据，禁止用 PR 正文或模型输出作为授权依据 |
| 主仓 [Registry CLI](../cmd/registry/README.md) 和 [发现逻辑](../internal/catalog/discovery.go) | 当前 `replay` 与 `verify` 会重建包并比较摘要。自动写标签前须让两条路径都接收受审核的可选标签并按同一顺序生成定义。旧请求不传标签时保持原输出。先通过兼容验收并更新工具锁，禁止事后拼接 JSON |
| 主仓 [商城视图](../internal/ui/market.go)、[筛选](../internal/ui/market_filters.go)、[详情](../internal/ui/market_detail.go) | 复用同一份本地映射驱动图标、颜色、国际化和检索别名。用软件源样例检查 ID 集合，未知分类仍可读。无需个人库数据库迁移 |

客户端只消费经审核的本地化展示子集，随客户端更新。发现结果绑定仓库 ID、主分支提交、目录修订与摘要、策略摘要、工具摘要和运行编号。提交前重读当前事实，分类、标签、目标附件或基线变化时停止旧计划并重新评估。下载计数自然增长沿用评分快照规则。保持报告和状态的原有容量、保留期及只读权限边界。

### 6.2 交付顺序

1. **先支持显示。** 桌面端用离线样例兼容新旧字典和未知分类，复核中英文、浅深主题和两种宽度。旧客户端仍可按 v1 读取源名称，可能继续显示通用图标和空分类。同步更新 UI 规范。
2. **准备规则与工具。** 先增加策略校验、离线回放及只出报告模式，使用拟迁移字典做测试。模型保持关闭。日常任务仍按现行规则，未启用的新映射不能引用当前源头不存在的 ID。CLI 标签扩展与锁升级另行审核，人工定义可直接使用已有标签字段。
3. **原子迁移。** 重新读取最新 master 和 catalog。按 ID 对照本表，新增、撤回、转移或人工改类的包先复核，不用旧表覆盖。按[软件源维护流程](https://github.com/lifei6671/github-downloader-registry/blob/09ecbf43baeee9084ffe43c16de68ec402f3d7da8bf68dd6d4b15d99b7a63b43/CONTRIBUTING.md)提交专门的迁移维护 PR，同步切换分类表、包定义及策略映射。特别要移除 `android-app → mobile`、`multimedia → media` 的旧引用。不能拆成会产生悬空引用的多次发布。切换前记录开关，暂关机器人投稿并核对在途草稿，旧基线草稿重新取证，不自动合并或关闭。
4. **预演和正式读回。** [轮转实现](../internal/catalog/rotation.go)按定义摘要认定变更。当前 34 款全部需要纳入检查预算。用锁定 CLI 依次执行 validate、resolve、build、diff 和候选回读。以相同官方样本对照迁移前后结果，确保版本策略、产品、附件 ID 集合与匹配状态相同。真实上游同期发布的差异单列复核。检查目录绑定、图标包摘要及保留的应用资料。发布后从实际 catalog 提交复核数量、分类、标签和下载选项，再恢复经授权的开关。
5. **分阶段启用。** 用第 3 节人工结果作固定回归集，另采集至少 30 个未参与调参的新候选，覆盖弱信号、冲突和低 Star 项目。新旧判断并列观察至少 14 个有效运行日。建议明确给类的独立样本至少 20 个、与人工一致率至少 90%，同时报告自动给类覆盖率和分类型误判。样本不足时继续观察。分类和质量排序分别审批，不能因一项达标而自动启用另一项。

**回退。** 若仅判断偏差，停用新自动判定和写入，保留分类展示与人工投稿，不能恢复引用失效 ID 的旧策略。若目录错误，保留上次有效快照，通过维护 PR 在最新基线上修正字典、映射与受影响包，发布更高修订。回退期间新增的应用也要指定有效归属。禁止倒退发布分支、删除已有应用或重置个人分类。

### 6.3 验收清单

- [ ] 用英文长简介、中文原文、多行空白和无简介样本回放自动投稿。核对草稿和发布目录中的简介与采集结果一致，界面省略不影响存储。人工中文文案在分类迁移和版本轮检后保持不变。分类流程不调用翻译服务。
- [ ] 34 个基线 ID 各出现一次，27 个主类发生变化，18 类中 15 类非空。新旧目录均可读，未知图标不触发资源加载异常。全部模板、仅浏览项及应用身份未被改写。
- [ ] 中文与英文、浅色与深色、999 和 1000 DIP 两侧、125% 和 150% 缩放下检查 18 个轮廓、长名、数字对齐、滚动、键盘焦点和对比度。核对侧栏、窄菜单、卡片与详情。分别覆盖缺图、缺 Star、缺语言和资料齐全的应用。
- [ ] 系统与架构必须命中同一附件。切换分类不清空搜索、平台和收录状态。局部零结果保留入口，空目录与更新失败可恢复。个人分类名称、颜色、排序及成员在迁移前后相同。
- [ ] 同义词不叠加，弱信号不压过明确用途。覆盖总分 5/6、分差 2/3、同分、强主题冲突、模型禁用或超时、非法分类、手动覆盖和重放一致性。未升级 CLI 时禁止自动拼入标签。
- [ ] 分类待确认的高分项目不投稿，低 Star 的合格项目仍可排队。重复、冷却、人工拒绝、历史不完整及并发耗尽名额沿用原行为。只出报告时不改变原草稿集合，未合并的候选不会进入商城。
