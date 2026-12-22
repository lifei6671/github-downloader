package ui

import (
	"bytes"
	"fmt"
	"math"
	"runtime"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestUnpinKeepsNextMenuAtPointer(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	refreshPins := func() {
		entries, err := db.Library(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		cards := append([]library.Card{}, v.cards.Peek()...)
		for i := range cards {
			for _, e := range entries {
				if e.ID == cards[i].ID {
					cards[i].Pinned = e.Pinned
				}
			}
		}
		v.cards.Set(cards)
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
	}
	for i := sampleCount1; i <= wantCount5; i++ {
		v.changeApp(int64(i), keyPinApp, nil)
		run()
	}
	refreshPins()
	click(t, tt, v.tr(keyPinned)())
	tt.Advance(time.Second)
	for range sampleCount4 {
		c := v.categories.filtered()[firstIndex]
		name := fmt.Sprintf(v.tr(keyCategoryMore)(), c.Name())
		before := categoryPoint(t, tt, name)
		click(t, tt, name)
		click(t, tt, v.tr(keyUnpinApp)())
		run()
		refreshPins()
		next := v.categories.filtered()[firstIndex]
		after := categoryPoint(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), next.Name()))

		if before != after || next.ID == c.ID {
			t.Fatal(msgMenuShifted, before, after)
		}
	}
	click(t, tt, v.tr(keyUndoPin)())
	run()
	refreshPins()
	if len(v.categories.filtered()) != wantCount2 {
		t.Fatal(msgNotRestored)
	}
}
func TestEnterDuringNativeComposition(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyAddApp)())
	tt.Compose(sampleZhong, sampleCount5)
	// Key() models an IME intercepting Enter. Windows may deliver a raw key
	// before IMM commits the marked text, so exercise that path separately.
	press := func() { tt.KeyPress(sampleCount0, ui.KeyEnter); tt.KeyRelease(sampleCount0, ui.KeyEnter); tt.Frame() }
	press()
	if tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal(msgPreeditSubmittedAsRepository)
	}
	tt.Type(text中)
	tt.Frame()
	if tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal(msgCommittingACandidateTriggeredValidation)
	}
	press()
	if !tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal(msgOrdinaryEnterFailedToSubmit)
	}
}

func TestCategoryEnterDuringNativeComposition(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleTool)
	tt.Compose(sampleXiang, sampleCount5)
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	tt.KeyRelease(sampleCount0, ui.KeyEnter)
	tt.Frame()
	if v.categories.busy.Peek() || v.categories.edit.Peek() == nil || v.categories.edit.Peek().name.Peek() != sampleTool {
		t.Fatal(msgSavedAPartialCategoryName)
	}
	tt.Type(text箱)
	tt.Key(noModifiers, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) == emptyCount || v.categories.edit.Peek() != nil || list[len(list)-lastIndexOffset].Name != textTool箱 {
		t.Fatal(msgLostCommittedCategory)
	}
}

func TestPreeditKeysDoNotSearch(t *testing.T) {
	for _, key := range []ui.Key{ui.KeySpace, ui.KeyEscape, ui.KeyEnter, ui.Key1} {
		tt, v := categoryFixture(t, false)
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Compose(sampleZhong, sampleCount5)
		tt.Frame()
		tt.Key(noModifiers, key)
		tt.KeyPress(sampleCount0, key)
		tt.KeyRelease(sampleCount0, key)
		tt.Frame()
		if len(v.categories.filtered()) != wantCount6 || v.categories.search.Peek() != emptyString {
			t.Error(msgEarlySearch, key)
		}
	}
}

