package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

func shellFixture(t *testing.T) (*ui.Tester, *desktopShell) {
	t.Helper()
	return shellWithTheme(t, false)
}

func TestDragWindowAboveNavigation(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetTitleBar(ui.TitleBar{Height: testDIP36, Right: testDIP144})
	for _, size := range []ui.Size{{Width: testDIP820, Height: testDIP600}, {Width: testDIP1440, Height: testDIP900}} {
		tt.Resize(size.Width, size.Height)
		tt.Frame()
		tt.Frame()
		drags := tt.WindowDrags()
		for _, x := range []float32{testDIP60, size.Width / testDIP2, size.Width - testDIP180} {
			tt.ClickAt(ui.Point{X: x, Y: testDIP2})
		}
		if tt.WindowDrags() != drags+sampleCount3 {
			t.Fatalf(msgTopPaddingDidNotDragAt, size, tt.WindowDrags()-drags)
		}
		click(t, tt, v.tr(pageSettings)())
		if tt.WindowDrags() != drags+sampleCount3 || v.page.Peek() != pageSettings {
			t.Fatal(msgNavigationCapturedByTitleBar)
		}
	}
}

func TestStitchNavigationAndWindowControls(t *testing.T) {
	tt, v := shellFixture(t)
	v.language.Set(languageEnglish)
	for _, bar := range []ui.TitleBar{{Height: testDIP36, Right: testDIP144}, {Height: testDIP36, Left: testDIP92}, {Height: testDIP64, Left: testDIP78}} {
		tt.Resize(testDIP820, testDIP600)
		if bar.Height == testDIP64 {
			// Extra title bar space must stay below the macOS controls.
			tt.Resize(testDIP820, testDIP900)
		}
		tt.SetTitleBar(bar)
		v.page.Set(pageRelease)
		tt.Frame()
		if tt.HasText(wantIpDatabase2) || tt.HasText(testFallback) {
			t.Fatal(msgSettingsCategoriesEscapedTheirPage)
		}
		if tt.HasExactText(v.tr(pageOverview)()) {
			t.Fatal(pageOverview, tt.Texts())
		}
		x := bar.Left
		for _, key := range []string{pageLibrary, pageMarket, pageRelease, pageDownloads, pageDiagnostics, pageSettings} {
			label := v.tr(key)()
			rect, ok := tt.Find(label)
			if !ok || rect.Y > testDIP60 || rect.X < x || rect.X+rect.W > testDIP820-bar.Right {
				t.Fatalf(msgMisplacedWith, label, bar, rect)
			}
			if bar.Height == testDIP64 && (rect.Y+rect.H/testDIP2 < wantCount30 || rect.Y+rect.H/testDIP2 > wantCount34) {
				t.Fatalf(msgNavigationQNotCenteredOnTrafficLights, label, rect)
			}
			click(t, tt, label)
			if v.page.Peek() != key {
				t.Fatal(msgNavigationFailed, key)
			}
			x = rect.X + rect.W
		}
		click(t, tt, wantIpDatabase2)
		if v.page.Peek() != pageSettings || v.settingsTab.Peek() != pageIPs {
			t.Fatal(msgIPTableMustBeInsideSettings)
		}
	}
}

