package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

func ReleaseResource(repo int64, r github.Release, asset github.Asset) downloader.Resource {
	return downloader.Resource{RepositoryID: repo, URL: asset.URL, Size: asset.Size, SHA256: asset.SHA256(), AssetID: asset.ID, UpdatedAt: asset.UpdatedAt, DigestSource: r.Provider, Owner: r.Owner, Repo: r.Repo, Tag: r.Tag, ReleaseID: r.ID, Prerelease: r.Prerelease}
}

func subPathPart(name string) string {
	clean := strings.TrimRight(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || strings.ContainsRune(invalidPathChars, c) {
			return pathReplacement
		}
		return c
	}, name), trailingPathChars)
	if clean == emptyString || !filepath.IsLocal(clean) {
		clean = reservedPathPrefix + clean
	}
	if clean != name || strings.ToLower(name) != name {
		sum := sha256.Sum256([]byte(name))
		clean += fmt.Sprintf(pathDigestFormat, sum[:pathDigestBytes])
	}
	return clean
}

func (s Subscription) destination(base string, r github.Release) (string, error) {
	if s.Directory != emptyString {
		base = s.Directory
	}
	if !filepath.IsAbs(base) {
		return emptyString, os.ErrInvalid
	}
	dir := filepath.Clean(base)
	if s.Layout != LayoutFlat {
		dir = filepath.Join(dir, subPathPart(r.Owner), subPathPart(r.Repo))
		if s.Layout == LayoutRepositoryRelease {
			dir = filepath.Join(dir, subPathPart(r.Tag))
		}
	}
	for p := dir; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return emptyString, err
		}
		if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != noModeBits) {
			return emptyString, os.ErrInvalid
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return dir, nil
}

type plannedAsset struct {
	LinkTaskID       string `json:",omitempty"`
	RedownloadTaskID string `json:",omitempty"`
	Asset            github.Asset
	Resource         downloader.Resource
	Rules            []string
	RuleRevision     int64
	Directory        string
	Reason           SubscriptionReason
}

type subscriptionPlan struct {
	Handled int  `json:",omitempty"`
	InQueue bool `json:",omitempty"`
	Links   int
	Missing bool
	Items   []plannedAsset
	Bytes   int64
	Reason  SubscriptionReason
}

const noUnexpectedAssets = 0

func fingerprint(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return emptyString
	}
	return fmt.Sprintf(fingerprintFormat, sha256.Sum256(data))
}

func (p subscriptionPlan) newFiles() int { return len(p.Items) - p.Links }

// Once dispatch has started, a fresh response can narrow the batch, but
// cannot silently substitute a different file or add a new one.
func (p *subscriptionPlan) holdChanges(previous subscriptionPlan) {
	original := make(map[string]bool, len(previous.Items))
	for _, item := range previous.Items {
		original[fingerprint(item)] = true
	}
	for i, item := range p.Items {
		if item.LinkTaskID == emptyString && item.Reason == SubscriptionNoReason && !original[fingerprint(item)] {
			p.Items[i].Reason = SubscriptionChanged
		}
	}
}

