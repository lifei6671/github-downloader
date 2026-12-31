package ui

import (
	"context"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	introImageHeight   = 300
	introPreviewMargin = 72
	introZoomStep      = 1.2
	introMaxZoom       = 6
	introCountFormat   = "%d / %d"
	// About 16 MiB of RGBA pixels, independent of compressed file size.
	introThumbnailPixels = 4 << 20
)

type introImageMode uint8

const (
	introImageAuto introImageMode = iota
	introImageCached
	introImageManual
	introImagePreview
)

type introThumbnail struct {
	file   string
	bitmap *ui.Bitmap
}

type introGallery struct {
	page     *introPage
	doc      *introDocument
	pictures []introPicture
	indices  map[int]int
	active   *ui.Signal[int]
	open     *ui.Signal[bool]
	budget   readme.ThumbnailBudget
	thumbs   []introThumbnail
}

// A gallery belongs to one document revision and theme. Only its UI
// thread touches this short list, with the most recent bitmap first.
func (g *introGallery) cached(file string) *ui.Bitmap {
	for i, thumb := range g.thumbs {
		if thumb.file == file {
			copy(g.thumbs[singleItem:i+singleItem], g.thumbs[:i])
			g.thumbs[firstIndex] = thumb
			return thumb.bitmap
		}
	}
	return nil
}

func (g *introGallery) remember(file string, bitmap *ui.Bitmap) *ui.Bitmap {
	// Multiple visible references may have finished the same request.
	if previous := g.cached(file); previous != nil {
		return previous
	}
	g.thumbs = slices.Insert(g.thumbs, firstIndex, introThumbnail{file, bitmap})
	remaining := introThumbnailPixels
	for i, thumb := range g.thumbs {
		w, h := thumb.bitmap.Size()
		remaining -= w * h
		if i >= readme.AutoImages || remaining < emptyCount {
			g.thumbs = slices.Delete(g.thumbs, i, len(g.thumbs))
			break
		}
	}
	return bitmap
}

func newIntroGallery(p *introPage, d *introDocument, dark bool) *introGallery {
	g := &introGallery{page: p, doc: d, active: ui.NewSignal(firstIndex), open: ui.NewSignal(false)}
	g.indices = make(map[int]int)
	for index, src := range d.pictures {
		if pic := src.forTheme(dark); pic.file != emptyString {
			g.indices[index] = len(g.pictures)
			g.pictures = append(g.pictures, pic)
		}
	}
	if len(g.pictures) > emptyCount {
		ui.OnCleanup(func() { g.thumbs = nil })
		if p.host.preview != nil {
			p.host.preview(g.open, func() {
				ui.DynamicOn(g.active.Get, func(n int) {
					retry := ui.NewSignal(false)
					ui.DynamicOn(retry.Get, func(bool) {
						g.image(n, introImagePreview, p.host.imageFailure, func(bitmap *ui.Bitmap) {
							ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).OnClick(func() { g.open.Set(false) })
						}, func() {
							ui.Button(p.host.text(keyIntroLoad)).Style(controlStyle).OnClick(func() { retry.Set(!retry.Peek()) })
						})
					})
				})
			})
		} else {
			ui.Dialog(g.open, g.preview)
		}
	}
	return g
}

