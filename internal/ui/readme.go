package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyIntro            = "intro"
	keyIntroOriginal    = "intro_original"
	keyIntroTranslation = "intro_translation"
	keyIntroTranslate   = "intro_translate"
	keyIntroGoogle      = "intro_google"
	keyIntroMicrosoft   = "intro_microsoft"
	keyIntroEngine      = "intro_engine"
	keyIntroMachine     = "intro_machine"
	keyIntroLanguage    = "intro_language"
	keyIntroDefault     = "intro_default"
	keyIntroCN          = "intro_cn"
	keyIntroZH          = "intro_zh"
	keyIntroTW          = "intro_tw"
	keyIntroLoading     = "intro_loading"
	keyIntroProgress    = "intro_progress"
	keyIntroMissing     = "intro_missing"
	keyIntroError       = "intro_error"
	keyIntroLarge       = "intro_large"
	keyIntroLimited     = "intro_limited"
	keyIntroRevoked     = "intro_revoked"
	keyIntroFailed      = "intro_failed"
	keyIntroCached      = "intro_cached"
	keyIntroImage       = "intro_image"
	keyIntroLoad        = "intro_load"
	keyIntroPrevious    = "intro_previous"
	keyIntroNext        = "intro_next"
	keyIntroFit         = "intro_fit"
	keyClearIntro       = "clear_intro"
	introGitBlob        = "/blob/"
	// Visible README column on a wide GitHub repository overview.
	introReadingWidth = 838
)

type introEntry uint8

const (
	introLibrary introEntry = iota
	introMarket
	introSearch
)

type introPage struct {
	embedded, localOnly            bool
	description                    func() string
	v                              *desktopShell
	ctx                            context.Context
	cancel                         context.CancelFunc
	translation                    context.CancelFunc
	request                        readme.Request
	doc                            *ui.Signal[*introDocument]
	notice, progress               *ui.Signal[string]
	translated                     *ui.Signal[*introRendering]
	engine                         *ui.Signal[network.Translator]
	busy, working, showTranslation *ui.Signal[bool]
	scroll                         *ui.ScrollState
	pendingRatio                   *float32
	offsets                        map[string]float32
}

func (v *desktopShell) introduction(tab *ui.Signal[string], id int64, repo string, source introEntry, description func() string) {
	embedded := source != introSearch
	if v.app == nil || v.app.Introductions == nil || repo == emptyString {
		return
	}
	p := &introPage{
		v: v, embedded: embedded, localOnly: source == introLibrary, description: description, request: readme.Request{Target: readme.Target{ID: id, Repo: repo}},
		doc: ui.NewSignal[*introDocument](nil), engine: ui.NewSignal(network.Google),
		translated: ui.NewSignal[*introRendering](nil),
		progress:   ui.NewSignal(emptyString), notice: ui.NewSignal(emptyString),
		busy: ui.NewSignal(false), working: ui.NewSignal(false), showTranslation: ui.NewSignal(false),
		scroll: ui.NewScrollState(), offsets: map[string]float32{},
	}
	activeTab := keyIntro
	if embedded {
		activeTab = keyAppDetails
	}
	ui.Show(func() bool { return tab.Get() == activeTab }, func() {
		ui.DynamicOn(func() uint64 {
			if v.account.state != nil {
				return v.account.state.Get().Generation
			}
			return unsetID
		}, func(_ uint64) {
			ctx, stop := context.WithCancel(v.ctx)
			p.ctx = ctx
			p.doc.Set(nil)
			ui.OnCleanup(func() { p.remember(); stop(); p.stopTranslation() })
			p.load(p.request.Path, false)
			box := ui.Column().Style(pageFill, s.Gap(dip8))
			if embedded {
				box.Style(s.Padding(dip0, dip18, dip14), s.Gap(dip14))
			}
			box.Children(p.view)
		})
	})
}

