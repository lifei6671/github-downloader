# 桌面交互改造复测记录

> 本文保留阶段性结果。31 项部分完成和 16 项未验证条目的最新状态见 [Windows 专项复测](2026-12-15-interaction-windows.md)。

2026-12-14，Windows 11 专业版 26200，Go 1.27.5，MyGo v1.0.0-beta.13。对照基线 `8bc249b`，仅记录当前工作区相对基线的行为变化。原始[审计报告](2026-12-14-interaction-audit.md)和[实施计划](2026-12-14-interaction-improvement-plan.md)保留为改造前证据。

第二轮逐项复测见 [88 项交互优化与验证](2026-12-14-interaction-retest.md)。以下为第一轮历史结果。

## 验收摘要

[实施计划](2026-12-14-interaction-improvement-plan.md)的 18 个任务共关联 149 项。本次按原编号记录 44 项 PASS、88 项 PARTIAL、16 项 UNVERIFIED、1 项 MISSING。PASS 限于下述复测覆盖的操作。PARTIAL 仍有边界未覆盖或仅完成局部路径，UNVERIFIED 缺少实际环境，MISSING 为暂缓的可选相关性排序。未验证项继续沿用原计划优先级、测试步骤和验收要求。

- 运行 `go test -count=1 ./...` 和 `go vet ./...`。使用临时 `STITCH_PREVIEW` 目录启用可选截图测试，共输出 230 张。抽查下载、分类、附件和常规设置，覆盖最小英文窗口和中文常规窗口。图像生成数量不等于人工验收数量。
- `go test -race -count=1` 覆盖 internal/downloader、internal/app、internal/library 和 internal/ui。交互测试集中在 [interaction_test.go](../internal/ui/interaction_test.go)，批次和取消场景见 [destination_test.go](../internal/downloader/destination_test.go)，偏好恢复见 [workflow_test.go](../internal/app/workflow_test.go)。
- `go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13 build -skip-installer` 生成 Windows amd64 的可执行文件。未签名、未制作安装包、未发布。未更改依赖版本、系统网络设置、任务检查点协议或下载信任边界。
- 原生进程在独立的临时用户配置目录下启动两轮。预置恢复选项、我的应用、按名称排序和不存在的分类 999999。两次均创建 MyGoWindow，发送正常关闭消息并等待退出。两轮 SQLite 回读均为 `my_apps / by_name / -1`。限于隐藏窗口创建和正常退出，未做系统级鼠标拖动或混合缩放验证。

## 关键行为对照

|场景|改造前的探针或失败用例|改造后观察|
|---|---|---|
|半程任务双击取消|会重复派发取消|两次点击不派发。Esc 和切换代次撤销确认，明确确认仅派发一次|
|查询 A 后编辑成 B|A 的附件操作仍可用|不匹配时只保留带来源的返回入口，等价 issues 链接恢复操作|
|同版刷新|日志回到顶部，勾选丢失|首个可见标题在刷新前后均为 Heading012，Y 约 250 DIP。附件保留勾选|
|添加、重命名|外部关闭丢输入，草稿可能覆写后来保存的图标|重开读到 testrepo。先改外观再提交旧草稿，数据库保留新图标和颜色|
|分类切换|切换后沿用另一分类的滚动偏移|Dev 滚到 owner30/Motrix，切到 Tools 滚动后返回 Dev，原目标 Y 均为 282.098 DIP|
|选择和键盘|单击文件名无效，查找与 F2 未生效|文件名勾选，复选框清除。查找、F2、范围扩缩、离散选择及文本编辑优先级有独立断言|
|组合输入|原实现依赖框架|MyGo Compose 预编辑时不提交分类、不提前过滤，提交中文后过滤，剪切、撤销和重做可用。真实候选窗位置未验证|

## 性能与资源

在同一 Windows 主机，以临时 Go 测试覆盖文件对照原始源码与现工作区。固定测试视口，使用相同的样本和调用顺序，先 30，再 300，再 1000 项。各组以更新数据至连续两次 Frame 返回计时，第一轮预热后丢弃。30 项包含第一次创建，后两组从上一组增量更新，不可横向解释为不同数量的冷启动。P95 取排序后第 95 个样本，单位毫秒。

