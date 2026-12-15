# GitHub Downloader 桌面交互专项审计

基线为 2026-12-14 的 `master`，提交 `8bc249b`。Windows amd64，Go 1.27.5，[MyGo v1.0.0-beta.13](../go.mod)。本次限于审计、隔离测试与[实施计划](2026-12-14-interaction-improvement-plan.md)，未修改产品逻辑。文末逐项结论按原始清单顺序编号，业务检查单列为 B。

## 先解决哪几件事

最值得先改的是**保护下载进度，以及保住用户正在阅读、选择和编辑的内容**。最有价值的回归输入是同一条业务记录只改变一个无关字段，例如检查时间。这个微小变化目前能让用户失去整个附件选区。

|优先顺序|复现场景与后果|证据边界|改造|
|---|---|---|---|
|1|下载到一半按行尾叉号会直接发取消命令。引擎保存取消状态后删除临时文件|@D 验证回调，`downloader/engine.go:1017–1046` 验证清理路径。已完成任务有保护，未删除真实文件|T01 原位说明进度损失并保护操作代次|
|2|应用详情只更新检查时间，日志回到顶部，附件退出多选|@K、@N 分别复现。选中的页签仍在，丢的是页签内状态|T05 稳定内容身份，优先于列表性能改造|
|3|换分类丢失待建名称，外点添加框丢失仓库输入|@B、@M。提交失败保留文字的现有逻辑仍有效|T03 仅在显式放弃或成功后清理|
|4|查询 A 期间可输入 B，A 返回后两者并存|@H 为受控回填。结果有自己的仓库标题，未证实文件下载到了错误仓库|T02 明示结果来源，防止误认当前查询|
|5|整理时全选与连续选择不生效，搜索和重命名缺快捷入口|@A、@B、@J。文本自身的全选和剪贴正常|T04 按焦点分派命令|

未发现已证实的 P0。取消会丢掉可重新取得的传输进度，风险定为 P1。若发现可删除已发布文件、损坏历史或无意执行跨对象破坏操作，立即升为 P0。高频低成本的分类热区和附件文字点击可随首批交付。

## 统计口径

| 范围 | PASS | PARTIAL | FAIL | MISSING | N/A | BLOCKED | UNVERIFIED | 合计 |
|---|---|---|---|---|---|---|---|---|
| 通用 | 88 | 100 | 13 | 10 | 6 | 0 | 16 | 233 |
| 业务 | 4 | 6 | 4 | 0 | 0 | 0 | 0 | 14 |
| 全部 | 92 | 106 | 17 | 10 | 6 | 0 | 16 | 247 |

| 优先级 | FAIL | MISSING | PARTIAL | 明确失败与缺项 | 待验证 | 归并任务 |
|---|---|---|---|---|---|---|
| P0 | 0 | 0 | 0 | 0 | 0 | 0 |
| P1 | 14 | 3 | 30 | 17 | 0 | 5 |
| P2 | 3 | 3 | 72 | 6 | 16 | 11 |
| P3 | 0 | 4 | 4 | 4 | 0 | 2 |

同一故障可命中通用与业务多项。表内按检查项计数，最后一列按主责改造任务去重。PARTIAL 同时包含确有局部缺口与已验证部分路径但边界待验两类，不能把合计当作独立缺陷数。P1 影响输入、对象或操作连续性，P2 影响效率、视觉或需补证，P3 为需要验证收益的增强。PASS 的优先级代表保护现有行为的重要程度，成本指补充回归的相对工作量。N/A 以 P3 占位，不立项。

- PASS 限于列出的行为、平台与样本，依据具体事件分支、可观察断言或探针结果。PARTIAL 指已覆盖部分场景。FAIL 指有实测或可确定的实现冲突。MISSING 指适用入口中没有相应能力。
- N/A 对应没有可拖分隔条、文件改名或异步本地搜索等场景。BLOCKED 仅用于已证实且无法绕开的技术阻断。本次没有足够依据断定框架做不到某项能力。UNVERIFIED 记录证据不足的行为，原因和补验步骤在对应行。
- 成本低为局部事件、样式或文案，中为多状态联动、跨模块或多设备验证，高为需要变更引擎协议或框架。当前计划按复用已有能力估算，原生问题在最小复现后重新定级。

## 交互架构与操作地图

阅读范围以[文档索引](README.md)、[产品需求](2026-12-11-product-requirements.md)、[架构](2026-12-11-architecture.md)、[应用库](2026-12-12-application-library.md)、[传输](2026-12-11-download-engine.md)、[网络](2026-12-11-network-optimization.md)、[通道](2026-12-11-source-manager.md)、[设计基准](../DESIGN.md)、[界面规范](2026-12-13-ui-design.md)和[设计稿索引](design/README.md)为准。正文中 `ui/…`、`store/…` 等路径相对仓库的 `internal/`，`M/…` 相对 Go 模块缓存中锁定的 `github.com/egoist/mygo@v1.0.0-beta.13/`。数字为该基线文件行号，紧跟函数、测试或包级变量。

|界面及入口|真实操作链|边界与状态|
|---|---|---|
|窗口、导航、关闭| `ui/desktop.go:22 Run` 创建窗口，`ui/shell.go:136,159,194 render/titleBar` 切换可见页，`ui/window.go:99 quitDialog` 处理退出确认|首次 1180×840，最小 820×600。六页常驻，离开应用页清详情，进入时异步核对下载|
|连接概览| `ui/overview.go:80,210,403,463` 连接检测、线路、近期下载，`ui/asset_order.go:80,249` 处理拖放与箭头|检查结果保留未测、失败、成功区别。拖动通道预览与写入分开，键盘按排列轴移动|
|版本查询| `ui/release.go:103 composer` 输入、粘贴、最近仓库，`ui/desktop.go:205` 解析和查询，`ui/release.go:249` 按需切版|仓库查询与附件直链分支不同。后者直接入队，不能用旧版本的附件替代|
|发行文件、日志| `ui/assets.go:71,174,232` 本机筛选、分组、多选，`ui/asset_status.go:162,198` 提交、重试、找文件，`ui/release.go:202,219` 排版与复制|文件可跨筛选保留勾选。代码块换行，链接校验协议与用户信息后交给打开策略|
|下载任务| `ui/tasks.go:320,382,459` 文件名过滤、展开、暂停、继续、重下、取消、复制，`ui/desktop.go:178,291` 调用队列|手动换页保持搜索，从入队或定位跳转会主动清筛选。按创建时间倒序，行按任务 ID 复用|
|我的应用| `ui/library.go:353,418,643,842` 添加、搜索、检查、卡片、详情，`ui/categories.go:46,215,340,369,411` 分类计数、编辑、移动、整理、菜单|智能视图与分类数量来自全库。侧栏 208 DIP，内容宽不足 1000 转选择器。一级可空分类，界面以 0 表示未分类|
|网络诊断| `ui/diagnostics.go:63,191,308,441` 摘要、目标、耗时详情，`ui/network_controls.go:82,132,199` 检测、清理、候选|分开观察官方请求和备用通道。失败与未测见 `ui/overview_test.go:11`，缺基线见 `ui/motion_test.go:294`|
|应用设置| `ui/settings.go:135,196,520,634` 常规、网络、IP 地址、下载通道、下载和应用、数据、关于，`ui/local_selection.go:164` 与 `ui/asset_order.go:371` 管理优选和顺序|各页独立滚动容器，偏好经 `savePreferences` 写入。目录通过系统框，清理在行内确认|
|软件自身更新| `ui/software_update.go:75,137,198,271` 定时或手动检查、更新行、安装、详情|正在查看版本时推迟自动检查。`ui/toast_test.go:82,111` 验证显示操作与明确安装分开，本次未执行真实安装|
|托盘| `ui/window.go:141–155` 左键显示、右键面板，`ui/tray_preview.go:43,61` 悬停，`ui/tray_controls.go:22,74,129` 面板与任务|仅 Windows、macOS 启用。悬停门槛 300 ms，常态 100 ms、进入时 50 ms 采样，面板打开时不触发预览。测试覆盖面板命令和状态，系统托盘定位待验|

### 组件、输入、状态和数据

