# 47 项交互复核与 Windows 实测

2026-12-14 至 2026-12-15，Windows 11 Pro 26200 amd64，Go 1.27.5，MyGo v1.0.0-beta.13。范围为[上轮复测](2026-12-14-interaction-retest.md)的 31 项 PARTIAL 和[首轮实施](2026-12-14-interaction-implementation.md)的 16 项 UNVERIFIED。按编号与[原始审计](2026-12-14-interaction-audit.md)关联，沿用原优先级与验收目标。

**本轮 33 项 PASS，13 项 PARTIAL，1 项 BLOCKED。** 沿用未复评项，实施计划的 149 项目前为 134 项 PASS、13 项 PARTIAL、1 项 BLOCKED、1 项 MISSING。原有可选搜索相关性排序未纳入本轮。

PASS 限于表中所指路径和平台，PARTIAL 已取得部分证据但保留明确缺口，BLOCKED 缺少验证必需的设备。没有用编译结果替代运行验证。UIA 指 Windows UI Automation，IMM 指 Windows 输入法管理接口。下文区分项目回归、临时测试窗口、正式可执行文件和框架测试。

## 优先处理的改动

- 修复预编辑误提交、连续取消收藏的菜单位移和屏幕阅读接口读数为零。导航统一支持方向键和 Tab 返回选中项。
- 分类删除可撤销。SQLite 只恢复仍符合条件的关联，重名冲突可重试。下载持久化改记受控原因，诊断复制与详情使用同一安全映射。详见[分类设计](2026-12-12-application-library.md)与[下载模块](2026-12-11-download-engine.md)。
- 附件超过 64 个或发行说明超过 64 KiB 时在后台排名。索引失效后不回写，列表仍按当前搜索词筛选。修正自选图标色在亮暗背景的对比度，统一高对比偏好、数字排版和托盘计时器清理。

## 逐项结果

