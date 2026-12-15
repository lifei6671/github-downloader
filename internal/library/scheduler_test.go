package library

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type testCatalog struct {
	authenticated    bool
	retryAt          *time.Time
	id               int64
	repo, head, full int
	release          github.Release
	preview          github.Release
	tag              string
	err, tagErr      error
	started          chan struct{}
	onRepository     func()
}

func TestAddedOrderKeepsPinnedFirst(t *testing.T) {
	now := time.Now()
	cards := []Card{
		{Entry: store.Entry{ID: 1, Repo: "o/old", AddedAt: now.Add(-time.Hour), History: []store.History{{CompletedAt: now.Add(time.Hour)}}}},
		{Entry: store.Entry{ID: 2, Repo: "o/pin", Pinned: true, AddedAt: now.Add(-2 * time.Hour)}},
		{Entry: store.Entry{ID: 3, Repo: "o/added", AddedAt: now}},
		{Entry: store.Entry{ID: 4, Repo: "o/newest", AddedAt: now}},
	}
	for i, c := range (Filter{}).Apply(cards) {
		if c.ID != []int64{2, 4, 3, 1}[i] {
			t.Fatal(i, c)
		}
	}
	if first := (Filter{Order: keyByName}).Apply(cards)[1]; first.ID != 3 {
		t.Fatal(first)
	}
}

func TestCustomAppOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "order.db")
	ctx := t.Context()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l := New(db, nil, nil)
	if ids, err := l.AppOrder(ctx); err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	if err := l.SaveAppOrder(ctx, []int64{3, 9, 1}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ids, err := New(db, nil, nil).AppOrder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Removed IDs are ignored. Unplaced apps precede saved positions,
	// newest first even when an older app is a favorite.
	now := time.Now()
	cards := []Card{
		{Entry: store.Entry{ID: 1, Pinned: true, AddedAt: now.Add(-time.Hour)}},
		{Entry: store.Entry{ID: 2, AddedAt: now}},
		{Entry: store.Entry{ID: 3, AddedAt: now.Add(-2 * time.Hour)}},
		{Entry: store.Entry{ID: 4, Pinned: true, AddedAt: now.Add(-3 * time.Hour)}},
		{Entry: store.Entry{ID: 5, AddedAt: now}},
	}
	for _, tc := range []struct {
		order, want []int64
	}{
		{nil, []int64{5, 2, 1, 3, 4}},
		{ids, []int64{5, 2, 4, 3, 1}},
	} {
		got := (Filter{Order: keyByCustom, CustomOrder: tc.order}).Apply(cards)
		for i, id := range tc.want {
			if got[i].ID != id {
				t.Errorf("order %v, position %d: got %d, want %d", tc.order, i, got[i].ID, id)
			}
		}
	}
	if got := (Filter{CustomOrder: ids}).Apply(cards); got[0].ID != 1 {
		t.Fatal("automatic sorts still pin favorites")
	}
}

func TestAddWithoutDownloadAndReuseHistory(t *testing.T) {
	l, client := testLib(t)
	client.id = 101
	client.tag = "v2"
	ctx := t.Context()
	q := github.Query{Owner: "org", Repo: "project"}
	category, err := l.SaveCategory(ctx, store.Category{Name: " Projects "})
	if err != nil || category.Name != "Projects" {
		t.Fatal(category, err)
	}
	id, err := l.Add(ctx, q, category.ID)
	if err != nil {
		t.Fatal(err)
	}
	card := func() Card {
		t.Helper()
		cards, err := l.Cards(ctx, schedule)
		if err != nil || len(cards) != 2 || cards[1].ID != id {
			t.Fatal(cards, err)
		}
		return cards[1]
	}
	if c := card(); c.State != keyNotDownloaded || !c.Tracking || len(c.History) != 0 || c.Metadata.ID != 101 || c.CategoryID != category.ID {
		t.Fatal(c)
	}
	q.Repo = "PROJECT"
	if _, err := l.Add(ctx, q, 0); !errors.Is(err, ErrAlreadyAdded) {
		t.Fatal(err)
	}
	client.release = github.Release{}
	if err := l.Check(ctx, Schedule{MetadataDays: 7, CheckHours: 12}, true, id, nil); err != nil {
		t.Fatal(err)
	}
	if c := card(); c.Latest.Tag != client.tag || c.State != keyNotDownloaded || client.repo != 1 || client.full != 1 {
		t.Fatal(c, client)
	}
	added := card().AddedAt
	if err := l.db.RecordDownload(ctx, "org/project", 0, store.History{TaskID: "manual", Tag: "v2"}); err != nil {
		t.Fatal(err)
	}
	if c := card(); len(c.History) != 1 || c.State != keyDownloadedLatest || !c.AddedAt.Equal(added) {
		t.Fatal(c)
	}
	if err := l.Change(ctx, id, keyRemoveApp); err != nil {
		t.Fatal(err)
	}
	readded := time.Now()
	if restored, err := l.Add(ctx, q, 0); err != nil || restored != id || !card().Tracking || len(card().History) != 1 || card().AddedAt.Before(readded) {
		t.Fatal(restored, err)
	}
}

