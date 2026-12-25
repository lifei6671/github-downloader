package ui

import (
	"context"
	_ "embed"
	"fmt"
	"runtime"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	pageOverview    = "overview"
	pageDiagnostics = "diagnostics"
	pageIPs         = "ip_database"
	pageChannels    = "channels"
	pageRelease     = "release"
	pageDownloads   = "downloads"
	pageSettings    = "settings"
	pageLibrary     = "my_apps"
	pageMarket      = "app_market"
)

type desktopShell struct {
	projects           *projectSearch
	market             *catalogUI
	marketView         atomic.Pointer[app.CatalogView]
	cardView           *app.CatalogView
	libraryTab         ui.Element
	fallbackBusy       *ui.Signal[bool]
	artUsers           map[int64]*artLease
	navigation         uint64
	pinVersion         uint64
	pinBusy            map[int64]bool
	workspace          *app.Workspace
	find               map[string]func()
	updates            softwareUpdates
	categories         categoryUI
	app                *app.App
	subscriptions      app.SubscriptionRunner
	ctx                context.Context
	win                **mygo.Window
	post, background   func(func())
	report             func(error)
	prefs              *ui.Signal[app.Preferences]
	saving             *ui.Signal[bool]
	actionPending      *ui.Signal[int]
	checkTarget        *ui.Signal[string]
	stopCheck          context.CancelFunc
	clearingChecks     bool
	cards              *ui.Signal[[]library.Card]
	recent             *ui.Signal[[]string]
	inspecting         *ui.Signal[appInspection]
	subscriptionNotice *ui.Signal[*app.SubscriptionResult]
	progress           *ui.Signal[library.Progress]
	authPaused         *ui.Signal[bool]
	running            *ui.Signal[bool]
	stopBatch          context.CancelFunc

	preferred     *ui.Signal[map[string]manualIP]
	localIPs      *ui.Signal[map[string]network.LocalChoice]
	localResults  *ui.Signal[map[string]network.LocalResult]
	selecting     *ui.Signal[bool]
	nextSelection *ui.Signal[time.Time]
	stopSelection context.CancelFunc
	settingsTab   *ui.Signal[string]
	account       accountUI
	projectQuotas projectQuotaState
	viewport      ui.Reader[ui.Size]
	layout        ui.Reader[pageLayout]

	window                        *ui.Context
	toastBox                      ui.Element
	trayWindow                    *ui.Context
	controls                      *windowControls
	login, loginBusy, trayOn      *ui.Signal[bool]
	volume                        *ui.Signal[diskSnapshot]
	usage                         *ui.Signal[app.LocalUsage]
	computingUsage                *ui.Signal[bool]
	language, page, input, status *ui.Signal[string]
	busy                          *ui.Signal[bool]
	release                       *ui.Signal[github.Release]
	resultInput                   *ui.Signal[string]
	tasks                         *ui.Signal[[]downloader.Task]
	transfers                     func() []downloader.Task
	rates                         map[string]transferRate
	light, dark                   *ui.Theme
	query                         func(string)
	requery                       func()
	refresh                       func(func(string))
	download                      func(downloader.Resource, string)
	downloadBatch                 func([]downloader.Selection)
	restartDownload               func(string)
	showDownloads                 func()
	resume, pause, cancel         func(string)
	launching, stopping           *ui.Set[string]
	querying, queryNotice         *ui.Signal[bool]
	clock                         *ui.Signal[time.Time]
	speedHistory                  *ui.Signal[[]sample]
	hosts                         *ui.Signal[network.HostsSnapshot]
	observations                  *ui.Signal[[]network.Observation]
	checks                        *ui.Signal[[]network.Check]
	proxy                         *ui.Signal[app.ProxySettings]
	proxyUnavailable              *ui.Signal[bool]
	proxyBusy                     *ui.Signal[bool]
	proxyDraftEnabled             *ui.Signal[bool]
	checking, mapping             *ui.Signal[bool]
	check                         func(string)
	setMapping                    func(bool)
	fallback                      *ui.Signal[bool]
	setFallback                   func(bool)
	openPolicy                    func(string)
	relays                        *ui.Signal[[]network.RelayStatus]
	probing                       *ui.Signal[string]
	probeRelay                    func(string)
}

func (v *desktopShell) tr(key string) func() string {
	return func() string { return locales.T(v.language.Get(), key) }
}

