# 88 项交互优化与验证

> 本文保留阶段性结果。31 项部分完成和 16 项未验证条目的最新状态见 [Windows 专项复测](2026-12-15-interaction-windows.md)。

2026-12-14，Windows 11 amd64，Go 1.27.5，MyGo v1.0.0-beta.13。只复核[首轮记录](2026-12-14-interaction-implementation.md)中的 88 个 PARTIAL 编号。对应问题原文、影响、优先级和初始验收步骤见[专项审计](2026-12-14-interaction-audit.md)，任务归并见[实施计划](2026-12-14-interaction-improvement-plan.md)。

## 结论

本轮 **57 项 PASS，31 项 PARTIAL**。按原始优先级统计，P1 为 14 通过、3 部分，P2 为 39 通过、27 部分，P3 为 4 通过、1 部分。无 P0 条目。沿用首轮其他结果，149 项合计 101 PASS、31 PARTIAL、16 UNVERIFIED、1 MISSING。首轮未验证项目与可选相关性排序没有在本轮重新判定。

PASS 表示表中指定路径有本轮证据。PARTIAL 逐项列明仍未覆盖的环境或实现边界。代码链接定位到本轮函数入口，测试链接指向最相关的可重复用例。涉及平台与性能的行同时采用下列实测。优先级沿用审计起点，不代表每一项还有同等级缺陷。

### 关键修复及复测

