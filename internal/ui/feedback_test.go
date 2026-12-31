package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
)

func TestCopyFeedbackStaysOnItsButton(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyExpand)())
	tt.Advance(time.Second)
	label := v.tr(keyCopyReport)()
	copied := v.tr(keyCopied)()
	before, ok := tt.Find(label)
	if !ok || before.Y+before.H > testDIP840 {
		t.Fatal(msgMissingReportButton, before)
	}
	click(t, tt, label)
	tt.Advance(testMilliseconds200 * time.Millisecond)
	result, shown := tt.Find(copied)
	after, _ := tt.Find(label)
	if !shown || before != after || result.X < before.X || result.X+result.W > before.X+before.W || result.Y < before.Y || result.Y+result.H > before.Y+before.H {
		t.Fatalf(msgInlineFeedbackLeftItsButton, before, result, after)
	}
	if !strings.Contains(tt.Clipboard(), apiHost) || tt.HasText(v.tr(keyDismiss)()) {
		t.Fatal(msgCopyDidNotWriteTheReportOrOpenedAToast)
	}
	tt.Advance(testMilliseconds900 * time.Millisecond)
	click(t, tt, label)
	tt.Advance(time.Second)
	if !tt.HasText(copied) {
		t.Fatal(msgSecondCopyLostItsFeedbackToTheFirstTimer)
	}
	tt.Advance(time.Second)
	if tt.HasText(copied) {
		t.Fatal(msgCopyLabelDidNotReset)
	}
	click(t, tt, label)
	click(t, tt, v.tr(keyCollapse)())
	tt.Advance(testMilliseconds300 * time.Millisecond)
	click(t, tt, v.tr(keyExpand)())
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if tt.HasText(copied) {
		t.Fatal(msgStaleResultAfterReopening)
	}
}

func TestDiagnosticDisclosureFollowsGrowingContent(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	tt.Frame()
	tt.Advance(time.Second)
	y := func() float32 {
		r, ok := tt.Find(v.tr(keyAdvanced)())
		if !ok {
			t.Fatal(msgMissingDisclosureHeading)
		}
		return r.Y
	}
	start := y()
	click(t, tt, v.tr(keyExpand)())
	tt.Advance(testMilliseconds45 * time.Millisecond)
	opening := y()
	tt.Advance(testMilliseconds300 * time.Millisecond)
	open := y()
	if !(start > opening && opening > open) {
		t.Fatalf(msgOpenMotion, start, opening, open)
	}
	if r, ok := tt.Find(v.tr(keyDiagCheckHost)()); !ok || r.Y+r.H > testDIP840 {
		t.Fatal(msgDetailNotRevealed, r)
	}
	click(t, tt, v.tr(keyCollapse)())
	tt.Advance(testMilliseconds30 * time.Millisecond)
	closing := y()
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if !(open < closing && closing < y()) || tt.HasText(v.tr(keyCopyReport)()) {
		t.Fatal(msgCloseMotion, open, closing, y())
	}
}

func TestTaskFoldAndReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		tt, v := shellFixture(t)
		tt.SetReduceMotion(reduced)
		v.page.Set(pageDownloads)
		v.tasks.Set([]downloader.Task{{ID: oneText, Path: testAOneZip, State: downloader.StateCompleted}, {ID: test2, Path: testATwoZip, State: downloader.StateCompleted}})
		tt.Frame()
		tt.Advance(time.Second)
		y := func() float32 {
			r, ok := tt.Find(testTwoZip)
			if !ok {
				t.Fatal(msgMissingSecondTask)
			}
			return r.Y
		}
		start := y()
		click(t, tt, v.tr(keyTaskDetails)())
		tt.Advance(testMilliseconds35 * time.Millisecond)
		mid := y()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if mid <= start || (mid == y()) != reduced {
			t.Fatal(msgUnexpectedDisclosureProgress, reduced, start, mid, y())
		}
		click(t, tt, v.tr(keyTaskDetails)())
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if y() != start {
			t.Fatal(msgTaskDidNotCollapse)
		}
	}
}