func TestSettingsChoicesAndRouteSummary(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1280, testDIP1060)
	click(t, tt, wantSettings)
	click(t, tt, wantThemeDark)
	if v.prefs.Peek().Theme != keyThemeDark {
		t.Fatal(msgThemeWasNotSaved)
	}
	click(t, tt, wantLanguageName)
	trailingCheck(t, tt, ui.RoleListItem, wantLanguageName)
	menuPreview(t, tt, sampleLanguageOptions)
	click(t, tt, wantLanguageName2)
	if v.language.Peek() != languageEnglish || v.prefs.Peek().Language != languageEnglish {
		t.Fatal(msgLanguageWasNotSaved)
	}
	click(t, tt, wantLanguageName2)
	trailingCheck(t, tt, ui.RoleListItem, wantLanguageName2)
	click(t, tt, wantLanguageName)
	v.fallback.Set(true)
	v.moveRoute(network.ThirdParty, sampleCount0)
	tt.Frame()
	click(t, tt, wantNetworkShortcut)
	if v.settingsTab.Peek() != keyNetwork || !tt.HasText(testIPDNS) {
		t.Fatal(msgNetworkSummaryIgnoredTheConfiguredOrder)
	}
	period := v.periodText(v.prefs.Peek().RefreshMinutes)
	click(t, tt, period)
	trailingCheck(t, tt, ui.RoleListItem, period)
	menuPreview(t, tt, sampleMappingOptions)
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	click(t, tt, wantFallbackToggle)
	if v.fallback.Peek() || !tt.HasText(testIPDNS2) {
		t.Fatal(msgDisabledRouteStillActive)
	}
	click(t, tt, wantShowSettings)
	tt.Advance(testMilliseconds300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(wantRefresh) {
		t.Fatal(msgRefreshMissingFromAdvancedSettings)
	}
	click(t, tt, wantHideSettings)
	click(t, tt, wantManageRoutes)
	if v.settingsTab.Peek() != pageChannels {
		t.Fatal(msgMissingChannelShortcut)
	}
	click(t, tt, wantAppearance)
	click(t, tt, wantDownloadsShortcut)
	if v.settingsTab.Peek() != keyDownloadPrefs {
		t.Fatal(msgMissingDownloadShortcut)
	}
}
func TestTaskSearchAndExpandedDetailsSurviveUpdates(t *testing.T) {
	tt, v := shellFixture(t)
	tasks := []downloader.Task{{ID: testA, Path: testDownloadsAppZip, State: downloader.StateDownloading}, {ID: testB, Path: testToolZip, State: downloader.StateDownloading}}
	v.tasks.Set(tasks)
	click(t, tt, wantDownloads)
	click(t, tt, wantSearchTasks)
	tt.Type(testAPP)
	tt.Frame()
	if tt.HasText(testToolZip) || !tt.HasText(testAppZip) {
		t.Fatal(msgFilenameFilterFailed)
	}
	for _, wh := range windowSizes {
		tt.Resize(float32(wh[firstIndex]), float32(wh[secondIndex]))
		tt.Frame()
		if !tt.Focused(wantSearchTasks) || tt.HasText(testToolZip) || !tt.HasText(testAppZip) {
			t.Fatalf(msgTaskFilterOrFocusLostAt, wh)
		}
	}
	click(t, tt, wantTaskDetails)
	tt.Resize(testDIP820, testDIP600)
	tasks[firstIndex].Transferred = testDIP4096
	v.tasks.Set(tasks)
	tt.Frame()
	if !tt.HasText(tasks[firstIndex].Path) {
		t.Fatal(msgProgressUpdateCollapsedTaskDetails)
	}
	click(t, tt, wantNewDownload)
	if v.page.Peek() != pageRelease {
		t.Fatal(msgNewDownloadDidNotOpenQuery)
	}
}

func shellWithTheme(t testing.TB, night bool) (*ui.Tester, *desktopShell) {
	t.Helper()
	var v *desktopShell
	tt := ui.NewTester(func() { v = renderFixture(night) }, testDIP1180, testDIP840)
	t.Cleanup(tt.Close)
	return tt, v
}
func renderFixture(night bool) *desktopShell {
	return renderFixtureAt(night, pageRelease)
}

func TestLibraryStartup(t *testing.T) {
	start := restoreWorkspace(app.Defaults(), nil)
	var v *desktopShell
	tt := ui.NewTester(func() { v = renderFixtureAt(false, start.Page) }, testDIP1180, testDIP840)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.Checked(v.tr(pageLibrary)()) || !tt.HasExactText(v.tr(keyAddApp)()) {
		t.Fatal(tt.Texts())
	}
}

