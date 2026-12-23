package ui

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

const projectDelay = 150 * time.Millisecond

// The UI owns the session. Workers receive snapshots and a unique cancellable
// context, including when the user replaces a query with the same text.
type projectSearch struct {
	v                               *desktopShell
	field                           *ui.TextInputElement
	list                            *projectList
	text                            string
	input                           app.SearchInput
	pages                           []github.SearchPage
	expanded                        bool
	local                           app.LocalProjects
	dirty                           bool
	delay                           func()
	stopLocal, stopPage, stopChoice context.CancelFunc
	localBusy, localFailed          *ui.Signal[bool]
	loading, retry                  *ui.Signal[int]
	phase                           *ui.Signal[searchPhase]
	arrival                         *ui.Animated
	previous                        []app.Project
	matches                         *ui.Signal[app.SearchMatches]
	notice                          *ui.Signal[projectNotice]
	choosing                        *ui.Signal[int64]
	detail                          *ui.Signal[*app.SearchSelection]
	release                         *ui.Signal[github.Release]
	picker                          *ui.Signal[*projectPicker]
	target                          int64
	tag                             string
	committed                       chan struct{}
}

type projectPicker struct {
	choice *app.SearchSelection
	list   github.ReleaseListPage
}

func (v *desktopShell) initProjectSearch() {
	p := &projectSearch{
		v: v, dirty: true,
		localBusy: ui.NewSignal(false), localFailed: ui.NewSignal(false),
		loading: ui.NewSignal(emptyCount), retry: ui.NewSignal(emptyCount),
		phase:   ui.NewSignal(searchQuiet),
		arrival: ui.NewAnimated(fullProgress, ui.Animation{Duration: searchFade, Ease: ui.EaseOut}),
		matches: ui.NewSignalFunc(app.SearchMatches{}, nil), notice: ui.NewSignal(projectNotice{}),
		choosing: ui.NewSignal(int64(unsetID)), detail: ui.NewSignal[*app.SearchSelection](nil),
		picker: ui.NewSignal[*projectPicker](nil),
	}
	v.projects = p
	ui.Watch(p.detail.Get, func(now, prev *app.SearchSelection) {
		if prev != nil && now == nil {
			p.cancelChoice()
			p.release = nil
			if v.page.Peek() == pageRelease && v.input.Peek() == p.text && p.input.Kind == app.SearchKeyword {
				p.restoreFocus()
			}
		}
	})
	p.edit(v.input.Peek())
	ui.Watch(v.input.Get, func(text, _ string) { p.edit(text) })
	ui.Watch(v.page.Get, func(page, prev string) {
		if page != pageRelease {
			p.cancel()
			return
		}
		if prev != page && p.input.Kind == app.SearchKeyword {
			p.preview()
		}
	})
	ui.WatchFunc(v.cards.Get, func(_, _ []library.Card) { p.changed() }, nil)
	ui.Watch(func() bool { return v.prefs.Get().Recommendations }, func(enabled, _ bool) {
		if !enabled {
			p.previous = nil
			p.local = app.LocalProjects{}
			p.localFailed.Set(false)
			if p.input.Kind == app.SearchKeyword {
				p.merge()
			}
		}
		p.changed()
	})
	ui.Watch(func() uint64 {
		v.clock.Get()
		if v.app != nil && v.prefs.Get().Recommendations {
			return v.app.CatalogChanges()
		}
		return unsetID
	}, func(_, _ uint64) { p.changed() })
	ui.Watch(v.account.state.Get, func(now, was auth.Snapshot) {
		if !sameSearchAccount(now, was) && v.app != nil {
			v.app.ClearProjectSearch()
			p.cancel()
			p.pages = nil
			p.retry.Set(emptyCount)
			var notice projectNotice
			if was.Active && now.Status == auth.ReauthRequired && p.input.Kind == app.SearchKeyword {
				notice = projectNotice{title: keyProjectFailed, message: v.tr(keyAccountPrefix + string(now.Status))()}
			}
			p.notice.Set(notice)
			if p.input.Kind == app.SearchKeyword {
				p.merge()
			}
			p.changed()
		}
	})
	ui.OnCleanup(p.cancel)
}

func sameSearchAccount(a, b auth.Snapshot) bool {
	return a.ID == b.ID && a.Active == b.Active && a.Generation == b.Generation
}

func (p *projectSearch) stopPreview() {
	if p.delay != nil {
		p.delay()
		p.delay = nil
	}
	if p.stopLocal != nil {
		p.stopLocal()
		p.stopLocal = nil
	}
	p.localBusy.Set(false)
}

func (p *projectSearch) cancelChoice() {
	if p.stopChoice != nil {
		p.stopChoice()
		p.stopChoice = nil
	}
	p.choosing.Set(unsetID)
	p.picker.Set(nil)
}

