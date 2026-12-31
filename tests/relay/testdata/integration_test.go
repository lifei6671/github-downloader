package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testSignedSnapshot = "snapshot_hash"
	testSignedCatalog  = "catalog_id"
	testSignedVersion  = "version"
	testSignedIcons    = "icons"
	testSignedListings = "listings"
	testSignedStats    = "stats"
)

type signedRelayServer struct {
	*marketPartsReader
	root, body      []byte
	head            string
	reject, offline bool
	lists, files    int
	onCatalog       func() error
	onRelay         func(context.Context) error
	onHead          func(context.Context) error
	onRoot          func()
	onMetadata      func(string, network.CatalogResource) error
	stats, dates    []byte
}

func (r *signedRelayServer) Head(ctx context.Context, verify func([]byte) error) ([]byte, error) {
	if r.onHead != nil {
		if err := r.onHead(ctx); err != nil {
			return nil, err
		}
	}
	if r.offline {
		return nil, io.ErrUnexpectedEOF
	}
	raw := []byte(r.head)
	return raw, verify(raw)
}
func (r *signedRelayServer) Metadata(_ context.Context, commit string, kind network.CatalogResource, digest string) ([]byte, error) {
	if kind == network.CatalogListings || kind == network.CatalogStats {
		if r.onMetadata != nil {
			if err := r.onMetadata(commit, kind); err != nil {
				return nil, err
			}
		}
		if kind == network.CatalogListings {
			return r.dates, nil
		}
		return r.stats, nil
	}
	if kind == network.CatalogLegacyIcons && catalog.Digest(r.icons) == digest {
		return r.icons, nil
	}
	if kind != network.CatalogRootIndex || catalog.Digest(r.root) != digest {
		return nil, network.ErrMarketFile
	}
	if r.onRoot != nil {
		r.onRoot()
	}
	return r.root, nil
}
func (r *signedRelayServer) Catalog(ctx context.Context, commit, digest string) ([]byte, error) {
	r.lists++
	if r.onCatalog != nil {
		if err := r.onCatalog(); err != nil {
			return nil, err
		}
	}
	return r.marketPartsReader.Catalog(ctx, commit, digest)
}
func (r *signedRelayServer) RawCatalog(ctx context.Context, _ string, _ string, kind network.CatalogResource) (*http.Response, error) {
	if kind != network.CatalogRelays {
		return nil, github.ErrCatalog
	}
	r.files++
	if r.onRelay != nil {
		if err := r.onRelay(ctx); err != nil {
			return nil, err
		}
	}
	if r.reject {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(r.body))}, nil
}

func (r *signedRelayServer) publish(t *testing.T, sign func(string, int64, []byte) string, version int64, disabled []string, entries ...relayEntry) {
	t.Helper()
	p, data := relayFixture(t, version, disabled, entries...)
	root, err := uniqueFields(p.Index)
	mustCatalog(t, err)
	for key, data := range map[string][]byte{testSignedIcons: r.icons, testSignedListings: r.dates, testSignedStats: r.stats} {
		if data == nil {
			continue
		}
		fields, err := uniqueFields(root[relayExtensionsKey])
		mustCatalog(t, err)
		fields[key], err = json.Marshal(github.MarketFile{Version: marketIndexVersion, Size: len(data), SHA256: catalog.Digest(data)})
		mustCatalog(t, err)
		root[relayExtensionsKey], err = json.Marshal(fields)
		mustCatalog(t, err)
	}
	raw, err := json.Marshal(map[string]any{testSignedSnapshot: catalog.Digest(r.data), testSignedVersion: marketIndexVersion, testSignedCatalog: store.MarketCatalog, relayExtensionsKey: root[relayExtensionsKey]})
	mustCatalog(t, err)
	r.sha = p.Head
	r.root, r.body, r.head = raw, data, sign(p.Commit, version, raw)
}