func TestCategoryGlyphContrast(t *testing.T) {
	light, dark := themes()
	for _, theme := range []*ui.Theme{light, dark} {
		for _, high := range []bool{false, true} {
			th := theme.WithPreferences(ui.Preferences{HighContrast: high})
			if !th.Dark && categoryGlyph(th, categoryInk(sample000000C0)) == categoryGlyph(th, categoryInk(sample000000)) {
				t.Fatal(msgAlphaDiscarded)
			}
			colors := []string{sampleFFFFFF, sample000000C0, sample000000, sample808080, sampleFFFF0001, sample11113380}
			for _, c := range categoryColors {
				colors = append(colors, c.name)
			}
			for _, name := range colors {
				glyph := categoryGlyph(th, categoryInk(name))
				for _, bg := range []s.Color{th.Surface, th.SurfaceHover, th.SurfacePressed, th.Resolve(navSelectionColor)} {
					x, y := categoryLuminance(glyph)+testRatiop05, categoryLuminance(bg)+testRatiop05
					if glyph.A != wantCount255 || max(x, y)/min(x, y) < wantCount3 {
						t.Fatal(name, th.Dark, high, glyph, bg)
					}
				}
			}
		}
	}
}

func TestSettingsNavigationGroup(t *testing.T) {
	tt, v := categoryFixture(t, false)
	v.openSettings(keyAppearance)
	tt.Advance(time.Second)
	if err := tt.Focus(v.tr(keyAppearance)()); err != nil {
		t.Fatal(err)
	}
	tt.Key(noModifiers, ui.KeyDown)
	if !tt.Focused(v.tr(keyNetwork)()) || v.settingsTab.Peek() != keyAppearance {
		t.Fatal(msgDownArrowShouldFocusWithoutChangingThe)
	}
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Frame()
	if v.settingsTab.Peek() != keyNetwork || !tt.Checked(v.tr(keyNetwork)()) {
		t.Fatal(msgNetworkPaneNotSelected)
	}
	tt.Key(noModifiers, ui.KeyTab)
	if tt.Focused(v.tr(pageIPs)()) {
		t.Fatal(msgTabDidNotLeaveTheSidebar)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(v.tr(keyNetwork)()) {
		t.Fatal(msgShiftTabDidNotReturnToSelected)
	}
}

func TestSettingsTabCycle(t *testing.T) {
	tt, v := categoryFixture(t, false)
	populateLayout(v)
	for _, tab := range []string{keyAppearance, keyNetwork, pageIPs, pageChannels, keyDownloadPrefs, keyData, keyAbout} {
		v.openSettings(tab)
		tt.Frame()
		tt.Advance(time.Second)
		focus := func() uint64 {
			a := tt.Access()
			for _, n := range a.Nodes {
				if n.ID == a.Focus {
					if n.Label == emptyString {
						t.Fatalf(msgSUnnamedV, tab, n.ID)
					}
					return n.ID
				}
			}
			t.Fatalf(msgSLostFocus, tab)
			return sampleCount0
		}
		tt.Key(noModifiers, ui.KeyTab)
		seen := map[uint64]bool{}
		for range testDIP100 {
			id := focus()
			if seen[id] {
				break
			}
			seen[id] = true
			tt.Key(noModifiers, ui.KeyTab)
			tt.Key(ui.Shift, ui.KeyTab)
			if after := focus(); after != id {
				t.Fatalf(msgSAsymmetricDD, tab, id, after)
			}
			tt.Key(noModifiers, ui.KeyTab)
		}
		t.Log(tab, len(seen))
		// Each group contributes a single stop, on its selected item.
		var stops []string
		for _, n := range tt.Access().Nodes {
			if seen[n.ID] && n.Role == ui.RoleTab {
				stops = append(stops, n.Label)
			}
		}
		if len(stops) != wantCount2 || stops[firstIndex] != v.tr(pageSettings)() || stops[secondIndex] != v.tr(tab)() {
			t.Fatal(tab, stops)
		}
		if len(seen) < wantCount7 || len(seen) >= wantCount100 {
			t.Fatal(msgIncompleteCycle, tab)
		}
	}
}

func TestCardMenuAtWindowEdges(t *testing.T) {
	v := &desktopShell{}
	long := text选项测试0123456789
	tt := ui.NewTester(func() {
		v.window = ui.Current()
		v.language = ui.NewSignal(languageChinese)
		v.page = ui.NewSignal(pageLibrary)
		v.prefs = ui.NewSignalFunc(app.Defaults(), nil)
		a := &v.categories
		a.v = v
		a.submitting = ui.NewSignal(false)
		a.organizing = ui.NewSignal(false)
		a.sortBy = ui.NewSignal(keyByAdded)
		a.list = ui.NewSignalFunc([]store.Category{{ID: sampleID1, Name: long}, {ID: sampleID2, Name: iconTools}}, nil)
		target := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		libraryMenu(ui.ContextMenuBase(target, ui.NewSignal(false)), func(m *ui.MenuParts) { a.cardMenu(m, sampleCards(cardCount1)[firstIndex]) })
	}, testDIP820, testDIP600)
	defer tt.Close()
	tt.SetReduceMotion(true)
	for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, testRatio1p75, sampleCount2} {
		tt.SetScale(scale)
		tt.Frame()
		for _, pt := range []ui.Point{{X: testDIP1, Y: testDIP1}, {X: testDIP819, Y: testDIP1}, {X: testDIP819, Y: testDIP599}, {X: testDIP1, Y: testDIP599}} {
			tt.RightClickAt(pt)
			parent := categoryPoint(t, tt, v.tr(keyMoveToCategory)())
			tt.MoveTo(parent)
			tt.Advance(testMilliseconds300 * time.Millisecond)
			sub := categoryPoint(t, tt, long)
			if (sub.X < parent.X) != (pt.X > testDIP400) {
				t.Fatal(msgWrongSide, pt, parent, sub)
			}
			var x float32
			a, _ := tt.Find(v.tr(keyMoveToCategory)())
			inc := float32(sampleCount1)
			if pt.X > testDIP400 {
				x = a.X
				inc = -unitStep
			} else {
				x = a.X + a.W
			}
			for i := -sampleCount10; i <= wantCount15; i++ {
				tt.MoveTo(ui.Point{X: x + float32(i)*inc, Y: parent.Y})
				if i == wantCount3 {
					tt.Advance(testMilliseconds100 * time.Millisecond)
				}
				if !tt.HasText(long) {
					t.Fatal(msgGap, scale, pt, i)
				}
			}
			for _, n := range tt.Access().Nodes {
				r := n.Bounds
				if r.X < testDIP0 || r.Y < testDIP0 || r.X+r.W > testDIP820 || r.Y+r.H > testDIP600 {
					t.Fatal(n.Label, r)
				}
			}
			tt.Key(noModifiers, ui.KeyEscape)
			tt.Key(noModifiers, ui.KeyEscape)
			tt.Frame()
		}
	}
}