func (f *testCatalog) Authenticated() bool { return f.authenticated }
func (f *testCatalog) BackgroundAPIRetryAt() (time.Time, bool) {
	if f.retryAt == nil {
		return time.Time{}, false
	}
	return *f.retryAt, true
}
func (f *testCatalog) CachedLatest(_ context.Context, _, _ string, include bool) (github.Release, bool) {
	if include {
		return f.preview, f.preview.Tag != ""
	}
	return f.release, f.release.Tag != emptyString
}
func (f *testCatalog) RepositoryIfChanged(ctx context.Context, owner, name string, _ github.Repository) (github.Repository, error) {
	f.repo++
	if f.onRepository != nil {
		f.onRepository()
	}
	return github.Repository{ID: f.id, FullName: owner + slash + name, FetchedAt: time.Now()}, nil
}
func (f *testCatalog) Latest(_ context.Context, _, _ string, include bool) (github.Release, error) {
	f.full++
	if include {
		if f.err == nil {
			f.preview = github.Release{Tag: f.tag, Prerelease: true, FetchedAt: time.Now()}
		}
		return f.preview, f.err
	}
	if f.err == nil {
		f.release = github.Release{Tag: f.tag, FetchedAt: time.Now()}
	}
	return f.release, f.err
}
func (f *testCatalog) CheckLatest(ctx context.Context, owner, name string) (string, error) {
	f.head++
	if f.started != nil {
		close(f.started)
		<-ctx.Done()
		return emptyString, ctx.Err()
	}
	return f.tag, f.tagErr
}
func testLib(t *testing.T) (*Library, *testCatalog) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err = db.RecordDownload(t.Context(), testOR, 42, store.History{TaskID: oneText, Tag: testV100}); err != nil {
		t.Fatal(err)
	}
	f := &testCatalog{id: 42, tag: testV100, release: github.Release{Tag: testV100, FetchedAt: time.Now()}}
	return New(db, f, nil), f
}

var schedule = Schedule{Auto: true, CheckHours: 12, MetadataDays: 7}

func TestLoginReevaluatesSavedQuota(t *testing.T) {
	for _, previews := range []bool{false, true} {
		l, f := testLib(t)
		ctx := t.Context()
		policy := schedule
		policy.IncludePrereleases = previews
		now := time.Now()
		old := now.Add(time.Hour)
		for _, kind := range []string{repositoryKind, policy.releaseKind()} {
			if err := l.db.SaveRefresh(ctx, 1, kind, store.RefreshState{
				LastError: keyCheckLimited, LastAttemptAt: now, CooldownUntil: old, NextDueAt: old,
			}); err != nil {
				t.Fatal(err)
			}
		}
		shared := now.Add(time.Minute)
		f.authenticated, f.retryAt = true, &shared
		var result Progress
		if err := l.Check(ctx, policy, true, 1, func(p Progress) { result = p }); err != nil ||
			result.Waiting != 1 || result.Issue == nil || !result.Issue.RetryAt.Equal(shared) || f.full+f.repo != 0 {
			t.Fatal("did not respect current cooldown", result, err)
		}
		f.retryAt = new(time.Time)
		if cards, err := l.Cards(ctx, policy); err != nil || len(cards) != 1 || cards[0].Problem != "" {
			t.Fatal("stale anonymous error on card", cards, err)
		}
		if err := l.Check(ctx, policy, previews, 1, func(p Progress) { result = p }); err != nil ||
			result.Issue != nil || f.repo != 1 || f.full != 1 || f.head != 0 {
			t.Fatal("login did not unblock REST refresh", result, f, err)
		}
	}
}