// MyGo skips OnTextKey during composition. OnSubmit can still receive
// a raw Windows Enter before the IME commits the candidate.
func formKeys(submit, cancel func()) func(ui.TextKey) bool {
	return func(k ui.TextKey) bool {
		switch {
		case k.Key == ui.KeyEnter && k.Mods&^ui.Shift == noModifiers:
			submit()
		case k.Key == ui.KeyEscape && cancel != nil:
			cancel()
		default:
			return false
		}
		return true
	}
}

func (v *desktopShell) render() {
	v.updates = newSoftwareUpdates()
	c := ui.Current()
	v.window = c
	v.viewport = c.Size()
	bar := c.TitleBar()
	v.layout = ui.NewMemo(func() pageLayout { return layoutFor(v.viewport.Get(), bar.Get().Height) })
	filter := ui.NewSignal(keyAll)
	v.proxyBusy = ui.NewSignal(false)
	v.proxyDraftEnabled = ui.NewSignal(false)
	if v.prefs == nil {
		v.prefs = ui.NewSignalFunc(app.Defaults(), nil)
	}
	v.cards = ui.NewSignalFunc([]library.Card{}, nil)
	var transfers []downloader.Task
	v.transfers = ui.NewMemoFunc(func() []downloader.Task {
		transfers = inlineTasks(v.tasks.Get(), transfers)
		return transfers
	}, slices.Equal[[]downloader.Task]).Get
	ui.Watch(v.page.Get, func(_, _ string) { v.navigation++ })
	v.resultInput = ui.NewSignal(emptyString)
	v.launching, v.stopping = ui.NewSet[string](), ui.NewSet[string]()
	v.querying, v.queryNotice = ui.NewSignal(false), ui.NewSignal(false)
	v.fallbackBusy = ui.NewSignal(false)
	v.find = map[string]func(){}
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if focus := v.find[v.page.Peek()]; focus != nil {
			focus()
		}
	})
	v.recent = ui.NewSignalFunc([]string{}, nil)
	v.artUsers = make(map[int64]*artLease)
	v.pinBusy = make(map[int64]bool)

	v.localIPs = ui.NewSignalFunc(map[string]network.LocalChoice{}, nil)
	if v.app != nil && v.app.Network != nil {
		v.localIPs.Set(v.app.Network.LocalChoices())
	}
	v.localResults = ui.NewSignalFunc(map[string]network.LocalResult{}, nil)
	v.selecting = ui.NewSignal(false)
	v.nextSelection = ui.NewSignal(time.Time{})
	v.preferred = ui.NewSignalFunc(map[string]manualIP{}, nil)
	if v.app != nil {
		v.preferred.Set(v.preferredHosts())
		ui.Watch(v.clock.Get, func(_, _ time.Time) { v.preferred.Set(v.preferredHosts()) })
	}
	v.inspecting = ui.NewSignal(appInspection{})
	v.subscriptionNotice = ui.NewSignal[*app.SubscriptionResult](nil)
	v.progress = ui.NewSignal(library.Progress{})
	v.authPaused = ui.NewSignal(false)
	v.running = ui.NewSignal(false)
	v.saving = ui.NewSignal(false)
	v.checkTarget = ui.NewSignal(emptyString)
	v.settingsTab = ui.NewSignal(keyAppearance)
	if v.app != nil {
		v.watchAppearance(c)
	}
	ui.Watch(v.page.Get, func(page, prev string) {
		if v.workspace != nil {
			v.workspace.Page = page
		}
		if (prev == pageLibrary || prev == pageMarket) && page != prev {
			v.inspecting.Set(appInspection{})
			if prev == pageMarket && v.market != nil {
				v.market.quick.Set(nil)
				v.market.item.Set(nil)
			}
		}
		if page == pageLibrary && v.app != nil {
			v.background(func() {
				if err := v.app.Library.Reconcile(v.ctx, v.app.Downloads.Tasks()); err != nil {
					v.report(err)
				}
			})
		}
	})
	v.initAccount()
	v.initCategories()
	// Toast placement reads both library forms on the first frame.
	v.toastViewport()
	v.watchLibraryAuth()
	v.watchProjectQuota()
	v.initPlatform()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvasColor), s.Align(s.Center), s.FontWeight(s.Regular)).Draw(drawCanvas).Children(func() {
		v.titleBar()
		ui.Column().Style(pageFill, s.Gap(dip14), s.Dynamic(func() s.Attr {
			l := v.layout.Get()
			return s.Padding(l.top, l.margin, l.bottom)
		})).Children(func() {
			arrival := pageArrival(v.page)
			page := func(key string, body func()) {
				ui.Column().Hidden(func() bool { return v.page.Get() != key }).Style(pageFill, s.Gap(dip14), arrival).Children(body)
			}
			// The retired dashboard has no navigation or workspace entry. Keep
			// its controls unmounted unless explicitly previewing the layout.
			ui.Show(func() bool { return v.page.Get() == pageOverview }, func() {
				ui.Column().Style(pageFill, s.Gap(dip14), arrival).Children(func() {
					v.checkHeader(pageOverview)
					v.overview()
				})
			})
			page(pageRelease, func() {
				v.initProjectSearch()
				v.pageHeader(pageRelease, v.tr(keyReleaseHint), func() {
					ui.Show(func() bool {
						return v.projects.hasExactResult() && !v.querying.Get() && v.layout.Get().width >= dip960
					}, func() {
						ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleasePolicy)(), v.downloadPath()) }).Style(captionStyle, s.SingleLine(true))
					})
					v.ioAction(keyRefresh, v.tr(keyRefreshPage), func() { v.requery() }).Hidden(func() bool { return !v.projects.exactInput() }).Style(v.pageActionStyle(), controlStyle, s.Height(dip36), s.Radius(dip10)).Disabled(func() bool {
						q, err := github.Parse(v.input.Get())
						return v.querying.Get() || v.projects.choosing.Get() != unsetID || err != nil || q.AssetURL != emptyString
					})
				})
				v.composer()
				v.projects.filterControls()
				v.projects.results()
			})
			page(pageDownloads, func() { v.taskContent(filter) })
			v.market = v.newCatalogUI()
			page(pageLibrary, v.applicationGrid)
			v.details(v.categories.cardAnchors)
			page(pageMarket, v.marketplace)
			page(pageDiagnostics, func() {
				v.checkHeader(pageDiagnostics)
				scrollView().Style(v.scrollArea(false)).Children(v.diagnostics)
			})
			page(pageSettings, v.settings)
		})
	})
}

