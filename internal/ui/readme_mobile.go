package ui

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

// MobileReader keeps the selected document and translations when the outer
// page changes tabs. The active tab owns all requests and image observers.
type MobileReader struct {
	parent context.Context
	page   *introPage
	notes  mobileNotes
}

type ReaderOptions struct {
	Text         func(string) string
	Open         func(string)
	Code         func(*markdown.CodeBlockView)
	Preview      func(*ui.Signal[bool], func())
	Failure      func(error, string)
	ImageFailure func(error)
}

type ReaderChoice struct {
	Label    string
	Selected bool
	Click    func()
}

type ReaderTools struct {
	Languages, Engines                                       []ReaderChoice
	Action, Resume, Toggle                                   ReaderChoice
	Refresh                                                  func()
	Loading, Translating, HasTranslation, ShowingTranslation bool
	Original                                                 string
	Progress, Notice                                         string
}

func NewMobileReader(parent context.Context, svc *readme.Service, target readme.Target, options ReaderOptions) *MobileReader {
	host := introHost{
		service: svc, background: func(fn func()) { go fn() }, post: mygo.RunOnMain,
		text: options.Text, open: options.Open, code: options.Code, preview: options.Preview, failure: options.Failure, imageFailure: options.ImageFailure,
	}
	p := newIntroPage(host, target)
	p.scroll, p.offsets = ui.NewScrollState(), map[string]float32{}
	return &MobileReader{parent: parent, page: p}
}

// ReadingPosition belongs to the outer viewport, including the toolbar.
func (m *MobileReader) ReadingPosition() *ui.ScrollState { return m.page.scroll }

func (m *MobileReader) Introduction(toolbar func(ReaderTools)) {
	p := m.page
	ctx, cancel := context.WithCancel(m.parent)
	p.ctx = ctx
	p.restoreReadingPosition()
	ui.OnCleanup(func() {
		p.remember()
		cancel()
		p.stopTranslation()
		p.busy.Set(false)
	})
	if p.host.service == nil || p.request.Repo == emptyString {
		if p.host.failure != nil {
			p.host.failure(readme.ErrMissing, keyIntroMissing)
			toolbar(ReaderTools{})
		} else {
			toolbar(ReaderTools{Notice: p.host.text(keyIntroMissing)})
		}
		return
	}
	if b := p.book.Peek(); b != nil && !p.host.service.Valid(*b) {
		p.doc.Set(nil)
		p.translated.Set(nil)
		p.showTranslation.Set(false)
		p.request.Path = emptyString
	}
	if p.doc.Peek() == nil || p.book.Peek().Stale {
		p.load(p.request.Path, false)
	}
	ui.DynamicOnFunc(p.mobileTools, toolbar, nil)
	ui.DynamicOn(p.doc.Get, func(d *introDocument) {
		if d != nil {
			p.renderDoc(d)
		}
	})
}

func (p *introPage) mobileTools() ReaderTools {
	tools := ReaderTools{Loading: p.busy.Get(), Refresh: func() { p.load(p.request.Path, true) }}
	text := p.host.text
	if key := p.notice.Get(); key != emptyString {
		tools.Notice = text(key)
	}
	if book := p.book.Get(); book != nil && book.Stale && p.doc.Get() != nil {
		tools.Notice = strings.TrimSpace(tools.Notice + singleSpace + fmt.Sprintf(text(keyIntroCached), date(book.Checked)))
	}
	d := p.doc.Get()
	if d == nil {
		return tools
	}
	options := p.options.Get()
	paths, labels, counts := introLanguages(options, d.book.Path)
	tools.Original = text(labels[d.book.Path])
	if len(options) > singleItem {
		for _, path := range paths {
			label := text(labels[path])
			if counts[labels[path]] > singleItem {
				label = path
			}
			tools.Languages = append(tools.Languages, ReaderChoice{Label: label, Selected: d.book.Path == path, Click: func() {
				if path != d.book.Path {
					p.load(path, false)
				} else {
					p.toggleTranslation(false)
				}
			}})
		}
	}
	if len(d.text) == emptyCount || introBilingual(options) || tools.Loading {
		return tools
	}
	if p.working.Get() {
		tools.Translating = true
		tools.Progress = p.progress.Get()
		tools.Action = ReaderChoice{Label: text(keyCancel), Click: p.stopTranslation}
		if p.translated.Get() != nil {
			tools.Toggle = translationToggle(text, p.showTranslation, p.toggleTranslation)
		}
		return tools
	}
	tools.engineChoices(text, p.engine, func() {
		// An available local translation alone is not a request to send
		// the original to a different provider.
		retranslate := p.showTranslation.Peek() && p.translated.Peek() != nil
		p.showTranslation.Set(false)
		p.translated.Set(nil)
		if p.notice.Peek() == keyIntroFailed {
			p.notice.Set(emptyString)
		}
		if retranslate {
			p.translate()
		} else {
			p.restoreEngineTranslation()
		}
	})
	if tr := p.translated.Get(); tr != nil {
		tools.switchTranslation(text, p.showTranslation, p.toggleTranslation)
		if tr.partial {
			tools.Resume = ReaderChoice{Label: text(keyIntroResume), Click: p.translate}
		}
	} else {
		tools.Action = ReaderChoice{Label: text(keyIntroTranslate), Click: p.translate}
	}
	return tools
}