- **批量整理**　隐藏项从操作范围移出，清除筛选后恢复仍存在的选择。复核发现新建目标期间修改搜索仍可能沿用旧批次，现提交时取原选区与仍可见、仍选中、原分类未变的交集。用带 SQLite 的交错测试确认隐藏应用不移动。完成、退出和移动成功清理临时选择。
- **连续操作**　从键盘整理、全选、批量转入未分类，到搜索无结果，曾因撤销提示覆盖底部按钮而无法点击清除。恢复入口已并入空状态，实点复测六项全部恢复。删除后按 Enter 会打开相邻应用。
- **输入和查找**　原有分词器在连续两个 👩‍💻 中把第二个拆成两段。改用 [uax29 v2.7.0](https://github.com/clipperhouse/uax29/tree/v2.7.0) 的 graphemes 迭代器，界面和存储均按扩展字素簇校验。使用 [go-pinyin v0.21.0](https://github.com/mozillazg/go-pinyin/tree/v0.21.0) 在本地为中文分类生成全拼及首字母，内置分类保留双语别名，多音字不做语境消歧。两项均为纯 Go、MIT，许可进入构建资源。相对首轮可执行文件增加约 1.59 MiB，包含本轮全部改动。
- **异步反馈**　暂停与取消共用任务停止状态，启动按任务排重。直链解析前记录页面切换次数，切走再返回也不会由旧批次强制导航。收藏与跟踪仅使用原有 250 ms 延迟，其他按钮立即标记忙态，120 ms 后显示转圈。首次复核发现的延迟叠加已修复。错误只导出可识别的本地化原因及白名单诊断字段。
- **性能**　超过 64 项的附件列表按可见行构建，保留分组、选择及筛选。各仓库独立持有图标，最后一个使用者离开时取消请求和释放图片。相同应用详情快照跳过重建。没有修改下载检查点、数据库结构、系统网络配置，也没有通过强制 GC 干预采样。

## 验证记录

### 环境与可重复步骤

1. 执行 `go test -count=1 ./...` 和 `go vet ./...`。设置临时 `STITCH_PREVIEW` 生成 230 张 MyGo 测试窗口图片。抽查中英文添加、分类编辑、最小英文下载页、附件和中文深色诊断页。首次并行运行官方构建与测试时，临时 syso 文件在编译期间被构建器清除。改为串行构建后重跑全量检查。竞态测试覆盖 internal/ui、internal/library、internal/app、internal/downloader，末轮 UI 修改后单独再跑 UI。
2. 执行 `go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13 build -skip-installer`。生成未签名 Windows 程序 32,207,872 字节，SHA-256 为 `6c6a79d51f6a68ec735df84e4ad3b600d5f64942878bcd6ddb6df13972abd86d`。未打包安装程序、未发布。
3. 以独立临时配置和空白测试库启动最终程序三次，通过 Win32 消息调整窗口和正常退出。在 144 DPI 下首轮移到 (64, 52)，尺寸 1326 × 942 像素，次轮完全恢复后最大化。第三轮以 3840 × 2088 客户区最大化启动，还原后位置尺寸与首轮一致。三次 SQLite 均读到 my_apps、by_name、-1，缺失分类已回退。
4. 另用 Go overlay 注入 250 张合成卡片及滚动读数，保持原布局、事件分发和滚动实现。最大化后向 MyGoSurface 的 x=3839、y=425 发送按下、拖到 y=780 并松开，偏移由 0 变到 2198.16 DIP，之后多个样本不再变化。直接向父窗口发消息没有产生滚动。此项是 Windows 原生消息测试，未操纵实体鼠标。一次早期探针未继承临时目录变量，误读默认配置，建表因已存在而失败，该轮作废。原库与正式窗口状态文件修改时间均早于该次启动。已移走探针新建的独立窗口状态和日志，后续执行前断言临时目录、配置与测试库路径。
5. 通过临时测试覆盖文件，在 1180 × 840 窗口的六页各做 48 组 Tab、Shift+Tab、Tab，比较往返焦点 ID 和控件名称。依次观察到 29、27、48、48、16、23 个不同目标，288 组中未发现丢焦、往返不一致或焦点名称为空。下载页可访问树读取到 archive-07.zip 与 37%。添加弹窗内 15 次 Tab 未进入后台，Esc 后焦点回到添加按钮。组合输入由 Tester.Compose 模拟，不能证明系统候选窗行为。

### 临时测量与适用范围

在 MyGo 测试器中关闭检查器，1000 条应用记录，每组 101 次丢弃预热，计调用至额外一次 Frame 返回。精确滚动每次 40 DIP，宽度在 830 到 1420 DIP 之间每次变化 10，搜索轮换 mo、mtrx、owner、go，每次先全选再键入。中位数、P95、最大值单位均为毫秒。

|操作|中位数|P95|最大值|
|---|---:|---:|---:|
|精确滚动|低于计时分辨率|1.002|1.547|
|窗口缩放|0.530|1.069|2.043|
|替换查询|1.008|2.367|3.521|

缩放及搜索中记录到的查询、重查和后台派发均为 0。页面刷新后仍看到 Heading012，切换分类后返回 owner30/Motrix，Y 坐标均为 282.098 DIP。此处保留即时本地搜索，不新增输入延迟。数值受时钟粒度和调度影响，不推算实际显示帧率。临时测量在本轮开发期间完成，未逐个补丁重复测量。

同一台机器两个独立测试进程，各开关详情 1800 次。先 600 次相同正文，随后 600 次每次换标题，最后 600 次复用最后一份正文。每次进入和退出分别推进测试时钟 300 ms，每百次采集 runtime.ReadMemStats，外部每 125 ms 采集私有提交与句柄，阶段末写入 heap profile。各运行只取一轮，完成后空闲五秒。单位为 MiB，按 600 / 1200 / 1800 次排列。

|指标|默认测试器|mygo_noinspector|
|---|---|---|
|HeapAlloc|52.6 / 85.6 / 130.8|16.0 / 28.8 / 20.8|
|HeapInuse|54.4 / 88.1 / 133.9|18.9 / 30.5 / 23.8|
|HeapIdle|33.2 / 87.5 / 85.6|20.6 / 9.0 / 15.7|
|HeapReleased|19.1 / 74.4 / 75.3|7.6 / 5.6 / 8.5|
|私有提交|168.8 / 205.1 / 208.1|95.5 / 93.9 / 93.3|
|句柄|290 / 292 / 290|290 / 290 / 290|
|累计 GC|125 / 192 / 236|186 / 363 / 535|

两组各采样点的 goroutine 数均为 2。用 `go tool pprof -top -inuse_space` 看到默认测试器的 MyGo remakeLog.add 从 16.73 增至 32.74、51.20 MiB。检查器关闭后，三份堆采样总量分别为 20.73、24.57 和 19.57 MiB。MyGo ui/tester.go 创建重建记录，ui/remakes.go 记录动态组件重建。HeapAlloc 含尚未回收对象，堆采样、未归还堆页、进程私有提交和 GPU 驻留口径不同。以上对照定位到测试器开销，没有证明正式程序绝无泄漏。

## 逐项结果

### 鼠标、滚动与键盘

|编号|检查项|原优先级|状态|实现与验证边界|源码和回归|
|---|---|---|---|---|---|
|01-01|最大化或全屏右缘滚动|P2|PASS|五档缩放、六页末像素拖动通过。Windows 最大化实窗补测见上文。|[edgeScroll](../internal/ui/layout.go#L55)<br>[TestRightEdgeScrollbarDrag](../internal/ui/layout_test.go#L230)|
|01-03|顶边空隙|P2|PASS|标题顶部三个采样点可拖动，导航点击不拖窗，保留系统按钮区。|[titleBar](../internal/ui/shell.go#L238)<br>[TestDragWindowAboveNavigation](../internal/ui/shell_test.go#L19)|
|01-09|相邻热区不重叠|P2|PASS|整理覆盖层左中右点击只切换一次，任务子操作与摘要互斥。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestGridHitAndEscapeDuringDrag](../internal/ui/interaction_followup_test.go#L111)|
|02-04|五态反馈|P2|PARTIAL|补了悬停、按下与键盘边框。未逐态量测全主题自绘控件的焦点和禁用对比。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestGridHitAndEscapeDuringDrag](../internal/ui/interaction_followup_test.go#L111)|
|02-06|连点去重|P1|PASS|同一任务连续 20 次停止只派发一次，完成后可重试，另一个任务可独立启动。|[claimLaunch](../internal/ui/tasks.go#L20)<br>[TestConcurrentControls](../internal/ui/interaction_followup_test.go#L321)|
|03-03|悬停延迟|P2|PARTIAL|托盘开启等待 300 ms，离开宽限 140 ms，容许抖动。MyGo 子菜单仍采用框架开启时机，缺真实鼠标斜移实测。|[previewVisible](../internal/ui/tray_preview.go#L103)<br>[TestTrayJitterAndResetBounds](../internal/ui/interaction_followup_test.go#L200)|
|03-13|快捷提示和方向键|P1|PASS|分类菜单声明 F2，批量移动按钮提示平台组合键。键盘打开、方向键、Esc 返回整理模式通过。|[toolbar](../internal/ui/categories.go#L508)<br>[TestGridPageAndMoveShortcut](../internal/ui/interaction_followup_test.go#L417)|
|04-03|放置资格|P2|PASS|同类、智能视图和忙态降亮，合法目标高亮。相同归属不写库，混合选择仅移动需变更的项。|[navItem](../internal/ui/category_navigation.go#L185)<br>[TestCategoryDragApp](../internal/ui/categories_test.go#L415)|
|05-02|三种滚动输入|P2|PARTIAL|滚轮、精确与惯性滚动事件、末像素拖动均走过。缺实体触控板手势。|[edgeScroll](../internal/ui/layout.go#L55)<br>[TestDialogScrollOwnership](../internal/ui/interaction_followup_test.go#L265)|
|05-03|滚动流畅性|P2|PARTIAL|千条样本已测滚动耗时。缺显卡合成帧及触控板连续呈现数据。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestNavigationAnimationKeepsLongListLayout](../internal/ui/motion_test.go#L149)|
|05-05|滚动归属|P2|PASS|弹层处理精确滚动和惯性输入，关闭后背景卡片坐标不变，随后列表可滚动。|[appTabs](../internal/ui/library.go#L1262)<br>[TestDialogScrollOwnership](../internal/ui/interaction_followup_test.go#L265)|
|05-06|虚拟化|P2|PASS|附件超过 64 项按需挂载，500 项末项可搜索和勾选。千条任务及应用也有长列表验证。|[releaseAssets](../internal/ui/assets.go#L141)<br>[TestLargeReleaseVirtualSearch](../internal/ui/interaction_followup_test.go#L220)|
|05-07|返回位置|P1|PASS|版本页返回保位，应用跨页保存筛选，多选及滚动状态在当前会话内保留。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestReleaseActionsAndNavigationPreserveScroll](../internal/ui/shell_test.go#L241)|
|05-08|独立位置|P1|PASS|分类交替滚动后返回同一仓库和纵坐标。同版更新日志正文不变时保持当前段落。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestLibraryViewOffset](../internal/ui/interaction_test.go#L360)|
|05-12|翻页键|P1|PASS|复用网格原生翻页，自定义 Shift 加翻页键按可视行数扩选，Home 定位首项。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestGridPageAndMoveShortcut](../internal/ui/interaction_followup_test.go#L417)|
|05-13|自动滚动停止|P2|PASS|80 分类拖到边缘滚动，Esc 后再推进一秒，首个挂载分类稳定，无写操作。|[bindCardDrag](../internal/ui/category_navigation.go#L134)<br>[TestGridHitAndEscapeDuringDrag](../internal/ui/interaction_followup_test.go#L111)|
|06-04|Tab 顺序|P1|PARTIAL|六页各抽样 48 次正反向切换通过。复杂弹层组合及所有设置子页未遍历。|[render](../internal/ui/shell.go#L131)<br>[TestLibraryCommands](../internal/ui/interaction_test.go#L315)|
|06-05|焦点可见|P2|PARTIAL|整理层使用键盘专用边框，菜单按钮获焦可见。尚缺全控件焦点环强度测量。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestButtonTransitionContrast](../internal/ui/motion_test.go#L31)|
|06-13|关闭回焦|P2|PASS|弹层源条目已移除时回到网格，Enter 打开原位相邻应用。分类删除后相邻行也有断言。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestGridDeletionKeyboardTarget](../internal/ui/interaction_followup_test.go#L90)|
|06-15|异步焦点|P2|PASS|查询提交时记录导航代次，直链解析与入队沿用原值。离开再返回也不会由旧批次强制切页。|[view](../internal/ui/desktop.go#L118)<br>[TestNavigationDuringQueue](../internal/ui/interaction_followup_test.go#L187)|
|06-17|快捷适配|P1|PARTIAL|查找、全选、批移使用 ui.Cmd，改名区分平台。缺 macOS 和 Linux 实键复核。|[toolbar](../internal/ui/categories.go#L508)<br>[TestLibraryCommands](../internal/ui/interaction_test.go#L315)|

### 输入、搜索和上下文

|编号|检查项|原优先级|状态|实现与验证边界|源码和回归|
|---|---|---|---|---|---|
|07-01|组合回车|P2|PARTIAL|合成预编辑回车未误提交，正式提交后才校验。测试器拦截组合态按键，尚缺真实 IME。|[addAppDialog](../internal/ui/library.go#L394)<br>[TestComposeAndDraftSelection](../internal/ui/interaction_followup_test.go#L472)|
|07-02|选词隔离|P2|PARTIAL|搜索和新建预编辑没有提前过滤或保存。未验证系统候选选择期间的全部快捷键。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestComposeAndDraftSelection](../internal/ui/interaction_followup_test.go#L472)|
|07-06|异步保留光标|P1|PASS|重开后选区复制为原来的末字符。分类重命名草稿保留修改后的图标和颜色。|[addAppDialog](../internal/ui/library.go#L394)<br>[TestComposeAndDraftSelection](../internal/ui/interaction_followup_test.go#L472)|
|07-08|Unicode 与长文本|P2|PASS|组合表情逐字退格仅留下前缀 a，超限错误、修正及保存另见 TestCategoryGraphemesAndErrorLayout。|[editor](../internal/ui/categories.go#L270)<br>[TestKeyboardMoveAndEmpty](../internal/ui/interaction_followup_test.go#L23)|
|07-09|长度口径|P2|PASS|界面、持久化共用扩展字素簇上限。重音、旗帜、家庭表情及汉字均验证 32 与 33 边界。|[CategoryNameTooLong](../internal/library/categories.go#L22)<br>[TestNameLengthByGrapheme](../internal/library/search_test.go#L8)|
|08-02|部分及模糊匹配|P3|PASS|支持跨字段多词命中、仓库名短缩写和连续部分匹配，限制最短词和最大跳距。|[matchesSearch](../internal/library/library.go#L228)<br>[TestAbbreviationScope](../internal/library/search_test.go#L16)|
|08-03|拼音与首字母|P3|PASS|自定义中文分类可全拼和首字母查找，保留预置分类别名。多音字首读音限制见上文。|[categoryTerms](../internal/ui/library.go#L487)<br>[TestUserCategorySearch](../internal/ui/interaction_followup_test.go#L458)|
|08-07|匹配提示|P2|PASS|分类别名命中时显示分类原名，长描述命中时截取上下文，名称及语言保留原字段。|[cardDescription](../internal/ui/library.go#L943)<br>[TestUserCategorySearch](../internal/ui/interaction_followup_test.go#L458)|
|08-08|防抖成本|P2|PASS|分类别名随分类数据计算，键入只在本地过滤。千条样本测得查询任务为零，保留即时响应。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestUserCategorySearch](../internal/ui/interaction_followup_test.go#L458)|
|08-10|清空恢复|P1|PASS|清空搜索恢复仍存在的选择，筛选期间隐藏项不进入拖动或移动批次。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestSelectionAcrossFiltersAndPages](../internal/ui/interaction_followup_test.go#L383)|
|09-01|连续处理|P1|PARTIAL|置顶刷新时保持首个可见仓库，删除相邻项接续。显式收藏改变排序，无法保证每个按钮位置不变。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestLibraryViewOffset](../internal/ui/interaction_test.go#L360)|
|09-09|删除焦点|P2|PASS|删除应用后在原索引或末项接续，删除分类后焦点转至相邻分类。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestGridDeletionKeyboardTarget](../internal/ui/interaction_followup_test.go#L90)|
|10-01|尺寸位置|P2|PASS|最终可执行文件连续三次冷启动，普通、最大化与还原的尺寸位置均有系统回读。|[mainWindowOptions](../internal/ui/window.go#L16)<br>[TestWorkspaceRestoration](../internal/ui/interaction_test.go#L460)|
|10-04|返回选择和滚动|P1|PASS|切走暂停整理，回来恢复，剔除已删除应用，Esc 清空临时选区。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestSelectionAcrossFiltersAndPages](../internal/ui/interaction_followup_test.go#L383)|
|10-06|初始目录|P3|PASS|选择器依次尝试有效已选目录、应用默认子目录、系统下载目录。失效路径不创建目录。|[pickerDirectory](../internal/ui/settings.go#L656)<br>[TestDirectoryPickerFallback](../internal/ui/interaction_followup_test.go#L295)|
|10-11|布局重置|P3|PASS|复位使用当前显示器工作区中心，缩小到可用尺寸且遵守窗口下限。已测负坐标和副屏矩形。|[resetBounds](../internal/ui/window.go#L182)<br>[TestTrayJitterAndResetBounds](../internal/ui/interaction_followup_test.go#L200)|
|11-05|错误位置|P2|PASS|仓库地址下固定提示行，分类名旁也保留错误行。错误出现前后操作坐标稳定。|[addAppDialog](../internal/ui/library.go#L394)<br>[TestAddAppErrorKeepsLayout](../internal/ui/release_test.go#L200)|
|12-05|开关状态|P1|PASS|外点和 Esc 可恢复草稿，明确取消重置，关闭中止请求。明确取消后重开只含新输入。|[addAppDialog](../internal/ui/library.go#L394)<br>[TestKeyboardMoveAndEmpty](../internal/ui/interaction_followup_test.go#L23)|
|12-08|平台按钮顺序|P2|PARTIAL|自绘弹窗按平台排序，危险操作默认保留。Windows 已抽查，其他平台原生对话框未实测。|[dialogActions](../internal/ui/window.go#L172)<br>[TestCancelPreservesProgress](../internal/ui/interaction_test.go#L20)|
|12-09|小窗与高分屏|P2|PARTIAL|最小窗口、不同逻辑尺寸和五档缩放有覆盖。缺混合 DPI 换屏下的弹层验证。|[readingDialog](../internal/ui/layout.go#L77)<br>[TestReadingDialogsResizeInPlace](../internal/ui/library_test.go#L502)|
|12-11|释放资源|P2|PARTIAL|最后使用者离开清理图标与请求，等待计时器跟随作用域。未枚举所有系统弹层原生句柄。|[watchArt](../internal/ui/library.go#L309)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|

### 恢复、异步与反馈

|编号|检查项|原优先级|状态|实现与验证边界|源码和回归|
|---|---|---|---|---|---|
|13-01|即时撤销|P2|PASS|收藏及移动均支持短时撤销，后续操作使旧撤销失效，撤销结果回读数据库。|[pinUndo](../internal/ui/library.go#L1413)<br>[TestPinUndo](../internal/ui/interaction_test.go#L509)|
|13-02|删除移动收藏|P2|PARTIAL|批量归类事务回退，收藏可反向操作。移除应用和非空分类仍需确认，不自动重建历史。|[move](../internal/ui/categories.go#L463)<br>[TestCategoryMoveAndUndo](../internal/ui/categories_test.go#L326)|
|13-06|部分成功|P2|PASS|两项成功、一项重复、一项失败分别统计，失败重试不重复已加入的任务。|[EnqueueBatch](../internal/downloader/destination.go#L59)<br>[TestSelectionReservationsAndIdentity](../internal/downloader/destination_test.go#L12)|
|13-12|错误可行动|P2|PARTIAL|增加超时、断流、权限、证书、DNS、资源变化及清理失败建议。无法判别的历史错误仍给通用路径。|[taskError](../internal/ui/tasks.go#L637)<br>[TestDiagnosticExportAndRecovery](../internal/ui/interaction_followup_test.go#L348)|
|13-13|错误详情复制|P2|PASS|下载详情复制路径、版本和安全原因，诊断摘要附可用阶段耗时。诊断导出另有白名单测试。|[diagnosticSummaryText](../internal/ui/diagnostics.go#L64)<br>[TestTaskDetailCopySafeFields](../internal/ui/interaction_followup_test.go#L73)|
|13-14|敏感内容|P2|PARTIAL|已验证未知 URL、签名、证书签发者及 IP 不进入指定导出。未全审系统对话框及历史日志。|[errorText](../internal/ui/toast.go#L83)<br>[TestDiagnosticExportAndRecovery](../internal/ui/interaction_followup_test.go#L348)|
|14-01|耗时任务|P2|PARTIAL|附件、任务和应用按可见范围构建，目录检查在后台。超大发行资源排名和搜索仍为同步计算。|[releaseAssets](../internal/ui/assets.go#L141)<br>[TestLargeReleaseVirtualSearch](../internal/ui/interaction_followup_test.go#L220)|
|14-07|忙时可用性|P2|PASS|版本查询与网络设置独立，双查询被拦截，网络忙时仍能提交查询。|[beginQuery](../internal/ui/release.go#L65)<br>[TestConcurrentControls](../internal/ui/interaction_followup_test.go#L321)|
|14-08|请求去重|P1|PASS|按任务区分启动和停止，对重复请求短路。批量与单项共用入口，失败后解锁。|[stopTask](../internal/ui/tasks.go#L27)<br>[TestConcurrentControls](../internal/ui/interaction_followup_test.go#L321)|
|14-10|请求生命周期|P1|PASS|批次保留发起导航代次，直链也在解析前记录。离页后继续入队，有结果提示，旧操作不跳回下载页。|[view](../internal/ui/desktop.go#L118)<br>[TestNavigationDuringQueue](../internal/ui/interaction_followup_test.go#L187)|
|14-11|闪烁|P2|PARTIAL|普通按钮立即声明忙态，延迟 120 ms 替换图形，收藏只延迟一次 250 ms。未核对所有短任务逐帧像素。|[renderProgress](../internal/ui/motion.go#L304)<br>[TestAppDetailToggleFeedback](../internal/ui/library_test.go#L269)|
|14-12|后台刷新范围|P2|PASS|图标按仓库更新，相关卡片未变不再重建详情。进度局部绘制和同版阅读位置有回归。|[watchArt](../internal/ui/library.go#L309)<br>[TestProgressOnlyRepaintsBar](../internal/ui/motion_test.go#L224)|
|15-01|反馈一致|P2|PARTIAL|整理选中、悬停、按压及焦点可辨。尚未按主题穷举所有组合状态。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestTaskFoldAndReducedMotion](../internal/ui/feedback_test.go#L90)|
|15-02|等宽|P2|PARTIAL|传输字节、速率及分类数量使用等宽字体。中英混排的状态徽章和部分汇总仍使用正文字体。|[taskMetadata](../internal/ui/tasks.go#L708)<br>[TestRateTickKeepsProgressIndependent](../internal/ui/download_controls_test.go#L13)|
|15-04|长文查看|P2|PASS|长错误允许换行、选择和复制，版本及历史文本可选，路径保留中间省略及完整提示。|[taskDetails](../internal/ui/tasks.go#L577)<br>[TestTaskDetailCopySafeFields](../internal/ui/interaction_followup_test.go#L73)|
|15-06|响应时延|P2|PARTIAL|测试器已记录输入到 Frame 返回的分位数，未实测系统输入到显示器呈现的全过程。|[applicationGrid](../internal/ui/library.go#L515)<br>[TestNavigationAnimationKeepsLongListLayout](../internal/ui/motion_test.go#L149)|
|15-07|连续触发|P2|PASS|计数变化可重定向，重复提交不会叠加操作，托盘移出再进入复用已打开预览。|[movingPill](../internal/ui/motion.go#L120)<br>[TestTaskFiltersRetargetWhileCountsChange](../internal/ui/shell_test.go#L344)|
|15-09|减少动态|P2|PARTIAL|启用测试器减动偏好后不依赖动画完成才能操作，未实机切换操作系统偏好。|[details](../internal/ui/library.go#L1178)<br>[TestTaskFoldAndReducedMotion](../internal/ui/feedback_test.go#L90)|
|15-10|装饰密度|P2|PARTIAL|提示靠近对应输入，收紧表单间距。抽查中英、深浅、宽窄页面，未逐张复核所有主题组合。|[addAppDialog](../internal/ui/library.go#L394)<br>[TestStitchScreens](../internal/ui/screens_test.go#L94)|
|15-11|信息层次|P2|PASS|任务标题、状态、来源与操作分区，窄窗文字截断时保留固定操作区。抽查英文最小窗口。|[taskRow](../internal/ui/tasks.go#L449)<br>[TestTaskBadgesShareFilenameRow](../internal/ui/feedback_test.go#L319)|
|15-13|警示色|P2|PASS|常态取消使用中性文字，悬停及确认才强调危险，确认展示对象和代价，安全按钮获焦。|[taskRow](../internal/ui/tasks.go#L449)<br>[TestCancelPreservesProgress](../internal/ui/interaction_test.go#L20)|

### 布局、可访问性、效率和资源

|编号|检查项|原优先级|状态|实现与验证边界|源码和回归|
|---|---|---|---|---|---|
|16-05|高频可达|P2|PASS|820、1180、1440 DIP 中英文主操作保留，窄窗分类切浮层。最小窗口抽查见上文。|[pageHeader](../internal/ui/shell.go#L304)<br>[TestPageActionStaysInPlace](../internal/ui/layout_test.go#L12)|
|16-07|文本与操作|P2|PASS|分类更多预留 28 DIP，长名截断保留提示，任务取消及详情入口固定。另测分类长名称及缩放。|[navItem](../internal/ui/category_navigation.go#L185)<br>[TestStableCategoryGeometry](../internal/ui/interaction_test.go#L349)|
|16-09|常见缩放|P2|PASS|六页各覆盖 100%、125%、150%、175%、200% 的末像素。系统层另测 150%。|[edgeScroll](../internal/ui/layout.go#L55)<br>[TestRightEdgeScrollbarDrag](../internal/ui/layout_test.go#L230)|
|16-13|缩放计算|P2|PASS|1000 应用连续缩放采样未派发后台或重查工作，列数随可用空间变化。耗时见上文。|[layoutFor](../internal/ui/layout.go#L21)<br>[TestResponsiveLayout](../internal/ui/layout_test.go#L51)|
|17-01|非颜色线索|P2|PASS|检测环配数值和结果文字，任务有图标及文字，整理有勾选，非法归类目标降亮。|[taskAppearance](../internal/ui/tasks.go#L44)<br>[TestCheckRingSeparatesFailedAndPending](../internal/ui/overview_test.go#L11)|
|17-02|对比度|P2|PARTIAL|按钮过渡和卡片标题已有对比采样，未涵盖任意自选图标颜色和系统高对比模式。|[cardSelection](../internal/ui/categories.go#L610)<br>[TestButtonTransitionContrast](../internal/ui/motion_test.go#L31)|
|17-04|键盘闭环|P1|PASS|键盘从进入整理、全选到打开移动菜单、选择未分类并提交，逐条回读 SQLite。另测 F2 与范围扩缩。|[toolbar](../internal/ui/categories.go#L508)<br>[TestKeyboardMoveAndEmpty](../internal/ui/interaction_followup_test.go#L23)|
|17-05|复制业务信息|P2|PASS|从实际任务详情按钮复制文件路径、版本和安全原因，逐项比对测试剪贴板。|[taskDetails](../internal/ui/tasks.go#L577)<br>[TestTaskDetailCopySafeFields](../internal/ui/interaction_followup_test.go#L73)|
|17-06|提示独立性|P2|PASS|取消常驻文字，保留及确认动作和取消影响可直接阅读，取消无需悬停找含义。|[taskRow](../internal/ui/tasks.go#L449)<br>[TestCancelPreservesProgress](../internal/ui/interaction_test.go#L20)|
|17-08|系统偏好|P2|PARTIAL|沿用系统主题和减动偏好。未接入系统大字及完整高对比适配，未用读屏软件验证。|[details](../internal/ui/library.go#L1178)<br>[TestWindowsInterfaceFont](../internal/ui/font_windows_test.go#L10)|
|17-11|控件语义|P2|PARTIAL|测试可访问树读到文件名和 37% 进度，移除整理装饰层重复语义，未验证三平台读屏映射。|[taskBar](../internal/ui/tasks.go#L818)<br>[TestProgressTransitionsRespectSnapshots](../internal/ui/motion_test.go#L190)|
|18-05|规则理解|P2|PASS|暂停使用继续，普通失败使用重试，不支持断点时仅提示从头下载。批量操作遵守相同资格。|[taskRow](../internal/ui/tasks.go#L449)<br>[TestFailedActionsFollowReason](../internal/ui/interaction_test.go#L264)|
|18-07|下一步|P2|PASS|批量移动后立即搜空结果，撤销提示曾挡住底部按钮。将应用与下载恢复按钮放在空态说明旁，实点恢复六项。|[emptyStateWithAction](../internal/ui/shell.go#L378)<br>[TestKeyboardMoveAndEmpty](../internal/ui/interaction_followup_test.go#L23)|
|18-10|命名一致|P2|PASS|附件、任务列表和批量失败均使用重试语义，已暂停和不可续传的动作各有区分。|[taskRow](../internal/ui/tasks.go#L449)<br>[TestFailedActionsFollowReason](../internal/ui/interaction_test.go#L264)|
|19-02|非必要重建|P1|PASS|相同卡片快照减少重建，正文按内容更新，重复检查不改变已读位置和同版附件选择。|[details](../internal/ui/library.go#L1178)<br>[TestNotesKeepPositionWhenChecked](../internal/ui/interaction_test.go#L76)|
|19-03|销毁清理|P2|PARTIAL|图标最后一个使用者离开时取消请求并清空位图。未逐个计量系统监听释放。|[watchArt](../internal/ui/library.go#L309)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|19-04|计时器生命周期|P2|PARTIAL|退出时停止托盘轮询，等待计时器随作用域清理。未做系统托盘长时间休眠唤醒。|[watchTray](../internal/ui/tray_preview.go#L64)<br>[TestTrayJitterAndResetBounds](../internal/ui/interaction_followup_test.go#L200)|
|19-05|重复开关增长|P2|PARTIAL|1800 次开关在关闭检查器的对照中没有观察到单调增长。原生 GPU 和长期驻留待测。|[details](../internal/ui/library.go#L1178)<br>[TestNotesKeepPositionWhenChecked](../internal/ui/interaction_test.go#L76)|
|19-06|资源管理|P2|PASS|150 张卡片只为挂载项持有图片，切页清空图像和租用计数，Markdown 同文、异文分别采样。|[watchArt](../internal/ui/library.go#L309)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|19-08|高频开销|P2|PASS|拖动开始预计算原分类，进入各目标不再扫描整批，滚动和拖动均有事件回归。|[bindCardDrag](../internal/ui/category_navigation.go#L134)<br>[TestGridHitAndEscapeDuringDrag](../internal/ui/interaction_followup_test.go#L111)|
|19-10|更新粒度|P2|PASS|单仓库信号取代克隆整张图集，过期请求不再覆盖手选图标。任务进度另有局部重绘回归。|[putArt](../internal/ui/library.go#L157)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|19-12|内存归因|P2|PARTIAL|堆采样定位到 MyGo 测试器重建日志，关闭检查器复测见上文。尚不能排除原生显存或长时引用残留。|[details](../internal/ui/library.go#L1178)<br>[TestArtLeaseCleanup](../internal/ui/interaction_test.go#L525)|
|B-01|仓库识别与添加|P1|PASS|仓库子路径解析、误关草稿选区、明确取消、错误行和重启后读取均有对应回归。|[addAppDialog](../internal/ui/library.go#L394)<br>[TestParseRepositoryPages](../internal/github/github_test.go#L37)|
|B-07|下载目录|P3|PARTIAL|有效目录优先，失效时使用系统下载路径，失败保留原偏好。未在原生文件面板完整执行选择和取消。|[chooseDirectory](../internal/ui/settings.go#L679)<br>[TestDirectoryPickerFallback](../internal/ui/interaction_followup_test.go#L295)|
|B-10|错误解决路径|P2|PASS|诊断摘要包含固定主机、结果、可用的阶段用时和安全恢复建议，拒绝未知主机。|[diagnosticSummaryText](../internal/ui/diagnostics.go#L64)<br>[TestDiagnosticExportAndRecovery](../internal/ui/interaction_followup_test.go#L348)|


## 尚需验证与改进

- 键盘与连续操作优先复测 06-04、06-17、09-01。覆盖各设置子页及二级浮层的焦点顺序，在 macOS、Linux 上走完键盘整理，连续收藏时记录按钮和滚动锚点。
- 设备相关项应使用真实中文输入法、实体触控板、不同 DPI 显示器、原生文件选择器、系统托盘和屏幕阅读器。验收关注预编辑不误提交、候选框跟随、滚动不穿透、目录取消不保存、焦点名称和值可读。
- 视觉及资源项需补系统减动、高对比和大字的对照，以及连续使用两小时的 GPU、进程句柄、保留引用与显示帧采样。优先对比相同 GC 阶段。保留用户主题与排序，不自动调整收藏排序或引入强制内存释放。
- 旧任务若只有不可分类的错误文本，继续返回通用建议。后续新增结构化错误须保持旧记录可读，逐项验证可复制信息不含签名、凭据和完整请求地址。