func (s Subscription) previewPlan(ctx context.Context, app *App, r github.Release, base string, kind subscriptionJobKind) (subscriptionPlan, error) {
	db := app.Store
	var plan subscriptionPlan
	version, err := s.RulesAt(r)
	if err != nil {
		return plan, err
	}
	preview, err := assetmatch.MatchSubscription(r, version.Rules, true)
	if err != nil {
		return plan, err
	}
	if !preview.Complete || preview.Overflow {
		return plan, github.ErrSubscriptionPage
	}
	plan.Missing = len(preview.Unmatched) > emptyCount
	var unexpected map[int64]bool
	var missing bool
	if kind == jobRecurring {
		unexpected, missing = assetmatch.Deviations(r, version.Rules, preview)
		plan.Missing = plan.Missing || missing
	}
	dir, err := s.destination(base, r)
	if err != nil {
		return plan, err
	}
	var seen *store.ReleaseNames
	for _, c := range preview.Matches {
		asset := c.Asset
		item := plannedAsset{Asset: asset, Resource: ReleaseResource(s.RepositoryID, r, asset), Rules: c.Rules, RuleRevision: version.Revision, Directory: dir}
		if len(c.Rules) == emptyCount {
			item.Rules = c.Conflicts
			item.Reason = SubscriptionAmbiguous
		} else if unexpected[asset.ID] {
			item.Reason = SubscriptionUnexpectedAsset
		} else if missing || len(unexpected) > noUnexpectedAssets {
			item.Reason = SubscriptionSelectionChanged
		}
		old, err := db.SubscriptionAsset(ctx, s.RepositoryID, r.ID, asset.ID)
		if err != nil {
			return plan, err
		}
		if old.TaskID != emptyString || len(old.Resource) != emptyCount {
			var previous github.Asset
			if err = json.Unmarshal(old.Resource, &previous); err != nil {
				return plan, err
			}
			same := sameContent(previous.Size, previous.UpdatedAt, previous.SHA256(), asset)
			if kind == jobHistorical && old.State == store.DispatchCanceled {
				// Bind explicit approval to the cancellation seen at preview,
				// independently of content or destination warnings.
				item.RedownloadTaskID = old.TaskID
				item.Reason = SubscriptionRedownload
			} else if same && old.TaskID != emptyString {
				plan.Handled++
				plan.InQueue = plan.InQueue || old.State == store.DispatchLinked
				continue
			}
			// RecordCandidate persists the snapshot before queue admission.
			// A failed admission must not silently authorize a replacement.
			if !same && (old.TaskID != emptyString || previous.ID == asset.ID) {
				item.Reason = SubscriptionChanged
			}
		}
		if old.TaskID == emptyString {
			h, err := db.AssetHistory(ctx, s.RepositoryID, r.ID, asset.ID)
			if err == nil {
				if item.Resource.MatchesHistory(h) {
					plan.Handled++
					continue
				}
				item.Reason = SubscriptionChanged
			} else if !errors.Is(err, sql.ErrNoRows) {
				return plan, err
			} else {
				// Pending candidates also reserve their names across retries.
				if seen == nil {
					names, err := db.ReleaseNames(ctx, s.RepositoryID, r.ID)
					if err != nil {
						return plan, err
					}
					seen = &names
				}
				if seen.ContainsOther(asset.Name, asset.ID) {
					item.Reason = SubscriptionChanged
				}
			}
		}
		// Pin an existing task even for a history preview. Its cancellation
		// before dispatch must settle this item instead of creating a new task.
		item.LinkTaskID = app.Downloads.SubscriptionTaskID(item.Resource)
		if item.LinkTaskID != emptyString {
			plan.Links++
		} else {
			if asset.Size > math.MaxInt64-plan.Bytes {
				return plan, github.ErrSubscriptionPage
			}
			plan.Bytes += asset.Size
		}
		plan.Items = append(plan.Items, item)
	}
	if kind == jobRecurring && len(plan.Items) != emptyCount {
		reissued, err := db.HasOtherReleaseTag(ctx, s.RepositoryID, r.ID, r.Tag)
		if err != nil {
			return plan, err
		}
		if reissued {
			plan.Reason = SubscriptionRollback
		}
	}
	if plan.newFiles() > s.MaxFiles || plan.Bytes > s.MaxBytes {
		plan.Reason = SubscriptionLimitWait
	}
	return plan, nil
}

func sameContent(size int64, updated, digest string, a github.Asset) bool {
	if size != a.Size {
		return false
	}
	if digest != emptyString && a.SHA256() != emptyString {
		return digest == a.SHA256()
	}
	return updated == a.UpdatedAt
}

const (
	fingerprintFormat  = "%x"
	invalidPathChars   = "/\\:*?\"<>|"
	noModeBits         = 0
	pathDigestBytes    = 4
	pathDigestFormat   = "-%x"
	pathReplacement    = '_'
	reservedPathPrefix = "_"
	trailingPathChars  = " ."
)