func space()               { ui.Box().Style(s.Grow(flexUnit)) }
func line(children func()) { ui.Row().Style(rowStyle).Children(children) }

func (v *desktopShell) titleBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(rowStyle, s.Gap(dip0), s.Shrink(dip0), s.Dynamic(func() s.Attr {
		b := bar.Get()
		h := titleExtent(v.viewport.Get(), b.Height)
		// MyGo reports the height centered on the native traffic lights.
		if b.Left > dip0 && b.Height >= dip60 {
			return s.Of(s.Height(h), s.Padding(dip0, dip0, h-b.Height))
		}
		return s.Of(s.Height(h), s.Padding(min(float32(dip14), dip4+(h-dip60)*ratio0p55), dip0, dip0))
	})).Children(func() {
		gap, title := float32(dip10), headingStyle
		if runtime.GOOS == systemDarwin {
			gap = dip7
			title = s.Of(s.FontSize(fontSize14), s.FontWeight(s.Semibold), s.SingleLine(true))
		}
		ui.Row().Style(flexible, s.Height(s.Fill), s.Align(s.Center), s.Gap(gap)).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				inset := v.layout.Get().margin
				if left := bar.Get().Left; left > dip0 {
					inset = left + dip24
				}
				return s.Width(inset - gap)
			}))
			if runtime.GOOS == systemDarwin {
				ui.Icon(titlebarMark).Style(s.Width(dip24), s.Height(dip24), s.Shrink(dip0), s.TextColor(s.Palette.Text))
			} else {
				brandIcon(dip36)
			}
			ui.Show(func() bool { return v.viewport.Get().Width >= max(dip1100, dip1020+dip2*bar.Get().Left) }, func() {
				ui.Column().Style(s.Gap(dip2)).Children(func() {
					ui.Text(v.tr(keyTitle)).Style(title)
					ui.Show(func() bool { return v.language.Get() == languageChinese }, func() {
						ui.Text(v.tr(keyProductDescription)).Style(captionStyle, s.SingleLine(true))
					})
				})
			})
		})
		ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(surfaceStyle, s.Background(pair(hexFFFFFFF2, hex202333F2)), s.Padding(dip4), s.Radius(dip24), s.Gap(dip4), s.Align(s.Center), s.Shrink(dip0), s.Shadow(s.BoxShadow{Y: dip2, Blur: dip5, Color: s.Hex(hex0000000E)})).Children(v.slidingTabs)
		ui.Box().Style(flexible, s.Height(s.Fill), s.Dynamic(func() s.Attr { return s.MinWidth(bar.Get().Right + dip8) }))
	})
}