func TestSignedInStableRefresh(t *testing.T) {
	l, f := testLib(t)
	check := func(manual bool) Progress {
		t.Helper()
		var last Progress
		if err := l.Check(t.Context(), schedule, manual, 0, func(p Progress) { last = p }); err != nil {
			t.Fatal(err)
		}
		return last
	}
	f.authenticated = true
	f.release.FetchedAt = time.Now().Add(-13 * time.Hour)
	check(false)
	check(false)
	if f.full != 1 || f.head != 0 {
		t.Fatal("expected one scheduled REST confirmation", f)
	}
	f.tag = "v2.0.0"
	check(true)
	if f.full != 2 || f.head != 0 || f.release.Tag != f.tag {
		t.Fatal("manual refresh should confirm even a cached release", f)
	}
	f.authenticated = false
	check(true)
	if f.full != 2 || f.head != 1 {
		t.Fatal("disconnect should restore the anonymous tag probe", f)
	}
	f.authenticated = true
	f.err = network.ErrBudget
	for range 2 {
		if p := check(true); p.Waiting != 1 || f.full != 3 || f.head != 1 {
			t.Fatal("limited REST checks should respect cooldown without a webpage fallback", p, f)
		}
	}
}

func TestPrereleaseChecksFollowSelectedChannel(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	policy := schedule
	policy.IncludePrereleases = true
	f.tag = "v1.1.0-beta.1"
	check := func(manual bool) Progress {
		t.Helper()
		var last Progress
		if err := l.Check(ctx, policy, manual, 0, func(p Progress) { last = p }); err != nil {
			t.Fatal(err)
		}
		return last
	}
	card := func(p Schedule) Card {
		t.Helper()
		cards, err := l.Cards(ctx, p)
		if err != nil || len(cards) != 1 {
			t.Fatal(cards, err)
		}
		return cards[0]
	}
	check(false)
	check(false)
	if c := card(policy); c.State != keyUpdateAvailable || !c.Latest.Prerelease || f.full != 1 || f.head != 0 {
		t.Fatal(c, f)
	}
	policy.Auto = false
	f.tag = "v1.1.0-rc.1"
	check(false)
	if f.full != 1 {
		t.Fatal("auto disabled")
	}
	check(true)
	if c := card(policy); c.Latest.Tag != f.tag || f.full != 2 || f.head != 0 {
		t.Fatal(c, f)
	}
	f.err = network.ErrBudget
	if p := check(true); p.Waiting != 1 || card(policy).Latest.Tag != f.tag {
		t.Fatal("failed refresh discarded confirmed release", p)
	}
	if c := card(schedule); c.Latest.Tag != testV100 || c.Problem != "" || c.State != keyDownloadedLatest {
		t.Fatal("preview check changed stable result", c)
	}
}

func TestVersionWithPrereleaseHistory(t *testing.T) {
	policy := Schedule{IncludePrereleases: true}
	history := []store.History{{Tag: "v1.0.0"}, {Tag: "v2.0.0-beta.2", ReleaseID: 2, Prerelease: true}}
	for _, tc := range []struct {
		release github.Release
		want    string
	}{
		{github.Release{Tag: "v2.0.0-beta.1", Prerelease: true}, keyDifferentVersion},
		{github.Release{Tag: "v2.0.0-beta.2", Prerelease: true, ID: 2}, keyDownloadedLatest},
		{github.Release{Tag: "v2.0.0-rc.1", Prerelease: true}, keyUpdateAvailable},
		{github.Release{Tag: "v2.0.0"}, keyUpdateAvailable},
		{github.Release{Tag: "nightly", Prerelease: true}, keyDifferentVersion},
		{github.Release{Tag: "v3.0.0", Draft: true}, keyUnknownVersion},
	} {
		if got := policy.Version(tc.release, history); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.release.Tag, got, tc.want)
		}
	}
}

func TestManualCheckContinuesAfterRemoval(t *testing.T) {
	t.Run(testMissingMetadata, func(t *testing.T) { testManualRemoval(t, false) })
	t.Run(testFreshMetadata, func(t *testing.T) { testManualRemoval(t, true) })
}

