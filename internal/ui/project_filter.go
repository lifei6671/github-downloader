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
	keyFilterCancel       = "project_filter_cancel"
	keyFilterReleases     = "project_filter_releases"
	keyFilterAssets       = "project_filter_assets"
	keyFilterReleaseHint  = "project_filter_release_hint"
	keyFilterAssetHint    = "project_filter_asset_hint"
	keyFilterAssetBusy    = "project_filter_asset_busy"
	keyFilterBusy         = "project_filter_busy"
	keyFilterUnknown      = "project_filter_unknown"
	keyAssetCheckFailed   = "project_filter_asset_check_failed"
	keyAssetStatusUnknown = "project_filter_asset_status_unknown"
	keyFilterIncomplete   = "project_filter_incomplete"
	keyFilterUnverified   = "project_filter_unverified"
	keyFilterEmpty        = "project_filter_empty"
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

type projectFilter struct {
	tab                  *ui.Signal[string]
	limit                int
	appendState          projectAppendState
	available            int
	deferred             bool
	interrupted          *ui.Signal[error]
	busy, unknown, empty *ui.Signal[bool]
	streaming            *ui.Signal[bool]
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
		streaming:   ui.NewSignal(false),
		tab:         ui.NewSignal(string(scopeAssets)), limit: app.SearchDisplaySize, busy: ui.NewSignal(false), unknown: ui.NewSignal(false), empty: ui.NewSignal(false),
		phase: ui.NewSignal(searchQuiet), facts: make(map[int64]projectFact), attempted: make(map[int64]bool),
	}
}

// The shared tab control uses localization keys as its selection.
func (f *projectFilter) scope() projectScope { return projectScope(f.tab.Get()) }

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
	}
	if f.appendState == appendLoading {
		f.appendState = appendIdle
	}
	f.busy.Set(false)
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
	f.stop()
	f.appendState = appendIdle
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
	change := func(resume bool) {
		v.window.CloseToast(keyFilterIncomplete)
		if resume {
			// Navigation cancelled the worker, not the completed batches.
			// Keep fresh facts and the reading position while resuming.
			f.interrupted.Set(nil)
		}
		f.reset()
		p.previous = nil
		if resume {
			f.appendState = appendLoading
		} else if p.list != nil {
			p.list.reset()
		}
		p.refreshFilter()
	}
	ui.Watch(f.tab.Get, func(next, prev string) {
		if prev != emptyString && next != prev {
			f.limit = app.SearchDisplaySize
			change(false)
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
						change(f.appendState == appendPaused)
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
			// All may already have exposed several batches. On interruption
			// keep unverified rows only from batches that were checked.
			if !f.attempted[item.ID] {
				if f.interrupted.Peek() != nil {
					continue
				}
				if assets && len(shown) >= limit {
					f.deferred = true
					continue
				}
				todo = append(todo, item.SearchResult)
				if assets {
					continue
				}
			}
			unknown = true
		} else if presence == github.NoReleases || assets && presence == github.ReleaseWithoutAssets {
			continue
		}
		shown = append(shown, item)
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
	if assets && len(todo) > network.ReleaseFilterBatchSize {
		todo = todo[:network.ReleaseFilterBatchSize]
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
				f.attempted[item.ID] = true
				f.facts[item.ID] = projectFact{item.Owner, item.Repo, found[item.ID], expires}
			}
			advance()
		})
	})
}