| 编号 | 检查 | 原优先级 | 上轮 | 本轮 | 本轮证据、边界与后续验收 | 实现与回归 |
|---|---|---|---|---|---|---|
|01-02|四边四角|P2|UNVERIFIED|PASS|普通窗口四角和四边返回对应缩放命中，最大化后工作区九个采样点均为客户区。另测最右列滚动条拖动。W1|[mainWindowOptions](../internal/ui/window.go#L16)<br>[TestRightEdgeScrollbarDrag](../internal/ui/layout_test.go#L230)|
|02-04|五态反馈|P2|PARTIAL|PASS|亮暗主题分别比较普通、焦点、悬停、按下和禁用像素。移出松开不执行，禁用时回车也无效。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestCheckFocusAndPointer](../internal/ui/interaction_platform_test.go#L393)|
|02-08|指针样式|P2|UNVERIFIED|PASS|搜索区为文本光标，普通按钮为默认指针，外链为手形，排序手柄按住拖动时从 Grab 切换到 Grabbing。W3|[applicationGrid](../internal/ui/library.go#L515)<br>[TestPointerAndFeedback](../internal/ui/interaction_platform_test.go#L322)|
|03-03|悬停延迟|P2|PARTIAL|PARTIAL|托盘等待 300 ms、离开宽限 140 ms。子菜单斜移和折返通过，框架仍即时开启，快速扫过只确认没有残留。需由 MyGo 提供可调开启延迟或验证无需延迟。W2|[previewVisible](../internal/ui/tray_preview.go#L103)<br>[TestTrayJitterAndResetBounds](../internal/ui/interaction_followup_test.go#L200)|
|03-04|间隙宽容|P2|UNVERIFIED|PASS|两侧菜单边缘各跨 26 个位置，中途停留 100 ms 和原生斜移均未丢失目标。W2|[cardMenu](../internal/ui/categories.go#L560)<br>[TestCardMenuAtWindowEdges](../internal/ui/interaction_platform_test.go#L228)|
|03-05|边界检测|P2|UNVERIFIED|PASS|820×600 四角与五档缩放检查长分类菜单边界。托盘右键浮层位于实际工作区内。W1|[cardMenu](../internal/ui/categories.go#L560)<br>[TestCardMenuAtWindowEdges](../internal/ui/interaction_platform_test.go#L228)|
|03-06|翻转方向|P2|UNVERIFIED|PASS|左侧向右展开、右侧向左展开，斜向移动时目标坐标不变。W2|[cardMenu](../internal/ui/categories.go#L560)<br>[TestMenuDiagonalAndScale](../internal/ui/interaction_platform_test.go#L285)|
|05-02|三种滚动输入|P2|PARTIAL|PARTIAL|滚轮、细分增量、惯性事件及末像素拖动有覆盖。实体触控板双指滚动和惯性接管仍需设备。W1|[edgeScroll](../internal/ui/layout.go#L55)<br>[TestDialogScrollOwnership](../internal/ui/interaction_followup_test.go#L265)|
|05-03|滚动流畅性|P2|PARTIAL|PARTIAL|实测千条往返滚动与 DXGI 提交间隔，存在超过两个刷新周期的长间隔。需在目标设备复核最终合成帧及闪烁。R1|[applicationGrid](../internal/ui/library.go#L515)<br>[TestNavigationAnimationKeepsLongListLayout](../internal/ui/motion_test.go#L149)|
|05-04|速度习惯|P2|UNVERIFIED|PARTIAL|当前系统三行和四次细分滚轮位移正确。框架缓存首次系统值，对零行和整页回退为三行，需在 MyGo 层支持运行中修改及特殊值。W1|[edgeScroll](../internal/ui/layout.go#L55)<br>[TestRightEdgeScrollbarDrag](../internal/ui/layout_test.go#L230)|
|06-04|Tab 顺序|P1|PARTIAL|PASS|六个主页和七个设置子页均完成正反向遍历。每组只保留当前项为 Tab 停靠点，方向键预选，回车切换。W3|[settings](../internal/ui/settings.go#L147)<br>[TestSettingsTabCycle](../internal/ui/interaction_platform_test.go#L176)|
|06-05|焦点可见|P2|PARTIAL|PASS|检查顶部横向组、设置纵向组、图标按钮焦点与返回路径。焦点提示不改变按钮尺寸。W3|[slidingTabs](../internal/ui/motion.go#L37)<br>[TestNavigationTabGroup](../internal/ui/interaction_platform_test.go#L478)|
|06-17|快捷适配|P1|PARTIAL|PARTIAL|Windows 查找、全选、改名、批移和 Shift+F10 有覆盖。macOS 的 Command 和改名回车、Linux 窗口管理器快捷键尚需实机。W3|[toolbar](../internal/ui/categories.go#L508)<br>[TestLibraryCommands](../internal/ui/interaction_test.go#L315)|
|07-01|组合回车|P2|PARTIAL|PASS|修复 Windows 预编辑收到原始回车时误提交。添加应用上屏后再回车提交一次，分类只落库完整名称。W4|[formKeys](../internal/ui/shell.go#L117)<br>[TestEnterDuringNativeComposition](../internal/ui/interaction_platform_test.go#L67)|
|07-02|选词隔离|P2|PARTIAL|PASS|预编辑的空格、数字、Esc、回车不筛选。IMM 写入拼音和候选时搜索值为空，确定后只得到“中”。W4|[applicationGrid](../internal/ui/library.go#L515)<br>[TestPreeditKeysDoNotSearch](../internal/ui/interaction_platform_test.go#L109)|
|07-03|候选位置|P2|UNVERIFIED|PARTIAL|系统候选定位矩形随拼音长度、光标和最大化变化。未目视不同输入法候选窗避让或跨屏行为，需在混合 DPI 设备复核。W4|[addAppDialog](../internal/ui/library.go#L394)<br>[TestComposeAndDraftSelection](../internal/ui/interaction_followup_test.go#L472)|
|09-01|连续处理|P1|PARTIAL|PASS|修复末行缺位导致约 4 DIP 的偏移。五个收藏连续移出四个，下一项更多按钮中心保持原坐标，撤销后恢复。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestUnpinKeepsNextMenuAtPointer](../internal/ui/interaction_platform_test.go#L19)|
|10-10|显示器变化|P2|UNVERIFIED|PASS|离线副屏的负坐标和超大窗口启动后缩回当前工作区。框架另覆盖不同缩放和最大交叠屏选择。W1|[mainWindowOptions](../internal/ui/window.go#L16)<br>[TestWindowSettingsUseSharedPreferences](../internal/ui/toast_test.go#L253)|
|12-08|平台按钮顺序|P2|PARTIAL|PASS|Windows 主操作在左，取消在右。删除和有任务退出时默认焦点保护数据，Esc 返回。仅判定 Windows 分支。|[dialogActions](../internal/ui/window.go#L172)<br>[TestDialogOrderAndEscape](../internal/ui/interaction_platform_test.go#L451)|
|12-09|小窗与高分屏|P2|PARTIAL|PASS|最小窗口和五档缩放检查阅读区、操作按钮和焦点，独立验证长内容滚动。跨屏见 16-11。|[readingDialog](../internal/ui/layout.go#L77)<br>[TestReadingDialogsResizeInPlace](../internal/ui/library_test.go#L502)|
|12-11|释放资源|P2|PARTIAL|PASS|末个使用者释放图标、请求及等待计时器，101 轮开关和切页后无障碍树回到同一规模。原生资源另测。R2|[watchArt](../internal/ui/library.go#L309)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|13-02|删除移动收藏|P2|PARTIAL|PASS|删除分类后 8 秒内可撤销。事务恢复原 ID、外观、顺序和仍符合条件的归属，跳过后续已改分组的应用，重名冲突保留重试。移除应用仍需明确确认。|[offerRestore](../internal/ui/categories.go#L427)<br>[TestCategoryManager](../internal/ui/categories_test.go#L264)|
|13-12|错误可行动|P2|PARTIAL|PASS|任务详情和复制摘要复用原因映射。网络、磁盘、无续传、限流和校验失败提供不同建议，未知原因保留检查路径。|[failureReason](../internal/ui/tasks.go#L641)<br>[TestDiagnosticExportAndRecovery](../internal/ui/interaction_followup_test.go#L348)|
|13-14|敏感内容|P2|PARTIAL|PASS|新任务保存受控原因，调用方仍获原错误。签名 URL、路径、证书信息和未知错误不透传到测试的任务及诊断出口。未清洗用户旧库。|[taskReason](../internal/downloader/task_reason.go#L24)<br>[TestPersistedTaskReason](../internal/downloader/engine_test.go#L67)|
|14-01|耗时任务|P2|PARTIAL|PASS|大发行版后台排名并预建小写名称，拒绝过期结果，手动平台选择优先。千条数据测试验证逆序回调和滚动列表。|[rankAssets](../internal/ui/assets.go#L81)<br>[TestLargeReleaseVirtualSearch](../internal/ui/interaction_followup_test.go#L220)|
|14-11|闪烁|P2|PARTIAL|PASS|浅深主题逐帧比较，120 ms 前不切换等待图形，长任务显示，短任务结束后无迟到动画。|[renderProgress](../internal/ui/motion.go#L304)<br>[TestBusyVisualDelay](../internal/ui/interaction_platform_test.go#L346)|
|15-01|反馈一致|P2|PARTIAL|PASS|复用公共按钮及整理选中反馈，检查两主题下鼠标、键盘、禁用与焦点变化。业务进度使用快照。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestCheckFocusAndPointer](../internal/ui/interaction_platform_test.go#L393)|
|15-02|等宽|P2|PARTIAL|PASS|混排徽章、辅助数据及汇总启用等宽数字。两位和三位数字在各自位数内等宽，字节与速率保留等宽字体。W3|[badgeStyle](../internal/ui/theme.go#L77)<br>[TestRateTickKeepsProgressIndependent](../internal/ui/download_controls_test.go#L13)|
|15-06|响应时延|P2|PARTIAL|PARTIAL|40 ms 连续切页能打断，首轮两次切换在下次提交前被合并，关闭透明度过渡也能复现。应继续分离首次绘制和呈现队列耗时。R1|[pageArrival](../internal/ui/motion.go#L214)<br>[TestNavigationAnimationKeepsLongListLayout](../internal/ui/motion_test.go#L149)|
|15-09|减少动态|P2|PARTIAL|PARTIAL|测试器两次切换减动和系统外观，动画即时收敛。未更改用户全局视觉偏好，需在开启和关闭 Windows 动画效果时各复测一次。|[watchAppearance](../internal/ui/settings.go#L58)<br>[TestWindowPreferences](../internal/ui/interaction_platform_test.go#L535)|
|15-10|装饰密度|P2|PARTIAL|PASS|抽查连接概览、下载任务和窄窗分类表单。保留核心动作与状态，未叠加额外说明或装饰层。W3|[addAppDialog](../internal/ui/library.go#L394)<br>[TestStitchScreens](../internal/ui/screens_test.go#L94)|
|16-08|最小化最大化恢复|P2|UNVERIFIED|PASS|最小化后恢复到最大化，再还原到原位置。正式构建三次启动复核普通与最大化状态。W1|[mainWindowOptions](../internal/ui/window.go#L16)<br>[TestWindowSettingsUseSharedPreferences](../internal/ui/toast_test.go#L253)|
|16-10|高分多屏|P2|UNVERIFIED|PARTIAL|4K、150% 真机和虚拟五档缩放通过。实际双屏分别打开菜单、弹窗及重启仍缺第二块屏幕。|[mainWindowOptions](../internal/ui/window.go#L16)<br>[TestMenuDiagonalAndScale](../internal/ui/interaction_platform_test.go#L285)|
|16-11|跨屏 DPI|P2|UNVERIFIED|BLOCKED|仅一个物理显示器，无法拖窗跨 100% 与 150% 两屏。框架坐标换算测试不替代真实切换，需检查跨越瞬间字形、命中和候选窗。|[mainWindowOptions](../internal/ui/window.go#L16)<br>[TestReadingDialogsResizeInPlace](../internal/ui/library_test.go#L502)|
|16-12|可见范围|P2|UNVERIFIED|PASS|主窗二级菜单、确认弹窗、托盘浮层完成当前单屏可见区核对，换屏另列。W1、W2|[cardMenu](../internal/ui/categories.go#L560)<br>[TestCardMenuAtWindowEdges](../internal/ui/interaction_platform_test.go#L228)|
|17-02|对比度|P2|PARTIAL|PASS|自定义色按透明度与背景合成后校正图标对比度，亮暗与高对比测试均达到 3:1，数据库原色保持不变。文字与按钮另有主题对比测试。|[categoryGlyph](../internal/ui/category_appearance.go#L69)<br>[TestCategoryGlyphContrast](../internal/ui/interaction_platform_test.go#L125)|
|17-07|遮挡|P2|UNVERIFIED|PASS|将提示矩形与触发器焦点边界分开量测，确认不相交，框架另测边缘翻转、截断提示和按下隐藏。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestCheckFocusAndPointer](../internal/ui/interaction_platform_test.go#L393)|
|17-08|系统偏好|P2|PARTIAL|PARTIAL|接入高对比和文字缩放，125% 后恢复原主题且保留品牌色。仍有固定 DIP 文字与高度，需在系统大字和对比主题下逐页复测。|[watchAppearance](../internal/ui/settings.go#L58)<br>[TestWindowPreferences](../internal/ui/interaction_platform_test.go#L535)|
|17-09|选择器菜单|P2|UNVERIFIED|PASS|Windows 原生目录对话框能选定和取消，分类右键与 Shift+F10 共用菜单。W2、W5|[chooseDirectory](../internal/ui/settings.go#L679)<br>[TestDirectoryPickerFallback](../internal/ui/interaction_followup_test.go#L295)|
|17-10|手势习惯|P2|UNVERIFIED|PARTIAL|托盘左键恢复、右键菜单、滚轮和键盘入口在 Windows 有覆盖。未实测其他系统菜单及修饰键。W1|[watchTray](../internal/ui/tray_preview.go#L64)<br>[TestTrayControls](../internal/ui/tray_controls_test.go#L16)|
|17-11|控件语义|P2|PARTIAL|PASS|Windows UIA 可读取下载、暂停和校验的实测值，TabItem 可读取选择状态，隐藏重复的校验旋转指示。仅判定已查控件的系统语义。W3|[taskBar](../internal/ui/tasks.go#L818)<br>[TestTaskProgressAccessRange](../internal/ui/interaction_platform_test.go#L503)|
|19-03|销毁清理|P2|PARTIAL|PASS|请求和图标随最后一个订阅者释放。托盘回调、悬停计时器跟随主视图销毁，旧异步索引不能提交。|[watchArt](../internal/ui/library.go#L309)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|19-04|计时器生命周期|P2|PARTIAL|PASS|取消退出后继续检测悬停，销毁时撤销计时器并清空面板闭包，测试时钟再推进一小时。没有触发系统睡眠。|[watchTray](../internal/ui/tray_preview.go#L64)<br>[TestTrayScopeCleanup](../internal/ui/interaction_platform_test.go#L587)|
|19-05|重复开关增长|P2|PARTIAL|PARTIAL|重复开关同文、异文和切页，无头测试堆有回落，原生暂停绘制时观察到资源高水位。需带显示输出复核暂停与恢复。R2|[details](../internal/ui/library.go#L1178)<br>[TestNotesKeepPositionWhenChecked](../internal/ui/interaction_test.go#L76)|
|19-11|性能退化|P2|UNVERIFIED|PARTIAL|连续两小时比较开关和切页耗时，尾段 P95 较高。需固定电源策略和前台负载，对照 CPU 采样查因。R2|[details](../internal/ui/library.go#L1178)<br>[TestNavigationAnimationKeepsLongListLayout](../internal/ui/motion_test.go#L149)|
|19-12|内存归因|P2|PARTIAL|PASS|比较堆采样、分配与回收、高水位保留、进程私有字节和 GPU 提交量。归因和边界见 R2。|[details](../internal/ui/library.go#L1178)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|B-07|下载目录|P3|PARTIAL|PASS|系统选择目录后再次打开核对初始位置，取消不覆盖已保存的目录；无效目录的回退由自动化测试覆盖。W5|[chooseDirectory](../internal/ui/settings.go#L679)<br>[TestDirectoryPickerFallback](../internal/ui/interaction_followup_test.go#L295)|

## Windows 验证记录

### W1 窗口、托盘与滚轮

- 单显示器 3840×2160，工作区 3840×2088，144 DPI。用独立配置和 SQLite 启动正式构建三次。首轮将窗口设为物理像素 (64,52)、1326×942，第二轮按该位置启动再最大化。第三轮最大化启动并还原到上述矩形。三次正常关闭，工作区保留我的应用、按名称排序，失效分类回到全部。
- 正式构建中向应用的托盘回调投递左键消息，三次隐藏后均可恢复。右键消息后枚举到浮层阴影窗口 (2859,1546)、540×530，底部 2076 小于工作区底部 2088。回到主窗后该浮层消失。没有操控用户的任务栏或改变系统配置。
- 临时测试构建使用相同窗口逻辑，向配置写入 (-13200,-9900)、6000×4500 的离屏矩形，启动结果为 (0,0)、3840×2088。调整到 (90,90)、1380×990，WM_NCHITTEST 九点按行返回 13/12/14、10/1/11、16/15/17。最大化后工作区 x 取 0、1920、3839，y 取 0、1044、2087，九点均返回 HTCLIENT。最小化后两次还原依次回到最大化和原矩形。命中测试仅说明窗口接收事件，拖动另由 TestRightEdgeScrollbarDrag 验证。
- 系统滚轮三行。向 MyGoSurface 投递 WM_MOUSEWHEEL，依次 -120、-120、+120，滚动位置落在 99、198、99 DIP，再投四次 -30 得到 123.75、148.5、173.25、198。MyGo 的 internal/windows/surface.go 中 wheelLines 仅缓存首次 1 到 99 行的设置。应用层没有叠加自定义滚轮或全局监听。

### W2 菜单意图与边界

向隔离窗口的卡片发送右键按下、松开，再投递鼠标移动消息。UIA 读到主菜单 (413,498)、240×280，子菜单 (648,638)、275×187。从父项中心向下斜移 16 步，每步水平 15、垂直 5 像素，间隔约 10 ms。在子菜单停留 320 ms 后，两个目标仍在 (656,685) 和 (656,724)。退回其他项后子菜单消失。再快速扫过，18 ms 和 370 ms 后都没有残留。MyGo 的 ui/menu.go 中 followPointer 和 aim 管理开启与意图宽限。五档虚拟缩放额外覆盖两侧翻转、长分类名与短暂停留。

### W3 键盘、视觉与可访问性

- 通过 MyGo 测试器逐个停靠点执行 Tab、Shift+Tab、Tab，首次重复时停止。概览、查询、下载、应用、诊断、设置分别遍历 24、6、3、42、11、12 个焦点。七个设置子页分别 12、8、13、23、9、7、7 个。设置组只包含当前页一个停靠点。方向键改变焦点，回车确认，反向返回当前项。右键和 Shift+F10 都可打开重命名。通道排序检查抓取前后光标。
- 原生窗口加载三条本地任务快照。修复前界面文字 37%，UIA 的 RangeValue 为 0。修复后通过 Windows UIAutomationClient 读取下载、暂停、校验的 RangeValue 为 37、80、19，范围 0 至 100。SelectionItem 报告“下载任务”和“全部”选中，同组其余为未选。未使用真人读屏或真实下载来模拟这些值。
- 亮暗按钮检查按下、移出松开、禁用、焦点提示和布局边界。自动宽度徽章 10、11、88、99 均为 30.552 DIP，100、111、888 均为 38.328 DIP。输出 230 张预览，人工抽查概览和下载亮暗主题、紧凑下载和窄窗分类。没有把全部截图视作逐张人工验收。

### W4 Windows 组合输入

向测试窗口的输入上下文调用 ImmSetCompositionStringW，写入 zhong。ImmGetCompositionStringW 返回 10 字节时投递原始 VK_RETURN 按下和释放。之后替换成“中”，用 ImmNotifyIME 完成组合，再按一次回车。修复前添加应用在原始回车时以空值执行提交。改用 OnTextKey 后，日志顺序为预编辑、确认、字段更新为“中”、第二次回车、提交“中”，仅一次提交。搜索输入框在 10 字节及 2 字节两个预编辑阶段均为空，提交后才变化。此处没有访问外部仓库。

同进程回读 ImmGetCandidateWindow 的 CFS_EXCLUDE 定位。添加应用时横坐标从 437 到 497 再到 458，纵坐标 476。搜索框输入及最大化后从 (364,298) 到 (372,298) 再到 (447,331)。读取的是操作系统接收的定位参数，尚未观察真实候选窗或第三方输入法选词。已增加 KeyPress 原始按键回归，普通 Tester.Key 会替输入法拦截按键，单测只用它无法复现原缺陷。

### W5 原生目录

仅在隔离配置目录操作。通过应用入口打开 Windows #32770 目录选择器，向该进程对话框确认测试目录，再次打开时通过 UIA 核对地址并取消。两次分别收到一个目录和零个目录，取消前后的内存偏好与持久化目录均相同。路径不存在、文件冒充目录和初始目录回退另由项目测试覆盖。

## 性能与生命周期

### R1 短时负载

- 临时测试器启用无障碍树，千条卡片每 16 ms 发送 80 DIP 精确滚动，每 420 次反向。30 秒内 1802 次事件到 Frame 返回的中位、P95、P99 和最大耗时分别为 0.741、4.436、5.699、8.814 ms。
- 原生临时构建在独立的 MyGo 同版本副本记录 D3D11 成功 Present 的时间，不修改模块缓存。千条卡片，30 秒、每 16 ms 一次细分滚轮，每 200 次反向。记录 1764 次帧提交，间隔中位、P95、P99、最大分别为 16.70、21.32、32.64、38.69 ms。11 个间隔超过 33.33 ms。此处未采集 DWM 最终合成与物理屏幕刷新。
- 接着每 40 ms 交替切换下载与应用，共 40 次。切换到下一次成功提交的中位 9.73 ms、P95 56.47 ms、最大 98.38 ms。开始时有两次切换之间未产生提交。临时对照关闭页面透明度过渡，仍有两次，最大 92.37 ms。不能单凭该结果归咎动画，也未把下一次提交当成特定页面已显示。正式版本保留可打断的过渡。

### R2 长稳与资源归因

**Windows 上的 MyGo 测试器**　最终代码关闭检查器，使用 250 张样本卡片、55 段 Markdown，启用可访问树并减少动态效果。每分钟按 500 ms 节拍分别进行 30 步同文开关、30 步换文开关、30 步页面切换，最后静置 15 秒。每次打开核对正文存在。记录状态变更到两次 Frame 返回的时间，未计入显示器呈现。连续运行 7200.11 秒，3600 次打开、3600 次关闭、3600 次切页。没有强制 GC。

| 负载 | 第 1 至 16 分钟中位 / P95 | 第 105 至 120 分钟中位 / P95 |
|---|---|---|
| 同文开关 | 3.00 / 19.28 ms | 4.07 / 25.54 ms |
| 换文开关 | 3.01 / 22.93 ms | 4.29 / 28.61 ms |
| 下载与应用往返 | 0.52 / 2.79 ms | 1.01 / 3.01 ms |

开头跳过一分钟。每分钟在相同页面采样一次，包括起止共 121 次，均为 251 个可访问节点和 2 个 goroutine。两个采样窗口 Go HeapAlloc 中位数分别为 24.60 和 21.78 MiB，全部采样最高 29.74 MiB。15 分钟和 120 分钟的 pprof inuse_space 中，样式表预留 4.43 MiB、节点扩容 1.38 MiB、字形图集 1.16 MiB，主要池容量持平。按每 15 分钟分组，换文 P95 依次为 22.06、27.64、27.29、28.31、26.12、25.40、29.14、28.61 ms。尾段变慢但未单调上升。没有充分证据把变化归因于泄漏，也没有判定无退化。

**原生窗口补充样本**　单独用关闭检查器的临时构建测试，每步 550 ms，复放同文、换文、切页和空闲。采集 Go 堆、进程私有字节、句柄、GDI 和 USER 对象、GPU TotalCommitted。GPU 提交量并非物理显存驻留量。首轮约 35 分钟后正常退出，另一轮完成 10 分钟。两轮不拼接为两小时。测试器另做 101 次添加应用、Esc 和切页，间隔 25 次的抽样均回到 121 个可访问节点。累计绑定次数不作为在用订阅数。

隔离的离屏原生窗口样本约 29 分钟后正常退出。第 2430 步登记的 OnFrame 回调等待约 255 秒，其间探针仍按定时器注入交互并登记新回调。Go HeapAlloc 在第 2960 步约 432 MiB，第 3000 步降至约 106 MiB。第 3200 步约 148 MiB，约 330 MiB 空闲堆中约 268 MiB 已归还系统。对比第 1600 和 3200 步的堆快照，后者 growNodes 约 52 MiB，styleTable.reserve 约 25.76 MiB，前者样式表约 4.43 MiB。进程私有字节采样峰值约 1660 MiB，GPU 提交量最高约 838 MiB。测试注入与正式程序交互路径不同，不能据此认定产品有同等增长或已排除泄漏。

**后续验收**　在固定显示与供电条件下，对比前台、最小化和恢复。每次只保留一个待执行帧回调，再与无探针对照，记录同负载 CPU 采样、Go 堆存活对象以及原生提交量是否恢复。19-12 的通过仅指完成分层分析，19-05、19-11 保留部分完成。

## 回归与复现

项目全量测试与 vet 通过，五个关键包竞态检查通过。Windows amd64 官方构建成功，版本沿用 0.1.1，未生成安装包或签名更新。锁定 MyGo 源码另跑窗口恢复、弹层、滚动、提示及 UIA 等 77 个顶层测试。临时探针通过独立 APPDATA、Go overlay 和本地测试数据执行，没有作为产品入口保留。

```powershell
go test -count=1 ./...
go vet ./...
go test -race -count=1 ./internal/ui ./internal/library ./internal/downloader ./internal/app ./internal/store
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13 build -skip-installer
```

完整项目命令覆盖表中链接的常驻回归。W1 至 W5 与 R1、R2 的系统消息、界面读取、长稳和图形采样需要另按描述执行，普通 go test 不包含这些操作。
