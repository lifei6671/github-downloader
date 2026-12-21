# 分类回放

2026-12-20，阶段 5A。使用 D6-24 同一批公开仓库元数据和同一份拟迁移决定。数字 ID 只用于关联结果，预测时只输入仓库短名、Topics 和 GitHub 原始简介，先对全部仓库预测，再与人工主类比较。本组用于规则开发，不能计入 D6-34、35 的独立观察。

| 指标 | D6-24 基线 | D6-30F 本地复验 | 开发目标 |
| --- | ---: | ---: | ---: |
| 自动覆盖率 | 9/34（26.5%） | 24/34（70.6%） | ≥ 70% |
| 自动主类与人工一致率 | 9/9（100%） | 24/24（100%） | ≥ 90% |
| 仅建议，需人工确认 | 未设置 | 7 款，其中 7 款与人工主类一致 | 单列 |
| 自动或建议覆盖率 | 9/34（26.5%） | 31/34（91.2%） | ≥ 85% |
| 没有分类或建议 | 25 | 3 | 单列 |
| 人工主类与标签原样保留 | 34/34 | 34/34 | 34/34 |

自动分类比基线新增 15 款。P1 和 P2 分别给出 12 款，P1 包括 3 个新用途别名，P2 依靠简介与主题互证。zoxide 由 `autojump`、`shell` 和 `cd command` 联合识别为目录导航。仅建议的 7 款和无建议的 3 款均不生成自动分类和标签。总体还有 10 款需要人工决定主类。所有新增投稿仍需人工审核。

## 逐项复核

分数列为首选分数和领先分数。建议不加分，0 分也可有独立的审核提示。OBS Studio 同时命中直播和截屏两个强主题，GitHub CLI 与 PowerShell 只有形态证据。三款均保留人工判断。

