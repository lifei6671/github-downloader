package ui

import (
	"fmt"
	"math"
	"net/http"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
)

// Sample just the glyphs and their background, excluding icons and badges.
// Channel range tolerates font smoothing without depending on exact pixels.
func assertTextContrast(t *testing.T, tt *ui.Tester, label string, r ui.Rect) {
	t.Helper()
	img := tt.Image()
	lo, hi := testDIP255, sampleCount0
	for j := int(r.Y); j < int(r.Y+r.H); j++ {
		for i := int(r.X); i < int(r.X+r.W); i++ {
			g := int(img.RGBAAt(i, j).G)
			lo, hi = min(lo, g), max(hi, g)
		}
	}
	if hi-lo < wantCount65 {
		t.Fatalf(msgSFadedDuringTransitionContrastD, label, hi-lo)
	}
}

func TestButtonTransitionContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.Resize(testDIP1440, testDIP1080)
		populateSamples(v)
		settle := func() { tt.Frame(); tt.Advance(time.Second) }
		// Track the first few characters as the pointer leaves or an
		// adjacent control takes the selection.
		check := func(label string, inset float32, leave func()) {
			t.Helper()
			r, ok := tt.Find(label)
			if !ok {
				t.Fatal(label)
			}
			text := ui.Rect{X: r.X + inset, Y: r.Center().Y - testDIP8, W: testDIP44, H: testDIP16}
			tt.MoveTo(r.Center())
			for range sampleCount8 {
				assertTextContrast(t, tt, label, text)
				tt.Frame()
			}
			leave()
			for range sampleCount8 {
				assertTextContrast(t, tt, label, text)
				tt.Frame()
			}
		}
		v.page.Set(pageOverview)
		settle()
		for _, key := range []string{keyRoutePreferred, keyRouteDirect, keyDiagRelays} {
			check(v.tr(key)(), testDIP22, func() { tt.MoveTo(ui.Point{X: testDIP2, Y: testDIP2}) })
		}
		v.openSettings(keyAppearance)
		settle()
		check(v.tr(keyAppearance)(), testDIP34, func() {
			if err := tt.Click(v.tr(keyNetwork)()); err != nil {
				t.Fatal(err)
			}
		})
		v.page.Set(pageDiagnostics)
		settle()
		for _, key := range []string{keyDiagQuery, keyDiagRefresh, keyDiagRetry} {
			label := v.tr(key)()
			r, ok := tt.Find(label)
			if !ok {
				t.Fatal(label)
			}
			tt.Press(r.Center(), primaryPointerButton)
			tt.Advance(testMilliseconds200 * time.Millisecond)
			assertTextContrast(t, tt, label, ui.Rect{X: r.X + testDIP10, Y: r.Center().Y - testDIP8, W: r.W - testDIP20, H: testDIP16})
			tt.Release(ui.Point{X: testDIP2, Y: testDIP2})
		}
		click(t, tt, v.tr(keyDiagnosticApi)())
		settle()
		check(apiHost, sampleCount12, func() {
			if err := tt.Click(githubHost); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAppDetailsFlight(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		tt, v := shellFixture(t)
		tt.SetReduceMotion(reduced)
		v.cards.Set(sampleCards(cardCount6))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		// The panel carries its own icon. The source remains stationary.
		icon := func() float32 {
			r, ok := tt.Find(testMotrix[:sampleCount1])
			if !ok {
				t.Fatal(msgMissingAppIcon)
			}
			return r.Center().X
		}
		start := icon()
		click(t, tt, testOwner0Motrix)
		opening := icon()
		button, ok := tt.Find(wantDismiss)
		if !ok {
			t.Fatal(msgMissingCloseAction)
		}
		tt.Advance(testMilliseconds250 * time.Millisecond)
		final, _ := tt.Find(wantDismiss)
		if reduced && button != final || !reduced && button.W >= final.W {
			t.Fatal(msgUnexpectedDialogScale, reduced, button, final)
		}
		end := icon()
		if start <= end || reduced && opening != end || !reduced && !(end < opening && opening < start) {
			t.Fatal(msgOpening, reduced, start, opening, end)
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		// Once dismissed, input and accessibility immediately target
		// the stationary grid even while the panel exits above it.
		if icon() != start {
			t.Fatal(msgCardIconMovedDuringDismissal)
		}
		tt.Advance(testMilliseconds250 * time.Millisecond)
		if icon() != start {
			t.Fatal(msgClosing, reduced, end, icon())
		}
		if !tt.Focused(testOwner0Motrix) || v.inspecting.Peek() != (appInspection{}) {
			t.Fatal(msgLostFocusOnReturn, tt.Texts())
		}

		click(t, tt, testOwner0Motrix)
		click(t, tt, wantDismiss)
		click(t, tt, testOwner1LocalSend)
		tt.Advance(time.Second)
		if v.inspecting.Peek() != (appInspection{id: sampleID2}) || !tt.HasText(wantHistory) {
			t.Fatal(msgSecondCardDidNotTakeOver)
		}
	}
}

func TestAddFormReveal(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		tt, v := categoryFixture(t, false)
		tt.SetReduceMotion(reduced)
		tt.Advance(time.Second)
		add, _ := tt.Find(v.tr(keyAddApp)())
		cell, _ := tt.Find(testMotrix)
		background := tt.Image()
		click(t, tt, v.tr(keyAddApp)())
		field, ok := tt.Find(v.tr(keyRepoInput)())
		if !ok || !tt.Focused(v.tr(keyRepoInput)()) {
			t.Fatal(msgAddressMustTakeInputFromTheFirst)
		}
		// Compare the painted area to the empty header. The controls have
		// final layout bounds even while the clip still hides part of them.
		visible := func() int {
			t.Helper()
			if r, _ := tt.Find(testMotrix); r != cell {
				t.Fatal(msgFormTransitionMovedTheCards, cell, r)
			}
			img := tt.Image()
			n := firstIndex
			for y := int(field.Y); y < int(field.Y+field.H); y++ {
				for x := int(field.X); x < int(add.X)-testDIP8; x++ {
					if img.RGBAAt(x, y) != background.RGBAAt(x, y) {
						n++
					}
				}
			}
			return n
		}
		opening := visible()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		full := visible()
		click(t, tt, v.tr(keyCancel)())
		closing := visible()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		closed := visible()
		// Leave room for the caret and the neighboring button's shadow.
		margin := full / testDIP20
		partial := func(n int) bool { return n > margin && n < full-margin }
		if full == wantCount0 || closed > margin || (reduced && (opening < full-margin || closing > margin)) ||
			(!reduced && (!partial(opening) || !partial(closing))) {
			t.Fatal(msgUnexpectedReveal, reduced, opening, full, closing, closed)
		}
	}
}

func TestAddFormInterrupted(t *testing.T) {
	tt, v := categoryFixture(t, true)
	tt.Resize(testDIP820, testDIP640)
	tt.SetReduceMotion(false)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type(sampleOwnerPrefix)
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyAddApp)())
	tt.Type(testRepo)
	tt.Resize(testDIP1280, testDIP800)
	tt.Advance(testMilliseconds300 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !tt.Focused(v.tr(keyRepoInput)()) || tt.Clipboard() != sampleOwnerRepo {
		t.Fatal(msgInterruptedTransitionLostFocusOrEdits, tt.Clipboard())
	}
	tt.ClickAt(ui.Point{X: testDIP8, Y: testDIP400})
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if v.categories.adding.Peek() || tt.HasText(v.tr(keyRepoInput)()) {
		t.Fatal(msgReopenedFormFailedToDismiss)
	}
}