|列表|记录数|基线中位数|当前中位数|基线 P95|当前 P95|
|---|---:|---:|---:|---:|---:|
|下载|30|3.688|2.519|7.016|3.096|
|下载|300|16.553|0.514|26.169|1.005|
|下载|1000|44.883|1.032|59.876|1.640|
|应用|30|1.578|1.576|3.132|2.159|
|应用|300|0.509|0.513|0.723|0.603|
|应用|1000|0.523|0.515|1.539|0.621|

最初 20 轮样本中，30 条应用的 P95 曾由 2.054 上升至 2.621 和 3.046。基于同一探针分别重跑基线和当前代码各 101 轮，得到表中 100 轮有效样本，未重现这一方向的持续退化。短操作有计时粒度和调度误差，部分记录为 0。1000 条任务最后一行从初始已挂载变为未挂载，输入筛选后仍可访问。结论仅限测试窗口挂载和更新成本，不代表滚动帧率、真实网络吞吐或所有键鼠输入延迟。

### 更新日志开关

改造过程中使用隔离的 Windows 测试进程，同一视图先对相同 Markdown 连续打开和关闭 120 次，再对带不同标题的文档操作 120 次，最后空闲 5 秒。三个独立进程均完成全部循环。未强制 GC。下表是各采样点的 HeapAlloc、进程私有提交和句柄，内存为 MiB，Go 堆与进程指标非原子同步。

|轮次|同文 120 次|异文结束累计 240 次|空闲 5 秒|
|---|---|---|---|
|1|25.8 / 95.5 / 266|38.3 / 101.5 / 278|38.3 / 101.5 / 278|
|2|18.2 / 93.9 / 260|30.1 / 103.1 / 272|30.1 / 103.1 / 272|
|3|17.6 / 98.3 / 254|34.1 / 104.4 / 272|34.1 / 104.4 / 272|

末次空闲三个进程均无新一轮 GC，goroutine 数均为 2。私有提交和句柄在两个阶段间增加，空闲后未明显回落。框架 Stats.Bindings 来源是 reactive.ReadStats().Effects，记录累计执行次数，不能用作活跃订阅数。当前数据不足以判断缓存、未回收堆页、图形资源和残留引用各自占比。未完成两小时持续运行及 GPU 和保留路径分析，不能据此宣称已排除泄漏。后续需在相同 GC 阶段比较空闲基线，并记录系统句柄类型和输入到绘制的分位数。

## 编号与复测结果

### T01 防止误取消与重复派发

任务已有进度或正在传输时先在原行说明影响，保留是安全焦点。重复点击、移出、Esc、代次变化不误取消。由控制器按阶段校验，清理失败下次启动核验路径。其他异步命令未全量压力复测。

复测依据　`TestCancelPreservesProgress`、`TestCancelSnapshot`、`TestActionProgressBelongsToInitiatingButton`

- **PASS**　02-05、13-03、13-04、B-08
- **PARTIAL**　02-06、14-08

### T02 把查询结果与提交对象绑定

结果保留提交对象。编辑成另一仓库时隔离附件并提供返回入口，等价的 issues 链接可恢复。失败提示包含查询目标，显式直链按原快照下载。跨页真实慢网尚未复测。

复测依据　`TestResultInputMismatch`、`TestReleaseProgressStaysOnTrigger`、desktop.go 的 query

- **PASS**　13-08、14-09、18-12
- **PARTIAL**　14-10

### T03 保留未提交草稿及写入上下文

添加与分类草稿仅存于当前会话，外部关闭保留，显式取消清理。重命名草稿合并后来保存的外观。切换归类目标按最后一次选择执行。缩放时的真实 IME 选区待验。

复测依据　`TestAppDraftAfterDismiss`、`TestCategoryReopenDraft`、`TestRenameDraftKeepsLaterAppearance`、`TestNewCategoryUsesLatestTarget`

