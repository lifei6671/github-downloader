package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Layout uses logical dimensions. MyGo has already accounted for display scale.
type pageLayout struct {
	width, height          float32 // inside the page margins, including the page heading
	margin, top, bottom    float32
	sidebar, settingsWidth float32
}

const settingsGap = 18

func titleExtent(window ui.Size, system float32) float32 {
	return max(system, dip60+min(float32(dip18), max(float32(dip0), (window.Height-dip800)*ratio0p18)))
}

func layoutFor(window ui.Size, titleHeight float32) pageLayout {
	l := pageLayout{margin: dip24, top: dip8, bottom: dip20, sidebar: dip232}
	switch {
	case window.Width < dip1080:
		l.margin, l.top, l.bottom = dip16, dip4, dip14
	case window.Width >= dip1440:
		l.margin, l.bottom = dip32, dip24
	}
	l.width = max(dip0, window.Width-dip2*l.margin)
	l.height = max(dip0, window.Height-titleExtent(window, titleHeight)-l.top-l.bottom)
	if l.width < dip1000 {
		l.sidebar = dip208
	}
	l.settingsWidth = max(dip0, l.width-l.sidebar-settingsGap)
	return l
}

// Reserve space for the card outlines inside each scrolling section.
func (l pageLayout) stackOverview() bool { return l.width-dip4 < dip960 }

func (l pageLayout) summaryHeight() float32 {
	return min(dip190, max(dip170, l.height*ratio0p19))
}

// Change tracks in place so focused controls and scroll views stay mounted.
func pairedColumns(two bool) s.Attr {
	if two {
		return s.Columns(s.Repeat(dip2, s.Fr(flexUnit)))
	}
	return s.Columns(s.Tracks(s.Fr(flexUnit)))
}

// Let MyGo hit the native scrollbar track all the way to the window edge.
// Move the original margins inside the viewport so content stays aligned.
func (l pageLayout) edgeScroll(width, right, bottom float32) s.Attr {
	gutter := l.margin + right
	return s.Of(s.Width(width+gutter), s.Padding(dip0, gutter, bottom, dip0))
}

func (v *desktopShell) scrollArea(settings bool) s.Attr {
	return s.Of(pageFill, s.Dynamic(func() s.Attr {
		l := v.layout.Get()
		width := l.width
		if settings {
			width = l.settingsWidth
		}
		return l.edgeScroll(width, dip0, dip0)
	}))
}

// Use the same reading area for release notes and application history.
// Override the native dialog width cap and let short documents size to content.
func readingWidth(size ui.Size) float32 {
	return min(size.Width-dip48, max(dip680, size.Width*ratio0p74))
}

// Search and market inspectors reserve room for their header actions.
func (v *desktopShell) wideInspector() s.Attr {
	return s.Dynamic(func() s.Attr {
		size := v.viewport.Get()
		width := min(size.Width-dip48, max(dip840, readingWidth(size)))
		return s.Of(s.Width(width), s.MaxWidth(width))
	})
}

func (v *desktopShell) readingDialog(motion s.Attr) s.Attr {
	return s.Of(motion, hairline, s.Background(s.Palette.Surface), s.Padding(dip20), s.Gap(dip12), s.Radius(dip20),
		s.Dynamic(func() s.Attr {
			size := v.viewport.Get()
			width := readingWidth(size)
			return s.Of(s.Width(width), s.MaxWidth(width), s.MaxHeight(readingHeight(size)))
		}))
}

func readingHeight(size ui.Size) float32 {
	return min(size.Height-dip72, max(dip490, size.Height*ratio0p8))
}

func (v *desktopShell) readingBody(chrome float32) s.Attr {
	return s.Of(insetScrollStyle, s.MinHeight(dip80), s.Dynamic(func() s.Attr {
		return s.MaxHeight(readingHeight(v.viewport.Get()) - chrome)
	}))
}