func TestOrganizeMotion(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyOrganizeApps)())
	box := func(index int) ui.Rect {
		t.Helper()
		repo := v.cards.Peek()[index].Repo
		r, ok := tt.Find(repo)
		if !ok {
			t.Fatal(repo)
		}
		return r
	}
	// The fixture starts with reduced motion. Use the repository labels as
	// the reference, without depending on a particular angle or frame rate.
	still := box(sampleCount0)
	other := box(sampleCount1)
	check := func(firstMoves, secondMoves bool) {
		t.Helper()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		first, second := box(sampleCount0), box(sampleCount1)
		before := tt.Stats()
		var moved, otherMoved bool
		for range sampleCount14 {
			tt.Frame()
			moved = moved || first != box(sampleCount0)
			otherMoved = otherMoved || second != box(sampleCount1)
		}
		if moved != firstMoves || otherMoved != secondMoves ||
			!firstMoves && first != still || !secondMoves && second != other {
			t.Fatalf(msgMotionTTWantTTBounds, moved, otherMoved, firstMoves, secondMoves, first, second, still, other)
		}
		if after := tt.Stats(); after.Made != before.Made || after.Arranged != before.Arranged {
			t.Fatal(msgOrganizingShouldOnlyRepaint, before, after)
		}
	}
	check(false, false)
	tt.SetReduceMotion(false)
	check(true, true)
	to := categoryPoint(t, tt, sampleTools)
	tt.Press(categoryPoint(t, tt, testNeovim), primaryPointerButton)
	tt.MoveTo(to)
	tt.Frame()
	if !v.categories.dragging.Peek() {
		t.Fatal(msgCouldNotStartADragOnA)
	}
	check(false, false)
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Release(to)
	tt.Frame()
	check(true, true)
	pressCard(t, tt, testMotrix)
	check(false, true)
	tt.SetWindowActive(false)
	check(false, false)
	tt.SetWindowActive(true)
	check(false, true)
	tt.SetReduceMotion(true)
	check(false, false)
	tt.SetReduceMotion(false)
	check(false, true)
	click(t, tt, v.tr(keyFinishOrganizing)())
	tt.Advance(time.Second)
	before := tt.Stats()
	tt.Frame()
	if v.categories.organizing.Peek() || tt.Stats().Painted != before.Painted {
		t.Fatal(msgCardAnimationContinuedAfterFinishing)
	}
}