func (p *introPage) remember() {
	if d := p.doc.Peek(); d != nil {
		p.offsets[d.book.Path] = ui.Untrack(p.scroll.Y)
	}
}

func (p *introPage) stopTranslation() {
	if p.translation != nil {
		p.translation()
		p.translation = nil
	}
	p.working.Set(false)
	p.progress.Set(emptyString)
}

func (p *introPage) load(file string, refresh bool) {
	p.remember()
	if p.cancel != nil {
		p.cancel()
	}
	p.stopTranslation()
	p.busy.Set(true)
	p.notice.Set(emptyString)
	ctx, cancel := context.WithCancel(p.ctx)
	p.cancel = cancel
	req := p.request
	req.Path = file
	req.Refresh = refresh
	svc := p.v.app.Introductions
	localOnly := p.localOnly
	p.v.background(func() {
		if ctx.Err() != nil {
			return
		}
		publish := func(b readme.Book, final bool) {
			if ctx.Err() != nil {
				return
			}
			d := parseIntro(b)
			d.original = d.render(nil)
			p.v.post(func() {
				if ctx.Err() != nil {
					return
				}
				if !svc.Valid(b) {
					p.busy.Set(false)
					p.notice.Set(keyIntroRevoked)
					return
				}
				old := p.doc.Peek()
				same := old != nil && old.book.Path == b.Path && old.book.Digest == b.Digest && old.book.Ref == b.Ref
				if !same {
					p.showTranslation.Set(false)
					p.translated.Set(nil)
				}
				p.request.Target = b.Target
				p.request.Path = file
				if file != emptyString {
					p.request.Path = b.Path
				}
				if final && b.Stale && !localOnly {
					p.notice.Set(keyIntroError)
				}
				p.doc.Set(d)
				if !same {
					p.pendingRatio = nil
					p.scroll.ScrollTo(dip0, p.offsets[b.Path])
				}
				if final {
					p.busy.Set(false)
				}
			})
		}
		cached, e := svc.Cached(ctx, req)
		if cached.Text != emptyString {
			publish(cached, localOnly || !cached.Stale)
			if localOnly || !cached.Stale {
				return
			}
		}
		if localOnly && e == nil {
			p.v.post(func() {
				if ctx.Err() == nil {
					p.busy.Set(false)
				}
			})
			return
		}
		if e == nil {
			var b readme.Book
			b, e = svc.Load(ctx, req, inspectIntro)
			if e == nil {
				publish(b, true)
				return
			}
		}
		p.v.post(func() {
			if ctx.Err() != nil {
				return
			}
			p.busy.Set(false)
			if errors.Is(e, readme.ErrRevoked) || file == emptyString && errors.Is(e, readme.ErrMissing) {
				p.doc.Set(nil)
				p.translated.Set(nil)
			}
			p.notice.Set(introError(e, keyIntroError))
		})
	})
}

func introError(e error, otherwise string) string {
	switch {
	case errors.Is(e, readme.ErrLarge), errors.Is(e, network.ErrSubscriptionPageSize):
		return keyIntroLarge
	case errors.Is(e, readme.ErrMissing):
		return keyIntroMissing
	case errors.Is(e, readme.ErrRevoked):
		return keyIntroRevoked
	case errors.Is(e, readme.ErrStale):
		return keyIntroError
	case errors.Is(e, network.ErrBudget), errors.Is(e, readme.ErrLimited):
		return keyIntroLimited
	}
	return otherwise
}

// Keep the same reading position when translated paragraphs reflow.
func (p *introPage) toggleTranslation(show bool) {
	if maxY := ui.Untrack(p.scroll.MaxY); maxY > dip0 {
		ratio := ui.Untrack(p.scroll.Y) / maxY
		p.pendingRatio = &ratio
	}
	p.showTranslation.Set(show)
}

