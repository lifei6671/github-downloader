// Package library builds cards for added repositories and published downloads. Only the
// desktop starts refresh jobs. The CLI can reconcile history entirely offline.
package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/mod/semver"
)

type Client interface {
	Authenticated() bool
	AccountGeneration() uint64
	BackgroundAPIRetryAt() (time.Time, bool)
	RepositoryForAdd(context.Context, string, string, int64) (github.Repository, error)
	RepositoryIfChanged(context.Context, string, string, github.Repository) (github.Repository, error)
	MovedRepository(context.Context, int64) (github.Repository, error)
	CheckLatest(context.Context, string, string) (string, error)
	Latest(context.Context, string, string, bool) (github.Release, error)
	CachedTrackedLatest(context.Context, string, string, int64, bool) (github.Release, bool)
}

// Shared snapshots require both a path and a confirmed public repository.
// Path-only clients can still supply the library's own tracking snapshots.
type repositoryReleaseCache interface {
	ConfirmedRepositoryID(context.Context, string, string) int64
	CachedRepositoryRelease(context.Context, string, string, int64, string, bool) (github.Release, bool)
	SaveRepositoryRelease(context.Context, int64, github.Release, string, bool) error
	InvalidateRepositoryRelease(context.Context, string, string, int64) error
	RefreshTrackedPreview(context.Context, string, string) error
	PreviewFresh(context.Context, string, string, time.Time) bool
}

type Library struct {
	db      *store.Store
	client  Client
	Icons   *Icons
	Changed chan struct{}
	// Run one refresh at a time. Manual work can interrupt the background pass.
	mu         sync.Mutex
	gate       sync.Mutex
	stopAuto   context.CancelFunc
	manual     bool
	retry      authRetry
	authPaused bool
}

func New(db *store.Store, client Client, icons *Icons) *Library {
	return &Library{db: db, client: client, Icons: icons, Changed: make(chan struct{}, signalBuffer)}
}

func (l *Library) Notify() {
	select {
	case l.Changed <- struct{}{}:
	default:
	}
}

var errDownloadRepositoryMismatch = errors.New(errMsgReleaseRepositoryMismatch)

// Record accepts only a completed task snapshot, never a progress callback.
// An asset URL is sufficient to recover owner/repo, but not an ambiguous tag.
func (l *Library) Record(ctx context.Context, t downloader.Task) error {
	if t.State != downloader.StateCompleted {
		return nil
	}
	r := t.Resource
	q, err := github.Parse(r.URL)
	if err != nil || q.AssetURL == emptyString {
		// Only generated archives have an unambiguous tag in their URL.
		u, err := url.Parse(r.URL)
		if err != nil {
			return nil
		}
		repo, tag, _ := network.SourceArchive(u)
		if repo == emptyString || r.Tag != emptyString && tag != r.Tag {
			return nil
		}
		q, err = github.Parse(repo)
		if err != nil || q.Owner+slash+q.Repo != repo {
			return nil
		}
		r.Tag = tag
	}
	repo := q.Owner + slash + q.Repo
	if r.Owner != emptyString && !strings.EqualFold(r.Owner+slash+r.Repo, repo) {
		return fmt.Errorf(taskErrorFormat, errDownloadRepositoryMismatch, t.ID)
	}
	h := store.History{
		CatalogOrigin: t.CatalogOrigin, ExpectedSHA256: t.ExpectedSHA256,
		TaskID: t.ID, Path: t.Path, OriginalURL: r.URL, Tag: r.Tag, Source: t.Source, ReleaseID: r.ReleaseID,
		Prerelease: r.Prerelease, AssetID: r.AssetID, UpdatedAt: r.UpdatedAt, Size: r.Size,
		CompletedAt: t.CompletedAt, SHA256: r.SHA256, FinalSHA256: t.FinalSHA256, DigestSource: r.DigestSource,
	}
	h.Verified = t.Verified()
	return l.db.RecordDownload(ctx, repo, r.RepositoryID, h)
}

func (l *Library) Reconcile(ctx context.Context, tasks []downloader.Task) error {
	var completed []string
	for i := range tasks {
		if tasks[i].State == downloader.StateCompleted {
			completed = append(completed, tasks[i].ID)
		}
	}
	missing, err := l.db.MissingDownloads(ctx, completed)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if !missing[t.ID] {
			continue
		}
		// Legacy releases can name the old owner after a repository transfer.
		// Leave ambiguous downloads intact without indexing them under either name.
		if err := l.Record(ctx, t); err != nil && !errors.Is(err, errDownloadRepositoryMismatch) {
			return err
		}
	}
	l.Notify()
	return nil
}