func TestOrganizeMotionKeepsTextOnPixelGrid(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyOrganizeApps)())
	repo := v.cards.Peek()[firstIndex].Repo
	bounds := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find(repo)
		if !ok {
			t.Fatal(repo)
		}
		return r
	}
	target := fmt.Sprintf(v.tr(keySelectApp)(), testMotrix)
	hitArea := func() ui.Rect {
		t.Helper()
		// The moving caption and the fixed button share a label.
		if n, ok := tt.AccessByRole(ui.RoleButton, target); ok {
			return n.Bounds
		}
		t.Fatal(target)
		return ui.Rect{}
	}
	for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, sampleCount2} {
		tt.SetReduceMotion(true)
		tt.SetScale(scale)
		tt.Frame()
		rest, hit := bounds(), hitArea()
		tt.SetReduceMotion(false)
		tt.Advance(testMilliseconds150 * time.Millisecond)
		var up, down bool
		for range sampleCount26 {
			tt.Frame()
			r := bounds()
			dy := float64((r.Y - rest.Y) * scale)
			if math.Abs(dy-math.Round(dy)) > testDIPp001 || math.Abs(dy) > testDIP1p001 || r.X != rest.X ||
				math.Abs(float64(r.W-rest.W)) > testRatiop001 || math.Abs(float64(r.H-rest.H)) > testRatiop001 || hitArea() != hit {
				t.Fatalf(msgScaleGTextMovedByGPx, scale, dy, rest, r, hit, hitArea())
			}
			up, down = up || dy < -testRatiop5, down || dy > testRatiop5
		}
		if !up || !down {
			t.Fatalf(msgScaleGMissingVerticalMotion, scale)
		}
	}
}

func TestNavigationAnimationKeepsLongListLayout(t *testing.T) {
	tt, v := shellFixture(t)
	v.language.Set(languageEnglish)
	v.cards.Set(sampleCards(cardCount300))
	v.page.Set(pageLibrary)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(pageSettings)())
	tt.Advance(testMilliseconds40 * time.Millisecond)
	click(t, tt, v.tr(pageLibrary)())
	tt.Frame()
	before := tt.Stats()
	for range sampleCount8 {
		tt.Frame()
	}
	after := tt.Stats()
	if v.page.Peek() != pageLibrary || !tt.HasText(testMotrix) || after.Made != before.Made || after.Arranged != before.Arranged || after.Painted == before.Painted {
		t.Fatal(msgTabAnimationShouldOnlyRepaint, before, after)
	}
}