func TestSignedRelayLifecycle(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	sign := github.DisposableSigner()
	publish := func(version int64, disabled []string, entries ...relayEntry) {
		server.publish(t, sign, version, disabled, entries...)
	}
	open := func() *App {
		a, err := Open(ctx, dir, false)
		mustCatalog(t, err)
		a.catalog.reader = server
		return a
	}
	a := open()
	item := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	publish(singleItem, nil, item)
	t.Run(testSignedSnapshot, func(t *testing.T) {
		// An independent refresh accepts a renewal while the initial
		// catalog transfer is still running. The list must only be read once.
		other, err := Open(ctx, t.TempDir(), false)
		mustCatalog(t, err)
		defer other.Close()
		pinned := *server
		other.catalog.reader = &pinned
		commit := strings.Repeat(server.sha, shaLength)
		head := sign(commit, singleItem+singleItem, server.root)
		renewal, err := github.VerifyPublication(store.MarketRelease{Head: head, Commit: commit, Index: server.root}, time.Now())
		mustCatalog(t, err)
		pinned.onCatalog = func() error {
			return other.acceptRelayRoot(ctx, renewal, false)
		}
		mustCatalog(t, other.bindMarket(ctx, MarketRefresh))
		saved, err := other.marketRelease(ctx)
		mustCatalog(t, err)
		if pinned.lists != singleItem || saved.Head != head {
			t.Fatal(pinned.lists, saved.Commit)
		}
	})
	mustCatalog(t, a.bindMarket(ctx, MarketRefresh))
	before, err := a.Store.CatalogSource(ctx)
	mustCatalog(t, err)
	if server.lists != singleItem || server.files != singleItem || !slices.Contains(a.Network.RelayOrder(), item.ID) {
		t.Fatal(server.lists, server.files, a.Network.RelayOrder())
	}
	oldHead := server.head
	publish(singleItem+singleItem, []string{network.RelayID})
	server.reject = true
	if err = a.RefreshRelays(ctx); !errors.Is(err, io.ErrUnexpectedEOF) || a.RelayUpdateStatus().Result(err) != RelayPending {
		t.Fatal(err, a.RelayUpdateStatus())
	}
	newHead := server.head
	server.head = oldHead
	if err = a.RefreshRelays(ctx); !errors.Is(err, github.ErrMarketHead) || !a.RelayUpdateStatus().Pending || a.RelayUpdateStatus().Result(err) != RelayRefreshFailed {
		t.Fatal(err, a.RelayUpdateStatus())
	}
	server.head = newHead
	mustCatalog(t, a.Close())
	a = open()
	if slices.Contains(a.Network.RelayOrder(), network.RelayID) || !slices.Contains(a.Network.RelayOrder(), item.ID) || !a.RelayUpdateStatus().Pending {
		t.Fatal(a.Network.RelayOrder(), a.RelayUpdateStatus())
	}
	server.reject, server.offline = false, true
	if err = a.RefreshRelays(ctx); !errors.Is(err, github.ErrMarketDiscovery) || a.RelayUpdateStatus().Pending || slices.Contains(a.Network.RelayOrder(), item.ID) {
		t.Fatal(err, a.RelayUpdateStatus())
	}
	server.offline = false
	mustCatalog(t, a.RefreshCatalog(ctx, true, before.ID))
	after, err := a.Store.CatalogSource(ctx)
	mustCatalog(t, err)
	if before.Generation != after.Generation || before.Commit != after.Commit || server.lists != singleItem || server.files != wantCount3 {
		t.Fatal(before.Generation, after.Generation, before.Commit, after.Commit, server.lists, server.files)
	}
	mustCatalog(t, a.Close())
	a = open()
	defer a.Close()
	server.head = oldHead
	if err = a.RefreshRelays(ctx); !errors.Is(err, github.ErrMarketHead) || slices.Contains(a.Network.RelayOrder(), item.ID) || slices.Contains(a.Network.RelayOrder(), network.RelayID) {
		t.Fatal(err, a.Network.RelayOrder())
	}
}