func TestDisclosureKeepsManualIPDraft(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1280, testDIP1100)
	v.openSettings(pageIPs)
	tt.Frame()
	click(t, tt, v.tr(keyIpEdit)())
	r, ok := tt.Find(v.tr(keyUseIpHour)())
	if !ok {
		t.Fatal(msgMissingIPForm)
	}
	tt.ClickAt(ui.Point{X: r.X - testDIP48, Y: r.Y + r.H/testDIP2})
	tt.Type(test1920212)
	tt.Frame()
	click(t, tt, v.tr(keyCollapse)())
	click(t, tt, v.tr(keyIpEdit)())
	tt.ClickAt(ui.Point{X: r.X - testDIP48, Y: r.Y + r.H/testDIP2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != test1920212 {
		t.Fatal(msgDraftLost, got)
	}
}

func TestDigestEditMenuLanguages(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1180, testDIP900)
	tt.SetSystemMenus(true)
	t.Cleanup(func() { tt.SetLocale(emptyString) })
	hash := strings.Repeat(testAb, testDIP32)
	v.tasks.Set([]downloader.Task{{ID: oneText, Path: testDownloadsToolExe, State: downloader.StateCompleted, FinalSHA256: hash}})
	v.page.Set(pageDownloads)
	tt.Frame()
	click(t, tt, v.tr(keyTaskDetails)())
	tt.Advance(time.Second)
	for _, tc := range []struct{ lang, copyText, selectAll string }{
		{languageChinese, text复制, text全选}, {languageEnglish, sampleCopy, sampleSelectAll},
	} {
		v.language.Set(tc.lang)
		tt.SetLocale(tc.lang)
		if err := tt.RightClick(hash); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(tc.selectAll); err != nil {
			t.Fatal(err, tt.Menu())
		}
		if err := tt.RightClick(hash); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(tc.copyText); err != nil {
			t.Fatal(err, tt.Menu())
		}
		if tt.Clipboard() != hash {
			t.Fatal(tc.lang, tt.Clipboard())
		}
	}
}

func TestTaskDetailsAnchorSourceAndActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1180, testDIP900)
	v.page.Set(pageDownloads)
	hash := strings.Repeat(testAb, testDIP32)
	task := downloader.Task{ID: oneText, Path: testDownloadsToolExe, State: downloader.StateCompleted, Source: testGhProxy, FinalSHA256: hash, Resource: downloader.Resource{Owner: testOrg, Repo: testTool, Tag: testV10, DigestSource: sourceOfficialAPI, SHA256: hash}}
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	tt.Advance(time.Second)
	find := func(key string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(v.tr(key)())
		if !ok {
			t.Fatal(key)
		}
		return r
	}
	before, folder := find(keyTaskDetails), find(keyShowFile)
	click(t, tt, v.tr(keyTaskDetails)())
	for _, d := range []time.Duration{testMilliseconds45 * time.Millisecond, time.Second} {
		tt.Advance(d)
		if find(keyTaskDetails) != before || find(keyShowFile) != folder {
			t.Fatal(msgActionsMovedWithTheExpandingPanel)
		}
	}
	for _, label := range []string{v.tr(keyRelayBuiltin)(), v.tr(keyVerified)(), task.Path, task.Resource.Tag, hash} {
		if !tt.HasText(label) {
			t.Fatal(msgMissingTaskInformation, label)
		}
	}
	for key, want := range map[string]string{keyTaskCopyHash: hash, keyTaskCopyPath: task.Path} {
		click(t, tt, v.tr(key)())
		if tt.Clipboard() != want {
			t.Fatal(msgUnexpectedClipboard, tt.Clipboard())
		}
	}
	var dispatched bool
	v.background = func(func()) { dispatched = true }
	click(t, tt, task.Path)
	if !dispatched {
		t.Fatal(msgClickDidNotDispatchReveal)
	}
}

func TestTaskSummaryTogglesDetailsWithoutStealingActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1180, testDIP900)
	v.page.Set(pageDownloads)
	active := downloader.Task{ID: testA, Path: testDownloadsToolZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes4096}}
	done := downloader.Task{ID: testB, Path: testDownloadsToolExe, State: downloader.StateCompleted}
	v.tasks.Set([]downloader.Task{active, done})
	tt.Frame()
	tt.Frame()
	hit := func(label string, offset float32) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal(msgMissingTarget, label)
		}
		p := r.Center()
		p.X += offset
		tt.ClickAt(p)
		tt.Frame()
	}
	assertOpen := func(path string) {
		t.Helper()
		for _, task := range []downloader.Task{active, done} {
			if tt.HasExactText(task.Path) != (path == task.Path) {
				t.Fatalf(msgExpectedExpandedPathQGotV, path, tt.Texts())
			}
		}
	}
	// Blank space before the action buttons is part of the summary.
	hit(v.tr(keyShowFile)(), -testDIP120)
	assertOpen(done.Path)
	revealed := false
	v.background = func(func()) { revealed = true }
	click(t, tt, v.tr(keyShowFile)())
	if !revealed {
		t.Fatal(msgFolderActionDidNotRun)
	}
	assertOpen(done.Path)
	hit(fileToolExe, sampleCount0)
	assertOpen(emptyString)
	hit(testToolZip, sampleCount0)
	assertOpen(active.Path)
	var paused string
	v.pause = func(id string) { paused = id }
	click(t, tt, v.tr(keyPause)())
	if paused != active.ID {
		t.Fatal(msgWrongPauseTarget, paused)
	}
	assertOpen(active.Path)
	hit(fileToolExe, sampleCount0)
	assertOpen(done.Path)
	hit(v.tr(keyShowFile)(), -testDIP120)
	assertOpen(emptyString)
}