func TestRecentDownloadsReuseRows(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	tasks := make([]downloader.Task, testDIP100)
	for i := range tasks {
		tasks[i] = downloader.Task{ID: fmt.Sprint(i), Path: fmt.Sprintf(testItem, i), State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes1000}}
	}
	v.tasks.Set(tasks)
	tt.Frame()
	tt.Advance(time.Second)
	before := tt.Stats()
	next := append([]downloader.Task(nil), tasks...)
	next[firstIndex].Transferred = testDIP680
	v.tasks.Set(next)
	tt.Frame()
	if tt.Stats().Made != before.Made || !tt.HasText(v.taskLabel(next[firstIndex])) {
		t.Fatal(msgProgressRecreatedRowsOrLeftAStale, before, tt.Stats(), v.taskLabel(next[firstIndex]))
	}
}

func TestProgressTransitionsRespectSnapshots(t *testing.T) {
	task := downloader.Task{ID: oneText, Generation: sampleRevision1, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes100}, Transferred: testDIP10}
	current := ui.NewSignal(task)
	var progress *ui.Animated
	tt := ui.NewTester(func() { progress = displayedProgress(current.Get) }, testDIP320, testDIP80)
	defer tt.Close()
	update := func(want float32) {
		t.Helper()
		current.Set(task)
		tt.Frame()
		if got := progress.Peek(); got != want {
			t.Fatal(task.State, got, want)
		}
	}
	update(sampleCount10)
	task.Transferred = testDIP70
	current.Set(task)
	tt.Advance(testMilliseconds50 * time.Millisecond)
	if p := progress.Peek(); p <= wantCount10 || p >= wantCount70 {
		t.Fatal(msgMissingIntermediateProgress, p)
	}
	task.Transferred = sampleCount20
	update(sampleCount20)
	task.Transferred, task.Generation = sampleRevision50, sampleCount2
	update(testDIP50)
	task.State, task.Committed = downloader.StatePaused, testDIP60
	update(testDIP60)
	task.State, task.VerifiedBytes = downloader.StateVerifying, sampleCount5
	update(sampleCount5)
	tt.SetReduceMotion(true)
	task.VerifiedBytes = sampleBytes90
	update(testDIP90)
}

func TestProgressOnlyRepaintsBar(t *testing.T) {
	task := downloader.Task{ID: oneText, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes100}}
	current := ui.NewSignal(task)
	tt := ui.NewTester(func() { taskBar(current.Get) }, testDIP320, testDIP80)
	defer tt.Close()
	tt.Frame()
	task.Transferred = testDIP70
	current.Set(task)
	tt.Frame()
	before := tt.Stats()
	tt.Advance(testMilliseconds90 * time.Millisecond)
	after := tt.Stats()
	if after.Painted <= before.Painted || before.Made != after.Made || before.Arranged != after.Arranged {
		t.Fatal(msgExpectedPaintWithoutChangingLayout, before, after)
	}
}

func TestActionProgressBelongsToInitiatingButton(t *testing.T) {
	tt, v := shellFixture(t)
	var jobs []func()
	v.background = func(fn func()) { jobs = append(jobs, fn) }
	v.post = func(fn func()) { fn() }
	v.check = func(host string) { v.work(func() {}); v.work(func() {}) }
	v.page.Set(pageOverview)
	tt.Frame()
	before, _ := tt.Find(v.tr(keyCheckAll)())
	click(t, tt, v.tr(keyCheckAll)())
	isWaiting := func() bool {
		r, ok := tt.Find(v.tr(keyWaitingIo)())
		return ok && r.X >= before.X && r.X+r.W <= before.X+before.W && r.Y >= before.Y && r.Y+r.H <= before.Y+before.H
	}
	if len(jobs) != wantCount2 || !isWaiting() {
		t.Fatal(msgMissingInButtonProgress, len(jobs), before)
	}
	click(t, tt, v.tr(keyCheckAll)())
	if len(jobs) != wantCount2 {
		t.Fatal(msgDuplicateDispatch)
	}
	jobs[firstIndex]()
	tt.Frame()
	if !isWaiting() {
		t.Fatal(msgClearedWhileAnotherJobWasInProgress)
	}
	jobs[secondIndex]()
	tt.Frame()
	if isWaiting() {
		t.Fatal(msgProgressDidNotEnd)
	}
}
func TestDiagnosticsSelectHostAndClear(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1280, testDIP900)
	tt.SetReduceMotion(true)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	tt.Frame()
	click(t, tt, v.tr(keyDiagnosticApi)())
	if !tt.HasText(test192022) || !tt.HasText(v.tr(keyDiagnosticTls)()) {
		t.Fatal(msgMissingSelectedServiceDetail)
	}
	click(t, tt, githubHost)
	if !tt.HasText(test192021) {
		t.Fatal(msgDetailSelectionDidNotChange)
	}
	click(t, tt, v.tr(keyClearResults)())
	if !tt.HasText(v.tr(keyDiagnosticIdle)()) || tt.HasText(test192021) {
		t.Fatal(msgStaleDetailAfterClear)
	}
}

