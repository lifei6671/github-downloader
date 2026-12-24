package ui

import (
	"context"
	"maps"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	keyFilterCancel      = "project_filter_cancel"
	keyFilterReleases    = "project_filter_releases"
	keyFilterAssets      = "project_filter_assets"
	keyFilterReleaseHint = "project_filter_release_hint"
	keyFilterAssetHint   = "project_filter_asset_hint"
	keyFilterAssetBusy   = "project_filter_asset_busy"
	keyFilterBusy        = "project_filter_busy"
	keyFilterUnknown     = "project_filter_unknown"
	keyFilterIncomplete  = "project_filter_incomplete"
	keyFilterUnverified  = "project_filter_unverified"
	keyFilterEmpty       = "project_filter_empty"
)

type projectScope string

const (
	scopeAll      projectScope = keyLibraryAll
	scopeReleases projectScope = keyFilterReleases
	scopeAssets   projectScope = keyFilterAssets
)

type projectFact struct {
	owner, repo string
	presence    github.ReleasePresence
	expires     time.Time
}

type projectFilter struct {
	tab                  *ui.Signal[string]
	limit                int
	available            int
	interrupted          *ui.Signal[error]
	busy, unknown, empty *ui.Signal[bool]
	phase                *ui.Signal[searchPhase]
	facts                map[int64]projectFact
	attempted            map[int64]bool
	cancel               context.CancelFunc
	syncCancel           context.CancelFunc
	revision             uint64
}

func newProjectFilter() projectFilter {
	return projectFilter{
		interrupted: ui.NewSignalFunc[error](nil, nil),
		tab:         ui.NewSignal(string(scopeAssets)), limit: github.SearchPageSize, busy: ui.NewSignal(false), unknown: ui.NewSignal(false), empty: ui.NewSignal(false),
		phase: ui.NewSignal(searchQuiet), facts: make(map[int64]projectFact), attempted: make(map[int64]bool),
	}
}

// The shared tab control uses localization keys as its selection.
func (f *projectFilter) scope() projectScope { return projectScope(f.tab.Get()) }

// The first batch owns the central orbit. Later batches keep the list
// mounted and show progress in its footer.
func (f *projectFilter) appending() bool {
	return f.busy.Get() && f.limit > github.SearchPageSize
}

func (f *projectFilter) stop() {
	if f.syncCancel != nil {
		f.syncCancel()
		f.syncCancel = nil
	}
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.busy.Set(false)
	f.phase.Set(searchQuiet)
}

// A detail, library check, marketplace refresh or subscription scan can
// change even a hidden row. Reconcile the unfiltered snapshot off the UI
// thread, without replacing the list while a search request is in flight.
func (p *projectSearch) syncPresence() {
	v, f := p.v, &p.filter
	if v.app == nil || v.app.GitHub == nil || len(p.pages) == emptyCount || v.page.Peek() != pageRelease ||
		f.syncCancel != nil || f.busy.Peek() || p.loading.Peek() != emptyCount || p.detail.Peek() != nil || p.picker.Peek() != nil {
		return
	}
	revision := v.app.GitHub.PresenceRevision()
	if revision == f.revision {
		return
	}
	rows := make([]github.SearchResult, emptyCount, len(p.unfiltered.Items))
	for _, item := range p.unfiltered.Items {
		rows = append(rows, item.SearchResult)
	}
	ctx, cancel := context.WithCancel(v.ctx)
	f.syncCancel = cancel
	account := v.app.Account.Snapshot()
	v.background(func() {
		found := v.app.CachedProjectReleases(ctx, account, rows)
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			f.syncCancel = nil
			if !sameSearchAccount(account, v.app.Account.Snapshot()) || f.busy.Peek() || revision != v.app.GitHub.PresenceRevision() {
				return
			}
			f.revision = revision
			changed := false
			expires := time.Now().Add(app.ProjectFilterLifetime)
			for _, item := range rows {
				old := f.facts[item.ID]
				value, ok := found[item.ID]
				if !ok || old.presence == value {
					continue
				}
				changed = true
				f.facts[item.ID] = projectFact{item.Owner, item.Repo, value, expires}
			}
			if changed && projectScope(f.tab.Peek()) != scopeAll {
				p.refreshFilter()
			}
		})
	})
}

func (f *projectFilter) reset() {
	f.stop()
	if f.interrupted.Peek() != nil {
		// Retry against the original SQLite timestamps, including stale
		// negatives that would otherwise suppress the next check.
		clear(f.facts)
		f.interrupted.Set(nil)
	}
	clear(f.attempted)
	f.unknown.Set(false)
	f.empty.Set(false)
	f.available = emptyCount
	now := time.Now()
	maps.DeleteFunc(f.facts, func(_ int64, item projectFact) bool { return !now.Before(item.expires) })
}

func (p *projectSearch) filterLabel() string {
	if p.filter.scope() == scopeAssets {
		return p.v.tr(keyFilterAssetBusy)()
	}
	return p.v.tr(keyFilterBusy)()
}

