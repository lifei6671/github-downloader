package app

import (
	"context"
	"slices"
	"sync"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	searchResultLifetime = 5 * time.Minute
	searchEmptyLifetime  = time.Minute
	searchCacheLimit     = 32
)

// Page size and query qualifiers are fixed for the life of this in-memory cache.
type searchAccount struct {
	id         int64
	generation uint64
	active     bool
}

type searchPageKey struct {
	searchAccount
	term string
	page int
}

type cachedSearchPage struct {
	result        github.SearchPage
	expires, used time.Time
}

type searchWaiter struct{ ctx context.Context }
type pendingSearch struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters map[*searchWaiter]struct{}
	result  github.SearchPage
	err     error
}

// Check actual contexts too: a second submission can arrive before a cancelled
// caller has run its cleanup, including when searching A, B, then A again.
func (p *pendingSearch) wanted() bool {
	for waiter := range p.waiters {
		if waiter.ctx.Err() == nil {
			return true
		}
	}
	return false
}

type projectSearchCache struct {
	mu      sync.Mutex
	pages   map[searchPageKey]cachedSearchPage
	pending map[searchPageKey]*pendingSearch
}

func (a *App) projectAccount() searchAccount {
	if a.GitHub.Account == nil {
		return searchAccount{}
	}
	s := a.GitHub.Account.Snapshot()
	return searchAccount{s.ID, s.Generation, s.Active}
}

// ClearProjectSearch drops the account's query strings and detaches any in-flight requests.
func (a *App) ClearProjectSearch() {
	cache := &a.search
	cache.mu.Lock()
	defer cache.mu.Unlock()
	clear(cache.pages)
	for _, p := range cache.pending {
		p.cancel()
	}
	clear(cache.pending)
}

// InvalidateProjectSearch drops all pages containing a stale repository
// identity without invalidating unrelated search terms.
func (a *App) InvalidateProjectSearch(id int64) {
	a.search.mu.Lock()
	defer a.search.mu.Unlock()
	for key, page := range a.search.pages {
		if slices.ContainsFunc(page.result.Items, func(item github.SearchResult) bool { return item.ID == id }) {
			delete(a.search.pages, key)
		}
	}
}

func (cache *projectSearchCache) remember(key searchPageKey, result github.SearchPage, now time.Time) {
	if cache.pages == nil {
		cache.pages = make(map[searchPageKey]cachedSearchPage)
	}
	if len(cache.pages) >= searchCacheLimit {
		var oldest searchPageKey
		var used time.Time
		for k, p := range cache.pages {
			if used.IsZero() || p.used.Before(used) {
				oldest, used = k, p.used
			}
		}
		delete(cache.pages, oldest)
	}
	ttl := searchResultLifetime
	if len(result.Items) == emptyCount {
		ttl = searchEmptyLifetime
	}
	cache.pages[key] = cachedSearchPage{result, now.Add(ttl), now}
}

func copySearchPage(p github.SearchPage) github.SearchPage {
	p.Items = slices.Clone(p.Items)
	return p
}

// SearchProjects caches only validated, complete online pages. Local state is merged by Match.
func (a *App) SearchProjects(ctx context.Context, term string, page int) (github.SearchPage, error) {
	if err := ctx.Err(); err != nil {
		return github.SearchPage{}, err
	}
	key := searchPageKey{a.projectAccount(), term, page}
	cache := &a.search
	cache.mu.Lock()
	now := time.Now()
	if hit, ok := cache.pages[key]; ok {
		if now.Before(hit.expires) {
			hit.used = now
			cache.pages[key] = hit
			cache.mu.Unlock()
			return copySearchPage(hit.result), nil
		}
		delete(cache.pages, key)
	}
	p := cache.pending[key]
	waiter := &searchWaiter{ctx}
	if p == nil || !p.wanted() {
		if p != nil {
			p.cancel()
		}
		if cache.pending == nil {
			cache.pending = make(map[searchPageKey]*pendingSearch)
		}
		call, cancel := context.WithCancel(context.WithoutCancel(ctx))
		p = &pendingSearch{done: make(chan struct{}), cancel: cancel, waiters: map[*searchWaiter]struct{}{waiter: {}}}
		cache.pending[key] = p
		go a.fetchProjectPage(call, key, p)
	} else {
		p.waiters[waiter] = struct{}{}
	}
	cache.mu.Unlock()
	select {
	case <-p.done:
		if err := ctx.Err(); err != nil {
			return github.SearchPage{}, err
		}
		return copySearchPage(p.result), p.err
	case <-ctx.Done():
		cache.mu.Lock()
		delete(p.waiters, waiter)
		last := len(p.waiters) == emptyCount
		if last {
			if cache.pending[key] == p {
				delete(cache.pending, key)
			}
			p.cancel()
		}
		cache.mu.Unlock()
		if last {
			<-p.done
		}
		return github.SearchPage{}, ctx.Err()
	}
}

func (a *App) fetchProjectPage(ctx context.Context, key searchPageKey, p *pendingSearch) {
	defer p.cancel()
	defer close(p.done)
	account := auth.Snapshot{ID: key.id, Generation: key.generation, Active: key.active}
	p.result, p.err = a.GitHub.SearchRepositoriesFor(ctx, key.term, key.page, account)
	cache := &a.search
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.pending[key] != p {
		p.result, p.err = github.SearchPage{}, context.Canceled
		return
	}
	delete(cache.pending, key)
	if key.searchAccount != a.projectAccount() {
		p.result, p.err = github.SearchPage{}, auth.ErrChanged
	} else if p.err == nil && !p.result.Partial && p.wanted() {
		cache.remember(key, p.result, time.Now())
	}
}