func (r *signedRelayServer) seed(t *testing.T) fstest.MapFS {
	t.Helper()
	p, err := github.VerifyPublication(store.MarketRelease{Head: r.head, Commit: strings.Repeat(r.sha, shaLength), Index: r.root}, time.Now())
	mustCatalog(t, err)
	meta, err := json.Marshal(p.File().CatalogBinding)
	mustCatalog(t, err)
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for name, raw := range map[string][]byte{seedSource: meta, seedCatalogIndex: r.root, seedCatalog: r.data, seedRelays: r.body} {
		file, err := z.Create(name)
		mustCatalog(t, err)
		_, err = file.Write(raw)
		mustCatalog(t, err)
	}
	mustCatalog(t, z.Close())
	return fstest.MapFS{MarketSeedFile: {Data: data.Bytes()}}
}

func TestSignedRelayFirstInstallAndRenewal(t *testing.T) {
	ctx := t.Context()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	sign := github.DisposableSigner()
	server.publish(t, sign, singleItem, nil)
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	a.SetMarketSeed(server.seed(t))
	if a.currentRelayState().root.Head != server.head {
		t.Fatal(a.RelayUpdateStatus())
	}
	server.publish(t, sign, joined, nil)
	mustCatalog(t, a.RefreshRelays(ctx))
	if id, err := a.marketSource(ctx); id != unsetID || err != nil || server.lists != emptyCount {
		t.Fatal(id, err, server.lists)
	}
	server.offline = true
	initial, err := a.MarketView(ctx, MarketStart)
	if !errors.Is(err, github.ErrMarketDiscovery) || initial.Binding.Commit != strings.Repeat(server.sha, shaLength) ||
		!a.marketRepairAccepted(initial.Binding.Commit) || !initial.Binding.Success.IsZero() || server.lists != singleItem {
		t.Fatal(err, initial.Binding.Commit, initial.Binding.Success, server.lists)
	}
	server.offline = false
	installed := server.head
	server.head = sign(initial.Binding.Commit, wantCount3, server.root)
	mustCatalog(t, a.RefreshCatalog(ctx, true, initial.Binding.ID))
	current, err := a.Store.CatalogSource(ctx, initial.Binding.ID)
	mustCatalog(t, err)
	saved, err := a.marketRelease(ctx)
	mustCatalog(t, err)
	if current.Generation != initial.Binding.Generation || current.Success.IsZero() || current.Reason != emptyString ||
		saved.Head != installed || a.currentRelayState().active.Head != server.head || server.lists != singleItem || server.files != singleItem {
		t.Fatal(current.Generation, initial.Binding.Generation, current.Success, current.Reason, server.lists, server.files)
	}
}

func TestSignedRelayMobileRepairNewCommit(t *testing.T) {
	ctx := t.Context()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	sign := github.DisposableSigner()
	server.publish(t, sign, singleItem, nil)
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	mustCatalog(t, a.bindMarket(ctx, MarketRefresh))
	s, err := a.Store.CatalogSource(ctx)
	mustCatalog(t, err)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(server.data, &c))
	c.Revision++
	server.data, err = json.Marshal(c)
	mustCatalog(t, err)
	packData, _, expected := marketChecksumReader(t)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(packData.icons, &pack))
	pack.Snapshot = catalog.Digest(server.data)
	pkg := c.Packages[firstIndex]
	pack.Icons = []catalog.ProjectIcon{{Repository: pkg.Repository, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))}}
	server.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	server.publish(t, sign, joined, nil)
	mustCatalog(t, a.RefreshRelays(ctx))
	server.offline = true
	a.catalog.now = func() time.Time { return s.Success.Add(marketPeriod + time.Second) }
	reload, refreshErr := a.RefreshMobileMarket(ctx, s)
	current, err := a.Store.CatalogSource(ctx, s.ID)
	mustCatalog(t, err)
	if !reload || !errors.Is(refreshErr, github.ErrMarketDiscovery) || current.Commit == s.Commit || !current.Success.Equal(s.Success) ||
		!a.marketRepairAccepted(current.Commit) || a.marketRepairAccepted(s.Commit) || current.Revision != c.Revision {
		t.Fatal(refreshErr, reload, s.Commit, current.Commit, current.Reason)
	}
	v, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	choice := CatalogChoice{SourceID: s.ID, PackageID: pkg.ID, Hash: pkg.Hash(), Commit: current.Commit, Snapshot: current.Hash}
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	if len(v.Icons) != singleItem || len(plan.Files) == emptyCount || plan.Files[firstIndex].Expected != expected {
		t.Fatal(len(v.Icons), plan.Files)
	}
}