| 仓库 | 人工主类 | 自动主类 | 仅建议 | 路径 | 分数 / 领先 | 命中依据 |
| --- | --- | --- | --- | --- | ---: | --- |
| NeuralNomadsAI/CodeNomad | AI 工具 | AI 工具 | — | P1 高 | 8 / 7 | agentic-coding、ai-coding、coding-agent、developer-tools |
| Genymobile/scrcpy | 远程控制 | 远程控制 | — | P2 较高 | 6 / 6 | mirroring、control your Android device |
| sharkdp/bat | 文件管理 | — | 文件管理 | 中，建议 | 1 / 1 | cli、cat(1) clone |
| obsproject/obs-studio | 视频与直播 | — | — | 低，冲突 | 11 / 3 | live-streaming、screen-capture、live streaming |
| ShareX/ShareX | 截图与录屏 | 截图与录屏 | — | P1 高 | 8 / 8 | screen-capture、screen-recorder、screenshot |
| junegunn/fzf | 终端与命令行 | 终端与命令行 | — | P2 较高 | 6 / 6 | cli、fuzzy finder |
| syncthing/syncthing | 文件传输与同步 | 文件传输与同步 | — | P2 较高 | 6 / 6 | synchronization、File Synchronization |
| islandboymv/devtop | 开发工具 | 开发工具 | — | P1 高 | 12 / 12 | developer-tools、local-development、local development |
| neovim/neovim | 代码编辑器 | 代码编辑器 | — | P1 高 | 8 / 8 | text-editor |
| rclone/rclone | 文件传输与同步 | 文件传输与同步 | — | P2 较高 | 6 / 6 | sync、rsync for cloud storage |
| starship/starship | 终端与命令行 | 终端与命令行 | — | P1 高 | 8 / 8 | shell-prompt |
| microsoft/PowerToys | 系统工具 | — | 系统工具 | 中，建议 | 0 / 0 | collection of utilities |
| dandavison/delta | 开发工具 | 开发工具 | — | P2 较高 | 6 / 6 | git diff、code review |
| typst/typst | 办公与文档 | 办公与文档 | — | P1 高 | 11 / 11 | typesetting、typesetting |
| cli/cli | 开发工具 | — | — | 低，证据不足 | 1 / 1 | cli |
| charmbracelet/glow | 办公与文档 | 办公与文档 | — | P2 较高 | 6 / 5 | cli、markdown、Render markdown |
| torvalds/linux | 系统工具 | — | 系统工具 | 中，建议 | 3 / 3 | kernel source tree |
| ajeetdsouza/zoxide | 文件管理 | 文件管理 | — | P2 较高 | 6 / 5 | cli、autojump shell、cd command |
| helix-editor/helix | 代码编辑器 | 代码编辑器 | — | P1 高 | 11 / 11 | text-editor、text editor |
| rustdesk/rustdesk | 远程控制 | 远程控制 | — | P1 高 | 11 / 11 | remote-desktop、remote desktop |
| yt-dlp/yt-dlp | 下载工具 | 下载工具 | — | P1 高 | 11 / 10 | cli、youtube-downloader、video downloader |
| coturn/coturn | 网络工具 | 网络工具 | — | P2 较高 | 7 / 7 | networking、turn、TURN server |
| google/googletest | 开发工具 | — | 开发工具 | 中，建议 | 3 / 3 | Testing and Mocking Framework |
| TeamNewPipe/NewPipe | 视频与直播 | — | 视频与直播 | 中，建议 | 0 / 0 | streaming front-end |
| mikefarah/yq | 开发工具 | 开发工具 | — | P1 高 | 8 / 7 | cli、yaml-processor |
| termux/termux-app | 终端与命令行 | 终端与命令行 | — | P2 较高 | 6 / 6 | terminal、terminal emulator |
| PowerShell/PowerShell | 终端与命令行 | — | — | 低，证据不足 | 1 / 1 | shell |
| jqlang/jq | 开发工具 | — | 开发工具 | 中，建议 | 3 / 3 | JSON processor |
| AntennaPod/AntennaPod | 音乐与音频 | 音乐与音频 | — | P1 高 | 11 / 11 | podcast-manager、podcast manager |
| keepassxreboot/keepassxc | 安全与隐私 | 安全与隐私 | — | P1 高 | 8 / 8 | password-manager |
| BurntSushi/ripgrep | 文件管理 | 文件管理 | — | P2 较高 | 6 / 5 | cli、regex search、searches directories |
| localsend/localsend | 文件传输与同步 | 文件传输与同步 | — | P2 较高 | 6 / 6 | file-sharing、alternative to AirDrop |
| eza-community/eza | 文件管理 | — | 文件管理 | 中，建议 | 0 / 0 | alternative to ls |
| sharkdp/fd | 文件管理 | 文件管理 | — | P2 较高 | 6 / 5 | cli、filesystem search、alternative to 'find' |

## 用途标签差异

按集合比较，自动分类的应用中有 19/24（79.2%）标签完全一致。主类一致率不包含用途和形态标签。这些差异会影响标签检索和同用途比较，保留原定人工标签。

| 仓库 | 自动标签 | 拟迁移人工标签 |
| --- | --- | --- |
| ShareX/ShareX | screen-recorder, screenshot-tool | screenshot-tool |
| neovim/neovim | text-editor | code-editor |
| starship/starship | shell-prompt | shell-prompt, cli |
| dandavison/delta | git-diff | git-diff, cli |
| helix-editor/helix | text-editor | code-editor |

## 验证边界与复现

