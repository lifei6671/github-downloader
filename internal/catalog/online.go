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
	return t.collect(ctx, client, old, now, Batch{})
}
func (t Tree) collect(ctx context.Context, client *github.Client, old Catalog, now func() time.Time, batch Batch) (Facts, error) {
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
		src, meta, err := client.CatalogSource(ctx, repo.Owner, repo.Name, number(repo.ID))
		o := Observation{ID: p.ID, Repository: repo, Policy: p.Policy, Assets: []Asset{}}
		if err == nil {
			// Date the verified parent before fetching any release or asset
			// pages. A failed release request cannot invalidate this sample.
			if batch.Stats != nil {
				s := MarketStats{Stars: meta.Stars, Language: meta.Language, Checked: now().UTC().Format(time.RFC3339)}
				if src.Topics != nil {
					s.Topics = &src.Topics
				}
				if s.valid() {
					batch.Stats[p.ID] = s
				}
			}
			err = o.collect(ctx, src)
		} else if prev[p.ID] != p.PublishedHash() {
			return Facts{}, fmt.Errorf(collectError, p.ID, err)
		}
		if ctx.Err() != nil {
			return Facts{}, ctx.Err()
		}
		if errors.Is(err, ErrLimit) {
			return Facts{}, fmt.Errorf(collectError, p.ID, err)
		}
		if err != nil {
			o.Status = Unavailable
			o.Issue = Retry
			if errors.Is(err, ErrChanged) || errors.Is(err, github.ErrSubscriptionIdentity) {
				o.Issue = Changed
			}
		}
		o.Observed = now().UTC().Format(time.RFC3339)
		if err == nil && batch.Market != nil {
			batch.Market[p.ID] = o.marketApp(meta.Stars, meta.Language)
		}
		f.Observations = append(f.Observations, o)
	}
	return f, nil
}
func (o Observation) marketApp(stars *int64, language string) MarketApp {
	return MarketApp{ID: o.ID, Repository: o.Repository, Stars: stars, Language: language, Checked: o.Observed, Release: o.Release, Assets: o.Assets}
}
func (o *Observation) collect(ctx context.Context, src *github.SubscriptionSource) error {
	r, err := OfficialRelease(ctx, src, o.Policy, zero)
	if err != nil {
		return err
	}
	if r.ID == zero {
		o.Status = NoRelease
		o.Complete = true
		return nil
	}
	o.Fingerprint = assetFingerprint(r)
	o.Status = Ready
	o.Complete = true
	o.Release = &Release{digits(r.ID), r.Tag, r.Prerelease, r.PublishedAt.UTC().Format(time.RFC3339)}
	for _, a := range r.Assets {
		o.Assets = append(o.Assets, Asset{digits(a.ID), a.Name, a.Size, a.SHA256()})
	}
	return nil
}

// OfficialRelease is shared by the publisher and interactive downloads. A
// nonzero historical release is only available on unpinned packages.
func OfficialRelease(ctx context.Context, src *github.SubscriptionSource, p Policy, history int64) (github.Release, error) {
	var r github.Release
	var err error
	if history == zero {
		r, err = selectRelease(ctx, src, p)
	} else if p.Mode == Pinned {
		return github.Release{}, ErrChanged
	} else {
		r, err = src.Release(ctx, history)
	}
	if err != nil || r.ID == zero {
		return r, err
	}
	scan := src.NewAssetScan(r, network.SubscriptionAssetPageSize)
	for range scanLimit {
		more, err := src.ReadAssets(ctx, &scan)
		if err != nil {
			return github.Release{}, err
		}
		if !more {
			break
		}
	}
	if scan.Status != github.AssetsComplete {
		return github.Release{}, ErrIncomplete
	}
	r.Assets = scan.Assets
	r.AssetsScanned = true
	return r, nil
}
