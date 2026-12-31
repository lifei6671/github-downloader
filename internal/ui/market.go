package ui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

func (v *desktopShell) marketplace() {
	d := v.market
	d.watchArtwork()
	// The observer reads immutable catalog data off the UI thread.
	ui.Watch(d.view.Get, func(view, _ *app.CatalogView) {
		v.marketView.Store(view)
		if v.app != nil && v.app.Library != nil {
			v.app.Library.Notify()
		}
	})
	// Keep only the public fields and icon reference when a card leaves
	// the active list. The loaded catalog covers removals before startup.
	d.known = make(map[int64]app.RepositoryCache)
	ui.WatchFunc(v.cards.Get, func(cards, _ []library.Card) {
		for _, c := range cards {
			if c.RepositoryID != unsetID {
				d.known[c.RepositoryID] = app.RepositoryCache{EntryID: c.ID, Repo: c.Repo, Metadata: c.Metadata}
			}
		}
	}, nil)
	d.anchors = make(map[int64]ui.Element)
	enabled := func() bool { return v.prefs.Get().Recommendations }
	resume := !v.prefs.Peek().Recommendations
	ui.Watch(enabled, func(on, _ bool) {
		if on {
			mode := app.MarketStart
			if resume {
				mode = app.MarketResume
			}
			d.loadMarket(mode, nil)
			return
		}
		resume = true
		if v.page.Peek() == pageMarket {
			v.page.Set(pageLibrary)
		}
		if d.stop != nil {
			d.stop()
			d.stop = nil
		}
		d.serial++
		d.busy.Set(false)
		clear(d.live)
		clear(d.stats)
		d.snapshots = nil
		d.item.Set(nil)
		d.quick.Set(nil)
		d.view.Set(nil)
	})
	ui.Watch(v.clock.Get, func(_, _ time.Time) {
		if v.app != nil && v.prefs.Peek().Recommendations && !d.busy.Peek() && d.item.Peek() == nil && d.quick.Peek() == nil && d.changes != v.app.CatalogChanges() {
			d.loadMarket(app.MarketCached, nil)
		}
	})
	ui.Show(enabled, d.reader)
	ui.DynamicOn(d.flight.Get, func(m *marketFlight) {
		if m != nil {
			d.playFlight(*m)
		}
	})
	ui.DialogFor(d.item, func(i *app.CatalogItem, panel ui.Element) {
		v.appDialog(panel, func() ui.Element { return d.anchors[-i.Package.Repository.NumericID()] }, func() { d.item.Set(nil) })
		panel.Style(detailFrame)
		d.marketDetail(i)
	})
	ui.Watch(d.quick.Get, func(next, prev *marketDownload) {
		if prev != nil && next == nil {
			d.stopMarketWork()
		}
	})
	ui.Watch(d.item.Get, func(next, prev *app.CatalogItem) {
		if prev != nil && next == nil {
			d.stopMarketWork()
		}
	})
}

func (d *catalogUI) loadMarket(mode app.MarketLoad, done func(error)) {
	a := d.v.app
	previous := d.view.Peek()
	start := time.Now()
	d.run(func(ctx context.Context) (func(), error) {
		revision := a.CatalogChanges()
		if mode != app.MarketCached {
			ctx = a.MarketTrace(ctx)
		}
		view, err := a.MarketList(ctx, mode)
		// An unchanged check only updates bookkeeping. Keep the mounted grid,
		// current scroll position, artwork and prepared releases intact.
		if view.Binding.ID != unsetID {
			revision = view.Changes
		}
		unchanged := sameMarketView(previous, &view)
		var snapshots map[*app.CatalogItem]*marketRelease
		if !unchanged {
			snapshots = prepareMarketSnapshots(ctx, &view)
		}
		return func() {
			if mode != app.MarketCached {
				defer func() {
					elapsed := time.Since(start)
					d.v.background(func() { network.RouteDuration(ctx, network.MarketPresented, elapsed, err) })
				}()
			}
			d.changes = revision
			if err != nil && mode == app.MarketRefresh {
				key := catalogProblem(err)
				if key == catInvalid {
					key = keyMarketRefreshFailed
					if previous != nil || view.Binding.ID != unsetID {
						key = catRetained
					}
				}
				d.feedback(key)
			}
			if done != nil {
				done(err)
			}
			if unchanged {
				return
			}
			if view.Binding.ID == unsetID {
				if err != nil && previous != nil {
					return
				}
				d.snapshots = nil
				d.view.Set(nil)
				d.item.Set(nil)
				return
			}
			d.snapshots = snapshots
			d.update(&view)
		}, nil
	})
}