func (p *introPage) translate() {
	if p.working.Peek() {
		p.stopTranslation()
		return
	}
	if p.translated.Peek() != nil {
		p.toggleTranslation(!p.showTranslation.Peek())
		return
	}
	d := p.doc.Peek()
	if d == nil || p.busy.Peek() {
		return
	}
	p.stopTranslation()
	if p.notice.Peek() == keyIntroFailed {
		p.notice.Set(emptyString)
	}
	ctx, stop := context.WithCancel(p.ctx)
	p.translation = stop
	engine := p.engine.Peek()
	svc := p.v.app.Introductions
	p.working.Set(true)
	p.v.background(func() {
		result, e := svc.Translate(ctx, d.book, engine, d.text, func(n, total int) {
			p.v.post(func() {
				if ctx.Err() == nil {
					p.progress.Set(fmt.Sprintf(p.v.tr(keyIntroProgress)(), n, total))
				}
			})
		})
		var rendered *introRendering
		if e == nil {
			rendered = d.render(result)
		}
		p.v.post(func() {
			if ctx.Err() != nil || p.doc.Peek() != d {
				return
			}
			p.stopTranslation()
			if !svc.Valid(d.book) {
				p.doc.Set(nil)
				p.notice.Set(keyIntroRevoked)
				return
			}
			if e != nil {
				key := introError(e, keyIntroFailed)
				if p.embedded && key == keyIntroFailed {
					p.notice.Set(key)
				} else {
					p.v.toastError(keyIntroFailed, p.v.tr(key)())
				}
				return
			}
			p.translated.Set(rendered)
			p.toggleTranslation(true)
		})
	})
}

func (p *introPage) controls(d *introDocument) {
	v := p.v
	style := s.Height(dip28)
	translateStyle := s.Of(controlStyle, style, s.FontSize(fontSize12), s.TextColor(accentText))
	if p.embedded {
		style = detailAction
		translateStyle = s.Of(detailAction, s.TextColor(accentText), s.BorderColor(accentText.Alpha(ratio0p5)), s.Background(insetColor))
	}
	if d != nil && len(d.book.Options) > singleItem {
		selector := ui.NewSignal(d.book.Path)
		var keys []string
		labels := map[string]string{}
		names := []string{keyIntroCN, keyIntroZH, keyIntroTW, keyIntroDefault}
		used := map[readme.Language]bool{}
		for _, o := range d.book.Options {
			if int(o.Lang) >= len(names) {
				continue
			}
			keys = append(keys, o.Path)
			labels[o.Path] = names[o.Lang]
			if used[o.Lang] {
				labels[o.Path] = emptyString
			}
			used[o.Lang] = true
		}
		choiceSelect(v, selector, keys, keyIntroLanguage, func(f string) string {
			if labels[f] == emptyString {
				return f
			}
			return v.tr(labels[f])()
		}).Style(style, s.MaxWidth(dip180)).Disabled(p.busy.Get)
		ui.Watch(selector.Get, func(f, _ string) {
			if f != d.book.Path {
				selector.Set(d.book.Path)
				p.localOnly = false
				p.load(f, false)
			}
		})
	}
	if d != nil && len(d.text) > emptyCount {
		choiceSelect(v, p.engine, []network.Translator{network.Google, network.Microsoft}, keyIntroEngine, func(e network.Translator) string {
			if e == network.Google {
				return v.tr(keyIntroGoogle)()
			}
			return v.tr(keyIntroMicrosoft)()
		}).Style(style)
		ui.Button(func() string {
			switch {
			case p.notice.Get() == keyIntroFailed:
				return v.tr(keyDetailRetry)()
			case p.working.Get():
				return v.tr(keyCancel)()
			case p.showTranslation.Get():
				return v.tr(keyIntroOriginal)()
			case p.translated.Get() != nil:
				return v.tr(keyIntroTranslation)()
			default:
				return v.tr(keyIntroTranslate)()
			}
		}).Style(translateStyle).Disabled(p.busy.Get).OnClick(p.translate)
		ui.Show(p.showTranslation.Get, func() {
			ui.Text(v.tr(keyIntroMachine)).Style(badgeStyle(s.Palette.Success, pair(hexD8F5E5, hex123C31)))
		}, func() {
			ui.Text(p.progress.Get).Style(captionStyle).Hidden(func() bool { return p.progress.Get() == emptyString })
		})
	}
}

