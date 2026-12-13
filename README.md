<p align="center">
  <img src="resources/icon.png" width="96" height="96" alt="GitHub Downloader 图标">
</p>

<h1 align="center">GitHub Downloader</h1>

<p align="center">
  <strong>GitHub 网页能打开，安装包却总是下不动？</strong><br>
  连接失败自动换地址，下载中断支持续传。
</p>

<p align="center">
  <a href="https://github.com/lifei6671/github-downloader/releases/download/v0.1.0/github-downloader-setup-0.1.0-amd64.exe"><strong>下载 Windows x64 版</strong></a> ·
  <a href="https://github.com/lifei6671/github-downloader/releases/download/v0.1.0/github-downloader-0.1.0.dmg"><strong>下载 macOS 通用版</strong></a>
</p>

<p align="center">
  v0.1.0 · <a href="https://github.com/lifei6671/github-downloader/releases/download/v0.1.0/github-downloader-0.1.0-windows-amd64.zip">Windows ZIP</a> ·
  <a href="https://github.com/lifei6671/github-downloader/releases/latest">最新发布</a> ·
  <a href="#安装与首次打开">安装说明</a>
</p>

GitHub Downloader 是一款免费开源的 Windows 和 macOS 下载工具，帮助你在国内网络下更稳定地下载 **GitHub Releases 上的安装包、压缩包和命令行工具**。

把公开仓库地址、Release 页面链接或附件直链粘到「版本查询」，选好文件就能下载。无需登录 GitHub，也不用自己找镜像、改 Hosts 或配置系统代理。

![深色模式下的下载任务，四个来自 GitHub 官方的文件均已通过 SHA-256 校验](docs/screenshots/downloads.png)

## 它怎么帮你把文件下完？

项目主页和安装包往往来自不同的服务器。即使能浏览代码、看更新日志，点击下载时也可能连不上 GitHub 的附件服务器。

- **连不上时，自动尝试其他地址。** 应用默认先用优选 IP 直连 GitHub，连接失败后再尝试系统 DNS 解析出的地址。整个过程只影响应用自己的请求。
- **下载中断后，保留已下载的进度。** 在「下载任务」点「继续」或「重试」。如果服务器支持续传、文件未变且已有内容通过校验，就能从上次保存的位置接着下。
- **下载完成后，核对文件是否完整。** 如果有官方 SHA-256 摘要，应用默认会自动校验。下载来源和校验结果都显示在文件名旁边。

如果官方连接仍不稳定，可以在「网络诊断」里分别检查网页、API 和附件服务器。也可以在「应用设置 → 网络优化」里启用备用下载通道。**第三方通道默认关闭**，仅用于有可信 SHA-256 摘要的公开附件。

## 一个版本有 24 个文件，该下哪一个？

试试在「版本查询」里输入 `cli/cli`。以 GitHub CLI 的 `v2.107.0` 为例，在搭载 Apple 芯片的 Mac 上，应用会从 24 个文件中挑出 `gh_2.107.0_macOS_arm64.zip`，放在列表第一位。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/release-dark.png">
  <img src="docs/screenshots/release-light.png" width="100%" alt="查询 GitHub CLI 的 24 个发行文件，适合当前 Mac 的 ARM64 压缩包排在第一位">
</picture>

给另一台电脑下载也很方便。选中 **Windows** 和 **x64**，列表就只显示匹配的文件。需要旧版时，切换版本或直接粘贴那一版的 Release 链接。

## 下次想更新，先看「我的应用」

下载成功后，项目会自动收录到「我的应用」。每张卡片都把 **最近下载版本** 和 **最新稳定版** 并排显示。

比如下图中的 jq，上次下载的是 `jq-1.8.1`。点「查看版本」就能读到 `jq-1.8.2` 的更新日志，再决定要不要下载。

还没下载过的项目也能手动添加。常用的可以收藏置顶，暂时不想跟进的可以单独暂停检查。

![我的应用按仓库展示下载记录，收藏的 GitHub Downloader 已是最新版，jq 的两个版本不同](docs/screenshots/library.png)

## 安装与首次打开

**Windows x64** 下载并运行安装程序即可。使用免安装版时，请先完整解压 ZIP，再打开文件夹中的 `GitHub Downloader.exe`。

**macOS** 的 DMG 同时支持 Apple Silicon 和 Intel。打开 DMG，把 GitHub Downloader 拖到「应用程序」，再从那里启动。

<details>
<summary>macOS 提示无法验证开发者，怎么打开？</summary>

当前版本使用临时签名，未使用 Apple Developer ID 签名，也未经过 Apple 公证。仅在确认文件来自[本项目发布页](https://github.com/lifei6671/github-downloader/releases/latest)且未被篡改后继续。

1. 从「应用程序」尝试打开一次，关闭系统提示。
2. 前往「系统设置 → 隐私与安全性」，向下滚动到「安全性」。
3. 在 GitHub Downloader 旁点击「仍要打开」，按提示验证身份并确认打开。

如果系统明确提示应用已损坏或会损害电脑，请停止安装。参阅 [Apple 官方说明](https://support.apple.com/zh-cn/102445)。

</details>

<details>
<summary>会自动更新我下载的软件吗？</summary>

不会。「我的应用」记录你下载过的版本，不扫描电脑上的已安装软件。是否下载和安装新版由你决定。

GitHub Downloader 自身支持[应用内更新](docs/software-updates.md)。打开「应用设置 → 关于软件」即可检查更新。

</details>

<details>
<summary>想用命令行下载或写脚本？</summary>

在[发布页](https://github.com/lifei6671/github-downloader/releases/latest)下载文件名包含 `-cli-` 的 ZIP。先退出桌面应用，再进入解压出的 `github-downloader-cli` 目录，运行以下命令查询 GitHub CLI 的最新版本。

```sh
./github-downloader-cli release cli/cli
```

更多用法见[命令行与构建指南](docs/build-and-cli.md#cli)。

</details>

## 参与项目

遇到下载问题，欢迎[提交 Issue](https://github.com/lifei6671/github-downloader/issues/new)，附上操作系统、公开仓库链接和错误提示。请隐去个人路径、令牌和临时下载地址。

[从源码构建](docs/build-and-cli.md) · [技术文档](docs/README.md) · [第三方声明](THIRD_PARTY_NOTICES.md) · [MIT 许可证](LICENSE)
