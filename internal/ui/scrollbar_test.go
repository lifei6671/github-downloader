package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	barTestWidth    = testDIP240
	barTestHeight   = testDIP120
	barTestLong     = testDIP600
	barIdlePNG      = "scroll-idle.png"
	barHoverPNG     = "scroll-hover.png"
	barDragPNG      = "scroll-drag.png"
	barMenuPNG      = "scroll-menu.png"
	barPopupPNG     = "scroll-popup.png"
	barTablePNG     = "scroll-table.png"
	barTableHeading = "| Component | Package | Version | Platform | Architecture |\n|---|---|---|---|---|\n"
	barTableRow     = "| Downloader | example.zip | v1.2.3 | Windows | amd64 |\n"
	barFirstColumn  = "Component"
)

func barFixture(t *testing.T, build func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(white)).Children(build)
	}, barTestWidth, barTestHeight)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return tt
}

func barPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, name), tt.Image())
	}
}

func TestScrollbarKeepsWidthWhenDraggingOutside(t *testing.T) {
	tt := barFixture(t, func() {
		scrollView().Style(pageFill).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(barTestLong), s.NoShrink(true))
		})
	})
	// Compare the thumb with its track, away from the rounded ends.
	width := func(y int) int {
		img := tt.Image()
		count := emptyCount
		for x := barTestWidth - scrollTrack; x < barTestWidth; x++ {
			if img.RGBAAt(x, y).R < img.RGBAAt(x, barTestHeight*ratio0p5).R {
				count++
			}
		}
		return count
	}
	from := ui.Point{X: barTestWidth - dip6, Y: dip12}
	tt.MoveTo(from)
	tt.Press(from, noModifiers)
	pressed := width(dip12)
	outside := ui.Point{X: from.X + dip20, Y: barTestHeight + dip20}
	tt.MoveTo(outside)
	tt.Frame()
	if got := width(barTestHeight - dip12); pressed == emptyCount || got != pressed {
		t.Fatal(pressed, got)
	}
	tt.Release(outside)
	tt.Frame()
	if got := width(barTestHeight - dip12); got != emptyCount {
		t.Fatal(got)
	}
}

func TestScrollbarVisibilityAndDrag(t *testing.T) {
	state := ui.NewScrollState()
	var content ui.Element
	tt := barFixture(t, func() {
		scrollView().TrackScroll(state).Style(pageFill).Children(func() {
			content = ui.Box().Style(s.Width(s.Fill), s.Height(barTestLong), s.NoShrink(true))
		})
		ui.Box().Style(s.Height(dip24), s.NoShrink(true))
	})
	edge := ui.Point{X: barTestWidth - scrollTrack*ratio0p5, Y: dip12}
	center := ui.Point{X: barTestWidth * ratio0p5, Y: edge.Y}
	outside := ui.Point{X: center.X, Y: barTestHeight - dip12}
	ink := func() uint8 { return tt.Image().RGBAAt(int(edge.X), int(edge.Y)).R }
	tt.MoveTo(outside)
	hidden := ink()
	tt.MoveTo(center)
	tt.Advance(time.Second)
	rest := ink()
	barPreview(t, tt, barIdlePNG)
	if hidden <= rest {
		t.Fatal(hidden, rest)
	}
	tt.SendScroll(center, ui.ScrollEvent{DY: dip12, Precise: true})
	tt.Advance(time.Second)
	if ink() >= hidden || state.Y() <= dip0 {
		t.Fatal(ink(), state.Y())
	}
	tt.MoveTo(outside)
	if ink() != hidden {
		t.Fatal(ink(), hidden)
	}
	tt.MoveTo(edge)
	hover := ink()
	barPreview(t, tt, barHoverPNG)
	if hover >= rest || content.Bounds().W != barTestWidth {
		t.Fatal(hover, rest, content.Bounds())
	}
	tt.Press(edge, noModifiers)
	tt.Frame()
	barPreview(t, tt, barDragPNG)
	if ink() >= hover {
		t.Fatal(ink(), hover)
	}
	edge.Y += barTestHeight
	tt.MoveTo(edge)
	tt.Release(edge)
	tt.Frame()
	if state.Y() != state.MaxY() {
		t.Fatal(state.Y(), state.MaxY())
	}
}

func TestScrollbarDarkPopup(t *testing.T) {
	var panel, first ui.Element
	tt := ui.NewTester(func() {
		_, dark := themes()
		ui.Current().SetTheme(dark)
		trigger := ui.Button(testV1).Style(s.Width(dip90), s.Height(dip30))
		ui.PopoverBase(trigger, ui.NewSignal(true), func(el ui.Element) {
			panel = menuScroll(glassMenuPanel(el)).Style(s.Width(dip200), s.MaxHeight(barTestHeight), s.Overflow(s.Scroll))
			for i := firstIndex; i < visibleReleaseRows; i++ {
				item := ui.Button(testOlderRelease).Style(menuItemStyle, s.Width(s.Fill), s.Height(dip34))
				if i == firstIndex {
					first = item
				}
			}
		})
	}, barTestWidth, testDIP200)
	defer tt.Close()
	tt.SetReduceMotion(true)
	tt.Frame()
	tt.Frame()
	box, before := panel.Bounds(), first.Bounds()
	from := ui.Point{X: box.X + box.W - dip5, Y: box.Y + dip20}
	to := ui.Point{X: from.X, Y: from.Y + dip50}
	tt.MoveTo(from)
	tt.Frame()
	barPreview(t, tt, barPopupPNG)
	tt.Press(from, noModifiers)
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	tt.Frame()
	if first.Bounds().Y >= before.Y {
		t.Fatal(box, before, first.Bounds())
	}
}