//go:embed brand/titlebar.svg
var titlebarSVG []byte

var titlebarMark = ui.MustParseSVG(titlebarSVG)

//go:embed brand/app.png
var brandPNG []byte

var brandBitmap = func() *ui.Bitmap {
	bitmap, err := ui.DecodeBitmap(brandPNG)
	if err != nil {
		panic(err)
	}
	return bitmap
}()

func brandIcon(size float32) {
	ui.Image(brandBitmap).Style(s.Width(size), s.Height(size), s.Shrink(dip0))
}

// Keep the same target across pages, including the longer English actions.
func (v *desktopShell) pageActionStyle() s.Attr {
	return s.Of(inverseStyle, s.Direction(s.Horizontal), s.Gap(dip6), s.Shrink(dip0), s.Padding(dip0, dip10), s.Dynamic(func() s.Attr {
		if v.language.Get() == languageEnglish {
			return s.Width(dip172)
		}
		return s.Width(dip116)
	}))
}

func (v *desktopShell) pageHeader(key string, subtitle func() string, actions func()) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(dip0), s.Gap(dip3)).Children(func() {
		title := ui.Row().Style(rowStyle)
		// Switching between a keyword and a repository toggles the refresh
		// button and shortcut. Keep the input and submit action anchored.
		if key == pageRelease {
			title.Style(s.MinHeight(dip36))
		}
		title.Children(func() {
			ui.Text(v.tr(key)).Style(flexible, pageTitleStyle, s.SingleLine(true))
			if key == pageRelease {
				ui.Show(func() bool { return v.querying.Get() && v.queryNotice.Get() && !v.projects.exactOpen.Get() }, func() { ui.Text(v.tr(keyWorking)).Style(captionStyle) })
			} else if key == pageSettings || key == pageDiagnostics || key == pageOverview {
				ui.Show(func() bool { return v.busy.Get() && v.status.Get() != emptyString }, func() {
					ui.Spinner().Label(v.tr(keyWaitingIo))
					ui.Text(func() string { return v.tr(v.status.Get())() }).Style(captionStyle)
				})
			}
			actions()
		})
		if key == pageRelease {
			ui.Row().Style(rowStyle, s.MinHeight(dip22)).Children(func() {
				ui.Text(subtitle).Style(captionStyle, s.FontSize(fontSize13), flexible, s.SingleLine(true)).TooltipTruncated()
				ui.Show(func() bool { return !v.projects.exactInput() }, func() {
					ui.Text(v.tr(keyProjectShortcut)).Style(captionStyle)
					ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyK)).Style(versionStyle, s.Background(insetColor), hairline, s.Padding(dip2, dip6))
					ui.Text(v.tr(keyProjectFocus)).Style(captionStyle)
				})
			})
		} else if subtitle != nil {
			ui.Text(subtitle).Style(captionStyle, s.FontSize(fontSize13), s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
		}
	})
}

func (v *desktopShell) openSettings(key string) { v.settingsTab.Set(key); v.page.Set(pageSettings) }

func (v *desktopShell) downloadTabs(filter *ui.Signal[string]) {
	keys := []string{keyAll, keyActive, keyWaiting, keyFailed, keyCompleted}
	count := tabCounts(keys, func(k string) string { return fmt.Sprint(taskCount(v.tasks.Get(), k)) })
	horizontalScroll(ui.Row()).Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(downloadTabsStyle, s.Height(dip28), s.Radius(dip9), s.Padding(dip2)).Children(func() {
		widths := make([]ui.Reader[ui.Size], len(keys))
		font := s.Of(s.FontSize(fontSize12), s.FontWeight(s.Medium))
		for i, key := range keys {
			tab := ui.Button(emptyString).Label(v.tr(key)).Role(ui.RoleTab).Checked(func() bool { return filter.Get() == key }).Style(downloadTabStyle, font, s.Height(dip24), s.Radius(dip7), s.Dynamic(func() s.Attr {
				if v.layout.Get().width < dip920 {
					return s.Padding(dip0, dip6)
				}
				return s.Padding(dip0, dip10)
			})).OnClick(func() { filter.Set(key) }).Children(func() {
				ui.Row().Style(s.Gap(dip4), s.Align(s.Center)).Children(func() {
					ui.Text(v.tr(key)).Style(font, s.SingleLine(true))
					ui.Text(func() string { return count(key) }).Style(font, s.FontFeatures(tabularFigures))
				})
			})
			widths[i] = tab.Size()
		}
		v.movingPill(keys, filter, widths, compactTabs, font, count)
	})
}

