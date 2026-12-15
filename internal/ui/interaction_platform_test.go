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
		tt.Advance(300 * time.Millisecond)
	}
	for i := 1; i <= 5; i++ {
		v.changeApp(int64(i), keyPinApp, nil)
		run()
	}
	refreshPins()
	click(t, tt, v.tr(keyPinned)())
	tt.Advance(time.Second)
	for range 4 {
		c := v.categories.filtered()[0]
		name := fmt.Sprintf(v.tr(keyCategoryMore)(), c.Name())
		before := categoryPoint(t, tt, name)
		click(t, tt, name)
		click(t, tt, v.tr(keyUnpinApp)())
		run()
		refreshPins()
		next := v.categories.filtered()[0]
		after := categoryPoint(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), next.Name()))

		if before != after || next.ID == c.ID {
			t.Fatal("menu shifted", before, after)
		}
	}
	click(t, tt, v.tr(keyUndoPin)())
	run()
	refreshPins()
	if len(v.categories.filtered()) != 2 {
		t.Fatal("not restored")
	}
}
func TestEnterDuringNativeComposition(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyAddApp)())
	tt.Compose("zhong", 5)
	// Key() models an IME intercepting Enter. Windows may deliver a raw key
	// before IMM commits the marked text, so exercise that path separately.
	press := func() { tt.KeyPress(0, ui.KeyEnter); tt.KeyRelease(0, ui.KeyEnter); tt.Frame() }
	press()
	if tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal("preedit submitted as repository")
	}
	tt.Type("中")
	tt.Frame()
	if tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal("committing a candidate triggered validation")
	}
	press()
	if !tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal("ordinary Enter failed to submit")
	}
}

func TestCategoryEnterDuringNativeComposition(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("Tool")
	tt.Compose("xiang", 5)
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.KeyPress(0, ui.KeyEnter)
	tt.KeyRelease(0, ui.KeyEnter)
	tt.Frame()
	if v.categories.busy.Peek() || v.categories.edit.Peek() == nil || v.categories.edit.Peek().name.Peek() != "Tool" {
		t.Fatal("saved a partial category name")
	}
	tt.Type("箱")
	tt.Key(0, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) == 0 || v.categories.edit.Peek() != nil || list[len(list)-1].Name != "Tool箱" {
		t.Fatal("lost committed category")
	}
}

func TestPreeditKeysDoNotSearch(t *testing.T) {
	for _, key := range []ui.Key{ui.KeySpace, ui.KeyEscape, ui.KeyEnter, ui.Key1} {
		tt, v := categoryFixture(t, false)
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Compose("zhong", 5)
		tt.Frame()
		tt.Key(0, key)
		tt.KeyPress(0, key)
		tt.KeyRelease(0, key)
		tt.Frame()
		if len(v.categories.filtered()) != 6 || v.categories.search.Peek() != "" {
			t.Error("early search", key)
		}
	}
}