func (p *introPage) view() {
	ui.Show(func() bool { return p.busy.Get() && p.doc.Get() == nil }, p.loading, p.reader)
}

func (p *introPage) loading() {
	v := p.v
	// Disk hits should not flash a placeholder before the first paragraph.
	visible := ui.NewSignal(false)
	ui.OnCleanup(v.window.After(buttonProgressDelay, func() { visible.Set(true) }))
	ui.Show(visible.Get, func() {
		ui.Column().Style(pageFill, s.MaxWidth(introReadingWidth), s.AlignSelf(s.Center), s.Gap(dip12), s.Overflow(s.Clip), s.Padding(dip12, dip0)).Children(func() {
			ui.Row().Style(rowStyle, s.Height(dip32), s.Shrink(dip0), s.Gap(dip12)).Children(func() {
				ui.Text(v.tr(keyIntroLoading)).Style(captionStyle)
				ui.Show(func() bool { return !v.window.Preferences().ReduceMotion }, projectLoadingWave)
			})
			body := ui.Column().AccessHidden(true).Style(pageFill, s.Gap(dip22))
			size := body.Size()
			body.Children(func() { introSkeleton(size) })
		})
	})
}

const (
	introTitlePercent    = 36
	introLongPercent     = 96
	introMiddlePercent   = 88
	introLastPercent     = 60
	introSubtitlePercent = 24
	introShortPercent    = 76
)

func introSkeleton(size ui.Reader[ui.Size]) {
	bar := func(width, height float32, tone s.Color) {
		ui.Box().Style(s.Width(s.Percent(width)), s.Height(height), s.Radius(dip6), s.Background(tone))
	}
	paragraph := func(widths ...float32) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip12)).Children(func() {
			for _, width := range widths {
				bar(width, dip10, scrollInk.Alpha(ratio0p08))
			}
		})
	}
	bar(introTitlePercent, dip22, scrollInk.Alpha(ratio0p12))
	paragraph(introLongPercent, introMiddlePercent, introLastPercent)
	ui.Show(func() bool { return size.Get().Height >= dip200 }, func() {
		ui.Box().Style(pageFill, s.MaxHeight(dip260), s.Radius(dip12), s.Background(scrollInk.Alpha(ratio0p05)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.Must(iconImage)).Style(s.Width(dip36), s.Height(dip36), s.TextColor(scrollInk.Alpha(ratio0p15)))
		})
	})
	ui.Show(func() bool { return size.Get().Height >= dip360 }, func() {
		bar(introSubtitlePercent, dip18, scrollInk.Alpha(ratio0p12))
		paragraph(introMiddlePercent, introLongPercent, introShortPercent)
	})
}

