package main

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/locales"
)

//go:embed registry-snapshot.*
var androidMarket embed.FS

const (
	languageEnglish               = "en"
	devicePlugin                  = "gittrove"
	deviceMethod                  = "device"
	startupMethod                 = "startup"
	transferDB                    = "transfer.db"
	transferEvent                 = "transfer"
	mediaMethod                   = "media"
	notificationsMethod           = "notifications"
	eventBuffer                   = 128
	iconMarket                    = "store-2"
	iconDownloads                 = "download"
	iconLibrary                   = "grid"
	bytesPerKB                    = 1024
	pad                           = 16
	gap                           = 12
	smallGap                      = 6
	radius                        = 14
	touch                         = 48
	titleSize                     = 18
	bodySize                      = 14
	captionSize                   = 12
	logoSize                      = 48
	sep                           = "/"
	space                         = " "
	timeout                       = 45 * time.Second
	openTask            mt.Action = "open"
	confirmCancel       mt.Action = "confirm"
)

const barColorsMethod = "barColors"
const cobalt = "#004AC6"
const onCobalt = "#FFFFFF"

var (
	actionStyle = s.Of(s.MinHeight(touch), s.Radius(pill), scaledFont(bodySize))
	card        = s.Of(s.Padding(pad), s.Radius(radius), s.Gap(smallGap), s.Background(panel), s.Width(s.Fill))
	muted       = s.Of(scaledFont(captionSize), s.TextColor(secondary))
	heading     = s.Of(scaledFont(titleSize), s.FontWeight(s.Bold))
	line        = s.Of(s.Align(s.Center), s.Gap(gap), s.Width(s.Fill))
)

type deviceInfo struct {
	API       int
	ABIs      []string
	Directory string
}

type phone struct {
	quickPick                   map[*mygo.Window]func(project, *ui.Signal[bool])
	scrollTop                   [tabCount]func()
	firstChild                  [tabCount]*mygo.Window
	recentSearch                *ui.Signal[[]string]
	activeCount, permissionText *ui.Signal[string]
	pendingToasts               []ui.Toast
	libraryEdits                map[string]func(bool)
	transfers                   transferActions
	panes                       [tabCount]detailPane
	policy                      *ui.Signal[store.MobilePolicy]
	automatic                   bool

	shelf                           *ui.Signal[*libraryList]
	checking                        *ui.Signal[bool]
	libraryReady, libraryRefreshing *ui.Signal[bool]
	libraryGeneration               uint64
	cancelCheck                     context.CancelFunc
	checkGeneration                 uint64
	maintenance                     *time.Timer
	nextMaintenance                 time.Time
	foreground                      bool
	marketStarted                   bool

	installation                      *ui.Signal[installResult]
	app                               *app.App
	info                              deviceInfo
	controller                        *mt.Controller
	events                            chan func()
	savedMobile                       app.MobileSettings // Owned by the serial event loop.
	tabs                              *mygo.Tabs
	nav                               navMotion
	reveal                            map[*mygo.Window]func()
	top                               [tabCount]*mygo.Window
	ready, wifi, market, proxyEnabled *ui.Signal[bool]
	lang, appearance                  *ui.Signal[string]
	views                             map[*mygo.Window]*ui.Context
	history                           *ui.Signal[map[string][]downloader.Task]
	tasks                             *ui.Signal[[]*ui.Signal[transferRow]]
	catalog                           *ui.Signal[*marketList]
	cancelArtwork                     context.CancelFunc
	loading, marketRefreshing         *ui.Signal[bool]
	cancelMarket                      context.CancelFunc
	nextMarketPage                    func()
	pending                           []string
	reported                          map[string]int64
}

func (p *phone) tr(key string) string { return locales.T(p.lang.Get(), key) }

func (p *phone) post(fn func()) { p.events <- fn }

func (p *phone) failure(err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		mygo.RunOnMain(func() { p.actionError(p.failureMessage(err, labelUnavailable)) })
	}
}