func testManualRemoval(t *testing.T, fresh bool) {
	ctx := t.Context()
	l, f := testLib(t)
	if fresh {
		cards, err := l.Cards(ctx, schedule)
		if err != nil || len(cards) != 1 {
			t.Fatal(cards, err)
		}
		meta := github.Repository{ID: f.id, FullName: cards[0].Repo, FetchedAt: time.Now()}
		if err := l.db.Put(ctx, store.RepositoryMetadataKey(cards[0].ID), meta); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.db.RecordDownload(ctx, testOtherProject, 43, store.History{TaskID: test2, Tag: f.tag}); err != nil {
		t.Fatal(err)
	}
	var removed int64
	var result Progress
	err := l.Check(ctx, schedule, true, 0, func(p Progress) {
		result = p
		if p.Current == 0 {
			return
		}
		if p.Done == 0 {
			removed = p.Current
			if err := l.Change(ctx, removed, keyRemoveApp); err != nil {
				t.Fatal(err)
			}
		} else {
			f.id = 43
		}
	})
	if err != nil || result.Done != 2 || result.Issue != nil || f.head != 1 || f.repo != 1 || f.full != 0 {
		t.Fatalf(msgBatchRequestsErr, result, f, err)
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != 1 || cards[0].Repo != testOtherProject {
		t.Fatal(cards, err)
	}
	states, err := l.db.RefreshStates(ctx)
	if err != nil || len(states[removed]) != 0 || states[cards[0].ID][tagKind].LastSuccessAt.IsZero() {
		t.Fatal(states, err)
	}
}

func TestManualRemovalDuringRepositoryRequest(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	var current int64
	f.onRepository = func() {
		if err := l.Change(ctx, current, keyRemoveApp); err != nil {
			t.Fatal(err)
		}
	}
	err := l.Check(ctx, schedule, true, 0, func(p Progress) { current = p.Current })
	if err != nil || f.repo != 1 || f.head != 0 || f.full != 0 || current != 0 {
		t.Fatalf(msgRemovalDuringLookupErr, f, err)
	}
}

func TestFreshCacheAndTagConfirmation(t *testing.T) {
	l, f := testLib(t)
	check := func(manual bool) Progress {
		t.Helper()
		var result Progress
		if err := l.Check(t.Context(), schedule, manual, 0, func(p Progress) { result = p }); err != nil {
			t.Fatal(err)
		}
		return result
	}
	check(false)
	check(false)
	if f.repo != 1 || f.head != 0 || f.full != 0 {
		t.Fatal(f)
	}
	check(true)
	if f.head != 1 || f.full != 0 {
		t.Fatal(msgUnchangedTagFetchedRelease)
	}
	f.tag = testV200
	check(true)
	cards, err := l.Cards(t.Context(), schedule)
	if err != nil || cards[0].State != keyUpdateAvailable || f.full != 1 {
		t.Fatal(cards, err)
	}
	f.tag = testV300
	f.err = network.ErrBudget
	if check(true).Waiting != 1 || check(true).Waiting != 1 || f.full != 2 || f.head != 3 {
		t.Fatal(msgCooldown, f)
	}
	cards, err = l.Cards(t.Context(), schedule)
	if err != nil || cards[0].Candidate != testV300 || cards[0].Latest.Tag != testV200 || cards[0].Problem != keyCheckLimited {
		t.Fatal(cards, err)
	}
}
func TestNoRefreshForRecycledRepository(t *testing.T) {
	l, f := testLib(t)
	f.id = 80
	f.release.Tag = testV5
	if err := l.Check(t.Context(), schedule, true, 0, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(t.Context(), schedule)
	if err != nil || cards[0].Latest.Tag != emptyString || cards[0].Problem != keyIdentityChanged || f.full+f.head != 0 {
		t.Fatal(cards, err)
	}
	if err = l.db.RecordDownload(t.Context(), testOR, 0, store.History{TaskID: testAnother, Tag: testV5}); err != nil {
		t.Fatal(err)
	}
	cards, err = l.Cards(t.Context(), schedule)
	if err != nil || len(cards) != 2 || len(cards[0].History) != 1 || cards[1].Latest.Tag != emptyString {
		t.Fatal(msgReusedNameMergedIntoOldHistory, cards, err)
	}
}
func TestRecycledPathDoesNotInheritPreviousRelease(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	f.id = 80
	check := func() []Card {
		t.Helper()
		if err := l.Check(ctx, schedule, true, 0, nil); err != nil {
			t.Fatal(err)
		}
		cards, err := l.Cards(ctx, schedule)
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}
	check() // The original entry now has a confirmed identity mismatch.
	if id, err := l.db.ReleaseCacheID(ctx, testOR2); err != nil || id != f.id {
		t.Fatalf(msgCacheBindingIdErr, id, err)
	}
	if err := l.db.RecordDownload(ctx, testOR2, 0, store.History{TaskID: testNew, Tag: testV010, CompletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	f.err = io.ErrUnexpectedEOF
	cards := check()
	if len(cards) != 2 || cards[1].RepositoryID != 80 || cards[1].Problem != keyRefreshFailed ||
		cards[1].Latest.Tag != emptyString || cards[1].State != keyUnknownVersion || !cards[1].Checked.IsZero() {
		t.Fatalf(msgFailedConfirmationReusedPreviousRepository, cards)
	}
	// A later foreground query for the new owner can supply the fresh result.
	f.release = github.Release{ID: 88, Tag: testV020, FetchedAt: time.Now().Add(time.Second)}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != 2 || cards[0].Latest.Tag != emptyString || cards[1].Latest.ID != 88 || cards[1].State != keyUpdateAvailable {
		t.Fatalf(msgFreshReleaseAssignedToWrongRepository, cards, err)
	}
}

func TestStopBatch(t *testing.T) {
	l, f := testLib(t)
	f.started = make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- l.Check(ctx, schedule, true, 0, nil) }()
	select {
	case <-f.started:
		cancel()
	case <-ctx.Done():
		t.Fatal(msgNotStarted)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.started = nil
	f.err = errors.New(testOffline)
	f.tag = testV2
	if err := l.Check(t.Context(), schedule, true, 0, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(t.Context(), schedule)
	if err != nil || cards[0].Problem != keyRefreshFailed || cards[0].Latest.Tag != testV100 {
		t.Fatal(cards, err)
	}
}

func TestVersionEvidence(t *testing.T) {
	history := []store.History{{Tag: testV123, ReleaseID: 1}, {Tag: testV200, ReleaseID: 2, AssetID: 33, SHA256: strings.Repeat(testA, 64)}}
	for _, tc := range []struct {
		r    github.Release
		want string
	}{
		{github.Release{Tag: testV200, ID: 2, Assets: []github.Asset{{ID: 33}}}, keyDownloadedLatest},
		{github.Release{Tag: testV200, ID: 2, Assets: []github.Asset{{ID: 33, Digest: sha256Prefix + strings.Repeat(testBVersionEvidence, 64)}}}, keyAssetChanged},
		{github.Release{Tag: testV300, ID: 3}, keyUpdateAvailable},
		{github.Release{Tag: testNightly, ID: 4}, keyDifferentVersion},
		{github.Release{Tag: testV300, Prerelease: true}, keyUnknownVersion},
	} {
		if got := schedule.Version(tc.r, history); got != tc.want {
			t.Errorf(msgVersionEvidence, tc.want, got)
		}
	}
}

func TestVersionChecksLatestDownloadOfEachAsset(t *testing.T) {
	latest := github.Release{ID: 1, Tag: testV1, Assets: []github.Asset{{ID: 1, UpdatedAt: testNew}, {ID: 2}}}
	history := []store.History{
		{ReleaseID: 1, Tag: testV1, AssetID: 2},
		{ReleaseID: 1, Tag: testV1, AssetID: 1, UpdatedAt: testOld},
	}
	if got := schedule.Version(latest, history); got != keyAssetChanged {
		t.Fatal(msgUnrelatedDownloadMaskedAChange, got)
	}
	history = append([]store.History{{ReleaseID: 1, Tag: testV1, AssetID: 1, UpdatedAt: testNew}}, history...)
	if got := schedule.Version(latest, history); got != keyDownloadedLatest {
		t.Fatal(msgStaleDownloadMaskedTheReplacement, got)
	}
	latest.Assets = latest.Assets[:1]
	if got := schedule.Version(latest, history); got != keyAssetChanged {
		t.Fatal(msgRemovedAssetWasMissed, got)
	}
}

func TestVersionSkipsOfficialPrereleasesWithStableLookingTags(t *testing.T) {
	latest := github.Release{ID: 2, Tag: testV200}
	history := []store.History{{ReleaseID: 3, Tag: testV300, Prerelease: true}, {ReleaseID: 1, Tag: testV100}}
	if got := schedule.Version(latest, history); got != keyUpdateAvailable {
		t.Fatal(got)
	}
	if got := schedule.Version(latest, history[:1]); got != keyUnknownVersion {
		t.Fatal(msgNoStableDownload, got)
	}
	promoted := github.Release{ID: 3, Tag: testV300}
	if got := schedule.Version(promoted, history); got != keyDownloadedLatest {
		t.Fatal(msgSameReleasePromotedInPlace, got)
	}
	promoted.ID = 0
	if got := schedule.Version(promoted, history); got != keyUpdateAvailable {
		t.Fatal(msgPreviewTagAloneCountedAsStable, got)
	}
	history[0].Prerelease = false
	if got := schedule.Version(latest, history); got != keyDifferentVersion {
		t.Fatal(msgNewerStableDownloadIgnored, got)
	}
}

func TestVersionAfterDowngrade(t *testing.T) {
	latest := github.Release{Tag: testV200, ID: 2}
	for _, tc := range []struct{ previous, want string }{
		{testV300, keyDifferentVersion},
		{test200, keyDifferentVersion},
		{testV300Beta1, keyUpdateAvailable},
		{testV190, keyUpdateAvailable},
	} {
		history := []store.History{{Tag: testV100, ReleaseID: 1}, {Tag: tc.previous, ReleaseID: 3}}
		if got := schedule.Version(latest, history); got != tc.want {
			t.Errorf(msgAfterV100GotWant, tc.previous, got, tc.want)
		}
	}
}

func TestManualTagFailureAndCooldown(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		tagErr, apiErr        error
		full, failed, waiting int
	}{
		{testEarlyCloseRecovered, io.EOF, nil, 1, 0, 0},
		{testTimeoutRecovered, context.DeadlineExceeded, nil, 1, 0, 0},
		{testTimeoutThenQuota, context.DeadlineExceeded, network.ErrBudget, 1, 0, 1},
		{testTimeoutThenOffline, context.DeadlineExceeded, context.DeadlineExceeded, 1, 1, 0},
		{testDenied, &network.StatusError{Status: 403}, nil, 0, 1, 0},
		{testRateLimited, network.ErrBudget, nil, 0, 0, 1},
		{testUnexpectedRedirect, errors.New(testUnexpectedLatestReleaseLocation), nil, 0, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, f := testLib(t)
			f.tag, f.tagErr, f.err = testV200, tc.tagErr, tc.apiErr
			check := func() Progress {
				var result Progress
				if err := l.Check(t.Context(), schedule, true, 0, func(p Progress) { result = p }); err != nil {
					t.Fatal(err)
				}
				if result.Failed != tc.failed || result.Waiting != tc.waiting || f.full != tc.full || f.head != 1 {
					t.Fatal(result, f)
				}
				return result
			}
			p := check()
			cards, err := l.Cards(t.Context(), schedule)
			if err != nil || len(cards) != 1 || cards[0].Candidate != emptyString {
				t.Fatal(cards, err)
			}
			if tc.failed+tc.waiting == 0 {
				if p.Issue != nil || cards[0].Latest.Tag != f.tag || cards[0].State != keyUpdateAvailable {
					t.Fatal(p, cards)
				}
				return
			}
			wantErr := tc.tagErr
			if tc.apiErr != nil {
				wantErr = tc.apiErr
			}
			if p.Issue == nil || p.Issue.Repo != testOR || !errors.Is(p.Issue.Cause, wantErr) || !p.Issue.RetryAt.After(time.Now()) || cards[0].Latest.Tag != testV100 {
				t.Fatal(p.Issue, cards)
			}
			if next := check(); next.Issue == nil || next.Issue.Cause != nil || !next.Issue.RetryAt.Equal(p.Issue.RetryAt) {
				t.Fatal(next.Issue)
			}
		})
	}
}
