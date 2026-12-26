// Package ui presents the shared application services in MyGo native UI.
package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"sync"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func restoreWorkspace(p app.Preferences, categories []store.Category) app.Workspace {
	w := app.Workspace{Page: pageLibrary, Order: keyByAdded, Category: allCategories}
	if !p.RestoreWorkspace {
		return w
	}
	saved := p.Workspace
	switch saved.Page {
	case pageMarket:
		if p.Recommendations {
			w.Page = pageMarket
		}
	case pageLibrary, pageDownloads, pageSettings, pageDiagnostics, pageRelease:
		w.Page = saved.Page
	}
	switch saved.Order {
	case keyByAdded, keyByRelease, keyByName, keyByStars, keyByCustom:
		w.Order = saved.Order
	}
	switch saved.Category {
	case allCategories, updatedApps, subscribedApps, uncategorizedID:
		w.Category = saved.Category
	}
	for _, c := range categories {
		if c.ID == saved.Category {
			w.Category = c.ID
			break
		}
	}
	return w
}

// Run owns the window and waits for background workers before returning.
func Run(a *app.App) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Network.MaintainDNS(time.Now())
	var workers sync.WaitGroup
	var win *mygo.Window
	controls := &windowControls{}
	updater.SetHTTPClient(a.UpdateClient())
	defer updater.SetHTTPClient(nil)
	mygo.App.SetLanguages(languageChinese, languageEnglish)
	// A second launch can arrive before the first frame is ready to focus.
	ready, showOnReady := false, false
	mygo.App.OnSecondInstance(func([]string, string) {
		if !ready {
			showOnReady = true
			return
		}
		controls.show()
	})
	a.RecordEvent(keyStartup, nil)
	initialChecks, loadErr := a.LastChecks(ctx)
	if loadErr != nil {
		a.RecordEvent(eventLoadDiagnostics, loadErr)
	}
	prefs := a.Preferences()
	var categories []store.Category
	if prefs.RestoreWorkspace && prefs.Workspace.Category > uncategorizedID {
		var err error
		categories, err = a.Library.Categories(ctx)
		if err != nil {
			a.RecordEvent(keyCategoryFailed, err)
		}
	}
	workspace := restoreWorkspace(prefs, categories)
	mygo.App.WhenReady(func() {
		p := a.Preferences()
		mygo.App.SetLocale(p.Language)
		// The tray belongs to the app, independently of how the window closes.
		if traySupported {
			if err := controls.ensureTray(); err != nil {
				a.RecordEvent(eventTraySetup, err)
			}
		}
		controls.applyTrayPreferences(p)
		opts := mainWindowOptions(p.Language, mygo.App.WasOpenedAtLogin(), controls.canHideToTray())
		fitMainWindow(&opts, mygo.Screen.PrimaryDisplay().WorkArea)
		opts.Content = ui.View(func() { view(ctx, a, &win, &workers, controls, initialChecks, &workspace) })
		win = mygo.NewWindow(opts)
		controls.bind(win, a.Downloads.HasWork)
		win.OnReadyToShow(func() {
			ready = true
			if showOnReady {
				controls.show()
			}
		})
		win.OnClosed(cancel)
	})
	err := mygo.App.Run()
	cancel()
	workers.Wait()
	if p := a.Preferences(); err == nil && p.RestoreWorkspace && p.Workspace != workspace {
		p.Workspace = workspace
		saveCtx, stop := context.WithTimeout(context.Background(), desktopSeconds2*time.Second)
		err = a.Save(saveCtx, p)
		stop()
	}
	a.RecordEvent(eventShutdown, err)
	return err
}