- **PASS**　03-08、09-10、11-09、B-02
- **PARTIAL**　07-06、12-05、B-01

### T04 统一焦点、选择与键盘命令

Ctrl 或 Command 查找及全选按焦点分派，支持 F2、Shift 鼠标和方向键扩缩、组合键离散选。弹层隐藏附件不接管查找。尚未逐页遍历所有键序和平台按键。

复测依据　`TestLibraryCommands`、`TestCardDiscreteSelection`、`TestGridKeyboardRange`、`TestFindOnlyVisibleAssets`、`TestDownloadFindAndWindowedRows`

- **PARTIAL**　03-13、05-12、06-04、06-17、17-04
- **PASS**　06-01、06-08、06-09、06-10、06-11、06-12、06-16、08-06、18-02、18-14

### T05 按对象保持可视锚点与选择

150 项切换分类回到同一条目，置顶刷新保持纵坐标。拖拽时暂缓替换网格。任务和附件按筛选保存偏移，正文未改时继续阅读，仅保留同版本同资源勾选。跨版本变化、异高任务行及任意段落修改没有统一语义锚点保证。

复测依据　`TestLibraryViewOffset`、`TestNotesKeepPositionWhenChecked`、`TestAssetRefreshKeepsSelection`、`TestBatchAssetsAcrossFilters`

- **PARTIAL**　05-07、05-08、08-10、09-01、10-04、19-02
- **PASS**　05-09、05-10、09-02、09-07、09-08、10-05、B-05、B-11、B-12

### T06 统一命中区和悬停几何

分类和卡片更多按钮按 28 DIP 预留。附件文字与设置开关整行单次触发。保留标题拖动区、合法目标高亮和系统拖拽路径，屏幕边缘及拒放光标仍需实机检查。

复测依据　`TestStableCategoryGeometry`、`TestSettingsLabelTogglesOnce`、`TestAssetNameTogglesSelection`、`TestCategoryDragApp`

- **PARTIAL**　01-03、04-03、16-07
- **PASS**　01-05、01-06、09-05

### T07 统一搜索入口与空状态

应用匹配仓库、描述、语言及分类，任务匹配文件名、仓库和版本。附件可按文件名查找并用 Esc 清除。保留现有卡片信息及空状态，未增设逐字高亮。

复测依据　`TestSearchCategory`、`TestAssetFindAndEscape`、`TestDownloadFindAndWindowedRows`

- **PASS**　08-04、08-11
- **PARTIAL**　08-07、18-07

### T08 评估模糊和拼音检索

六个内置分类支持中文、英文、全拼和首字母。自定义名称仍按字面子串匹配，保留置顶与显式排序。未引入通用拼音库或可选相关性排序，缺少足以验证多音字和误匹配率的真实样本。

复测依据　`TestSearchCategory`、library.go 的 categoryTerms 和 library.Filter.Apply

- **PARTIAL**　08-02、08-03
- **MISSING**　08-05

### T09 统一可逆操作与批次反馈

收藏按最近操作撤销，分类移动通过原分类条件事务撤回。批量入队返回成功、跳过和失败计数，仅重试失败项。移除应用沿用确认，不提供历史重建或删除文件撤销。

复测依据　`TestPinUndo`、`TestCategoryMoveAndUndo`、`TestSelectionReservationsAndIdentity`

- **PARTIAL**　13-01、13-02、13-06
- **PASS**　13-07、B-03、B-04

### T10 让错误和重要信息可追溯

任务提供版本及错误原因复制，诊断复制固定目标、状态和用时。未知错误不直接展示原文。部分历史错误缺少结构化原因，采用通用建议，未覆盖所有日志及系统对话框。

复测依据　`TestSafeReason`、tasks.go 的 taskError、toast.go 的 errorText、diagnostics.go 的 diagnostics

- **PARTIAL**　13-12、13-13、13-14、15-04、17-05、B-10

### T11 降低长列表与异步刷新成本

任务改用按 ID 复用数据的虚拟行，图标仅在网格或检查器用到时持有，最后使用者卸载时取消加载并释放引用。附件分组仍按需展开，未改为全虚拟化。长列表的真实触控板与输入延迟待测。