func (p *projectSearch) cancelPage() {
	if p.stopPage != nil {
		p.stopPage()
		p.stopPage = nil
	}
	p.loading.Set(emptyCount)
	p.phase.Set(searchQuiet)
	p.arrival.Jump(fullProgress)
}

func (p *projectSearch) cancel() {
	p.previous = nil
	p.stopPreview()
	p.cancelPage()
	p.cancelChoice()
	p.detail.Set(nil)
}

func (p *projectSearch) edit(text string) {
	if text == p.text {
		return
	}
	previous := p.matches.Peek().Items
	if len(previous) == emptyCount {
		previous = p.previous
	}
	p.cancel()
	p.text = text
	p.input = app.ClassifySearch(text)
	p.pages = nil
	p.expanded = false
	p.notice.Set(projectNotice{})
	p.retry.Set(emptyCount)
	p.matches.Set(app.SearchMatches{})
	if p.list != nil {
		p.list.reset()
	}
	if p.input.Kind == app.SearchKeyword && p.v.page.Peek() == pageRelease {
		p.previous = previous
		p.delay = p.v.window.After(projectDelay, func() { p.delay = nil; p.preview() })
	}
}

func (p *projectSearch) changed() {
	p.dirty = true
	if p.input.Kind != app.SearchKeyword {
		return
	}
	p.stopPreview()
	// Replace the snapshot in one pass so a card refresh does not reset
	// the list's scroll anchor while the next snapshot is being built.
	if p.v.page.Peek() == pageRelease {
		p.preview()
	}
}

func (p *projectSearch) preview() {
	v := p.v
	if p.delay != nil {
		p.delay()
		p.delay = nil
	}
	if !p.dirty || v.app == nil || v.background == nil {
		p.merge()
		return
	}
	if p.stopLocal != nil {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	p.stopLocal = cancel
	p.localBusy.Set(true)
	cards := v.cards.Peek()
	v.background(func() {
		local, err := v.app.LocalProjects(ctx, cards)
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			p.stopLocal = nil
			cancel()
			p.dirty = false
			p.local = local
			p.localBusy.Set(false)
			p.localFailed.Set(err != nil)
			p.merge()
		})
	})
}

func (p *projectSearch) merge() {
	m := p.local.Match(p.input, p.pages, p.expanded)
	p.matches.Set(m)
	if !p.dirty && (p.choosing.Peek() != unsetID || p.picker.Peek() != nil) && p.detail.Peek() == nil &&
		!slices.ContainsFunc(m.Items, func(row app.Project) bool { return projectKey(row) == p.target }) {
		p.cancelChoice()
	}
}

func (p *projectSearch) submit(literal bool) {
	if p.input.Kind != app.SearchKeyword || p.loading.Peek() != emptyCount {
		return
	}
	p.cancelChoice()
	previousTerm := p.input.Term
	p.input = app.ClassifySearch(p.text)
	if literal {
		p.input.Term = p.input.Original
		p.input.Literal = true
	}
	// Only a repeat of the same request can keep its pages if page one fails.
	if p.input.Term != previousTerm {
		p.previous = p.matches.Peek().Items
		p.pages = nil
		p.expanded = false
		p.list.reset()
		p.notice.Set(projectNotice{})
		p.merge()
	}
	p.retry.Set(emptyCount)
	p.preview()
	p.fetch(firstMenuPage)
}

func (p *projectSearch) fetch(page int) {
	v := p.v
	if v.app == nil || p.loading.Peek() != emptyCount || page > github.SearchMaxPage {
		return
	}
	p.cancelChoice()
	ctx, cancel := context.WithCancel(v.ctx)
	p.stopPage = p.startWait(page, cancel)
	term := p.input.Term
	account := v.app.Account.Snapshot()
	// Keep the previous notice until the response arrives so a quick retry
	// doesn't flash the start panel.
	p.loading.Set(page)
	v.background(func() {
		var data github.SearchPage
		var err error
		if !sameSearchAccount(account, v.app.Account.Snapshot()) {
			err = auth.ErrChanged
		} else {
			data, err = v.app.SearchProjects(ctx, term, page)
		}
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			fade := page == firstMenuPage && p.phase.Peek() != searchQuiet && !v.window.Preferences().ReduceMotion
			p.cancelPage()
			if !sameSearchAccount(account, v.app.Account.Snapshot()) || errors.Is(err, auth.ErrChanged) {
				return
			}
			if err != nil {
				p.retry.Set(page)
				p.notice.Set(p.searchFailure(err))
				return
			}
			if page == firstMenuPage {
				p.previous = nil
			}
			p.pages = append(p.pages[:page-menuPageStep], data)
			if data.Partial {
				p.retry.Set(page)
			} else {
				p.retry.Set(emptyCount)
			}
			p.merge()
			if fade {
				p.arrival.Jump(dip0)
				p.arrival.Set(fullProgress)
			}
			p.notice.Set(projectNotice{message: v.projectQuotaMessage(true, nil)})
		})
	})
}