func TestSignedRelayIndependentCommitAndRepair(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	server.publish(t, github.DisposableSigner(), singleItem, nil)
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	defer func() { a.Close() }()
	a.catalog.reader = server
	blocked, resume := make(chan struct{}), make(chan struct{})
	server.onRelay = func(ctx context.Context) error {
		close(blocked)
		select {
		case <-resume:
			return io.ErrUnexpectedEOF
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	done := make(chan error, singleItem)
	go func() { done <- a.bindMarket(ctx, MarketRefresh) }()
	select {
	case <-blocked:
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	until := time.Now().Add(joinWait)
	for a.CatalogChanges() == emptyCount && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	installed, err := a.Store.CatalogSource(ctx)
	mustCatalog(t, err)
	if installed.Success.IsZero() || !a.RelayUpdateStatus().Pending {
		t.Fatal(installed.Success, a.RelayUpdateStatus())
	}
	close(resume)
	if err := <-done; !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	a.catalog.reader = server
	server.onRelay = nil
	failed, err := a.relayProgress(ctx)
	mustCatalog(t, err)
	if failed.File.Failure.IsZero() || failed.File.Reason == emptyString || !failed.File.Success.IsZero() || failed.Discovery.Success.IsZero() ||
		failed.Digest != catalog.Digest(server.body) || !failed.File.Retry.After(failed.File.Failure) || a.relayRepairDue(ctx) {
		t.Fatal(failed)
	}
	a.repairRelays(ctx)
	if server.files != singleItem {
		t.Fatal(server.files)
	}
	a.catalog.now = func() time.Time { return failed.File.Retry }
	if !a.relayRepairDue(ctx) {
		t.Fatal(failed)
	}
	a.repairRelays(ctx)
	repaired, err := a.relayProgress(ctx)
	mustCatalog(t, err)
	if repaired.File.Success.IsZero() || !repaired.File.Retry.IsZero() || !failed.File.Failure.Equal(repaired.File.Failure) ||
		server.files != joined || server.lists != singleItem || a.RelayUpdateStatus().Pending || a.relayRepairDue(ctx) {
		t.Fatal(repaired, server.files, server.lists)
	}
}

func TestSignedRelayReenableDuringBackoff(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}, reject: true}
	server.publish(t, github.DisposableSigner(), singleItem, nil)
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	a.catalog.reader = server
	if err = a.RefreshRelays(ctx); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	failed, err := a.relayProgress(ctx)
	mustCatalog(t, err)
	if failed.AutoRetry || failed.File.Retry.IsZero() {
		t.Fatal(failed)
	}
	p := a.Preferences()
	p.SetBuiltinEnabled(false)
	mustCatalog(t, a.Save(ctx, p))
	p.SetBuiltinEnabled(true)
	mustCatalog(t, a.Save(ctx, p))
	server.reject = false
	if a.relayRepairDue(ctx) {
		if err = a.repairRelays(ctx); !errors.Is(err, ErrCatalogWait) {
			t.Fatal(err)
		}
	}
	if server.files != singleItem || a.relayRepairDue(ctx) {
		t.Fatal(server.files)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	a.catalog.now = func() time.Time { return failed.File.Retry }
	if !a.relayRepairDue(ctx) {
		t.Fatal(a.RelayUpdateStatus())
	}
	mustCatalog(t, a.repairRelays(ctx))
	if server.files != joined || a.RelayUpdateStatus().Pending || a.relayRepairDue(ctx) {
		t.Fatal(server.files, a.RelayUpdateStatus())
	}
}

func TestSignedRelayRetryAfterAcrossCommits(t *testing.T) {
	ctx := t.Context()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	sign := github.DisposableSigner()
	server.publish(t, sign, singleItem, nil)
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	server.onRelay = func(context.Context) error {
		h := make(http.Header)
		h.Set(previewTestRetry, previewTestWait)
		return network.CheckStatus(&http.Response{StatusCode: http.StatusTooManyRequests, Header: h})
	}
	retry := network.RetryAt(a.RefreshRelays(ctx))
	if retry.IsZero() {
		t.Fatal(retry)
	}
	server.onRelay = nil
	server.publish(t, sign, joined, nil)
	if err = a.refreshRelays(network.Background(ctx), relayMaintenance); !errors.Is(err, ErrCatalogWait) || server.files != singleItem || a.relayRepairDue(ctx) {
		t.Fatal(err, server.files)
	}
	a.catalog.now = func() time.Time { return retry }
	if !a.relayRepairDue(ctx) {
		t.Fatal(a.RelayUpdateStatus())
	}
	mustCatalog(t, a.repairRelays(ctx))
	if server.files != joined || a.RelayUpdateStatus().Revision != joined {
		t.Fatal(server.files, a.RelayUpdateStatus())
	}
}

func TestSignedRelayRejectedDefinitionWaitsForCorrection(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	sign := github.DisposableSigner()
	item := relayEntry{ID: fixtureExtensionID, Host: fixtureLAN, Group: fixtureRelayGroup}
	server.publish(t, sign, singleItem, nil, item)
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	a.catalog.reader = server
	if err = a.repairRelays(ctx); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(err)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	now := time.Now().Add(catalogDelay)
	a.catalog.now = func() time.Time { return now }
	if a.relayRepairDue(ctx) || !a.RelayUpdateStatus().Pending {
		t.Fatal(a.RelayUpdateStatus())
	}
	if err = a.RefreshRelays(ctx); !errors.Is(err, network.ErrMarketFile) || server.files != singleItem {
		t.Fatal(err, server.files)
	}
	item.Host = fixtureRelayHost
	server.publish(t, sign, joined, nil, item)
	// A damaged response is recoverable even for the same descriptor.
	good := server.body
	server.body = []byte(fixtureHeader)
	if err = a.refreshRelays(network.Background(ctx), relayMaintenance); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(err)
	}
	server.body = good
	mustCatalog(t, a.RefreshRelays(ctx))
	if server.files != wantCount3 || !slices.Contains(a.Network.RelayOrder(), item.ID) {
		t.Fatal(server.files, a.Network.RelayOrder())
	}
}

func TestSignedRelayLegacyCustomEditAfterWithdrawal(t *testing.T) {
	checkLegacyCustomEdit(t, nil)
}

func checkLegacyCustomEdit(t *testing.T, oldClient func(*testing.T, string)) {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	p := a.Preferences()
	for i := range p.Relays {
		p.Relays[i].Enabled = p.Relays[i].ID == network.RelayID
	}
	ep, err := network.ParseRelayEndpoint(testRelayURL, network.RelayURL)
	mustCatalog(t, err)
	custom := (network.RelayChoice{}).Edit(testRelayName, ep, true)
	p.Relays = append(p.Relays, custom)
	mustCatalog(t, a.Save(ctx, p))
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	item := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	server.publish(t, github.DisposableSigner(), singleItem, []string{network.RelayID}, item)
	a.catalog.reader = server
	mustCatalog(t, a.RefreshRelays(ctx))
	var legacy storedPreferences
	mustCatalog(t, a.Store.Get(ctx, preferencesKey, &legacy))
	if legacy.BuiltinEnabled() {
		t.Fatal(legacy.Relays)
	}
	if oldClient == nil {
		legacy.SetRelayEnabled(custom.ID, false)
		slices.Reverse(legacy.Relays)
		mustCatalog(t, a.Store.Put(ctx, preferencesKey, legacy))
	}
	mustCatalog(t, a.Close())
	if oldClient != nil {
		oldClient(t, dir)
	}
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	p = a.Preferences()
	order := a.Network.RelayOrder()
	if !a.RelayUpdateStatus().Authorized || !slices.Contains(order, item.ID) || slices.Contains(order, network.RelayID) ||
		p.Relays[firstIndex].ID != custom.ID || p.Relays[firstIndex].Enabled {
		t.Fatal(p.Relays, order)
	}
	for _, c := range p.Relays {
		if c.Enabled != (c.ID == network.RelayID) {
			t.Fatal(c)
		}
	}
}

func TestSignedRelayRetryAfterAndCancellation(t *testing.T) {
	ctx := t.Context()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	server.publish(t, github.DisposableSigner(), singleItem, nil)
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	server.onRelay = func(context.Context) error {
		h := make(http.Header)
		h.Set(previewTestRetry, previewTestWait)
		return network.CheckStatus(&http.Response{StatusCode: http.StatusTooManyRequests, Header: h})
	}
	err = a.RefreshRelays(ctx)
	retry := network.RetryAt(err)
	if retry.IsZero() || !errors.Is(err, network.ErrBudget) {
		t.Fatal(err)
	}
	if err = a.RefreshRelays(ctx); !errors.Is(err, ErrCatalogWait) || server.files != singleItem {
		t.Fatal(err, server.files)
	}
	at := retry.Add(catalogDelay)
	a.catalog.now = func() time.Time { return at }
	if a.relayRepairDue(ctx) {
		t.Fatal(retry)
	}
	entered, stopped := make(chan struct{}), make(chan struct{})
	server.onRelay = func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, singleItem)
	go func() { done <- a.bindMarket(work, MarketRefresh) }()
	select {
	case <-entered:
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	if !a.RelayUpdateStatus().Pending || server.files != joined {
		t.Fatal(a.RelayUpdateStatus(), server.files)
	}
}

func signedMetadataFixture(t *testing.T, sign func(string, int64, []byte) string) *signedRelayServer {
	t.Helper()
	list, _, _ := listingFixture(t)
	stats, row := statsFixture(t)
	stats.data = list.data
	stats.publish(t, row, marketStatsVersion)
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: list.catalogHTTP}, stats: stats.dataStats, dates: list.dates}
	server.publish(t, sign, singleItem, nil)
	return server
}