func TestDiagnosticBatchAndMissingBaseline(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1280, testDIP1080)
	v.page.Set(pageDiagnostics)
	targets := diagnosticTargets()
	if len(targets) != wantCount5 || targets[fifthIndex] != network.ArchiveHost || len(network.DiagnosticHosts()) != wantCount4 {
		t.Fatal(targets)
	}
	v.checking.Set(true)
	tt.Frame()
	if tt.HasText(v.tr(keyNotChecked)()) {
		t.Fatal(msgArchiveWasLeftIdleDuringTheBatch)
	}
	v.checking.Set(false)
	v.checks.Set([]network.Check{
		{Host: githubHost, Error: codeDeadline},
		{Host: apiHost, Route: sourceOfficialMapping, Status: http.StatusOK},
		{Host: releaseAssetsHost, Route: sourceSystemDNS, Status: http.StatusNotFound},
		{Host: objectsHost, Route: sourceOfficialMapping, Status: http.StatusOK, Duration: time.Millisecond, Baseline: &network.Check{Status: http.StatusOK, Duration: testMilliseconds2 * time.Millisecond}},
		{Host: network.ArchiveHost, Route: sourceSystemDNS, Status: http.StatusFound, Duration: time.Millisecond},
	})
	tt.Frame()
	for _, k := range []string{keyDiagExpired, keyDiagApiOnce, keyDiagSameRoute} {
		if !tt.HasText(v.tr(k)()) {
			t.Fatal(k, tt.Texts())
		}
	}
	if tt.HasText(v.tr(keyNotChecked)()) || comparison(v.checks.Peek()).value != test50 {
		t.Fatal(tt.Texts())
	}
}
func TestCenteredSlidingTabs(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageRelease)
	for _, bar := range []ui.TitleBar{{Height: testDIP36, Right: testDIP144}, {Height: testDIP36, Left: testDIP92}, {Height: testDIP64, Left: testDIP78}} {
		tt.SetTitleBar(bar)
		for _, lang := range []string{languageChinese, languageEnglish} {
			v.language.Set(lang)
			if opts := mainWindowOptions(lang, false, false); opts.Title != app.ProductName {
				t.Fatal(lang, opts.Title)
			}
			for _, width := range []float32{testDIP820, testDIP1000, testDIP1180, testDIP1280, testDIP1440, testDIP1920, testDIP2560} {
				tt.Resize(width, testDIP840)
				tt.Frame()
				left, l := tt.Find(v.tr(pageLibrary)())
				right, r := tt.Find(v.tr(pageSettings)())
				if title, shown := tt.Find(v.tr(keyTitle)()); shown && (title.X < bar.Left || title.X+title.W >= left.X) {
					t.Errorf(msgBrandOverlapsWindowControlsOrNavigationS, lang, width, bar, title, left)
				}
				brand, shown := tt.Find(v.tr(keyProductDescription)())
				if shown != (lang == languageChinese && tt.HasExactText(app.ProductName)) || shown && (brand.X < bar.Left || brand.X+brand.W >= left.X) {
					t.Errorf(msgBrandOverlapsWindowControlsOrNavigationS, lang, width, bar, brand, left)
				}
				if offset := (left.X + right.X + right.W - width) / testDIP2; !l || !r || offset < -unitStep || offset > testDIP1 {
					t.Errorf(msgControlsNavigationOffset, lang, width, bar, offset)
				}
			}
		}
	}
}

func TestLatencyThresholds(t *testing.T) {
	for _, p := range []latencyPalette{latencyInk, nightLatencyInk, latencyFill} {
		for _, sample := range []struct {
			d     time.Duration
			color s.Color
		}{
			{sampleCount0, p.unknown}, {testMilliseconds250 * time.Millisecond, p.fast}, {testMilliseconds250*time.Millisecond + unitStep, p.moderate},
			{testMilliseconds400 * time.Millisecond, p.moderate}, {testMilliseconds400*time.Millisecond + unitStep, p.slow},
		} {
			if p.color(sample.d, false) != sample.color || p.color(sample.d, true) != p.failed {
				t.Errorf(msgIncorrectLatencyColorFor, sample.d)
			}
		}
	}
}