func main() {
	mygo.App.SetLanguages(languageEnglish, languageChinese)
	p := &phone{nav: newNavMotion(), reveal: make(map[*mygo.Window]func()), policy: ui.NewSignal(store.MobilePolicy{}), shelf: ui.NewSignal(new(libraryList)), checking: ui.NewSignal(false),
		libraryReady: ui.NewSignal(false), libraryRefreshing: ui.NewSignal(false), marketRefreshing: ui.NewSignal(false),
		installation: ui.NewSignal(installResult{}),
		recentSearch: ui.NewSignalFunc([]string{}, nil),
		activeCount:  ui.NewSignal(emptyString), permissionText: ui.NewSignal(labelLoading),
		history:      ui.NewSignalFunc(map[string][]downloader.Task{}, nil),
		events:       make(chan func(), eventBuffer),
		reported:     make(map[string]int64),
		transfers:    make(transferActions),
		libraryEdits: make(map[string]func(bool)),
		ready:        ui.NewSignal(false), wifi: ui.NewSignal(false), proxyEnabled: ui.NewSignal(false), market: ui.NewSignal(true),
		views: make(map[*mygo.Window]*ui.Context), loading: ui.NewSignal(false),
		catalog: ui.NewSignal(new(marketList)),
		tasks:   ui.NewSignalFunc([]*ui.Signal[transferRow]{}, nil),
	}
	mygo.App.OnOpenShare(func(v mygo.IncomingShare) {
		text := v.Text
		if text == emptyString {
			text = v.URL
		}
		if p.ready.Get() {
			p.share(text)
		} else {
			p.pending = append(p.pending, text)
		}
	})
	mygo.App.WhenReady(func() {
		p.lang = ui.NewSignal(mygo.App.Locale())
		p.appearance = ui.NewSignal(themeSystem)
		p.watchInstall()
		mygo.Native(devicePlugin).On(opportunityEvent, func([]byte) {
			mygo.RunOnMain(func() {
				if p.ready.Get() {
					p.runAutomatic()
				}
			})
		})
		for _, event := range []string{installedMethod, updatesEvent} {
			mygo.Native(devicePlugin).On(event, func([]byte) {
				mygo.RunOnMain(func() {
					if p.ready.Get() {
						p.reloadLibrary()
					}
				})
			})
		}
		mygo.Native(devicePlugin).On(transferEvent, func(data []byte) {
			var e mt.Event
			if err := json.Unmarshal(data, &e); err != nil {
				p.failure(err)
				return
			}
			p.post(func() {
				if e.Action == openTask || e.Action == confirmCancel {
					mygo.RunOnMain(func() { p.notification(e) })
					return
				}
				if err := p.controller.Handle(e); err != nil {
					key := labelStartFailed
					if e.Action == mt.Pause {
						key = labelPauseFailed
					}
					mygo.RunOnMain(func() { p.actionError(p.tr(key)) })
				}
			})
		})
		mygo.App.OnDidBecomeActive(func() {
			p.foreground = true
			if view := p.activeView(); view != nil {
				for _, notice := range p.pendingToasts {
					view.AddToast(notice)
				}
				p.pendingToasts = nil
			}
			p.foregroundMaintenance()
		})
		mygo.App.OnDidResignActive(func() {
			p.foreground = false
			p.interruptCheck()
			if p.maintenance != nil {
				p.maintenance.Stop()
			}
			p.post(func() { p.controller.Background() })
		})
		var tabs []mygo.TabItem
		for i, body := range []func(){p.home, p.searchHome, p.library, p.downloads, p.settingsPage} {
			var w *mygo.Window
			w = mygo.NewWindow(mygo.WindowOptions{Hidden: true, Content: ui.View(func() {
				p.mobileTheme(w)
				p.glassWindow(i, w, false, func() {
					pane := &p.panes[i]
					pane.selection = ui.NewSignal((*panePage)(nil))
					size := ui.Current().Size()
					pane.wide = func() bool { return i != settingsTab && size.Get().Width >= twoPaneWidth }
					ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						scroll := ui.ScrollView().Style(flex, s.Height(s.Fill))
						p.scrollTop[i] = func() { scroll.ScrollTo(first, first, ui.Animation{Duration: iconFade}) }
						if i == homeTab {
							scroll = scroll.PullToRefresh(p.marketRefreshing, func() {
								if p.ready.Get() && p.market.Get() && !p.loading.Get() {
									p.loadMarket(app.MarketRefresh)
								} else {
									p.marketRefreshing.Set(false)
								}
							})
						}
						if i == libraryTab {
							scroll = scroll.PullToRefresh(p.libraryRefreshing, func() { p.checkLibrary(first, true, nil) })
						}
						scroll.Children(func() {
							size, safe := scroll.Size(), ui.Current().SafeArea()
							list := ui.Column().Style(s.PaddingX(pad), s.PaddingTop(smallGap), s.PaddingBottom(navReserve), s.MaxWidth(pageMax), s.Width(s.Fill), s.AlignSelf(s.Center), s.Gap(gap), s.MinHeight(func() float32 { return size.Get().Height - safe.Get().Bottom }))
							if i == homeTab {
								watchPageEnd(scroll, list, func() {
									if p.nextMarketPage != nil && !p.loading.Get() {
										p.nextMarketPage()
									}
								})
							}
							list.Children(func() {
								ui.Show(p.ready.Get, func() {
									ui.For(func() []string { return []string{p.lang.Get()} }, func(k string) string { return k }, func(string) { body() })
								}, func() { delayedLoading(loadingRow) })
							})
						})
						ui.Show(pane.wide, func() {
							ui.Row().Style(s.Width(hairline), s.Height(s.Fill), s.Background(rule))
							ui.Column().Style(flex, s.Height(s.Fill)).Children(func() {
								ui.DynamicOn(pane.selection.Get, func(selected *panePage) {
									if selected != nil {
										ctx, cancel := context.WithCancel(context.Background())
										ui.OnCleanup(cancel)
										ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), sectionEntrance(pad)).Children(func() {
											ui.Row().Style(line, s.PaddingX(pad), s.PaddingTop(smallGap)).Children(func() {
												ui.Text(selected.title).Style(heading, flex, s.SingleLine(true))
												p.tool(closeIcon, labelClose, func() { p.leaveInstall(); pane.selection.Set(nil) })
											})
											ui.Column().Style(fillRemaining).Children(func() { selected.body(ctx, pane.window) })
										})
									} else {
										ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(gap)).Children(func() {
											ui.Icon(tabGlyph(i)).Style(s.Width(logoSize), s.Height(logoSize), s.TextColor(blue))
											ui.Text(func() string { return p.tr(labelChooseDetail) }).Style(muted)
										})
									}
								})
							})
						})
					})
				})
			})})
			p.panes[i].window = w
			p.top[i] = w
			tabs = append(tabs, mygo.TabItem{Window: w})
		}
		var err error
		p.tabs, err = mygo.NewTabs(tabs...)
		if err != nil {
			log.Fatal(err)
		}
		p.tabs.OnSelect(p.tabChanged)
		mygo.Theme.OnUpdated(p.tintTabs)
		go func() { p.failure(p.run(context.Background())) }()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

