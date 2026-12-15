package ui

import (
	"fmt"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
)

// Sample just the glyphs and their background, excluding icons and badges.
// Channel range tolerates font smoothing without depending on exact pixels.
func assertTextContrast(t *testing.T, tt *ui.Tester, label string, r ui.Rect) {
	t.Helper()
	img := tt.Image()
	lo, hi := 255, 0
	for j := int(r.Y); j < int(r.Y+r.H); j++ {
		for i := int(r.X); i < int(r.X+r.W); i++ {
			g := int(img.RGBAAt(i, j).G)
			lo, hi = min(lo, g), max(hi, g)
		}
	}
	if hi-lo < 65 {
		t.Fatalf("%s faded during transition: contrast %d", label, hi-lo)
	}
}

func TestButtonTransitionContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.Resize(1440, 1080)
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
			text := ui.Rect{X: r.X + inset, Y: r.Center().Y - 8, W: 44, H: 16}
			tt.MoveTo(r.Center())
			for range 8 {
				assertTextContrast(t, tt, label, text)
				tt.Frame()
			}
			leave()
			for range 8 {
				assertTextContrast(t, tt, label, text)
				tt.Frame()
			}
		}
		v.page.Set(pageOverview)
		settle()
		for _, key := range []string{keyRoutePreferred, keyRouteDirect, keyDiagRelays} {
			check(v.tr(key)(), 22, func() { tt.MoveTo(ui.Point{X: 2, Y: 2}) })
		}
		v.openSettings(keyAppearance)
		settle()
		check(v.tr(keyAppearance)(), 34, func() {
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
			tt.Press(r.Center(), 0)
			tt.Advance(200 * time.Millisecond)
			assertTextContrast(t, tt, label, ui.Rect{X: r.X + 10, Y: r.Center().Y - 8, W: r.W - 20, H: 16})
			tt.Release(ui.Point{X: 2, Y: 2})
		}
		click(t, tt, v.tr(keyDiagnosticApi)())
		settle()
		check(apiHost, 12, func() {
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
		v.cards.Set(sampleCards(6))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		// The panel carries its own icon. The source remains stationary.
		icon := func() float32 {
			r, ok := tt.Find(testMotrix[:1])
			if !ok {
				t.Fatal("missing app icon")
			}
			return r.Center().X
		}
		start := icon()
		click(t, tt, testOwner0Motrix)
		opening := icon()
		button, ok := tt.Find(wantDismiss)
		if !ok {
			t.Fatal("missing close action")
		}
		tt.Advance(250 * time.Millisecond)
		final, _ := tt.Find(wantDismiss)
		if reduced && button != final || !reduced && button.W >= final.W {
			t.Fatal("unexpected dialog scale", reduced, button, final)
		}
		end := icon()
		if start <= end || reduced && opening != end || !reduced && !(end < opening && opening < start) {
			t.Fatal("opening", reduced, start, opening, end)
		}
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		// Once dismissed, input and accessibility immediately target
		// the stationary grid even while the panel exits above it.
		if icon() != start {
			t.Fatal("card icon moved during dismissal")
		}
		tt.Advance(250 * time.Millisecond)
		if icon() != start {
			t.Fatal("closing", reduced, end, icon())
		}
		if !tt.Focused(testOwner0Motrix) || v.inspecting.Peek() != (appInspection{}) {
			t.Fatal("lost focus on return", tt.Texts())
		}

		click(t, tt, testOwner0Motrix)
		click(t, tt, wantDismiss)
		click(t, tt, testOwner1LocalSend)
		tt.Advance(time.Second)
		if v.inspecting.Peek() != (appInspection{id: 2}) || !tt.HasText(wantHistory) {
			t.Fatal("second card did not take over")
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
			t.Fatal("address must take input from the first frame")
		}
		// Compare the painted area to the empty header. The controls have
		// final layout bounds even while the clip still hides part of them.
		visible := func() int {
			t.Helper()
			if r, _ := tt.Find(testMotrix); r != cell {
				t.Fatal("form transition moved the cards", cell, r)
			}
			img := tt.Image()
			n := 0
			for y := int(field.Y); y < int(field.Y+field.H); y++ {
				for x := int(field.X); x < int(add.X)-8; x++ {
					if img.RGBAAt(x, y) != background.RGBAAt(x, y) {
						n++
					}
				}
			}
			return n
		}
		opening := visible()
		tt.Advance(300 * time.Millisecond)
		full := visible()
		click(t, tt, v.tr(keyCancel)())
		closing := visible()
		tt.Advance(300 * time.Millisecond)
		closed := visible()
		// Leave room for the caret and the neighboring button's shadow.
		margin := full / 20
		partial := func(n int) bool { return n > margin && n < full-margin }
		if full == 0 || closed > margin || (reduced && (opening < full-margin || closing > margin)) ||
			(!reduced && (!partial(opening) || !partial(closing))) {
			t.Fatal("unexpected reveal", reduced, opening, full, closing, closed)
		}
	}
}

func TestAddFormInterrupted(t *testing.T) {
	tt, v := categoryFixture(t, true)
	tt.Resize(820, 640)
	tt.SetReduceMotion(false)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type("owner/")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyAddApp)())
	tt.Type("repo")
	tt.Resize(1280, 800)
	tt.Advance(300 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !tt.Focused(v.tr(keyRepoInput)()) || tt.Clipboard() != "owner/repo" {
		t.Fatal("interrupted transition lost focus or edits", tt.Clipboard())
	}
	tt.ClickAt(ui.Point{X: 8, Y: 400})
	tt.Advance(300 * time.Millisecond)
	if v.categories.adding.Peek() || tt.HasText(v.tr(keyRepoInput)()) {
		t.Fatal("reopened form failed to dismiss")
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
	still := box(0)
	other := box(1)
	check := func(firstMoves, secondMoves bool) {
		t.Helper()
		tt.Advance(300 * time.Millisecond)
		first, second := box(0), box(1)
		before := tt.Stats()
		var moved, otherMoved bool
		for range 14 {
			tt.Frame()
			moved = moved || first != box(0)
			otherMoved = otherMoved || second != box(1)
		}
		if moved != firstMoves || otherMoved != secondMoves ||
			!firstMoves && first != still || !secondMoves && second != other {
			t.Fatalf("motion %t/%t, want %t/%t, bounds %v %v vs %v %v", moved, otherMoved, firstMoves, secondMoves, first, second, still, other)
		}
		if after := tt.Stats(); after.Made != before.Made || after.Arranged != before.Arranged {
			t.Fatal("organizing should only repaint", before, after)
		}
	}
	check(false, false)
	tt.SetReduceMotion(false)
	check(true, true)
	to := categoryPoint(t, tt, "Tools")
	tt.Press(categoryPoint(t, tt, testNeovim), 0)
	tt.MoveTo(to)
	tt.Frame()
	if !v.categories.dragging.Peek() {
		t.Fatal("could not start a drag on a moving card")
	}
	check(false, false)
	tt.KeyPress(0, ui.KeyEscape)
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
		t.Fatal("card animation continued after finishing")
	}
}

