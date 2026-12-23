package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	rulePreviewTimeout     = 45 * time.Second
	rulePreviewSampleSize  = 4
	rulePreviewPageBudget  = 12
	ruleTrainingPageBudget = 50
	ruleOfficialSource     = "official-api"
)

// CheckRuleReleases reads a bounded sample for local rule previews. It does
// not create a scan job, modify the subscription, or enqueue downloads.
func (a *App) CheckRuleReleases(ctx context.Context, cfg Subscription, currentID int64, report func(github.Release, int, string)) error {
	ctx, cancel := context.WithTimeout(ctx, rulePreviewTimeout)
	defer cancel()
	src, err := a.ruleSource(ctx, cfg)
	if err != nil {
		return err
	}
	includePreview := a.Preferences().Library.IncludePrereleases
	selectSample := func(rows []github.Release) []github.Release {
		var sample []github.Release
		for _, r := range rows {
			if r.ID != currentID && cfg.accepts(r, includePreview) {
				sample = append(sample, r)
				if len(sample) == rulePreviewSampleSize {
					break
				}
			}
		}
		return sample
	}
	rows, err := recentRuleReleases(ctx, src, func(rows []github.Release) bool {
		return len(selectSample(rows)) == rulePreviewSampleSize
	})
	if err != nil {
		return err
	}
	sample := selectSample(rows)
	budget := rulePreviewPageBudget
	for i, r := range sample {
		r, err = readRuleAssets(ctx, src, r, &budget)
		if err != nil {
			return err
		}
		next := emptyString
		if i+indexStep < len(sample) {
			next = sample[i+indexStep].Tag
		}
		report(r, len(sample), next)
	}
	return nil
}

// Keep the first 20 GitHub positions even when a large response forces
// smaller pages. Drafts still consume a position in the original window.
func recentRuleReleases(ctx context.Context, src *github.SubscriptionSource, found func([]github.Release) bool) ([]github.Release, error) {
	var pages releasePages
	enough := func(rows []github.Release) bool {
		return len(pages.Anchors)*pages.Size >= releaseListPageSize || found(rows)
	}
	more, err := pages.advanceBounded(ctx, src, ruleTrainingPageBudget, enough, func([]github.Release) error { return nil })
	if err != nil {
		return nil, err
	}
	if more {
		return nil, github.ErrSubscriptionPage
	}
	return pages.Rows, nil
}

// VerifySubscriptionRepository uses the active entry even when there is no
// release to preview. Saving rules always requires a fresh parent lookup.
func (a *App) VerifySubscriptionRepository(ctx context.Context, cfg Subscription) error {
	path, err := a.Store.HistoryRepository(ctx, cfg.EntryID, cfg.RepositoryID)
	if err != nil {
		return err
	}
	owner, name, _ := strings.Cut(path, slash)
	return a.GitHub.VerifyRepository(ctx, owner, name, cfg.RepositoryID)
}

func (a *App) ruleSource(ctx context.Context, cfg Subscription) (*github.SubscriptionSource, error) {
	path, err := a.Store.HistoryRepository(ctx, cfg.EntryID, cfg.RepositoryID)
	if err != nil {
		return nil, err
	}
	owner, name, _ := strings.Cut(path, slash)
	return a.GitHub.HistoryPreviewSource(ctx, owner, name, cfg.RepositoryID)
}

// RuleRelease never returns a partial page as a training set.
func (a *App) RuleRelease(ctx context.Context, cfg Subscription, r github.Release) (github.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, rulePreviewTimeout)
	defer cancel()
	src, err := a.ruleSource(ctx, cfg)
	if err != nil {
		return github.Release{}, err
	}
	if r.ID <= unsetID {
		match := func(item github.Release) bool { return item.Tag == r.Tag }
		releases, err := recentRuleReleases(ctx, src, func(rows []github.Release) bool {
			return slices.ContainsFunc(rows, match)
		})
		if err != nil {
			return github.Release{}, err
		}
		index := slices.IndexFunc(releases, match)
		if index < firstIndex {
			return github.Release{}, github.ErrSubscriptionIdentity
		}
		r = releases[index]
	}
	budget := ruleTrainingPageBudget
	return readRuleAssets(ctx, src, r, &budget)
}

func readRuleAssets(ctx context.Context, src *github.SubscriptionSource, r github.Release, budget *int) (github.Release, error) {
	if cached, ok := src.CachedAssets(ctx, r); ok {
		return cached, nil
	}
	var scan HistoryBatch
	for *budget > historyBudgetExhausted {
		done, err := scan.readAssets(ctx, src, r, budget)
		if err != nil {
			return github.Release{}, err
		}
		if done {
			r.Assets = scan.Asset.Assets
			r.Provider = ruleOfficialSource
			r.Cached = false
			r.FetchedAt = time.Now().UTC()
			return r, nil
		}
	}
	return github.Release{}, github.ErrSubscriptionPage
}
