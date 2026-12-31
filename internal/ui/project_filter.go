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
	"github.com/lifei6671/github-downloader/internal/network"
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
	keyAssetCheckFailed  = "project_filter_asset_check_failed"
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

type projectAppendState uint8

const (
	appendIdle projectAppendState = iota
	appendLoading
	appendPaused
)

type projectCheckState uint8

const (
	checkPending projectCheckState = iota
	checkRunning
	checkAttempted
	checkRetry
)

// A row's eligibility is independent of whether it fits on the visible page.
type projectMatch uint8

const (
	matchPending projectMatch = iota
	matchIncluded
	matchExcluded
	matchUnverified
)

type projectResultState uint8

const (
	filterReady projectResultState = iota
	filterChecking
	filterIncomplete
	filterNoMatches
)

type projectFilter struct {
	tab                  *ui.Signal[string]
	limit                int
	appendState          projectAppendState
	available            int
	deferred             bool
	retrying             bool
	interrupted          *ui.Signal[error]
	busy, unknown, empty *ui.Signal[bool]
	streaming            *ui.Signal[bool]
	phase                *ui.Signal[searchPhase]
	facts                map[int64]projectFact
	checks               map[int64]projectCheckState
	cancel               context.CancelFunc
	syncCancel           context.CancelFunc
	revision             uint64
}

func searchScopeTab(scope app.SearchScope) string {
	switch scope {
	case app.SearchAllProjects:
		return keyLibraryAll
	case app.SearchWithReleases:
		return keyFilterReleases
	default:
		return keyFilterAssets
	}
}

func newProjectFilter(scope app.SearchScope) projectFilter {
	return projectFilter{
		interrupted: ui.NewSignalFunc[error](nil, nil),
		streaming:   ui.NewSignal(false),
		tab:         ui.NewSignal(searchScopeTab(scope)), limit: app.SearchDisplaySize, busy: ui.NewSignal(false), unknown: ui.NewSignal(false), empty: ui.NewSignal(false),
		phase: ui.NewSignal(searchQuiet), facts: make(map[int64]projectFact), checks: make(map[int64]projectCheckState),
	}
}

// The shared tab control uses localization keys as its selection.
func (f *projectFilter) scope() projectScope { return projectScope(f.tab.Get()) }

func (f *projectFilter) resultState() projectResultState {
	switch {
	case f.busy.Get():
		return filterChecking
	case f.interrupted.Get() != nil:
		return filterIncomplete
	case f.empty.Get():
		return filterNoMatches
	default:
		return filterReady
	}
}

// Keep the last published limit until the next batch is ready to display.
func (f *projectFilter) requestedLimit() int {
	if f.appendState == appendLoading {
		return f.limit + app.SearchDisplaySize
	}
	return f.limit
}

// Once the first confirmed rows are visible, keep them interactive and
// move the remaining work to the existing footer.
func (f *projectFilter) appending() bool {
	return f.busy.Get() && (f.requestedLimit() > app.SearchDisplaySize || f.streaming.Get())
}

func (f *projectFilter) stop() {
	if f.syncCancel != nil {
		f.syncCancel()
		f.syncCancel = nil
	}
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
		// Navigation pauses a batch for explicit retry. A new search instead
		// rolls back an unpublished append to the last visible page.
		for id, state := range f.checks {
			if state == checkRunning {
				if f.appendState == appendLoading {
					delete(f.checks, id)
				} else {
					f.checks[id] = checkRetry
				}
			}
		}
	}
	if f.appendState == appendLoading {
		f.appendState = appendIdle
	}
	f.busy.Set(false)
	f.retrying = false
	f.streaming.Set(false)
	f.phase.Set(searchQuiet)
}

