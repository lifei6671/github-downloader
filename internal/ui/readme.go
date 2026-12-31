package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyIntro            = "intro"
	keyIntroOriginal    = "intro_original"
	keyIntroTranslation = "intro_translation"
	keyIntroTranslate   = "intro_translate"
	keyIntroResume      = "intro_resume"
	keyIntroGoogle      = "intro_google"
	keyIntroMicrosoft   = "intro_microsoft"
	keyIntroEngine      = "intro_engine"
	keyIntroRefresh     = "intro_refresh"
	keyIntroRefreshing  = "intro_refreshing"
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
	keyIntroSwitchError = "intro_switch_error"
	keyIntroRefreshErr  = "intro_refresh_error"
	keyIntroLarge       = "intro_large"
	keyIntroLimited     = "intro_limited"
	keyIntroRevoked     = "intro_revoked"
	keyIntroFailed      = "intro_failed"
	keyIntroCached      = "intro_cached"
	keyIntroImageLink   = "intro_image_link"
	keyIntroFile        = "intro_original_file"
	introGitTree        = "/tree/"
	introMaxTabs        = 4
	keyIntroEN          = "intro_en"
	keyIntroSource      = "intro_source"
	keyIntroChineseText = "intro_chinese_text"
	keyIntroImage       = "intro_image"
	keyIntroLoad        = "intro_load"
	keyIntroPrevious    = "intro_previous"
	keyIntroNext        = "intro_next"
	keyIntroFit         = "intro_fit"
	keyClearIntro       = "clear_intro"
	introGitBlob        = "/blob/"
	// Visible README column on a wide GitHub repository overview.
	introReadingWidth = 838
	// Coalesce fast responses so the Markdown view can keep up with long documents.
	introPreviewInterval = 500 * time.Millisecond
)

type introEntry uint8

const (
	introLibrary introEntry = iota
	introMarket
	introSearch
)

// introHost supplies the platform-specific operations used by a document.
// Both surfaces share the service, invalidation, parser and image budget.
type introHost struct {
	service          *readme.Service
	background, post func(func())
	open             func(string)
	text             func(string) string
	code             func(*markdown.CodeBlockView)
	preview          func(*ui.Signal[bool], func())
	failure          func(error, string)
	imageFailure     func(error)
}

func newIntroPage(host introHost, target readme.Target) *introPage {
	return &introPage{
		host: host, request: readme.Request{Target: target},
		doc: ui.NewSignal[*introDocument](nil), book: ui.NewSignal[*readme.Book](nil),
		options: ui.NewSignalFunc[[]readme.Option](nil, slices.Equal), engine: ui.NewSignal(defaultTranslator),
		translated: ui.NewSignal[*introRendering](nil),
		progress:   ui.NewSignal(emptyString), notice: ui.NewSignal(emptyString),
		busy: ui.NewSignal(false), working: ui.NewSignal(false), showTranslation: ui.NewSignal(false),
	}
}

type introPage struct {
	host                           introHost
	navigate                       func(string)
	source                         introEntry
	selection                      *github.SearchSelection
	visible                        func() bool
	autoPending, autoRunning       bool
	description                    func() string
	v                              *desktopShell
	ctx                            context.Context
	cancel                         context.CancelFunc
	translation                    context.CancelFunc
	request                        readme.Request
	doc                            *ui.Signal[*introDocument]
	book                           *ui.Signal[*readme.Book]
	options                        *ui.Signal[[]readme.Option]
	notice, progress               *ui.Signal[string]
	failedLanguage                 string
	translated                     *ui.Signal[*introRendering]
	engine                         *ui.Signal[network.Translator]
	busy, working, showTranslation *ui.Signal[bool]
	scroll                         *ui.ScrollState
	pendingRatio                   *float32
	clippedY                       float32
	offsets                        map[string]float32
}

// Search rows can lack a numeric ID. Use the verified repository for reads
// even when the dialog was mounted before the identity check finished.
func (d appDetail) readmeTarget() readme.Target {
	if d.source == introSearch {
		if r := d.release(); r.RepositoryID != unsetID {
			return readme.Target{ID: r.RepositoryID, Repo: r.Owner + pathSlash + r.Repo}
		}
	}
	return readme.Target{ID: d.id, Repo: d.repo}
}