func TestMenuDiagonalAndScale(t *testing.T) {
	tt, v := categoryFixture(t, false)
	for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, testRatio1p75, sampleCount2} {
		tt.SetScale(scale)
		for _, size := range []ui.Size{{Width: testDIP820, Height: testDIP600}, {Width: testDIP1180, Height: testDIP840}} {
			tt.Resize(size.Width, size.Height)
			tt.Frame()
			tt.Frame()
			more := fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix)
			click(t, tt, more)
			from := categoryPoint(t, tt, v.tr(keyMoveToCategory)())
			tt.MoveTo(from)
			tt.Advance(testMilliseconds400 * time.Millisecond)
			dest := categoryPoint(t, tt, sampleTools)
			if (dest.X < from.X) != (size.Width == testDIP820) {
				t.Fatal(msgUnexpectedSubmenuSide, from, dest)
			}
			for i := sampleCount1; i <= wantCount12; i++ {
				tt.MoveTo(ui.Point{X: from.X + (dest.X-from.X)*float32(i)/testDIP12, Y: from.Y + (dest.Y-from.Y)*float32(i)/testDIP12})
				tt.Advance(testMilliseconds12 * time.Millisecond)
				if r, ok := tt.Find(sampleTools); !ok || r.Center() != dest {
					t.Fatal(msgLostSubmenu, scale, size, i)
				}
			}
			for _, label := range []string{v.tr(keyMoveToCategory)(), v.tr(keyNewCategory)()} {
				b, ok := tt.Find(label)
				if !ok || b.X < testDIP0 || b.Y < testDIP0 || b.X+b.W > size.Width || b.Y+b.H > size.Height {
					t.Fatal(msgOutOfBounds, label, b)
				}
			}
			tt.Key(noModifiers, ui.KeyEscape)
			tt.Key(noModifiers, ui.KeyEscape)
			tt.Advance(time.Second)
		}
	}
}

