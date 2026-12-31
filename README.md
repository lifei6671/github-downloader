<p align="center">
  <img src="resources/icon.png" width="112" height="112" alt="GitTrove">
</p>

<h1 align="center">GitTrove</h1>

<p align="center">
  <strong>GitHub开源应用精选</strong>
</p>

<p align="center">
  从 GitHub 收藏批量导入常用工具，在「我的应用」里查看哪些项目有新版本。
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue?style=flat-square&amp;labelColor=1f1f22" alt="MIT License"></a>
  <a href="https://github.com/lifei6671/github-downloader/releases/latest"><img src="https://img.shields.io/github/v/release/lifei6671/github-downloader?style=flat-square&amp;labelColor=1f1f22&amp;label=Release" alt="最新正式版"></a>
  <a href="https://github.com/lifei6671/github-downloader/releases/latest"><img src="https://img.shields.io/badge/Platform-Windows%20%7C%20macOS-6b7280?style=flat-square&amp;labelColor=1f1f22" alt="支持 Windows 和 macOS"></a>
  <br>
  <a href="https://github.com/lifei6671/github-downloader/releases"><img src="https://img.shields.io/github/downloads/lifei6671/github-downloader/total?style=flat-square&amp;labelColor=1f1f22&amp;label=Downloads&amp;color=168750" alt="累计下载次数"></a>
  <a href="https://github.com/lifei6671/github-downloader"><img src="https://img.shields.io/github/stars/lifei6671/github-downloader?style=flat-square&amp;labelColor=1f1f22&amp;logo=github&amp;logoColor=white&amp;label=Stars&amp;color=e9a008" alt="GitHub Stars"></a>
  <a href="https://github.com/lifei6671/github-downloader/issues"><img src="https://img.shields.io/github/issues/lifei6671/github-downloader?style=flat-square&amp;labelColor=1f1f22&amp;label=Issues&amp;color=5865f2" alt="未关闭的 GitHub Issues"></a>
  <a href="https://linux.do/"><img src="https://img.shields.io/badge/LINUX%20DO-Community-1C7ED6?style=flat-square&amp;labelColor=1f1f22" alt="LINUX DO 社区"></a>
</p>

<p align="center">
  <a href="https://github.com/lifei6671/github-downloader/releases/latest"><strong>下载安装</strong></a> |
  <a href="#应用商城">应用商城</a> |
  <a href="#导入-github-收藏">导入 GitHub 收藏</a> |
  <a href="#项目分类与批量整理">项目分类</a> |
  <a href="#快速开始">快速开始</a> |
  <a href="#常见问题">常见问题</a> |
  <a href="docs/README.md">技术文档</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/library-dark.png">
  <img src="docs/screenshots/library.png" width="100%" alt="我的应用按分类展示项目卡片，可对比最近下载版本和最新稳定版，或从顶部导入 GitHub 收藏">
</picture>

> 截图取自当前开发版，随 GitHub 的浅色或深色主题切换。应用库、收藏和下载任务使用示例数据。

## 项目介绍

GitTrove 是一款适用于 Windows 和 macOS 的免费开源桌面应用。粘贴 GitHub 仓库地址，即可查询发行版、阅读更新日志，并按系统和 CPU 架构找到合适的安装包。

下载成功后，仓库会自动加入「我的应用」。只想跟踪更新时，点击「添加应用」粘贴仓库链接，或从 GitHub 收藏中挑选项目，直接放进指定分类。

查询和下载公开发行版无需登录。应用支持官方 IP 优选、下载故障转移和断点续传，无需修改系统 Hosts、DNS、代理或安装根证书。

## 核心功能

### 应用商城

在「应用商城」按分类浏览开源软件，也可以搜索应用名或仓库。点击加号将项目添加到「我的应用」。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/market-dark.png">
  <img src="docs/screenshots/market.png" width="100%" alt="应用商城按分类展示开源软件，每张卡片都可查看详情、添加到我的应用或立即下载">
</picture>

