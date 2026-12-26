# GitTrove Android 界面原型

[设计系统](gittrove_design_system.md) ｜ [Android 适配方案](../../2026-12-26-android-adaptation.md) ｜ [桌面端设计稿](../README.md)

共 17 组 Stitch 手机稿，宽度均为 390 px。仅商城首页提供深色截图。点击预览查看原图，点击 HTML 查看同名源码。页面和功能范围待评审。

[应用商城](#应用商城) / [搜索](#搜索) / [应用详情与选包](#应用详情与选包) / [我的应用](#我的应用) / [下载与安装](#下载与安装) / [设置](#设置) / [通用状态](#通用状态)

## 应用商城

| 商城首页，浅色 | 商城首页，深色 |
| :---: | :---: |
| [<img src="app-store/home-light.png" alt="商城首页，浅色" width="180">](app-store/home-light.png)<br>[HTML](app-store/home-light.html)　`_1` | [<img src="app-store/home-dark.png" alt="商城首页，深色" width="180">](app-store/home-dark.png)<br>[HTML](app-store/home-dark.html)　`_9` |

## 搜索

| 商城搜索结果 | GitHub 联网搜索中 |
| :---: | :---: |
| [<img src="search/local-results-light.png" alt="商城搜索结果" width="180">](search/local-results-light.png)<br>[HTML](search/local-results-light.html)　`_2` | [<img src="search/github-loading-light.png" alt="GitHub 联网搜索中" width="180">](search/github-loading-light.png)<br>[HTML](search/github-loading-light.html)　`github` |

## 应用详情与选包

| 应用介绍与发行信息 | 下载完成，待安装 | 当前发行版无适用 APK |
| :---: | :---: | :---: |
| [<img src="app-detail/overview-light.png" alt="应用介绍与发行信息" width="180">](app-detail/overview-light.png)<br>[HTML](app-detail/overview-light.html)　`_3` | [<img src="app-detail/install-ready-light.png" alt="下载完成，待安装" width="180">](app-detail/install-ready-light.png)<br>[HTML](app-detail/install-ready-light.html)　`_11` | [<img src="app-detail/no-compatible-apk-light.png" alt="当前发行版无适用 APK" width="180">](app-detail/no-compatible-apk-light.png)<br>[HTML](app-detail/no-compatible-apk-light.html)　`apk` |

| 历史版本 | 选择安装包 |
| :---: | :---: |
| [<img src="app-detail/version-history-light.png" alt="历史版本" width="180">](app-detail/version-history-light.png)<br>[HTML](app-detail/version-history-light.html)　`_13` | [<img src="app-detail/apk-selector-light.png" alt="选择安装包" width="180">](app-detail/apk-selector-light.png)<br>[HTML](app-detail/apk-selector-light.html)　`_4` |

## 我的应用

| 应用列表与更新状态 |
| :---: |
| [<img src="my-apps/list-light.png" alt="应用列表与更新状态" width="180">](my-apps/list-light.png)<br>[HTML](my-apps/list-light.html)　`_5` |

## 下载与安装

| 进行中的任务 | 下载任务详情 |
| :---: | :---: |
| [<img src="downloads/active-light.png" alt="进行中的任务" width="180">](downloads/active-light.png)<br>[HTML](downloads/active-light.html)　`_6` | [<img src="downloads/task-detail-light.png" alt="下载任务详情" width="180">](downloads/task-detail-light.png)<br>[HTML](downloads/task-detail-light.html)　`_7` |

| 已完成的下载 | 安装权限引导 |
| :---: | :---: |
| [<img src="downloads/completed-light.png" alt="已完成的下载" width="180">](downloads/completed-light.png)<br>[HTML](downloads/completed-light.html)　`_10` | [<img src="downloads/install-permission-light.png" alt="安装权限引导" width="180">](downloads/install-permission-light.png)<br>[HTML](downloads/install-permission-light.html)　`_12` |

## 设置

| 设置首页 | 第三方下载通道 |
| :---: | :---: |
| [<img src="settings/general-light.png" alt="设置首页" width="180">](settings/general-light.png)<br>[HTML](settings/general-light.html)　`_8` | [<img src="settings/third-party-channels-light.png" alt="第三方下载通道" width="180">](settings/third-party-channels-light.png)<br>[HTML](settings/third-party-channels-light.html)　`_15` |

## 通用状态

截图展示网络异常，HTML 中可切换到「空列表」。

| 网络异常与空列表 |
| :---: |
| [<img src="states/network-error-and-empty-light.png" alt="网络异常与空列表" width="180">](states/network-error-and-empty-light.png)<br>[HTML](states/network-error-and-empty-light.html)　`_14` |

## 原稿与预览

- 来源为 `stitch_gittrove_android_ui_prototype`。HTML 旁的编号或名称对应原导出目录，每组的 `screen.png` 和 `code.html` 已按页面、状态和主题成对命名。
- 两张应用详情稿共用[同一张配图](app-detail/images/image_1.png)。HTML 的本地页面链接已按新目录调整，原型中的「访问仓库」仍为占位链接。
- 浏览器预览依赖 Tailwind CDN 和 Google Fonts。离线查看布局和默认状态时请参考 PNG。