func view(ctx context.Context, a *app.App, win **mygo.Window, workers *sync.WaitGroup, controls *windowControls, initialChecks []network.Check, workspace *app.Workspace) {
	c := ui.Current()
	light, dark := themes()
	c.SetThemes(light, dark)
	prefs := ui.NewSignalFunc(a.Preferences(), nil)
	ui.Watch(func() string { return prefs.Get().Theme }, func(mode, _ string) {
		switch mode {
		case keyThemeLight:
			mygo.Theme.SetSource(mygo.ThemeLight)
		case keyThemeDark:
			mygo.Theme.SetSource(mygo.ThemeDark)
		default:
			mygo.Theme.SetSource(mygo.ThemeSystem)
		}
	})
	language := ui.NewSignal(prefs.Peek().Language)
	input := ui.NewSignal(emptyString)
	busy := ui.NewSignal(false)
	status := ui.NewSignal(keyReady)
	var v desktopShell
	release := ui.NewSignalFunc(github.Release{}, nil)
	tasks := ui.NewSignalFunc(a.Downloads.Tasks(), nil)
	page := ui.NewSignal(workspace.Page)
	hosts := ui.NewSignalFunc(a.Hosts.Snapshot(), nil)
	observations := ui.NewSignalFunc(a.Network.LatencyObservations(), nil)
	checks := ui.NewSignalFunc(initialChecks, nil)
	checking := ui.NewSignal(false)
	proxy, unavailable := a.ProxySettings()
	mapping := ui.NewSignal(a.Network.MappingEnabled())
	fallback := ui.NewSignal(a.Network.FallbackEnabled())
	relays := ui.NewSignalFunc(a.Network.RelayStatuses(), nil)
	probing := ui.NewSignal(emptyString)
	clock := ui.NewSignal(time.Now())
	post := func(fn func()) {
		c.Post(func() {
			if ctx.Err() == nil {
				fn()
			}
		})
	}
	background := func(fn func()) { workers.Add(singleWorker); go func() { defer workers.Done(); fn() }() }
	// Publish actual request observations without rebuilding unchanged pages.
	background(func() {
		ticker := time.NewTicker(delayMillis250 * time.Millisecond)
		defer ticker.Stop()
		seconds := time.NewTicker(time.Second)
		defer seconds.Stop()
		var last, lastNetwork time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case tick := <-seconds.C:
				post(func() {
					if len(v.rates) > emptyCount {
						v.refreshTasks(true)
					}
					clock.Set(tick)
				})
				if tick.Sub(lastNetwork) >= desktopSeconds4*time.Second {
					lastNetwork = tick
					if err := a.Network.CheckLocalNetwork(ctx); err != nil {
						a.RecordEvent(eventNetworkChange, err)
					}
				}
				a.Network.MaintainDNS(tick)
				picks := a.Network.LocalChoices()
				items := a.Network.RelayStatuses()
				snapshot := a.Hosts.Snapshot()
				post(func() {
					if picks != nil || v.localIPs.Peek() != nil {
						v.applyLocalChoices(picks)
					}
					v.refreshLocalIfDue(tick)
					relays.Set(items)
					if !hosts.Peek().ConfirmedAt.Equal(snapshot.ConfirmedAt) {
						hosts.Set(snapshot)
					}
				})
			case <-ticker.C:
				items := a.Network.Observations()
				if len(items) > emptyCount && !items[len(items)-lastIndexOffset].At.Equal(last) {
					last = items[len(items)-lastIndexOffset].At
					samples := a.Network.LatencyObservations()
					post(func() { observations.Set(samples) })
				}
			}
		}
	})
	report := func(err error) {
		post(func() {
			if err != nil {
				v.alert(errorText(language.Get(), err, false))
			}
			v.refreshTasks(false)
			hosts.Set(a.Hosts.Snapshot())
		})
	}
	launch := func(id string, restart bool) {
		if !v.claimLaunch(id) {
			return
		}
		prepare := a.Downloads.PrepareQueued
		if restart {
			prepare = a.Downloads.PrepareRestartQueued
		}
		run := prepare(ctx, id, func(downloader.Task) { post(func() { v.refreshTasks(false) }) })
		v.work(func() {
			err := run()
			post(func() { v.launching.Delete(id) })
			a.RecordEvent(keyDownload, err)
			if errors.Is(err, context.Canceled) {
				err = nil
			}
			if err == nil {
				err = a.FinishDownload(ctx, id)
			}
			report(err)
		})
	}
	startTask := func(id string) { launch(id, false) }
	downloadBatch := func(items []downloader.Selection) { v.enqueueDownloads(items, v.navigation, v.cardView) }
	download := func(resource downloader.Resource, name string) {
		downloadBatch([]downloader.Selection{{Resource: resource, Name: name}})
	}
	query := func(text string, force bool) {
		if !v.beginQuery() {
			return
		}
		original := input.Peek()
		origin := v.navigation
		v.work(func() {
			q, err := github.Parse(text)
			if err != nil {
				post(func() { v.querying.Set(false); v.alert(v.tr(keyInvalidRepo)()) })
				return
			}
			if a.MappingDue() {
				a.Wake()
			}
			if q.AssetURL != emptyString {
				post(func() {
					v.querying.Set(false)
					assetURL, err := url.Parse(q.AssetURL)
					if err != nil {
						report(err)
						return
					}
					v.enqueueDownloads([]downloader.Selection{{Resource: downloader.Resource{URL: q.AssetURL, Size: unknownSize}, Name: path.Base(assetURL.Path)}}, origin, nil)
				})
				return
			}
			a.Network.MaintainDNS(time.Now())
			r, err := a.Query(ctx, q, force)
			a.RecordEvent(eventReleaseQuery, err)
			if err != nil {
				post(func() {
					v.querying.Set(false)
					target := q.Owner + pathSlash + q.Repo
					if q.Tag != emptyString {
						target += atSign + q.Tag
					}
					message := v.projectQuotaMessage(false, err)
					if message == emptyString {
						message = errorText(language.Get(), err, false)
					}
					v.alert(fmt.Sprintf(v.tr(keyQueryFailedFor)(), target, message))
				})
				return
			}
			post(func() {
				v.acceptQuery(original, text, r)
				v.querying.Set(false)
				hosts.Set(a.Hosts.Snapshot())
			})
		})
	}
	refresh := func(done func(string)) {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		status.Set(keyRefreshing)

		v.work(func() {
			err := a.Hosts.Refresh(ctx)
			a.RecordEvent(eventRefreshMapping, err)
			post(func() { busy.Set(false) })
			report(err)
			if err == nil {
				post(func() { done(keyMappingOk) })
			}
		})
	}
	v = desktopShell{controls: controls, app: a, ctx: ctx, win: win, post: post, background: background, report: report, prefs: prefs,
		workspace: workspace, language: language, page: page, input: input, busy: busy, status: status,
		release: release, tasks: tasks, light: light, dark: dark,
		query: func(text string) { query(text, false) }, requery: func() { query(input.Peek(), true) }, download: download, refresh: refresh, resume: startTask,
		downloadBatch: downloadBatch, restartDownload: func(id string) { launch(id, true) },
		clock: clock, hosts: hosts, observations: observations, checks: checks, checking: checking, mapping: mapping, proxy: ui.NewSignal(proxy), proxyUnavailable: ui.NewSignal(unavailable), check: v.runChecks,

		fallback: fallback, setFallback: func(enabled bool) {
			v.fallbackBusy.Set(true)
			v.work(func() {
				err := a.SetFallback(ctx, enabled)
				post(func() {
					v.fallbackBusy.Set(false)
					if err != nil {
						fallback.Set(!enabled)
					}
				})
				report(err)
			})
		},
		openPolicy: func(url string) { v.work(func() { report(mygo.Shell.OpenExternal(url)) }) },
		relays:     relays, probing: probing, probeRelay: func(id string) {
			probing.Set(id)
			v.work(func() {
				err := a.Network.ProbeRelay(ctx, id)
				items := a.Network.RelayStatuses()
				post(func() { relays.Set(items); probing.Set(emptyString) })
				report(err)
			})
		},
		pause: func(id string) { v.stopTask(id, func() error { return a.Downloads.Stop(id) }) },
		cancel: func(id string) {

			for _, t := range v.tasks.Peek() {
				if t.ID != id {
					continue
				}
				v.stopTask(id, func() error { return a.Downloads.CancelSnapshot(ctx, t) })
				return
			}
		},
	}
	v.setMapping = func(enabled bool) { p := prefs.Peek(); p.Mapping = enabled; v.savePreferences(p) }
	v.render()
	if traySupported {
		controls.panelView = func() { v.trayControls(controls.show, mygo.App.Quit) }
		v.watchTray()
	}
	v.startSoftwareUpdates()
	for _, task := range a.Downloads.StartupTasks() {
		startTask(task.ID)
	}
	v.subscriptions = app.SubscriptionRunner{Directory: downloadDirectory, Notify: func(result app.SubscriptionResult) {
		post(func() {
			if ctx.Err() != nil {
				return
			}
			if !result.Historical {
				v.subscriptionNotice.Set(&result)
			}
			if len(result.Tasks) > emptyCount {
				v.refreshTasks(false)
				for _, id := range result.Tasks {
					startTask(id)
				}
				v.window.AddToast(ui.Toast{Title: fmt.Sprintf(v.tr(keyAddedTasks)(), len(result.Tasks)), Action: v.tr(keyViewTask)(), OnAction: v.showDownloads})
			}
			if len(result.Tasks) == emptyCount && len(result.Unconfirmed()) > emptyCount {
				v.window.AddToast(ui.Toast{Title: v.tr(keySubConflict)(), Action: v.tr(subTab)(), OnAction: func() { v.page.Set(pageLibrary); v.inspecting.Set(appInspection{id: result.EntryID, tab: subTab}) }})
			}
		})
	}}
	background(func() { a.RunMaintenance(ctx, report, v.subscriptions) })
	background(v.observeLibrary)
}