func (p *introPage) reader() {
	v := p.v
	ui.Watch(p.engine.Get, func(_, previous network.Translator) {
		if previous != emptyString {
			if p.notice.Peek() == keyIntroFailed {
				p.notice.Set(emptyString)
			}
			p.stopTranslation()
			p.showTranslation.Set(false)
			p.translated.Set(nil)
		}
	})
	refreshStyle := projectActionStyle
	toolbar := ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(dip6), s.Shrink(dip0))
	if p.embedded {
		refreshStyle = detailAction
		toolbar.Style(s.Margin(dip0, -dip18), s.Padding(dip14, dip18), s.Background(detailBase), s.BorderColor(detailEdge), s.BorderWidth(float32(dip0), dip0, hairlineWidth, dip0))
	} else {
		toolbar.Style(s.Width(s.Fill))
	}
	toolbar.Children(func() {
		if p.embedded {
			ui.Text(v.tr(keyIntro)).Style(headingStyle, s.Shrink(dip0))
			ui.DynamicOn(p.doc.Get, func(d *introDocument) {
				if d == nil {
					return
				}
				ui.Text(d.book.Path).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true), s.MaxWidth(dip96), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
			})
			space()
		}
		ui.DynamicOn(p.doc.Get, p.controls)
		if !p.embedded {
			space()
		}
		ui.Show(func() bool { return p.embedded && p.doc.Get() == nil && p.notice.Get() == emptyString }, func() {
			ui.Button(v.tr(keyDetailRead)).Style(detailAction, s.TextColor(accentText)).OnClick(func() { p.localOnly = false; p.load(emptyString, false) })
		}, func() {
			v.progressButton(iconRestart, v.tr(keyRefreshPage), p.busy.Get, nil).Style(refreshStyle).Disabled(p.busy.Get).OnClick(func() { p.localOnly = false; p.load(emptyString, true) })
		})
	})
	ui.Show(func() bool { return p.notice.Get() != emptyString }, func() {
		ui.Row().Style(rowStyle, s.Gap(dip8), s.When(func() bool { return p.notice.Get() == keyIntroFailed }, hairline, s.Background(insetColor), s.Padding(dip8), s.Radius(dip10))).Children(func() {
			ui.Text(func() string {
				if p.notice.Get() == emptyString {
					return emptyString
				}
				return v.tr(p.notice.Get())()
			}).Style(captionStyle, flexible)
			if d := p.doc.Peek(); d != nil && d.book.Stale {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyIntroCached)(), date(d.book.Checked)) }).Style(captionStyle)
			}
			v.repoLink(p.request.Repo, false)
		})
	})
	scrollView().TrackScroll(p.scroll).Style(flexible, insetScrollStyle).Children(func() {
		// MyGo updates MaxY after the frame hooks. Consume a switch once
		// and apply it when the frame's signal batch has settled.
		restore := ui.NewSignal[*float32](nil)
		ui.AfterFrame(func() {
			if ratio := p.pendingRatio; ratio != nil {
				p.pendingRatio = nil
				restore.Set(ratio)
			}
		})
		ui.Watch(restore.Get, func(ratio, _ *float32) {
			if ratio != nil {
				p.scroll.ScrollTo(dip0, *ratio*p.scroll.MaxY())
			}
		})
		ui.DynamicOn(p.doc.Get, func(d *introDocument) {
			if d == nil {
				if p.embedded {
					ui.Text(p.description).Selectable().Style(bodyStyle, s.LineHeight(dip1p5))
				}
				return
			}
			p.renderDoc(d)
		})
	})
}

func (p *introPage) open(b readme.Book, href string) bool {
	if strings.HasPrefix(href, introMarker) {
		return false
	}
	u, e := url.Parse(href)
	if e != nil || u.User != nil {
		return true
	}
	if u.IsAbs() && u.Scheme == httpsScheme && u.Hostname() != emptyString {
		p.v.openPolicy(u.String())
		return true
	}
	if f := b.Resolve(href); f != emptyString {
		u, _ = url.Parse(githubBaseURL + b.Repo)
		u.Path += introGitBlob + b.Ref + pathSlash + f
		p.v.openPolicy(u.String())
	}
	return true
}

func (p *introPage) renderDoc(d *introDocument) {
	ctx := p.ctx
	ui.OnCleanup(p.v.app.Introductions.Observe(&d.book, func() {
		p.v.post(func() {
			if ctx.Err() != nil || p.doc.Peek() != d {
				return
			}
			p.stopTranslation()
			p.busy.Set(false)
			p.notice.Set(keyIntroRevoked)
			p.translated.Set(nil)
			p.doc.Set(nil)
		})
	}))
	ui.DynamicOn(func() bool { return p.v.window.Theme().Dark }, func(dark bool) {
		p.renderMarkdown(d, dark)
	})
}