func (p *projectSearch) failure(err error, search bool) string {
	v := p.v
	if msg := v.projectQuotaMessage(search, err); msg != emptyString {
		return msg
	}
	var status *network.StatusError
	switch {
	case errors.Is(err, github.ErrSubscriptionIdentity):
		return v.tr(keyProjectChanged)()
	case errors.Is(err, github.ErrSearchResponse), errors.Is(err, network.ErrSearchSize):
		return v.tr(keyProjectBadPage)()
	case errors.As(err, &status) && status.Status == http.StatusUnprocessableEntity:
		return v.tr(keyProjectInvalid)()
	default:
		return errorText(v.language.Peek(), err, false)
	}
}

func (p *projectSearch) choose(row app.Project) {
	p.cancelPage()
	p.target = projectKey(row)
	p.lookup(nil, row, emptyString, false)
}

func (p *projectSearch) lookup(selection *app.SearchSelection, row app.Project, tag string, refresh bool) {
	v := p.v
	if v.app == nil {
		return
	}
	dialog := p.detail.Peek()
	if dialog != nil && selection != dialog {
		return
	}
	p.cancelChoice()
	ctx, cancel := context.WithCancel(v.ctx)
	p.stopChoice = cancel
	p.choosing.Set(p.target)
	account := v.app.Account.Snapshot()
	v.background(func() {
		var err error
		choice := selection
		if ctx.Err() != nil || !sameSearchAccount(account, v.app.Account.Snapshot()) {
			err = auth.ErrChanged
		} else if choice == nil {
			choice, err = v.app.SelectRepository(ctx, row.Owner, row.Repo, row.ID)
		}
		var r github.Release
		var menu *projectPicker
		empty := err == nil && selection == nil && choice.CachedEmpty
		if err == nil && !empty {
			r, err = choice.Release(ctx, tag, refresh)
			var status *network.StatusError
			if !refresh && tag == emptyString && !errors.Is(err, github.ErrSubscriptionIdentity) && errors.As(err, &status) && status.Status == http.StatusNotFound {
				menu = &projectPicker{choice: choice}
				menu.list, err = choice.Menu(ctx, firstMenuPage, github.ReleasesPageSize)
				empty = menu.list.ConfirmedEmpty
			}
		}
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			p.cancelChoice()
			if p.detail.Peek() != dialog || !sameSearchAccount(account, v.app.Account.Snapshot()) || errors.Is(err, auth.ErrChanged) {
				return
			}
			if err != nil {
				// A missing alternative tag does not withdraw the open version.
				if dialog != nil && errors.Is(err, github.ErrReleaseWithdrawn) && (refresh || tag == p.release.Peek().Tag) {
					p.detail.Set(nil)
				}
				p.choiceFailed(err)
				return
			}
			if !choice.Valid() {
				return
			}
			if empty {
				p.noRelease()
				return
			}
			if menu != nil {
				p.picker.Set(menu)
				return
			}
			p.accept(choice, r, tag)
		})
	})
}

func (p *projectSearch) noRelease() {
	p.v.window.AddToast(ui.Toast{ID: keyProjectNoRelease, Title: p.v.tr(keyProjectNoRelease)()})
}

func (p *projectSearch) choiceFailed(err error) {
	choice := p.detail.Peek()
	if errors.Is(err, github.ErrSubscriptionIdentity) || (choice != nil && !choice.Valid()) {
		id := p.target
		if choice != nil {
			id = choice.ID
			p.detail.Set(nil)
		}
		p.v.app.InvalidateProjectSearch(id)
		p.picker.Set(nil)
	}
	p.v.alert(p.failure(err, false))
}

func (p *projectSearch) accept(choice *app.SearchSelection, r github.Release, tag string) {
	v := p.v
	p.tag = tag
	if p.detail.Peek() == nil {
		p.release = ui.NewSignalFunc(r, nil)
		p.detail.Set(choice)
	} else {
		p.release.Set(r)
	}
	// UI acceptance orders history writes independently of subsequent navigation.
	prev, done := p.committed, make(chan struct{})
	p.committed = done
	v.background(func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		if err := v.app.AcceptSearchRelease(v.ctx, choice, r); err != nil && v.ctx.Err() == nil {
			v.post(func() { v.alert(v.tr(keyProjectRecordFailed)()) })
		}
	})
}

func (p *projectSearch) restoreFocus() {
	if slices.ContainsFunc(p.matches.Peek().Items, func(row app.Project) bool { return projectKey(row) == p.target }) {
		p.list.restore(p.target)
	} else if p.v.page.Peek() == pageRelease {
		p.field.Focus(ui.FocusOptions{PreventScroll: true})
	}
}