const (
	desktopSeconds2  = 2
	desktopSeconds4  = 4
	desktopSeconds10 = 10
	singleWorker     = 1
)

func (v *desktopShell) enqueueDownloads(items []downloader.Selection, origin uint64, view *app.CatalogView) {
	v.work(func() {
		dir, err := downloadDirectory(v.app.Preferences().Directory)
		if err != nil {
			v.report(err)
			return
		}
		v.app.Network.MaintainDNS(time.Now())
		result, err := v.app.EnqueueRelease(v.ctx, dir, items, view)
		added := result.Added
		v.post(func() {
			v.refreshTasks(false)
			if v.navigation != origin && len(added) > emptyCount && err == nil && result.Skipped == emptyCount {
				v.window.AddToast(ui.Toast{Title: fmt.Sprintf(v.tr(keyAddedTasks)(), len(added)), Action: v.tr(keyViewTask)(), OnAction: v.showDownloads})
			}
			for _, task := range added {
				v.resume(task.ID)
			}
			if len(items) > singleItem && (err != nil || result.Skipped > emptyCount) {
				toast := ui.Toast{ID: keyQueueReport, Title: fmt.Sprintf(v.tr(keyQueueReport)(), len(added), result.Skipped, len(result.Failed)), Timeout: desktopSeconds10 * time.Second}
				if err != nil {
					toast.Title += lineBreak + errorText(v.language.Get(), err, false)
					toast.Type = fieldError
					toast.Action = v.tr(keyRetryFailedItems)()
					toast.OnAction = func() { v.enqueueDownloads(result.Failed, v.navigation, view) }
				}
				v.window.AddToast(toast)
			} else if err != nil {
				v.alert(errorText(v.language.Get(), err, false))
			} else if len(added) < len(items) {
				v.notice(keyAlreadyQueued)
			}
		})
	})
}