1. **输入与命中**　`M/ui/input.go:1053,1080` 分开处理释放与键盘激活，复核禁用状态。共享 `ui/shell.go:325 iconControl` 设置名称、提示与 32 DIP 命中区。局部覆盖可能缩小它。[UI 规范第 205 行](2026-12-13-ui-design.md#L205)的图标按钮下限为 28×28 DIP。文字编辑交给 `M/ui/textedit_input.go:259,411,428`，组合、业务按键、系统编辑分层。
2. **视觉与反馈**　`ui/theme.go:43,102` 定义双主题与交互色，`ui/font_windows.go:14` 注册 Raise Sans。滚动轨道宽 12、可见滑块宽 5、最小滑块长 30。动画由 `ui/motion.go:31,120,260,301` 管理折叠、导航、短反馈和等待，`ui/toast.go:28` 单设通知层。已知风险在控件覆盖与状态切换，本审计不重做配色。
3. **事件到业务**　`ui/desktop.go:96–109` 通过后台工作和 `Post` 回主线程，退出检查上下文。观测每 250 ms 采样，速率和时钟按秒，网络变化检查另有间隔。页面信号、派生过滤、按 ID 存储与可见项渲染各有生命周期。`ui/library.go:40–61` 回填前核对发行通道和分类修订，主查询的输入身份缺同类核对。
4. **持久化与恢复**　`store/categories.go:13,95,100,118` 用外键置空、事务排序及按旧分类匹配更新避免陈旧移动覆盖新值。`downloader/engine.go:765,916,1017` 分离检查点、最终发布与取消清理。窗口用 MyGo 的 `main` 状态键和用户数据目录下的 `window-state.json`，搜索、选项卡与草稿只存在于界面。下载历史只代表成功取得过文件。

### 设计判断依据

- **费茨定律与直接操纵**　边缘测试验证最后一个物理像素的价值。图标无需放大，增加可点面积和稳定邻项更有效。按下、移出、释放、右键分别检查，参考 [Windows 鼠标交互](https://learn.microsoft.com/en-us/windows/apps/develop/input/mouse-interactions)。
- **雅各布定律与肌肉记忆**　用 [Apple 键盘指南](https://developer.apple.com/design/human-interface-guidelines/keyboards)、[Windows 键盘指南](https://learn.microsoft.com/en-us/windows/apps/develop/input/keyboard-interactions) 与 [GNOME 键盘指南](https://developer.gnome.org/hig/guidelines/keyboard.html) 约束焦点和平台键。查找入口参考 [Chrome](https://support.google.com/chrome/answer/157179) 与 [Edge](https://support.microsoft.com/en-us/edge/keyboard-shortcuts-in-microsoft-edge)，对象改名在 Mac 上核对 [Finder](https://support.apple.com/en-us/102650) 的按键习惯。
- **希克定律与认知负荷**　主动作直接露出，次要动作收进对象菜单。借鉴 [Raycast](https://manual.raycast.com/keyboard-shortcuts) 与 [VS Code](https://code.visualstudio.com/docs/configure/keybindings) 的可发现键位，优先显示已有命令，不额外建立命令面板。标签要能区分继续、重试和从头下载。
- **泰斯勒定律与空间记忆**　交给程序核对任务代次、版本和选区身份。让用户只在不可恢复的进度损失或范围变化处判断。阅读锚点跟随对象，不要求记住滚了多少像素。上述参照用于建立预期，未将其他产品的行为当作本项目证据。

## 运行证据与复现

### 已执行的验证

- 项目在 Windows 上运行 `go test -count=1 -json ./...`。12 个包通过，2 个包无测试。按包含子测试的 Test 事件计，444 项运行，431 通过，13 跳过，0 失败。跳过的为 4 个真实网络用例、8 个可选渲染导出及 1 个锁测试的子进程入口。
- 后续以临时目录设置 `STITCH_PREVIEW` 运行下方渲染命令。8 个顶层测试通过，其中 7 个为上一步跳过的导出，另含分类。生成 218 份样本，抽查 5 份。未运行完整 `TestResponsiveScreens` 导出矩阵。未做真实镜像、生产下载、强制断电或跨平台构建。
- 在锁定的 MyGo 模块目录用 `go test -mod=readonly -count=1` 定向运行窗口状态、菜单、滚动、组合输入及 Windows IME 测试。左右子菜单意图、键盘菜单、拖拽自动滚动、键盘翻页、组合撤销以及候选位置换算均通过。窗口状态测试使用模拟后端。
- 另以 `go test -overlay` 在仓库外注入 14 个临时 `TestAudit*` 探针。实际运行 MyGo 视图、事件、帧布局和隔离存储。以测试器驱动鼠标、键盘、预编辑和时间。没有改业务文件、真实库或用户队列。探针中的记录值是判定依据，测试进程成功退出只说明观测完成。下表给出复建步骤，临时探针和截图未加入仓库。

```powershell
# 在仓库根目录执行，STITCH_PREVIEW 指向单独的导出目录
go test -count=1 ./internal/ui -run '^Test(CategoryScreens|TrayControlScreens|StitchScreens|SoftwareUpdateScreens|ReleaseControlScreens|SelectionScreens|TrayScreens|LocalSelectionScreens)$'
go test -count=1 ./internal/ui -run '^Test(RightEdgeScrollbarDrag|CategoryManager|CategoryWriteFailure|BatchAssetsAcrossFilters|TaskProgressPreservesRowInteraction|LibrarySearchFocus|ReleaseActionsAndNavigationPreserveScroll)$'
# 在 MyGo v1.0.0-beta.13 模块根目录执行
go test -mod=readonly -count=1 -run '^Test(WindowState|MenuAimsAtSubmenu(OnTheLeft)?|PopoverMenuKeyboard|MenuKeysThenPointer|DragScrollsContainers|KeyboardScrolling.*|InputComposition.*|TextInputPasteIsOneLine|GridViewMenuKey.*|IME.*|PhysicalKeyDoesNotEscapeIME)$' . ./ui ./internal/windows
```

### 可复现的观测记录

除特别说明，分类用 `ui/categories_test.go:18 categoryFixture` 的六项、Dev 和 Tools，任务和查询用 `shellFixture`。下表的探针名省略 `TestAudit`。每次注入状态后推进帧，涉及位置时再推进虚拟时钟。具体断言可在优化阶段转成常驻测试。

|证据|动作与观测|判读|
|---|---|---|
|@A Input|应用页发送 Cmd 修饰的 F，搜索未聚焦。点击后 Compose 输入 zhong 并回车未提交。提交中文后过滤，全选剪切得“中文”，粘贴、撤销和重做改变过滤结果。输入带空格的 motRIX 仅命中 Motrix。Tab 再 Shift+Tab 回到搜索|添加框预编辑 ni 回车无错误，提交“你”再回车出现校验错误。光标约 (407,383)，15 次 Tab 未进背景搜索，Esc 回到添加按钮。Cmd 在 Windows 测试中代表 Ctrl|
|@B Org|加号输入“待保存”后点 Dev，编辑信号为 nil。回全部进入整理，点 Motrix 再全选仍为 [1]，Shift 点 Zed 得 [1,5]，搜索 Motrix 后为 [1]|切换清空草稿，范围选没有扩展到中间项，过滤缩小提交集合|
|@C Menu|点 Motrix 更多，移至移动到分类，推进 400 ms，子层新建项矩形约 (836,465,150,26)。15 步、每步 15 ms 斜移，结束可见目标，Esc 后父菜单在，再按回到更多|同名入口也可能在背景，结合框架左右展开的 TestMenuAimsAtSubmenu 系列与 @V 判定。不能外推全部缝隙和速度|
|@D Risk|关闭动效，单行 5000/10000，替换 cancel 为计数函数。32×32 目标按住为 0，左移 65 再放开仍 0。连续两次 ClickAt 为 1、2|测到两次 UI 意图。引擎有 stopping 互斥与完成态保护，不能推断两次删除。文件后果来自源代码|
|@E Scroll|150 项奇偶分给两类。在 (700,440) 对 Dev 滚 1420，首个标题从 owner0 变 owner30，纵坐标约 282。切 Tools 从 owner31 起，再滚 590 到 owner43，切回 Dev 为 owner42，纵坐标约 272|以 y 大于 225 的首个仓库名作锚。返回未恢复 owner30|
|@F Mem|同一测试进程反复开含 55 节中文标题、粗体与行内代码的详情，首轮检查正文已绘制。每轮开关各推进 300 ms，Esc 后检查详情 ID 归零|每 20 轮采样一次，最后实等 1 秒。数据见下|
|@G Edge|80 个分类，卡片更多 24×24，Zone01 主区悬停后由 155 收至 126，更多 25×26。按住卡片移至侧栏 y=806，推进 60 帧每帧 16 ms，Zone01 离开可见树|确认横向重排和自动滚动启动。菜单已打开时 `ui/category_navigation.go:171` 保持更多可见，未复现旧版菜单弹出后漂移|
|@H Stale|用 beginQuery 替代实际发网，busy 为真时替换输入为 different/thing，按实际成功回调写入 jqlang/jq v2 并解除 busy。输入仍为前者，结果存在 jqlang|是编辑与未完成请求之间的错位。busy 阻止同时发起第二次查询。没有测到两个请求乱序或下载资源身份被改写|
|@I List|同一视图逐级注入 30、300、1000 条完成任务和应用，分别推进两帧并查找末项文本|任务末文件名都在节点树，应用末卡均未挂载。单次耗时见下|
|@J Data|隔离 SQLite，新增分类 Compose 输入 shuru 后回车，未忙且无空值错误。提交“输入👩‍💻”再回车，读回第 3 行原文。点 Dev 按 F2 未出现编辑器|确认实际写入和菜单外改名缺口。组合按键在 `M/ui/tester.go:775,791` 有模拟拦截|
|@K Refresh|100 个标题 Heading000 至 Heading099，详情日志滚 920，首个可见标题从 0 变 12。复制卡片切片，仅改第一项 Checked，重新发布并等一秒，首个标题为 0|旧标题 0 的 y 从约 -670 回到 250。正文完全相同，页签未主动切换|
|@L FileHit|单一 Windows ZIP，进入多选，点文件名中央后 Checked 为 false，再点有选择标签的框变 true|文件名与框是独立节点，无整行激活|
|@M Focus|添加应用输入 testrepo，点击背景 (10,410)，添加状态为关。发送 Esc 后再打开，全选复制为空|外点已使弹层退出，关闭后局部草稿不可恢复|
|@N AssetRefresh|应用 1 的发行 ID 8、附件 ID 1，详情发行文件页进入多选勾选 ZIP。新切片只改 Checked。刷新前勾选与批量按钮均为真，刷新后均为假，进入多选按钮又出现|同一版本的状态也丢失。与 @K 同一重建路径。真正换版仍须主动清理旧选择|
|@V 渲染抽查|category-submenu-en 在 820×600 向左展开且末项可见。batch-small-false 保留选择统计与下载按钮。downloads-light 中暂停、取消、展开相邻。panel-zh-Hans-darkfalse-idlefalse-100 长名中间省略。update-available-en 显示新版本与明确下载入口|导出图来自真实 MyGo 测试渲染。它们只佐证几何、文案和可见性，无法证明桌面合成、系统焦点和按键效果|

### 性能与内存证据

@I 从注入到两次 Frame 的单次墙钟样本依次为任务 9.485、16.411、40.842 ms，应用 1.554、0.663、0.525 ms。任务再发数值相同的切片并推进一帧约为 0、1.375、1.375 ms。计时粒度、增量挂载和热缓存会影响读数，零值只表示未测出间隔。不能据此推算帧率或断言交互卡顿。结合 `ui/tasks.go:371–375` 的全量 ForStore 与 `ui/library.go:574` 的 GridView，建议先测量长历史首建和重排。

@F 的内存列为字节，HeapObjects 为对象数，NumGC 为累计自然回收次数。未主动执行 GC 或归还内存。

|次数|HeapAlloc|HeapObjects|HeapInuse|HeapIdle|HeapReleased|Sys|NumGC|
|---|---|---|---|---|---|---|---|
|0|11478992|34920|14368768|14532608|6856704|38398200|15|
|20|27717160|111664|29564928|11919360|5988352|51800312|23|
|40|21153136|68461|23609344|17874944|7618560|51800312|30|
|60|22718904|67922|25042944|24829952|8577024|60451064|36|
|80|30528480|111071|32440320|17432576|9805824|60451064|41|
|100|19161472|43007|24240128|25632768|7397376|60451064|47|
|120|20959464|46827|23928832|25944064|5701632|60451064|52|
|再等 1 秒|20966064|46846|23928832|25944064|10420224|60451064|52|

各采样点均为 2 个 goroutine。第 80 至 100 轮 HeapAlloc 回落约 10.8 MiB，最后仍比起点高约 9.0 MiB。末秒 HeapReleased 增加约 4.5 MiB，说明有空闲堆页归还。Sys 从第 60 轮起采样值持平，仅代表 Go 运行时向系统取得的空间。HeapAlloc 也可能包含尚未收集的垃圾，不能直接当成存活对象或进程私有内存。窗口句柄、字体缓存、原生图形与 GPU、无效节点的引用链均未测。位图映射缺显式上限是独立代码发现，不能用它解释本次纯文本样本。当前证据不足以认定或排除泄漏。

### 平台与证据边界

本轮运行范围为 Windows 上的 Go 测试进程及 MyGo 渲染和事件测试。没有接管用户正在使用的客户端。真实窗口管理器、混合 DPI、候选窗、触控板惯性、系统减动、辅助技术和长时间进程需要独立设备或实机通道。没有完成 macOS 与 Linux 的原生交互验收。未用截图推断复制、键盘或业务成功。平台复核见计划 T14、T15，所有 UNVERIFIED 在各自“根因或限制”列注明原因。

## 逐项审计

同一节两张表以编号关联。第一张列现状和证据，第二张列预期与执行标准。静查指逐层跟踪实现，仓测指本轮运行过的仓库自动化，交互探针指上面的测试器操作或测量。验收列为后续复验方法，预期列为成功判据。每个待处理项有一个主责 T 编号，跨任务依赖在[计划](2026-12-14-interaction-improvement-plan.md)说明。

| 编号 | 领域 | 项数 | 明确失败或缺项 | 部分覆盖 | 待实测 |
|---|---|---|---|---|---|
| 01 | [鼠标命中区域与费茨定律](#01-鼠标命中区域与费茨定律) | 10 | 2 | 2 | 2 |
| 02 | [鼠标事件与点击容错](#02-鼠标事件与点击容错) | 10 | 1 | 3 | 0 |
| 03 | [菜单、浮层与鼠标意图](#03-菜单浮层与鼠标意图) | 13 | 0 | 5 | 1 |
| 04 | [拖拽、排序与直接操纵](#04-拖拽排序与直接操纵) | 13 | 0 | 1 | 0 |
| 05 | [滚动体验](#05-滚动体验) | 13 | 2 | 5 | 4 |
| 06 | [键盘与焦点管理](#06-键盘与焦点管理) | 17 | 2 | 10 | 0 |
| 07 | [中文输入法与文本编辑](#07-中文输入法与文本编辑) | 10 | 0 | 5 | 1 |
| 08 | [搜索与意图识别](#08-搜索与意图识别) | 13 | 4 | 5 | 0 |
| 09 | [连续操作与空间记忆](#09-连续操作与空间记忆) | 10 | 2 | 5 | 0 |
| 10 | [上下文与状态恢复](#10-上下文与状态恢复) | 12 | 3 | 5 | 0 |
| 11 | [表单与原地编辑](#11-表单与原地编辑) | 12 | 1 | 1 | 0 |
| 12 | [弹窗与交互层级](#12-弹窗与交互层级) | 11 | 0 | 4 | 0 |
| 13 | [撤销、容错与错误恢复](#13-撤销容错与错误恢复) | 14 | 2 | 8 | 0 |
| 14 | [异步任务与加载](#14-异步任务与加载) | 12 | 1 | 6 | 0 |
| 15 | [视觉稳定性与微交互](#15-视觉稳定性与微交互) | 13 | 0 | 7 | 2 |
| 16 | [窗口管理与响应式布局](#16-窗口管理与响应式布局) | 13 | 0 | 5 | 3 |
| 17 | [信息可访问性与平台一致性](#17-信息可访问性与平台一致性) | 11 | 0 | 9 | 1 |
| 18 | [认知负担与操作效率](#18-认知负担与操作效率) | 14 | 1 | 8 | 0 |
| 19 | [组件生命周期与性能](#19-组件生命周期与性能) | 12 | 2 | 6 | 2 |
| B | [业务流程专项](#b-业务流程专项) | 14 | 4 | 6 | 0 |

## 01 鼠标命中区域与费茨定律

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 01-01 | 最大化或全屏右缘滚动 | 六页 | PARTIAL | P2 | `ui/layout.go:55 edgeScroll` `ui/layout_test.go:230 TestRightEdgeScrollbarDrag` `M/internal/windows/titlebar.go:231 indexAt` | 六页三档末像素可拖，未在系统最大化与全屏实拖 | 静查、仓测 |
| 01-02 | 四边四角 | 窗框 | UNVERIFIED | P2 | `M/internal/windows/titlebar.go:185 layout` `M/internal/windows/topedge.go:89 topEdgeHit` `ui/shell_test.go:19 TestDragWindowAboveNavigation` | 顶部可拖，未逐点测外框 | 静查、仓测 |
| 01-03 | 顶边空隙 | 顶栏 | PARTIAL | P2 | `ui/shell.go:194 titleBar` `M/internal/windows/titlebar.go:231 indexAt` `ui/shell_test.go:40 TestStitchNavigationAndWindowControls` | 平台控制区独立，胶囊上方留拖动带 | 静查、仓测 |
| 01-04 | 图形与热区 | 通用 | PASS | P2 | `ui/shell.go:319 iconButton` `ui/shell.go:325 iconControl` | 16 图形放进 32 按钮 | 静查 |
| 01-05 | 小按钮 | 分类与卡片 | FAIL | P2 | `ui/library.go:694 card` `ui/category_navigation.go:40 navigation` `ui/category_navigation.go:241 navItem` `ui/shell.go:313 disclosureButton` @G | 更多分别 24×24、25×26，加号 26，展开沿用 32 | 静查、交互探针 |
| 01-06 | 复选与单选类标签 | 发行附件与设置 | FAIL | P2 | `ui/assets.go:232 releaseAssets` `ui/assets.go:295 assetRow` `ui/settings.go:215 preferenceContent` `ui/local_selection.go:81 localSelectionCard` @L | 点附件名未勾选，点框生效。设置说明与开关分列，DoH 名称传给开关 | 静查、交互探针 |
| 01-07 | 整行命中 | 分类与菜单 | PASS | P2 | `ui/category_navigation.go:220 navItem` `ui/category_navigation.go:230 navItem` `M/ui/menu.go:1217 rowIn` @G | 计数和名称同属主按钮，图标与更多独立 | 静查、交互探针 |
| 01-08 | 分隔拖动区 | 分类栏 | N/A | P3 | `ui/category_navigation.go:19 narrow` `ui/library.go:418 applicationGrid` | 固定栏与窄屏选择器 | 静查 |
| 01-09 | 相邻热区不重叠 | 操作行 | UNVERIFIED | P2 | `ui/feedback_test.go:223 TestTaskSummaryTogglesDetailsWithoutStealingActions` `ui/categories.go:447 cardSelection` @L | 已测任务行子操作，未扫整理模式交界像素 | 静查、仓测、交互探针 |
| 01-10 | 高频入口 | 六页 | PASS | P2 | `ui/shell.go:251 pageActionStyle` `ui/layout_test.go:12 TestPageActionStaysInPlace` | 页面主操作位置有不移位测试 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 01-01 | 最大化右边无死带 | 免精确瞄准 | 视口含右边距，外框由系统处理 | 保留末像素回归并验实机 | 六页溢出后沿最后一列拖动 | 中 | T14 |
| 01-02 | 四角缩放与最大化边缘匹配 | 盲操作可能落空 | 系统非客户区参与命中 | 记录原生边界返回值 | 还原与最大化逐边逐角点击 | 中 | T14 |
| 01-03 | 最大化高频入口可贴边 | 向上甩鼠标不能直选页 | 拖窗热区占顶带 | 仅最大化评估延伸命中 | 沿顶边扫六项和关闭，检查还原拖动 | 低 | T06 |
| 01-04 | 小图大靶 | 易点且不显拥挤 | 共享按钮定框 | 保留封装 | 点击图形外框内四角 | 低 | — |
| 01-05 | 达到项目 28 DIP 下限 | 易点到邻项 | 局部覆盖尺寸 | 统一外框 | 边缘各点一次不触发卡片 | 低 | T06 |
| 01-06 | 点关联文字同样切换 | 需要精确瞄框 | 文件名与勾选独立 | 共享单次切换，保留独立动作 | 点附件名和框各一次，再验带名开关和单选菜单项 | 低 | T06 |
| 01-07 | 主区整体可点 | 减少定位 | 行内分工明确 | 沿用整行菜单和弹性主区 | 点名称计数与行余白核对目标 | 低 | — |
| 01-08 | 有分隔条才需热区 | 无拖柄预期 | 响应式切换 | 保持自动布局 | 缩小窗口核对选择器 | 不适用 | — |
| 01-09 | 同一坐标只派发预期动作 | 边界可能误触 | 缺相邻热区坐标扫描 | 区分模式可用动作并测边界 | 整理前后逐按更多与卡片 | 中 | T14 |
| 01-10 | 主操作稳定易达 | 维持肌肉记忆 | 标题区固定槽 | 守住槽宽 | 切页面并触发忙态比坐标 | 低 | — |

## 02 鼠标事件与点击容错

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 02-01 | 按下反馈 | 通用 | PASS | P2 | `ui/theme.go:43 quietButtonStyle` `ui/motion_test.go:31 TestButtonTransitionContrast` | 按钮有按压色和状态过渡测试 | 静查、仓测 |
| 02-02 | 松开执行 | 任务 | PASS | P1 | `M/ui/input.go:1053 pointerUp` `ui/tasks.go:449 taskRow` @D | 按下零回调，完整点击一次 | 静查、交互探针 |
| 02-03 | 移出取消 | 任务 | PASS | P1 | `M/ui/input.go:1053 pointerUp` @D | 移左 65 后放开无回调 | 静查、交互探针 |
| 02-04 | 五态反馈 | 通用 | PARTIAL | P2 | `ui/theme.go:43 quietButtonStyle` `ui/shell.go:325 iconControl` `ui/categories.go:447 cardSelection` | 标准按钮有状态，覆盖选择需核对焦点可辨性 | 静查 |
| 02-05 | 双击幂等 | 下载 | FAIL | P1 | `ui/tasks.go:449 taskRow` `ui/desktop.go:292 view` `downloader/engine.go:1017 Cancel` @D | 连续两击发两次取消意图 | 静查、交互探针 |
| 02-06 | 连点去重 | 查询与任务 | PARTIAL | P1 | `ui/release.go:65 beginQuery` `ui/categories.go:149 write` `ui/tasks.go:449 taskRow` @D | 查询和分类有忙锁，取消可再派发 | 静查、交互探针 |
| 02-07 | 微移容错 | 拖拽 | PASS | P2 | `M/ui/dragdrop.go:244 move` `ui/categories_test.go:409 TestCategoryDragApp` | 框架距离门槛后才转拖动 | 静查、仓测 |
| 02-08 | 指针样式 | 排序与文本 | PARTIAL | P2 | `ui/asset_order.go:214 grip` `ui/asset_order_test.go:121 TestOrderHandlesFollowAndSnap` `ui/tasks.go:395 taskRow` | 抓取光标有断言，未采多平台光标 | 静查、仓测 |
| 02-09 | 禁用拦截 | 菜单与按钮 | PASS | P1 | `M/ui/input.go:1054 pointerUp` `M/ui/input.go:1080 activate` `M/ui/menu.go:350 choosable` `ui/category_navigation.go:86 categoryMenu` | 禁用项不可选，首末移动按位置禁用 | 静查 |
| 02-10 | 子事件隔离 | 任务 | PASS | P1 | `ui/tasks.go:382 taskRow` `ui/feedback_test.go:223 TestTaskSummaryTogglesDetailsWithoutStealingActions` `ui/feedback_test.go:279 TestTaskProgressPreservesRowInteraction` | 任务行展开与按钮操作分离 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 02-01 | 按住立即可辨 | 确认已命中 | 样式随按压变化 | 保留首帧反馈 | 按住采样再释放 | 低 | — |
| 02-02 | 释放才执行 | 允许反悔 | 引擎核对释放目标 | 保留释放语义 | 分别记录按下及抬起次数 | 低 | — |
| 02-03 | 拖出放弃点击 | 避免误操作 | 释放点复核 | 纳入按钮契约 | 按下移出再释放 | 低 | — |
| 02-04 | 正常悬停按压禁用焦点齐备 | 键盘可能迷失 | 复合行叠层 | 补焦点环并测两主题 | 逐状态截屏对照 | 中 | T16 |
| 02-05 | 同代仅受理一次 | 误取消且重复派发 | 行未锁定在途意图 | 引入代次确认与忙态 | 双击记录意图与最终状态 | 低 | T01 |
| 02-06 | 在途命令不重复 | 多次反馈或请求 | 防重分散 | 按业务身份合并 | 慢回调下连击十次核对写次数 | 低 | T01 |
| 02-07 | 抖动仍是点击 | 避免误拖 | 按下与激活分离 | 保留门槛 | 分别移动 1 与 8 DIP 后释放 | 低 | — |
| 02-08 | 文本、链接、拖柄可辨 | 可操作性不清 | 系统输出未采集 | 实机录指针变化 | 依次移入禁用项、输入、抓柄 | 中 | T14 |
| 02-09 | 键鼠均不能执行 | 防越界 | 控件与菜单门禁 | 保留双路径校验 | 首项点上移并按回车 | 低 | — |
| 02-10 | 子动作不触发行切换 | 保持阅读 | 独立操作区 | 保留行测试 | 复制、暂停后检查展开状态 | 低 | — |

## 03 菜单、浮层与鼠标意图

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 03-01 | 安全三角 | 移动菜单 | PASS | P2 | `M/ui/menu.go:1481 aiming` `M/ui/menu.go:1514 towardSubmenu` @C | 按轨迹与左右子层矩形判向 | 静查、交互探针 |
| 03-02 | 斜向进入 | 卡片 | PASS | P2 | `ui/categories.go:117 moveMenu` `M/ui/menu.go:1494 aim` @C | 斜移样例保持子层，框架双向用例通过 | 静查、交互探针 |
| 03-03 | 悬停延迟 | 菜单与托盘 | PARTIAL | P2 | `M/ui/menu.go:1455 followPointer` `M/ui/menu.go:1494 aim` `ui/tray_preview.go:43 hover` | 子菜单立即展开，转向宽限 300 ms，托盘等待 300 ms | 静查 |
| 03-04 | 间隙宽容 | 菜单 | UNVERIFIED | P2 | `M/ui/menu.go:1462 moved` `M/ui/menu.go:1603 openSub` @C | 已测一条轨迹，未在缝中停留 | 静查、交互探针 |
| 03-05 | 边界检测 | 浮层 | PARTIAL | P2 | `M/ui/menu.go:963 maxWidth` `M/ui/menu.go:1603 openSub` `ui/tray_controls.go:22 togglePanel` | 窗内菜单限宽，托盘另走系统窗口 | 静查 |
| 03-06 | 翻转方向 | 浮层 | PARTIAL | P2 | `M/ui/menu.go:1586 openSub` `M/internal/windows/flyout.go:68 PlaceFlyout` `ui/categories_test.go:74 TestCategoryScreens` @V | 820×600 子菜单向左翻转，未实测混合屏 | 静查、仓测、渲染抽查 |
| 03-07 | 触发点关联 | 分类 | PASS | P2 | `ui/category_navigation.go:171 navItem` `ui/category_navigation.go:245 navItem` `ui/categories_test.go:437 TestCategoryAppearanceAndOrder` `ui/categories_test.go:567 TestCategoryCardSubmenu` @C | 菜单打开时保留更多区，指针移入后菜单坐标有相等断言 | 静查、仓测、交互探针 |
| 03-08 | 外点关闭 | 添加与菜单 | PARTIAL | P1 | `M/ui/menu.go:747 show` `ui/library.go:353 addAppDialog` @M | 菜单可外点关，有内容的添加框也直接关闭 | 静查、交互探针 |
| 03-09 | Esc 层级 | 菜单 | PASS | P1 | `M/ui/menu.go:1667 key` @C | 一次退出子层，再次退出父层 | 静查、交互探针 |
| 03-10 | 焦点回归 | 弹层 | PASS | P1 | `M/ui/menu.go:1618 close` `ui/library.go:353 addAppDialog` @A @C | 关闭后分别回到添加和更多 | 静查、交互探针 |
| 03-11 | 上下文菜单 | 分类与卡片 | PASS | P2 | `ui/category_navigation.go:75 categoryMenu` `ui/categories.go:411 cardMenu` `ui/categories_test.go:567 TestCategoryCardSubmenu` | 按对象构建改名、移动、收藏等 | 静查、仓测 |
| 03-12 | 频率分层 | 卡片 | PASS | P2 | `ui/library.go:694 card` `ui/categories.go:411 cardMenu` `ui/library_test.go:135 TestViewLatestOnLibraryPage` | 查看版本直接可达，管理动作进更多 | 静查、仓测 |
| 03-13 | 快捷提示和方向键 | 分类菜单 | PARTIAL | P1 | `M/ui/menu.go:1637 key` `M/ui/menu.go:217 Shortcut` `ui/category_navigation.go:82 categoryMenu` | 支持方向键，分类动作未声明快捷提示 | 静查 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 03-01 | 容忍斜移 | 无需折线路径 | 框架计算交点 | 沿用框架 | 左右展开分别斜穿邻项 | 低 | — |
| 03-02 | 经过邻项仍可进入 | 减少重开 | 延后切换高亮 | 保留轨迹用例 | 15 步斜移再逐层退出 | 低 | — |
| 03-03 | 避开扫过误开 | 快速扫动可能换层 | 打开与关闭策略不同 | 先测误开率再调开启等待 | 快速划过、停留和折返对比 | 低 | T12 |
| 03-04 | 微缝不导致丢菜单 | 慢速移动可能中断 | 缺缝隙停留样本 | 补不同方向慢轨迹 | 逐像素跨缝停 100 ms | 中 | T14 |
| 03-05 | 按所在工作区裁限 | 屏幕边角可能截断 | 两种坐标空间 | 分别验证窗口和桌面 | 四角调出最长菜单 | 中 | T14 |
| 03-06 | 不足时换向 | 靠边项可能不可点 | 窗内几何与原生工作区不同 | 补左右及向上样本 | 贴右下展开两层 | 中 | T14 |
| 03-07 | 位置跟随对象 | 减少找菜单 | 菜单锚点机制 | 保留锚定 | 开更多后移到子层查位置 | 低 | — |
| 03-08 | 弹层按草稿风险处理 | 误点损失输入 | 关闭后局部状态消失 | 保留草稿或显式取消 | 输入后点背景并重开 | 中 | T03 |
| 03-09 | 仅关顶层 | 保留上下文 | 逐层键处理 | 保留事件消费 | 二级菜单连按两次 Esc | 低 | — |
| 03-10 | 触发项存在时返回 | 连续键盘操作 | 框架恢复焦点 | 保留回归测试 | 关闭后检查聚焦元素 | 低 | — |
| 03-11 | 对象相关动作可达 | 减少跳页 | 复用菜单构建器 | 同步右键与更多 | 比较同一卡片两种入口 | 低 | — |
| 03-12 | 常用直接、低频收敛 | 降低选择负担 | 卡片动作分层 | 保持主次 | 从卡片打开版本和管理 | 低 | — |
| 03-13 | 有命令即可见键位 | 学习成本高 | 业务未绑定菜单键位 | 命令与菜单共用映射 | 方向键移动并核对本地键名 | 中 | T04 |

## 04 拖拽、排序与直接操纵

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 04-01 | 起拖距离 | 卡片 | PASS | P2 | `ui/category_navigation.go:135 bindCardDrag` `M/ui/dragdrop.go:244 move` `ui/categories_test.go:409 TestCategoryDragApp` | 框架移动距离达到 4 DIP 才起拖 | 静查、仓测 |
| 04-02 | 拖影 | 卡片 | PASS | P2 | `ui/category_navigation.go:156 bindCardDrag` `M/ui/dragdrop.go:515 paint` `ui/categories_test.go:353 TestCategoryDragPreview` | 隐藏原格，底色边线强化半透明副本 | 静查、仓测 |
| 04-03 | 放置资格 | 分类 | PARTIAL | P2 | `ui/category_navigation.go:210 navItem` `ui/categories.go:340 move` @G | 可变更分类高亮，同类和智能区无积极提示 | 静查、交互探针 |
| 04-04 | 插入点 | 分类与通道 | PASS | P2 | `M/ui/list_reorder.go:131 lineAt` `M/ui/list_reorder.go:237 dragPaint` `ui/asset_order.go:196 style` `ui/asset_order_test.go:121 TestOrderHandlesFollowAndSnap` | 列表绘插线，通道邻项让位 | 静查、仓测 |
| 04-05 | 边缘自动滚 | 分类 | PASS | P2 | `M/ui/dragdrop.go:603 autoScroll` `M/ui/dragdrop.go:654 edgeScroll` @G | 侧栏底部停留后首项滚出 | 静查、交互探针 |
| 04-06 | 距离调速 | 分类 | PASS | P2 | `M/ui/dragdrop.go:668 edgeScroll` `M/ui/dragselect.go:34 dragScrollSpeed` | 速度随临边距离增长且封顶 | 静查 |
| 04-07 | 跨控件捕获 | 卡片 | PASS | P2 | `M/ui/dragdrop.go:227 move` `ui/category_navigation.go:210 navItem` `ui/categories_test.go:409 TestCategoryDragApp` @G | 离开卡片后侧栏仍处理拖动 | 静查、仓测、交互探针 |
| 04-08 | Esc 撤回 | 排序 | PASS | P1 | `M/ui/dragdrop.go:483 escape` `ui/asset_order.go:247 grip` `ui/asset_order_test.go:121 TestOrderHandlesFollowAndSnap` | 取消结束拖动并重置临时偏移 | 静查、仓测 |
| 04-09 | 失败一致性 | 分类 | PASS | P1 | `ui/categories.go:149 write` `ui/category_navigation.go:68 order` `store/categories.go:100 OrderCategories` `ui/asset_order.go:86 bind` `ui/categories_test.go:516 TestCategoryWriteFailure` | 写失败走错误路径，成功发布顺序 | 静查、仓测 |
| 04-10 | 拖宽限制 | 侧栏 | N/A | P3 | `ui/category_navigation.go:19 narrow` | 无可调分隔条 | 静查 |
| 04-11 | 双击复位 | 侧栏 | N/A | P3 | `ui/category_navigation.go:19 narrow` | 无用户拖宽值 | 静查 |
| 04-12 | 替代动作 | 分类与通道 | PASS | P2 | `ui/category_navigation.go:86 categoryMenu` `ui/categories.go:117 moveMenu` `ui/asset_order.go:249 grip` `ui/asset_order_test.go:91 TestOrderHandleInput` | 菜单上下移和归类，通道有键盘 | 静查、仓测 |
| 04-13 | 顺序落盘 | 排序 | PASS | P1 | `ui/category_navigation.go:68 order` `store/categories.go:100 OrderCategories` `ui/categories_test.go:264 TestCategoryManager` `ui/asset_order_test.go:192 TestOrderDropPersistsAfterRestart` | 分类写序，通道重启测试通过 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 04-01 | 遵循框架门槛 | 防手抖 | 原生 DragFrom | 不自设定时起拖 | 小移再长拖对照 | 低 | — |
| 04-02 | 拖动对象清楚 | 减少只拖文字的错觉 | 自绘叠底 | 保留深浅回归 | 覆盖密集文字移动 | 低 | — |
| 04-03 | 拒放和接收均可辨 | 难区分未命中与禁止 | 仅正向高亮 | 补禁放指针并排除原类 | 拖入同类、异类和智能区 | 低 | T06 |
| 04-04 | 落点可预判 | 减少错序 | 不同排序容器各有预览 | 保留插线与让位 | 上下半行分别释放 | 低 | — |
| 04-05 | 可达屏外目标 | 免中断重拖 | 框架逐帧滚动 | 保留长栏回归 | 80 类拖到底部等待 | 低 | — |
| 04-06 | 越近越快 | 支持精细定位 | 分段距离函数 | 保留速度曲线 | 同帧数比较边缘及中段位移 | 低 | — |
| 04-07 | 持续跟踪 | 可直接归类 | 引擎维护活动源 | 保留跨区测试 | 从末列拖至侧栏 | 低 | — |
| 04-08 | 回原序不写库 | 放心试拖 | 提交在放下阶段 | 保留撤销路径 | 跨两行按 Esc 再松开 | 低 | — |
| 04-09 | 不因拖动失败改数据 | 保护组织结果 | 写后发布 | 补实际拖放锁库用例 | 锁库排序后查原序 | 低 | — |
| 04-10 | 可调时限定宽度 | 无越界拖宽 | 固定栏 | 保持现状 | 核对断点 | 不适用 | — |
| 04-11 | 可调时还原 | 无待复位值 | 布局自动计算 | 保持现状 | 缩窄再拉宽 | 不适用 | — |
| 04-12 | 免拖动也可完成 | 降低精度要求 | 共享写路径 | 保留替代入口 | 仅用菜单或键盘完成 | 低 | — |
| 04-13 | 重载保序 | 避免重复整理 | 写存储或偏好 | 保持回读验证 | 重排后重新打开存储 | 低 | — |

## 05 滚动体验

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 05-01 | 滚动条命中 | 六页 | PASS | P1 | `ui/layout.go:55 edgeScroll` `ui/layout_test.go:230 TestRightEdgeScrollbarDrag` | 右边缘可拖，范围为测试客户区 | 静查、仓测 |
| 05-02 | 三种滚动输入 | 桌面 | PARTIAL | P2 | `M/internal/windows/surface.go:1444 wheelLines` `M/internal/windows/dmanip.go:458 contentUpdated` `ui/layout_test.go:230 TestRightEdgeScrollbarDrag` @E | 有轮滚、精密触控路径和拖条，未用真触控板 | 静查、仓测、交互探针 |
| 05-03 | 滚动流畅性 | 长列表 | UNVERIFIED | P2 | `ui/tasks.go:374 taskContent` `ui/library.go:574 applicationGrid` @I | 测了建树时间，未采呈现帧 | 静查、交互探针 |
| 05-04 | 速度习惯 | 系统 | UNVERIFIED | P2 | `M/internal/windows/surface.go:1229 message` `M/internal/windows/surface.go:1444 wheelLines` | 能追到消息分派，未切系统行数 | 静查 |
| 05-05 | 滚动归属 | 嵌套区 | UNVERIFIED | P2 | `ui/library.go:946 appTabs` `M/ui/scrollkeys.go:127 scrollKeyIn` | 详情和列表均可滚，未验内层到边 | 静查 |
| 05-06 | 虚拟化 | 任务与应用 | PARTIAL | P2 | `ui/library.go:574 applicationGrid` `ui/tasks.go:374 taskContent` `ui/assets.go:228 releaseAssets` @I | 应用仅挂可见附近项，任务千行末项已挂载 | 静查、交互探针 |
| 05-07 | 返回位置 | 跨页 | PARTIAL | P1 | `ui/shell.go:105 render` `ui/shell_test.go:241 TestReleaseActionsAndNavigationPreserveScroll` `ui/categories.go:101 choose` @E | 版本页返回保位，分类共用偏移 | 静查、仓测、交互探针 |
| 05-08 | 独立位置 | 分类 | FAIL | P1 | `ui/library.go:574 applicationGrid` @E | 返回开发类从 30 变为 42 | 静查、交互探针 |
| 05-09 | 刷新锚点 | 更新日志 | FAIL | P1 | `ui/library.go:878 details` `ui/library.go:946 appTabs` @K | 只变检查时间，标题 12 回到 0 | 静查、交互探针 |
| 05-10 | 增删保位 | 任务与应用 | PARTIAL | P1 | `ui/tasks.go:320 taskContent` `ui/shell_test.go:375 TestTaskListNewestFirstAcrossStates` `ui/layout_test.go:146 TestLibraryKeepsVisibleItemWhenColumnCountChanges` | 最新在前，改列保位已有测试，插入无对象锚点 | 静查、仓测 |
| 05-11 | 异步图片占位 | 卡片 | PASS | P2 | `ui/library.go:142 putArt` `ui/library.go:338 art` `ui/library.go:655 card` | 外框 40，图片 36，未加载显示首字 | 静查 |
| 05-12 | 翻页键 | 长列表 | PARTIAL | P1 | `M/ui/scrollkeys.go:14 scrollKeyDelta` `M/ui/scrollkeys.go:43 scrollKey` `M/ui/textedit_input.go:428 editKey` | 框架支持四键，具体落点依赖焦点 | 静查 |
| 05-13 | 自动滚动停止 | 拖动 | UNVERIFIED | P2 | `M/ui/dragdrop.go:612 scrollStep` `M/ui/dragdrop.go:433 end` @G | 测到启动，未量停止后的惯性 | 静查、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 05-01 | 靠边可操作 | 滚轮损坏仍可用 | 外层滚动内层留白 | 保留测试 | 右缘上下拖动比较首项 | 低 | — |
| 05-02 | 三种输入均可滚 | 触控惯性未知 | 后端设备差异 | 实测真实设备 | 滚轮、双指、拖条分别到底 | 中 | T14 |
| 05-03 | 无闪动掉帧 | 长会话可能卡顿 | 缺合成器帧时 | 记录滚动帧分位 | 千行往返滚 30 秒 | 中 | T15 |
| 05-04 | 响应系统偏好 | 步长不符预期 | 缺设备配置对照 | 记录行数与位移 | 切单行、多行、整屏 | 中 | T14 |
| 05-05 | 指针所在区域优先 | 外层可能误动 | 缺边界轨迹 | 验证滚动交接 | 详情滚到底续滚并关闭 | 中 | T14 |
| 05-06 | 成本接近可视量 | 长历史首建慢 | 普通循环挂全部行 | 先虚拟化任务再评估附件 | 对比三档挂载量 | 中 | T11 |
| 05-07 | 回到原处 | 需重新定位 | 隐藏保留仅到页面级 | 存逻辑视图锚点 | 跨页跨类往返 | 中 | T05 |
| 05-08 | 各自恢复 | 反复找应用 | 同一网格复用偏移 | 按分类存首项 | 两类各滚不同距离再返回 | 中 | T05 |
| 05-09 | 正文未变不跳 | 阅读中断 | 时间进入内容键 | 按正文身份复用滚动节点 | 长文中段只改 Checked | 中 | T05 |
| 05-10 | 可视首项稳定 | 可能误点新行 | 重排只保偏移 | 按 ID 恢复 | 顶部插入并删除前一行 | 中 | T05 |
| 05-11 | 首帧预留空间 | 避免文字跳动 | 固定图形槽 | 保留加载前框 | 比较图标加载前后标题位置 | 低 | — |
| 05-12 | 非编辑时正确翻页 | 不易发现焦点归属 | 滚动按焦点路由 | 补主列表焦点入口测试 | 分别在搜索框和列表按四键 | 中 | T04 |
| 05-13 | 离边或释放即停 | 可能越过目标 | 缺停止帧记录 | 记录离边前后偏移 | 拖到边缘再移回中心松手 | 中 | T14 |

## 06 键盘与焦点管理

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 06-01 | 初始聚焦 | 添加与搜索 | PARTIAL | P1 | `ui/library.go:401 addAppDialog` `ui/categories.go:276 editor` `ui/library.go:553 applicationGrid` @A @J | 新建可直接输入，搜索无快速聚焦 | 静查、交互探针 |
| 06-02 | 重命名全选 | 分类 | PASS | P2 | `ui/categories.go:274 editor` `ui/categories_test.go:264 TestCategoryManager` | 已有分类按 rune 范围选中 | 静查、仓测 |
| 06-03 | 文件扩展名保护 | 下载 | N/A | P3 | `ui/tasks.go:459 taskDetails` | 任务无交互式文件改名 | 静查 |
| 06-04 | Tab 顺序 | 添加与搜索 | PARTIAL | P1 | `ui/library.go:553 applicationGrid` `ui/library.go:353 addAppDialog` @A | 局部正反可回，未遍历全部页面 | 静查、交互探针 |
| 06-05 | 焦点可见 | 按钮与整理 | PARTIAL | P2 | `ui/categories.go:262 editor` `ui/categories.go:447 cardSelection` `ui/theme.go:43 quietButtonStyle` | 编辑有焦点边框，覆盖选择缺单独行焦点证据 | 静查 |
| 06-06 | 安全回车 | 表单 | PASS | P1 | `ui/categories.go:266 editor` `ui/release.go:110 composer` @J | 明确提交分类，查询输入绑定提交 | 静查、交互探针 |
| 06-07 | Esc 退出 | 分类与菜单 | PASS | P1 | `ui/categories.go:267 editor` `ui/categories.go:371 toolbar` `M/ui/menu.go:1667 key` @C | 编辑取消、整理退出、菜单分层退 | 静查、交互探针 |
| 06-08 | 重命名热键 | 分类 | MISSING | P1 | `ui/category_navigation.go:82 categoryMenu` `ui/categories.go:184 startEdit` @J | 点分类按 F2 无编辑器 | 静查、交互探针 |
| 06-09 | 全选范围 | 应用与输入 | PARTIAL | P1 | `M/ui/textedit_input.go:588 editKey` `ui/categories.go:461 cardSelection` @A @B | 文本全选有效，整理仅保留 ID 1 | 静查、交互探针 |
| 06-10 | 范围多选 | 应用 | MISSING | P1 | `ui/categories.go:461 cardSelection` @B | Shift 点 1 至 5 仅选端点 | 静查、交互探针 |
| 06-11 | 离散多选 | 应用 | PARTIAL | P1 | `ui/categories.go:447 cardSelection` `ui/categories.go:461 cardSelection` @B | 整理模式能逐项勾，未区分修饰键 | 静查、交互探针 |
| 06-12 | 方向导航 | 列表与菜单 | PARTIAL | P1 | `M/ui/menu.go:1637 key` `ui/asset_order.go:249 grip` `ui/categories.go:461 cardSelection` | 菜单、通道已接键盘，网格选择未绑定方向范围 | 静查 |
| 06-13 | 关闭回焦 | 弹窗 | PARTIAL | P2 | `ui/library.go:353 addAppDialog` `ui/library.go:975 appControls` @A | 添加返回触发按钮，删除后源可能消失 | 静查、交互探针 |
| 06-14 | 模态约束 | 添加 | PASS | P1 | `ui/library.go:353 addAppDialog` @A | 15 次 Tab 未进入背景搜索 | 静查、交互探针 |
| 06-15 | 异步焦点 | 详情 | PARTIAL | P2 | `ui/library.go:878 details` `ui/library.go:891 details` `ui/feedback_test.go:279 TestTaskProgressPreservesRowInteraction` @N | 底部控件保留，内容重建导致选择节点消失 | 静查、仓测、交互探针 |
| 06-16 | 输入优先 | 全局 | PARTIAL | P1 | `M/ui/textedit_input.go:411 appKey` `ui/categories.go:371 toolbar` @A | 文本组合屏蔽局部键处理，整理 Esc 另注册 | 静查、交互探针 |
| 06-17 | 快捷适配 | 跨平台 | PARTIAL | P1 | `ui/window.go:34 macMenu` `M/ui/textedit_input.go:429 editKey` `ui/category_navigation.go:82 categoryMenu` | macOS 设置与文本有映射，业务命令较少 | 静查 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 06-01 | 主动进入输入即就绪 | 搜索多一次点击 | 缺页内命令 | 在当前页显式聚焦 | 新建直接输入，搜索按平台查找键 | 中 | T04 |
| 06-02 | 直接替换旧名 | 减少手工选择 | 根据 ID 设置选区 | 保留 Unicode 回归 | 重命名中文后输入一个字 | 低 | — |
| 06-03 | 有改名时保护后缀 | 无相关入口 | 应用只管理任务 | 不引入文件管理 | 核查详情菜单 | 不适用 | — |
| 06-04 | 顺序与阅读一致 | 长页可能困住焦点 | 多组动态控件 | 建立页级焦点序列 | 首尾双向走完六页 | 中 | T04 |
| 06-05 | 所有可操作项可定位 | 低视力导航困难 | 自绘复合状态 | 统一 FocusWithin | 全键盘遍历并截图 | 中 | T16 |
| 06-06 | 回车只执行当前动作 | 预期明确 | 输入本地绑定 | 保留提交区分 | 输入合法与非法各按回车 | 低 | — |
| 06-07 | 先退最内层 | 容易反悔 | 局部事件与层级 | 保持优先顺序 | 各态按一次检查残留 | 低 | — |
| 06-08 | 焦点分类可快速改名 | 重复打开菜单 | 只接菜单动作 | 平台化重命名命令 | Windows 按 F2 再 Esc | 中 | T04 |
| 06-09 | 列表全选当前可见 | 批量逐项点击 | 未接管列表命令 | 按焦点路由全选 | 搜索框与列表各按一次 | 中 | T04 |
| 06-10 | 选连续可见范围 | 整理耗时 | 仅逐项 Toggle | 稳定 ID 保存选择起点 | 排序后正反 Shift 点 | 中 | T04 |
| 06-11 | 按平台组合键直接追加 | 需先切模式 | 点击仅切单项 | 共用选择模型 | Ctrl 或 Command 点隔行两次 | 中 | T04 |
| 06-12 | 方向键定位业务对象 | 列表选择慢 | 焦点与勾选分开 | 组合网格光标和选区 | 上下左右跨列与边界 | 中 | T04 |
| 06-13 | 无源回邻项 | 后续操作断点 | 无显式相邻回退 | 按可见 ID 回退 | 聚焦再删除首末项 | 中 | T18 |
| 06-14 | 限制在当前模态 | 避免误触背景 | 框架模态层 | 保留焦点路径测试 | 循环 Tab 并反向返回 | 低 | — |
| 06-15 | 更新不抢焦点 | 页签或文中链接可能失焦 | 内容键含时间 | 隔离标题时间信号 | 聚焦链接后推新快照 | 中 | T18 |
| 06-16 | 编辑优先于全局 | 可能同时退出两个状态 | 多级事件消费 | 补组合与快捷叠加测试 | 候选、浮层、整理逐级 Esc | 中 | T04 |
| 06-17 | 各平台本地手势 | 熟练用户效率低 | 业务命令分散 | 维护按平台命令清单 | 三系统核对菜单和按键 | 中 | T04 |

## 07 中文输入法与文本编辑

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 07-01 | 组合回车 | 添加与分类 | PARTIAL | P2 | `M/internal/windows/surface.go:1361 message` `M/ui/tester.go:791 composingKey` `ui/categories.go:266 editor` @A @J | 合成预编辑回车未提交，测试器本身会拦截 | 静查、交互探针 |
| 07-02 | 选词隔离 | 搜索 | PARTIAL | P2 | `M/ui/textedit_input.go:259 compose` `M/ui/textedit_input.go:411 appKey` `M/ui/tester_text.go:25 Compose` @A | 预编辑和已提交文本分开，未验真实候选快捷键 | 静查、交互探针 |
| 07-03 | 候选位置 | 输入 | UNVERIFIED | P2 | `M/internal/windows/surface.go:906 placeIME` `M/ui/textedit_input.go:297 inputState` @A | 取得插入点矩形，未看到候选窗 | 静查、交互探针 |
| 07-04 | 文本编辑命令 | 搜索 | PASS | P1 | `M/ui/textedit_input.go:588 editKey` `M/ui/textedit_input.go:596 editKey` @A | 全选剪切、粘贴、撤销重做可回放 | 静查、交互探针 |
| 07-05 | 光标选区 | 输入 | PASS | P2 | `M/ui/textedit_input.go:462 editKey` `M/ui/textedit_input.go:492 editKey` `ui/categories.go:274 editor` @A | 支持方向、词、行首尾和全选 | 静查、交互探针 |
| 07-06 | 异步保留光标 | 输入 | PARTIAL | P1 | `ui/library_test.go:41 TestLibrarySearchFocus` `ui/library.go:553 applicationGrid` `ui/categories.go:70 initCategories` @A | 搜索焦点有测试，分类切页会卸载编辑 | 静查、仓测、交互探针 |
| 07-07 | 校验不扰输入 | 分类 | PASS | P1 | `ui/categories.go:215 editor` `ui/categories.go:266 editor` @J | 提交才做名称校验 | 静查、交互探针 |
| 07-08 | Unicode 与长文本 | 分类 | PARTIAL | P2 | `ui/categories.go:227 editor` `ui/categories.go:274 editor` `ui/categories_test.go:479 TestCategoryLongNameAndResize` @J | 中文和组合 Emoji 已入库，未验字素删除 | 静查、仓测、交互探针 |
| 07-09 | 长度口径 | 分类 | PARTIAL | P2 | `ui/categories.go:215 editor` `ui/categories.go:274 editor` | 限制按 rune，组合表情占多个 | 静查 |
| 07-10 | 每字复用输入 | 搜索 | PASS | P1 | `ui/library.go:423 applicationGrid` `ui/library.go:553 applicationGrid` `ui/library_test.go:41 TestLibrarySearchFocus` @A | 过滤消费信号，输入位于结果循环外 | 静查、仓测、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 07-01 | 真实选词不提交 | 误发请求风险 | 未接物理输入法 | 在实际输入法复测 | 拼音回车选词再回车提交 | 中 | T14 |
| 07-02 | 仅提交后过滤 | 候选期间跳列表 | 模拟输入绕开系统 | 记录每次过滤值 | 数字选词、空格、Esc 分别测试 | 中 | T14 |
| 07-03 | 候选跟随光标 | 候选可能遮字 | 系统窗口未采样 | 三档 DPI 跨屏观察 | 移动窗口后重新组合 | 中 | T14 |
| 07-04 | 标准编辑栈 | 降低改错成本 | 内置文本历史 | 不覆盖编辑器按键 | 中文剪贴后撤销重做 | 低 | — |
| 07-05 | 标准选区可改 | 方便局部修改 | 框架编辑器 | 沿用文本组件 | Shift 加方向、Home 与 End | 低 | — |
| 07-06 | 草稿和选区同步保留 | 返工 | 局部编辑生命周期偏短 | 草稿附带选区 | 输入中刷新并切页检查 | 中 | T03 |
| 07-07 | 输入过程不被打断 | 避免中文半成品报错 | 提交回调集中检查 | 保留提交校验 | 组合输入中检查错误区 | 低 | — |
| 07-08 | 整簇显示和编辑 | 多码点可能被拆 | 按码点建选区 | 加家庭表情及组合音测试 | 连续退格并回读 | 中 | T14 |
| 07-09 | 用户可预测长度 | 可见字符数与限制不同 | 码点与字素不同 | 明确规则，边界给提示 | 32 与 33 汉字及混合表情 | 低 | T12 |
| 07-10 | 连续输入不重挂 | 保持光标和组合 | 输入与派生结果分离 | 保留节点边界 | 连续输入删除检查焦点 | 低 | — |

## 08 搜索与意图识别

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 08-01 | 空白大小写 | 应用与任务 | PASS | P2 | `library/library.go:198 Apply` `ui/tasks.go:320 taskContent` @A | 混合大小写外空格命中 Motrix | 静查、交互探针 |
| 08-02 | 部分及模糊匹配 | 应用 | PARTIAL | P3 | `library/library.go:201 Apply` | 支持连续包含，缺跳字容错 | 静查 |
| 08-03 | 拼音与首字母 | 应用 | MISSING | P3 | `library/library.go:201 Apply` `ui/library.go:441 applicationGrid` | 未建拼音索引 | 静查 |
| 08-04 | 字段覆盖 | 应用 | PARTIAL | P2 | `library/library.go:201 Apply` `ui/library.go:441 applicationGrid` | 按仓库路径搜索，描述与分类未参与 | 静查 |
| 08-05 | 相关性 | 应用 | MISSING | P3 | `library/library.go:206 Apply` `ui/library.go:561 applicationGrid` | 按业务顺序，无相关性选项 | 静查 |
| 08-06 | 搜索快捷键 | 应用 | MISSING | P1 | `ui/library.go:553 applicationGrid` @A | 查找键未聚焦搜索 | 静查、交互探针 |
| 08-07 | 匹配提示 | 应用 | MISSING | P2 | `ui/library.go:660 card` `library/library.go:201 Apply` | 显示原始名称，无命中片段 | 静查 |
| 08-08 | 防抖成本 | 本地搜索 | PARTIAL | P2 | `ui/library.go:441 applicationGrid` `library/library.go:206 Apply` `ui/tasks.go:320 taskContent` | 逐变化本地过滤排序，未见延迟 | 静查 |
| 08-09 | 异步乱序 | 应用搜索 | N/A | P3 | `ui/library.go:441 applicationGrid` `library/library.go:197 Apply` | 本地同步计算 | 静查 |
| 08-10 | 清空恢复 | 应用 | PARTIAL | P1 | `ui/library.go:443 applicationGrid` @B | 隐藏项选择被裁掉，清空不能恢复 | 静查、交互探针 |
| 08-11 | 零结果引导 | 应用 | PARTIAL | P2 | `ui/shell.go:329 emptyState` `ui/library.go:563 applicationGrid` `ui/library.go:571 applicationGrid` | 有空态组件，缺一键解除全部条件 | 静查 |
| 08-12 | 主动粘贴识别 | 查询 | PASS | P1 | `ui/release.go:114 composer` `ui/release.go:110 composer` `github/github.go:41 Parse` | 用户点粘贴读取并去空白，查询解析 | 静查 |
| 08-13 | 链接兼容 | 添加与查询 | PASS | P1 | `github/github.go:41 Parse` `github/github_test.go:37 TestParseRepositoryPages` `ui/release_test.go:245 TestAddAppAndReadReleaseAfterRestart` | 识别仓库子页及短名，限制官方来源 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 08-01 | 规范化比对 | 减少重复输入 | TrimSpace 与小写化 | 共享测试样例 | 前后空白混合查询 | 低 | — |
| 08-02 | 常见缩写可查 | 需记准确拼法 | 字串匹配 | 评估前缀与分词 | 整词、子串、少一字比较 | 中 | T08 |
| 08-03 | 中文名称可按别名找 | 需切换输入法 | 只索引仓库标识 | 先验证中文分类别名收益 | 中文、全拼与首字母对照 | 中 | T08 |
| 08-04 | 按熟悉字段查找 | 忘仓库名难找 | 筛选字段单一 | 建立本地检索键 | 仅描述或分类含目标词 | 中 | T07 |
| 08-05 | 可选择最佳匹配 | 同名结果难辨 | 排序独立于搜索 | 明确启用才相关性排序 | 同名不同组织比较精确命中 | 中 | T08 |
| 08-06 | 页内一键定位 | 需要移动鼠标 | 缺命令 | 注册平台查找键 | 从卡片按快捷键 | 中 | T04 |
| 08-07 | 命中原因可扫读 | 组织名匹配难解释 | 未传命中位置 | 高亮首个安全片段 | 仅所有者匹配检查 | 中 | T07 |
| 08-08 | 打字不积压 | 大库可能延迟 | 每次重算 | 先测并缓存规范键，按需合并 | 千条连续输入测末键延迟 | 中 | T11 |
| 08-09 | 异步才需代次 | 无远端响应 | 派生值同步 | 网络查询另审 | 快速改词比最后过滤值 | 不适用 | — |
| 08-10 | 明确恢复可见位置与范围 | 重复勾选 | 以当前可见替换选集 | 保留锚点并说明可见范围 | 选两项过滤再清空 | 中 | T05 |
| 08-11 | 直接清空或切回全部 | 可能逐一排查 | 过滤器分散 | 空态提供复位 | 搜索与分类组合零结果 | 中 | T07 |
| 08-12 | 按明确动作读取 | 保留控制权 | 按钮触发剪贴板 | 保持按需读取 | 复制链接后先观察再点粘贴 | 低 | — |
| 08-13 | 合法输入规范化 | 减少手工裁剪 | 集中解析 | 维持来源限制 | 输入 issues 链接、短名与伪主机 | 低 | — |

## 09 连续操作与空间记忆

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 09-01 | 连续处理 | 任务与收藏 | PARTIAL | P1 | `ui/tasks.go:433 taskRow` `library/library.go:206 Apply` `ui/library_test.go:365 TestLibraryOrderAndRemovalPrompt` | 行操作右对齐，收藏会改变排序 | 静查、仓测 |
| 09-02 | 异步稳定 | 详情 | FAIL | P1 | `ui/library.go:878 details` @K | 检查时间变化可重挂正文 | 静查、交互探针 |
| 09-03 | 文案宽度 | 页头 | PASS | P2 | `ui/shell.go:251 pageActionStyle` `ui/layout_test.go:12 TestPageActionStaysInPlace` | 主操作固定样式有位置测试 | 静查、仓测 |
| 09-04 | 忙态尺寸 | 查询 | PASS | P2 | `ui/release.go:117 composer` `ui/release_test.go:22 TestReleaseProgressStaysOnTrigger` `ui/motion_test.go:241 TestActionProgressBelongsToInitiatingButton` | 加载反馈绑定发起按钮 | 静查、仓测 |
| 09-05 | 悬停重排 | 分类 | FAIL | P2 | `ui/category_navigation.go:241 navItem` `ui/category_navigation.go:243 navItem` @G | 主按钮宽 155 降到 126 | 静查、交互探针 |
| 09-06 | 打开不推正文 | 更多菜单 | PASS | P2 | `ui/category_navigation.go:245 navItem` `M/ui/menu.go:747 show` @C | 菜单挂层，打开状态跟踪 | 静查、交互探针 |
| 09-07 | 稳定键 | 网格与详情 | PARTIAL | P1 | `ui/library.go:574 applicationGrid` `ui/library.go:878 details` `ui/shell_test.go:278 TestWebAssetsWithUnknownIDsStaySeparate` @K | 网格 ID 稳定，详情键随时间变 | 静查、仓测、交互探针 |
| 09-08 | 组件复用 | 数据刷新 | PARTIAL | P1 | `ui/feedback_test.go:279 TestTaskProgressPreservesRowInteraction` `ui/library.go:878 details` @K @N | 任务行保状态，日志重置 | 静查、仓测、交互探针 |
| 09-09 | 删除焦点 | 应用 | PARTIAL | P2 | `ui/library.go:994 appControls` `ui/categories.go:327 remove` `ui/library_test.go:365 TestLibraryOrderAndRemovalPrompt` | 确认聚焦取消，删除后无明确邻项规则 | 静查、仓测 |
| 09-10 | 多步连续 | 添加 | PARTIAL | P1 | `ui/library.go:356 addAppDialog` `ui/library.go:405 addAppDialog` @M | 可在添加中建分类，误点背景重开丢仓库 | 静查、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 09-01 | 下一目标稳定 | 连点可能换人 | 排序立即重算 | 延后重排或保相邻锚 | 连续取消置顶检查指针下对象 | 中 | T05 |
| 09-02 | 不移动阅读对象 | 进度丢失 | 键包含瞬时字段 | 分离元信息 | 只更新 Checked 比较位置 | 中 | T05 |
| 09-03 | 文本改变不挪按钮 | 减少重新瞄准 | 固定操作槽 | 保留中英测试 | 长短文案切换量外框 | 低 | — |
| 09-04 | 加载前后同位 | 可连续操作 | 独立反馈信号 | 保留触发区 | 刷新和查询分别模拟等待 | 低 | — |
| 09-05 | 悬停不压名称与计数 | 较长名称可见宽度变小，计数随主区移动 | 更多从零宽展开 | 固定预留或等宽替换 | 长名来回扫测矩形 | 低 | T06 |
| 09-06 | 不改变内容流 | 保留原目标 | 层与正文分离 | 保持锚点 | 开关菜单比较行纵坐标 | 低 | — |
| 09-07 | 键表达实体身份 | 复用失效 | 把更新当新对象 | 详情用 ID 加正文修订 | 检查时间变时核对节点 | 中 | T05 |
| 09-08 | 不变子树复用 | 阅读中断 | 更新粒度不同 | 分离详情子视图 | 刷新任务及日志对照 | 中 | T05 |
| 09-09 | 回下一项或上一项 | 键盘重新定位 | 只更新数据集 | 保存相邻 ID | 键盘删首尾与唯一项 | 中 | T18 |
| 09-10 | 中途可恢复 | 重复粘贴 | 草稿在弹层内 | 上移到页面状态 | 输入、建类、外点、重进 | 中 | T03 |

## 10 上下文与状态恢复

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 10-01 | 尺寸位置 | 窗口 | PARTIAL | P2 | `ui/window.go:18 mainWindowOptions` `M/window_state.go:146 restoreWindowStateFrom` `M/window_state.go:271 captureWindowState` | 绑定 main，框架模拟后端恢复通过，待实机复核 | 静查 |
| 10-02 | 上次页面 | 启动 | MISSING | P3 | `ui/desktop.go:86 view` `ui/shell.go:132 render` | 启动固定概览和外观 | 静查 |
| 10-03 | 搜索筛选 | 页间 | PASS | P2 | `ui/shell.go:159 render` `ui/shell_test.go:198 TestNavigationKeepsInputAndFiltersLiveTasks` `ui/shell_test.go:121 TestTaskSearchAndExpandedDetailsSurviveUpdates` | 隐藏页面，普通切换保留输入与过滤 | 静查、仓测 |
| 10-04 | 返回选择和滚动 | 应用 | PARTIAL | P1 | `ui/categories.go:70 initCategories` `ui/library.go:443 applicationGrid` @B @E | 筛选裁选择，分类共偏移 | 静查、交互探针 |
| 10-05 | 独立上下文 | 分类 | FAIL | P1 | `ui/categories.go:104 choose` `ui/library.go:574 applicationGrid` @E | 切类重置状态筛选并沿用别类位置 | 静查、交互探针 |
| 10-06 | 初始目录 | 目录 | PARTIAL | P3 | `ui/settings.go:637 chooseDirectory` `ui/settings.go:648 chooseDirectory` `ui/download_controls_test.go:36 TestDiskCapacityAndFolderSelection` | 保存目标目录，打开未传当前路径 | 静查、仓测 |
| 10-07 | 尺寸折叠记忆 | 侧栏 | N/A | P3 | `ui/category_navigation.go:19 narrow` `ui/library.go:543 applicationGrid` | 无手动折叠及调宽 | 静查 |
| 10-08 | 排序与显示 | 应用 | PARTIAL | P3 | `ui/library.go:425 applicationGrid` `ui/library.go:561 applicationGrid` `store/categories.go:100 OrderCategories` | 分类序持久，应用默认按添加 | 静查 |
| 10-09 | 未完成恢复 | 任务 | PASS | P1 | `ui/desktop.go:301 view` `downloader/engine.go:143 StartupTasks` `downloader/engine_test.go:109 TestResumeVerifiesPrefixAndTruncatesTail` `downloader/engine_test.go:259 TestPendingPublicationRecoversExistingFile` | 启动调度恢复项并验证前缀和待发布文件 | 静查、仓测 |
| 10-10 | 显示器变化 | 窗口 | PARTIAL | P2 | `M/window_state.go:153 restoreWindowStateFrom` `M/window_state.go:161 restoreWindowStateFrom` @W | 越界模拟居中，未实拔多屏 | 静查、既往实机 |
| 10-11 | 布局重置 | 窗口 | MISSING | P3 | `ui/window.go:18 mainWindowOptions` `M/window_state.go:65 clearWindowStates` `ui/settings.go:455 dataSettings` | 框架有清状态能力，设置未提供布局重置 | 静查 |
| 10-12 | 临时与长期 | 状态 | PASS | P2 | `ui/library.go:423 applicationGrid` `store/categories.go:82 SaveCategory` `ui/desktop.go:301 view` | 搜索在内存，分类与任务有持久记录 | 静查 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 10-01 | 重启回到原工作区 | 避免每次调整 | 框架持久化几何 | 保持键不变 | 移动并正常退出重启 | 中 | T14 |
| 10-02 | 可选返回安全页面 | 重复导航 | 初始信号固定 | 按需保存页标识 | 从任务页退出重开 | 低 | T13 |
| 10-03 | 回页延续筛选 | 无需重输 | 保留信号 | 区分普通切换与主动定位 | 输入后换页返回 | 低 | — |
| 10-04 | 恢复合理上下文 | 重选重找 | 选择与当前结果绑定 | 分离锚点与可提交集合 | 选中滚动后往返 | 中 | T05 |
| 10-05 | 保留必要的分类上下文 | 进入陌生中段 | 复用一个网格 | 分视图记录位置，显式定义筛选 | 两类设不同条件后切换 | 中 | T05 |
| 10-06 | 从有效目的地开始 | 可能重复浏览 | 依赖系统对话框记忆 | 有能力时提供起始目录 | 改目录后再选及删除目录重试 | 低 | T13 |
| 10-07 | 有偏好才持久化 | 无用户配置丢失 | 按宽度自动 | 暂不扩展 | 断点两侧观察 | 不适用 | — |
| 10-08 | 用户可保留排序 | 重启后重新设置 | 局部排序信号 | 持久化枚举并校验 | 按名称重启并测未知值 | 低 | T13 |
| 10-09 | 按有效状态恢复 | 避免重复传输 | 持久检查点 | 保留恢复用例 | 中断后重开比摘要和暂停态 | 低 | — |
| 10-10 | 标题栏始终可达 | 可能找不到窗口 | 工作区由平台恢复 | 验证热拔与缩放 | 副屏关机后单屏重启 | 中 | T14 |
| 10-11 | 可单独重置窗口 | 异常布局难自救 | 未暴露入口 | 只清对应几何 | 重置后保留应用与下载 | 低 | T13 |
| 10-12 | 隔离偏好、草稿、业务 | 避免误存输入 | 分层负责 | 维护生命周期表 | 输入关键词保存分类再重开 | 低 | — |

## 11 表单与原地编辑

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 11-01 | 原地编辑 | 分类 | PASS | P2 | `ui/categories.go:215 editor` `ui/categories.go:266 editor` `ui/categories_test.go:221 TestCategoryInlineCreation` | 创建改名共用输入 | 静查、仓测 |
| 11-02 | 单字段轻操作 | 分类 | PASS | P2 | `ui/categories.go:265 editor` `ui/category_navigation.go:205 navItem` `ui/categories_test.go:582 TestCategoryIconDraft` | 图标与颜色就近修改 | 静查、仓测 |
| 11-03 | 上下文默认 | 添加 | PASS | P2 | `ui/library.go:358 addAppDialog` `ui/library.go:405 addAppDialog` `ui/release_test.go:245 TestAddAppAndReadReleaseAfterRestart` | 当前自定义类为默认，智能类归零 | 静查、仓测 |
| 11-04 | 标签及占位 | 表单 | PASS | P2 | `ui/library.go:399 addAppDialog` `ui/categories.go:276 editor` `ui/release.go:110 composer` | 仓库和分类使用本地化标签占位 | 静查 |
| 11-05 | 错误位置 | 添加 | PARTIAL | P2 | `ui/library.go:408 addAppDialog` `ui/release_test.go:200 TestAddAppErrorKeepsLayout` | 错误固定在按钮行，与输入相隔分类行 | 静查、仓测 |
| 11-06 | 时机 | 添加 | PASS | P2 | `ui/library.go:366 addAppDialog` `ui/library.go:400 addAppDialog` `ui/release_test.go:200 TestAddAppErrorKeepsLayout` | 提交校验，修改清错 | 静查、仓测 |
| 11-07 | 写失败保留 | 分类 | PASS | P1 | `ui/categories.go:246 editor` `ui/categories_test.go:516 TestCategoryWriteFailure` `ui/categories_test.go:537 TestCategoryAppearanceWriteFailure` | 失败留在编辑态展示原因 | 静查、仓测 |
| 11-08 | 成功反馈 | 添加 | PASS | P2 | `ui/library.go:391 addAppDialog` `ui/library.go:605 applicationGrid` `ui/release_test.go:245 TestAddAppAndReadReleaseAfterRestart` | 关闭后按 ID 揭示新项 | 静查、仓测 |
| 11-09 | 非空草稿 | 分类与添加 | FAIL | P1 | `ui/categories.go:102 choose` `ui/library.go:357 addAppDialog` @B @M | 换类和外点均可丢非空输入 | 静查、交互探针 |
| 11-10 | 显式取消 | 表单 | PASS | P2 | `ui/categories.go:267 editor` `ui/library.go:410 addAppDialog` @A | Esc 或取消关闭，添加取消上下文 | 静查、交互探针 |
| 11-11 | 即时保存 | 设置 | PASS | P1 | `ui/settings.go:70 savePreferences` `ui/settings.go:648 chooseDirectory` `ui/settings_test.go:14 TestDownloadPreferences` | 设置动作走偏好写入 | 静查、仓测 |
| 11-12 | 保存失败恢复 | 设置 | PASS | P1 | `ui/settings.go:70 savePreferences` `ui/settings_test.go:177 TestRelaySaveFailureKeepsEffectiveSwitch` `ui/settings_test.go:242 TestAutoCheckSaveFailureKeepsEffectiveSettings` | 通道与自动检查失败保留有效值 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 11-01 | 在目标行完成 | 不打断浏览 | 编辑信号驱动 | 复用编辑器 | 加号与改名对照 | 低 | — |
| 11-02 | 低风险免模态 | 保留列表位置 | 外观浮层 | 保持原位 | 颜色切换后继续输入 | 低 | — |
| 11-03 | 沿用明确类别 | 少选一次 | 初始化取活动 ID | 保留语义 | 智能与自定义各打开 | 低 | — |
| 11-04 | 用途明确 | 降低猜测 | 表单显式标签 | 回归双语 | 空值及已有值核对名称 | 低 | — |
| 11-05 | 靠近字段且不跳动 | 错误归属需判断 | 共用底部提示 | 区分字段与请求错误 | 分别触发 URL 和网络错误 | 低 | T12 |
| 11-06 | 不在半截输入报警 | 减少闪动 | 提交时检查 | 保留布局测试 | 逐字输入再提交 | 低 | — |
| 11-07 | 不清空输入 | 便于纠正 | 成功后才关闭 | 保持可重试 | 制造写失败再恢复 | 低 | — |
| 11-08 | 能找到新增对象 | 避免重复添加 | 等待快照匹配 | 保留一次定位 | 先后交换快照与关闭 | 低 | — |
| 11-09 | 明确取消前可恢复 | 丢失编辑劳动 | 清空编辑或卸载局部信号 | 会话暂存并区分关闭原因 | 键入后换类及外点再开 | 中 | T03 |
| 11-10 | 便于主动放弃 | 可反悔 | 显式退出路径 | 保留键鼠等价 | 取消检查无新增 | 低 | — |
| 11-11 | 选择后保存 | 无需另找保存 | 统一偏好入口 | 保持回读 | 改下载偏好重开 | 低 | — |
| 11-12 | 显示真实生效值 | 避免虚假设置 | 写入结果驱动 | 保留失败断言 | 阻断存储再恢复重试 | 低 | — |

## 12 弹窗与交互层级

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 12-01 | 模态用途 | 添加与移除 | PASS | P2 | `ui/library.go:354 addAppDialog` `ui/library.go:992 appControls` `ui/categories.go:295 confirmDelete` | 添加含仓库与分类，移除需确认 | 静查 |
| 12-02 | 避免层叠 | 添加 | PASS | P2 | `ui/library.go:356 addAppDialog` `ui/library.go:405 addAppDialog` `ui/categories.go:124 picker` | 建分类复用内嵌草稿 | 静查 |
| 12-03 | 简单选择 | 分类 | PASS | P2 | `ui/category_navigation.go:205 navItem` `ui/categories.go:134 menuButton` `ui/categories_test.go:582 TestCategoryIconDraft` | 外观和分类使用浮层菜单 | 静查、仓测 |
| 12-04 | 非阻塞 | 通知 | PASS | P2 | `ui/toast.go:28 toastViewport` `ui/toast_test.go:203 TestUpdateNotFoundToastDoesNotMoveSettings` | 通知不占正文布局 | 静查、仓测 |
| 12-05 | 开关状态 | 添加 | PARTIAL | P1 | `ui/library.go:354 addAppDialog` `ui/library.go:361 addAppDialog` @M | 关闭取消请求，外点也卸载草稿 | 静查、交互探针 |
| 12-06 | 默认焦点 | 弹窗 | PASS | P1 | `ui/library.go:401 addAppDialog` `ui/categories.go:303 confirmDelete` @A | 添加聚焦输入，删除先聚焦取消 | 静查、交互探针 |
| 12-07 | 安全默认键 | 确认 | PASS | P1 | `ui/categories.go:303 confirmDelete` `ui/library.go:994 appControls` `ui/settings_test.go:116 TestDataSettingsConfirmation` | 删除默认取消，清理需确认 | 静查、仓测 |
| 12-08 | 平台按钮顺序 | 弹窗 | PARTIAL | P2 | `ui/library.go:410 addAppDialog` `ui/categories.go:303 confirmDelete` `ui/window.go:30 macMenu` | 自绘取消在前，未按平台区分 | 静查 |
| 12-09 | 小窗与高分屏 | 详情 | PARTIAL | P2 | `ui/library_test.go:502 TestReadingDialogsResizeInPlace` `ui/categories_test.go:479 TestCategoryLongNameAndResize` `ui/window.go:19 mainWindowOptions` | 缩放布局有回归，物理高 DPI 未穷举 | 静查、仓测 |
| 12-10 | 长文滚动 | 详情 | PASS | P2 | `ui/library.go:946 appTabs` @K | 可独立滚至第 12 标题 | 静查、交互探针 |
| 12-11 | 释放资源 | 弹窗 | PARTIAL | P2 | `ui/library.go:361 addAppDialog` `ui/library.go:580 applicationGrid` @F | 有取消和清理，短循环协程平稳 | 静查、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 12-01 | 集中输入或慎重操作才阻断 | 避免无谓打断 | 按业务风险分层 | 保留用途 | 遍历添加和移除 | 低 | — |
| 12-02 | 单流程单主弹层 | 不丢上下文 | 选择器接收草稿信号 | 保留内嵌路径 | 添加内新建类再返回 | 低 | — |
| 12-03 | 就近操作 | 减少注意力迁移 | 锚定控件 | 保持外观预览 | 点击图标再选颜色 | 低 | — |
| 12-04 | 操作继续 | 减少位移 | 独立提示层 | 保留定位测试 | 通知出现前后比较设置 | 低 | — |
| 12-05 | 状态明确保留意图 | 恢复困难 | 关闭原因未分 | 分离关闭与丢弃 | 在途外点后再打开 | 中 | T03 |
| 12-06 | 聚焦意图明确的安全项 | 直接输入或安全退出 | 显式 AutoFocus | 保留焦点声明 | 开窗不点击直接输入或回车 | 低 | — |
| 12-07 | 误按回车不破坏 | 防误删 | 安全按钮优先 | 保留确认测试 | 开窗按回车查数据 | 低 | — |
| 12-08 | 遵循宿主顺序和默认键 | 跨系统误点 | 共用固定顺序 | 按平台核对对话框角色 | Windows 与 macOS 对照原生框 | 中 | T18 |
| 12-09 | 末按钮始终可见 | 可能无法关闭 | 模拟窗口不含系统边缘 | 最小尺寸三档字体复验 | 820×600 查看最长内容 | 中 | T14 |
| 12-10 | 正文单独滚动 | 长文可读 | 正文滚动视口 | 保留独立区 | 滚正文确认外框固定 | 低 | — |
| 12-11 | 关闭释放订阅计时器 | 长用可能积累 | 缺对象保留路径 | 补闭环采样 | 开关后比较活跃订阅及句柄 | 中 | T15 |

## 13 撤销、容错与错误恢复

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 13-01 | 即时撤销 | 应用 | PARTIAL | P2 | `ui/categories.go:354 move` `ui/library.go:997 appControls` `ui/categories_test.go:320 TestCategoryMoveAndUndo` | 移动有撤销，收藏需手动反向操作 | 静查、仓测 |
| 13-02 | 删除移动收藏 | 应用 | PARTIAL | P2 | `ui/library.go:992 appControls` `ui/categories.go:355 move` `ui/categories.go:419 cardMenu` | 移除先确认，移动提示可撤，取消收藏会重排 | 静查 |
| 13-03 | 高代价确认 | 下载 | FAIL | P1 | `ui/tasks.go:449 taskRow` `ui/desktop.go:292 view` `downloader/engine.go:1043 Cancel` @D @V | 单击即派发，取消成功清理未完成文件 | 静查、交互探针、渲染抽查 |
| 13-04 | 确认对象和影响 | 下载与分类 | PARTIAL | P1 | `ui/categories.go:299 confirmDelete` `ui/window.go:104 quitDialog` `ui/tasks.go:449 taskRow` | 分类给名和数量，取消下载未说明后果 | 静查 |
| 13-05 | 删除保业务 | 分类 | PASS | P1 | `store/categories.go:13 category_id 外键` `store/categories.go:95 DeleteCategory` `store/categories_test.go:11 TestCategoriesMigrateAndPersist` `ui/categories_test.go:264 TestCategoryManager` `ui/categories_test.go:551 TestCategoryDeleteFailure` | 只删分类，关联回未分类，有失败测试 | 静查、仓测 |
| 13-06 | 部分成功 | 多文件 | PARTIAL | P2 | `ui/desktop.go:185 view` `ui/desktop.go:194 view` `ui/tasks.go:55 batchButton` | 已入队继续启动，错误统一提示 | 静查 |
| 13-07 | 独立重试 | 下载 | PARTIAL | P2 | `ui/tasks.go:446 taskRow` `ui/desktop.go:191 view` `ui/asset_status_test.go:86 TestAssetHistoryAndRecoveryActions` | 入队后可单独重试，未入队失败无重试队列 | 静查、仓测 |
| 13-08 | 网络失败保留 | 版本 | PARTIAL | P1 | `ui/desktop.go:235 view` `ui/desktop.go:240 view` `github/github_test.go:73 TestTimeoutAndBodyFailureUseCacheButCancellationDoesNot` @H | 失败保留旧结果，输入可能已变 | 静查、仓测、交互探针 |
| 13-09 | 长任务控制 | 任务 | PASS | P1 | `ui/tasks.go:439 taskRow` `ui/desktop.go:291 view` `downloader/engine.go:238 Stop` `downloader/engine_test.go:215 TestCancellationCommitsSafePrefixAndStops` | 暂停、恢复、取消沿任务 ID 处理 | 静查、仓测 |
| 13-10 | 写失败回滚 | 组织 | PASS | P1 | `store/categories.go:118 MoveApps` `store/categories.go:134 MoveApps` `ui/categories_test.go:516 TestCategoryWriteFailure` `ui/settings_test.go:242 TestAutoCheckSaveFailureKeepsEffectiveSettings` | 条件更新并整批提交，失败界面不抢先发布 | 静查、仓测 |
| 13-11 | 异常恢复 | 下载 | PASS | P1 | `downloader/engine.go:765 checkpoint` `downloader/engine_test.go:109 TestResumeVerifiesPrefixAndTruncatesTail` `downloader/engine_test.go:282 TestPendingPublicationRejectsChangedTemporaryFile` | 校验已提交前缀与待发布文件 | 静查、仓测 |
| 13-12 | 错误可行动 | 任务 | PARTIAL | P2 | `ui/toast.go:90 errorText` `ui/tasks.go:427 taskRow` `ui/tasks.go:507 taskDetails` | 无范围有重下入口，其他原因多为文本 | 静查 |
| 13-13 | 错误详情复制 | 任务 | MISSING | P2 | `ui/tasks.go:484 taskDetails` `ui/tasks.go:502 taskDetails` `ui/tasks.go:507 taskDetails` | 路径和摘要有复制，错误仅文本提示 | 静查 |
| 13-14 | 敏感内容 | 反馈 | PARTIAL | P2 | `ui/toast.go:104 errorText` `ui/toast.go:109 errorText` | 识别路径和 URL 错误，未知错误回传原文 | 静查 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 13-01 | 低风险动作便于撤回 | 误点后找对象 | 各动作反馈独立 | 复用有版本的撤销命令 | 连续两次操作后撤最后一次 | 中 | T09 |
| 13-02 | 按可逆程度保护 | 原卡可能移出筛选 | 无共用原状态 | 优先补收藏反向入口 | 在收藏视图取消再恢复 | 中 | T09 |
| 13-03 | 丢进度前明确确认 | 大文件需重下 | 取消与暂停同级直达 | 任务行内确认，默认保留 | 模拟半程任务检查确认前文件 | 低 | T01 |
| 13-04 | 列出对象及丢失进度 | 用户难判断 | 缺前置说明 | 显示文件名与已下载量 | 长文件名及同名不同路径核对 | 低 | T01 |
| 13-05 | 保留应用历史与文件 | 可重新归类 | 数据库关联解除 | 保持原事务语义 | 删除非空类核对关联及磁盘 | 低 | — |
| 13-06 | 成功失败与跳过可逐项核对 | 重试范围不清 | 回调无批次对账 | 返回逐项结果 | 三文件混合已存在和失败 | 中 | T09 |
| 13-07 | 仅重试失败项 | 可能重复选择 | 失败对象未保留 | 保留失败选择 | 部分失败后只重试一项 | 中 | T09 |
| 13-08 | 保留成果且明确归属 | 误读旧结果 | 输入和已提交对象分离 | 标识上次成功仓库 | A 成功后 B 断网 | 中 | T02 |
| 13-09 | 允许中断及续传 | 用户保持控制 | 引擎管理任务 | 保留状态机 | 暂停恢复比较前缀 | 低 | — |
| 13-10 | 状态一致 | 不覆盖后改 | 事务与写后发布 | 保持旧值比对 | 构造一个过期来源重读全批 | 低 | — |
| 13-11 | 异常后不误发残缺文件 | 保护完整性 | 检查点与发布分离 | 保留崩溃夹具 | 多余尾部和被篡改临时文件 | 低 | — |
| 13-12 | 给出安全下一步 | 反复盲试 | 错误与动作映射不全 | 补空间与限流处理 | 模拟无空间、429、无范围 | 中 | T10 |
| 13-13 | 一键取脱敏原因和阶段 | 报障需转录 | 未提供错误复制动作 | 沿用复制反馈 | 长错误复制到纯文本核对 | 中 | T10 |
| 13-14 | 未知错误也安全 | 有暴露细节的可能，未证实泄漏 | 兜底直显 | 按公开字段格式化 | 注入虚构签名和路径查提示与剪贴板 | 中 | T10 |

## 14 异步任务与加载

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 14-01 | 耗时任务 | 主线程 | PARTIAL | P2 | `ui/motion.go:228 work` `ui/desktop.go:210 view` `ui/settings.go:636 chooseDirectory` @I | 网络和目录进后台，长列表构建仍有耗时 | 静查、交互探针 |
| 14-02 | 局部加载 | 按钮 | PASS | P2 | `ui/motion.go:301 progressButton` `ui/release_test.go:22 TestReleaseProgressStaysOnTrigger` `ui/motion_test.go:241 TestActionProgressBelongsToInitiatingButton` | 发起动作局部忙态 | 静查、仓测 |
| 14-03 | 即时反馈 | 查询 | PASS | P2 | `ui/release.go:65 beginQuery` `ui/library.go:371 addAppDialog` `ui/release_test.go:22 TestReleaseProgressStaysOnTrigger` | 先标忙再启动工作 | 静查、仓测 |
| 14-04 | 真实进度 | 下载 | PASS | P1 | `ui/tasks.go:614 taskProgress` `ui/tasks.go:618 taskProgress` `ui/motion_test.go:190 TestProgressTransitionsRespectSnapshots` | 传输取真实字节，校验用已验量 | 静查、仓测 |
| 14-05 | 不定进度 | 加载 | PASS | P2 | `ui/tasks.go:407 taskRow` `ui/tasks.go:615 taskProgress` `ui/motion.go:324 progressButton` `ui/asset_status_test.go:69 TestBatchSourceArchiveUnknownSize` | 解析等转圈，大小未知不画假百分比 | 静查、仓测 |
| 14-06 | 完成语义 | 下载 | PASS | P1 | `ui/tasks.go:639 displayedProgress` `downloader/engine.go:916 publish` `downloader/engine_test.go:189 TestInvalidRangeAndDigestNeverPublish` | 阶段或代次变立即跳转，校验失败不发布 | 静查、仓测 |
| 14-07 | 忙时可用性 | 页面 | PARTIAL | P2 | `ui/desktop.go:81 view` `ui/shell.go:167 render` `ui/overview.go:540 channels` | 主内容仍可浏览，通道开关与查询共用 busy | 静查 |
| 14-08 | 请求去重 | 操作 | PARTIAL | P1 | `ui/motion.go:290 actionButton` `ui/release.go:65 beginQuery` `ui/tasks.go:449 taskRow` @D | 标准按钮检查 pending，任务按钮直调 | 静查、交互探针 |
| 14-09 | 旧响应归属 | 版本 | FAIL | P1 | `ui/desktop.go:209 view` `ui/desktop.go:240 view` `ui/release.go:110 composer` @H | 输入 B 时可显示 A 的返回值 | 静查、交互探针 |
| 14-10 | 请求生命周期 | 跨页 | PARTIAL | P1 | `ui/library.go:361 addAppDialog` `ui/library.go:381 addAppDialog` `ui/release.go:264 releasePicker` `ui/desktop.go:233 view` | 添加清理上下文，主查询随应用继续 | 静查 |
| 14-11 | 闪烁 | 短任务 | PARTIAL | P2 | `ui/motion.go:302 progressButton` `ui/motion.go:324 progressButton` `ui/library.go:1050 appToggle` `ui/library_test.go:269 TestAppDetailToggleFeedback` | 收藏等延后 250 ms 转圈，100 与 300 ms 有测试，通用按钮未同等覆盖 | 静查、仓测 |
| 14-12 | 后台刷新范围 | 全局 | PARTIAL | P2 | `ui/desktop.go:106 view` `ui/desktop.go:135 view` `ui/motion_test.go:224 TestProgressOnlyRepaintsBar` `ui/library.go:878 details` @K | 网络按周期发快照，进度局部绘，详情仍重挂 | 静查、仓测、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 14-01 | 主线程只做必要布局 | 大数据首屏慢 | 任务行同步全建 | 按视口挂载 | 千项首屏同时键入 | 中 | T11 |
| 14-02 | 不遮全页 | 可继续浏览 | 局部 pending | 保留发起者归属 | 点刷新观察相邻按钮 | 低 | — |
| 14-03 | 受理即可见 | 避免反复点 | 信号在请求前置位 | 保留忙态 | 阻塞请求一帧检查 | 低 | — |
| 14-04 | 按阶段计量 | 可信进度 | 根据任务快照计算 | 不外推 | 分阶段注入已知数 | 低 | — |
| 14-05 | 未知量给状态 | 避免错误估时 | 状态与定量分支 | 保留未知量分支 | 注入未知长度任务 | 低 | — |
| 14-06 | 传完不冒充完成 | 避免打开坏文件 | 校验发布独立 | 守住真实性 | 传满后故意摘要错 | 低 | — |
| 14-07 | 只锁关联动作 | 无关入口可能暂不可点 | 跨页共享标志 | 划分冲突集合 | 查询时切设置与概览试用 | 低 | T17 |
| 14-08 | 同对象单飞 | 重复命令 | 未走同一封装 | 按操作与代次去重 | 慢响应下双击计数 | 低 | T01 |
| 14-09 | 不同对象结果明确隔离 | 可能选错附件 | 回写未比对当前输入 | 提交快照校验与来源标识 | 延迟 A 期间改 B 后返回 A | 中 | T02 |
| 14-10 | 后台完成有明确归属 | 返回时结果易混 | 作用域不同 | 明确继续与取消策略 | 请求中切页改仓库再回 | 中 | T02 |
| 14-11 | 短操作无闪转圈 | 可能闪烁 | 通用按钮直接显示等待，尚缺实际短帧采样 | 先复用现有慢请求提示，再测呈现 | 模拟 10、80、500 ms 响应 | 低 | T12 |
| 14-12 | 只更新变化部分 | 干扰阅读与性能 | 粗粒度快照键 | 拆正文和检查时间 | 数节点挂载与重绘次数 | 中 | T11 |

## 15 视觉稳定性与微交互

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 15-01 | 反馈一致 | 通用 | PARTIAL | P2 | `ui/theme.go:43 quietButtonStyle` `ui/motion.go:301 progressButton` `ui/categories.go:447 cardSelection` | 按钮有反馈，复合选择未统一可辨状态 | 静查 |
| 15-02 | 等宽 | 动态数字 | PARTIAL | P2 | `ui/overview.go:457 routeButton` `ui/tray_controls.go:93 trayControls` `ui/tasks.go:411 taskRow` `ui/library.go:523 applicationGrid` | 部分数值等宽，状态百分比及统计未统一 | 静查 |
| 15-03 | 图像文本预留 | 卡片 | PASS | P2 | `ui/library.go:338 art` `ui/library.go:655 card` `ui/release_test.go:200 TestAddAppErrorKeepsLayout` | 图像槽 40，错误占固定操作行 | 静查、仓测 |
| 15-04 | 长文查看 | 信息 | PARTIAL | P2 | `ui/tasks.go:402 taskRow` `ui/category_navigation.go:229 navItem` `ui/tasks.go:507 taskDetails` | 路径和分类有提示，长错误依赖悬停 | 静查 |
| 15-05 | 动画用途 | 导航 | PASS | P2 | `ui/motion.go:31 disclosure` `ui/motion.go:120 movingPill` `ui/motion_test.go:326 TestCenteredSlidingTabs` | 折叠和移动胶囊表达状态转移 | 静查、仓测 |
| 15-06 | 响应时延 | 动画 | UNVERIFIED | P2 | `ui/motion.go:214 pageArrival` `ui/motion_test.go:149 TestNavigationAnimationKeepsLongListLayout` | 测试布局复用，缺端到端时延 | 静查、仓测 |
| 15-07 | 连续触发 | 动画 | PARTIAL | P2 | `ui/motion.go:142 movingPill` `ui/shell_test.go:344 TestTaskFiltersRetargetWhileCountsChange` `ui/motion_test.go:190 TestProgressTransitionsRespectSnapshots` | 计数变化可改目标，未覆盖全部弹层快切 | 静查、仓测 |
| 15-08 | 动画中断 | 进度 | PASS | P2 | `ui/tasks.go:639 displayedProgress` `ui/motion.go:142 movingPill` `ui/motion_test.go:190 TestProgressTransitionsRespectSnapshots` | 新目标重定向，换代立即校正 | 静查、仓测 |
| 15-09 | 减少动态 | 动效 | PARTIAL | P2 | `ui/motion.go:31 disclosure` `ui/library.go:849 details` `ui/feedback_test.go:90 TestTaskFoldAndReducedMotion` | 测试减弱模式，未切系统偏好实机验证 | 静查、仓测 |
| 15-10 | 装饰密度 | 全页 | UNVERIFIED | P2 | `ui/theme.go:67 surfaceStyle` `ui/overview.go:403 routeGroups` @V | 有面板与多组分隔，未完成全主题并排视觉评审 | 静查、渲染抽查 |
| 15-11 | 信息层次 | 容器 | PARTIAL | P2 | `ui/library.go:655 card` `ui/tasks.go:402 taskRow` `ui/overview.go:120 latencyPanel` | 标题与指标分级，窄行多徽标共享空间 | 静查 |
| 15-12 | 主动作强调 | 页头 | PASS | P2 | `ui/shell.go:251 pageActionStyle` `ui/library.go:490 applicationGrid` `ui/layout_test.go:12 TestPageActionStaysInPlace` | 主操作统一槽位，图文标签明确 | 静查、仓测 |
| 15-13 | 警示色 | 风险 | PARTIAL | P2 | `ui/categories.go:304 confirmDelete` `ui/library.go:995 appControls` `ui/tasks.go:449 taskRow` | 删除为危险色，清进度取消仅普通叉 | 静查 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 15-01 | 同动作同反馈 | 学习两套模式 | 覆盖层独立实现 | 对齐焦点和选中语义 | 鼠标键盘逐态比 | 中 | T16 |
| 15-02 | 数字变化不挤邻项 | 扫读位置变 | 按页面独立设字体 | 共用数值样式 | 9 到 10 到 100 比位移 | 低 | T12 |
| 15-03 | 异步加载不推挤 | 便于定位 | 固定槽和截断 | 保留占位 | 空图到真图并切错误 | 低 | — |
| 15-04 | 键鼠均可看全文 | 键盘用户难取完整原因 | 省略后无独立详情 | 允许展开与复制 | 最窄窗口看长错误 | 中 | T10 |
| 15-05 | 动效解释去向 | 降低切换迷失 | 位置连续 | 保留目的明确的动效 | 切页及展开跟踪 | 低 | — |
| 15-06 | 过渡不锁后续操作 | 可能有迟滞 | 虚拟时钟无法代表呈现 | 实测按键到首帧 | 过渡一半时点下一项 | 中 | T15 |
| 15-07 | 最终状态准确 | 可能残留遮罩 | 反馈分多种过渡 | 补短周期反转测试 | 连续切换十次核对最终态 | 低 | T12 |
| 15-08 | 能中断不排队 | 及时显示回退 | Set 与 Jump 分工 | 保留中断分支 | 中途暂停和重启 | 低 | — |
| 15-09 | 跟随系统 | 部分敏感用户不适 | 缺平台设置链验证 | 运行时切换测试 | 三平台分别关动画展开 | 中 | T14 |
| 15-10 | 层级清晰低干扰 | 密集页可能难扫 | 主观审阅证据不足 | 按任务对照视觉稿 | 两主题对比概览与密集任务 | 中 | T14 |
| 15-11 | 对象和主动作优先 | 长名识别困难 | 多信息同行 | 窄屏让次信息换行 | 长英文名加多状态核对 | 低 | T12 |
| 15-12 | 主次分明 | 降低寻找成本 | 共享样式 | 保持槽位 | 截取六页页头对照 | 低 | — |
| 15-13 | 危险语义在决策点突出 | 容易低估代价 | 取消无独立风险态 | 确认阶段用危险色和文字 | 对照暂停、取消、确定 | 中 | T16 |

## 16 窗口管理与响应式布局

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 16-01 | 扩展空间 | 全页 | PASS | P2 | `ui/layout.go:21 layoutFor` `ui/layout_test.go:51 TestResponsiveLayout` | 按客户区计算可用宽高 | 静查、仓测 |
| 16-02 | 横向利用 | 宽屏 | PASS | P2 | `ui/layout.go:29 layoutFor` `ui/library.go:593 applicationGrid` `ui/layout_test.go:173 TestOverviewKeepsThreeRouteColumns` | 网格扣除侧栏后利用剩宽，概览保多列 | 静查、仓测 |
| 16-03 | 自适应列数 | 应用 | PASS | P2 | `ui/library.go:585 applicationGrid` `ui/layout_test.go:146 TestLibraryKeepsVisibleItemWhenColumnCountChanges` | 网格以 300 为单元宽度并保可见对象 | 静查、仓测 |
| 16-04 | 最小与最大 | 主窗 | PASS | P2 | `ui/window.go:19 mainWindowOptions` `ui/layout.go:42 summaryHeight` `ui/layout_test.go:51 TestResponsiveLayout` | 最小 820×600，概览摘要高度限幅 | 静查、仓测 |
| 16-05 | 高频可达 | 窄窗 | PARTIAL | P2 | `ui/layout_test.go:189 TestToolbarsAndSettingsReflow` `ui/library_test.go:502 TestReadingDialogsResizeInPlace` `ui/window.go:19 mainWindowOptions` @V | 工具栏和详情有改排测试，未实测系统放大文字 | 静查、仓测、渲染抽查 |
| 16-06 | 侧栏收敛 | 分类 | PASS | P2 | `ui/category_navigation.go:19 narrow` `ui/library.go:547 applicationGrid` `ui/categories_test.go:479 TestCategoryLongNameAndResize` | 内容宽不足 1000 换选择器 | 静查、仓测 |
| 16-07 | 文本与操作 | 分类 | PARTIAL | P2 | `ui/category_navigation.go:229 navItem` `ui/category_navigation.go:241 navItem` `ui/categories_test.go:479 TestCategoryLongNameAndResize` @G | 长名截断可提示，更多出现压缩主区 | 静查、仓测、交互探针 |
| 16-08 | 最小化最大化恢复 | 主窗 | UNVERIFIED | P2 | `ui/window.go:129 show` `M/window_state.go:271 captureWindowState` | 有恢复分支，未连续切三态实测 | 静查 |
| 16-09 | 常见缩放 | 桌面 | PARTIAL | P2 | `ui/layout_test.go:230 TestRightEdgeScrollbarDrag` `M/internal/windows/surface.go:906 placeIME` | 1、1.5、2 倍边缘测试通过，非全链路实测 | 静查、仓测 |
| 16-10 | 高分多屏 | 桌面 | PARTIAL | P2 | `M/window_state.go:156 restoreWindowStateFrom` `M/window_state.go:171 restoreWindowStateFrom` | 有工作区回退，缺真实副屏记录 | 静查 |
| 16-11 | 跨屏 DPI | 主窗 | UNVERIFIED | P2 | `M/window_state.go:153 restoreWindowStateFrom` `M/internal/windows/surface.go:906 placeIME` | 恢复和候选定位有平台分支，未实拖 | 静查 |
| 16-12 | 可见范围 | 菜单弹层 | PARTIAL | P2 | `M/internal/windows/flyout.go:68 PlaceFlyout` `M/ui/menu.go:1603 openSub` `ui/library_test.go:502 TestReadingDialogsResizeInPlace` | 窗口详情有缩放测试，桌面菜单待验 | 静查、仓测 |
| 16-13 | 缩放计算 | 全页 | UNVERIFIED | P2 | `ui/layout.go:21 layoutFor` `ui/library.go:591 applicationGrid` `ui/layout_test.go:146 TestLibraryKeepsVisibleItemWhenColumnCountChanges` | 布局按信号计算，未计业务调用次数 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 16-01 | 拉大释放空间 | 减少翻页 | 动态边距及弹性布局 | 保持响应式 | 最小到宽屏分档 | 低 | — |
| 16-02 | 宽屏无窄条浪费 | 可见更多对象 | 按窗口计算 | 保留宽度测试 | 宽屏观察边距和列数 | 低 | — |
| 16-03 | 列数随宽度 | 减少空白 | 框架网格重排 | 保留列变测试 | 滚动后横向缩放 | 低 | — |
| 16-04 | 内容有合理上下限 | 避免极窄布局 | 窗口约束与局部限幅 | 保留边界 | 尝试小于下限再放大 | 低 | — |
| 16-05 | 主动作均可访问 | 文字放大可能挤出 | 控件含固定宽 | 小窗加长文案走全流程 | 最小客户区三种字号 | 中 | T14 |
| 16-06 | 留空间给内容 | 窄屏仍可切类 | 断点与弹层 | 保留编辑上下文 | 临界值往返 | 低 | — |
| 16-07 | 操作稳定且名称可辨 | 悬停前后识别变 | 热区动态占宽 | 保留固定操作槽 | 超长中英文含数目悬停 | 低 | T06 |
| 16-08 | 恢复后布局无跳动 | 可能破坏位置 | 缺真实状态序列 | 录三态序列 | 托盘唤回后最大化再还原 | 中 | T14 |
| 16-09 | 控件与输入同比例 | 命中误差 | 框架模拟覆盖有限 | 加 125%、175% 实测 | 按比例核对最后像素 | 中 | T14 |
| 16-10 | 按目标屏限制 | 跨屏位置风险 | 缺多屏硬件证据 | 双屏主副互换 | 负坐标副屏退出再开 | 中 | T14 |
| 16-11 | 动态重算尺度 | 鼠标错位风险 | 无混合 DPI 轨迹 | 双屏实测 | 拖窗跨 100% 和 150% | 中 | T14 |
| 16-12 | 不出工作区 | 末项无法到达 | 原生与窗内布局不同 | 分别采边界矩形 | 最小窗四角调用 | 中 | T14 |
| 16-13 | 调整大小不重复 IO | 可能卡顿 | 缺连续缩放剖析 | 测布局和业务计数 | 来回拖边 20 次计查询 | 中 | T15 |

## 17 信息可访问性与平台一致性

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 17-01 | 非颜色线索 | 概览与导航 | PARTIAL | P2 | `ui/overview.go:226 checkPanel` `ui/overview_test.go:11 TestCheckRingSeparatesFailedAndPending` `ui/motion.go:166 movingPill` | 失败有文字和红弧，导航自绘胶囊表选中 | 静查、仓测 |
| 17-02 | 对比度 | 双主题 | PARTIAL | P2 | `ui/library_test.go:41 TestLibrarySearchFocus` `ui/library_test.go:112 TestCardTitleHoverKeepsContrast` `ui/motion_test.go:31 TestButtonTransitionContrast` | 搜索焦点和部分按钮有像素断言 | 静查、仓测 |
| 17-03 | 名称与提示 | 图标 | PASS | P2 | `ui/shell.go:325 iconControl` `ui/tasks.go:449 taskRow` `ui/category_navigation.go:238 navItem` @G | 共享按钮同源 Label 和 Tooltip | 静查、交互探针 |
| 17-04 | 键盘闭环 | 列表 | PARTIAL | P1 | `ui/library.go:585 applicationGrid` `ui/category_navigation.go:82 categoryMenu` @B @J | 能激活卡片，缺快速范围与改名 | 静查、交互探针 |
| 17-05 | 复制业务信息 | 详情 | PARTIAL | P2 | `ui/tasks.go:484 taskDetails` `ui/tasks.go:489 taskDetails` `ui/tasks.go:507 taskDetails` `ui/release.go:223 notesCode` | 路径、摘要、代码可复制，版本和错误缺同等入口 | 静查 |
| 17-06 | 提示独立性 | 危险操作 | PARTIAL | P2 | `ui/shell.go:325 iconControl` `ui/tasks.go:449 taskRow` @V | 任务叉主要靠悬停标签表达取消 | 静查、渲染抽查 |
| 17-07 | 遮挡 | 浮动提示 | UNVERIFIED | P2 | `ui/category_navigation.go:229 navItem` `ui/tasks.go:402 taskRow` | 有截断提示，缺遮挡轨迹 | 静查 |
| 17-08 | 系统偏好 | 字体主题 | PARTIAL | P2 | `ui/font_windows.go:14 init` `ui/theme.go:102 themes` `ui/settings.go:56 applyTheme` `ui/feedback_test.go:90 TestTaskFoldAndReducedMotion` | Windows 注册 Raise Sans，有主题与减动支持 | 静查、仓测 |
| 17-09 | 选择器菜单 | 原生组件 | PARTIAL | P2 | `ui/settings.go:637 chooseDirectory` `ui/window.go:30 macMenu` `ui/category_navigation.go:207 navItem` | 目录用系统框，macOS 有应用菜单，业务菜单窗内绘制 | 静查 |
| 17-10 | 手势习惯 | 平台 | PARTIAL | P2 | `ui/window.go:14 traySupported` `ui/window.go:153 ensureTray` `ui/asset_order.go:249 grip` `ui/tray_preview_test.go:14 TestTrayHover` | 托盘按系统启用，左右键分流，未跨系统验证 | 静查、仓测 |
| 17-11 | 控件语义 | 自绘 | PARTIAL | P2 | `ui/motion.go:90 tabStrip` `ui/motion.go:166 movingPill` `ui/tasks.go:652 taskBar` | 按钮有文本，自绘进度条绘制路径无独立值声明 | 静查 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 17-01 | 去色仍能读状态并朗读 | 低视力或读屏不易定位 | 绘制与语义不同步风险 | 补选中和值语义 | 去色后朗读状态与当前页 | 中 | T16 |
| 17-02 | 全状态文字及图标清晰 | 次要文字可能难辨 | 无全量色对记录 | 补两主题状态对比表 | 采合成后前景背景比值 | 中 | T16 |
| 17-03 | 可见提示且有程序名称 | 减少猜测 | 公共封装 | 保留标签并另验读屏 | 悬停与查控件名对照 | 低 | — |
| 17-04 | 可无鼠标批量整理 | 重复定位 | 网格激活不含选择命令 | 补焦点命令 | 全键盘完成归类与改名 | 中 | T04 |
| 17-05 | 重要值可直接取出 | 易抄错 | 字段分别实现 | 按字段开放复制 | 任意长路径与版本错误粘贴比值 | 中 | T10 |
| 17-06 | 关键影响无需等待提示 | 误解为收起 | 图形语义重叠 | 保留提示并前置确认 | 关闭提示仍能判断后果 | 中 | T16 |
| 17-07 | 不遮当前目标 | 可能挡邻操作 | 原生呈现未测 | 采指针与气泡矩形 | 底行长名停留后移入按钮 | 中 | T14 |
| 17-08 | 适配系统字号与辅助偏好 | 大字环境待验 | 自定义字族和尺寸 | 实测高对比和文字放大 | 系统换主题和放大文字 | 中 | T14 |
| 17-09 | 符合本机预期 | 菜单习惯有差异 | 混合原生与自绘 | 按平台验证键鼠语义 | 目录取消、菜单键和右键 | 中 | T14 |
| 17-10 | 符合平台可用能力 | 入口差异 | 平台后端不同 | 分别验托盘与无托盘退出 | 三系统走关闭与唤回 | 中 | T14 |
| 17-11 | 技术辅助可读当前值 | 可能只读到文本 | 绘图不自动提供语义 | 优先使用已有语义控件 | 读屏逐项读进度和选中 | 中 | T16 |

## 18 认知负担与操作效率

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 18-01 | 高频路径 | 查询与任务 | PASS | P2 | `ui/release.go:110 composer` `ui/tasks.go:338 taskContent` `ui/library.go:490 applicationGrid` | 输入回车查询，任务页直达新下载 | 静查 |
| 18-02 | 模式成本 | 应用 | PARTIAL | P1 | `ui/category_navigation.go:135 bindCardDrag` `ui/categories.go:371 toolbar` `ui/categories.go:447 cardSelection` | 单项可直拖，多项须先进整理 | 静查 |
| 18-03 | 直接操作 | 对象 | PASS | P2 | `ui/category_navigation.go:210 navItem` `ui/categories.go:411 cardMenu` `ui/categories_test.go:409 TestCategoryDragApp` | 卡片可拖或现场开菜单 | 静查、仓测 |
| 18-04 | 默认值 | 添加与附件 | PASS | P2 | `ui/library.go:358 addAppDialog` `ui/assets.go:103 releaseAssets` `ui/release_test.go:419 TestNativeReleaseSelection` | 类别继承与本机过滤 | 静查、仓测 |
| 18-05 | 规则理解 | 下载 | PARTIAL | P2 | `ui/assets.go:299 assetRow` `ui/tasks.go:429 taskRow` `ui/tasks.go:446 taskRow` | 推荐有标识，失败行可能同时有恢复与重下 | 静查 |
| 18-06 | 渐进披露 | 高级区 | PASS | P2 | `ui/assets.go:98 releaseAssets` `ui/tasks.go:455 taskRow` `ui/feedback_test.go:121 TestDisclosureKeepsManualIPDraft` | 附件组和任务详情可按需展开 | 静查、仓测 |
| 18-07 | 下一步 | 无结果 | PARTIAL | P2 | `ui/library.go:568 applicationGrid` `ui/shell.go:329 emptyState` | 有不同空态文字，缺就地清空 | 静查 |
| 18-08 | 动词准确 | 下载 | PARTIAL | P2 | `ui/tasks.go:441 taskRow` `ui/tasks.go:446 taskRow` `ui/tasks.go:429 taskRow` | 失败和暂停共用恢复，另有重新下载 | 静查 |
| 18-09 | 同类模式 | 批量 | PARTIAL | P2 | `ui/library.go:453 applicationGrid` `ui/asset_status.go:162 selectionBar` `ui/asset_status_test.go:18 TestBatchAssetsAcrossFilters` @B | 应用隐藏即裁选，附件跨筛选保留 | 静查、仓测、交互探针 |
| 18-10 | 命名一致 | 任务 | PARTIAL | P2 | `ui/tasks.go:49 batchButton` `ui/tasks.go:446 taskRow` `ui/asset_status.go:225 assetAction` | 附件与批量失败用重试，单项任务用恢复 | 静查 |
| 18-11 | 选中与筛选 | 操作范围 | PARTIAL | P2 | `ui/tasks.go:68 taskActions` `ui/library.go:494 applicationGrid` `ui/asset_status.go:190 selectionBar` | 任务批量用过滤集，应用检查传全量入口 | 静查 |
| 18-12 | 结果可预测 | 版本 | FAIL | P1 | `ui/desktop.go:209 view` `ui/desktop.go:240 view` @H | 新输入可与旧仓库结果并存 | 静查、交互探针 |
| 18-13 | 避免重复输入 | 版本 | PASS | P2 | `ui/release.go:124 composer` `ui/library.go:900 appTabs` `ui/library_test.go:185 TestLibraryVersionFollowsConfirmedSnapshot` | 可重用最近仓库与已确认快照 | 静查、仓测 |
| 18-14 | 快捷路径 | 熟练用户 | PARTIAL | P1 | `ui/categories.go:411 cardMenu` `ui/asset_order.go:249 grip` @A @J | 有菜单和通道方向键，查找与 F2 缺失 | 静查、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 18-01 | 高频入口就地 | 减少导航 | 页头与输入直通 | 保持快捷入口 | 各页走一次常用路径 | 低 | — |
| 18-02 | 直接范围与离散选择 | 多一步模式切换 | 选择仅在整理启用 | 修饰键触发选择 | 普通模式直接多选 | 中 | T04 |
| 18-03 | 动作靠近对象 | 减少记忆 | 对象绑定回调 | 保留等价入口 | 两条路径移同一应用 | 低 | — |
| 18-04 | 少重复选择 | 降低决策负担 | 读取上下文和运行平台 | 允许手动改选 | 非默认平台与当前分类交叉 | 低 | — |
| 18-05 | 能分清成本 | 用户需懂续传限制 | 动作按状态分开生成 | 统一失败动作决策 | 无范围时只呈现有意义动作 | 低 | T17 |
| 18-06 | 先主后次 | 减少首屏信息量 | 共用折叠机制 | 保留输入状态 | 收起再展开对照 | 低 | — |
| 18-07 | 指向可行动作 | 容易停滞 | 空态仅图文 | 按情景给添加或复位 | 空库与空搜索分别操作 | 中 | T07 |
| 18-08 | 明确重试与重下 | 难估结果 | 标签未按原因分支 | 按状态和代价选动词 | 失败、暂停、不能续传并排 | 低 | T17 |
| 18-09 | 作用范围显式 | 迁移经验会误选 | 两个选择策略 | 各自提示隐藏数与范围 | 切换条件前后核对提交数 | 低 | T17 |
| 18-10 | 同语义同名 | 学习成本高 | 单项共用标签 | 统一状态到操作映射 | 对照失败任务与批量提示 | 低 | T17 |
| 18-11 | 提交前知道处理谁 | 误以为检查仅当前分类 | 范围隐含于回调 | 在按钮或提示给范围计数 | 筛选后比预告与请求 ID | 低 | T17 |
| 18-12 | 清楚将处理哪个仓库 | 可能下载非预期文件 | 缺身份关联提示 | 来源固定并核对下载对象 | 慢查询期间编辑再点附件 | 中 | T02 |
| 18-13 | 已有信息直接使用 | 省去重填 | 复用应用数据 | 保留按需查询 | 离线开已确认详情 | 低 | — |
| 18-14 | 快捷与直观入口并存 | 频繁动作慢 | 命令不全 | 优先补查找和改名 | 键鼠分别计步 | 中 | T04 |

## 19 组件生命周期与性能

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| 19-01 | 复用 | 页面 | PASS | P2 | `ui/shell.go:159 render` `ui/settings.go:196 settings` `ui/shell_test.go:198 TestNavigationKeepsInputAndFiltersLiveTasks` | 页面及设置项隐藏保挂载 | 静查、仓测 |
| 19-02 | 非必要重建 | 详情 | FAIL | P1 | `ui/library.go:878 details` `ui/library.go:952 appTabs` `ui/assets.go:89 releaseAssets` @K @N | 时间变化重挂正文和附件，多选退出 | 静查、交互探针 |
| 19-03 | 销毁清理 | 订阅 | PARTIAL | P2 | `ui/library.go:305 watchArt` `ui/library.go:580 applicationGrid` `ui/tray_controls.go:79 trayControls` | 图像取消、锚点删除、托盘引用清理，未全量计数 | 静查 |
| 19-04 | 计时器生命周期 | 后台 | PARTIAL | P2 | `ui/desktop.go:106 view` `ui/motion.go:264 buttonResult` `ui/tray_preview.go:43 hover` @F | 时钟随上下文停，反馈有清理，托盘循环待长稳 | 静查、交互探针 |
| 19-05 | 重复开关增长 | 详情 | UNVERIFIED | P2 | `ui/library.go:946 appTabs` @F | 120 轮堆有回落，缺原生资源曲线 | 静查、交互探针 |
| 19-06 | 资源管理 | 富文本与图像 | PARTIAL | P2 | `ui/release.go:202 markdownNotes` `ui/library.go:305 watchArt` `ui/library.go:155 putArt` @F | 图标请求可取消，解码图保存在全局映射 | 静查、交互探针 |
| 19-07 | 容量边界 | 位图 | MISSING | P2 | `ui/shell.go:117 render` `ui/library.go:155 putArt` `ui/library.go:159 putArt` | 按 ID 存取，未见显式容量或按最近访问淘汰 | 静查 |
| 19-08 | 高频开销 | 拖动 | PARTIAL | P2 | `ui/category_navigation.go:134 bindCardDrag` `ui/category_navigation.go:211 navItem` `M/ui/dragdrop.go:654 edgeScroll` | 移动记坐标，进入目标扫描卡片集合 | 静查 |
| 19-09 | 更新合并 | 快照 | PASS | P2 | `ui/desktop.go:106 view` `ui/desktop.go:144 view` `ui/library.go:74 observeLibrary` `ui/motion_test.go:224 TestProgressOnlyRepaintsBar` | 观测周期采样，进度单条重绘 | 静查、仓测 |
| 19-10 | 更新粒度 | 刷新 | PARTIAL | P2 | `ui/library.go:155 putArt` `ui/library.go:878 details` `ui/motion_test.go:224 TestProgressOnlyRepaintsBar` @K | 进度可局部更新，图集复制和详情大粒度变化 | 静查、仓测、交互探针 |
| 19-11 | 性能退化 | 长时 | UNVERIFIED | P2 | `ui/desktop.go:106 view` `ui/library.go:296 watchArt` @F @I | 仅短循环与单次规模对比 | 静查、交互探针 |
| 19-12 | 内存归因 | 进程 | PARTIAL | P2 | `ui/library.go:155 putArt` `ui/release.go:202 markdownNotes` @F | 已区分 Go 使用、空闲与归还，原生和引用未定位 | 静查、交互探针 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| 19-01 | 返回不重新初始化 | 保留输入 | 长期页面树 | 监测隐藏页成本 | 跨页返回比状态 | 低 | — |
| 19-02 | 只刷新时间 | 丢阅读与勾选 | 复合键含 Checked | 拆稳定内容与元数据 | 同版选中文件推检查时间 | 中 | T05 |
| 19-03 | 销毁后无旧引用 | 可能占用资源 | 缺订阅基数测量 | 记录注册释放对 | 重复切页统计活跃数 | 中 | T15 |
| 19-04 | 退出后无挂起工作 | 可能影响退出 | 多层生命周期 | 跟踪定时器及窗口关闭 | 反复唤回后正常退出 | 中 | T15 |
| 19-05 | 同负载趋稳 | 长期内存压力未知 | 单轮不足判断 | 采多轮空闲基线 | 三轮相同文档开关 | 中 | T15 |
| 19-06 | 可见内容优先且可释放 | 大库占用可能升高 | 解码对象与页面同寿命 | 先计解码字节与淘汰 | 不同长文和多图反复切换 | 中 | T11 |
| 19-07 | 有可说明的驻留上限 | 随访问 ID 增多 | 只按 ID 覆盖与空值删 | 按字节限制并清退出库项 | 遍历千项后查驻留量 | 中 | T11 |
| 19-08 | 移动成本低且稳定 | 大批次可能卡顿 | 资格计算与选中数量相关 | 先测大批再缓存来源集合 | 单项与千项比拖入延迟 | 中 | T11 |
| 19-09 | 降低高频信号干扰 | 避免重复布局 | 定时采样与重绘分离 | 保持现有合并 | 连续进度统计布局次数 | 低 | — |
| 19-10 | 只更新目标 | 额外复制与重建 | 共享 map 和内容键 | 按对象更新并测订阅数 | 改一图或时间比其余节点 | 中 | T11 |
| 19-11 | 长会话响应稳定 | 退化未定 | 缺长稳样本 | 周期复放固定交互 | 连续两小时比首尾分位 | 中 | T15 |
| 19-12 | 区分缓存、保留和泄漏 | 误判会导致无效改动 | 缺保留栈与原生指标 | 分负载取堆和句柄差分 | 同文、异文、空闲对照 | 中 | T15 |

## B 业务流程专项

| 编号 | 检查内容 | 涉及页面 | 状态 | 优先级 | 代码与观测证据 | 当前行为 | 验证方式 |
|---|---|---|---|---|---|---|---|
| B-01 | 仓库识别与添加 | 添加应用 | PARTIAL | P1 | `github/github.go:41 Parse` `github/github_test.go:37 TestParseRepositoryPages` `ui/library.go:366 addAppDialog` `ui/release_test.go:245 TestAddAppAndReadReleaseAfterRestart` @M | 子路径可解析，误关会丢草稿 | 静查、仓测、交互探针 |
| B-02 | 分类全流程 | 我的应用 | PARTIAL | P1 | `ui/categories.go:215 editor` `ui/category_navigation.go:63 navigation` `store/categories.go:95 DeleteCategory` `ui/categories_test.go:264 TestCategoryManager` `ui/categories_test.go:437 TestCategoryAppearanceAndOrder` @B | 创建、改名、排序、删除可走通，换类丢编辑 | 静查、仓测、交互探针 |
| B-03 | 移动与批量 | 我的应用 | PARTIAL | P2 | `ui/categories.go:340 move` `store/categories.go:125 MoveApps` `ui/categories_test.go:320 TestCategoryMoveAndUndo` @B | 移动有事务与撤销，过滤会裁选 | 静查、仓测、交互探针 |
| B-04 | 收藏与取消 | 我的应用 | PARTIAL | P2 | `ui/categories.go:419 cardMenu` `ui/library.go:997 appControls` `ui/library_test.go:72 TestFavoriteStampOnlyInAllApps` `ui/library_test.go:269 TestAppDetailToggleFeedback` | 直接切换，取消后可能离开收藏视图 | 静查、仓测 |
| B-05 | 查询和附件选择 | 版本与详情 | FAIL | P1 | `ui/desktop.go:240 view` `ui/assets.go:90 releaseAssets` `ui/library.go:878 details` @H @N | 查询归属可混，详情仅改检查时间已选消失 | 静查、交互探针 |
| B-06 | 平台架构 | 发行文件 | PASS | P1 | `ui/assets.go:74 releaseAssets` `ui/assets.go:103 releaseAssets` `assetmatch/match_test.go:104 TestReleaseNotesCannotOverrideKnownPlatform` `assetmatch/match_test.go:112 TestNoIncompleteOrWrongTarget` `ui/release_test.go:404 TestNativeFiltersWithUnmarkedWindowsInstaller` | 按运行平台架构排序，冲突证据限制推荐 | 静查、仓测 |
| B-07 | 下载目录 | 设置 | PARTIAL | P3 | `ui/settings.go:637 chooseDirectory` `ui/settings.go:643 chooseDirectory` `ui/download_controls_test.go:36 TestDiskCapacityAndFolderSelection` | 系统选择后准备并保存，未指定初始路径 | 静查、仓测 |
| B-08 | 暂停恢复取消重试 | 下载 | FAIL | P1 | `ui/tasks.go:439 taskRow` `ui/tasks.go:449 taskRow` `downloader/engine.go:1043 Cancel` @D | 暂停恢复可达，清除进度无确认 | 静查、交互探针 |
| B-09 | 续传与异常恢复 | 下载 | PASS | P1 | `downloader/engine.go:765 checkpoint` `downloader/engine_test.go:109 TestResumeVerifiesPrefixAndTruncatesTail` `downloader/engine_test.go:150 TestResumeRejectsChangedETagWithoutDigest` `downloader/engine_test.go:259 TestPendingPublicationRecoversExistingFile` | 前缀验证、资源变化和发布恢复有夹具 | 静查、仓测 |
| B-10 | 错误解决路径 | 诊断 | PARTIAL | P2 | `ui/network_controls.go:82 runChecks` `ui/diagnostics.go:191 diagnosticSummary` `ui/overview_test.go:11 TestCheckRingSeparatesFailedAndPending` `ui/motion_test.go:294 TestDiagnosticBatchAndMissingBaseline` | 区分未测和失败，可再检测，缺直接报障摘要 | 静查、仓测 |
| B-11 | 检查时稳定性 | 我的应用 | FAIL | P1 | `ui/library.go:60 observeLibrary` `ui/library.go:878 details` @K @N | 仅更新时间即可重置详情位置与多选 | 静查、交互探针 |
| B-12 | Markdown 阅读 | 详情 | FAIL | P1 | `ui/release.go:202 markdownNotes` `ui/release.go:223 notesCode` `ui/library.go:946 appTabs` @K | 代码可复制，刷新回顶部 | 静查、交互探针 |
| B-13 | 历史状态恢复 | 应用库 | PASS | P1 | `ui/shell.go:142 render` `app/workflow_test.go:63 TestPreferencesReconcileAndClear` `library/scheduler_test.go:46 TestAddWithoutDownloadAndReuseHistory` `ui/release_test.go:245 TestAddAppAndReadReleaseAfterRestart` | 按任务核对收录，手工添加与重启历史可区分 | 静查、仓测 |
| B-14 | 切换与失败恢复 | 通道 | PASS | P1 | `ui/asset_order.go:249 grip` `network/asset_order_test.go:15 TestAllAssetOrdersDriveDialAndRelaySequence` `network/asset_order_test.go:114 TestAssetBodyResumeContinuesAtNextRoute` `network/asset_order_test.go:305 TestRelayFailureContinuesOnOfficialWithoutBypassingLimits` `ui/asset_order_test.go:192 TestOrderDropPersistsAfterRestart` | 路由顺序可持久，夹具覆盖失败切换及恢复 | 静查、仓测 |

| 编号 | 预期行为 | 用户影响 | 根因或限制 | 改造或保留建议 | 验收动作 | 成本 | 主责 |
|---|---|---|---|---|---|---|---|
| B-01 | 识别后可继续 | 需重新输入 | 弹层内保存输入 | 保留未提交会话 | 粘贴 issues 再误关返回 | 中 | T03 |
| B-02 | 可中断恢复 | 编辑成果丢失 | 切换直接清空 | 按分类 ID 记草稿 | 改名中换类再回并删除 | 中 | T03 |
| B-03 | 范围可核对且可撤 | 可能漏整理 | 可见集约束 | 说明裁选数量并保护撤销 | 跨类多选、过期冲突再撤销 | 中 | T09 |
| B-04 | 便捷恢复 | 重新搜索 | 只给正向操作反馈 | 提示反向操作 | 收藏视图取消再撤销 | 中 | T09 |
| B-05 | 同版保选择，换版核身份 | 需要重选或误选 | 内容按快照重建 | 先约束结果再按附件身份迁移 | 只改时间与真正换版对照 | 中 | T05 |
| B-06 | 不强推不匹配包 | 减少下错架构 | 匹配与手动过滤并存 | 保留不确定分组 | 混合 x64 和 ARM 及未知文件 | 低 | — |
| B-07 | 可沿用可写目录 | 多次切目录 | 交由系统决定初始位置 | 使用有效上次目录 | 选择、取消、不可写分别验证 | 低 | T13 |
| B-08 | 中止前说明不可续 | 需重下 | 取消直接派发 | 保护已下载字节 | 半程四种操作逐一查文件 | 低 | T01 |
| B-09 | 仅复用可信进度 | 避免错误拼接 | 代次和摘要约束 | 保留故障测试 | 改 ETag、尾部和待发布状态 | 低 | — |
| B-10 | 结果可解释可行动 | 需要手工抄写 | 诊断与动作分散 | 关联脱敏复制与下一步 | 离线、超时、缺基线三种 | 中 | T10 |
| B-11 | 同版刷新保持交互 | 中断阅读和选择 | 检查时间进入子树键 | 只更新检查状态 | 详情中发同版快照 | 中 | T05 |
| B-12 | 继续原段落 | 需重新找章节 | 滚动节点被替换 | 正文相同复用 | 100 段滚至 12 后刷新 | 中 | T05 |
| B-13 | 历史与未下载分开 | 避免误认安装状态 | 仓库身份与完成历史分层 | 保持核对路径 | 手工添加、下载、重开比历史 | 低 | — |
| B-14 | 在可信条件下恢复 | 避免重复尝试 | 有序选择与校验 | 保留串行约束 | 本地注入失败再续传并核摘要 | 低 | — |