type Card struct {
	store.Entry
	Metadata                  github.Repository
	Latest                    github.Release
	State, Problem, Candidate string
	Checked                   time.Time
	// Desktop display only. A catalog observation never establishes Latest.
	DisplayName, CategoryHint string
	Snapshot                  *github.Release
	targets                   []Target
	recommendationLanguage    string
	RecommendedBytes          int64 // Display only, for the device recommendation in DisplayRelease.
}

func (c Card) Name() string {
	if c.DisplayName != emptyString {
		return c.DisplayName
	}
	_, name, _ := strings.Cut(c.Repo, slash)
	return name
}

func (c Card) DisplayRelease() github.Release {
	if c.Snapshot != nil {
		return *c.Snapshot
	}
	return c.Latest
}

func (c Card) Last() store.History {
	if len(c.History) > emptyCount {
		return c.History[firstIndex]
	}
	return store.History{}
}

func (s Schedule) Version(latest github.Release, history []store.History) string {
	return s.version(latest, history, latest.Assets != nil)
}

// VersionFromSubset checks known attachments for edits without treating
// absence from a filtered list as evidence that a file was removed.
func (s Schedule) VersionFromSubset(latest github.Release, history []store.History) string {
	return s.version(latest, history, false)
}

func (s Schedule) version(latest github.Release, history []store.History, complete bool) string {
	if latest.LegacyOrder || latest.Tag == emptyString || latest.Draft || latest.Prerelease && !s.IncludePrereleases || len(history) == emptyCount {
		return keyUnknownVersion
	}
	// History is newest first. Re-downloading one asset supersedes only
	// its own earlier snapshots, not other assets of the same release.
	downloaded := false
	seen := make(map[int64]bool)
	for _, h := range history {
		if h.ReleaseID > unsetID && latest.ID > unsetID && h.ReleaseID != latest.ID {
			continue
		}
		if h.Tag != latest.Tag {
			continue
		}
		// A preview can be promoted in place, but its tag alone does not
		// establish that the user downloaded the stable release.
		if h.Prerelease && !latest.Prerelease && (latest.ID == unsetID || h.ReleaseID != latest.ID) {
			continue
		}
		downloaded = true
		if h.AssetID > unsetID && !seen[h.AssetID] {
			seen[h.AssetID] = true
			found := false
			for _, a := range latest.Assets {
				if a.ID != h.AssetID {
					continue
				}
				found = true
				if h.UpdatedAt != emptyString && a.UpdatedAt != emptyString && h.UpdatedAt != a.UpdatedAt || h.SHA256 != emptyString && a.SHA256() != emptyString && !strings.EqualFold(h.SHA256, a.SHA256()) {
					return keyAssetChanged
				}
				break
			}
			if !found && latest.ID > unsetID && complete {
				return keyAssetChanged
			}
		}
	}
	if downloaded {
		return keyDownloadedLatest
	}
	last := slices.IndexFunc(history, func(h store.History) bool { return s.IncludePrereleases || !h.Prerelease })
	if last < firstIndex || history[last].Tag == emptyString {
		return keyUnknownVersion
	}
	normalize := github.ComparableTag
	current := normalize(latest.Tag)
	if !semver.IsValid(current) || !s.IncludePrereleases && semver.Prerelease(current) != emptyString || !semver.IsValid(normalize(history[last].Tag)) {
		return keyDifferentVersion
	}
	// The most recent download may be a downgrade or a preview build.
	var highest string
	for _, h := range history {
		if h.Prerelease && !s.IncludePrereleases {
			continue
		}
		if latest.ID > unsetID && latest.ID == h.ReleaseID {
			return keyDifferentVersion
		}
		v := normalize(h.Tag)
		if semver.IsValid(v) && (s.IncludePrereleases || semver.Prerelease(v) == emptyString) && (highest == emptyString || semver.Compare(v, highest) > equalOrder) {
			highest = v
		}
	}
	if highest != emptyString && semver.Compare(current, highest) > equalOrder {
		return keyUpdateAvailable
	}
	return keyDifferentVersion
}

const appOrderKey = store.BackupOrderKey
const OrderByAdded = "by_added"

func ValidAppOrder(order string) bool {
	switch order {
	case OrderByAdded, keyByCustom, keyByRelease, keyByStars, keyByName:
		return true
	}
	return false
}

func (l *Library) AppOrder(ctx context.Context) ([]int64, error) {
	var ids []int64
	err := l.db.Get(ctx, appOrderKey, &ids)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return ids, err
}