func (g *introGallery) thumbnail(index int) {
	n, visible := g.indices[index]
	if !visible {
		return
	}
	pic, v := g.pictures[n], g.page.host
	retry := ui.NewSignal(firstIndex)
	ready := ui.NewSignal(false)
	label := func() string {
		if pic.alt != emptyString {
			return pic.alt
		}
		return v.text(keyIntroImage)
	}
	var area ui.Element
	// Keep dimensions even after eviction.
	dimensions := ui.NewSignal(ui.Size{})
	manual := ui.NewSignal(false)
	column := ui.Column().Style(s.Width(s.Fill), s.Gap(dip4), s.Align(s.Center))
	size := column.Size()
	column.Children(func() {
		area = ui.Button(emptyString).Label(label).Tooltip(label).Style(quietButtonStyle, s.Padding(dip0), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			image := dimensions.Get()
			width := size.Get().Width
			if pic.percent {
				width *= float32(min(pic.width, percentScale)) / percentScale
			} else if pic.width > emptyCount {
				width = min(width, float32(pic.width))
			} else if image.Width > dip0 {
				width = min(width, image.Width)
				// Leave room below an unsized cover for the first lines of the README.
				if n == firstIndex && image.Height > dip320 {
					width = min(width, dip320*image.Width/image.Height)
				}
			}
			if manual.Get() {
				return s.Of(s.Width(width), s.Height(dip44), s.Background(insetColor))
			}
			if image.Width == dip0 {
				return s.Of(s.Width(width), s.Height(introImageHeight), s.Background(insetColor))
			}
			return s.Of(s.Width(width), s.Height(width*image.Height/image.Width))
		})).OnClick(func() {
			if ready.Peek() {
				g.active.Set(n)
				g.open.Set(true)
			} else {
				retry.Set(retry.Peek() + singleItem)
			}
		})
		if pic.link != emptyString && g.doc.book.ResolvePicture(pic.link) != pic.file {
			iconButton(iconExternalLink, func() string { return v.text(keyIntroImageLink) }, func() { g.page.open(g.doc.book, pic.link) }).Style(
				s.Position(s.Absolute), s.Top(dip6), s.Right(dip6), s.Background(panelColor), s.TextColor(accentText))
		}
	})
	shown := area.InView(ui.InViewOptions{})
	showLoad := func() {
		manual.Set(true)
		if pic.alt != emptyString {
			ui.Text(pic.alt).Style(captionStyle, s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
		}
		ui.Text(v.text(keyIntroLoad)).Style(captionStyle, s.TextColor(accentText), s.Shrink(dip0))
	}
	area.Children(func() {
		ui.Show(shown.Get, func() {
			// When cached text is revalidated, retry missing thumbnails
			// without replacing the document or reloading ready images.
			ui.DynamicOn(func() bool { return g.page.book.Get().Stale }, func(stale bool) {
				ui.DynamicOn(retry.Get, func(attempt int) {
					ready.Set(false)
					mode := introImageAuto
					var report func(error)
					if attempt != firstIndex {
						mode = introImageManual
						report = v.imageFailure
					} else if stale {
						mode = introImageCached
					}
					g.image(n, mode, report, func(b *ui.Bitmap) {
						w, h := b.Size()
						manual.Set(false)
						dimensions.Set(ui.Size{Width: float32(w), Height: float32(h)})
						ready.Set(true)
						ui.Image(b).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
					}, showLoad)
				})
			})
		})
	})
}

func (g *introGallery) acceptPicture(file string, large bool, data readme.PictureData, result *ui.Bitmap) *ui.Bitmap {
	// An expired local preview must not suppress its online check.
	if !large && !data.Stale {
		return g.remember(file, result)
	}
	return result
}

func (g *introGallery) image(n int, mode introImageMode, report func(error), show func(*ui.Bitmap), fail func()) {
	v, b := g.page.host, *g.page.book.Peek()
	file := g.pictures[n].file
	large := mode == introImagePreview
	if !large {
		if cached := g.cached(file); cached != nil {
			if v.service.Valid(b) {
				show(cached)
			}
			return
		}
	}
	ctx, cancel := context.WithCancel(g.page.ctx)
	ui.OnCleanup(cancel)
	loading := ui.NewSignal(true)
	bitmap := ui.NewSignal[*ui.Bitmap](nil)
	v.background(func() {
		var data readme.PictureData
		var err error
		switch mode {
		case introImageCached:
			data, err = v.service.CachedThumbnail(ctx, b, file, readme.MaxPictureBytes)
		case introImageAuto:
			data, err = v.service.AutoThumbnail(ctx, b, file, &g.budget)
		default:
			data, err = v.service.Image(ctx, b, file, large, readme.MaxPictureBytes)
		}
		if ctx.Err() != nil {
			return
		}
		var result *ui.Bitmap
		if err == nil {
			result = ui.NewBitmap(data.Image)
		}
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			if !v.service.Valid(b) {
				g.open.Set(false)
				return
			}
			if result != nil {
				result = g.acceptPicture(file, large, data, result)
			}
			bitmap.Set(result)
			loading.Set(false)
			if err != nil && report != nil {
				report(err)
			}
		})
	})
	ui.DynamicOn(loading.Get, func(wait bool) {
		if wait {
			if large || g.page.v == nil {
				ui.Spinner()
			} else {
				g.page.v.progressOverlay(loading.Get, buttonProgressDelay)
			}
			return
		}
		if data := bitmap.Peek(); data != nil {
			show(data)
		} else {
			fail()
		}
	})
}

