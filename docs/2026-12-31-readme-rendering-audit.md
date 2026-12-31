# GitHub README 渲染兼容性核查

2026-12-31，桌面端工作区，MyGo `v1.0.0-beta.19`。验收以内容完整、目标可达、阅读顺序正确为准。文末保留修复前的样例和对照资料。

## 修复与验收

| 范围 | 当前行为 |
| --- | --- |
| 章节和折叠 | 桌面工具栏提供目录、复制章节链接和查看原文件。按原文标题顺序保留重名标题和翻译前的定位，识别 HTML 自定义锚点。折叠区遵循 open，跳入关闭的区段时自动展开。带链接的摘要将展开按钮与链接分开 |
| 表格与引用 | 图片、表外引用和脚注使用独立单元格，链接回到主文档处理。保留表题、表头、百分比列宽、跨列和跨行占位，跨行内容只显示一次。相邻表格和容器内的表格可以分开显示。无法构成规则网格的嵌套表按行和单元格分隔 |
| 正文与命令 | 处理常用 HTML 行内样式、列表、术语和定义、引用、分隔和图题。预格式化命令保留换行和缩进，代码示例不发起图片请求。正文展开 Emoji 短码，原始 URL 及代码保持原样 |
| 图片和外链 | 可预览图片与外层链接提供独立入口。无法自动加载时保留说明、文件名或资源链接。Shields 徽章用文字显示。GIF 预览为静帧，可打开原文件。同一所有者、同一 ref 的其他公开仓库图片可经匿名 GitHub Raw 加载。SVG、其他所有者的图片和视频通过链接查看，不自动下载外站资源 |
| 格式与降级 | 保留 YAML 文档头、数学表达式与图形源码。Mermaid、GeoJSON、TopoJSON、STL 等围栏保留语言和复制入口。新增 .mdown、.mkdn 识别，AsciiDoc 沿用常用子集。其他格式按文字显示，保留显式 HTTPS 地址和原文件入口，不运行宏、脚本或嵌入页面 |

使用 TwinDesk v3.6.5 原文和模拟译文检查目标。48 个自定义锚点都能在所属原生视图定位，79 处片段引用均保留，含 9 处图片外层链接。5 张 HTML 表和 30 组折叠区均可识别。实测通过目录跳转到 Pro、展开首次启动说明、由其中的链接跳进另一折叠区。90 个图片标签中 56 个进入图片列表，33 个显示为文字徽章，其余 1 个 SVG 保留资源入口。首屏使用该版本的真实 PNG 样本，未逐一下载所有图片、运行第三方程序或调用线上翻译。

另用 TwinDesk 本地 README 与微软译文缓存的隔离副本验证。首次打开时 1,641 个不同文本片段全部命中，原文和译文可直接切换，翻译请求为零。滚动至插件表格后，来自 `InukaAsith/twindesk-plugins` 的 7 张图片均通过匿名 Raw 返回 HTTP 200，成功解码并保留插件链接。正文所属仓库核验使用测试响应，图片走实际网络。单次打开的自动下载预算仍为 12 张、32 MiB，读取已缓存的图片不消耗额度。

[回归用例](../internal/ui/readme_compat_test.go)采用离线最小样本。用 `go test ./internal/ui ./internal/readme ./locales` 和对应的 `go vet` 检查。真实文档验证单独执行，不把外部仓库或网络接入日常测试。

## 修复前的 TwinDesk 样本