func TestPointerAndFeedback(t *testing.T) {
	for _, night := range []bool{false, true} {
		tt, v := categoryFixture(t, night)
		for _, key := range []string{keySearchApps, keyNewCategory, keyAddApp} {
			pt := categoryPoint(t, tt, v.tr(key)())
			tt.MoveTo(pt)
			tt.Frame()
			if key != keySearchApps && tt.Cursor() != s.CursorDefault {
				t.Fatal(msgUnexpectedButtonCursor, key, tt.Cursor())
			}
			if key == keySearchApps && tt.Cursor() != s.CursorText {
				t.Fatal(msgMissingTextCursor)
			}
		}
		v.openSettings(keyAbout)
		tt.Advance(time.Second)
		tt.MoveTo(categoryPoint(t, tt, v.tr(keyVisitHome)()))
		tt.Frame()
		if tt.Cursor() != s.CursorPointer {
			t.Fatal(msgMissingLinkCursor)
		}
	}
}

func TestBusyVisualDelay(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var waiting *ui.Signal[bool]
		tt := ui.NewTester(func() {
			c := ui.Current()
			l, d := themes()
			if dark {
				c.SetTheme(d)
			} else {
				c.SetTheme(l)
			}
			v := &desktopShell{window: c, language: ui.NewSignal(languageChinese)}
			waiting = ui.NewSignal(false)
			v.progressButton(emptyString, v.tr(keyCheckAll), waiting.Get, nil).Style(controlStyle)
		}, testDIP240, testDIP72)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(true)
		tt.Frame()
		image := func() []byte { return bytes.Clone(tt.Image().Pix) }
		waiting.Set(true)
		tt.Frame()
		initial := image()
		// Frame advances 16 ms. Allow six more frames before the 120 ms delay.
		for range sampleCount6 {
			tt.Frame()
		}
		if !bytes.Equal(initial, image()) {
			t.Fatal(msgShortTaskFlicker)
		}
		tt.Advance(testMilliseconds35 * time.Millisecond)
		if bytes.Equal(initial, image()) {
			t.Fatal(msgLongTaskMissingFeedback)
		}
		waiting.Set(false)
		tt.Frame()
		normal := image()
		waiting.Set(true)
		tt.Frame()
		tt.Advance(testMilliseconds40 * time.Millisecond)
		waiting.Set(false)
		tt.Frame()
		tt.Advance(time.Second)
		if !bytes.Equal(normal, image()) {
			t.Fatal(msgStaleFeedback)
		}
	}
}
func TestCheckFocusAndPointer(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var disabled *ui.Signal[bool]
		clicks := sampleCount0
		tt := ui.NewTester(func() {
			l, d := themes()
			if dark {
				ui.Current().SetTheme(d)
			} else {
				ui.Current().SetTheme(l)
			}
			disabled = ui.NewSignal(false)
			ui.Column().Style(s.Padding(testDIP16), s.Background(s.Palette.Surface)).Children(func() {
				iconButton(iconAdd, func() string { return iconAdd }, func() { clicks++ }).Disabled(disabled)
			})
		}, testDIP98, testDIP80)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(true)
		tt.Frame()
		snapshot := func() []byte { tt.Advance(testMilliseconds250 * time.Millisecond); return bytes.Clone(tt.Image().Pix) }
		normal := snapshot()
		rect, _ := tt.Find(iconAdd)
		tt.Key(noModifiers, ui.KeyTab)
		focus := snapshot()
		next, ok := tt.Find(iconAdd)
		if !ok || next == rect || (next.Y < rect.Y+rect.H && next.Y+next.H > rect.Y) {
			t.Fatal(msgTooltipOverlapsAdd, rect, next)
		}
		tree := tt.Access()
		next = ui.Rect{}
		for _, n := range tree.Nodes {
			if n.ID == tree.Focus {
				r := n.Bounds
				next = ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
			}
		}
		// Exclude the tooltip below the button.
		bottom := int(rect.Y+rect.H) * tt.Image().Stride
		if !tt.Focused(iconAdd) || bytes.Equal(normal[:bottom], focus[:bottom]) || rect != next {
			t.Fatal(msgFocusInvisibleOrMoved, rect, next)
		}
		tt.MoveTo(rect.Center())
		hover := snapshot()
		tt.Press(rect.Center(), primaryPointerButton)
		down := snapshot()
		tt.Release(ui.Point{X: testDIP92, Y: testDIP65})
		tt.Frame()
		disabled.Set(true)
		off := snapshot()
		tt.ClickAt(rect.Center())
		tt.Key(noModifiers, ui.KeyEnter)
		tt.Frame()
		if bytes.Equal(hover, normal) || bytes.Equal(down, hover) || bytes.Equal(off, normal) || clicks != wantCount0 {
			t.Fatal(keyFeedback, bytes.Equal(hover, normal), bytes.Equal(down, hover), bytes.Equal(off, normal), clicks)
		}
	}
}