func (v *desktopShell) introduction(d appDetail, description func() string) {
	code := func(block *markdown.CodeBlockView) { v.renderNotesCode(block, s.Of()) }
	p := newIntroPage(introHost{
		service: v.app.Introductions, background: func(fn func()) { v.background(fn) }, post: func(fn func()) { v.post(fn) }, open: func(href string) { v.openPolicy(href) },
		text: func(key string) string { return v.tr(key)() }, code: code,
	}, d.readmeTarget())
	p.v, p.source, p.description = v, d.source, description
	p.scroll, p.offsets = ui.NewScrollState(), map[string]float32{}
	p.engine.Set(v.prefs.Peek().Translator)
	visible := func() bool { return d.tab.Get() == keyAppDetails }
	p.visible = func() bool { return d.tab.Peek() == keyAppDetails }
	// Keep the search request with the dialog. Only its view follows tab
	// visibility, so leaving the tab cannot cancel and restart the same read.
	ui.Show(func() bool { return d.source == introSearch || visible() }, func() {
		ui.DynamicOn(func() uint64 {
			if v.account.state != nil {
				return v.account.state.Get().Generation
			}
			return unsetID
		}, func(_ uint64) {
			ctx, stop := context.WithCancel(v.ctx)
			p.ctx = ctx
			p.autoPending = false
			p.doc.Set(nil)
			p.busy.Set(true)
			ui.OnCleanup(func() { p.remember(); stop(); p.stopTranslation() })
			started := false
			ui.Watch(func() bool {
				return visible() && (d.selection == nil || d.selection.Get() != nil)
			}, func(ready, _ bool) {
				if !ready || started {
					return
				}
				started = true
				initial := ctx
				if d.selection != nil {
					choice := d.selection.Peek()
					p.selection = choice
					p.request.Target = readme.Target{ID: choice.ID, Repo: choice.Owner + pathSlash + choice.Repo}
					initial = choice.ReadmeContext(ctx)
				}
				p.loadFrom(initial, p.request.Path, false)
			})
			ui.Show(visible, func() {
				// An automatic translation belongs to the search dialog. Let
				// it finish once even when the user temporarily visits another tab.
				ui.OnCleanup(func() {
					if d.source != introSearch || !p.autoRunning {
						p.stopTranslation()
					}
				})
				p.startAutoTranslation()
				ui.Column().Style(pageFill, s.Padding(dip0, detailReadmeInset, dip14), s.Gap(dip14)).Children(p.view)
			})
		})
	})
}

func (p *introPage) startAutoTranslation() {
	if p.autoPending && (p.visible == nil || p.visible()) {
		p.autoPending = false
		if p.v != nil && p.v.prefs.Peek().AutoTranslateIntro {
			p.startTranslation(true)
		}
	}
}

func (p *introPage) remember() {
	if d := p.doc.Peek(); d != nil && p.scroll != nil {
		p.offsets[d.book.Path] = max(p.clippedY, ui.Untrack(p.scroll.Y))
	}
}

func (p *introPage) stopTranslation() {
	p.autoRunning = false
	if p.translation != nil {
		p.translation()
		p.translation = nil
	}
	p.working.Set(false)
	p.progress.Set(emptyString)
}

func (d *introDocument) matches(b readme.Book) bool {
	return d != nil && d.book.ID == b.ID && d.book.Ref == b.Ref && d.book.Path == b.Path && d.book.Digest == b.Digest
}

func (p *introPage) load(file string, refresh bool) {
	p.loadFrom(p.ctx, file, refresh)
}