func sameMarketView(old, next *app.CatalogView) bool {
	if old == nil || next.Binding.ID == unsetID {
		return false
	}
	a, b := old.Binding, next.Binding
	return a.ID == b.ID && a.Commit == b.Commit && a.Hash == b.Hash &&
		a.Revision == b.Revision && a.Reason == b.Reason && old.ArtworkReady == next.ArtworkReady &&
		reflect.DeepEqual(old.Items, next.Items) && reflect.DeepEqual(old.Icons, next.Icons) &&
		reflect.DeepEqual(old.Repositories, next.Repositories) && reflect.DeepEqual(old.Listed, next.Listed)
}

const (
	marketSlate3Light  = "#F0F0F3"
	marketSlate3Dark   = "#212225"
	marketSlate11Light = "#60646C"
	marketSlate11Dark  = "#B0B4BA"
	marketBlue3Light   = "#E6F4FE"
	marketBlue3Dark    = "#0D2847"
	marketBlue11Dark   = "#70B8FF"
	marketIndigo9      = "#3E63DD"
	marketIndigo10     = "#3358D4"
	marketIndigo11     = "#3A5BC7"
)

var (
	marketInset        = pair(marketSlate3Light, marketSlate3Dark)
	marketTagInk       = pair(marketSlate11Light, marketSlate11Dark)
	marketActionInk    = pair(marketIndigo11, marketBlue11Dark)
	marketActionFill   = pair(marketBlue3Light, marketBlue3Dark)
	marketActionActive = s.Of(s.Background(s.Hex(marketIndigo9)), s.TextColor(white))
)

func (d *catalogUI) stopMarketWork() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	d.serial++
	d.busy.Set(false)
}

const marketRefreshTurnDegrees = 360

func (v *desktopShell) marketRefreshIcon(loading bool) {
	icon := ui.Icon(icons.Must(keyRefresh)).Style(s.Width(dip16), s.Height(dip16))
	if !loading || v.window.Preferences().ReduceMotion {
		return
	}
	pose := ui.NewSignal(s.Transform{})
	icon.Style(ui.LivePose(pose))
	var elapsed time.Duration
	ui.OnFrame(func(frame ui.Frame) bool {
		elapsed = (elapsed + frame.Delta) % time.Second
		pose.Set(s.Transform{Rotate: marketRefreshTurnDegrees * float32(elapsed) / float32(time.Second)})
		return true
	})
}

func (d *catalogUI) marketHeader() {
	v := d.v
	ui.Text(v.tr(pageMarket)).Style(pageTitleStyle)
	ui.Text(func() string {
		view := d.view.Get()
		if view == nil {
			return emptyString
		}
		return fmt.Sprintf(v.tr(keyMarketCount)(), len(view.Items))
	}).Style(captionStyle, flexible, s.SingleLine(true), s.Margin(dip6, dip0, dip0, dip4)).TooltipTruncated()
	d.marketRefreshButton(func(done func(error)) { d.loadMarket(app.MarketRefresh, done) })
}