func TestOrganizeMotionKeepsTextOnPixelGrid(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyOrganizeApps)())
	repo := v.cards.Peek()[0].Repo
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
		for _, n := range tt.Access().Nodes {
			if n.Role == ui.RoleButton && n.Label == target {
				r := n.Bounds
				return ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
			}
		}
		t.Fatal(target)
		return ui.Rect{}
	}
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		tt.SetReduceMotion(true)
		tt.SetScale(scale)
		tt.Frame()
		rest, hit := bounds(), hitArea()
		tt.SetReduceMotion(false)
		tt.Advance(150 * time.Millisecond)
		var up, down bool
		for range 26 {
			tt.Frame()
			r := bounds()
			dy := float64((r.Y - rest.Y) * scale)
			if math.Abs(dy-math.Round(dy)) > .001 || math.Abs(dy) > 1.001 || r.X != rest.X ||
				math.Abs(float64(r.W-rest.W)) > .001 || math.Abs(float64(r.H-rest.H)) > .001 || hitArea() != hit {
				t.Fatalf("scale %g: text moved by %g px, %v -> %v, hit %v -> %v", scale, dy, rest, r, hit, hitArea())
			}
			up, down = up || dy < -.5, down || dy > .5
		}
		if !up || !down {
			t.Fatalf("scale %g: missing vertical motion", scale)
		}
	}
}