func TestDialogOrderAndEscape(t *testing.T) {
	tt, v := categoryFixture(t, false)
	for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, testRatio1p75, sampleCount2} {
		tt.SetScale(scale)
		tt.Resize(testDIP820, testDIP600)
		tt.Frame()
		v.categories.removing.Set(v.categories.list.Peek()[firstIndex])
		tt.Advance(time.Second)
		cancel := categoryPoint(t, tt, v.tr(keyCancel)())
		var remove ui.Point
		for _, n := range tt.Access().Nodes {
			if n.Label == v.tr(keyDeleteCategory)() && n.Role == ui.RoleButton {
				r := n.Bounds
				remove = ui.Point{X: float32(r.X + r.W/testDIP2), Y: float32(r.Y + r.H/testDIP2)}
			}
		}
		if (remove.X < cancel.X) != (runtime.GOOS == systemWindows) || math.Abs(float64(remove.Y-cancel.Y)) > wantCount1 || cancel.Y > testDIP584 || !tt.Focused(v.tr(keyCancel)()) {
			t.Fatal(scale, cancel, remove, tt.Focused(v.tr(keyCancel)()))
		}
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Advance(time.Second)
		if v.categories.removing.Peek().ID != unsetID {
			t.Fatal(msgEscape)
		}
	}
}