func (d *catalogUI) marketRefreshButton(refresh func(done func(error))) {
	v := d.v
	result, feedback := v.buttonResult()
	state := func() string {
		if d.busy.Get() && d.item.Get() == nil && d.quick.Get() == nil {
			return keyMarketRefreshing
		}
		if key := result.Get(); key != emptyString {
			return key
		}
		return keyRefreshPage
	}
	ui.Button(emptyString).Label(v.tr(keyRefreshPage)).Busy(d.busy).
		Style(v.pageActionStyle(), controlStyle, hairline, s.Height(dip36), s.Radius(dip10)).
		Disabled(d.busy).OnClick(func() {
		feedback(emptyString)
		refresh(func(err error) {
			if err == nil {
				feedback(keyMarketRefreshed)
			}
		})
	}).Children(func() {
		ui.DynamicOn(state, func(key string) {
			ui.Row().Style(s.Attach(s.AnchorCenter, s.AnchorCenter), s.Align(s.Center), s.Gap(dip6),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMillis120 * time.Millisecond, Ease: ui.EaseOut}}),
				s.Enter(s.Opacity(dip0)), s.Exit(s.Opacity(dip0))).Children(func() {
				icon := s.Of(s.Width(dip16), s.Height(dip16))
				switch key {
				case keyMarketRefreshing:
					v.marketRefreshIcon(true)
				case keyMarketRefreshed:
					ui.Icon(icons.Must(iconCheckboxCircle)).Style(icon, s.TextColor(s.Palette.Success))
				default:
					v.marketRefreshIcon(false)
				}
				ui.Text(v.tr(key)).Style(s.SingleLine(true))
			})
		})
	})
}

func (d *catalogUI) marketGrid(items func() []*app.CatalogItem, owned func() map[int64]*library.Card) {
	v := d.v
	pages := newAppGridPages()
	type marketView struct {
		query, category, platform, arch string
		order                           marketOrder
	}
	ui.Watch(func() marketView {
		return marketView{d.query.Get(), d.category.Get(), d.platform.Get(), d.arch.Get(), d.order.Get()}
	}, func(now, before marketView) {
		if now != before {
			pages.restore(appGridBatchSize)
			pages.scroll.ScrollTo(dip0, dip0)
		}
	})
	visible := func() []*app.CatalogItem {
		all := items()
		return all[:min(len(all), pages.limit.Get())]
	}
	var grid *ui.GridElement[*app.CatalogItem, string]
	grid = ui.GridView(visible, func(i *app.CatalogItem) string { return i.Package.ID }, func(i *app.CatalogItem, row ui.ListRow) {
		p := i.Package
		row.Element().Style(s.Padding(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text))
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(dip6), s.When(v.compactMarket, s.Padding(compactInset))).Children(func() {
			id := p.Repository.NumericID()
			card := ui.NewMemo(func() *library.Card { return owned()[id] })
			hover := ui.NewSignal(false)
			panel := ui.Column().OnHover(hover.Set)
			active := func() bool { return hover.Get() || panel.FocusWithin() || row.Selected() && grid.FocusVisible() }
			panel.Style(gridCardSurface, s.Width(s.Fill), s.Height(s.Fill), s.Padding(float32(dip15p5), dip16p5), s.Gap(dip10), s.When(v.compactMarket, compactLayout))
			panel.Children(func() { d.marketCard(i, card.Get, panel, active) })
		})
	}).ItemLabel(func(i *app.CatalogItem) string { return marketRepo(i.Package) }).Style(v.appGridArea(v.compactMarket))
	trackGrid(grid, pages, v, v.compactMarket)
	grid.Label(v.tr(pageMarket))
}