var toastMotion = s.Of(s.Enter(s.Translate(first, gap), s.Opacity(first)), s.Exit(s.Translate(first, smallGap), s.Opacity(first)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pageFade, Ease: ui.EaseOut}, ExitDuration: iconFade, ExitEase: ui.EaseIn}))

func (p *phone) mobileTheme(w *mygo.Window) {
	c := ui.Current()
	p.views[w] = c
	ui.OnCleanup(func() { delete(p.views, w) })
	p.mountQuickPick(w)
	safe := c.SafeArea()
	ui.ToastViewportBase(func(v ui.Element) {
		// Toast layers cover the full surface, including the keyboard inset.
		v.Style(s.Position(s.Absolute), s.Bottom(func() float32 {
			bottom := safe.Get().Bottom
			if bottom <= navReserve {
				return bottom + toastBottom
			}
			return bottom + gap
		}), s.Left(pad), s.Right(pad), s.Align(s.Center), s.Gap(apkGapSM))
	}, func(t ui.ToastParts) {
		t.Root.Style(toastMotion, s.Width(s.Fill), s.MaxWidth(pageMax), s.Padding(pad), s.Radius(radius), s.Background(ink)).Children(func() {
			ui.Text(t.Title).Style(s.Width(s.Fill), scaledFont(bodySize), s.LineHeight(apkLabelLine), s.TextColor(canvas))
		})
	})
	ui.Effect(func() {
		pref := c.Preferences()
		light := ui.LightTheme().WithPreferences(pref).WithAccent(s.Hex(cobalt))
		dark := ui.DarkTheme().WithPreferences(pref).WithAccent(s.Hex(blueDark))
		// Android also uses the window fill to tint native toolbars during navigation.
		light.Background, dark.Background = s.Hex(canvasLight), s.Hex(canvasDark)
		// The outgoing screen loses focus at the start of a push. Keep its
		// accent until it slides away, without changing actual disabled states.
		light.InactiveAccent, dark.InactiveAccent = s.Color{}, s.Color{}
		// Android can deliver its initial configuration after the saved
		// override. Only the system option follows subsequent OS changes.
		switch p.appearance.Get() {
		case themeLight:
			c.SetTheme(light)
		case themeDark:
			c.SetTheme(dark)
		default:
			c.SetThemes(light, dark)
		}
	})
}