func (l *Library) SaveAppOrder(ctx context.Context, ids []int64) error {
	return l.db.Put(ctx, appOrderKey, ids)
}

type Filter struct {
	Search, Order       string
	Target              Target
	CustomOrder         []int64
	Categories          map[int64]string
	Updates, Subscribed bool
}

// Match short abbreviations only inside the repository name. A large gap
// between letters otherwise turns unrelated descriptions into matches.
func abbreviated(name, term string) bool {
	if len(term) < minFuzzyLength || len(term) > len(name) {
		return false
	}
	for i := firstIndex; i < len(term); i++ {
		if term[i] < firstLowercase || term[i] > lastLowercase {
			return false
		}
	}
	for i := firstIndex; i < len(name); i++ {
		if name[i] != term[firstIndex] {
			continue
		}
		next := i + indexStep
		for j := secondIndex; j < len(term); j++ {
			gap := strings.IndexByte(name[next:min(len(name), next+fuzzyWindow)], term[j])
			if gap < firstIndex {
				break
			}
			next += gap + indexStep
			if j == len(term)-lastIndexOffset {
				return true
			}
		}
	}
	return false
}

func matchesSearch(c Card, category string, terms []string) bool {
	if len(terms) == emptyCount {
		return true
	}
	repo := strings.ToLower(c.Repo)
	_, name, _ := strings.Cut(repo, slash)
	for _, term := range terms {
		if strings.Contains(repo, term) || abbreviated(name, term) || strings.Contains(strings.ToLower(c.DisplayName), term) ||
			strings.Contains(strings.ToLower(c.CategoryHint), term) || strings.Contains(strings.ToLower(category), term) ||
			strings.Contains(strings.ToLower(c.Metadata.Language), term) || strings.Contains(strings.ToLower(c.Metadata.Description), term) {
			continue
		}
		return false
	}
	return true
}

func (f Filter) Apply(cards []Card) []Card {
	needle := strings.Fields(strings.ToLower(f.Search))
	out := make([]Card, emptyCount, len(cards))
	for _, c := range cards {
		if f.Updates && c.State != keyUpdateAvailable || f.Subscribed && !c.Subscribed ||
			!c.Supports(f.Target) || !matchesSearch(c, f.Categories[c.CategoryID], needle) {
			continue
		}
		out = append(out, c)
	}
	var ranks map[int64]int
	if f.Order == keyByCustom && len(f.CustomOrder) > emptyCount {
		ranks = make(map[int64]int, len(f.CustomOrder))
		for i, id := range f.CustomOrder {
			ranks[id] = i + indexStep
		}
	}
	slices.SortStableFunc(out, func(a, b Card) int {
		// Rank zero puts new apps before the saved sequence. Among them,
		// fall through to date added without promoting favorites.
		if f.Order == keyByCustom {
			if d := cmp.Compare(ranks[a.ID], ranks[b.ID]); d != equalOrder {
				return d
			}
		} else if a.Pinned != b.Pinned {
			if a.Pinned {
				return sortBefore
			}
			return sortAfter
		}
		var d int
		switch f.Order {
		case keyByName:
		case keyByStars:
			stars := func(c Card) int64 {
				if c.Metadata.Stars == nil {
					return unknownStars
				}
				return *c.Metadata.Stars
			}
			if stars(a) > stars(b) {
				return sortBefore
			}
			if stars(b) > stars(a) {
				return sortAfter
			}
		case keyByRelease:
			d = b.DisplayRelease().PublishedAt.Compare(a.DisplayRelease().PublishedAt)
		default:
			d = b.AddedAt.Compare(a.AddedAt)
			if d == equalOrder {
				d = cmp.Compare(b.ID, a.ID)
			}
		}
		if d != equalOrder {
			return d
		}
		return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})
	return out
}

func key(kind string, id int64) string { return fmt.Sprintf(idPathFormat, kind, id) }

// Keep the legacy tracker when it has newer data, without promoting a
// path-only observation to an identity-bound release.
func (l *Library) newestRelease(ctx context.Context, owner, name string, id int64, mixed bool, tracked github.Release) github.Release {
	if cache, ok := l.client.(repositoryReleaseCache); ok && id > unsetID {
		r, found := cache.CachedRepositoryRelease(ctx, owner, name, id, emptyString, mixed)
		return chooseRelease(tracked, r, found)
	}
	return tracked
}

func chooseRelease(tracked, r github.Release, found bool) github.Release {
	if found && (tracked.LegacyOrder || tracked.Tag == emptyString || !r.FetchedAt.Before(tracked.FetchedAt)) {
		return r
	}
	return tracked
}