func marketRepo(p catalog.Package) string { return p.Repository.Owner + pathSlash + p.Repository.Name }
func marketPlatforms(files []marketFile) []string {
	available := make(map[catalog.Platform]bool)
	for _, file := range files {
		available[file.platform] = true
	}
	var names []string
	for _, system := range marketSystems {
		if available[system.platform] {
			names = append(names, system.name)
		}
	}
	if len(names) == emptyCount {
		return []string{emDash}
	}
	return names
}
func (d *catalogUI) itemSymbol(id string) marketSymbol {
	view := d.view.Get()
	if view != nil {
		for _, c := range view.Source.Categories {
			if c.ID == id {
				return d.v.marketSymbol(view, c)
			}
		}
	}
	return d.v.marketSymbol(view, catalog.Category{})
}

func (d *catalogUI) marketCategory(p catalog.Package) string {
	return d.itemSymbol(p.Category).name()
}

func (d *catalogUI) owned(i *app.CatalogItem) *library.Card {
	cards := d.v.cards.Get()
	for n := range cards {
		if cards[n].RepositoryID == i.Package.Repository.NumericID() {
			return &cards[n]
		}
	}
	return nil
}
func (d *catalogUI) choice(i *app.CatalogItem) app.CatalogChoice {
	s := d.view.Peek().Binding
	return app.CatalogChoice{SourceID: s.ID, Snapshot: s.Hash, Commit: s.Commit, PackageID: i.Package.ID, Hash: i.Package.Hash()}
}
func (d *catalogUI) openMarket(i *app.CatalogItem) {
	if d.busy.Peek() {
		return
	}
	d.item.Set(i)
}
func (d *catalogUI) marketArt(i *app.CatalogItem, owned *library.Card, side float32) {
	applicationIcon(i.Package.Name, side, d.marketBitmap(i, owned))
}

func (d *catalogUI) marketBitmap(i *app.CatalogItem, owned *library.Card) func() *ui.Bitmap {
	v := d.v
	c := library.Card{Entry: store.Entry{Repo: marketRepo(i.Package), RepositoryID: i.Package.Repository.NumericID()}}
	if owned != nil {
		c = *owned
	}
	return v.watchArt(c, func() bool {
		return v.page.Get() == pageMarket && v.prefs.Get().Recommendations
	})
}

func applicationIcon(name string, side float32, art func() *ui.Bitmap) {
	ui.Box().IgnoreInput(true).Style(s.Width(side), s.Height(side), s.Radius(side/dip4), s.Align(s.Center), s.Justify(s.Center), s.Shrink(dip0), s.Background(insetColor)).Children(func() {
		ui.Show(func() bool { return art() != nil }, func() {
			ui.Image(func() ui.ImageSource { return art() }).Style(s.Width(side-dip6), s.Height(side-dip6))
		}, func() {
			ui.Text(strings.ToUpper(string([]rune(name + questionMark)[firstIndex]))).Style(s.FontSize(fontSize20), s.FontWeight(s.Semibold), s.TextColor(accentText))
		})
	})
}
func (d *catalogUI) repository(id int64) app.RepositoryCache {
	known := d.known[id]
	if view := d.view.Peek(); view != nil {
		if cached := view.Repositories[id]; known.EntryID == unsetID || cached.Metadata.FetchedAt.After(known.Metadata.FetchedAt) {
			return cached
		}
	}
	return known
}

func (d *catalogUI) sharedCard(i *app.CatalogItem, c library.Card) library.Card {
	d.refreshed.Get()
	return i.SharedCardWithStats(c, d.stats[i.Package.ID])
}

// A repository read can succeed even if its release later fails. Keep it
// independent of d.live and of the lifetime of the requesting dialog.
func (d *catalogUI) observeMarketStats(ctx context.Context) context.Context {
	return app.WithMarketStats(ctx, func(id string, stats app.MarketStats) {
		d.v.post(func() {
			if d.view.Peek() == nil {
				return
			}
			d.stats[id] = d.stats[id].Merge(stats)
			d.refreshed.Set(d.refreshed.Peek() + singleItem)
		})
	})
}