点击应用名称查看详情，或点击「立即下载」选择文件。两个入口都会按本机系统和架构筛选附件。以 Windows x64 上的 RSCode 为例，系统安装包、用户安装包和 ZIP 压缩包会同时列出。没有匹配项时显示全部附件，也可以手动切换平台。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/market-download-dark.png">
  <img src="docs/screenshots/market-download.png" width="100%" alt="RSCode 下载窗口已选中 Windows 和 x64，列出两个 EXE 安装包和一个 ZIP 压缩包">
</picture>

### 导入 GitHub 收藏

1. 在「我的应用」点击「导入 GitHub 收藏」，输入 GitHub 用户名或个人主页链接。已连接 GitHub 账号时，默认选择「本人收藏」。
2. 点击「预览收藏」，按仓库名或描述搜索。可以同时筛选多种编程语言，只看「未收录」的仓库，或按 Star 数量排序。
3. 点击仓库所在行即可勾选或取消。筛选时会保留已有勾选，若只想导入匹配的仓库，点击「仅选筛选结果」。
4. 在「应用分类」中选择目标分类，核对已选数量后点击「导入所选」。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/stars-dark.png">
  <img src="docs/screenshots/stars.png" width="100%" alt="GitHub 收藏预览只显示未收录的仓库，按 Star 数量从高到低排序，已勾选 4 个项目">
</picture>

导入会跳过已收录的仓库，只更新本地应用库，不会自动下载文件、修改 GitHub 上的 Star 或持续同步收藏。开启自动检查后，应用会在后台分批查询新增项目的版本。

### 项目分类与批量整理

要把 LocalSend 和 RustDesk 一起归到「网络工具」，点击「整理应用」，选中两张卡片，再点「移动到分类 → 网络工具」。移动后 5 秒内可以撤销。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/categories-dark.png">
  <img src="docs/screenshots/categories.png" width="100%" alt="批量整理 LocalSend 和 PowerToys，展开移动到分类菜单并指向效率工具">
</picture>

- **新建分类**　点击「我的分类」旁的加号。点击分类图标可换图标和颜色，右键分类可改名或调整顺序。
- **拖动整理**　将单张卡片拖到左侧分类即可归类。在卡片之间拖动可以自定义排列顺序，也可以通过卡片菜单移动项目。
- **快速查找**　可按项目名、仓库路径或中文分类名的全拼、首字母搜索。窄窗口可从搜索框左侧切换分类。
- **跟踪更新**　选择「有新版本」对比最近下载版本和最新发行版。自动排序时可将常用项目置顶，自定义排序时按拖动顺序排列。可暂停单个项目的检查。默认跟踪稳定版，可在「应用设置 → 下载与应用」中加入预发布版。

### 备份与恢复

在「应用设置 → 数据与日志 → 备份与恢复」可直接导出或导入 `.gtbak` 文件。换电脑时也可以在两台电脑上配置同一个 HTTPS WebDAV 目录，在「备份记录」中选择原设备的快照。自动备份默认关闭。

备份包含应用、分类、置顶、排序和可迁移的偏好，文件未加密，请保存在可信位置。下载文件、历史、自动下载规则、登录凭据和本机路径不会迁移。默认合并恢复，选择覆盖前可预览将移除的应用数量。详见[备份策略与恢复说明](docs/2026-12-29-webdav-backup.md)。

### 自动下载与历史版本

在「我的应用」中打开项目详情，切换版本即可查看更新说明和附件。进入「自动下载」，点击「从发行附件生成规则」，选择常用安装包。可以用最近 4 个版本验证匹配结果，再启用自动下载。

- **订阅新版本**　可选择「仅最新版本」或「全版本归档」，并设置保存目录、预发布版范围和下载上限。
- **批量下载历史版本**　选择最近 N 版、指定起始版本、日期范围或全部版本，预览并勾选所需文件后确认下载。此操作不会启用长期订阅。

### 网络连接优化