// FreshAddedRelease avoids a duplicate first check after a successful add.
// Use the stored parent, since id here identifies the entry, not the repo.
func (l *Library) FreshAddedRelease(ctx context.Context, id int64, policy Schedule) bool {
	cache, ok := l.client.(repositoryReleaseCache)
	var parent github.Repository
	if !ok || l.db.Get(ctx, store.RepositoryMetadataKey(id), &parent) != nil || parent.ID <= unsetID {
		return false
	}
	owner, name, _ := strings.Cut(parent.FullName, slash)
	tracked, _ := l.client.CachedTrackedLatest(ctx, owner, name, parent.ID, policy.IncludePrereleases)
	r := l.newestRelease(ctx, owner, name, parent.ID, policy.IncludePrereleases, tracked)
	return !r.LegacyOrder && r.ID > unsetID && cache.PreviewFresh(ctx, owner, name, r.FetchedAt)
}

func (l *Library) Cards(ctx context.Context, policy Schedule) ([]Card, error) {
	entries, err := l.db.Library(ctx)
	if err != nil {
		return nil, err
	}
	states, err := l.refreshStates(ctx, unsetID)
	if err != nil {
		return nil, err
	}
	return l.buildCards(ctx, policy, entries, states, nil)
}

func (l *Library) buildCards(ctx context.Context, policy Schedule, entries []store.Entry, states map[int64]map[string]store.RefreshState, skip func(store.Entry) bool) ([]Card, error) {
	// A path may have been re-used. Only the most recently confirmed
	// identity may consume path-keyed results when entries disagree.
	confirmed := map[string]store.Entry{}
	duplicate := map[string]bool{}
	provisional := map[string]bool{}
	for _, e := range entries {
		p := strings.ToLower(e.Repo)
		if e.RepositoryID == unsetID {
			provisional[p] = true
			continue
		}
		other, ok := confirmed[p]
		if ok {
			duplicate[p] = true
		}
		if !ok || states[e.ID][repositoryKind].LastSuccessAt.After(states[other.ID][repositoryKind].LastSuccessAt) {
			confirmed[p] = e
		}
	}
	// Only filter after resolving path reuse across active entries.
	if skip != nil {
		entries = slices.DeleteFunc(entries, skip)
	}
	keys := make([]string, emptyCount, len(entries))
	for _, e := range entries {
		keys = append(keys, store.RepositoryMetadataKey(e.ID))
		if !policy.IncludePrereleases && !states[e.ID][tagKind].LastSuccessAt.IsZero() {
			keys = append(keys, key(candidateTagKey, e.ID))
		}
	}
	data := make(store.Settings, len(keys))
	if err := l.db.ReadSettings(ctx, keys, data); err != nil {
		return nil, err
	}
	var heads []github.ReleaseHeads
	if client, ok := l.client.(interface {
		CachedLibraryReleases(context.Context, []store.Entry, bool) []github.ReleaseHeads
	}); ok {
		heads = client.CachedLibraryReleases(ctx, entries, policy.IncludePrereleases)
	}
	kind := policy.releaseKind()
	cards := make([]Card, emptyCount, len(entries))
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c := Card{Entry: e}
		if err := data.Get(store.RepositoryMetadataKey(e.ID), &c.Metadata); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		owner, name, _ := strings.Cut(e.Repo, slash)
		path := strings.ToLower(e.Repo)
		current, known := confirmed[path]
		unconfirmed := e.RepositoryID == unsetID && known
		if heads != nil {
			c.Latest = heads[i].Tracked
		} else {
			c.Latest, _ = l.client.CachedTrackedLatest(ctx, owner, name, e.RepositoryID, policy.IncludePrereleases)
		}
		status := states[e.ID]
		// Repository confirmation alone does not establish ownership of a
		// path-keyed release. Wait for a fresh foreground or scheduled fetch.
		if (e.SharedPath || provisional[path] && known) && (status[repositoryKind].LastSuccessAt.IsZero() ||
			status[kind].LastSuccessAt.IsZero() && c.Latest.FetchedAt.Before(status[repositoryKind].LastSuccessAt)) {
			c.Latest = github.Release{}
		}
		if heads != nil {
			c.Latest = chooseRelease(c.Latest, heads[i].Verified, heads[i].Found)
		} else {
			c.Latest = l.newestRelease(ctx, owner, name, e.RepositoryID, policy.IncludePrereleases, c.Latest)
		}
		c.Checked = c.Latest.FetchedAt
		if at := status[tagKind].LastSuccessAt; !policy.IncludePrereleases && at.After(c.Checked) {
			var candidate string
			if err := data.Get(key(candidateTagKey, e.ID), &candidate); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if candidate != c.Latest.Tag {
				c.Candidate = candidate
			}
			c.Checked = at
		}
		probeKind := tagKind
		if policy.IncludePrereleases {
			probeKind = store.MixedProbeRefresh
			if at := status[probeKind].LastSuccessAt; !c.Checked.IsZero() && at.After(c.Checked) {
				c.Checked = at
			}
		}
		for _, k := range []string{repositoryKind, probeKind, kind} {
			state := status[k]
			if k != repositoryKind && !state.LastAttemptAt.After(c.Latest.FetchedAt) {
				continue
			}
			if state.LastError == keyCheckLimited && state.CooldownUntil.IsZero() {
				continue
			}
			if state.LastError != emptyString {
				c.Problem = state.LastError
			}
		}
		if status[repositoryKind].LastError == keyIdentityChanged || unconfirmed ||
			duplicate[path] && (current.ID != e.ID || status[repositoryKind].LastSuccessAt.IsZero()) {
			c.Latest = github.Release{}
			c.Problem = keyIdentityChanged
			c.Candidate = emptyString
			c.Checked = time.Time{}
		} else if !e.Tracking {
			c.Problem = keyTrackingPaused
		}
		if skip == nil {
			c.State = policy.Version(c.Latest, e.History)
			if len(e.History) == emptyCount {
				c.State = keyNotDownloaded
			}
		}
		cards = append(cards, c)
	}
	return cards, nil
}