func (d *catalogUI) applyArtwork(view *app.CatalogView) {
	previous := d.view.Peek()
	d.artwork.Set(view)
	changed := false
	for n := range view.Items {
		item := &view.Items[n]
		if item.Display.Stats == nil && !reflect.DeepEqual(previous.Items[n].Stats(), item.Stats()) {
			id := item.Package.ID
			d.stats[id] = d.stats[id].Merge(item.Stats())
			changed = true
		}
	}
	if changed {
		d.refreshed.Set(d.refreshed.Peek() + singleItem)
	}
}

func (d *catalogUI) marketCardData(i *app.CatalogItem, owned *library.Card) library.Card {
	p := i.Package
	c := library.Card{Entry: store.Entry{Repo: marketRepo(p), RepositoryID: p.Repository.NumericID()}, State: keyNotDownloaded}
	if owned != nil {
		c = *owned
		c.RecommendedBytes = emptyCount
		c.Snapshot = nil
	} else {
		c.Metadata = d.repository(c.RepositoryID).Metadata
		if entry, ok := d.removedDownloads.Get()[c.RepositoryID]; ok && i.MatchesCard(library.Card{Entry: entry}) {
			c.History = entry.History
		}
	}
	c = d.sharedCard(i, c)
	c = d.marketHead(i, c, owned != nil && i.MatchesTracking(d.v.prefs.Get().Library.IncludePrereleases))
	c.State = d.marketReleaseState(i, c)
	return c
}

func (d *catalogUI) marketHead(i *app.CatalogItem, c library.Card, tracking bool) library.Card {
	d.refreshed.Get()
	tracked := tracking && i.MatchesCard(c) &&
		c.Latest.RepositoryID == c.RepositoryID && c.Latest.Tag != emptyString && !c.Latest.LegacyOrder
	if r := d.live[i.Package.ID]; r != nil && (!tracked || !r.checkedAt.Before(c.Checked)) {
		c.Latest = github.Release{ID: r.plan.ReleaseID, Tag: r.tag, Prerelease: r.plan.Prerelease, PublishedAt: r.publishedAt}
		c.Checked = r.checkedAt
	} else if !tracked {
		c.Checked = i.MarketChecked()
		c.Latest = github.Release{PublishedAt: snapshotPublished(i)}
		if r := i.Display.Release; r != nil {
			c.Latest.Tag, c.Latest.Prerelease = r.Tag, r.Prerelease
		}
	}
	return c
}

func (d *catalogUI) marketTitle(name, repo string, open func()) (title, path ui.Element) {
	ui.Column().Style(flexible, s.Gap(dip1)).Children(func() {
		title = selectableTitle(func() string { return name }, open).Style(headingStyle, s.SingleLine(true), s.AlignSelf(s.Start), s.MaxWidth(s.Fill)).Disabled(d.busy).TooltipTruncated()
		path = selectableTitle(func() string { return repo }, nil).Style(captionStyle, s.SingleLine(true), s.AlignSelf(s.Start), s.MaxWidth(s.Fill)).Disabled(d.busy).TooltipTruncated()
	})
	return title, path
}

// Resolve the profiles for the displayed head, including tracked releases.
func (d *catalogUI) cardRelease(i *app.CatalogItem, r github.Release) *marketRelease {
	if r.RepositoryID != unsetID {
		tracked := d.tracked[d.published()[r.RepositoryID]]
		if tracked == nil || tracked.release.ID != r.ID || tracked.release.Tag != r.Tag {
			// Even without profile matches the card and picker must stay
			// bound to this release, never the catalog's older snapshot.
			return &marketRelease{tracked: &r, tag: r.Tag, body: r.Body, publishedAt: r.PublishedAt, checkedAt: r.FetchedAt}
		}
		return &tracked.matched
	}
	current := d.releaseFor(i)
	if current == nil || current.tag != r.Tag || r.ID != unsetID && (current.plan == nil || current.plan.ReleaseID != r.ID) {
		return nil
	}
	return current
}