func TestScrollbarVisibilityFollowsEachViewport(t *testing.T) {
	tt := barFixture(t, func() {
		menuScroll(ui.ScrollView()).Style(s.Width(s.Fill), s.Height(barTestHeight*ratio0p5)).Children(func() {
			ui.Box().Style(s.Height(barTestLong), s.NoShrink(true))
		})
		horizontalScroll(ui.Row()).Style(s.Width(s.Fill), s.Height(barTestHeight*ratio0p5)).Children(func() {
			ui.Box().Style(s.Width(barTestLong), s.NoShrink(true))
		})
	})
	check := func(y float32, vertical bool) {
		t.Helper()
		tt.MoveTo(ui.Point{X: barTestWidth * ratio0p5, Y: y})
		tt.Advance(time.Second)
		img := tt.Image()
		menu := img.RGBAAt(barTestWidth-dip6, dip12).R
		row := img.RGBAAt(dip12, barTestHeight-dip6).R
		if menu == row || (menu < row) != vertical {
			t.Fatal(y, menu, row)
		}
	}
	check(dip24, true)
	check(barTestHeight-dip24, false)
	check(dip24, true)
}

func TestMenuScrollbarThumbAndTravel(t *testing.T) {
	box := ui.Rect{W: barTestWidth, H: barTestHeight}
	st := scrollbarStyle(ui.LightTheme(), false)
	short := overlayBar(box, ui.Vertical, dip0, dip6, st)
	start, length := short.Thumb()
	long := overlayBar(box, ui.Vertical, dip0, barTestLong, st)
	_, minimum := long.Thumb()
	if length > box.H*menuThumbLimit || minimum != dip24 || length <= minimum {
		t.Fatal(length, minimum)
	}
	var item ui.Element
	tt := barFixture(t, func() {
		menuScroll(ui.ScrollView()).Style(pageFill).Children(func() {
			item = ui.Box().Style(s.Height(barTestHeight+dip6), s.Width(s.Fill), s.NoShrink(true))
		})
	})
	tt.MoveTo(box.Center())
	barPreview(t, tt, barMenuPNG)
	from := ui.Point{X: box.W - dip1, Y: start + length*ratio0p5}
	to := ui.Point{X: from.X, Y: from.Y + box.H - length}
	tt.MoveTo(from)
	tt.Press(from, noModifiers)
	tt.MoveTo(to)
	tt.Frame()
	tt.Release(to)
	tt.Frame()
	if item.Bounds().Y != -dip6 || item.Bounds().W != box.W {
		t.Fatal(item.Bounds())
	}
	tt.MoveTo(to)
	tt.Press(to, noModifiers)
	tt.MoveTo(from)
	tt.Release(from)
	tt.Frame()
	if item.Bounds().Y != dip0 {
		t.Fatal(item.Bounds())
	}
}

func TestHorizontalScrollbarFollowsVisibleBottom(t *testing.T) {
	var content, outer ui.Element
	tt := barFixture(t, func() {
		outer = scrollView().Style(pageFill)
		outer.Children(func() {
			horizontalScroll(ui.Column()).Style(s.Width(s.Fill), s.Height(barTestLong), s.NoShrink(true)).Children(func() {
				content = ui.Box().Style(s.Width(barTestLong), s.Height(barTestLong), s.NoShrink(true))
			})
		})
	})
	tt.MoveTo(ui.Point{X: dip30, Y: dip30})
	outer.ScrollTo(dip0, testDIP200)
	tt.Frame()
	tt.Frame()
	from := ui.Point{X: dip24, Y: barTestHeight - dip6}
	to := ui.Point{X: barTestWidth - dip20, Y: from.Y}
	img := tt.Image()
	if img.RGBAAt(int(from.X), int(from.Y)) == img.RGBAAt(int(to.X), int(to.Y)) {
		t.Fatal(from, to, content.Bounds())
	}
	tt.MoveTo(from)
	tt.Frame()
	tt.Press(from, noModifiers)
	tt.MoveTo(to)
	tt.Frame()
	tt.Release(to)
	tt.Frame()
	if r := content.Bounds(); r.X != barTestWidth-barTestLong || r.Y != -testDIP200 {
		t.Fatal(r)
	}
	tt.MoveTo(to)
	tt.Press(to, noModifiers)
	tt.MoveTo(from)
	tt.Release(from)
	tt.Frame()
	if r := content.Bounds(); r.X != dip0 || r.Y != -testDIP200 {
		t.Fatal(r)
	}
}

func TestReleaseTableScrollbar(t *testing.T) {
	tt := barFixture(t, func() {
		scrollView().Style(pageFill).Children(func() {
			v := &desktopShell{}
			v.markdownNotes(func() string { return barTableHeading + strings.Repeat(barTableRow, dip12) })
		})
	})
	tt.MoveTo(ui.Point{X: dip30, Y: dip30})
	barPreview(t, tt, barTablePNG)
	from := ui.Point{X: dip24, Y: barTestHeight - dip6}
	to := ui.Point{X: barTestWidth - dip20, Y: from.Y}
	before, found := tt.Find(barFirstColumn)
	if !found {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(from)
	tt.Frame()
	tt.Press(from, noModifiers)
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	tt.Frame()
	if after, ok := tt.Find(barFirstColumn); ok && after.X >= before.X {
		t.Fatal(before, after)
	}
}