// A detail, library check, marketplace refresh or subscription scan can
// change even a hidden row. Reconcile the unfiltered snapshot off the UI
// thread, without replacing the list while a search request is in flight.
func (p *projectSearch) syncPresence() {
	v, f := p.v, &p.filter
	if v.app == nil || v.app.GitHub == nil || len(p.pages) == emptyCount || v.page.Peek() != pageRelease ||
		f.syncCancel != nil || f.busy.Peek() || p.loading.Peek() || p.detail.Peek() != nil || p.picker.Peek() != nil {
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
	clear(f.checks)
	f.prepare()
}

func (f *projectFilter) prepare() {
	f.stop()
	f.appendState = appendIdle
	// Keep confirmed rows across retries and cancellations. Fallbacks have
	// no expiry extension and are removed along with expired facts below.
	f.interrupted.Set(nil)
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
	// Canceling a check may show all rows temporarily. Remember clicks only,
	// keeping the latest choice available while another preference is saving.
	var pending string
	rememberScope := func(key string) {
		if v.saving.Peek() {
			pending = key
			return
		}
		pending = emptyString
		prefs := v.prefs.Peek()
		if searchScopeTab(prefs.SearchScope) == key {
			return
		}
		switch key {
		case keyLibraryAll:
			prefs.SearchScope = app.SearchAllProjects
		case keyFilterReleases:
			prefs.SearchScope = app.SearchWithReleases
		default:
			prefs.SearchScope = app.SearchWithAssets
		}
		v.savePreferences(prefs)
	}
	ui.Watch(v.saving.Get, func(saving, _ bool) {
		if !saving && pending != emptyString {
			rememberScope(pending)
		}
	})
	change := func(retry bool) {
		v.window.CloseToast(keyFilterIncomplete)
		p.previous = nil
		if retry {
			resume := f.appendState == appendPaused
			assets := projectScope(f.tab.Peek()) == scopeAssets
			for id := range f.checks {
				fact := f.facts[id]
				if fact.expires.IsZero() || !fact.presence.Known(assets) {
					f.checks[id] = checkRetry
				} else {
					delete(f.checks, id)
				}
			}
			f.prepare()
			f.retrying = !assets
			if resume {
				f.appendState = appendLoading
			}
		} else {
			f.reset()
		}
		p.refreshFilter()
	}
	ui.Watch(f.tab.Get, func(next, prev string) {
		if prev != emptyString && next != prev {
			f.limit = app.SearchDisplaySize
			if p.list != nil {
				p.list.reset()
			}
			change(false)
		}
	})
	ui.Show(func() bool { return !p.exactInput() }, func() {
		ui.Row().Style(rowStyle, s.Gap(dip14), s.Shrink(dip0)).Children(func() {
			size := toolbarTabs
			size.choose = func(key string) {
				f.tab.Set(key)
				rememberScope(key)
			}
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
			v.platformFilterTabs(f.tab, size, []string{keyLibraryAll, keyFilterReleases, keyFilterAssets}, false).Label(v.tr(keyCategoryFilter))
			ui.Show(f.busy.Get, func() {
				ui.Text(p.filterLabel).Hidden(p.showResultsMotion).Style(captionStyle, flexible, s.SingleLine(true), s.TextAlign(s.End))
			}, func() {
				ui.Show(func() bool { return f.unknown.Get() || f.interrupted.Get() != nil }, func() {
					ui.Text(func() string {
						if f.empty.Get() && f.interrupted.Get() != nil {
							// The empty panel already carries the incomplete message.
							return emptyString
						}
						if !f.unknown.Get() {
							return v.tr(keyFilterIncomplete)()
						}
						if f.scope() == scopeAssets {
							return v.tr(keyAssetCheckFailed)()
						}
						return v.tr(keyFilterUnknown)()
					}).Style(captionStyle, flexible, s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
					ui.Button(v.tr(keyAssetRetry)).Style(quietButtonStyle).OnClick(func() {
						change(true)
					})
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

func (f *projectFilter) match(item app.Project, mode projectScope) projectMatch {
	if mode == scopeAll {
		return matchIncluded
	}
	// Path-only history cannot participate in an ID-bound check.
	if item.ID <= unsetID {
		return matchExcluded
	}
	assets := mode == scopeAssets
	presence := f.presence(item)
	if !presence.Known(assets) {
		if f.checks[item.ID] == checkAttempted {
			return matchUnverified
		}
		return matchPending
	}
	if presence == github.NoReleases || assets && presence == github.ReleaseWithoutAssets {
		return matchExcluded
	}
	return matchIncluded
}

// Preserve the unfiltered pages for pagination and immediate reset. Local
// previews never trigger remote lookups while the user is typing.
func (p *projectSearch) applyFilter(m *app.SearchMatches) []github.SearchResult {
	f := &p.filter
	mode := projectScope(f.tab.Peek())
	assets := mode == scopeAssets
	limit := f.requestedLimit()
	f.available = emptyCount
	f.deferred = false
	if len(p.pages) == emptyCount || mode == scopeAll {
		f.empty.Set(false)
		return nil
	}
	var todo, outstanding []github.SearchResult
	var unknown bool
	shown := make([]app.Project, emptyCount, len(m.Items))
	for _, item := range m.Items {
		switch f.match(item, mode) {
		case matchExcluded:
			continue
		case matchUnverified:
			unknown = true
		case matchPending:
			if f.interrupted.Peek() != nil {
				continue
			}
			switch f.checks[item.ID] {
			case checkRunning, checkRetry:
				// A local refresh must not publish an unfinished batch.
				outstanding = append(outstanding, item.SearchResult)
			case checkPending:
				if assets && len(shown) >= limit {
					f.deferred = true
				} else {
					todo = append(todo, item.SearchResult)
				}
			}
			continue
		}
		shown = append(shown, item)
	}
	// Finish the interrupted batch before spending requests on later rows.
	if len(outstanding) != emptyCount {
		todo = outstanding
	}
	f.unknown.Set(unknown || len(todo) != emptyCount)
	f.empty.Set(len(shown) == emptyCount && len(m.Items) > emptyCount)
	f.available = len(shown)
	m.Items = shown
	return todo
}

// Only complete, confirmed results can advance to another local batch.
func (p *projectSearch) fillPage() bool {
	f := &p.filter
	if projectScope(f.tab.Peek()) != scopeAssets || f.unknown.Peek() || f.interrupted.Peek() != nil || f.available >= f.requestedLimit() {
		return false
	}
	return p.hasNextPage()
}

func (p *projectSearch) checkFilter(todo []github.SearchResult) {
	f, v := &p.filter, p.v
	if len(todo) == emptyCount && !p.fillPage() {
		f.retrying = false
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	// A tab change can already have confirmed rows in the in-memory facts.
	f.streaming.Set(projectScope(f.tab.Peek()) == scopeAssets && f.available > emptyCount)
	f.cancel = p.startWait(f.requestedLimit() == app.SearchDisplaySize && !f.streaming.Peek(), f.phase, cancel)
	f.busy.Set(true)
	p.filterStep(ctx, v.app.Account.Snapshot(), todo)
}

// Every step belongs to the same cancellable wait. Recompute the number of
// confirmed hits after each batch before starting more release checks.
func (p *projectSearch) filterStep(ctx context.Context, account auth.Snapshot, todo []github.SearchResult) {
	f, v := &p.filter, p.v
	finish := func() {
		visible := !f.appending() && f.phase.Peek() != searchQuiet && !p.loading.Peek()
		f.stop()
		if visible {
			p.revealResults()
		}
	}
	advance := func() {
		missing := p.updateMatches()
		if len(missing) == emptyCount && !p.fillPage() {
			finish()
			return
		}
		p.filterStep(ctx, account, missing)
	}
	if len(todo) == emptyCount {
		// Yield between batches so a tab change can cancel pending work.
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			if !sameSearchAccount(account, v.app.Account.Snapshot()) {
				f.stop()
				return
			}
			p.appendCandidates(p.pages[firstIndex])
			p.unfiltered = p.local.Match(p.input, p.pages, p.expanded)
			advance()
		})
		return
	}
	assets := projectScope(f.tab.Peek()) == scopeAssets
	// Both tabs commit only the current batch. Later candidates remain
	// unattempted if this batch is interrupted.
	if len(todo) > network.ReleaseFilterBatchSize {
		todo = todo[:network.ReleaseFilterBatchSize]
	}
	for _, item := range todo {
		f.checks[item.ID] = checkRunning
	}
	var report github.AssetProgress
	if assets && f.requestedLimit() == app.SearchDisplaySize {
		report = func(hits []github.SearchResult) {
			v.post(func() {
				if ctx.Err() != nil || !sameSearchAccount(account, v.app.Account.Snapshot()) {
					return
				}
				expires := time.Now().Add(app.ProjectFilterLifetime)
				for _, item := range hits {
					f.facts[item.ID] = projectFact{item.Owner, item.Repo, github.ReleaseWithAssets, expires}
				}
				f.streaming.Set(true)
				p.updateMatches()
			})
		}
	}
	v.background(func() {
		found, err := v.app.ProjectReleaseProgress(ctx, account, todo, assets, report)
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			if !sameSearchAccount(account, v.app.Account.Snapshot()) {
				f.stop()
				return
			}
			f.interrupted.Set(err)
			if err != nil && err != context.Canceled && err != github.ErrReleaseFilterIncomplete {
				v.toastError(keyFilterIncomplete, p.failure(err, false))
			} else if err == nil {
				v.window.CloseToast(keyFilterIncomplete)
			}
			expires := time.Now().Add(app.ProjectFilterLifetime)
			for _, item := range todo {
				f.checks[item.ID] = checkAttempted
				f.facts[item.ID] = projectFact{item.Owner, item.Repo, found.Facts[item.ID], expires}
			}
			for _, id := range found.Stale {
				fact := f.facts[id]
				fact.expires = time.Time{}
				f.facts[id] = fact
			}
			advance()
		})
	})
}