func (p *introPage) loadFrom(parent context.Context, file string, refresh bool) {
	p.remember()
	if p.cancel != nil {
		p.cancel()
	}
	p.stopTranslation()
	p.autoPending = false
	p.busy.Set(true)
	p.notice.Set(emptyString)
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel
	req := p.request
	req.Path = file
	req.Refresh = refresh
	svc := p.host.service
	// Closing an app detail detaches the view, not its cache fill. Search
	// reads, rendering, translation and images still follow the active view.
	workCtx := ctx
	if p.source != introSearch && p.v != nil {
		workCtx = p.v.ctx
	}
	visible := p.doc.Peek()
	switching := file != emptyString && visible != nil && visible.book.Path != file
	report := func(err error) {
		key := introError(err, keyIntroError)
		if p.host.failure != nil {
			p.host.failure(err, key)
			return
		}
		if current := p.doc.Peek(); current != nil && !errors.Is(err, readme.ErrRevoked) {
			if switching {
				_, labels, _ := introLanguages(p.options.Peek(), current.book.Path)
				p.failedLanguage = labels[file]
				key = keyIntroSwitchError
			} else {
				key = keyIntroRefreshErr
			}
		}
		p.notice.Set(key)
	}
	selection := p.selection
	engine := p.engine.Peek()
	previousLanguages := introBilingual(p.options.Peek())
	read := svc.Prepare(req, inspectIntro)
	p.host.background(func() {
		// A stale preview and its revalidation can share the same parsed
		// document. Read the selected engine's cache once per revision.
		previous := visible
		publish := func(b readme.Book, final bool) {
			if ctx.Err() != nil {
				return
			}
			if (refresh || switching) && !final && visible != nil {
				return
			}
			d := previous
			if !d.matches(b) {
				d = parseIntro(b)
			}
			hasLanguages := introBilingual(b.Options)
			resetTranslation := d != previous || hasLanguages || previousLanguages
			var cached *introRendering
			if resetTranslation && !hasLanguages {
				cached = d.cachedTranslation(svc, engine)
			}
			previous, previousLanguages = d, hasLanguages
			p.host.post(func() {
				if ctx.Err() != nil {
					return
				}
				if !svc.Valid(b) {
					p.busy.Set(false)
					report(readme.ErrRevoked)
					return
				}
				if switching && file != b.Path {
					// A withdrawn cached language may resolve to the default.
					// Keep the original selection and reading position instead.
					p.busy.Set(false)
					report(readme.ErrMissing)
					p.options.Set(b.Options)
					return
				}
				old := p.doc.Peek()
				same := old.matches(b)
				p.book.Set(&b)
				p.options.Set(b.Options)
				engineChanged := p.engine.Peek() != engine
				if resetTranslation {
					if engineChanged {
						cached = nil
					}
					p.showTranslation.Set(cached != nil && p.v != nil && p.v.prefs.Peek().AutoTranslateIntro)
					p.translated.Set(cached)
				}
				p.request.Target = b.Target
				if p.source == introSearch && selection == nil && p.v != nil && p.v.projects.exactOpen.Peek() {
					r := p.v.release.Peek()
					if r.RepositoryID == unsetID && b.ID != unsetID && strings.EqualFold(r.Owner+pathSlash+r.Repo, b.Repo) {
						r.RepositoryID = b.ID
						p.v.release.Set(r)
					}
				}
				p.request.Path = file
				if file != emptyString {
					p.request.Path = b.Path
				}
				if !same {
					p.pendingRatio = nil
					p.clippedY = dip0
					if p.scroll != nil && (old == nil || old.book.Path != b.Path) {
						offset := p.offsets[b.Path]
						if p.v != nil {
							p.clippedY = offset
						}
						p.scroll.ScrollTo(dip0, offset)
					}
					p.doc.Set(d)
				}
				if resetTranslation && engineChanged {
					p.restoreEngineTranslation()
				}
				if final {
					p.busy.Set(false)
					if b.Stale {
						report(readme.ErrStale)
						return
					}
					// Wait for language discovery and revalidation. A cached preview may
					// still be replaced by the project's own Chinese README.
					p.autoPending = len(d.text) > emptyCount && !hasLanguages
					p.startAutoTranslation()
				}
			})
		}
		e := read(workCtx, publish)
		if e == nil || ctx.Err() != nil {
			return
		}
		// Clearing local data also revokes a document. Only a confirmed
		// identity conflict invalidates the entire search selection.
		var conflict bool
		if errors.Is(e, readme.ErrRevoked) {
			if selection != nil {
				conflict = errors.Is(selection.CheckIdentity(ctx), github.ErrSubscriptionIdentity)
			} else if p.source == introSearch && p.v != nil && req.ID != unsetID {
				owner, repo, _ := strings.Cut(req.Repo, pathSlash)
				conflict = errors.Is(p.v.app.GitHub.CheckRepositoryIdentity(ctx, owner, repo, req.ID), github.ErrSubscriptionIdentity)
			}
		}
		p.host.post(func() {
			if ctx.Err() != nil {
				return
			}
			if conflict && selection == nil {
				p.v.projects.exactOpen.Set(false)
				p.v.alert(p.v.tr(keyProjectChanged)())
				return
			}
			if conflict && p.v.projects.detail.Peek() == selection {
				p.v.projects.choiceFailed(github.ErrSubscriptionIdentity)
				return
			}
			p.busy.Set(false)
			current := p.doc.Peek()
			missing := errors.Is(e, readme.ErrMissing)
			if missing && file != emptyString && current != nil && current.book.Path != file {
				// A failed switch leaves the visible document in place.
				report(e)
				p.options.Set(slices.DeleteFunc(slices.Clone(p.options.Peek()), func(o readme.Option) bool {
					return o.Path == file
				}))
				return
			}
			if errors.Is(e, readme.ErrRevoked) || missing {
				p.doc.Set(nil)
				p.translated.Set(nil)
				p.request.Path = emptyString
			}
			report(e)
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

func (p *introPage) preserveDetailOffset() {
	type position struct {
		doc        *introDocument
		translated bool
		detailScrollPosition
	}
	ui.Watch(func() position {
		return position{p.doc.Get(), p.showTranslation.Get(), detailPosition(p.scroll)}
	}, func(now, prev position) {
		switch {
		case now.doc != prev.doc:
			// A remounted tab has its own saved offset, even if the new
			// viewport is still too tall to reach it.
			return
		case now.translated != prev.translated:
			p.clippedY = dip0
		default:
			now.restore(p.scroll, prev.detailScrollPosition, &p.clippedY)
		}
	})
}

func (p *introPage) restoreReadingPosition() {
	// MyGo updates MaxY after the frame hooks. Consume a reflow once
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
}

// Keep the same reading position when translated paragraphs reflow.
func (p *introPage) captureReadingPosition() {
	if p.scroll == nil {
		return
	}
	if maxY := ui.Untrack(p.scroll.MaxY); maxY > dip0 {
		ratio := ui.Untrack(p.scroll.Y) / maxY
		p.pendingRatio = &ratio
	}
}

func (p *introPage) toggleTranslation(show bool) {
	p.captureReadingPosition()
	p.showTranslation.Set(show)
}

func (d *introDocument) cachedTranslation(svc *readme.Service, engine network.Translator) *introRendering {
	if len(d.text) == emptyCount {
		return nil
	}
	result, complete := svc.CachedTranslation(d.book, engine, d.text)
	if result == nil {
		return nil
	}
	tr := d.render(result)
	tr.partial = !complete
	return tr
}

func (p *introPage) restoreEngineTranslation() {
	d, engine, ctx := p.doc.Peek(), p.engine.Peek(), p.ctx
	if d == nil || introBilingual(p.options.Peek()) {
		return
	}
	p.host.background(func() {
		tr := d.cachedTranslation(p.host.service, engine)
		if tr == nil {
			return
		}
		p.host.post(func() {
			if ctx.Err() == nil && p.doc.Peek() == d && p.engine.Peek() == engine &&
				!p.working.Peek() && p.translated.Peek() == nil && p.host.service.Valid(d.book) {
				p.translated.Set(tr)
			}
		})
	})
}

func (p *introPage) translate() {
	p.startTranslation(false)
}

func (p *introPage) startTranslation(automatic bool) {
	if tr := p.translated.Peek(); p.working.Peek() || tr != nil && !tr.partial {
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
	if p.selection != nil {
		// A warm document may still require a public-parent check before translation.
		ctx = p.selection.ReadmeContext(ctx)
	}
	p.autoRunning = automatic
	p.translation = stop
	engine := p.engine.Peek()
	book := *p.book.Peek()
	svc := p.host.service
	p.working.Set(true)
	present := func(rendered *introRendering) {
		// Only the first translation of this document selects the preview.
		// Resuming updates the existing translation without changing tabs.
		if p.translated.Peek() == nil {
			p.toggleTranslation(true)
		} else if p.showTranslation.Peek() {
			p.captureReadingPosition()
		}
		p.translated.Set(rendered)
	}
	p.host.background(func() {
		confirmed := make(readme.Translation)
		var lastPreview time.Time
		dirty := false
		preview := func() *introRendering {
			tr := d.render(confirmed)
			tr.partial = true
			dirty = false
			lastPreview = time.Now()
			return tr
		}
		result, e := svc.Translate(ctx, book, engine, d.text, func(n, total int, batch readme.Translation) {
			maps.Copy(confirmed, batch)
			dirty = true
			if n == total || ctx.Err() != nil {
				return
			}
			var rendered *introRendering
			if time.Since(lastPreview) >= introPreviewInterval {
				rendered = preview()
			}
			p.host.post(func() {
				if ctx.Err() != nil || p.doc.Peek() != d || !svc.Valid(book) || p.selection != nil && p.v.projects.discardConflict(p.selection) {
					return
				}
				p.progress.Set(fmt.Sprintf(p.host.text(keyIntroProgress), n, total))
				if rendered != nil {
					present(rendered)
				}
			})
		})
		var rendered *introRendering
		if e == nil {
			rendered = d.render(result)
		} else if dirty && ctx.Err() == nil {
			rendered = preview()
		}
		p.host.post(func() {
			if ctx.Err() != nil || p.selection != nil && p.v.projects.discardConflict(p.selection) || p.doc.Peek() != d {
				return
			}
			p.stopTranslation()
			if !svc.Valid(book) {
				p.doc.Set(nil)
				p.reportRevocation()
				return
			}
			if rendered != nil {
				present(rendered)
			}
			if e != nil {
				key := introError(e, keyIntroFailed)
				if p.host.failure != nil {
					p.host.failure(e, key)
				} else if p.v == nil || key == keyIntroFailed {
					p.notice.Set(key)
				} else {
					p.v.toastError(keyIntroFailed, p.v.tr(key)())
				}
				return
			}
		})
	})
}

func translationServices() []network.Translator {
	return []network.Translator{defaultTranslator, network.Google}
}

func (v *desktopShell) translationName(e network.Translator) string {
	if e == network.Google {
		return v.tr(keyIntroGoogle)()
	}
	return v.tr(keyIntroMicrosoft)()
}

func (v *desktopShell) translationEngine(engine *ui.Signal[network.Translator]) ui.Element {
	return choiceSelect(v, engine, translationServices(), keyIntroEngine, v.translationName, detailPopup)
}

// Match languageTabs: an unmarked README alongside a Chinese variant
// is the English tab when there is no explicitly marked English file.
func introBilingual(options []readme.Option) bool {
	var chinese, english bool
	for _, option := range options {
		switch option.Lang {
		case readme.Simplified, readme.Chinese, readme.Traditional:
			chinese = true
		case readme.English, readme.Default:
			english = true
		}
	}
	return chinese && english
}

func (p *introPage) controls(d *introDocument) {
	v := p.v
	translateStyle := s.Of(detailHeaderAction, s.TextColor(accentText), s.Background(insetColor))
	if d == nil {
		return
	}
	hasTranslation := ui.NewMemo(func() bool { return p.translated.Get() != nil })
	partial := ui.NewMemo(func() bool {
		tr := p.translated.Get()
		return tr != nil && tr.partial
	})
	ui.Dynamic(func() {
		options := p.options.Get()
		canTranslate := len(d.text) > emptyCount && !introBilingual(options)
		if canTranslate {
			v.translationEngine(p.engine).Style(detailHeaderAction).Disabled(p.working.Get)
		}
		if len(options) > singleItem || hasTranslation.Get() {
			p.languageTabs(d, options, hasTranslation.Get())
		}
		if canTranslate && (!hasTranslation.Get() || partial.Get()) {
			ui.Show(p.working.Get, func() {
				v.translationCancel(p.stopTranslation, p.progress.Get)
			}, func() {
				ui.Button(func() string {
					if partial.Get() {
						return v.tr(keyIntroResume)()
					}
					if p.notice.Get() == keyIntroFailed {
						return v.tr(keyDetailRetry)()
					}
					return v.tr(keyIntroTranslate)()
				}).Style(translateStyle).Disabled(p.busy.Get).OnClick(p.translate)
			})
		}
	})
}

func introLanguages(options []readme.Option, path string) (keys []string, labels map[string]string, counts map[string]int) {
	labels = map[string]string{}
	keys = make([]string, emptyCount, len(options)+singleItem)
	names := map[readme.Language]string{readme.Simplified: keyIntroCN, readme.Chinese: keyIntroZH, readme.Traditional: keyIntroTW, readme.English: keyIntroEN, readme.Default: keyIntroDefault}
	counts = map[string]int{}
	hasEnglish := slices.ContainsFunc(options, func(o readme.Option) bool { return o.Lang == readme.English })
	for _, o := range options {
		key := names[o.Lang]
		if o.Lang == readme.Default {
			if len(options) == singleItem {
				key = keyIntroSource
			} else if !hasEnglish {
				key = keyIntroEN
			}
		}
		counts[key]++
		keys = append(keys, o.Path)
		labels[o.Path] = key
	}
	if len(keys) == emptyCount {
		keys = append(keys, path)
		labels[path] = keyIntroSource
	}
	return keys, labels, counts
}

func (v *desktopShell) languageTabs(selection *ui.Signal[string], size tabMetrics, keys ...string) {
	v.filterTabs(selection, size, keys...).Label(v.tr(keyIntroLanguage)).Style(detailSoftField)
}

func (p *introPage) languageTabs(d *introDocument, options []readme.Option, translated bool) {
	v := p.v
	keys, labels, counts := introLanguages(options, d.book.Path)
	duplicate := slices.ContainsFunc(keys, func(path string) bool { return counts[labels[path]] > singleItem })
	active := d.book.Path
	if translated {
		keys = append(keys, keyIntroChineseText)
		labels[keyIntroChineseText] = keyIntroChineseText
		if p.showTranslation.Peek() {
			active = keyIntroChineseText
		}
	}
	selection := ui.NewSignal(active)
	size := compactTabs
	size.label = func(k string) string { return v.tr(labels[k])() }
	size.tooltip = func(k string) string {
		if k == keyIntroChineseText {
			return v.tr(keyIntroMachine)()
		}
		return k
	}
	size.disabled = func(key string) bool {
		return p.busy.Get() || p.working.Get() && key != d.book.Path && key != keyIntroChineseText
	}
	if duplicate || len(keys) > introMaxTabs {
		if translated && p.working.Get() {
			keys = []string{d.book.Path, keyIntroChineseText}
		}
		choiceSelect(v, selection, keys, keyIntroLanguage, func(k string) string {
			if counts[labels[k]] > singleItem {
				return k
			}
			return size.label(k)
		}, detailPopup).Style(detailHeaderAction, s.MaxWidth(dip168)).Disabled(func() bool { return p.busy.Get() || !translated && p.working.Get() })
	} else {
		v.languageTabs(selection, size, keys...)
	}
	ui.Watch(selection.Get, func(next, prev string) {
		if prev == emptyString || p.busy.Peek() {
			return
		}
		if next == keyIntroChineseText || next == d.book.Path {
			p.toggleTranslation(next == keyIntroChineseText)
			return
		}
		// Keep the active tab tied to the visible page until the read succeeds.
		selection.Set(prev)
		p.load(next, false)
	})
}

func (p *introPage) view() {
	ui.Show(func() bool { return p.busy.Get() && p.doc.Get() == nil }, p.v.introLoading, p.reader)
}

func (v *desktopShell) introLoading() {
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
			p.restoreEngineTranslation()
		}
	})
	refreshStyle := s.Of(detailHeaderAction, s.TextColor(accentText))
	ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(dip6), s.Shrink(dip0),
		s.Margin(dip0, -detailReadmeInset), s.Padding(dip14, detailReadmeInset, dip4, detailReadmeInset)).Children(func() {
		ui.Text(v.tr(keyIntro)).Style(headingStyle, s.Shrink(dip0))
		ui.DynamicOn(p.doc.Get, func(d *introDocument) {
			if d == nil {
				return
			}
			ui.Text(d.book.Path).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true), s.MaxWidth(dip96), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
			p.outline(d)
			iconButton(iconExternalLink, v.tr(keyIntroFile), func() { p.openFile(d.book, d.book.Path) })
		})
		space()
		ui.DynamicOn(p.doc.Get, p.controls)
		ui.Button(emptyString).Label(v.tr(keyIntroRefresh)).Busy(p.busy).Style(refreshStyle, s.Disabled(s.Opacity(dip1))).Disabled(p.busy).
			OnClick(func() { p.load(p.request.Path, true) }).Children(func() {
			// Keep the idle label in layout so loading cannot reflow the toolbar.
			idle := s.When(p.busy.Get, s.Opacity(dip0))
			ui.Icon(icons.Must(iconRestart)).Style(s.Width(dip16), s.Height(dip16), idle)
			ui.Text(v.tr(keyIntroRefresh)).Style(s.SingleLine(true), idle)
			ui.Show(p.busy.Get, func() {
				ui.Row().Style(s.Attach(s.AnchorCenter, s.AnchorCenter), s.Align(s.Center), s.Gap(dip6)).Children(func() {
					ui.Spinner().Style(s.Width(dip16), s.Height(dip16), s.TextColor(accentText)).Label(v.tr(keyIntroRefreshing))
					ui.Text(v.tr(keyIntroRefreshing)).Style(s.SingleLine(true))
				})
			})
		})
	})
	ui.Show(func() bool { return p.notice.Get() != emptyString }, func() {
		ui.Row().Style(rowStyle, s.Gap(dip8), s.When(func() bool { return p.notice.Get() == keyIntroFailed }, s.Background(insetColor), s.Padding(dip8), s.Radius(dip10))).Children(func() {
			ui.Text(func() string {
				switch key := p.notice.Get(); key {
				case emptyString:
					return emptyString
				case keyIntroSwitchError:
					return fmt.Sprintf(v.tr(key)(), v.tr(p.failedLanguage)())
				default:
					return v.tr(key)()
				}
			}).Style(captionStyle, flexible)
			ui.Show(func() bool { return p.notice.Get() == keyIntroRefreshErr && p.doc.Get() != nil }, func() {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyIntroCached)(), date(p.book.Get().Checked)) }).Style(captionStyle)
			})
			v.repoLink(p.request.Repo, false)
		})
	})
	scrollView().TrackScroll(p.scroll).Style(flexible, insetScrollStyle).Children(func() {
		p.preserveDetailOffset()
		p.restoreReadingPosition()
		ui.DynamicOn(p.doc.Get, func(d *introDocument) {
			if d == nil {
				ui.Text(p.description).Selectable().Style(bodyStyle, s.LineHeight(dip1p5))
				return
			}
			p.renderDoc(d)
		})
	})
}

