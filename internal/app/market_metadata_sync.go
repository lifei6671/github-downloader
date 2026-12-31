package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	marketListingsProgressKey = "market/sync/listings.v1"
	marketStatsProgressKey    = "market/sync/stats.v1"
)

// Scheduling history is independent of the installed list and of the
// verified byte cache. It is never sufficient to authorize a cached file.
type marketFileProgress struct {
	Commit, Digest string
	relayAttempt
}

type marketFileSync struct {
	key     string
	state   marketFileProgress
	err     error
	blocked bool
}

type marketMetadataSync struct {
	listings, stats marketFileSync
}

func (a *App) prepareMarketFile(ctx context.Context, key, commit string, file *github.MarketFile) marketFileSync {
	if file == nil {
		return marketFileSync{}
	}
	m := marketFileSync{key: key}
	err := a.Store.Get(ctx, key, &m.state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		m.err, m.blocked = err, true
		return m
	}
	now := a.catalogNow()
	same := m.state.Commit == commit && m.state.Digest == file.SHA256
	if now.Before(m.state.RetryAfter) || same && network.IsBackground(ctx) && now.Before(m.state.Retry) {
		m.err, m.blocked = ErrCatalogWait, true
		return m
	}
	m.state.Commit, m.state.Digest = commit, file.SHA256
	if !file.Valid() || file.Version != marketIndexVersion {
		m.err = network.ErrMarketFile
	}
	return m
}

func (m *marketFileSync) finish(ctx context.Context, a *App, writeErr error) error {
	if m.key == emptyString {
		return nil
	}
	if m.blocked {
		return m.err
	}
	result := writeErr
	if result == nil {
		result = m.err
	}
	m.state.record(a.catalogNow(), result)
	return errors.Join(result, a.Store.Put(ctx, m.key, m.state))
}

func (m *marketMetadataSync) nextCheck(now, due time.Time) time.Time {
	for _, file := range []*marketFileSync{&m.listings, &m.stats} {
		if file.err == nil {
			continue
		}
		retry := file.state.Retry
		if !file.blocked {
			attempt := relayAttempt{}
			attempt.record(now, file.err)
			retry = attempt.Retry
		}
		if retry.After(now) && retry.Before(due) {
			due = retry
		}
	}
	return due
}

func (a *App) prepareMarketMetadata(ctx context.Context, p CatalogPreview, raw []byte) *marketMetadataSync {
	m := new(marketMetadataSync)
	m.listings = a.prepareMarketFile(ctx, marketListingsProgressKey, p.binding.Commit, p.proof.Listings)
	if p.binding.Schema == catalog.LegacySchemaVersion {
		index, err := readStatsIndex(raw, p.binding.UUID, p.binding.Hash)
		m.stats = a.prepareMarketFile(ctx, marketStatsProgressKey, p.binding.Commit, index.Extensions.Stats)
		if err != nil {
			m.stats.key, m.stats.err = marketStatsProgressKey, err
			m.stats.state.Commit = p.binding.Commit
		}
	}
	return m
}