var ErrAlreadyAdded = errors.New(errMsgAlreadyInLibrary)

// Add requires a confirmed public GitHub identity, even for a repository
// without a stable release. A later download attaches to that same entry.
func (l *Library) Add(ctx context.Context, q github.Query, categoryID int64) (int64, error) {
	return l.AddVerified(ctx, q, categoryID, unsetID)
}

// AddVerified rejects a recycled path before changing an existing entry or
// creating one. The ordinary add form has no prior identity to compare.
func (l *Library) AddVerified(ctx context.Context, q github.Query, categoryID, expectedID int64) (int64, error) {
	found, err := l.db.HasRepository(ctx, q.Owner+slash+q.Repo, expectedID)
	if err != nil {
		return unsetID, err
	}
	if found {
		return unsetID, ErrAlreadyAdded
	}
	r, err := l.client.RepositoryForAdd(ctx, q.Owner, q.Repo, expectedID)
	if err != nil {
		return unsetID, err
	}
	if expectedID != unsetID && (r.ID != expectedID || !strings.EqualFold(r.FullName, q.Owner+slash+q.Repo)) {
		return unsetID, github.ErrSubscriptionIdentity
	}
	found, err = l.db.HasRepository(ctx, r.FullName, r.ID)
	if err != nil {
		return unsetID, err
	}
	if found {
		return unsetID, ErrAlreadyAdded
	}
	id, err := l.db.AddRepository(ctx, r.FullName, r.ID, categoryID, r)
	if err != nil {
		return unsetID, err
	}
	l.Notify()
	return id, nil
}

func (l *Library) Change(ctx context.Context, id int64, action string) error {
	if action == keyStopTracking || action == keyRemoveApp {
		l.Interrupt()
	}
	var err error
	switch action {
	case keyRemoveApp:
		err = l.db.RemoveEntry(ctx, id)
	case keyPinApp, keyUnpinApp:
		err = l.db.SetPinned(ctx, id, action == keyPinApp)
	case keyStopTracking, keyResumeTracking:
		err = l.db.SetTracking(ctx, id, action == keyResumeTracking)
	default:
		return errors.New(errMsgUnknownLibraryAction)
	}
	if err == nil {
		l.Notify()
	}
	return err
}

var errIdentity = errors.New(errMsgRepositoryIdentityChanged)

func problem(err error) string {
	if errors.Is(err, errIdentity) {
		return keyIdentityChanged
	}
	if errors.Is(err, network.ErrBudget) {
		return keyCheckLimited
	}
	return keyRefreshFailed
}

const (
	equalOrder             = 0
	errMsgAlreadyInLibrary = "repository already in library"
	firstLowercase         = 'a'
	fuzzyWindow            = 5
	lastLowercase          = 'z'
	minFuzzyLength         = 3
	sortAfter              = 1
	sortBefore             = -1
	unknownStars           = -1
)