func TestCategoryGlyphContrast(t *testing.T) {
	light, dark := themes()
	for _, theme := range []*ui.Theme{light, dark} {
		for _, high := range []bool{false, true} {
			th := theme.WithPreferences(ui.Preferences{HighContrast: high})
			if !th.Dark && categoryGlyph(th, categoryInk("#000000C0")) == categoryGlyph(th, categoryInk("#000000")) {
				t.Fatal("alpha discarded")
			}
			colors := []string{"#FFFFFF", "#000000C0", "#000000", "#808080", "#FFFF0001", "#11113380"}
			for _, c := range categoryColors {
				colors = append(colors, c.name)
			}
			for _, name := range colors {
				glyph := categoryGlyph(th, categoryInk(name))
				for _, bg := range []s.Color{th.Surface, th.SurfaceHover, th.SurfacePressed, th.Resolve(navSelectionColor)} {
					x, y := categoryLuminance(glyph)+.05, categoryLuminance(bg)+.05
					if glyph.A != 255 || max(x, y)/min(x, y) < 3 {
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
	tt.Key(0, ui.KeyDown)
	if !tt.Focused(v.tr(keyNetwork)()) || v.settingsTab.Peek() != keyAppearance {
		t.Fatal("down arrow should focus without changing the pane")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if v.settingsTab.Peek() != keyNetwork || !tt.Checked(v.tr(keyNetwork)()) {
		t.Fatal("network pane not selected")
	}
	tt.Key(0, ui.KeyTab)
	if tt.Focused(v.tr(pageIPs)()) {
		t.Fatal("Tab did not leave the sidebar")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(v.tr(keyNetwork)()) {
		t.Fatal("Shift+Tab did not return to selected pane")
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
					if n.Label == "" {
						t.Fatalf("%s unnamed %v", tab, n.ID)
					}
					return n.ID
				}
			}
			t.Fatalf("%s lost focus", tab)
			return 0
		}
		tt.Key(0, ui.KeyTab)
		seen := map[uint64]bool{}
		for range 100 {
			id := focus()
			if seen[id] {
				break
			}
			seen[id] = true
			tt.Key(0, ui.KeyTab)
			tt.Key(ui.Shift, ui.KeyTab)
			if after := focus(); after != id {
				t.Fatalf("%s asymmetric %d -> %d", tab, id, after)
			}
			tt.Key(0, ui.KeyTab)
		}
		t.Log(tab, len(seen))
		// Each group contributes a single stop, on its selected item.
		var stops []string
		for _, n := range tt.Access().Nodes {
			if seen[n.ID] && n.Role == ui.RoleTab {
				stops = append(stops, n.Label)
			}
		}
		if len(stops) != 2 || stops[0] != v.tr(pageSettings)() || stops[1] != v.tr(tab)() {
			t.Fatal(tab, stops)
		}
		if len(seen) < 7 || len(seen) >= 100 {
			t.Fatal("incomplete cycle", tab)
		}
	}
}

func TestCardMenuAtWindowEdges(t *testing.T) {
	v := &desktopShell{}
	long := "选项测试0123456789012345678901234567"
	tt := ui.NewTester(func() {
		v.window = ui.Current()
		v.language = ui.NewSignal(languageChinese)
		a := &v.categories
		a.v = v
		a.organizing = ui.NewSignal(false)
		a.sortBy = ui.NewSignal(keyByAdded)
		a.list = ui.NewSignalFunc([]store.Category{{ID: 1, Name: long}, {ID: 2, Name: "tools"}}, nil)
		target := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		libraryMenu(ui.ContextMenuBase(target, ui.NewSignal(false)), func(m *ui.MenuParts) { a.cardMenu(m, sampleCards(1)[0]) })
	}, 820, 600)
	defer tt.Close()
	tt.SetReduceMotion(true)
	for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
		tt.SetScale(scale)
		tt.Frame()
		for _, pt := range []ui.Point{{X: 1, Y: 1}, {X: 819, Y: 1}, {X: 819, Y: 599}, {X: 1, Y: 599}} {
			tt.RightClickAt(pt)
			parent := categoryPoint(t, tt, v.tr(keyMoveToCategory)())
			tt.MoveTo(parent)
			tt.Advance(300 * time.Millisecond)
			sub := categoryPoint(t, tt, long)
			if (sub.X < parent.X) != (pt.X > 400) {
				t.Fatal("wrong side", pt, parent, sub)
			}
			var x float32
			a, _ := tt.Find(v.tr(keyMoveToCategory)())
			inc := float32(1)
			if pt.X > 400 {
				x = a.X
				inc = -1
			} else {
				x = a.X + a.W
			}
			for i := -10; i <= 15; i++ {
				tt.MoveTo(ui.Point{X: x + float32(i)*inc, Y: parent.Y})
				if i == 3 {
					tt.Advance(100 * time.Millisecond)
				}
				if !tt.HasText(long) {
					t.Fatal("gap", scale, pt, i)
				}
			}
			for _, n := range tt.Access().Nodes {
				r := n.Bounds
				if r.X < 0 || r.Y < 0 || r.X+r.W > 820 || r.Y+r.H > 600 {
					t.Fatal(n.Label, r)
				}
			}
			tt.Key(0, ui.KeyEscape)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		}
	}
}

func TestMenuDiagonalAndScale(t *testing.T) {
	tt, v := categoryFixture(t, false)
	for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
		tt.SetScale(scale)
		for _, size := range []ui.Size{{Width: 820, Height: 600}, {Width: 1180, Height: 840}} {
			tt.Resize(size.Width, size.Height)
			tt.Frame()
			tt.Frame()
			more := fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix)
			click(t, tt, more)
			from := categoryPoint(t, tt, v.tr(keyMoveToCategory)())
			tt.MoveTo(from)
			tt.Advance(400 * time.Millisecond)
			dest := categoryPoint(t, tt, "Tools")
			if (dest.X < from.X) != (size.Width == 820) {
				t.Fatal("unexpected submenu side", from, dest)
			}
			for i := 1; i <= 12; i++ {
				tt.MoveTo(ui.Point{X: from.X + (dest.X-from.X)*float32(i)/12, Y: from.Y + (dest.Y-from.Y)*float32(i)/12})
				tt.Advance(12 * time.Millisecond)
				if r, ok := tt.Find("Tools"); !ok || r.Center() != dest {
					t.Fatal("lost submenu", scale, size, i)
				}
			}
			for _, label := range []string{v.tr(keyMoveToCategory)(), v.tr(keyNewCategory)()} {
				b, ok := tt.Find(label)
				if !ok || b.X < 0 || b.Y < 0 || b.X+b.W > size.Width || b.Y+b.H > size.Height {
					t.Fatal("out of bounds", label, b)
				}
			}
			tt.Key(0, ui.KeyEscape)
			tt.Key(0, ui.KeyEscape)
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
				t.Fatal("unexpected button cursor", key, tt.Cursor())
			}
			if key == keySearchApps && tt.Cursor() != s.CursorText {
				t.Fatal("missing text cursor")
			}
		}
		v.openSettings(keyAbout)
		tt.Advance(time.Second)
		tt.MoveTo(categoryPoint(t, tt, v.tr(keyVisitHome)()))
		tt.Frame()
		if tt.Cursor() != s.CursorPointer {
			t.Fatal("missing link cursor")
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
			v.progressButton("", v.tr(keyCheckAll), waiting.Get, nil).Style(controlStyle)
		}, 240, 72)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(true)
		tt.Frame()
		image := func() []byte { return bytes.Clone(tt.Image().Pix) }
		waiting.Set(true)
		tt.Frame()
		initial := image()
		// Frame advances 16 ms. Allow six more frames before the 120 ms delay.
		for range 6 {
			tt.Frame()
		}
		if !bytes.Equal(initial, image()) {
			t.Fatal("short task flicker")
		}
		tt.Advance(35 * time.Millisecond)
		if bytes.Equal(initial, image()) {
			t.Fatal("long task missing feedback")
		}
		waiting.Set(false)
		tt.Frame()
		normal := image()
		waiting.Set(true)
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
		waiting.Set(false)
		tt.Frame()
		tt.Advance(time.Second)
		if !bytes.Equal(normal, image()) {
			t.Fatal("stale feedback")
		}
	}
}
func TestCheckFocusAndPointer(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var disabled *ui.Signal[bool]
		clicks := 0
		tt := ui.NewTester(func() {
			l, d := themes()
			if dark {
				ui.Current().SetTheme(d)
			} else {
				ui.Current().SetTheme(l)
			}
			disabled = ui.NewSignal(false)
			ui.Column().Style(s.Padding(16), s.Background(s.Palette.Surface)).Children(func() {
				iconButton(iconAdd, func() string { return "add" }, func() { clicks++ }).Disabled(disabled)
			})
		}, 98, 80)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(true)
		tt.Frame()
		snapshot := func() []byte { tt.Advance(250 * time.Millisecond); return bytes.Clone(tt.Image().Pix) }
		normal := snapshot()
		rect, _ := tt.Find("add")
		tt.Key(0, ui.KeyTab)
		focus := snapshot()
		next, ok := tt.Find("add")
		if !ok || next == rect || (next.Y < rect.Y+rect.H && next.Y+next.H > rect.Y) {
			t.Fatal("tooltip overlaps add", rect, next)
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
		if !tt.Focused("add") || bytes.Equal(normal[:bottom], focus[:bottom]) || rect != next {
			t.Fatal("focus invisible or moved", rect, next)
		}
		tt.MoveTo(rect.Center())
		hover := snapshot()
		tt.Press(rect.Center(), 0)
		down := snapshot()
		tt.Release(ui.Point{X: 92, Y: 65})
		tt.Frame()
		disabled.Set(true)
		off := snapshot()
		tt.ClickAt(rect.Center())
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if bytes.Equal(hover, normal) || bytes.Equal(down, hover) || bytes.Equal(off, normal) || clicks != 0 {
			t.Fatal("feedback", bytes.Equal(hover, normal), bytes.Equal(down, hover), bytes.Equal(off, normal), clicks)
		}
	}
}

