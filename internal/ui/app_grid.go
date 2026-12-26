package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	appGridBatchSize   = 30
	appGridPreloadRows = 2
)

func (v *desktopShell) appGridWidth() float32 {
	w := v.layout.Get().width
	if !v.categories.narrow() {
		w -= categoryRailWidth + categoryRailGap
	}
	return w
}

func (v *desktopShell) appGridColumns() int {
	return max(singleColumn, int((v.appGridWidth()+appCellGap)/(appCellWidth+appCellGap)))
}

func (v *desktopShell) appGridArea() s.Attr {
	return s.Of(pageFill, s.Gap(appCellGap), s.Dynamic(func() s.Attr {
		area := v.layout.Get().edgeScroll(v.appGridWidth(), dip0, dip0)
		// Header heights vary by page and platform. Keep the fourth row
		// out of the initial viewport, then use all available extra height.
		if v.viewport.Get().Height <= defaultWindowHeight && v.appGridColumns() == defaultAppColumns {
			return s.Of(area, s.MaxHeight(defaultGridHeight))
		}
		return area
	}))
}

// Only bound the slice passed to GridView. Search, sorting and bulk actions
// always work on the complete snapshot.
type appGridPages struct {
	scroll *ui.ScrollState
	limit  *ui.Signal[int]
	fit    int
}

func newAppGridPages() *appGridPages {
	return &appGridPages{scroll: ui.NewScrollState(), limit: ui.NewSignal(appGridBatchSize)}
}

func (p *appGridPages) include(index int) {
	if index >= p.limit.Peek() {
		p.limit.Set((index/appGridBatchSize + indexStep) * appGridBatchSize)
	}
}

func (p *appGridPages) restore(limit int) {
	p.limit.Set(max(appGridBatchSize, limit))
	p.include(p.fit)
}

func (p *appGridPages) track(grid ui.Element, v *desktopShell) {
	verticalScroll(grid.TrackScroll(p.scroll))
	size := grid.Size()
	type viewport struct{ fit, end int }
	ui.Watch(func() viewport {
		height := size.Get().Height
		if height <= dip0 {
			return viewport{}
		}
		cols := v.appGridColumns()
		// A large window may fit the whole batch without a scrollbar.
		fit := int((height+appCellGap)/appCellPitch) * cols
		y := p.scroll.Y()
		if y <= dip0 {
			return viewport{fit, fit}
		}
		rows := int((y + height + appCellGap) / appCellPitch)
		return viewport{fit, (rows + appGridPreloadRows) * cols}
	}, func(now, _ viewport) {
		p.fit = now.fit
		p.include(now.end)
	})
}