- **官方 IP 优选**：结合 HelloGitHub 提供的 IP 映射、系统 DNS 和本机连接质量，选择可用的 GitHub 官方连接地址。
- **本机 IP 检测**：开启 IP 优选后，启动时先使用同一网络下仍有效的缓存地址，后台自动重新优选，也可手动触发，可选用阿里云、Cloudflare、Google 的 DoH（通过 HTTPS 查询 DNS）服务，在具备条件的网络下同时检测 IPv4 和 IPv6 候选。
- **故障自动转移**：连接失败时，按配置顺序尝试其他可用地址或下载通道，减少因单一网络路径故障造成的下载失败。
- **第三方下载通道**对新用户默认开启，升级保留原设置。启用后在默认顺序中优先下载具有官方可信 SHA-256 摘要的公开附件。
- **网络诊断**：分别检测 GitHub 网页、API、附件等服务的连接情况，查看解析地址、连接耗时、证书及错误详情。

### 发行版查询与安装包推荐

- 支持公开仓库地址、`owner/repo`、指定 Release 页面和公开附件直链。添加应用或查询版本时，也可以直接粘贴 Issues、Pull Requests、分支或文件页面的链接。
- 查看最新稳定版、历史版本、更新日志以及发行文件。
- 根据当前操作系统和 CPU 架构推荐附件，支持手动切换 Windows、macOS、Linux 等目标平台，为其他设备下载文件。
- 使用本地缓存减少重复查询，并展示元数据来源。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/release-dark.png">
  <img src="docs/screenshots/release-light.png" width="100%" alt="查询 GitTrove 发行版，筛选 Windows x64 附件并推荐 EXE 安装包">
</picture>

### 下载任务管理

- 自研 HTTP 下载模块，支持下载队列、并发任务、暂停、继续、取消及失败重试。
- 支持断点续传，保存下载检查点；在资源身份及服务器续传条件满足时，可在程序重启后继续下载。
- 自动核对可取得的官方 SHA-256 摘要，展示下载来源和校验结果，校验失败的文件不会作为正常文件交付。
- 支持自定义下载目录、任务筛选、文件名搜索和批量操作。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/downloads-dark.png">
  <img src="docs/screenshots/downloads.png" width="100%" alt="下载任务显示实时速度、下载进度、暂停状态和已完成文件的校验结果">
</picture>

### 桌面体验

- Go + MyGo 原生桌面界面，支持简体中文和英语。
- 支持浅色、深色及跟随系统主题。
- 支持托盘或菜单栏驻留、可选开机启动和应用内更新。
- 配置、缓存、下载记录及诊断日志保存在本地。

## 下载与安装