func (p *introPage) openFile(b readme.Book, file string) {
	if strings.HasPrefix(file, httpsScheme+introSchemeSeparator) {
		p.open(b, file)
		return
	}
	target := url.URL{Path: pathSlash + file}
	p.open(b, target.String())
}

func (p *introPage) open(b readme.Book, href string) bool {
	if strings.HasPrefix(href, introMarker) {
		if p.navigate != nil {
			p.navigate(href)
			return true
		}
		return false
	}
	u, e := url.Parse(href)
	if e != nil || u.User != nil {
		return true
	}
	if u.IsAbs() && u.Scheme == httpsScheme && u.Hostname() != emptyString {
		p.host.open(u.String())
		return true
	}
	if u.IsAbs() || u.Host != emptyString || u.Opaque != emptyString {
		return true
	}
	relative := *u
	relative.RawQuery = emptyString
	if strings.HasPrefix(relative.Path, pathSlash) && strings.HasSuffix(relative.Path, pathSlash) {
		relative.Path = strings.TrimSuffix(relative.Path, pathSlash)
	}
	if f := b.Resolve(relative.String()); f != emptyString {
		if f == b.Path && u.Fragment != emptyString && u.RawQuery == emptyString && !introLineAnchor.MatchString(u.Fragment) {
			return p.open(b, introMarker+u.EscapedFragment())
		}
		target, _ := url.Parse(githubBaseURL + b.Repo)
		kind := introGitBlob
		if strings.HasSuffix(u.Path, pathSlash) {
			kind = introGitTree
		}
		target.Path += kind + b.Ref + pathSlash + f
		target.RawQuery = u.RawQuery
		target.Fragment, target.RawFragment = u.Fragment, u.RawFragment
		p.host.open(target.String())
	}
	return true
}

