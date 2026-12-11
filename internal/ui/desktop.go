// Package ui presents the shared application services in MyGo native UI.
package ui

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

// Run owns the window and waits for background workers before returning.
func Run(a *app.App) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var workers sync.WaitGroup
	var win *mygo.Window
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: locales.T("zh-Hans", "title"), Width: 1180, Height: 840, MinWidth: 820, MinHeight: 600, TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 36, Content: ui.View(func() { view(ctx, a, &win, &workers) })})
		win.OnClosed(cancel)
	})
	err := mygo.App.Run()
	cancel()
	workers.Wait()
	return err
}

func view(ctx context.Context, a *app.App, win **mygo.Window, workers *sync.WaitGroup) {
	c := ui.Current()
	light, dark := themes()
	c.SetThemes(light, dark)
	language := ui.NewSignal("zh-Hans")
	input := ui.NewSignal("")
	busy := ui.NewSignal(false)
	status := ui.NewSignal("ready")
	detail := ui.NewSignal("")
	release := ui.NewSignalFunc(github.Release{}, nil)
	tasks := ui.NewSignalFunc(a.Downloads.Tasks(), nil)
	page := ui.NewSignal(pageOverview)
	hosts := ui.NewSignalFunc(a.Hosts.Snapshot(), nil)
	observations := ui.NewSignalFunc(a.Network.Observations(), nil)
	checks := ui.NewSignalFunc([]network.Check{}, nil)
	checking := ui.NewSignal(false)
	mapping := ui.NewSignal(a.Network.MappingEnabled())
	fallback := ui.NewSignal(a.Network.FallbackEnabled())
	relays := ui.NewSignalFunc(a.Network.RelayStatuses(), nil)
	probing := ui.NewSignal("")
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
		var last, lastClock time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case tick := <-ticker.C:
				if tick.Sub(lastClock) >= time.Second {
					lastClock = tick
					items := a.Network.RelayStatuses()
					post(func() { clock.Set(tick); relays.Set(items) })
				}
				items := a.Network.Observations()
				if len(items) > 0 && !items[len(items)-1].At.Equal(last) {
					last = items[len(items)-1].At
					post(func() { observations.Set(items) })
				}
			}
		}
	})
	report := func(err error) {
		post(func() {
			if err != nil {
				status.Set("error")
				detail.Set(err.Error())
			} else {
				status.Set("ready")
				detail.Set("")
			}
			tasks.Set(a.Downloads.Tasks())
			hosts.Set(a.Hosts.Snapshot())
		})
	}
	startTask := func(id string) {
		background(func() {
			report(a.Downloads.Run(ctx, id, func(t downloader.Task) {
				post(func() {
					current := a.Downloads.Tasks()
					for i := range current {
						if current[i].ID == t.ID {
							current[i] = t
						}
					}
					tasks.Set(current)
				})
			}))
		})
	}
	download := func(resource downloader.Resource, name string) {
		lang := language.Peek()
		background(func() {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: *win, Title: locales.T(lang, "save"), DefaultPath: filepath.Base(name)})
			if err != nil {
				report(err)
				return
			}
			if path == "" {
				return
			}
			task, err := a.Downloads.Enqueue(ctx, resource, path)
			if err != nil {
				report(err)
				return
			}
			post(func() { tasks.Set(a.Downloads.Tasks()); page.Set(pageDownloads) })
			startTask(task.ID)
		})
	}
	query := func() {
		if busy.Peek() {
			return
		}
		text := input.Peek()
		busy.Set(true)
		status.Set("working")
		detail.Set("")
		background(func() {
			q, err := github.Parse(text)
			if err != nil {
				post(func() { busy.Set(false) })
				report(err)
				return
			}
			if time.Since(a.Hosts.Snapshot().ConfirmedAt) > 30*time.Minute {
				if err := a.Hosts.Refresh(ctx); err != nil {
					post(func() { detail.Set(err.Error()) })
				}
			}
			if q.AssetURL != "" {
				post(func() {
					busy.Set(false)
					status.Set("ready")
					download(downloader.Resource{URL: q.AssetURL, Size: -1}, "download")
				})
				return
			}
			r, err := a.GitHub.Fetch(ctx, q)
			if err != nil {
				post(func() { busy.Set(false) })
				report(err)
				return
			}
			post(func() { release.Set(r); busy.Set(false); status.Set("ready"); hosts.Set(a.Hosts.Snapshot()) })
		})
	}
	refresh := func() {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		status.Set("refreshing")
		detail.Set("")
		background(func() {
			err := a.Hosts.Refresh(ctx)
			post(func() { busy.Set(false) })
			report(err)
			if err == nil {
				post(func() { status.Set("mapping_ok") })
			}
		})
	}
	check := func(host string) {
		if checking.Peek() {
			return
		}
		checking.Set(true)
		targets := network.DiagnosticHosts()
		if host != "" {
			targets = []string{host}
		} else {
			checks.Set(nil)
		}
		background(func() {
			defer post(func() { checking.Set(false) })
			for _, host := range targets {
				if ctx.Err() != nil {
					return
				}
				result := a.Network.CheckEndpoint(ctx, host)
				post(func() {
					items := append([]network.Check(nil), checks.Peek()...)
					found := false
					for i := range items {
						if items[i].Host == result.Host {
							items[i] = result
							found = true
						}
					}
					if !found {
						items = append(items, result)
					}
					checks.Set(items)
				})
			}
		})
	}
	v := desktopShell{
		language: language, page: page, input: input, busy: busy, status: status, detail: detail,
		release: release, tasks: tasks, light: light, dark: dark,
		query: query, download: download, refresh: refresh, resume: startTask,
		clock: clock, hosts: hosts, observations: observations, checks: checks, checking: checking, mapping: mapping, check: check,
		setMapping: func(enabled bool) { a.Network.SetMappingEnabled(enabled); checks.Set(nil) },
		fallback:   fallback, setFallback: func(enabled bool) {
			busy.Set(true)
			background(func() {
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
		openPolicy: func(url string) { background(func() { report(mygo.Shell.OpenExternal(url)) }) },
		relays:     relays, probing: probing, probeRelay: func(id string) {
			probing.Set(id)
			background(func() {
				err := a.Network.ProbeRelay(ctx, id)
				items := a.Network.RelayStatuses()
				post(func() { relays.Set(items); probing.Set("") })
				report(err)
			})
		},
		pause:  func(id string) { background(func() { report(a.Downloads.Stop(id)) }) },
		cancel: func(id string) { background(func() { report(a.Downloads.Cancel(ctx, id)) }) },
	}
	v.render()
}