func renderFixtureAt(night bool, page string) *desktopShell {
	light, dark := themes()
	if night {
		ui.Current().SetTheme(dark)
	} else {
		ui.Current().SetTheme(light)
	}
	v := &desktopShell{
		language: ui.NewSignal(languageChinese), page: ui.NewSignal(page), input: ui.NewSignal(testJqlangJq),
		status: ui.NewSignal(keyReady), busy: ui.NewSignal(false),
		release: ui.NewSignalFunc(github.Release{}, nil), tasks: ui.NewSignalFunc([]downloader.Task{}, nil),
		light: light, dark: dark, query: func(string) {}, requery: func() {}, refresh: func(func(string)) {}, download: func(downloader.Resource, string) {},
		resume: func(string) {}, pause: func(string) {}, cancel: func(string) {},
	}
	v.clock = ui.NewSignal(time.Now())
	v.hosts = ui.NewSignalFunc(network.HostsSnapshot{}, nil)
	v.observations = ui.NewSignalFunc([]network.Observation{}, nil)
	v.checks = ui.NewSignalFunc([]network.Check{}, nil)
	v.checking = ui.NewSignal(false)
	v.mapping = ui.NewSignal(true)
	v.proxy = ui.NewSignal(app.ProxySettings{})
	v.proxyUnavailable = ui.NewSignal(false)
	v.fallback = ui.NewSignal(false)
	v.setFallback = func(bool) {}
	v.openPolicy = func(string) {}
	v.relays = ui.NewSignalFunc([]network.RelayStatus{}, nil)
	v.probing = ui.NewSignal(emptyString)
	v.probeRelay = func(string) {}
	v.check = func(string) {}
	v.setMapping = func(bool) {}
	v.render()
	return v
}

func click(t testing.TB, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestNavigationKeepsInputAndFiltersLiveTasks(t *testing.T) {
	tt, v := shellFixture(t)
	v.tasks.Set([]downloader.Task{
		{ID: testA, State: downloader.StateDownloading, Path: testActiveZip, Resource: downloader.Resource{Size: sampleBytes100}},
		{ID: testB, State: downloader.StateFailed, Path: testFailedZip},
		{ID: testC, State: downloader.StateCompleted, Path: testCompleteZip},
		{ID: testD, State: downloader.StatePaused, Path: testPausedZip},
	})
	tt.Frame()
	click(t, tt, wantDownloads)
	if !tt.HasText(testActiveZip) || !tt.HasText(testPausedZip) || !tt.HasText(testCompleteZip) {
		t.Fatal(msgAllDownloadsOmittedATask)
	}
	click(t, tt, wantActive)
	if !tt.HasText(testActiveZip) || tt.HasText(testFailedZip) || tt.HasText(testPausedZip) {
		t.Fatal(msgActiveFilterDidNotIsolateRunningWork)
	}
	click(t, tt, wantCompleted)
	if !tt.HasText(testCompleteZip) || tt.HasText(testActiveZip) {
		t.Fatal(msgCompletedPageInheritedActiveFilter)
	}
	click(t, tt, wantSettings)
	if tt.HasText(testCompleteZip) {
		t.Fatal(msgHiddenTaskPageRemainedExposed)
	}
	click(t, tt, wantIpApi)
	if v.input.Peek() != testJqlangJq {
		t.Fatal(msgNavigationLostQueryInput)
	}
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	click(t, tt, wantDownloads)
	if !tt.HasText(testCompleteZip) || tt.HasText(testActiveZip) {
		t.Fatal(msgWindowResizeResetTheTaskFilter)
	}
	click(t, tt, wantFailed)
	v.tasks.Set([]downloader.Task{{ID: testB, State: downloader.StateCompleted, Path: testFailedZip}})
	tt.Frame()
	if tt.HasText(testFailedZip) {
		t.Fatal(msgTaskCompletionDidNotUpdateFilteredList)
	}
}

func (v *desktopShell) showTestRelease(r github.Release) {
	input := r.Owner + pathSlash + r.Repo
	v.input.Set(input)
	v.publishRelease(input, r)
	v.projects.exactOpen.Set(true)
}

func TestReleaseActionsAndTabsPreserveScroll(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	assets := make([]github.Asset, testDIP40)
	for i := range assets {
		assets[i] = github.Asset{ID: int64(i + indexStep), Name: fmt.Sprintf(testAssetZip, i), URL: fmt.Sprintf(urlGithubComORReleasesDownloadV1AssetZip, i), Size: sampleBytes1234}
	}
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV1, Body: testFixes2, Assets: assets})
	var got downloader.Resource
	var name string
	v.download = func(r downloader.Resource, n string) { got = r; name = n }
	tt.Frame()
	// Scope by the file row's first download button, not by screen coordinates.
	click(t, tt, wantDownload)
	if got.AssetID != sampleID1 || got.URL != assets[firstIndex].URL || name != assets[firstIndex].Name {
		t.Fatalf(msgWrongDownloadResource, got, name)
	}
	r, _ := tt.Find(testAsset00Zip)
	tt.Scroll(ui.Point{X: r.X + testDIP10, Y: r.Y + testDIP10}, testDIP0, testDIP400)
	tt.Frame()
	before, ok := tt.Find(testAsset10Zip)
	if !ok {
		t.Fatal(msgMissingScrolledAsset)
	}
	for _, wh := range windowSizes {
		tt.Resize(float32(wh[firstIndex]), float32(wh[secondIndex]))
		tt.Frame()
	}
	tt.Resize(testDIP1180, testDIP840)
	tt.Frame()
	click(t, tt, wantReleaseNotes)
	click(t, tt, wantReleaseAssets)
	after, ok := tt.Find(testAsset10Zip)
	if !ok || before.Y != after.Y {
		t.Fatalf(msgNavigationResetReleaseScrollPosition, before, after)
	}
}

