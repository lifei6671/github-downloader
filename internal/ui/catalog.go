package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type catalogUI struct {
	v                               *desktopShell
	order                           *ui.Signal[marketOrder]
	busy                            *ui.Signal[bool]
	query, category, platform, arch *ui.Signal[string]
	view                            *ui.Signal[*app.CatalogView]
	artwork                         *ui.Signal[*app.CatalogView]
	stats                           map[string]app.MarketStats
	published                       func() map[int64]*app.CatalogItem
	item                            *ui.Signal[*app.CatalogItem]
	initialTab                      string
	changes, serial                 uint64
	stop                            context.CancelFunc
	quick                           *ui.Signal[*marketDownload]
	anchors                         map[int64]ui.Element
	flight                          *ui.Signal[*marketFlight]
	pending                         *ui.Set[int64]
	confirmedListings               *ui.Signal[map[int64]int32]
	refreshed                       *ui.Signal[int]
	live                            map[string]*marketRelease
	tracked                         map[*app.CatalogItem]*trackedMarketRelease
	snapshots                       map[*app.CatalogItem]*marketRelease
	known                           map[int64]app.RepositoryCache
	removedDownloads                *ui.Signal[map[int64]store.Entry]
}

func (v *desktopShell) newCatalogUI() *catalogUI {
	d := &catalogUI{v: v, order: ui.NewSignal(marketByListing), busy: ui.NewSignal(false),
		stats:             make(map[string]app.MarketStats),
		confirmedListings: ui.NewSignalFunc(map[int64]int32{}, nil),
		removedDownloads: ui.NewSignalFunc(map[int64]store.Entry{}, func(a, b map[int64]store.Entry) bool {
			return maps.EqualFunc(a, b, func(x, y store.Entry) bool {
				return x.Repo == y.Repo && x.RepositoryID == y.RepositoryID && slices.Equal(x.History, y.History)
			})
		}),
		quick: ui.NewSignal[*marketDownload](nil),
		query: ui.NewSignal(emptyString), category: ui.NewSignal(emptyString), platform: ui.NewSignal(keyReleasePlatform), arch: ui.NewSignal(keyReleaseArch), view: ui.NewSignal[*app.CatalogView](nil), item: ui.NewSignal[*app.CatalogItem](nil),
		flight: ui.NewSignal[*marketFlight](nil), pending: ui.NewSet[int64](), refreshed: ui.NewSignal(emptyCount), live: make(map[string]*marketRelease)}
	// The library grid and inspector must resolve the same published item.
	d.published = ui.NewMemoFunc(func() map[int64]*app.CatalogItem {
		index := make(map[int64]*app.CatalogItem)
		if view := d.view.Get(); view != nil {
			for n := range view.Items {
				i := &view.Items[n]
				index[i.Package.Repository.NumericID()] = i
			}
		}
		return index
	}, nil).Get
	return d
}
func catalogProblem(err error) string {
	if reason := network.TLSReason(err); reason != emptyString {
		return string(reason)
	}
	if reason := network.AddressReason(err); reason != emptyString {
		return reason
	}
	switch {
	case err == nil:
		return emptyString
	case errors.Is(err, github.ErrCatalogIdentity), errors.Is(err, app.ErrCatalogPaused):
		return catIdentity
	case errors.Is(err, catalog.ErrVersion):
		return catUpgrade
	case errors.Is(err, downloader.ErrAssetChanged):
		return keyPendingAssetChanged
	case errors.Is(err, store.ErrCatalogStale), errors.Is(err, catalog.ErrChanged), errors.Is(err, app.ErrCatalogRevision):
		return catStale
	case errors.Is(err, app.ErrCatalogWait):
		return keyMarketCooldown
	case quotaLimited(err), !network.RetryAt(err).IsZero():
		return catLimited
	case github.ReleaseAccessDenied(err):
		return keyPermissionDenied
	case errors.Is(err, github.ErrSubscriptionIdentity):
		return catRepo
	case errors.Is(err, library.ErrAlreadyAdded):
		return catAdded
	case errors.Is(err, github.ErrReleaseWithdrawn):
		return catNoRelease
	default:
		return catInvalid
	}
}

func (d *catalogUI) feedback(key string) {
	if key != emptyString {
		d.v.toastError(keyMarketRefreshFailed, d.v.tr(key)())
	}
}

func (d *catalogUI) reportError(err error) {
	var refresh *app.CatalogRefreshError
	if errors.As(err, &refresh) && errors.Is(err, github.ErrReleaseWithdrawn) {
		err = refresh.Cause
	}
	var missing *missingMarketRelease
	switch {
	case errors.As(err, &missing):
		d.v.toastError(keyMarketRefreshFailed, fmt.Sprintf(d.v.tr(missing.message)(), missing.name))
	case err != nil:
		if key := catalogProblem(err); key == catInvalid {
			d.v.toastError(keyMarketRefreshFailed, errorText(d.v.language.Peek(), err, false))
		} else {
			d.feedback(key)
		}
	}
}