复测依据　`TestDownloadFindAndWindowedRows`、`TestArtLeaseCleanup`、下文计时

- **PARTIAL**　05-06、08-08、14-01、14-12、19-06、19-08、19-10
- **PASS**　19-07

### T12 统一动态文本和短时反馈

沿用原位尺寸与快速本地写入延迟显示转圈，收藏立即标记忙态。任务摘要和检测环数字使用等宽字体。保留现有字符数规则、原生菜单延迟及其他操作的即时加载指示，未覆盖所有语言和组合字符。

复测依据　`TestAppDetailToggleFeedback`、`TestActionProgressBelongsToInitiatingButton`、`TestUpdateNotFoundToastDoesNotMoveSettings`

- **PARTIAL**　03-03、07-09、11-05、14-11、15-02、15-07、15-11

### T13 明确定义工作区与目录记忆

默认连接概览，开启后正常退出保存主页面、有效分类、应用排序。目录选择器仅传入存在的当前目录。重置窗口单独恢复默认尺寸并居中，未实测全屏、多显示器和各平台目录面板。

复测依据　`TestWorkspaceRestoration`、`TestPreferencesReconcileAndClear`、`TestSettingsLabelTogglesOnce`、隔离进程记录

- **PASS**　10-02、10-08
- **PARTIAL**　10-06、10-11、B-07

### T14 平台与辅助技术验证

MyGo 测试窗口可验证边缘滚动、组合态、控件命中及响应式布局。系统窗口只验证 Windows 创建和正常退出，未测系统托盘路径、真实 IME 候选、混合 DPI、读屏、高对比、触控板和其他平台。

复测依据　`TestRightEdgeScrollbarDrag`、`TestResponsiveScreens`、`TestDragWindowAboveNavigation`、输入探针

- **PARTIAL**　01-01、01-09、05-02、05-05、05-13、07-01、07-02、07-08、10-01、12-09、15-09、15-10、16-05、16-09、17-08
- **UNVERIFIED**　01-02、02-08、03-04、03-05、03-06、05-04、07-03、10-10、16-08、16-10、16-11、16-12、17-07、17-09、17-10

### T15 补齐性能与资源证据

同文、异文循环和进程采样见下文。短测不能证明 2 小时稳定性、GPU 资源上界或对象无泄漏。

复测依据　`TestNavigationAnimationKeepsLongListLayout`、下文三轮采样

- **PARTIAL**　05-03、12-11、15-06、16-13、19-03、19-04、19-05、19-12
- **UNVERIFIED**　19-11

### T16 补齐语义和非视觉反馈

导航、分类、任务进度和检测环补充选中态、可读值或文本摘要。保留危险操作的文字确认。尚未验证平台读屏树和所有状态对比度。

复测依据　`TestCheckRingSeparatesFailedAndPending`、charts.go 的 checkRing、tasks.go 的 taskBar

- **PARTIAL**　02-04、06-05、15-01、15-13、17-01、17-02、17-06、17-11

### T17 明确筛选、批量作用域和业务动作

选择栏显示隐藏计数，总数包含跨筛选的勾选项。批处理提示当前可操作任务数，全库检查提示作用域。不支持续传时只提供重新下载。备用通道开关不再锁定版本查询，其他网络操作仍沿用共享忙态。

复测依据　`TestBatchAssetsAcrossFilters`、`TestFailedActionsFollowReason`、`TestSettingsLabelTogglesOnce`

- **PARTIAL**　14-07、18-05、18-10
- **PASS**　18-08、18-09、18-11

### T18 治理模态与焦点回退

删除分类后焦点回到下一项或上一项，移除应用时尝试回退到网格。确认按钮采用平台顺序，危险操作保留安全默认焦点。尚未验证平台文件对话框、全部源控件消失场景及 macOS 窗口行为。

复测依据　`TestCategoryDeletionFocus`、`TestFindOnlyVisibleAssets`、window.go 的 dialogActions

- **PARTIAL**　06-13、06-15、09-09、12-08