func TestNavigationAnimationKeepsLongListLayout(t *testing.T) {
	tt, v := shellFixture(t)
	v.language.Set(languageEnglish)
	v.cards.Set(sampleCards(300))
	v.page.Set(pageOverview)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(pageSettings)())
	tt.Advance(40 * time.Millisecond)
	click(t, tt, v.tr(pageLibrary)())
	tt.Frame()
	before := tt.Stats()
	for range 8 {
		tt.Frame()
	}
	after := tt.Stats()
	if v.page.Peek() != pageLibrary || !tt.HasText(testMotrix) || after.Made != before.Made || after.Arranged != before.Arranged || after.Painted == before.Painted {
		t.Fatal("tab animation should only repaint", before, after)
	}
}

func TestRecentDownloadsReuseRows(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	tasks := make([]downloader.Task, 100)
	for i := range tasks {
		tasks[i] = downloader.Task{ID: fmt.Sprint(i), Path: fmt.Sprintf(testItem, i), State: downloader.StateDownloading, Resource: downloader.Resource{Size: 1000}}
	}
	v.tasks.Set(tasks)
	tt.Frame()
	tt.Advance(time.Second)
	before := tt.Stats()
	next := append([]downloader.Task(nil), tasks...)
	next[0].Transferred = 680
	v.tasks.Set(next)
	tt.Frame()
	if tt.Stats().Made != before.Made || !tt.HasText(v.taskLabel(next[0])) {
		t.Fatal("progress recreated rows or left a stale label", before, tt.Stats(), v.taskLabel(next[0]))
	}
}

func TestProgressTransitionsRespectSnapshots(t *testing.T) {
	task := downloader.Task{ID: oneText, Generation: 1, State: downloader.StateDownloading, Resource: downloader.Resource{Size: 100}, Transferred: 10}
	current := ui.NewSignal(task)
	var progress *ui.Animated
	tt := ui.NewTester(func() { progress = displayedProgress(current.Get) }, 320, 80)
	defer tt.Close()
	update := func(want float32) {
		t.Helper()
		current.Set(task)
		tt.Frame()
		if got := progress.Peek(); got != want {
			t.Fatal(task.State, got, want)
		}
	}
	update(10)
	task.Transferred = 70
	current.Set(task)
	tt.Advance(50 * time.Millisecond)
	if p := progress.Peek(); p <= 10 || p >= 70 {
		t.Fatal("missing intermediate progress", p)
	}
	task.Transferred = 20
	update(20)
	task.Transferred, task.Generation = 50, 2
	update(50)
	task.State, task.Committed = downloader.StatePaused, 60
	update(60)
	task.State, task.VerifiedBytes = downloader.StateVerifying, 5
	update(5)
	tt.SetReduceMotion(true)
	task.VerifiedBytes = 90
	update(90)
}