func TestWebAssetsWithUnknownIDsStaySeparate(t *testing.T) {
	tt, v := shellFixture(t)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV1, Provider: sourceOfficialWeb, Assets: []github.Asset{
		{Name: testAZip, URL: urlGithubComABReleasesDownloadV1AZip, Size: -unitStep, Digest: fixtureWebAssetsWithUnknownIDsStaySeparate},
		{Name: testBZip, URL: urlGithubComABReleasesDownloadV1BZip, Size: -unitStep},
	}})
	var source string
	v.download = func(r downloader.Resource, _ string) { source = r.DigestSource }
	tt.Frame()
	if !tt.HasText(testAZip) || !tt.HasText(testBZip) || !tt.HasText(wantOfficialWeb) {
		t.Fatal(msgWebAssetsWithZeroIDsCollided)
	}
	click(t, tt, wantDownload)
	if source != sourceOfficialWeb {
		t.Fatal(msgOfficialDigestProvenanceLost)
	}
}

func TestDownloadTabCountsUpdateBelowSummary(t *testing.T) {
	tt, v := shellFixture(t)
	states := []string{downloader.StateDownloading, downloader.StateQueued, downloader.StateVerifying, downloader.StateFailed, downloader.StateFailed, downloader.StateCompleted, downloader.StatePaused}
	tasks := make([]downloader.Task, len(states))
	for i, state := range states {
		tasks[i] = downloader.Task{ID: fmt.Sprint(i), Path: fmt.Sprintf(testAssetZip2, i), State: state}
	}
	v.tasks.Set(tasks)
	click(t, tt, wantDownloads)
	for _, count := range []string{test72, test2, oneText} {
		if !tt.HasText(count) {
			t.Fatal(msgMissingLiveCount, count)
		}
	}
	title, ok := tt.Find(wantTaskSummary)
	tab, shown := tt.Find(wantAll)
	if !ok || !shown || tab.Y <= title.Y+title.H {
		t.Fatal(msgFiltersMustFollowTheSummary, title, tab)
	}
	click(t, tt, wantWaiting)
	if !tt.HasText(testAsset1Zip) || !tt.HasText(testAsset6Zip) || tt.HasText(testAsset0Zip) {
		t.Fatal(msgWaitingFilter)
	}
	click(t, tt, wantActive)
	tasks[firstIndex].State = downloader.StateCompleted
	tasks[secondIndex].State = downloader.StateCompleted
	tasks[thirdIndex].State = downloader.StateFailed
	v.tasks.Set(tasks)
	tt.Frame()
	if !tt.HasText(zeroText) || !tt.HasText(test72) {
		t.Fatal(msgTaskUpdateDidNotRefreshCounts)
	}
	// Header controls remain separate in English at the smallest supported size.
	tt.Resize(testDIP820, testDIP600)
	v.language.Set(languageEnglish)
	tt.Frame()
	v.checking.Set(true)
	tt.Frame()
	first, _ := tt.Find(wantAll2)
	tt.Scroll(ui.Point{X: first.X + testDIP5, Y: first.Y + testDIP15}, testDIP500, testDIP0)
	tt.Frame()
	last, ok := tt.Find(downloader.StateCompleted)
	search, searchOK := tt.Find(wantSearchTasks2)
	if !ok || !searchOK || last.X+last.W > search.X || search.X+search.W > testDIP820 {
		t.Fatal(msgHeaderOverlapsAtMinimumSize, last, search)
	}
}