采用 [v3.6.5 原文](https://github.com/InukaAsith/TwinDesk/blob/v3.6.5/README.md) 和当前 UI 的解析、重排与原生视图。对照[仓库首页](https://github.com/InukaAsith/TwinDesk)的主题单独测试，主题来自仓库元数据，和文档语法相互独立。

| 原文 | 实际结果 | 影响 |
| --- | --- | --- |
| 5 张 HTML 表 | 解析出 5 张，列数依次为 4、2、5、2、2。原生下载区共 7 个单元格 | Download 和 Pro 的列布局已恢复 |
| 48 个不同的 `<a name>` | 预处理后没有保留这些标签。将 48 个名字逐个传给渲染后主文档的 `ScrollToAnchor`，仅 5 个与自动标题锚点重合 | 原文的 79 处片段引用涉及 32 个目标，其中 28 个目标在主文档中找不到，涉及 72 处引用，包含 `#download-pro`。这是目标查找结果，未逐个模拟点击 |
| 30 对 `details/summary` | 摘要和正文通常可读，折叠结构、默认展开状态和切换操作丢失 | 长文难以定位，标题与内容可能连在一起 |
| 90 个 `img` | 49 个进入图片列表，33 个 Shields 徽章转为本地文字，7 张跨仓插件图与 1 张同仓 SVG 未进入图片列表 | 插件图均包有链接。降级为替代文字时外层操作也丢失。入列数不代表成功解码数 |

**判断标准**　优先保证信息完整、操作可达、阅读顺序正确。下表的“复现”表示用原文或最小输入跑过当前渲染链的对应步骤。“代码”表示从当前实现确认的能力边界，未逐项做原生交互验证。GitHub 的私有清洗规则和未公开扩展不作为完整性承诺。

## 修复前的内容与操作问题

| 场景与最小输入 | 修复前结果 | 最低验收 |
| --- | --- | --- |
| 自定义锚点 `<a name="demo"></a>` 与 `[跳转](#demo)` | 复现。HTML 处理只取 href，丢弃 name 和 id。自动标题仍可用 | 保留空锚点。普通段落、徽章和表格内链接可定位主文档。翻译后仍可使用原锚点 |
| 表格内引用式链接、脚注、跨段跳转 | 代码。管道表格和 HTML 单元格使用独立 Markdown 视图，外层定义和跳转目标不会自动共享 | 用表外定义和表内引用交叉测试，保留原文的目标和脚注顺序 |
| `[![说明](https://example.org/a.png)](https://example.org/demo)` | 复现。只剩说明文字。去掉说明后整个入口消失。没有 alt 的外站 HTML 图片同样可完全消失 | 即使不能加载，也要保留可识别的链接、原图或原文入口。图片预览与外层链接仍分开 |
| HTML 链接的目标含括号，如 `<a href="https://example.org/a(b)">文档</a>` | 复现。正文仅剩文字，地址仍存在于内部链接列表 | 用安全的目标编码保留地址。继续经过统一的外链检查 |
| Markdown 管道表格中放 `![示例](a.png)` | 复现。图片占位符前后的空行截断数据行，右侧单元格落到表外 | 同行其他单元格、图片、链接和随后各行都在原位置。覆盖引用式图片、徽章及翻译 |
| 带 `rowspan` 的不等宽物理行、相邻无空行的多个表、外包 `div` 的表 | 复现。整表退化成普通文字，单元格可能粘成一串。嵌套表也会退回普通 HTML 处理 | 能保留表格时保留结构。复杂表至少按行、单元格分隔，保留标题、说明、链接与图片 |
| `<ul><li>A</li><li>B</li></ul>`、`dl/dt/dd`、`blockquote` 后跟 `hr` | 复现。相邻项目、术语和定义、引文和正文可能直接拼接 | 保留列表顺序、层级、引用边界和分隔。标题与内容至少独立成行 |
| `<pre><code>` 中的多行命令 | 复现。文字被转义到普通段落，代码块语义、预排版和整块复制入口丢失 | 保留换行、缩进、字符及复制结果。不得翻译命令或触发代码示例内的资源加载 |

## 修复前的其他兼容性差异

| 类别 | 修复前支持与缺口 |
| --- | --- |
| 标题和导航 | 代码。常规标题与重复标题的自动锚点由 MyGo 处理。缺少 GitHub 的标题目录和复制章节链接入口。译文标题可能生成不同的锚点 |
| 文本与换行 | 代码。普通段落、软换行、强制换行、实体、转义、分隔线、粗斜体、删除线、行内代码有基本支持。HTML 的 `br` 在正文、居中块与表格中走不同分支，独立换行可被忽略。居中或含徽章段落使用单独的富文本路径，嵌套样式、脚注、公式等不能假设与普通段落等价 |
| 列表、引用、提示和脚注 | 复现与代码。Markdown 有序、无序、嵌套列表、任务项、引用、五种 GitHub 提示块、文末脚注有基础支持。验证了任务标记、TIP 与简单脚注能通过预处理。没有覆盖所有嵌套组合 |
| 链接 | 代码。普通 HTTPS、相对文件、仓库根路径、常规引用式链接与自动链接有基础支持。仅允许用户主动打开合规目标。HTTP、mailto、任意协议及部分带查询的仓库相对路径受限。目录、同文件片段、文件行号与转义路径需分别验收 |
| HTML 行内样式 | 复现与代码。`b/strong`、`kbd`、上下标进入普通排版。`em/i`、`ins`、`del/s`、`code` 等样式在预处理时丢失。`samp`、`var`、`ruby/rt`、`mark`、`small`、`wbr` 等没有专门映射，注音可能与正文混排。非官方文档列出的标签需再用 GitHub 实页确认 |
| HTML 区块 | 复现与代码。标题、段落、部分居中可用。`details/summary`、图题、表题、右对齐、单元格垂直对齐、宽度比例、表头与数据格区分不足。Markdown 管道表的列对齐和 HTML 表的属性是两条路径 |
| Emoji | 复现。Unicode 表情保留，`:rocket:` 仍为短码。项目已有短码映射，README 未复用。代码、URL、转义文本应保持原样 |
| 图片、徽章与媒体 | 代码。同仓同 ref 的 PNG、JPEG、WebP、GIF 可进入位图处理，GIF 仅静帧。支持部分 `picture/source` 浅深色切换和宽度提示，没有通用响应式候选选择、SVG 渲染及视频播放器。GitHub 上传视频应至少保留可打开的 HTTPS 地址。不能把任意 HTML 视频标签等同于 GitHub 附件 |
| 代码和公式 | 复现与代码。围栏、缩进代码、语言高亮和复制有基础支持。单美元行内公式保留为文字，双美元公式显示 TeX，`math` 围栏走代码块。未做数学排版。还应覆盖 GitHub 的美元加反引号形式和货币反例 |
| 图表和模型 | 复现 Mermaid，其他按代码判断。`mermaid`、`geojson`、`topojson`、`stl` 没有专用可视化，保留可复制源码。无需为此执行远程脚本 |
| 文档头与文件格式 | 复现。YAML front matter 可被解析成分隔线和标题。代码只将 `.md`、`.markdown` 识别为 Markdown。`.mdown`、`.mkdn`、reStructuredText、Textile、RDoc、Org、Creole、MediaWiki、Pod 等取得正文后走纯文本。`.adoc/.asc/.asciidoc` 仅转换常用标题、列表、代码、链接和图片等子集 |

## 边界与验收顺序

- 先查 [文档预处理](../internal/ui/readme_document.go) 和 [HTML 标签处理](../internal/ui/readme_html.go)，再查 [表格拆分](../internal/ui/readme_table.go)、[章节定位](../internal/ui/readme_sections.go) 和 [原生视图](../internal/ui/readme.go) 的 `renderMarkdown`、`richParagraph`、`open`。预处理已经移除的语义无法靠调整字体恢复。
- 对照 [图片识别](../internal/readme/images.go)、[目标解析](../internal/readme/content.go) 和 [项目图片与链接策略](2026-12-23-app-discovery-and-release-reminders.md#74-正文渲染与图片预览)。外站图、其他所有者的图片与其他 ref 不自动访问。不要为了显示徽章开放任意网络请求。HTML 注释保持隐藏，不执行脚本、样式、嵌入页面或文档包含指令。
- 修复时先断言单元格、段落、目标和代码原文，再用原生视图验证点击、滚动、复制。至少交叉覆盖原文与译文、浅深色、宽窄窗口。对未实现的图形语法保留源码或查看原文入口。未对全部语法执行浏览器逐项比对。
- GitHub 对话中的颜色预览、提及通知、Issue/PR 反向引用、提交卡片、编辑任务状态等不计作 README 文件渲染缺失。GitHub Pages 插件、自定义 CSS 及任意脚本也不属于本次基线。

## 对照资料

- 基础和扩展语法见 [GFM 规范](https://github.github.com/gfm/)、[GitHub 写作语法](https://docs.github.com/en/get-started/writing-on-github/getting-started-with-writing-and-formatting-on-github/basic-writing-and-formatting-syntax)、[README 导航](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-readmes)及[自动链接的适用范围](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/autolinked-references-and-urls)。
- 区块与资源见 [表格](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/organizing-information-with-tables)、[折叠区](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/organizing-information-with-collapsed-sections)、[代码](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/creating-and-highlighting-code-blocks)、[数学表达式](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/writing-mathematical-expressions)、[图表和模型](https://docs.github.com/en/get-started/writing-on-github/working-with-advanced-formatting/creating-diagrams)与[视频附件](https://github.blog/changelog/2021-05-13-video-uploads-now-generally-available/)。
- 文件处理见 [GitHub Markup](https://github.com/github/markup#markups) 与 [YAML 元数据](https://github.blog/news-insights/product-news/viewing-yaml-metadata-in-your-documents/)。[HTML Pipeline 过滤器](https://github.com/gjtorikian/html-pipeline/blob/main/lib/html_pipeline/sanitization_filter.rb) 仅用于收集 HTML 边界样例，不能证明 GitHub 线上支持每项属性。