// Compare the displayed release, which can differ from the tracked head.
// Keep the snapshot ID local: progress matching uses the catalog plan.
func (d *catalogUI) marketReleaseState(i *app.CatalogItem, c library.Card) string {
	r := c.Latest
	if len(c.History) == emptyCount || r.RepositoryID != unsetID {
		return c.State
	}
	if !i.MatchesCard(c) {
		return keyUnknownVersion
	}
	if r.ID == unsetID {
		var err error
		r, err = i.SnapshotComparison()
		if err != nil || r.ID <= unsetID {
			return keyUnknownVersion
		}
	} else if live := d.live[i.Package.ID]; live != nil && live.plan != nil && live.plan.ReleaseID == r.ID && (!live.plan.CheckedAt.IsZero() || len(i.MarketAssets()) != emptyCount) {
		// A complete but empty scan proves the last asset was removed.
		r.Assets = make([]github.Asset, len(live.plan.Files))
		for n, file := range live.plan.Files {
			r.Assets[n] = file.Asset
		}
	}
	policy := library.Schedule{IncludePrereleases: i.Package.Policy.Channel == catalog.Mixed || i.Package.Policy.Mode == catalog.Pinned && r.Prerelease}
	if len(i.Package.Policy.Locked) != emptyCount {
		return policy.VersionFromSubset(r, c.History)
	}
	return policy.Version(r, c.History)
}