func TestTaskFiltersRetargetWhileCountsChange(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP820, testDIP600)
	v.page.Set(pageDownloads)
	tasks := []downloader.Task{{ID: testA, Path: testActiveZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes100}, Transferred: testDIP68},
		{ID: testB, Path: testUnknownZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: -unitStep}},
		{ID: testC, Path: testPausedZip, State: downloader.StatePaused, Resource: downloader.Resource{Size: sampleBytes100}, Committed: sampleBytes43}}
	v.tasks.Set(tasks)
	tt.Frame()
	click(t, tt, wantActive)
	tt.Advance(testMilliseconds45 * time.Millisecond)
	if !tt.HasText(test68) || tt.HasText(test0) {
		t.Fatal(msgIncorrectTransferPercentage)
	}
	click(t, tt, wantWaiting)
	for i := firstIndex; i < wantCount10; i++ {
		id := fmt.Sprintf(testItem, i)
		tasks = append(tasks, downloader.Task{ID: id, Path: id, State: downloader.StateQueued})
	}
	v.tasks.Set(tasks)
	tt.Advance(testMilliseconds300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(test43) || !tt.HasText(test11) || tt.HasText(testActiveZip) {
		t.Fatal(msgCountUpdateChangedSelectedFilter)
	}
	click(t, tt, wantAll)
	if !tt.HasText(testActiveZip) {
		t.Fatal(msgCouldNotLeaveUpdatedFilter)
	}
}

func TestTaskListNewestFirstAcrossStates(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1280, testDIP900)
	now := time.Now()
	tasks := []downloader.Task{
		{ID: testA, Path: testOldZip, CreatedAt: now.Add(-time.Hour), State: downloader.StateDownloading},
		{ID: testZ, Path: testNewZip, CreatedAt: now, State: downloader.StateCompleted},
		{ID: testB, Path: testMiddleZip, CreatedAt: now.Add(-time.Minute), State: downloader.StatePaused},
	}
	v.tasks.Set(tasks)
	click(t, tt, wantDownloads)
	check := func(names ...string) {
		t.Helper()
		var y float32
		for _, name := range names {
			rect, ok := tt.Find(name)
			if !ok || rect.Y <= y {
				t.Fatalf(msgExpectedNewestFirstGotAtAfter, names, name, rect, y)
			}
			y = rect.Y
		}
	}
	check(testNewZip, testMiddleZip, testOldZip)
	tasks[thirdIndex].State = downloader.StateDownloading
	v.tasks.Set(tasks)
	tt.Frame()
	check(testNewZip, testMiddleZip, testOldZip)
	click(t, tt, wantActive)
	check(testMiddleZip, testOldZip)
	click(t, tt, wantSearchTasks)
	tt.Type(extZip)
	tt.Frame()
	check(testMiddleZip, testOldZip)
}

const (
	msgNavigationQNotCenteredOnTrafficLights = "navigation %q not centered on traffic lights: %v"
	sampleLanguageOptions                    = "language-options"
	sampleMappingOptions                     = "mapping-options"
)