func TestNavigationTabGroup(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.UseScreenReader()
	if err := tt.Focus(v.tr(pageLibrary)()); err != nil {
		t.Fatal(err)
	}
	tt.Key(noModifiers, ui.KeyRight)
	if !tt.Focused(v.tr(pageMarket)()) || v.page.Peek() != pageLibrary {
		t.Fatal(msgArrowShouldMoveFocusWithoutCommitting)
	}
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Frame()
	if v.page.Peek() != pageMarket || !tt.Checked(v.tr(pageMarket)()) {
		t.Fatal(msgSelectedStateMissing)
	}
	tt.Key(noModifiers, ui.KeyTab)
	if tt.Focused(v.tr(pageSettings)()) {
		t.Fatal(msgTabTrappedInsideNavigation)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(v.tr(pageMarket)()) {
		t.Fatal(msgDidNotReturnToCurrentTab)
	}
}

func TestTaskProgressAccessRange(t *testing.T) {
	tt, v := shellFixture(t)
	tt.UseScreenReader()
	v.page.Set(pageDownloads)
	task := downloader.Task{ID: sampleQa, Path: fileProgressZip, Resource: downloader.Resource{Size: sampleBytes100}, Transferred: testDIP37, VerifiedBytes: sampleBytes19}
	check := func(state string, expected float64) {
		t.Helper()
		task.State = state
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		tt.Frame()
		for _, n := range tt.Access().Nodes {
			if n.Role == ui.RoleProgress && n.Label == task.Path {
				if expected < wantCount0 || n.Min != wantCount0 || n.Max != wantCount100 || n.Now != expected {
					t.Fatalf(msgSGotRangeGGAtG, state, n.Min, n.Max, n.Now)
				}
				return
			}
		}
		if expected >= wantCount0 {
			t.Fatalf(msgMissingProgressForS, state)
		}
	}
	check(downloader.StateDownloading, testDIP37)
	task.Transferred = testDIP80
	check(downloader.StateDownloading, testDIP80)
	check(downloader.StatePaused, testDIP80)
	check(downloader.StateVerifying, sampleCount19)
	task.Resource.Size = -unitStep
	check(downloader.StateDownloading, -unitStep)
}

func TestWindowPreferences(t *testing.T) {
	var c *ui.Context
	var light *ui.Theme
	tt := ui.NewTester(func() {
		c = ui.Current()
		l, d := themes()
		light = l
		v := &desktopShell{light: l, dark: d, prefs: ui.NewSignalFunc(app.Defaults(), nil)}
		v.watchAppearance(c)
		ui.Text(sampleContrast)
	}, testDIP360, testDIP100)
	t.Cleanup(tt.Close)
	tt.SetDark(false)
	tt.Frame()
	for range sampleCount2 {
		tt.SetPreferences(ui.Preferences{HighContrast: true, TextScale: testRatio1p25, ReduceMotion: true})
		tt.Frame()
		got := c.Theme()
		if got.FontSize != light.FontSize*testDIP1p25 || got.TextMuted == light.TextMuted || got.Accent != light.Accent || !c.Preferences().ReduceMotion {
			t.Fatal(msgContrastMotionOrScaleIgnored)
		}
		tt.SetPreferences(ui.Preferences{})
		tt.Frame()
		if c.Theme().FontSize != light.FontSize || c.Theme().TextMuted != light.TextMuted {
			t.Fatal(msgSystemSettingsStuck)
		}
	}
}

func TestQuitKeepsDownloadsByDefault(t *testing.T) {
	c := &windowControls{}
	quit := false
	var v *desktopShell
	tt := ui.NewTester(func() {
		v = &desktopShell{window: ui.Current(), language: ui.NewSignal(languageChinese)}
		v.quitDialog(c, func() { quit = true })
	}, testDIP820, testDIP600)
	t.Cleanup(tt.Close)
	tt.SetReduceMotion(true)
	tt.Frame()
	c.prompt.Set(true)
	tt.Advance(time.Second)
	if !tt.Focused(v.tr(keyQuitKeep)()) {
		t.Fatal(msgUnsafeDefault)
	}
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Advance(time.Second)
	if c.prompt.Peek() || quit || c.confirmed {
		t.Fatal(msgEnterMustKeepDownloadsRunning)
	}
}

func TestTrayScopeCleanup(t *testing.T) {
	c := &windowControls{panelView: func() {}, quitting: true}
	var mounted *ui.Signal[bool]
	tt := ui.NewTester(func() {
		v := &desktopShell{window: ui.Current(), controls: c}
		mounted = ui.NewSignal(true)
		ui.Show(mounted.Get, v.watchTray)
	}, testDIP320, testDIP240)
	t.Cleanup(tt.Close)
	tt.Advance(sampleCount2 * trayPollInterval)
	c.quitting = false
	tt.Advance(sampleCount2 * trayPollInterval)
	mounted.Set(false)
	tt.Frame()
	if c.panelView != nil {
		t.Fatal(msgRetainedTrayContent)
	}
	tt.Advance(time.Hour)
}

const (
	cardCount1                                 = 1
	fileProgressZip                            = "progress.zip"
	msgAlphaDiscarded                          = "alpha discarded"
	msgArrowShouldMoveFocusWithoutCommitting   = "arrow should move focus without committing"
	msgCommittingACandidateTriggeredValidation = "committing a candidate triggered validation"
	msgContrastMotionOrScaleIgnored            = "contrast, motion or scale ignored"
	msgDidNotReturnToCurrentTab                = "did not return to current tab"
	msgDownArrowShouldFocusWithoutChangingThe  = "down arrow should focus without changing the pane"
	msgEarlySearch                             = "early search"
	msgEnterMustKeepDownloadsRunning           = "Enter must keep downloads running"
	msgEscape                                  = "escape"
	msgFocusInvisibleOrMoved                   = "focus invisible or moved"
	msgGap                                     = "gap"
	msgIncompleteCycle                         = "incomplete cycle"
	msgLongTaskMissingFeedback                 = "long task missing feedback"
	msgLostCommittedCategory                   = "lost committed category"
	msgLostSubmenu                             = "lost submenu"
	msgMissingLinkCursor                       = "missing link cursor"
	msgMissingProgressForS                     = "missing progress for %s"
	msgMissingTextCursor                       = "missing text cursor"
	msgNetworkPaneNotSelected                  = "network pane not selected"
	msgNotRestored                             = "not restored"
	msgOrdinaryEnterFailedToSubmit             = "ordinary Enter failed to submit"
	msgOutOfBounds                             = "out of bounds"
	msgPreeditSubmittedAsRepository            = "preedit submitted as repository"
	msgRetainedTrayContent                     = "retained tray content"
	msgSAsymmetricDD                           = "%s asymmetric %d -> %d"
	msgSGotRangeGGAtG                          = "%s got range %g..%g at %g"
	msgSLostFocus                              = "%s lost focus"
	msgSUnnamedV                               = "%s unnamed %v"
	msgSavedAPartialCategoryName               = "saved a partial category name"
	msgSelectedStateMissing                    = "selected state missing"
	msgShiftTabDidNotReturnToSelected          = "Shift+Tab did not return to selected pane"
	msgShortTaskFlicker                        = "short task flicker"
	msgStaleFeedback                           = "stale feedback"
	msgSystemSettingsStuck                     = "system settings stuck"
	msgTabDidNotLeaveTheSidebar                = "Tab did not leave the sidebar"
	msgTabTrappedInsideNavigation              = "Tab trapped inside navigation"
	msgTooltipOverlapsAdd                      = "tooltip overlaps add"
	msgUnexpectedButtonCursor                  = "unexpected button cursor"
	msgUnexpectedSubmenuSide                   = "unexpected submenu side"
	msgUnsafeDefault                           = "unsafe default"
	msgWrongSide                               = "wrong side"
	sample000000                               = "#000000"
	sample000000C0                             = "#000000C0"
	sample808080                               = "#808080"
	sample11113380                             = "#11113380"
	sampleContrast                             = "contrast"
	sampleFFFF0001                             = "#FFFF0001"
	sampleFFFFFF                               = "#FFFFFF"
	sampleQa                                   = "qa"
	sampleTool                                 = "Tool"
	sampleXiang                                = "xiang"
	textTool箱                                  = "Tool箱"
	text箱                                      = "箱"
	text选项测试0123456789                         = "选项测试0123456789012345678901234567"
)
