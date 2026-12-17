package catalog

import (
	"context"
	"errors"
	"fmt"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"time"
)

const (
	scanLimit    = 100
	collectError = "%s: %w"
)

// Collect has no implicit cache, fallback provider or desktop identity.
func (t Tree) Collect(ctx context.Context, client *github.Client, old Catalog, now func() time.Time) (Facts, error) {
	f := Facts{ID: t.ID, Observations: []Observation{}}
	if old.ID != empty && old.ID != t.ID {
		return Facts{}, errors.New(errBinding)
	}
	prev, _ := old.index()
	for _, p := range t.Packages {
		if err := ctx.Err(); err != nil {
			return Facts{}, err
		}
		repo := p.Repository
		src, err := client.HistoryPreviewSource(ctx, repo.Owner, repo.Name, number(repo.ID))
		o := Observation{ID: p.ID, Repository: repo, Policy: p.Policy, Assets: []Asset{}}
		if err == nil {
			err = o.collect(ctx, src)
		} else if prev[p.ID] != p.Hash() {
			return Facts{}, fmt.Errorf(collectError, p.ID, err)
		}
		if ctx.Err() != nil {
			return Facts{}, ctx.Err()
		}
		if err != nil {
			o.Status = Unavailable
			o.Issue = Retry
			if errors.Is(err, ErrChanged) || errors.Is(err, github.ErrSubscriptionIdentity) {
				o.Issue = Changed
			}
		}
		o.Observed = now().UTC().Format(time.RFC3339)
		f.Observations = append(f.Observations, o)
	}
	return f, nil
}
func (o *Observation) collect(ctx context.Context, src *github.SubscriptionSource) error {
	r, err := selectRelease(ctx, src, o.Policy)
	if err != nil {
		return err
	}
	if r.ID == zero {
		o.Status = NoRelease
		o.Complete = true
		return nil
	}
	scan := src.NewAssetScan(r, network.SubscriptionAssetPageSize)
	for range scanLimit {
		more, err := src.ReadAssets(ctx, &scan)
		if err != nil {
			return err
		}
		if !more {
			break
		}
	}
	if scan.Status != github.AssetsComplete {
		return ErrIncomplete
	}
	o.Status = Ready
	o.Complete = true
	o.Release = &Release{digits(r.ID), r.Tag, r.Prerelease, r.PublishedAt.UTC().Format(time.RFC3339)}
	for _, a := range scan.Assets {
		o.Assets = append(o.Assets, Asset{digits(a.ID), a.Name, a.Size, a.SHA256()})
	}
	return nil
}
