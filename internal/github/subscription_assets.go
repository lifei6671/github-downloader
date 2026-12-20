package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type AssetStatus string

const (
	AssetsUnknown  AssetStatus = "unknown"
	AssetsPartial  AssetStatus = "partial"
	AssetsComplete AssetStatus = "complete"
)

type AssetScan struct {
	RepositoryID, ReleaseID, AccountID int64
	AccountGeneration                  uint64
	Tag                                string
	Size, Next                         int
	Assets                             []Asset
	Status                             AssetStatus
	StartedAt                          time.Time
}

func (s *SubscriptionSource) NewAssetScan(r Release, size int) AssetScan {
	return AssetScan{RepositoryID: s.id, ReleaseID: r.ID, Tag: r.Tag, AccountID: s.account.ID, AccountGeneration: s.account.Generation, Size: size, Next: firstPage, Status: AssetsUnknown}
}

// ReadAssets consumes at most one page. A failed page is never appended.
// Use a fresh scan after invalidation, never an embedded release asset list.
func (s *SubscriptionSource) ReadAssets(ctx context.Context, scan *AssetScan) (bool, error) {
	if scan.ReleaseID <= unsetID || scan.Tag == emptyString || scan.RepositoryID != s.id || scan.AccountID != s.account.ID || scan.AccountGeneration != s.account.Generation || scan.Next <= invalidPage || scan.Status == AssetsComplete {
		return false, ErrSubscriptionIdentity
	}
	type wireAsset struct {
		Asset
		Size      *int64          `json:"size"`
		Downloads json.RawMessage `json:"download_count"`
	}
	var wire []wireAsset
	if scan.Next == previewFirstPage {
		scan.StartedAt = time.Now().UTC()
	}
	more, err := s.page(ctx, fmt.Sprintf(releaseAssetsPathFormat, scan.ReleaseID), scan.Size, scan.Next, &wire)
	if err != nil {
		return false, err
	}
	if wire == nil || len(wire) > scan.Size || more && len(wire) == emptyCount {
		return false, ErrSubscriptionPage
	}
	seen := make(map[int64]bool, len(scan.Assets))
	for _, a := range scan.Assets {
		seen[a.ID] = true
	}
	batch := Release{ID: scan.ReleaseID, Tag: scan.Tag}
	scan.Status = AssetsPartial
	for _, row := range wire {
		a := row.Asset
		if row.State != assetUploaded || a.ID <= unsetID || strings.TrimSpace(a.Name) == emptyString || row.Size == nil || *row.Size < emptyBytes || seen[a.ID] {
			return false, ErrSubscriptionPage
		}
		u, err := url.Parse(a.URL)
		if err != nil || !strings.HasSuffix(u.Path, slash+a.Name) || strings.ContainsAny(a.Name, pathSeparators) {
			return false, ErrSubscriptionPage
		}
		seen[a.ID] = true
		a.Size = *row.Size
		// Counters are optional observations. Invalid counters must not
		// invalidate otherwise complete release and attachment evidence.
		var count *int64
		if len(row.Downloads) > emptyCount && json.Unmarshal(row.Downloads, &count) == nil && count != nil && *count >= emptyCount {
			a.DownloadCount = count
		}
		batch.Assets = append(batch.Assets, a)
	}
	if err = validateRelease(&batch, Query{Owner: s.owner, Repo: s.repo, Tag: scan.Tag}); err != nil {
		return false, err
	}
	scan.Assets = append(scan.Assets, batch.Assets...)
	scan.Next++
	if !more {
		scan.Status = AssetsComplete
		scan.Next = invalidPage
		s.rememberAssets(scan)
	}
	return more, nil
}

const (
	pathSeparators          = "/\\"
	releaseAssetsPathFormat = "/releases/%d/assets"
)