func disclosureArrow(open func() bool) {
	ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip16), s.Height(dip16), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: motionMillis200 * time.Millisecond, Ease: ui.EaseOut}}), s.Dynamic(func() s.Attr {
		if open() {
			return s.Rotate(dip90)
		}
		return s.Rotate(dip0)
	}))
}

func disclosureButton(label func() string, open func() bool, click func()) {
	iconControl(label, click).Expanded(open).Children(func() {
		disclosureArrow(open)
	})
}

func iconButton(name string, label func() string, onClick func()) ui.Element {
	button := iconControl(label, onClick)
	button.Children(func() { ui.Icon(icons.Must(name)).Style(s.Width(dip16), s.Height(dip16)) })
	return button
}

func iconControl(label func() string, onClick func()) ui.Element {
	return ui.Button(emptyString).Label(label).Style(quietButtonStyle, s.Width(dip32), s.Height(dip32), s.Padding(dip8), s.Shrink(dip0), s.Pressed(s.Shadow(s.BoxShadow{Inset: true, Y: dip1, Blur: dip2, Color: s.Hex(hex0000000E)}))).OnClick(onClick).Tooltip(label)
}

func emptyState(icon string, text func() string) { emptyStateWithAction(icon, text, nil) }

// Keep recovery actions beside the empty message, above transient bottom overlays.
func emptyStateWithAction(icon string, text func() string, action func()) {
	ui.Column().Style(s.Grow(flexUnit), s.Width(s.Fill), s.MinHeight(dip80), s.Justify(s.Center), s.Align(s.Center), s.Gap(dip16), s.Padding(dip24)).Children(func() {
		ui.Box().Style(s.Width(dip44), s.Height(dip44), s.Radius(dip10), s.Background(s.Palette.SurfaceHover), s.Padding(dip12)).Children(func() {
			ui.Icon(icons.Must(icon)).Style(s.Width(dip20), s.Height(dip20), s.TextColor(s.Palette.TextMuted))
		})
		ui.Text(text).Style(bodyStyle, s.TextColor(s.Palette.TextMuted))
		if action != nil {
			action()
		}
	})
}

func taskMatches(state, filter string) bool {
	switch filter {
	case keyCompleted:
		return state == downloader.StateCompleted
	case keyFailed:
		return state == downloader.StateFailed
	case keyWaiting:
		return state == downloader.StateQueued || state == downloader.StatePaused
	case statusTransferring:
		return state == downloader.StateResolving || state == downloader.StateDownloading
	case keyChecking:
		return state == downloader.StateVerifying || state == downloader.StateFinalizing
	case codeCanceled:
		return state == downloader.StateCanceled
	case keyActive:
		return taskMatches(state, statusTransferring) || taskMatches(state, keyChecking)
	default:
		return true
	}
}

func taskCount(tasks []downloader.Task, filter string) int {
	n := firstIndex
	for i := range tasks {
		if taskMatches(tasks[i].State, filter) {
			n++
		}
	}
	return n
}

func selectTasks(tasks []downloader.Task, filter string) []downloader.Task {
	var result []downloader.Task
	for i := range tasks {
		if taskMatches(tasks[i].State, filter) {
			result = append(result, tasks[i])
		}
	}
	return result
}

func size(n int64) string {
	if n < firstIndex {
		return questionMark
	}
	units := [...]string{unitKiB, unitMiB, unitGiB, unitTiB, unitPiB, unitEiB}
	i := firstIndex
	for i+indexStep < len(units) && n >= bitUnit<<(kibShift*(i+nextUnitOffset)) {
		i++
	}
	return fmt.Sprintf(quantityFormat, float64(n)/float64(int64(bitUnit)<<(kibShift*(i+indexStep))), units[i])
}

const (
	nextUnitOffset = 2
	tabularFigures = "tnum"
)
