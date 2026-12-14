// Package ui presents the shared application services in MyGo native UI.
package ui

import (
	"context"
	"errors"
	"net/url"
	"path"
	"sync"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// Run owns the window and waits for background workers before returning.
func Run(a *app.App) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var workers sync.WaitGroup
	var win *mygo.Window
	controls := &windowControls{}
	mygo.Updater.SetHTTPClient(a.UpdateClient())
	defer mygo.Updater.SetHTTPClient(nil)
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
		opts.Content = ui.View(func() { view(ctx, a, &win, &workers, controls, initialChecks) })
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
	a.RecordEvent(eventShutdown, err)
	return err
}

func view(ctx context.Context, a *app.App, win **mygo.Window, workers *sync.WaitGroup, controls *windowControls, initialChecks []network.Check) {
	c := ui.Current()
	light, dark := themes()
	c.SetThemes(light, dark)
	prefs := ui.NewSignal(a.Preferences())
	language := ui.NewSignal(prefs.Peek().Language)
	input := ui.NewSignal(emptyString)
	busy := ui.NewSignal(false)
	status := ui.NewSignal(keyReady)
	var v desktopShell
	release := ui.NewSignalFunc(github.Release{}, nil)
	tasks := ui.NewSignalFunc(a.Downloads.Tasks(), nil)
	page := ui.NewSignal(pageOverview)
	hosts := ui.NewSignalFunc(a.Hosts.Snapshot(), nil)
	observations := ui.NewSignalFunc(a.Network.LatencyObservations(), nil)
	checks := ui.NewSignalFunc(initialChecks, nil)
	checking := ui.NewSignal(false)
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
	background := func(fn func()) { workers.Add(1); go func() { defer workers.Done(); fn() }() }
	// Publish actual request observations without rebuilding unchanged pages.
	background(func() {
		ticker := time.NewTicker(250 * time.Millisecond)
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
					if len(v.rates) > 0 {
						v.refreshTasks(true)
					}
					clock.Set(tick)
				})
				if tick.Sub(lastNetwork) >= 4*time.Second {
					lastNetwork = tick
					if err := a.Network.CheckLocalNetwork(ctx); err != nil {
						a.RecordEvent(eventNetworkChange, err)
					}
				}
				picks := a.Network.LocalChoices()
				items := a.Network.RelayStatuses()
				snapshot := a.Hosts.Snapshot()
				post(func() {
					if picks != nil || v.localIPs.Peek() != nil {
						v.applyLocalChoices(picks)
					}
					relays.Set(items)
					if !hosts.Peek().ConfirmedAt.Equal(snapshot.ConfirmedAt) {
						hosts.Set(snapshot)
					}
				})
			case <-ticker.C:
				items := a.Network.Observations()
				if len(items) > 0 && !items[len(items)-1].At.Equal(last) {
					last = items[len(items)-1].At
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
		prepare := a.Downloads.PrepareQueued
		if restart {
			prepare = a.Downloads.PrepareRestartQueued
		}
		run := prepare(ctx, id, func(downloader.Task) { post(func() { v.refreshTasks(false) }) })
		v.work(func() {
			err := run()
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
	downloadBatch := func(items []downloader.Selection) {
		v.work(func() {
			dir, err := downloadDirectory(a.Preferences().Directory)
			if err != nil {
				report(err)
				return
			}
			added, err := a.Downloads.EnqueueSelection(ctx, dir, items)
			post(func() {
				v.refreshTasks(false)
				if len(added) != 0 || err == nil {
					v.showDownloads()
				}
				for _, task := range added {
					startTask(task.ID)
				}
				if err != nil {
					v.alert(errorText(language.Get(), err, false))
				} else if len(added) < len(items) {
					v.notice(keyAlreadyQueued)
				}
			})
		})
	}
	download := func(resource downloader.Resource, name string) {
		downloadBatch([]downloader.Selection{{Resource: resource, Name: name}})
	}
	query := func(force bool) {
		if !v.beginQuery() {
			return
		}
		text := input.Peek()
		v.work(func() {
			q, err := github.Parse(text)
			if err != nil {
				post(func() { busy.Set(false) })
				report(err)
				return
			}
			if a.MappingDue() {
				a.Wake()
			}
			if q.AssetURL != emptyString {
				post(func() {
					busy.Set(false)
					status.Set(keyReady)
					assetURL, err := url.Parse(q.AssetURL)
					if err != nil {
						report(err)
						return
					}
					download(downloader.Resource{URL: q.AssetURL, Size: -1}, path.Base(assetURL.Path))
				})
				return
			}
			r, err := a.Query(ctx, q, force)
			a.RecordEvent(eventReleaseQuery, err)
			if err != nil {
				post(func() { busy.Set(false) })
				report(err)
				return
			}
			post(func() { release.Set(r); busy.Set(false); status.Set(keyReady); hosts.Set(a.Hosts.Snapshot()) })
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
		language: language, page: page, input: input, busy: busy, status: status,
		release: release, tasks: tasks, light: light, dark: dark,
		query: func() { query(false) }, requery: func() { query(true) }, download: download, refresh: refresh, resume: startTask,
		downloadBatch: downloadBatch, restartDownload: func(id string) { launch(id, true) },
		clock: clock, hosts: hosts, observations: observations, checks: checks, checking: checking, mapping: mapping, check: v.runChecks,

		fallback: fallback, setFallback: func(enabled bool) {
			status.Set(keySaving)
			busy.Set(true)
			v.work(func() {
				err := a.SetFallback(ctx, enabled)
				post(func() {
					busy.Set(false)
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
		pause:  func(id string) { v.work(func() { report(a.Downloads.Stop(id)) }) },
		cancel: func(id string) { v.work(func() { report(a.Downloads.Cancel(ctx, id)) }) },
	}
	v.setMapping = func(enabled bool) { p := prefs.Peek(); p.Mapping = enabled; v.savePreferences(p) }
	v.render()
	if traySupported {
		controls.panelView = func() { v.trayControls(controls.show, mygo.App.Quit) }
		v.window.After(trayPollInterval, v.pollTray)
	}
	v.startSoftwareUpdates()
	for _, task := range a.Downloads.StartupTasks() {
		startTask(task.ID)
	}
	background(func() { a.RunMaintenance(ctx, report) })
	background(v.observeLibrary)
}