func TestSignedRelayRootMovesBeforeMetadata(t *testing.T) {
	ctx := t.Context()
	sign := github.DisposableSigner()
	server := signedMetadataFixture(t, sign)
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	mustCatalog(t, a.SetFallback(ctx, false))
	commit := strings.Repeat(nextHashChar, shaLength)
	head := sign(commit, joined, server.root)
	newer, err := github.VerifyPublication(store.MarketRelease{Head: head, Commit: commit, Index: server.root}, time.Now())
	mustCatalog(t, err)
	server.onCatalog = func() error { return a.acceptRelayRoot(ctx, newer, false) }
	seen := make(chan string, wantCount3)
	server.onMetadata = func(commit string, _ network.CatalogResource) error {
		select {
		case seen <- commit:
		default:
			return github.ErrMarketMoved
		}
		return nil
	}
	mustCatalog(t, a.bindMarket(ctx, MarketRefresh))
	if len(seen) != joined || <-seen != commit || <-seen != commit || server.lists != singleItem {
		t.Fatal(len(seen), server.lists)
	}
}

func TestSignedRelayMobilePartialRepair(t *testing.T) {
	ctx := t.Context()
	server := signedMetadataFixture(t, github.DisposableSigner())
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	server.onMetadata = func(_ string, _ network.CatalogResource) error { return io.ErrUnexpectedEOF }
	if err := a.bindMarket(ctx, MarketRefresh); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	before, err := a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	a.AwaitMarketArtwork(ctx, &before)
	if len(before.Items) != singleItem || len(before.Items[firstIndex].Stats().Topics) != emptyCount {
		t.Fatal(before.Items)
	}
	server.onMetadata = func(_ string, kind network.CatalogResource) error {
		if kind == network.CatalogListings {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	a.catalog.now = func() time.Time { return before.Binding.Due.Add(time.Second) }
	reload, refreshErr := a.RefreshMobileMarket(ctx, before.Binding)
	after, err := a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	a.AwaitMarketArtwork(ctx, &after)
	stats := after.Items[firstIndex].Stats()
	if !reload || !errors.Is(refreshErr, io.ErrUnexpectedEOF) || after.Binding.Commit != before.Binding.Commit ||
		after.Binding.Generation != before.Binding.Generation || stats.Stars == nil || *stats.Stars != testMarketStars ||
		!slices.Equal(stats.Topics, []string{marketStatsTopic}) {
		t.Fatal(reload, refreshErr, after.Binding.Commit, before.Binding.Commit, stats)
	}
	a.catalog.now = func() time.Time { return after.Binding.Due.Add(time.Second) }
	if reload, err = a.RefreshMobileMarket(ctx, after.Binding); reload || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(reload, err)
	}
}

func TestSignedRelayMobileManualPartialRefresh(t *testing.T) {
	ctx := t.Context()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	sign := github.DisposableSigner()
	server.publish(t, sign, singleItem, nil)
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	mustCatalog(t, a.SetFallback(ctx, true))
	if !a.RelayUpdateStatus().Authorized {
		t.Fatal(a.RelayUpdateStatus())
	}
	before, err := a.MarketList(ctx, MarketRefresh)
	mustCatalog(t, err)
	a.AwaitMarketArtwork(ctx, &before)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(server.data, &c))
	c.Revision++
	server.data, err = json.Marshal(c)
	mustCatalog(t, err)
	server.publish(t, sign, joined, []string{network.RelayID})
	server.reject = true
	view, err := a.MarketList(ctx, MarketRefresh)
	if !errors.Is(err, io.ErrUnexpectedEOF) || !view.MarketUpdated || view.Binding.Commit == before.Binding.Commit ||
		view.Binding.Revision != c.Revision || len(view.Items) == emptyCount {
		t.Fatal(err, view.MarketUpdated, before.Binding.Commit, view.Binding.Commit, view.Binding.Revision, a.RelayUpdateStatus(), server.files)
	}
	cached, err := a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	if cached.MarketUpdated || cached.Binding.Commit != view.Binding.Commit {
		t.Fatal(cached.MarketUpdated, cached.Binding.Commit)
	}
}