func (p *projectSearch) filterControls() {
	f, v := &p.filter, p.v
	change := func() {
		f.reset()
		p.previous = nil
		if p.list != nil {
			p.list.reset()
		}
		p.refreshFilter()
	}
	ui.Watch(f.tab.Get, func(next, prev string) {
		if prev != emptyString && next != prev {
			f.limit = github.SearchPageSize
			change()
		}
	})
	ui.Show(func() bool { return !p.exactInput() }, func() {
		ui.Row().Style(rowStyle, s.Gap(dip14), s.Shrink(dip0)).Children(func() {
			size := compactTabs
			size.inset = func() float32 { return dip12 }
			size.tooltip = func(key string) string {
				switch projectScope(key) {
				case scopeReleases:
					return v.tr(keyFilterReleaseHint)()
				case scopeAssets:
					return v.tr(keyFilterAssetHint)()
				default:
					return emptyString
				}
			}
			v.filterTabs(f.tab, size, keyLibraryAll, keyFilterReleases, keyFilterAssets).Label(v.tr(keyCategoryFilter))
			ui.Show(f.busy.Get, func() {
				ui.Text(p.filterLabel).Hidden(p.showResultsMotion).Style(captionStyle, flexible, s.SingleLine(true), s.TextAlign(s.End))
			}, func() {
				ui.Show(func() bool { return f.unknown.Get() || f.interrupted.Get() != nil }, func() {
					ui.Text(func() string {
						if err := f.interrupted.Get(); err != nil && !f.unknown.Get() {
							if err == context.Canceled || err == github.ErrReleaseFilterIncomplete {
								return v.tr(keyFilterIncomplete)()
							}
							if msg := v.quotaText(projectQuotaState{}, false, err); msg != emptyString {
								return msg
							}
							return errorText(v.language.Get(), err, false)
						}
						return v.tr(keyFilterUnknown)()
					}).Style(captionStyle, flexible, s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
					ui.Button(v.tr(keyAssetRetry)).Style(quietButtonStyle).OnClick(change)
				})
			})
		})
	})
}

func (f *projectFilter) presence(item app.Project) github.ReleasePresence {
	fact := f.facts[item.ID]
	if fact.owner != item.Owner || fact.repo != item.Repo {
		return github.PresenceUnknown
	}
	return fact.presence
}

// Preserve the unfiltered pages for pagination and immediate reset. Local
// previews never trigger remote lookups while the user is typing.
func (p *projectSearch) applyFilter(m *app.SearchMatches) []github.SearchResult {
	f := &p.filter
	mode := projectScope(f.tab.Peek())
	assets := mode == scopeAssets
	f.available = emptyCount
	if len(p.pages) == emptyCount || mode == scopeAll {
		f.empty.Set(false)
		return nil
	}
	var todo []github.SearchResult
	var unknown bool
	shown := make([]app.Project, emptyCount, len(m.Items))
	for _, item := range m.Items {
		// Path-only history remains available in local previews and All.
		// It cannot participate in an ID-bound release check or its retry.
		if item.ID <= unsetID {
			continue
		}
		presence := f.presence(item)
		if !presence.Known(assets) {
			unknown = true
			if !f.attempted[item.ID] && f.interrupted.Peek() == nil {
				todo = append(todo, item.SearchResult)
			}
		} else if presence == github.NoReleases || assets && presence == github.ReleaseWithoutAssets {
			continue
		}
		shown = append(shown, item)
	}
	f.unknown.Set(unknown)
	f.empty.Set(len(shown) == emptyCount && len(m.Items) > emptyCount)
	// Keep overflow in the unfiltered snapshot, including on the last
	// remote page. The next click can reveal it without a search request.
	f.available = len(shown)
	if assets && f.available > f.limit {
		shown = shown[:f.limit]
	}
	m.Items = shown
	return todo
}

// Only complete, confirmed results can trigger another automatic request.
// Failed or incomplete pages keep their manual retry affordance.
func (p *projectSearch) fillPage() int {
	f := &p.filter
	if projectScope(f.tab.Peek()) != scopeAssets || f.unknown.Peek() || f.interrupted.Peek() != nil || f.available >= f.limit || p.retry.Peek() != emptyCount {
		return emptyCount
	}
	return nextSearchPage(p.pages)
}

func (p *projectSearch) checkFilter(todo []github.SearchResult) {
	f, v := &p.filter, p.v
	page := p.fillPage()
	if len(todo) == emptyCount && page == emptyCount {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	f.cancel = p.startWait(f.limit == github.SearchPageSize, f.phase, cancel)
	f.busy.Set(true)
	p.filterStep(ctx, v.app.Account.Snapshot(), todo, page)
}

// Every step belongs to the same cancellable wait. Check each raw page
// before requesting the next one, keeping the orbit and slow timer alive.
func (p *projectSearch) filterStep(ctx context.Context, account auth.Snapshot, todo []github.SearchResult, page int) {
	f, v := &p.filter, p.v
	finish := func() {
		visible := f.limit == github.SearchPageSize && f.phase.Peek() != searchQuiet && p.loading.Peek() == emptyCount
		f.stop()
		if visible {
			p.revealResults()
		}
	}
	advance := func() {
		missing := p.updateMatches()
		next := p.fillPage()
		if len(missing) == emptyCount && next == emptyCount {
			finish()
			return
		}
		p.filterStep(ctx, account, missing, next)
	}
	if page != emptyCount {
		p.readPage(ctx, account, page, func(data github.SearchPage, err error) {
			if !p.acceptPage(page, data, err) {
				if p.retry.Peek() == page {
					p.updateMatches()
				}
				finish()
				return
			}
			p.unfiltered = p.local.Match(p.input, p.pages, p.expanded)
			advance()
		})
		return
	}
	assets := projectScope(f.tab.Peek()) == scopeAssets
	v.background(func() {
		found, err := v.app.ProjectReleases(ctx, account, todo, assets)
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			if !sameSearchAccount(account, v.app.Account.Snapshot()) {
				f.stop()
				return
			}
			f.interrupted.Set(err)
			expires := time.Now().Add(app.ProjectFilterLifetime)
			for _, item := range todo {
				f.attempted[item.ID] = true
				f.facts[item.ID] = projectFact{item.Owner, item.Repo, found[item.ID], expires}
			}
			advance()
		})
	})
}
