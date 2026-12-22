package app

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	errMarketDisabled = "app market disabled"
	errMarketBrowser  = "cannot open market submission form"
)

var (
	ErrMarketDisabled = errors.New(errMarketDisabled)
	ErrMarketBrowser  = errors.New(errMarketBrowser)
)

// MarketListing records the snapshot revision checked before the handoff.
type MarketListing struct{ Revision int32 }

func (e *MarketListing) Error() string { return github.ErrMarketListed.Error() }
func (e *MarketListing) Unwrap() error { return github.ErrMarketListed }

// Read the current official snapshot without disturbing any market view or
// pending catalog preview. Only a validated unchanged snapshot can be reused.
func (a *App) checkMarketListing(ctx context.Context, repoID int64) (CatalogPreview, error) {
	id, err := a.marketSource(ctx)
	if err != nil {
		return CatalogPreview{}, err
	}
	var prior store.CatalogSource
	if id != unsetID {
		prior, err = a.Store.CatalogSource(ctx, id)
		if err != nil {
			return CatalogPreview{}, err
		}
		if !prior.Enabled {
			return CatalogPreview{}, ErrMarketDisabled
		}
		if a.catalogNow().Before(prior.Retry) {
			return CatalogPreview{}, ErrCatalogWait
		}
	}
	preview, err := a.previewSource(ctx, github.ProjectCatalog, prior)
	if err != nil {
		return CatalogPreview{}, err
	}
	if !preview.binding.IsMarket() || preview.binding.Name != github.ProjectCatalog {
		return CatalogPreview{}, github.ErrCatalogIdentity
	}
	packages := preview.Packages
	if preview.binding.ID != unsetID && preview.Digest == emptyString {
		snapshot, err := readSnapshot(prior)
		if err != nil {
			return CatalogPreview{}, err
		}
		packages = snapshot.Packages
	}
	for _, p := range packages {
		if p.Repository.NumericID() == repoID {
			return CatalogPreview{}, &MarketListing{Revision: preview.Revision}
		}
	}
	return preview, nil
}

// OpenMarketSubmission hands off public metadata for review. GitHub owns
// the final confirmation and the browser's login session.
func (a *App) OpenMarketSubmission(ctx context.Context, entryID, repoID int64, generation uint64, open func(string) error) error {
	// Register under the same lock as Save so a disable/enable cycle cannot
	// revive an earlier request. Only a successful preference write cancels it.
	a.prefs.mu.Lock()
	if !a.prefs.value.Recommendations {
		a.prefs.mu.Unlock()
		return ErrMarketDisabled
	}
	check, cancel := context.WithCancelCause(ctx)
	if a.prefs.marketChecks == nil {
		a.prefs.marketChecks = make(map[context.Context]context.CancelCauseFunc)
	}
	a.prefs.marketChecks[check] = cancel
	a.prefs.mu.Unlock()
	defer func() {
		a.prefs.mu.Lock()
		delete(a.prefs.marketChecks, check)
		a.prefs.mu.Unlock()
		cancel(nil)
	}()
	err := a.openMarketSubmission(check, entryID, repoID, generation, open)
	if err != nil && errors.Is(context.Cause(check), ErrMarketDisabled) {
		return ErrMarketDisabled
	}
	return err
}

func (a *App) openMarketSubmission(ctx context.Context, entryID, repoID int64, generation uint64, open func(string) error) error {
	account := a.GitHub.Account
	if account == nil {
		return auth.ErrReconnect
	}
	user := account.Snapshot()
	if !user.Active {
		return auth.ErrReconnect
	}
	if user.Generation != generation {
		return auth.ErrChanged
	}
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	ctx, stop := account.Bind(ctx, user.Generation)
	defer stop()
	name, localClass, addedAt, err := a.Store.SubmissionEntry(ctx, entryID, repoID)
	if errors.Is(err, sql.ErrNoRows) {
		return github.ErrSubscriptionIdentity
	}
	if err != nil {
		return err
	}
	owner, repo, _ := strings.Cut(name, slash)
	source, parent, err := a.GitHub.CatalogSource(ctx, owner, repo, repoID)
	if err != nil {
		var status *network.StatusError
		if errors.As(err, &status) && status.Status == http.StatusNotFound {
			return github.ErrSubscriptionIdentity
		}
		return err
	}
	if id, generation, active := source.AccountIdentity(); !active || id != user.ID || generation != user.Generation {
		return auth.ErrChanged
	}
	preview, err := a.checkMarketListing(ctx, repoID)
	if err != nil {
		return err
	}
	owner, repo, _ = strings.Cut(parent.FullName, slash)
	definition := catalog.Package{Repository: catalog.Repository{Owner: owner, Name: repo}}
	icon, err := a.Library.Icons.SubmissionIcon(ctx, entryID, parent.FullName, parent.DefaultBranch)
	if err != nil {
		return err
	}
	hints := github.MarketSuggestions{Category: submissionCategory(preview.Source.Categories, source.Topics, localClass), Description: parent.Description, Icon: icon}
	form, err := a.catalogReader().MarketSubmission(ctx, parent.FullName, definition.SubmissionPath(), hints)
	if errors.Is(err, github.ErrMarketListed) {
		return &MarketListing{Revision: preview.Revision}
	}
	if err != nil {
		return err
	}
	// Re-adding a removed repository reuses its row ID.
	current, _, currentAddedAt, err := a.Store.SubmissionEntry(ctx, entryID, repoID)
	if errors.Is(err, sql.ErrNoRows) {
		return github.ErrSubscriptionIdentity
	}
	if err != nil {
		return err
	}
	if current != name || currentAddedAt != addedAt {
		return github.ErrSubscriptionIdentity
	}
	if !a.Preferences().Recommendations {
		return ErrMarketDisabled
	}
	if !source.Valid() {
		return auth.ErrChanged
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = open(form); err != nil {
		return ErrMarketBrowser
	}
	return nil
}

// Snapshot of registry automation/policy.json classification.strong. The
// actual list of allowed categories always comes from the official snapshot.
//
//go:embed market_topics.json
var marketTopicBytes []byte
var marketTopics map[string]string

func init() {
	if err := json.Unmarshal(marketTopicBytes, &marketTopics); err != nil {
		panic(err)
	}
}

func submissionCategory(categories []catalog.Category, topics []string, local string) string {
	selected := emptyString
	for _, topic := range topics {
		if id, ok := marketTopics[strings.ToLower(topic)]; ok {
			if selected != emptyString && selected != id {
				return emptyString
			}
			selected = id
		}
	}
	// Only the official label can leave the client, never a personal name.
	local = strings.TrimSpace(local)
	for _, c := range categories {
		if selected != emptyString {
			if c.ID == selected {
				return c.Name
			}
			continue
		}
		x, ok := marketDictionary.Categories[c.ID]
		if local != emptyString && (strings.EqualFold(local, c.Name) || strings.EqualFold(local, c.ID) ||
			ok && (x.Zh == c.Name || x.En == c.Name) && (strings.EqualFold(local, x.Zh) || strings.EqualFold(local, x.En))) {
			return c.Name
		}
	}
	return emptyString
}
