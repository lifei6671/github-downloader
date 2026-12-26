package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// ReleasePresence describes search rows only. A positive result never
// supplies a release identity, a download URL or a tracking snapshot.
type ReleasePresence uint8

const (
	PresenceUnknown ReleasePresence = iota
	NoReleases
	HasRelease // At least one published release, older attachments not checked.
	ReleaseWithoutAssets
	ReleaseWithAssets
)

const (
	filterPageLimit               = network.ReleaseFilterPages
	publicGraphVisibility         = "PUBLIC"
	errMsgReleaseFilterIncomplete = "incomplete release filter response"
)

var ErrReleaseFilterIncomplete = errors.New(errMsgReleaseFilterIncomplete)

func (r ReleasePresence) Known(assets bool) bool {
	return r != PresenceUnknown && (!assets || r != HasRelease)
}

func (r ReleasePresence) complete() ReleasePresence {
	if r == HasRelease {
		return ReleaseWithoutAssets
	}
	if r == PresenceUnknown {
		return NoReleases
	}
	return r
}

type filterRepo struct {
	DatabaseID                int64
	NameWithOwner, Visibility string
	Releases                  struct {
		Nodes []*struct {
			IsDraft       *bool
			ReleaseAssets struct{ TotalCount *int }
		}
		PageInfo struct {
			HasNextPage *bool
			EndCursor   string
		}
	}
}

func (r filterRepo) presence(prior ReleasePresence) (ReleasePresence, string) {
	list := r.Releases
	more := list.PageInfo.HasNextPage
	if list.Nodes == nil || more == nil || len(list.Nodes) > ReleasesPageSize {
		return prior, emptyString
	}
	for _, node := range list.Nodes {
		if node == nil || node.IsDraft == nil {
			return prior, emptyString
		}
		if *node.IsDraft {
			continue
		}
		prior = HasRelease
		count := node.ReleaseAssets.TotalCount
		if count == nil || *count < emptyCount {
			return prior, emptyString
		}
		if *count > emptyCount {
			return ReleaseWithAssets, emptyString
		}
	}
	if !*more {
		return prior.complete(), emptyString
	}
	return prior, list.PageInfo.EndCursor
}

func (c *Client) filterGraph(ctx context.Context, generation uint64, targets []network.ReleaseFilterTarget, step int) (map[string]filterRepo, error) {
	ctx, endpoint, err := network.ReleaseFilterRequest(ctx, targets, step)
	if err != nil {
		return nil, err
	}
	res, err := c.Account.Get(ctx, generation, endpoint)
	if err != nil {
		return nil, err
	}
	var response struct{ Data map[string]filterRepo }
	if err = errors.Join(decodeLimitedAPI(res, &response, network.MetadataResponseLimit), res.Body.Close()); err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || response.Data == nil {
		return nil, ErrSearchResponse
	}
	// GitHub can return partial data. Each alias must pass its own identity
	// and completeness checks, even when the HTTP status is successful.
	return response.Data, nil
}

// AssetProgress receives only newly confirmed matches. The final result
// remains authoritative for failures, stale fallback and pagination.
type AssetProgress func([]SearchResult)

func (report AssetProgress) publish(items []SearchResult, states map[int64]ReleasePresence) {
	if report == nil {
		return
	}
	var hits []SearchResult
	for _, item := range items {
		if states[item.ID] == ReleaseWithAssets {
			hits = append(hits, item)
		}
	}
	if len(hits) != emptyCount {
		report(hits)
	}
}

func (c *Client) filterBatches(ctx context.Context, generation uint64, items []SearchResult, assets bool, out map[int64]ReleasePresence, denied map[int64]bool, report AssetProgress) error {
	targets := make([]network.ReleaseFilterTarget, len(items))
	for i, item := range items {
		targets[i].Path = item.Owner + slash + item.Repo
	}
	for page := firstPage; page <= network.ReleaseFilterLastStep && len(items) > emptyCount; page++ {
		data, err := c.filterGraph(ctx, generation, targets, page)
		if err != nil {
			if ReleaseAccessDenied(err) {
				for _, item := range items {
					denied[item.ID] = true
				}
			}
			return err
		}
		var next []SearchResult
		pending := targets[:emptyCount]
		for i, item := range items {
			repo, present := data[fmt.Sprintf(network.ReleaseFilterAlias, i)]
			if present && (repo.DatabaseID != item.ID || repo.Visibility != publicGraphVisibility || !strings.EqualFold(repo.NameWithOwner, item.Owner+slash+item.Repo)) {
				denied[item.ID] = true
				continue
			}
			status, cursor := repo.presence(out[item.ID])
			out[item.ID] = status
			if !status.Known(assets) && cursor != emptyString && cursor != targets[i].After {
				next = append(next, item)
				pending = append(pending, network.ReleaseFilterTarget{Path: targets[i].Path, After: cursor})
			}
		}
		report.publish(items, out)
		items, targets = next, pending
	}
	return nil
}