func TestDialogOrderAndEscape(t *testing.T) {
	tt, v := categoryFixture(t, false)
	for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
		tt.SetScale(scale)
		tt.Resize(820, 600)
		tt.Frame()
		v.categories.removing.Set(v.categories.list.Peek()[0])
		tt.Advance(time.Second)
		cancel := categoryPoint(t, tt, v.tr(keyCancel)())
		var remove ui.Point
		for _, n := range tt.Access().Nodes {
			if n.Label == v.tr(keyDeleteCategory)() && n.Role == ui.RoleButton {
				r := n.Bounds
				remove = ui.Point{X: float32(r.X + r.W/2), Y: float32(r.Y + r.H/2)}
			}
		}
		if (remove.X < cancel.X) != (runtime.GOOS == systemWindows) || math.Abs(float64(remove.Y-cancel.Y)) > 1 || cancel.Y > 584 || !tt.Focused(v.tr(keyCancel)()) {
			t.Fatal(scale, cancel, remove, tt.Focused(v.tr(keyCancel)()))
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		if v.categories.removing.Peek().ID != 0 {
			t.Fatal("escape")
		}
	}
}

func TestNavigationTabGroup(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.UseScreenReader()
	if err := tt.Focus(v.tr(pageLibrary)()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	if !tt.Focused(v.tr(pageDiagnostics)()) || v.page.Peek() != pageLibrary {
		t.Fatal("arrow should move focus without committing")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if v.page.Peek() != pageDiagnostics || !tt.Checked(v.tr(pageDiagnostics)()) {
		t.Fatal("selected state missing")
	}
	tt.Key(0, ui.KeyTab)
	if tt.Focused(v.tr(pageSettings)()) {
		t.Fatal("Tab trapped inside navigation")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(v.tr(pageDiagnostics)()) {
		t.Fatal("did not return to current tab")
	}
}

func TestTaskProgressAccessRange(t *testing.T) {
	tt, v := shellFixture(t)
	tt.UseScreenReader()
	v.page.Set(pageDownloads)
	task := downloader.Task{ID: "qa", Path: "progress.zip", Resource: downloader.Resource{Size: 100}, Transferred: 37, VerifiedBytes: 19}
	check := func(state string, expected float64) {
		t.Helper()
		task.State = state
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		tt.Frame()
		for _, n := range tt.Access().Nodes {
			if n.Role == ui.RoleProgress && n.Label == task.Path {
				if expected < 0 || n.Min != 0 || n.Max != 100 || n.Now != expected {
					t.Fatalf("%s got range %g..%g at %g", state, n.Min, n.Max, n.Now)
				}
				return
			}
		}
		if expected >= 0 {
			t.Fatalf("missing progress for %s", state)
		}
	}
	check(downloader.StateDownloading, 37)
	task.Transferred = 80
	check(downloader.StateDownloading, 80)
	check(downloader.StatePaused, 80)
	check(downloader.StateVerifying, 19)
	task.Resource.Size = -1
	check(downloader.StateDownloading, -1)
}

func TestWindowPreferences(t *testing.T) {
	var c *ui.Context
	var light *ui.Theme
	tt := ui.NewTester(func() {
		c = ui.Current()
		l, d := themes()
		light = l
		v := &desktopShell{light: l, dark: d, prefs: ui.NewSignal(app.Defaults())}
		v.watchAppearance(c)
		ui.Text("contrast")
	}, 360, 100)
	t.Cleanup(tt.Close)
	tt.SetDark(false)
	tt.Frame()
	for range 2 {
		tt.SetPreferences(ui.Preferences{HighContrast: true, TextScale: 1.25, ReduceMotion: true})
		tt.Frame()
		got := c.Theme()
		if got.FontSize != light.FontSize*1.25 || got.TextMuted == light.TextMuted || got.Accent != light.Accent || !c.Preferences().ReduceMotion {
			t.Fatal("contrast, motion or scale ignored")
		}
		tt.SetPreferences(ui.Preferences{})
		tt.Frame()
		if c.Theme().FontSize != light.FontSize || c.Theme().TextMuted != light.TextMuted {
			t.Fatal("system settings stuck")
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
	}, 820, 600)
	t.Cleanup(tt.Close)
	tt.SetReduceMotion(true)
	tt.Frame()
	c.prompt.Set(true)
	tt.Advance(time.Second)
	if !tt.Focused(v.tr(keyQuitKeep)()) {
		t.Fatal("unsafe default")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if c.prompt.Peek() || quit || c.confirmed {
		t.Fatal("Enter must keep downloads running")
	}
}

func TestTrayScopeCleanup(t *testing.T) {
	c := &windowControls{panelView: func() {}, quitting: true}
	var mounted *ui.Signal[bool]
	tt := ui.NewTester(func() {
		v := &desktopShell{window: ui.Current(), controls: c}
		mounted = ui.NewSignal(true)
		ui.Show(mounted.Get, v.watchTray)
	}, 320, 240)
	t.Cleanup(tt.Close)
	tt.Advance(2 * trayPollInterval)
	c.quitting = false
	tt.Advance(2 * trayPollInterval)
	mounted.Set(false)
	tt.Frame()
	if c.panelView != nil {
		t.Fatal("retained tray content")
	}
	tt.Advance(time.Hour)
}