func (d *catalogUI) marketCard(i *app.CatalogItem, owned func() *library.Card, panel ui.Element, active func() bool) {
	v, p := d.v, i.Package
	id := p.Repository.NumericID()
	// Library snapshots replace card pointers. Keep the panel and its hover
	// state mounted, and only rebind membership controls when the ID changes.
	entryID := func() int64 {
		if card := owned(); card != nil {
			return card.ID
		}
		return unsetID
	}
	anchor := func(k int64) {
		d.anchors[k] = panel
		ui.OnCleanup(func() {
			if d.anchors[k] == panel {
				delete(d.anchors, k)
			}
		})
	}
	anchor(-id)
	ui.Watch(entryID, func(entry, _ int64) {
		if entry != unsetID {
			anchor(entry)
		}
	})
	open := func() { d.openMarket(i) }
	card := ui.NewMemoFunc(func() library.Card {
		return d.marketCardData(i, owned())
	}, nil).Get
	shown := ui.NewMemo(func() *marketRelease { return d.cardRelease(i, card().Latest) }).Get
	installer := ui.NewMemo(func() github.Asset { return shown().installer() }).Get
	files := ui.NewMemoFunc(func() []github.Asset {
		if r := shown(); v.compactMarket() && r != nil {
			return r.displayAssets()
		}
		if file := installer(); file.Name != emptyString {
			return []github.Asset{file}
		}
		return nil
	}, nil).Get
	matches := v.observeAssetMatches(pageMarket, func() github.Release {
		if r := shown(); r != nil {
			return r.identity(i)
		}
		return github.Release{}
	}, files)
	state := ui.NewMemo(func() assetStatus {
		return matches()[installer()].status(&v.assetFiles)
	}).Get
	transfer := func() progressSample {
		return v.marketTransfer(i, shown(), nil)
	}
	compactDetails := func() bool {
		return v.compactMarket() && (shown().noFiles() || v.compactOpensDetails(matches()))
	}
	chooseFile := func() {
		// Only a tracked head needs an explicit version. Ordinary previews
		// must recheck cache freshness when opening the picker.
		source := shown()
		if source != nil && source.tracked == nil {
			source = nil
		}
		d.startQuick(i, source, nil)
	}
	download := func() {
		if compactDetails() {
			open()
			return
		}
		file := installer()
		st := state()
		if file.Name == emptyString {
			chooseFile()
			return
		}
		if st.canStart() {
			d.downloadRecommended(i, shown(), file, st)
		}
	}
	pending := func() bool { return d.pending.Has(id) }
	menu := func(m *ui.MenuParts) {
		if card := owned(); card != nil {
			v.categories.cardMenuFor(m, *card, p.Name, marketRepo(p))
			return
		}
		menuAction(m, v.tr(keyAppDetails)(), iconInformation).Disabled(d.busy).OnClick(open)
		menuAction(m, v.tr(keyMarketDownload)(), keyDownload).Disabled(d.busy).OnClick(chooseFile)
		menuDivider(m)
		v.copyAppMenu(m, p.Name, marketRepo(p))
		menuDivider(m)
		menuAction(m, v.tr(keyMarketSave)(), iconAdd).Disabled(pending).OnClick(func() { d.addMarket(i) })
	}
	libraryMenu(ui.ContextMenuBase(panel, ui.NewSignal(false)), menu)
	compactPrimary := func(c library.Card) {
		ui.Show(compactDetails, func() {
			v.compactVersionButton(c, keyAppDetails, open).Disabled(d.busy)
		}, func() {
			waiting := func() bool { return v.admitting.Has(installer().ID) }
			v.compactVersionAction(c, keyMarketDownload, download, waiting).
				Style(s.Pressed(s.Scale(ratio0p985))).Disabled(func() bool { return d.busy.Get() || waiting() })
		})
	}
	primary := func() {
		progress := s.Of(inlineCard, s.Radius(dip10))
		style := s.Of(gridDownload, s.MinWidth(dip108), s.Padding(dip0, dip12), s.Gap(dip6), s.Shrink(dip0),
			s.When(active, marketActionActive), s.Disabled(s.Opacity(dip1)))
		ui.DynamicOn(installer, func(file github.Asset) {
			if file.Name != emptyString {
				v.recommendedDownload(state, progress, open, func(st assetStatus, icon, label string) ui.Element {
					return v.recommendedButton(file, icon, label, d.busy.Get, download).Style(style)
				})
				return
			}
			v.inlineDownload(transfer, progress, open, func() {
				v.ioAction(keyDownload, v.tr(keyMarketDownload), download).Style(style).Disabled(d.busy)
			})
		})
	}
	compactCard := ui.NewMemoFunc(func() library.Card {
		c := card()
		if v.compactMarket() {
			c.RecommendedBytes = installer().Size
		}
		return c
	}, nil).Get
	bindGridCardGlass(panel, active, func() (s.Color, s.Color) {
		return gridCardBase, gridCardHover
	})
	ui.Show(v.compactMarket, func() {
		ui.Dynamic(func() {
			c := compactCard()
			v.compactCard(c, compactTile{name: p.Name, bytes: c.RecommendedBytes, menu: menu, open: open, disabled: d.busy.Get,
				checking: func() bool { return c.ID != unsetID && v.progress.Get().Current == c.ID },
				art:      func() { gridCardArt(p.Name, d.marketBitmap(i, owned()), true) },
				corner:   func() { d.marketLibraryButton(i, owned(), compactCorner) },
				category: func() { gridCategoryBadge(d.itemSymbol(p.Category).icon, d.marketCategory(p), compactCategoryStyle) },
				action:   func() { compactPrimary(c) },
			})
		})
	}, func() {
		ui.Row().Style(rowStyle, s.Height(dip40), s.Align(s.Center), s.Shrink(dip0)).Children(func() {
			ui.Row().Style(flexible, s.Height(dip40), s.Align(s.Center), s.Gap(dip7)).Children(func() {
				ui.Box().Style(s.Shrink(dip0)).Disabled(d.busy).OnClick(open).Children(func() {
					ui.DynamicOn(entryID, func(_ int64) { gridCardArt(p.Name, d.marketBitmap(i, owned()), false) })
				})
				title, path := d.marketTitle(p.Name, marketRepo(p), open)
				libraryMenu(ui.ContextMenuBase(title, ui.NewSignal(false)), menu)
				libraryMenu(ui.ContextMenuBase(path, ui.NewSignal(false)), menu)
			})
			ui.DynamicOn(entryID, func(_ int64) { d.marketLibraryButton(i, owned(), s.Of()) })
		})

		ui.Text(func() string { return renderEmoji(card().Metadata.Description) }).Style(bodyStyle, s.TextColor(s.Palette.TextMuted), s.LineHeight(dip16/bodyFontSize), s.Height(dip48), s.MaxLines(dip3)).TooltipTruncated()
		ui.Dynamic(func() { d.marketMetadata(i, card()) })
		ui.Dynamic(func() {
			version := card()
			v.cardVersions(version, introMarket, func() string {
				if p.Policy.Mode == catalog.Pinned {
					return v.tr(keyMarketLocked)()
				}
				return v.versionLabel(version)
			})
		})
		ui.Row().Style(rowStyle, s.Height(dip36), s.Shrink(dip0)).Children(func() {
			ui.Column().Style(flexible, s.Gap(dip1)).Children(func() {
				ui.DynamicOn(func() time.Time { return card().Latest.PublishedAt }, d.marketTime)
			})
			primary()
			v.cardInfo(open).Disabled(d.busy)
		})
	})
}