// SearchReleasePresence is opt-in, bounded and lower priority than opening
// a repository. Anonymous reads never write to the verified release cache.
func (c *Client) SearchReleasePresence(ctx context.Context, items []SearchResult, assets bool, account auth.Snapshot) (map[int64]ReleasePresence, error) {
	result, err := c.SearchReleaseProgress(ctx, items, assets, account, nil)
	return result.Facts, err
}

// ReleaseChecks separates usable evidence from its lifetime. A fallback
// can be displayed for this attempt but must not suppress a later retry.
type ReleaseChecks struct {
	Facts map[int64]ReleasePresence
	Stale []int64
}

func (c *Client) SearchReleaseProgress(ctx context.Context, items []SearchResult, assets bool, account auth.Snapshot, report AssetProgress) (ReleaseChecks, error) {
	current := func() bool {
		a := c.account()
		return a.ID == account.ID && a.Generation == account.Generation && a.Active == account.Active
	}
	if !current() {
		return ReleaseChecks{}, auth.ErrChanged
	}
	if len(items) > network.ReleaseFilterBatchSize {
		return ReleaseChecks{}, ErrSearchResponse
	}
	caller := ctx
	ctx, stop := context.WithTimeout(network.FirstHop(network.Background(ctx)), releaseTimeout)
	defer stop()
	out := make(map[int64]ReleasePresence, len(items))
	fallback := make(map[int64]ReleasePresence)
	scope := presenceScope(account)
	var missing []SearchResult
	reader := c.presenceReader(ctx, items, scope)
	for _, item := range items {
		if ctx.Err() != nil {
			return ReleaseChecks{}, ctx.Err()
		}
		if !validRepo(item.Owner, item.Repo) || item.ID <= unsetID {
			continue
		}
		cached, fresh := reader.cachedPresence(ctx, item, scope)
		if cached.State.Known(assets) {
			if fresh {
				out[item.ID] = cached.State
				continue
			}
			fallback[item.ID] = cached.State
		}
		missing = append(missing, item)
	}
	report.publish(items, out)
	started := time.Now().UTC()
	denied := make(map[int64]bool)
	var err error
	if account.Active {
		err = c.filterBatches(ctx, account.Generation, missing, assets, out, denied, report)
	} else {
		for _, item := range missing {
			if !current() {
				return ReleaseChecks{}, auth.ErrChanged
			}
			out[item.ID], err = c.filterPublic(ctx, item, assets, out[item.ID])
			if err != nil {
				if ReleaseAccessDenied(err) || RepositoryUnavailable(err) {
					denied[item.ID] = true
				}
				break
			}
			report.publish([]SearchResult{item}, out)
		}
	}
	if !current() || errors.Is(err, auth.ErrChanged) {
		return ReleaseChecks{}, auth.ErrChanged
	}
	if errors.Is(caller.Err(), context.Canceled) {
		return ReleaseChecks{}, caller.Err()
	}
	// A null or mismatched GraphQL alias leaves the batch incomplete even
	// when the HTTP request succeeded. Keep confirmed siblings for retry.
	if err == nil && len(denied) != emptyCount {
		err = ErrReleaseFilterIncomplete
	}
	// Never seed pagination from stale data or renew a fallback's timestamp.
	// A complete answer for one alias survives a later page failing for another.
	result := ReleaseChecks{Facts: out}
	for _, item := range missing {
		state := out[item.ID]
		if denied[item.ID] {
			delete(out, item.ID)
			c.savePresence(caller, item, scope, presenceRecord{PresenceUnknown, started})
		} else if state.Known(assets) {
			c.savePresence(caller, item, scope, presenceRecord{state, started})
		} else {
			// A partial alias or a page limit can leave a check unresolved
			// even when the transport succeeded. A fallback cannot finish it.
			if err == nil {
				err = ErrReleaseFilterIncomplete
			}
			if old := fallback[item.ID]; old != PresenceUnknown && !(state == HasRelease && old == NoReleases) {
				out[item.ID] = old
				result.Stale = append(result.Stale, item.ID)
			}
		}
	}
	return result, err
}

// A source archive is generated by GitHub and is never in the REST assets
// array. Missing asset information cannot establish an empty array.
func (c *Client) filterPublic(ctx context.Context, item SearchResult, assets bool, prior ReleasePresence) (ReleasePresence, error) {
	q := Query{Owner: item.Owner, Repo: item.Repo}
	complete := true
	for page := firstPage; page <= filterPageLimit; page++ {
		list, err := c.readList(ctx, q, auth.Snapshot{}, page, ReleasesPageSize, emptyString, emptyString)
		if err != nil {
			return prior, err
		}
		for _, r := range list.Items {
			prior = HasRelease
			if len(r.Assets) > emptyCount {
				return ReleaseWithAssets, nil
			}
			if r.Assets == nil {
				complete = false
			}
		}
		if !list.More {
			if complete {
				return prior.complete(), nil
			}
			break
		}
		if prior.Known(assets) {
			break
		}
	}
	return prior, nil
}
