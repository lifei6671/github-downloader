# GitTrove 桌面设计基准

**2026-12-12 生效。所有新界面及改版以 [Stitch 视觉稿](docs/design/README.md) 为准。** 桌面端使用 MyGo 原生绘制。此文件是入口，详细尺寸、状态和验收要求统一维护在 [UI 设计规范](docs/2026-12-13-ui-design.md)。

## 开发前先看哪一张图

1. 在索引里找到同页面、同主题、同状态的 **PNG**。先看全页，再看局部。PNG 决定区域顺序、比例、层次、颜色和选中态。
2. 查同名 **HTML** 的布局、间距、颜色和交互。截图与 HTML 有差异时按 PNG 还原可见结果。窗口按钮与标题栏优先看对应平台图。
3. 按 [原生实现规范](docs/2026-12-13-ui-design.md) 处理缩放、可读性、键盘操作和未出图状态。功能范围与真实数据遵循[产品需求](docs/2026-12-11-product-requirements.md)和[数据盘点](docs/2026-12-12-ui-data-inventory.md)。

| 设计参照 | 核心结构 |
| --- | --- |
| [Windows](docs/design/overview/windows-light.png) / [macOS](docs/design/overview/macos-light.png) | 左侧品牌、窗口水平居中的滑动胶囊导航，避让系统窗口按钮。导航位置以居中规则为准 |
| [连接概览（历史稿）](docs/design/overview/light.png) / [深色](docs/design/overview/dark.png) | 延迟曲线、检测环、数据源三列，下方是域名与通道、下载摘要 |
| [应用查询](docs/design/release-query/light.png) | 上方查询区、[项目搜索结果](docs/2026-12-22-project-search.md)、蓝色发行摘要、附件筛选与列表 |
| [下载任务](docs/design/downloads/light.png) | 速度、任务概览、存储三列，低矮窗口和空队列使用双卡，下方是任务列表 |
| [我的应用](docs/design/my-apps/grid-light.png) | 中性状态汇总、筛选搜索、版本对比卡片、居中详情弹窗 |
| [应用商城](docs/design/app-store/grid-light.png) / [快捷下载](docs/design/app-store/quick-download-light.png) | 分类侧栏、系统与架构筛选、加号添加与对勾移除、版本详情弹窗、快捷下载弹窗 |
| [共用应用详情](docs/design/README.md#app-detail) / [浅色](docs/design/app-detail/light.png) / [深色](docs/design/app-detail/dark.png) / [窄窗口](docs/design/app-detail/narrow-light.png) | 我的应用与应用商城共用标题、页签、README 和版本下载区。仅我的应用显示「自动下载」页签 |
| [网络诊断](docs/design/diagnostics/collapsed-light.png) / [展开](docs/design/diagnostics/expanded-light.png) | 检测结论、前后对照、备用通道、高级详情 |
| [应用设置](docs/design/settings/general-light.png) | 保留顶部主导航，设置内部使用左侧分类和右侧表单 |

2026-12-13 视觉调整沿用 Stitch 的页面结构和顶部导航。控件材质、紧凑布局与未检测状态按 [UI 设计规范](docs/2026-12-13-ui-design.md) 的更新规则执行。

## 全局约定

- 主导航固定为 **我的应用 → 应用商城 → 应用查询 → 下载任务 → 网络诊断 → 应用设置**。默认打开我的应用。关闭应用商城时隐藏商城，其余导航顺序不变。IP 地址库和备用通道属于应用设置。
- 使用 Stitch 的 Cobalt Mist Glass 视觉体系。冷色渐变画布、半透明面板、钴蓝重点区、深墨绿图表和反色选中胶囊共同形成层次。页面标题在 macOS 上为 26 DIP，在 Windows 上为 28 DIP，核心数字 36 DIP，最小文字 12 DIP。色值和字号见[主题与排版](docs/2026-12-13-ui-design.md#tokens)。
- 图形、按钮、输入和列表由原生组件绘制。截图用于对照，禁止整页贴图、嵌入原型网页或运行时请求原型 CDN。
- 图中域名数量、速度、成功率、路径、服务商和版本仅作示例。按服务状态渲染，未实现能力不得显示为已启用。

## 防止沿用旧版

2026-12-11 的全局可折叠左栏、Bettbox 视觉、Radix 专用色板、12/14/20 DIP 固定三档与底部查询框规则均已废止。现有代码、测试、历史截图和[实施记录](docs/2026-12-13-implementation-status.md)只反映对应版本的实现情况。发现差异时，保留业务行为，按新稿修正布局和相关验收用例。

交付视觉改动时列出对照稿路径，提交对应的原生渲染证据，明确主题、窗口尺寸、平台及未验证差异。不得仅凭构建成功或功能测试通过认定视觉已还原。