func TestCDNStatusInDiagnostics(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1280, testDIP1180)
	v.page.Set(pageDiagnostics)
	c := network.Check{Host: objectsHost, Status: http.StatusNotFound, Duration: testMilliseconds320 * time.Millisecond}
	v.checks.Set([]network.Check{c})
	tt.Frame()
	if !tt.HasText(v.tr(keyDiagnosticReachable)()) || tt.HasText(v.tr(keyDiagnosticReachable)()+test404) || checkColor(c) != latencyInk.moderate {
		t.Fatal(msgExpectedReachableCDNWithoutAMissingFileWarning)
	}
	click(t, tt, v.tr(keyDiagnosticObjects)())
	if !tt.HasText(textHTTP404 + v.tr(keyLocalCdn)()) {
		t.Fatal(msgLostTheRawHTTPResultInAdvancedDetails)
	}
	c.Host = githubHost
	if passed(c) || checkColor(c) != latencyInk.failed {
		t.Fatal(msgNonCDN404TreatedAsAnAvailableCDN)
	}
}

func TestVerifiedTUNAndCDNResponses(t *testing.T) {
	c := network.Check{Host: githubHost, SyntheticDNS: true, Status: http.StatusOK, Duration: time.Second}
	if !passed(c) {
		t.Fatal(msgVerifiedResponseViaTUNRejected)
	}
	c.Status = http.StatusNotFound
	if passed(c) {
		t.Fatal(msgOrdinary404CountedAsReachable)
	}
	c.Host = releaseAssetsHost
	if !passed(c) {
		t.Fatal(msgCDNRootResponseNotRecognized)
	}
	c.Error = keyFailed
	if passed(c) {
		t.Fatal(msgFailedResponseCountedAsReachable)
	}
}

const (
	msgAddressMustTakeInputFromTheFirst         = "address must take input from the first frame"
	msgArchiveWasLeftIdleDuringTheBatch         = "archive was left idle during the batch"
	msgBrandOverlapsWindowControlsOrNavigationS = "brand overlaps window controls or navigation: %s width=%v bar=%v title=%v first tab=%v"
	msgCardAnimationContinuedAfterFinishing     = "card animation continued after finishing"
	msgCardIconMovedDuringDismissal             = "card icon moved during dismissal"
	msgClosing                                  = "closing"
	msgCouldNotStartADragOnA                    = "could not start a drag on a moving card"
	msgExpectedPaintWithoutChangingLayout       = "expected paint without changing layout"
	msgFormTransitionMovedTheCards              = "form transition moved the cards"
	msgInterruptedTransitionLostFocusOrEdits    = "interrupted transition lost focus or edits"
	msgLostFocusOnReturn                        = "lost focus on return"
	msgMissingAppIcon                           = "missing app icon"
	msgMissingCloseAction                       = "missing close action"
	msgMissingIntermediateProgress              = "missing intermediate progress"
	msgMotionTTWantTTBounds                     = "motion %t/%t, want %t/%t, bounds %v %v vs %v %v"
	msgOpening                                  = "opening"
	msgOrganizingShouldOnlyRepaint              = "organizing should only repaint"
	msgProgressRecreatedRowsOrLeftAStale        = "progress recreated rows or left a stale label"
	msgReopenedFormFailedToDismiss              = "reopened form failed to dismiss"
	msgSFadedDuringTransitionContrastD          = "%s faded during transition: contrast %d"
	msgScaleGMissingVerticalMotion              = "scale %g: missing vertical motion"
	msgScaleGTextMovedByGPx                     = "scale %g: text moved by %g px, %v -> %v, hit %v -> %v"
	msgSecondCardDidNotTakeOver                 = "second card did not take over"
	msgTabAnimationShouldOnlyRepaint            = "tab animation should only repaint"
	msgUnexpectedDialogScale                    = "unexpected dialog scale"
	msgUnexpectedReveal                         = "unexpected reveal"
	sampleOwnerRepo                             = "owner/repo"
	sampleRevision50                            = 50
)