- 14 款改写英文简介后有 13 款仍能命中，delta 的改写未命中。22 个构造反例都未自动给类。两组均为压力测试，不计入准确率。
- 核对两仓词典及人工迁移表一致。在内存中使用生效路径重算 34 个分类凭据，24 款可通过分类复验，10 款被拒绝。正式配置保持关闭。未修改生产工具锁、目录定义或任何远端状态。
- 在软件源工作树执行 `python -B automation/market_replay.py`，逐行输出 JSON，末行为指标。输入为 `automation/testdata/market_samples.json` 和 `market_reviewed.json`。执行 `python -B -m unittest discover -s automation`，78 项通过。
- 在主仓执行 `python -B docs/d6/replay.py` 和 [跨仓联调](README.md#复现联调)，使用已有本地候选 CLI，四版、双产品、长简介、标签、v1 目录及质量排序通过。没有重新构建正式工具或请求上游。

<a id="baseline"></a>

## D6-24 历史基线

下表保留优化前的原始结果，按上文当前复现命令运行会得到阶段 5A 的结果。
2026-12-20 通过 GitHub 官方元数据按数字 ID 复核 34 个公开仓库，取名称、项目简介和前 50 个主题。人工优先路径保留 34 份拟迁移决定。预测路径隐藏人工值，先独立运行分类规则再比对。此组已参与规则设计，不计入上线盲审。

一致 9、未决 25、误判 0。未决项不生成投稿，误判项不改写人工结果。

| 仓库 | 目标 | 预测 | 状态 | 规则与命中依据 |
| --- | --- | --- | --- | --- |
| NeuralNomadsAI/CodeNomad | ai | ai | 一致 | P1 selected agentic-coding、ai-coding、coding-agent、developer-tools |
| Genymobile/scrcpy | remote | — | 未决 | manual insufficient 没有足够的用途证据 |
| sharkdp/bat | files | — | 未决 | manual insufficient cli |
| obsproject/obs-studio | video | — | 未决 | manual conflict live-streaming、screen-capture、live streaming |
| ShareX/ShareX | capture | capture | 一致 | P1 selected screen-capture、screen-recorder、screenshot |
| junegunn/fzf | cli | — | 未决 | manual insufficient cli |
| syncthing/syncthing | transfer | — | 未决 | manual insufficient 没有足够的用途证据 |
| islandboymv/devtop | development | development | 一致 | P1 selected developer-tools、local-development、local development |
| neovim/neovim | editors | editors | 一致 | P1 selected text-editor |
| rclone/rclone | transfer | — | 未决 | manual insufficient 没有足够的用途证据 |
| starship/starship | cli | cli | 一致 | P1 selected shell-prompt |
| microsoft/PowerToys | system | — | 未决 | manual insufficient 没有足够的用途证据 |
| dandavison/delta | development | — | 未决 | manual insufficient 没有足够的用途证据 |
| typst/typst | documents | documents | 一致 | P1 selected typesetting、typesetting |
| cli/cli | development | — | 未决 | manual insufficient cli |
| charmbracelet/glow | documents | — | 未决 | manual insufficient cli |
| torvalds/linux | system | — | 未决 | manual insufficient 没有足够的用途证据 |
| ajeetdsouza/zoxide | files | — | 未决 | manual insufficient cli、shell |
| helix-editor/helix | editors | editors | 一致 | P1 selected text-editor、text editor |
| rustdesk/rustdesk | remote | remote | 一致 | P1 selected remote-desktop、remote desktop |
| yt-dlp/yt-dlp | downloads | — | 未决 | manual insufficient cli、video downloader |
| coturn/coturn | network | — | 未决 | manual insufficient networking、TURN server |
| google/googletest | development | — | 未决 | manual insufficient 没有足够的用途证据 |
| TeamNewPipe/NewPipe | video | — | 未决 | manual insufficient 没有足够的用途证据 |
| mikefarah/yq | development | — | 未决 | manual insufficient cli |
| termux/termux-app | cli | — | 未决 | manual insufficient terminal emulator |
| PowerShell/PowerShell | cli | — | 未决 | manual insufficient shell |
| jqlang/jq | development | — | 未决 | manual insufficient 没有足够的用途证据 |
| AntennaPod/AntennaPod | audio | — | 未决 | manual insufficient 没有足够的用途证据 |
| keepassxreboot/keepassxc | security | security | 一致 | P1 selected password-manager |
| BurntSushi/ripgrep | files | — | 未决 | manual insufficient cli |
| localsend/localsend | transfer | — | 未决 | manual insufficient 没有足够的用途证据 |
| eza-community/eza | files | — | 未决 | manual insufficient 没有足够的用途证据 |
| sharkdp/fd | files | — | 未决 | manual insufficient cli |