func TestTaskProgressPreservesRowInteraction(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1180, testDIP900)
	v.page.Set(pageDownloads)
	task := downloader.Task{ID: oneText, Path: testDownloadsToolZip, State: downloader.StateDownloading, Source: sourceOfficial, Resource: downloader.Resource{Size: sampleBytes4096}}
	update := func() {
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
	}
	update()
	tt.Advance(time.Second)
	details := v.tr(keyTaskDetails)()
	click(t, tt, details)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyTaskCopyPath)())
	if err := tt.Focus(details); err != nil {
		t.Fatal(err)
	}
	task.Transferred, task.BytesPerSecond = testDIP1024, testDIP512
	update()
	task.Committed, task.Transferred, task.PrefixSHA256 = testDIP2048, testDIP2048, testCheckpoint
	update()
	rate := rateText(v.language.Peek(), task)
	if !tt.Focused(details) || !tt.HasText(v.tr(keyCopied)()) || !tt.HasText(test50) || !tt.HasText(transferSize(task)) || !tt.HasExactText(rate) {
		t.Fatalf(msgProgressLostFocusOrFeedbackOrStaleMetrics, tt.Focused(details), tt.Texts())
	}
	task.State, task.Source = downloader.StateVerifying, testGhProxy
	update()
	task.VerifiedBytes = sampleBytes3072
	update()
	if !tt.Focused(details) || !tt.HasText(test75) || !tt.HasText(transferSize(task)) || !tt.HasText(v.taskSource(task.Source)) || tt.HasExactText(rate) {
		t.Fatal(msgVerificationSnapshotNotReflected, tt.Texts())
	}
	task.State, task.FinalSHA256 = downloader.StateCompleted, strings.Repeat(testAb, testDIP32)
	update()
	if _, shown := tt.Find(v.tr(keyShowFile)()); !tt.HasText(task.FinalSHA256) || !shown {
		t.Fatal(msgCompletionNotReflected, tt.Texts())
	}
}

func TestTaskBadgesShareFilenameRow(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageDownloads)
	tt.Resize(testDIP820, testDIP620)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		for _, source := range []string{sourceOfficial, testGhProxy} {
			hash := strings.Repeat(test12, testDIP32)
			task := downloader.Task{ID: oneText, State: downloader.StateCompleted, Path: strings.Repeat(testLongFilename, sampleCount10) + extExe, Source: source, FinalSHA256: hash, Resource: downloader.Resource{Owner: testOrg, Repo: testRepo, SHA256: hash, DigestSource: sourceOfficialAPI}}
			v.tasks.Set([]downloader.Task{task})
			tt.Frame()
			tt.Frame()
			status, ok := tt.Find(v.tr(keyVerified)())
			badge, shown := tt.Find(v.taskSource(task.Source))
			meta, below := tt.Find(testOrgRepo)
			folder, action := tt.Find(v.tr(keyShowFile)())
			if !ok || !shown || !below || !action || badge.Y != status.Y || badge.X < status.X+status.W || badge.X+badge.W > folder.X || meta.Y <= badge.Y {
				t.Fatalf(msgStatusSourceMetaControls, lang, source, status, badge, meta, folder)
			}
		}
	}
}

const (
	fileToolExe                  = "tool.exe"
	msgExpectedExpandedPathQGotV = "expected expanded path %q, got %v"
	msgFolderActionDidNotRun     = "folder action did not run"
	msgMissingTarget             = "missing target"
	msgWrongPauseTarget          = "wrong pause target"
	sampleCopy                   = "Copy"
	sampleSelectAll              = "Select All"
	text全选                       = "全选"
	text复制                       = "复制"
)