func TestSignedRelayMetadataProgress(t *testing.T) {
	for _, failing := range []network.CatalogResource{network.CatalogListings, network.CatalogStats} {
		t.Run(string(failing), func(t *testing.T) {
			ctx, dir := t.Context(), t.TempDir()
			server := signedMetadataFixture(t, github.DisposableSigner())
			var stats, dates int
			server.onMetadata = func(_ string, kind network.CatalogResource) error {
				if kind == network.CatalogStats {
					stats++
				} else {
					dates++
				}
				if kind == failing {
					h := make(http.Header)
					h.Set(previewTestRetry, previewTestWait)
					return network.CheckStatus(&http.Response{StatusCode: http.StatusTooManyRequests, Header: h})
				}
				return nil
			}
			a, err := Open(ctx, dir, false)
			mustCatalog(t, err)
			a.catalog.reader = server
			err = a.bindMarket(ctx, MarketRefresh)
			if !errors.Is(err, network.ErrBudget) || stats != singleItem || dates != singleItem {
				t.Fatal(err, stats, dates)
			}
			installed, err := a.Store.CatalogSource(ctx)
			mustCatalog(t, err)
			mustCatalog(t, a.Close())
			a, err = Open(ctx, dir, false)
			mustCatalog(t, err)
			defer a.Close()
			a.catalog.reader = server
			var failed, good marketFileProgress
			key, other, digest := marketListingsProgressKey, marketStatsProgressKey, catalog.Digest(server.dates)
			if failing == network.CatalogStats {
				key, other, digest = other, key, catalog.Digest(server.stats)
			}
			mustCatalog(t, a.Store.Get(ctx, key, &failed))
			mustCatalog(t, a.Store.Get(ctx, other, &good))
			if failed.Commit != installed.Commit || failed.Digest != digest || failed.Reason == emptyString || failed.Failure.IsZero() ||
				!failed.Success.IsZero() || failed.RetryAfter.IsZero() || failed.Retry.Before(failed.RetryAfter) || good.Success.IsZero() {
				t.Fatal(failed, good)
			}
			if err := a.RefreshCatalog(ctx, true, installed.ID); !errors.Is(err, ErrCatalogWait) || stats != singleItem || dates != singleItem {
				t.Fatal(err, stats, dates)
			}
			server.onMetadata = func(_ string, kind network.CatalogResource) error {
				if kind != failing {
					return github.ErrCatalog
				}
				if kind == network.CatalogStats {
					stats++
				} else {
					dates++
				}
				return nil
			}
			a.catalog.now = func() time.Time { return failed.Retry.Add(time.Second) }
			changes := a.CatalogChanges()
			mustCatalog(t, a.RefreshCatalog(ctx, false, installed.ID))
			current, err := a.Store.CatalogSource(ctx, installed.ID)
			mustCatalog(t, err)
			if current.Generation != installed.Generation || a.CatalogChanges() == changes {
				t.Fatal(current.Generation, installed.Generation, changes, a.CatalogChanges())
			}
			var repaired marketFileProgress
			mustCatalog(t, a.Store.Get(ctx, key, &repaired))
			if repaired.Success.IsZero() || !repaired.Failure.Equal(failed.Failure) || !repaired.Retry.IsZero() ||
				stats+dates != wantCount3 || server.lists != singleItem || server.files != singleItem {
				t.Fatal(repaired, stats, dates, server.lists, server.files)
			}
			changes = a.CatalogChanges()
			mustCatalog(t, a.RefreshCatalog(ctx, true, installed.ID))
			if a.CatalogChanges() != changes {
				t.Fatal(changes, a.CatalogChanges())
			}
		})
	}
}

func TestSignedRelayStopBackgroundRepair(t *testing.T) {
	ctx := t.Context()
	server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}}
	server.publish(t, github.DisposableSigner(), singleItem, nil)
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = server
	started := make(chan struct{})
	server.onHead = func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	done := make(chan error, singleItem)
	go func() { done <- a.repairRelays(ctx) }()
	select {
	case <-started:
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	p := a.Preferences()
	p.Recommendations = false
	mustCatalog(t, a.Save(ctx, p))
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || server.files != emptyCount {
			t.Fatal(err, server.files)
		}
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	server.onHead = nil
	p.Recommendations = true
	mustCatalog(t, a.Save(ctx, p))
	server.reject = true
	if err := a.repairRelays(ctx); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	progress, err := a.relayProgress(ctx)
	mustCatalog(t, err)
	if !progress.AutoRetry {
		t.Fatal(progress)
	}
	p.Recommendations = false
	mustCatalog(t, a.Save(ctx, p))
	server.reject = false
	mustCatalog(t, a.RefreshRelays(ctx))
	if server.files != joined || a.RelayUpdateStatus().Pending {
		t.Fatal(server.files, a.RelayUpdateStatus())
	}
}