func (t *ReaderTools) engineChoices(text func(string) string, selected *ui.Signal[network.Translator], changed func()) {
	for _, engine := range []network.Translator{defaultTranslator, network.Google} {
		key := keyIntroMicrosoft
		if engine == network.Google {
			key = keyIntroGoogle
		}
		t.Engines = append(t.Engines, ReaderChoice{Label: text(key), Selected: selected.Get() == engine, Click: func() {
			if selected.Peek() != engine {
				selected.Set(engine)
				changed()
			}
		}})
	}
}
func (t *ReaderTools) switchTranslation(text func(string) string, show *ui.Signal[bool], toggle func(bool)) {
	t.HasTranslation = true
	t.ShowingTranslation = show.Get()
	t.Action = translationToggle(text, show, toggle)
}

func translationToggle(text func(string) string, show *ui.Signal[bool], toggle func(bool)) ReaderChoice {
	key := keyIntroTranslation
	if show.Get() {
		key = keyIntroOriginal
	}
	return ReaderChoice{Label: text(key), Click: func() { toggle(!show.Peek()) }}
}

type notesEdition struct {
	generation uint64
	id         int64
	tag, body  string
}
type mobileNotes struct {
	edition            notesEdition
	engine             *ui.Signal[network.Translator]
	translated, notice *ui.Signal[string]
	show, working      *ui.Signal[bool]
}

func (m *MobileReader) ReleaseNotes(r github.Release, generation func() uint64, toolbar func(ReaderTools)) {
	p := m.page
	edition := notesEdition{generation(), r.ID, r.Tag, r.Body}
	if m.notes.engine == nil || m.notes.edition != edition {
		m.notes = mobileNotes{edition: edition, engine: ui.NewSignal(defaultTranslator), translated: ui.NewSignal(emptyString), notice: ui.NewSignal(emptyString), show: ui.NewSignal(false), working: ui.NewSignal(false)}
	}
	if strings.TrimSpace(r.Body) == emptyString {
		toolbar(ReaderTools{})
		return
	}
	state := m.notes
	target := p.request.Target
	text := p.host.text
	var cancel context.CancelFunc
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		state.working.Set(false)
	}
	ui.OnCleanup(stop)
	reset := func() { state.translated.Set(emptyString); state.show.Set(false); state.notice.Set(emptyString) }
	report := func(err error) {
		key := introError(err, keyIntroFailed)
		if p.host.failure != nil {
			p.host.failure(err, key)
			return
		}
		state.notice.Set(text(key))
	}
	translate := func() {
		if state.working.Peek() || m.parent.Err() != nil {
			return
		}
		ctx, end := context.WithCancel(m.parent)
		cancel = end
		engine := state.engine.Peek()
		state.notice.Set(emptyString)
		state.working.Set(true)
		p.host.background(func() {
			out, err := translateNotes(ctx, p.host.service, target, r, engine, notesProse(r.Body))
			p.host.post(func() {
				if ctx.Err() != nil {
					return
				}
				stop()
				if generation() != edition.generation {
					report(readme.ErrRevoked)
					return
				}
				if err != nil {
					report(err)
					return
				}
				state.translated.Set(out)
				state.show.Set(true)
			})
		})
	}
	ui.DynamicOnFunc(func() ReaderTools {
		tools := ReaderTools{Notice: state.notice.Get(), Original: text(keyIntroOriginal), Translating: state.working.Get()}
		if target.ID > unsetID && p.host.service != nil {
			if state.working.Get() {
				tools.Action = ReaderChoice{Label: text(keyCancel), Click: stop}
			} else {
				tools.engineChoices(text, state.engine, func() {
					retranslate := state.translated.Peek() != emptyString
					reset()
					if retranslate {
						translate()
					}
				})
				if state.translated.Get() != emptyString {
					tools.switchTranslation(text, state.show, state.show.Set)
				} else {
					tools.Action = ReaderChoice{Label: text(keyIntroTranslate), Click: translate}
				}
			}
		}
		return tools
	}, toolbar, nil)
	renderMarkdownNotes(func() string {
		if state.show.Get() {
			return state.translated.Get()
		}
		return r.Body
	}, p.host.open, p.host.code)
}