func page(body func()) {
	pageLayout(func(_, _ ui.Element) { body() })
}

func pageLayout(body func(scroll, list ui.Element)) {
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
	scroll.Children(func() {
		list := ui.Column().Style(s.Padding(pad), s.PaddingBottom(navReserve), s.Gap(gap), s.Width(s.Fill), s.MaxWidth(pageMax), s.AlignSelf(s.Center))
		list.Children(func() { body(scroll, list) })
	})
}

func (p *phone) pushList(title string, build func(context.Context, ui.Element, ui.Element)) {
	p.pushWindow(title, func(ctx context.Context, _ *mygo.Window) {
		pageLayout(func(scroll, list ui.Element) {
			size, safe := scroll.Size(), ui.Current().SafeArea()
			list.Style(s.MinHeight(func() float32 { return size.Get().Height - safe.Get().Bottom }))
			build(ctx, scroll, list)
		})
	})
}

func (p *phone) activeView() *ui.Context {
	if p.tabs == nil || !p.foreground {
		return nil
	}
	return p.views[p.top[p.tabs.Selected()]]
}

// A command may finish after its original window has closed.
func (p *phone) actionError(text string) { p.actionToast(text, text) }

func (p *phone) actionToast(id, text string) {
	p.queueToast(ui.Toast{ID: id, Title: text, Type: fieldError, Timeout: iconToastTime})
}

func (p *phone) queueToast(notice ui.Toast) {
	if view := p.activeView(); view != nil {
		view.AddToast(notice)
	} else if !slices.ContainsFunc(p.pendingToasts, func(t ui.Toast) bool { return t.ID == notice.ID }) {
		p.pendingToasts = append(p.pendingToasts, notice)
	}
}

// Dismiss only this action's previous error when the user retries it.
func (p *phone) clearActionError(id string) {
	if id != emptyString {
		p.pendingToasts = slices.DeleteFunc(p.pendingToasts, func(t ui.Toast) bool { return t.ID == id })
		for _, view := range p.views {
			view.CloseToast(id)
		}
	}
}

func (p *phone) actionFeedback(id string) *iconFeedback {
	f := newIconFeedback()
	f.report = func(text string) { p.actionToast(id, text) }
	return f
}

const twoPaneWidth = 840
const pageMax = 720

type panePage struct {
	title string
	body  func(context.Context, *mygo.Window)
}
type detailPane struct {
	window    *mygo.Window
	selection *ui.Signal[*panePage]
	wide      func() bool
}

func (p *phone) inspect(title string, build func(context.Context, *mygo.Window)) {
	if !p.inspectPane(title, func(ctx context.Context, w *mygo.Window) { page(func() { build(ctx, w) }) }) {
		p.push(title, build)
	}
}

func (p *phone) inspectPane(title string, build func(context.Context, *mygo.Window)) bool {
	i := p.tabs.Selected()
	pane := &p.panes[i]
	if p.top[i] == pane.window && pane.wide != nil && pane.wide() {
		p.leaveInstall()
		pane.selection.Set(&panePage{title, build})
		return true
	}
	return false
}

func (p *phone) closeDetail(w *mygo.Window) {
	for _, pane := range p.panes {
		if pane.window == w {
			pane.selection.Set(nil)
			return
		}
	}
	w.Pop()
}

func (p *phone) push(title string, build func(context.Context, *mygo.Window)) {
	p.pushWindow(title, func(ctx context.Context, w *mygo.Window) { page(func() { build(ctx, w) }) })
}