func (g *introGallery) preview(panel ui.Element) {
	v := g.page.v
	count := len(g.pictures)
	panel.Style(panelStyle, s.Padding(dip14), s.Gap(dip10), s.Dynamic(func() s.Attr {
		size := v.viewport.Get()
		return s.Of(s.Width(size.Width-introPreviewMargin), s.Height(size.Height-introPreviewMargin))
	}))
	zoom := ui.NewSignal(float32(nativeScale))
	x, y := ui.NewSignal(float32(dip0)), ui.NewSignal(float32(dip0))
	reset := func() { zoom.Set(nativeScale); x.Set(dip0); y.Set(dip0) }
	move := func(by int) { reset(); g.active.Set((g.active.Peek() + by + count) % count) }
	prev, next := func() { move(-singleItem) }, func() { move(singleItem) }
	line(func() {
		if count > singleItem {
			ui.Shortcut(noModifiers, ui.KeyLeft, prev)
			ui.Shortcut(noModifiers, ui.KeyRight, next)
			ui.Button(v.tr(keyIntroPrevious)).Style(quietButtonStyle).OnClick(prev)
			ui.Text(func() string { return fmt.Sprintf(introCountFormat, g.active.Get()+singleItem, count) }).Style(captionStyle)
			ui.Button(v.tr(keyIntroNext)).Style(quietButtonStyle).OnClick(next)
		}
		space()
		iconButton(iconExternalLink, v.tr(keyIntroFile), func() {
			g.page.openFile(g.doc.book, g.pictures[g.active.Peek()].file)
		})
		ui.Button(v.tr(keyIntroFit)).Style(quietButtonStyle).OnClick(reset)
		iconButton(iconClose, v.tr(keyDismiss), func() { g.open.Set(false) })
	})
	var start ui.Point
	dragging := false
	area := ui.Box().Style(pageFill, s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center))
	area.OnScroll(func(ev ui.ScrollEvent) bool {
		z := zoom.Peek()
		if ev.DY < dip0 {
			z *= introZoomStep
		} else if ev.DY > dip0 {
			z /= introZoomStep
		}
		if z <= nativeScale {
			reset()
		} else {
			zoom.Set(min(z, introMaxZoom))
		}
		return true
	}).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			dragging = true
			start = e.Window
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		case ui.PointerMove:
			if dragging && zoom.Peek() > nativeScale {
				bounds := area.LayoutBounds()
				span := (zoom.Peek() - nativeScale) / centerDivisor
				x.Set(max(-span*bounds.W, min(span*bounds.W, x.Peek()+e.Window.X-start.X)))
				y.Set(max(-span*bounds.H, min(span*bounds.H, y.Peek()+e.Window.Y-start.Y)))
				start = e.Window
			}
		}
	})
	area.Children(func() {
		ui.DynamicOn(g.active.Get, func(n int) {
			retry := ui.NewSignal(false)
			ui.DynamicOn(retry.Get, func(_ bool) {
				g.image(n, introImagePreview, nil, func(b *ui.Bitmap) {
					ui.Image(b).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr { return s.Of(s.Scale(zoom.Get()), s.Translate(x.Get(), y.Get())) }))
				}, func() { ui.Button(v.tr(keyIntroLoad)).Style(controlStyle).OnClick(func() { retry.Set(!retry.Peek()) }) })
			})
		})
	})
}