// Each operation captures its inputs on the UI thread and publishes a single
// snapshot. Leaving a view invalidates callbacks even if cancellation was late.
func (d *catalogUI) run(fn func(context.Context) (func(), error)) {
	if d.busy.Peek() || d.v.app == nil {
		return
	}
	d.serial++
	serial := d.serial
	d.busy.Set(true)
	d.v.window.CloseToast(keyMarketRefreshFailed)
	ctx, cancel := context.WithCancel(d.v.ctx)
	d.stop = cancel
	d.v.work(func() {
		defer cancel()
		done, err := fn(ctx)
		d.v.post(func() {
			if serial != d.serial {
				return
			}
			d.stop = nil
			d.busy.Set(false)
			d.reportError(err)
			if done != nil {
				done()
			}
		})
	})
}
func (d *catalogUI) update(view *app.CatalogView) {
	if !slices.ContainsFunc(marketClasses(view), func(c catalog.Category) bool { return classFilterID(c.ID) == d.category.Peek() }) {
		d.category.Set(emptyString)
	}
	old := d.view.Peek()
	// Closing the market drops the view. Compare each live check against
	// the incoming revision even when there is no previous view.
	if listed := d.confirmedListings.Peek(); len(listed) != emptyCount {
		next := maps.Clone(listed)
		maps.DeleteFunc(next, func(_ int64, revision int32) bool { return view.Binding.Revision > revision })
		if len(next) != len(listed) {
			d.confirmedListings.Set(next)
		}
	}
	changed := old != nil && (old.Binding.ID != view.Binding.ID || old.Binding.Commit != view.Binding.Commit || old.Binding.Hash != view.Binding.Hash)
	if d.v.app != nil && d.v.app.CatalogChanges() == view.Changes && d.item.Peek() == nil && d.quick.Peek() == nil {
		// The durable view now includes the provisional dialog observations.
		clear(d.stats)
	}
	d.view.Set(view)
	if changed {
		if len(d.live) != emptyCount {
			clear(d.live)
			d.refreshed.Set(d.refreshed.Peek() + singleItem)
		}
		if d.quick != nil && d.quick.Peek() != nil {
			d.quick.Set(nil)
			d.feedback(catStale)
		}
		if d.item.Peek() != nil {
			d.item.Set(nil)
			d.feedback(catStale)
		}
		return
	}
	if prev := d.item.Peek(); prev != nil {
		j := slices.IndexFunc(view.Items, func(i app.CatalogItem) bool { return i.Package.ID == prev.Package.ID })
		switch {
		case j < emptyCount:
			d.item.Set(nil)
			d.feedback(catStale)
		case view.Items[j].Package.Hash() != prev.Package.Hash():
			d.item.Set(&view.Items[j])
			d.feedback(catStale)
		}
	}
}
func (d *catalogUI) reader() {
	v := d.v
	ui.Row().Style(rowStyle).Children(d.marketHeader)
	ui.Show(func() bool { return d.view.Get() != nil }, d.browse, func() {
		ui.Show(func() bool { return !d.busy.Get() }, func() { ui.Text(v.tr(catEmpty)).Style(captionStyle) })
	})
}

const (
	catalogWindows    = "Windows"
	catalogMac        = "macOS"
	catalogLinux      = "Linux"
	catalogAndroid    = "Android"
	catalogIOS        = "iOS"
	catalogFreeBSD    = "FreeBSD"
	catalogNetBSD     = "NetBSD"
	catalogOpenBSD    = "OpenBSD"
	catalogSolaris    = "Solaris"
	catalogAIX        = "AIX"
	catalogPlan9      = "Plan 9"
	catalogIllumos    = "illumos"
	catalogEmscripten = "Emscripten"
)

// These targets occur in release filenames outside the profile schema.
const (
	marketFreeBSD    catalog.Platform = "freebsd"
	marketNetBSD     catalog.Platform = "netbsd"
	marketOpenBSD    catalog.Platform = "openbsd"
	marketSolaris    catalog.Platform = "solaris"
	marketAIX        catalog.Platform = "aix"
	marketPlan9      catalog.Platform = "plan9"
	marketIllumos    catalog.Platform = "illumos"
	marketEmscripten catalog.Platform = "emscripten"
)

var marketSystems = []struct {
	platform catalog.Platform
	name     string
}{
	{catalog.Windows, catalogWindows}, {catalog.Mac, catalogMac}, {catalog.Linux, catalogLinux},
	{catalog.Android, catalogAndroid}, {catalog.IOS, catalogIOS},
	{marketFreeBSD, catalogFreeBSD}, {marketNetBSD, catalogNetBSD}, {marketOpenBSD, catalogOpenBSD},
	{marketAIX, catalogAIX}, {marketPlan9, catalogPlan9}, {marketSolaris, catalogSolaris},
	{marketIllumos, catalogIllumos}, {marketEmscripten, catalogEmscripten},
}

func platformLabel(p catalog.Platform) string {
	for _, system := range marketSystems {
		if system.platform == p {
			return system.name
		}
	}
	return string(p)
}