func (p *introPage) reportRevocation() {
	if p.host.failure != nil {
		p.host.failure(readme.ErrRevoked, keyIntroRevoked)
		return
	}
	p.notice.Set(keyIntroRevoked)
}

func (p *introPage) renderDoc(d *introDocument) {
	ctx := p.ctx
	ui.OnCleanup(p.host.service.Observe(&d.book, func() {
		p.host.post(func() {
			if ctx.Err() != nil || p.selection != nil && p.v.projects.discardConflict(p.selection) || p.doc.Peek() != d {
				return
			}
			p.stopTranslation()
			p.busy.Set(false)
			p.reportRevocation()
			p.translated.Set(nil)
			p.doc.Set(nil)
		})
	}))
	window := ui.Current()
	n := &introNavigator{doc: d, views: make(map[int]*markdown.ViewElement)}
	for _, section := range d.sections {
		n.open = append(n.open, ui.NewSignal(section.open))
	}
	p.navigate = n.follow
	ui.OnCleanup(func() { p.navigate = nil })
	ui.DynamicOn(func() bool { return window.Theme().Dark }, func(dark bool) {
		p.renderMarkdown(d, dark, n)
	})
}

func (p *introPage) renderMarkdown(d *introDocument, dark bool, n *introNavigator) {
	gallery := newIntroGallery(p, d, dark)
	optionsFor := func(block func(*parser.Document, int) bool) *markdown.Options {
		opt := &markdown.Options{
			Extensions: introExtensions, AnchorBlock: n.anchor,
			WrapCode: true, CodeBlock: p.host.code, Block: block,
			OnLink:    func(href string) bool { return p.open(d.book, href) },
			LoadImage: func(string) (ui.ImageSource, error) { return nil, readme.ErrInvalid },
		}
		opt.EnableFrontmatter()
		return opt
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
		return d.richParagraph(doc.Inlines(i), block.Level, func(href string) {
			if !p.open(d.book, href) {
				n.follow(href)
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
	var outer *markdown.Options
	outer = optionsFor(func(doc *parser.Document, i int) bool {
		if index, ok := introBlockIndex(doc, i, introFoldPrefix, len(d.sections)); ok {
			open := n.open[index]
			summary := func() string { return current().sections[index].title }
			title := func() string {
				if label := introSummary(summary()); label != emptyString {
					return label
				}
				return p.host.text(keyIntroFold)
			}
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				toggle := func() { open.Set(!open.Peek()) }
				arrow := func() *ui.SVG {
					if open.Get() {
						return icons.Must(iconArrowDownS)
					}
					return icons.Must(iconArrowRightS)
				}
				if strings.Contains(d.original.sections[index].title, introLinkOpen) {
					// Do not put interactive summary links inside the toggle.
					ui.Row().Style(rowStyle).Children(func() {
						ui.Button(emptyString).Label(title).Style(quietButtonStyle, s.Shrink(dip0)).OnClick(toggle).Children(func() { ui.Icon(arrow).Style(s.Width(dip16), s.Height(dip16)) })
						markdown.View(summary, cells).Style(flexible, bodyStyle)
					})
				} else {
					ui.Button(emptyString).Label(title).Style(quietButtonStyle, s.Width(s.Fill), s.Padding(dip6, dip0), s.Gap(dip6), s.Justify(s.Start)).OnClick(toggle).Children(func() {
						ui.Icon(arrow).Style(s.Width(dip16), s.Height(dip16), s.Shrink(dip0))
						ui.Text(title).Style(labelStyle, flexible, s.SingleLine(false))
					})
				}
				disclosure(open.Get, s.Padding(dip4, dip0), func() {
					n.mount(index, func() string { return current().sections[index].body }, outer).Style(s.Width(s.Fill), bodyStyle)
				})
			})
			return true
		}
		if doc.Block(i).Kind == parser.Table {
			introPipeTable(doc, i, func() *markdown.Options { return optionsFor(content) })
			return true
		}
		if n, ok := introBlockIndex(doc, i, introTablePrefix, len(d.tables)); ok {
			d.tables[n].view(func() []string { return current().tables[n] }, cells)
			return true
		}
		return content(doc, i)
	})
	view := n.mount(introRootSection, func() string { return current().text }, outer)
	view.Style(s.Width(s.Fill), s.MaxWidth(introReadingWidth), s.AlignSelf(s.Center), bodyStyle)
}

// Keep the original link targets and line wrapping for centered HTML
// paragraphs and local text substitutes for third-party badges.
func (d *introDocument) richParagraph(items []parser.Inline, level int, open func(string)) bool {
	right := len(items) > emptyCount && items[firstIndex].Kind == parser.Link && items[firstIndex].Dest == introRightDest
	center := len(items) > emptyCount && items[firstIndex].Kind == parser.Link && items[firstIndex].Dest == introCenterDest
	badge := false
	for _, item := range items {
		if item.Kind == parser.Image && item.Dest == introBadgeDest {
			badge = true
		}
	}
	if !center && !badge && !right {
		return false
	}
	row := ui.RichText(func() {
		var destination string
		var end, strongEnd, emphasisEnd, strikeEnd int
		var format introInlineStyle
		for i := firstIndex; i < len(items); i++ {
			if i >= end {
				destination = emptyString
			}
			item := items[i]
			text := item.Text
			note := emptyString
			switch item.Kind {
			case parser.HTML:
				if item.Text != introLineBreak {
					format.apply(item.Text)
					continue
				}
				text = lineBreak
			case parser.FootnoteRef:
				num := strconv.Itoa(d.notes[parser.NormalizeLabel(item.Text)])
				text = introLinkOpen + num + introEndBracket
				note = introMarker + introFootnote + num
			case parser.Emphasis:
				emphasisEnd = max(emphasisEnd, item.Next)
				continue
			case parser.Strikethrough:
				strikeEnd = max(strikeEnd, item.Next)
				continue
			case parser.Strong:
				strongEnd = max(strongEnd, item.Next)
				continue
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
			case parser.Text, parser.Code, parser.Math, parser.Reference, parser.Mention:
			default:
				continue
			}
			href := destination
			if note != emptyString {
				href = note
			}
			write := func() {
				run := ui.Text(text)
				if item.Kind == parser.Image {
					run.Style(badgeStyle(s.Palette.Text, insetColor))
					run.Style(s.SingleLine(false), s.Shrink(flexUnit), s.TextAlign(s.Center))
				} else {
					if format.bold || i < strongEnd {
						run.Style(s.FontWeight(s.Semibold))
					}
					if format.italic || i < emphasisEnd {
						run.Style(s.Italic(true))
					}
					if format.strike || i < strikeEnd {
						run.Style(s.Strikethrough(true))
					}
					if format.underline {
						run.Style(s.Underline(true))
					}
					if format.small {
						run.Style(s.FontSize(fontSize12))
					}
					if format.code || item.Kind == parser.Code || item.Kind == parser.Math {
						run.Style(s.Font(monospaceFont), s.Background(insetColor))
					}
				}
				if href != emptyString && href != introCenterDest && href != introRightDest {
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
	if right {
		row.Style(s.TextAlign(s.End))
	} else if center {
		row.Style(s.TextAlign(s.Center))
	}
	return true
}