前往 [GitHub Releases](https://github.com/lifei6671/github-downloader/releases/latest) 获取最新版本。

当前发行版提供以下安装方式：

| 平台 | 版本 | 下载 |
| --- | --- | --- |
| Windows x64 | EXE 安装版（推荐） | [下载 EXE](https://github.com/lifei6671/github-downloader/releases/download/v0.7.0/github-downloader-setup-0.7.0-amd64.exe) |
| Windows x64 | ZIP 免安装版 | [下载 ZIP](https://github.com/lifei6671/github-downloader/releases/download/v0.7.0/github-downloader-0.7.0-windows-amd64.zip) |
| macOS | Universal DMG（Apple Silicon / Intel） | [下载 DMG](https://github.com/lifei6671/github-downloader/releases/download/v0.7.0/github-downloader-0.7.0.dmg) |
| Windows / macOS | 独立命令行工具 | [查看 CLI 下载](https://github.com/lifei6671/github-downloader/releases/latest) |

表中的直链对应 v0.7.0。其他版本及文件校验清单 `SHA256SUMS` 请在发行页面获取。macOS 构建目标为 13.0 及以上，已在 Apple Silicon 上运行验证，Intel 实机及较低版本系统的兼容性仍待验证。

## 安装与首次打开

**Windows**

运行 EXE 安装程序，或完整解压 ZIP 到可写目录，启动其中的 `GitHub Downloader.exe`。GitTrove 保留旧版文件名，以便原地更新。免安装版请保留解压目录内的资源文件。

**Windows 便携模式**

完全退出 GitTrove，在 `GitHub Downloader.exe` 旁新建 `data` 文件夹，再启动程序。设置、应用库、下载记录、应用缓存和日志会保存在这个文件夹里。退出后将它改名或移走，下次启动就会使用原来的用户配置。

空的 `data` 会创建独立配置。要沿用现有数据，先退出桌面端和 CLI，将 `%APPDATA%\GitHubDownloader` 里的内容复制到空的 `data` 中。换电脑前请先退出程序，再复制整个便携目录。下载文件保留在原位置，换机后请检查下载路径，并按需重新登录 GitHub、填写代理凭据。

**macOS**

打开 DMG，将 GitTrove 拖入「应用程序」文件夹后启动。应用包文件名沿用 `GitHub Downloader.app`。

<details>
<summary>macOS 提示无法验证开发者时如何打开？</summary>

当前版本使用临时签名，尚未经过 Apple Developer ID 签名及公证。请先确认安装包来自本项目的官方发行页面，并核对发布的 SHA-256 校验值。

1. 在「应用程序」中尝试打开 GitTrove。
2. 前往「系统设置 → 隐私与安全性」。
3. 找到对应应用的安全提示，点击「仍要打开」，按系统提示操作。

如果系统明确提示应用已损坏或会损害电脑，请停止安装并核实文件来源。参阅 [Apple 官方说明](https://support.apple.com/zh-cn/102445)。

</details>

## 快速开始

以下载开源命令行工具 jq 为例：

1. 打开「应用查询」（App search），输入 `jq`。输入时只在「我的应用」和已开启的应用商城本地目录中查找。
2. 找到 `jqlang/jq` 后，点击「查看版本」。如果本地没有，按回车或点击「搜索」，从 GitHub 公开仓库中选择。已知仓库地址时也可直接输入 `jqlang/jq` 或粘贴 `https://github.com/jqlang/jq` 查询版本。
3. 默认查看最新正式版。如果项目只有预发布版，可在版本列表中手动选择。根据系统和 CPU 架构筛选附件，点击下载。
4. 在「下载任务」中查看进度及校验结果，下载完成后可在「我的应用」中跟踪后续版本。

点击搜索结果的标题、图标或简介可在应用内阅读项目介绍。点击 GitHub 图标打开仓库主页。「立即下载」只在最新正式版有唯一明确匹配本机的推荐附件时直接下载，其余情况可手动选包。展开下载任务后，可复制原始下载链接、版本号或仓库和版本，也可打开对应版本的 GitHub 发布页。

「我的应用」和「应用商城」各自记住排序旁的紧凑模式开关。紧凑模式下，整理应用时点击整张卡片即可选中或取消选择，选中的卡片左上角显示对勾。浏览时点击图标或名称查看详情，点击版本号查看版本或下载，右键点击卡片或点击右上角的文件大小可打开更多菜单。拖选应用名或标准模式下的仓库名后，可按 Windows 的 Ctrl+C 或 macOS 的 Command+C 复制。

在「应用设置」中可以选择翻译服务，分别开启软件介绍和更新日志的自动翻译。两项默认关闭。开启后，阅读对应内容时会将待翻译的外文正文发给所选服务。

GitHub 对仓库搜索和版本查询分别计额。达到限额时，应用会提示受影响的操作和可用的重试时间，并保留已有结果。到时请手动重试，应用不会自动重新提交。

如果连接不稳定，先进入「网络诊断」查看具体服务的连接情况，再按需在「应用设置 → IP 地址库」执行本机优选，或在「应用设置 → 网络优化」启用备用下载通道。

默认下载目录为系统下载目录下的 `GitTrove` 子目录，可在设置中修改。

### 使用和分享软件源

「应用商城」自动加载[官方源](https://github.com/lifei6671/github-downloader-registry)。在「应用设置 → 下载与应用」关闭「开启应用商城」开关可隐藏商城并停止自动加载。点击加号添加到「我的应用」，点击对勾从「我的应用」移除，点击项目标题、应用图标或详情图标查看详情。图标、仓库信息和版本附件随源同步。打开详情或点击「立即下载」时优先使用已有版本。商城没有版本或下载文件时，会自动向 GitHub 查询一次。手动刷新可以重新查询。

新版已移除「我的应用」中的「软件源」入口，保留已有订阅和本地数据。以下操作适用于提供该入口的旧版。

可添加公开 GitHub 源，或使用「导入清单」打开完整的 `catalog.json`。在「切换来源」中切换源或打开编辑器。导入后可以断网查看版本和附件样例。选择多个软件后先核验公开身份和目标分类，再确认收录。下载会重新核验所选官方资源。

在编辑器中新增草稿，选择应用库、收藏或公开仓库，进入软件条目后编辑版本和规则，再用真实附件验证。分享给读者时导出完整清单。分享单个软件时先生成独立单包源，再导出。向维护者投稿时选择目标仓库维护目录，只交付生成的单包定义。个人自动维护源可导出整套维护目录。发布步骤由作者在 GitHub 完成，客户端只读核对。详见[分发方案](docs/2026-12-15-package-distribution.md)和[验收记录](docs/2026-12-18-package-distribution-d3-plan.md#records)。

## 工作原理

GitHub 的仓库网页、API 和 Release 附件由不同的服务提供，仓库网页可访问，并不意味着实际文件下载路径也可用。

GitTrove 将网络连接优化与文件下载分开处理：网络层负责地址选择、连接质量检测和故障转移，下载层负责文件传输、断点恢复和完整性校验。

附件下载默认按第三方通道、IP 优选、系统 DNS 的顺序尝试。升级保留已保存的排序，可在下载通道设置中恢复默认顺序。

```mermaid
flowchart TD
    A["公开 Release 附件"] --> G{"已启用第三方通道且有官方可信 SHA-256？"}
    G -->|"是"| D["第三方公开附件通道"]
    G -->|"否"| B["官方直连（IP 优选）"]
    D -->|"无可用服务或允许切换"| B
    B -->|"无可用 IP 或连接、传输故障"| C["官方直连（系统 DNS）"]
    B -->|"成功"| E["文件下载与校验"]
    C -->|"成功"| E
    D -->|"成功"| E
    E --> F["保存文件并记录下载历史"]
```

- 官方连接始终保留原始 HTTPS 域名和 TLS 证书验证。
- 第三方附件通道需要用户主动启用，且仅用于有可信 SHA-256 摘要的公开附件，不传递 GitHub 令牌、Cookie 或私有资源。
- 启用第三方通道后，内置商城可通过这些站点获取列表和图标分片。GitTrove 从 GitHub 官方来源确认版本和 SHA-256。站点超时或文件校验失败会自动换站，全部失败时保留上次有效列表。商城清单内的附件摘要不能单独授权第三方下载。
- 下载采用单流顺序写入和持久化检查点，优先改善连接成功率及下载可靠性；持续有数据传输时，不因速度偏低而自动切换来源。

IP 优选结果与实际下载速度受运营商、地区、线路及目标服务器影响，不同网络的改善幅度可能不同。

深入了解：[网络优化](docs/2026-12-11-network-optimization.md) | [本机 IP 优选](docs/2026-12-12-local-dns-selection.md) | [下载模块](docs/2026-12-11-download-engine.md) | [备用通道](docs/2026-12-11-source-manager.md)

## 常见问题

<details>
<summary>需要 GitHub 账号吗？可以下载私有仓库吗？</summary>

查询和下载公开发行版无需登录。导入公开收藏时，直接输入 GitHub 用户名或个人主页链接即可。

在桌面版的「应用设置 → GitHub 账号」中连接 GitHub，导入本人收藏并查看 API 剩余额度。登录后，版本检查使用当前账号的 API 配额。断开连接会保留已导入的项目、分类和下载记录。应用仅支持公开仓库。

</details>

<details>
<summary>会影响浏览器、Git clone 或其他软件的网络连接吗？</summary>

不会接管系统网络。IP 优选和下载通道仅作用于 GitTrove 自身的相关请求，不修改系统 DNS、Hosts、代理设置及证书，也不为其他应用提供全局加速。

</details>

<details>
<summary>为什么下载速度没有明显提升？</summary>

本项目优先解决连接失败、下载中断和文件完整性问题。IP 优选改善的是连接路径，实际带宽仍受本地网络和 GitHub 附件服务器影响。当前版本采用单流传输，并非多线程下载器。

</details>

<details>
<summary>没有官方 SHA-256 摘要的文件可以下载吗？</summary>

公开附件可以尝试通过官方路径下载，但会区分是否取得可信摘要及是否完成官方完整性验证。第三方附件通道要求可信 SHA-256 摘要，文件最终校验通过后才正常保存。

</details>

<details>
<summary>我的应用会自动安装新版软件吗？</summary>

「我的应用」跟踪下载记录和 GitHub 发行版，不扫描电脑上的已安装软件。启用自动下载后，应用只按规则下载文件，安装仍由你手动完成。

GitTrove 自身可在「应用设置 → 关于软件」检查更新。详见[应用更新说明](docs/2026-12-13-software-updates.md)。

</details>

## 命令行工具

除了桌面应用，项目还提供独立 CLI，适合开发者查询版本、诊断网络和编写下载脚本。

从 [Releases](https://github.com/lifei6671/github-downloader/releases/latest) 下载文件名包含 `-cli-` 的对应平台 ZIP，解压后运行。以下为 macOS 示例：

```sh
# 查询最新发行版
./github-downloader-cli release jqlang/jq

# 查看连接地址
./github-downloader-cli hosts

# 查看下载任务
./github-downloader-cli tasks
```

Windows 使用 `github-downloader-cli.exe`。桌面端与 CLI 使用同一状态目录时，请先退出桌面端；也可通过 `--data-dir` 指定独立目录。

更多命令及参数见[构建与命令行指南](docs/2026-12-13-build-and-cli.md#cli)。

## 从源码构建

技术栈：Go、[MyGo](https://github.com/egoist/mygo)、SQLite、自研 HTTP 下载引擎。

安装 Go 1.27.5，并准备相应平台的原生构建环境（macOS 需要 Xcode Command Line Tools）。

```sh
git clone https://github.com/lifei6671/github-downloader.git
cd github-downloader
go test ./...
```

Windows x64 桌面版：

```powershell
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.19 build -skip-installer
```

macOS Universal 桌面版：

```sh
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.19 build -platform darwin/universal -skip-dmg
```

完整构建、打包、测试及平台验证说明见[构建与命令行指南](docs/2026-12-13-build-and-cli.md)和[实施与验收记录](docs/2026-12-13-implementation-status.md)。

## 参与贡献

欢迎通过 [Issues](https://github.com/lifei6671/github-downloader/issues) 反馈问题、提出功能建议，或提交 [Pull Request](https://github.com/lifei6671/github-downloader/pulls) 参与开发。

反馈下载或连接问题时，建议附上操作系统及架构、软件版本、公开仓库链接、错误提示和脱敏后的诊断信息。请勿提交令牌、Cookie、私人文件路径或临时签名下载地址。

如果这个项目对你有帮助，欢迎点个 Star，让更多经常使用 GitHub 的人发现它。

## 致谢

- [GitHub520 / HelloGitHub](https://github.com/521xueweihan/GitHub520)：提供 GitHub 官方域名 IP 映射数据及地址优选思路。
- [DevSidecar](https://github.com/docmirror/dev-sidecar)：提供备用通道与故障转移的设计参考。
- [MyGo](https://github.com/egoist/mygo)：Go 原生桌面应用框架。
- [Remix Icon](https://github.com/Remix-Design/RemixIcon)：界面图标。

第三方资源及依赖许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 开源协议

本项目采用 [MIT License](LICENSE) 开源协议。