func TestProgressOnlyRepaintsBar(t *testing.T) {
	task := downloader.Task{ID: oneText, State: downloader.StateDownloading, Resource: downloader.Resource{Size: 100}}
	current := ui.NewSignal(task)
	tt := ui.NewTester(func() { taskBar(current.Get) }, 320, 80)
	defer tt.Close()
	tt.Frame()
	task.Transferred = 70
	current.Set(task)
	tt.Frame()
	before := tt.Stats()
	tt.Advance(90 * time.Millisecond)
	after := tt.Stats()
	if after.Painted <= before.Painted || before.Made != after.Made || before.Arranged != after.Arranged {
		t.Fatal("expected paint without changing layout", before, after)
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
	if len(jobs) != 2 || !isWaiting() {
		t.Fatal(msgMissingInButtonProgress, len(jobs), before)
	}
	click(t, tt, v.tr(keyCheckAll)())
	if len(jobs) != 2 {
		t.Fatal(msgDuplicateDispatch)
	}
	jobs[0]()
	tt.Frame()
	if !isWaiting() {
		t.Fatal(msgClearedWhileAnotherJobWasInProgress)
	}
	jobs[1]()
	tt.Frame()
	if isWaiting() {
		t.Fatal(msgProgressDidNotEnd)
	}
}
func TestDiagnosticsSelectHostAndClear(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(1280, 900)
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
	tt.Resize(1280, 1080)
	v.page.Set(pageDiagnostics)
	targets := diagnosticTargets()
	if len(targets) != 5 || targets[4] != network.ArchiveHost || len(network.DiagnosticHosts()) != 4 {
		t.Fatal(targets)
	}
	v.checking.Set(true)
	tt.Frame()
	if tt.HasText(v.tr(keyNotChecked)()) {
		t.Fatal("archive was left idle during the batch")
	}
	v.checking.Set(false)
	v.checks.Set([]network.Check{
		{Host: githubHost, Error: codeDeadline},
		{Host: apiHost, Route: sourceOfficialMapping, Status: 200},
		{Host: releaseAssetsHost, Route: sourceSystemDNS, Status: 404},
		{Host: objectsHost, Route: sourceOfficialMapping, Status: 200, Duration: time.Millisecond, Baseline: &network.Check{Status: 200, Duration: 2 * time.Millisecond}},
		{Host: network.ArchiveHost, Route: sourceSystemDNS, Status: 302, Duration: time.Millisecond},
	})
	tt.Frame()
	for _, k := range []string{keyDiagExpired, keyDiagApiOnce, keyDiagSameRoute} {
		if !tt.HasText(v.tr(k)()) {
			t.Fatal(k, tt.Texts())
		}
	}
	if tt.HasText(v.tr(keyNotChecked)()) || comparison(v.checks.Peek()).value != "50%" {
		t.Fatal(tt.Texts())
	}
}
func TestCenteredSlidingTabs(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageRelease)
	for _, bar := range []ui.TitleBar{{Height: 36, Right: 144}, {Height: 36, Left: 92}, {Height: 64, Left: 78}} {
		tt.SetTitleBar(bar)
		for _, lang := range []string{languageChinese, languageEnglish} {
			v.language.Set(lang)
			for _, width := range []float32{820, 1000, 1180, 1280, 1440, 1920, 2560} {
				tt.Resize(width, 840)
				tt.Frame()
				left, l := tt.Find(v.tr(pageOverview)())
				right, r := tt.Find(v.tr(pageSettings)())
				if title, shown := tt.Find(v.tr(keyTitle)()); shown && (title.X < bar.Left || title.X+title.W >= left.X) {
					t.Errorf("brand overlaps window controls or navigation: %s width=%v bar=%v title=%v first tab=%v", lang, width, bar, title, left)
				}
				if offset := (left.X + right.X + right.W - width) / 2; !l || !r || offset < -1 || offset > 1 {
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
			{0, p.unknown}, {250 * time.Millisecond, p.fast}, {250*time.Millisecond + 1, p.moderate},
			{400 * time.Millisecond, p.moderate}, {400*time.Millisecond + 1, p.slow},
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
	tt.Resize(1280, 1180)
	v.page.Set(pageDiagnostics)
	c := network.Check{Host: objectsHost, Status: 404, Duration: 320 * time.Millisecond}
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
	c := network.Check{Host: githubHost, SyntheticDNS: true, Status: 200, Duration: time.Second}
	if !passed(c) {
		t.Fatal(msgVerifiedResponseViaTUNRejected)
	}
	c.Status = 404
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