func (d *catalogUI) marketLibraryButton(i *app.CatalogItem, owned *library.Card, style s.Attr) {
	v := d.v
	if owned == nil {
		iconButton(iconAdd, v.tr(keyMarketSave), func() { d.addMarket(i) }).Style(style, s.TextColor(s.Palette.TextMuted)).Disabled(func() bool { return d.pending.Has(i.Package.Repository.NumericID()) })
		return
	}
	iconControl(v.tr(keyMarketUnsave), func() { v.removeApp(owned.ID) }).Style(
		s.Radius(dip16), style, s.Padding(dip0), s.TextColor(pair(marketIndigo9, marketBlue11Dark)),
		s.Hover(s.Background(marketActionFill), s.TextColor(marketActionInk)),
		s.Pressed(s.Background(marketActionInk.Alpha(ratio0p18))),
	).Children(func() {
		ui.Icon(icons.Filled(iconCheckboxCircle)).Style(s.Width(dip24), s.Height(dip24))
	})
}

func (d *catalogUI) marketMetadata(i *app.CatalogItem, c library.Card) {
	ui.Row().Style(rowStyle, s.Margin(dip6, dip0, dip0, dip0)).Children(func() {
		hasStars := c.Metadata.Stars != nil
		hasLanguage := c.Metadata.Language != emptyString
		if hasStars {
			ui.Row().Style(s.Align(s.Center), s.Gap(dip4), s.Shrink(dip0)).Children(func() {
				ui.Icon(icons.Filled(iconStar)).Style(s.Width(dip13), s.Height(dip13), s.TextColor(marketTagInk))
				ui.Text(starCount(c.Metadata.Stars)).Style(gridCardMeta)
			})
		}
		if hasLanguage {
			ui.Text(c.Metadata.Language).Style(gridCardMeta, s.MaxWidth(dip80), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
		}
		ui.Dynamic(func() {
			mark := d.itemSymbol(i.Package.Category)
			gridCategoryBadge(mark.icon, mark.name(), standardCategoryStyle)
		})
	})
}

func (d *catalogUI) marketTime(at time.Time) {
	if at.IsZero() {
		ui.Text(emDash).Style(captionStyle)
		return
	}
	title := d.v.tr(keyMarketPublishedTime)
	local := at.Local()
	hint := func() string {
		return fmt.Sprintf(d.v.tr(keyMarketPublished)(), local.Format(timestampLayout))
	}
	ui.Text(title).Style(captionStyle, s.SingleLine(true)).Tooltip(hint)
	ui.Text(local.Format(monthTimeLayout)).Style(captionStyle, s.SingleLine(true), s.TextColor(s.Palette.Text)).Tooltip(hint)
}