func (p *introPage) renderMarkdown(d *introDocument, dark bool) {
	gallery := newIntroGallery(p, d, dark)
	var view *markdown.ViewElement
	optionsFor := func(block func(*parser.Document, int) bool) *markdown.Options {
		return &markdown.Options{
			WrapCode: true, CodeBlock: p.v.notesCode, Block: block,
			OnLink:    func(href string) bool { return p.open(d.book, href) },
			LoadImage: func(string) (ui.ImageSource, error) { return nil, readme.ErrInvalid },
		}
	}
	content := func(doc *parser.Document, i int) bool {
		if n, ok := introBlockIndex(doc, i, introImagePrefix, len(d.pictures)); ok {
			gallery.thumbnail(n)
			return true
		}
		block := doc.Block(i)
		if block.Kind != parser.Paragraph && block.Kind != parser.Heading {
			return false
		}
		return introRichParagraph(doc.Inlines(i), block.Level, func(href string) {
			if !p.open(d.book, href) {
				view.ScrollToAnchor(href)
			}
		})
	}
	current := func() *introRendering {
		if p.showTranslation.Get() {
			if tr := p.translated.Get(); tr != nil {
				return tr
			}
		}
		return d.original
	}
	// Only the outer view can resolve table references.
	cells := optionsFor(content)
	outer := optionsFor(func(doc *parser.Document, i int) bool {
		if n, ok := introBlockIndex(doc, i, introTablePrefix, len(d.tables)); ok {
			d.tables[n].view(func() []string { return current().tables[n] }, cells)
			return true
		}
		return content(doc, i)
	})
	view = markdown.View(func() string { return current().text }, outer)
	view.Style(s.Width(s.Fill), s.MaxWidth(introReadingWidth), s.AlignSelf(s.Center), bodyStyle)
}

// Keep the original link targets and line wrapping for centered HTML
// paragraphs and local text substitutes for third-party badges.
func introRichParagraph(items []parser.Inline, level int, open func(string)) bool {
	center := len(items) > emptyCount && items[firstIndex].Kind == parser.Link && items[firstIndex].Dest == introCenterDest
	badge := false
	for _, item := range items {
		if item.Kind == parser.Image && item.Dest == introBadgeDest {
			badge = true
		}
	}
	if !center && !badge {
		return false
	}
	row := ui.RichText(func() {
		var destination string
		var end int
		for i := firstIndex; i < len(items); i++ {
			if i >= end {
				destination = emptyString
			}
			item := items[i]
			text := item.Text
			switch item.Kind {
			case parser.Link:
				destination, end = item.Dest, item.Next
				continue
			case parser.Image:
				text = introLabel(items[i+singleItem : item.Next])
				i = item.Next - singleItem
			case parser.SoftBreak:
				text = introSpace
			case parser.LineBreak:
				text = lineBreak
			case parser.Text, parser.Code:
			default:
				continue
			}
			href := destination
			write := func() {
				run := ui.Text(text)
				if item.Kind == parser.Image {
					run.Style(badgeStyle(s.Palette.Text, insetColor))
				}
				if href != emptyString && href != introCenterDest {
					run.Style(s.TextColor(accentText), s.Hover(s.Underline(true))).OnClick(func() { open(href) })
				}
			}
			if item.Kind == parser.Image {
				ui.Box().Style(s.Margin(dip2), s.MaxWidth(s.Fill)).Children(write)
			} else {
				write()
			}
		}
	}).Style(s.Width(s.Fill), bodyStyle).Selectable()
	if level > emptyCount {
		row.Role(ui.RoleHeading).Level(level).Style(dialogTitleStyle)
	}
	if center {
		row.Style(s.TextAlign(s.Center))
	}
	return true
}