func (p *phone) pushWindow(title string, build func(context.Context, *mygo.Window)) {
	i := p.tabs.Selected()
	p.leaveInstall()
	parent := p.top[i]
	ctx, cancel := context.WithCancel(context.Background())
	var child *mygo.Window
	child = mygo.NewWindow(mygo.WindowOptions{Title: title, Hidden: true, Content: ui.View(func() { p.mobileTheme(child); p.glassWindow(i, child, true, func() { build(ctx, child) }) })})
	// NewWindow substitutes the app name for an empty title. Search and app details draw their own headers.
	if title == emptyString {
		child.SetTitle(emptyString)
	}
	child.OnClosed(func() {
		p.leaveInstall()
		cancel()
		// Android reports a multi-pop from the bottom of the removed stack.
		if p.firstChild[i] == child {
			p.firstChild[i] = nil
			p.top[i] = p.panes[i].window
		} else if p.top[i] == child {
			p.top[i] = parent
		} else {
			return
		}
		if resume := p.reveal[p.top[i]]; resume != nil && p.nav.target.Peek() == i {
			resume()
		}
	})
	if parent == p.panes[i].window {
		p.firstChild[i] = child
	}
	p.top[i] = child
	parent.Push(child)
}

func (p *phone) configure() {
	a := p.app
	apply := func(n *network.Service) {
		pref := a.Preferences()
		a.Network.ApplyProxyTo(n)
		n.SetMappingEnabled(pref.Mapping)
		n.SetAssetOrder(pref.AssetOrder)
	}
	p.controller.Configure(func(ctx context.Context, db *store.Store, handle, epoch int64) (*network.Service, error) {
		n, err := network.NewBound(ctx, db, handle, epoch)
		if err == nil {
			n.ShareBudget(a.Network)
			apply(n)
		}
		return n, err
	}, apply)
}

func (p *phone) run(ctx context.Context) error {
	var startup mt.Startup
	native := mygo.Native(devicePlugin)
	if err := native.Call(ctx, deviceMethod, nil, &p.info); err != nil {
		return err
	}
	if err := native.Call(ctx, startupMethod, nil, &startup); err != nil {
		return err
	}
	a, err := app.OpenMobile(ctx, p.info.Directory, transferDB)
	if err != nil {
		return err
	}
	p.app = a
	if err = a.RestoreMobileProxy(ctx, vaultCall); err != nil {
		return err
	}
	a.EnableMobileAccount(ctx, vaultCall)
	policy, err := a.Store.MobilePolicy(ctx)
	if err != nil {
		return err
	}
	a.SetMarketSeed(androidMarket)
	var wifi bool
	if err = a.Store.Get(ctx, app.MobileWiFiKey, &wifi); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	p.savedMobile = app.MobileSettings{WiFi: wifi, Policy: policy, Fallback: a.Network.FallbackEnabled()}
	startup.WiFiOnly = wifi
	startup.MaxActive = a.Preferences().MaxActive
	p.controller, err = mt.Open(ctx, a.Store, a.Downloads, p.info.Directory, startup, mediaCall, p.send, p.post, p.update)
	if err != nil {
		return err
	}
	p.configure()
	if err = p.send(mt.Event{Action: mt.Ready}); err != nil {
		return err
	}
	pref := a.Preferences()
	history, err := a.Downloads.SavedMedia(ctx)
	p.failure(err)
	mygo.RunOnMain(func() {
		p.history.Set(history)
		p.wifi.Set(wifi)
		p.proxyEnabled.Set(a.Network.ProxyEnabled())
		p.setPolicy(policy)
		p.applySettings(pref)
		p.ready.Set(true)
		p.reloadLibrary()
		p.foregroundMaintenance()
		for _, text := range p.pending {
			p.share(text)
		}
		p.pending = nil
	})
	for fn := range p.events {
		fn()
	}
	return nil
}

func button[V ui.StringValue](label V) ui.Element {
	return ui.Button(label).Style(actionStyle, pillPress)
}

func primary[V ui.StringValue](label V) ui.Element {
	return ui.PrimaryButton(label).Style(actionStyle, pillPress, s.Background(blue), s.TextColor(onBlue))
}
