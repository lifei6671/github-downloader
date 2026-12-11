package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

func shellFixture(t *testing.T) (*ui.Tester, *desktopShell) {
	t.Helper()
	var v *desktopShell
	tt := ui.NewTester(func() {
		light, dark := themes()
		ui.Current().SetThemes(light, dark)
		v = &desktopShell{
			language: ui.NewSignal("zh-Hans"), page: ui.NewSignal(pageRelease), input: ui.NewSignal("jqlang/jq"),
			status: ui.NewSignal("ready"), detail: ui.NewSignal(""), busy: ui.NewSignal(false),
			release: ui.NewSignalFunc(github.Release{}, nil), tasks: ui.NewSignalFunc([]downloader.Task{}, nil),
			light: light, dark: dark, query: func() {}, refresh: func() {}, download: func(downloader.Resource, string) {},
			resume: func(string) {}, pause: func(string) {}, cancel: func(string) {},
		}
		v.clock = ui.NewSignal(time.Now())
		v.hosts = ui.NewSignalFunc(network.HostsSnapshot{}, nil)
		v.observations = ui.NewSignalFunc([]network.Observation{}, nil)
		v.checks = ui.NewSignalFunc([]network.Check{}, nil)
		v.checking = ui.NewSignal(false)
		v.mapping = ui.NewSignal(true)
		v.fallback = ui.NewSignal(false)
		v.setFallback = func(bool) {}
		v.openPolicy = func(string) {}
		v.relays = ui.NewSignalFunc([]network.RelayStatus{}, nil)
		v.probing = ui.NewSignal("")
		v.probeRelay = func(string) {}
		v.check = func(string) {}
		v.setMapping = func(bool) {}
		v.render()
	}, 1180, 840)
	t.Cleanup(tt.Close)
	return tt, v
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestNavigationKeepsInputAndFiltersLiveTasks(t *testing.T) {
	tt, v := shellFixture(t)
	v.tasks.Set([]downloader.Task{
		{ID: "a", State: "Downloading", Path: "active.zip", Resource: downloader.Resource{Size: 100}},
		{ID: "b", State: "Failed", Path: "failed.zip"},
		{ID: "c", State: "Completed", Path: "complete.zip"},
		{ID: "d", State: "Paused", Path: "paused.zip"},
	})
	tt.Frame()
	click(t, tt, "下载任务")
	if !tt.HasText("active.zip") || !tt.HasText("paused.zip") || !tt.HasText("complete.zip") {
		t.Fatal("all downloads omitted a task")
	}
	click(t, tt, "进行中")
	if !tt.HasText("active.zip") || tt.HasText("failed.zip") || tt.HasText("paused.zip") {
		t.Fatal("active filter did not isolate running work")
	}
	click(t, tt, "已完成")
	if !tt.HasText("complete.zip") || tt.HasText("active.zip") {
		t.Fatal("completed page inherited active filter")
	}
	click(t, tt, "应用设置")
	if tt.HasText("complete.zip") {
		t.Fatal("hidden task page remained exposed")
	}
	click(t, tt, "Release")
	if v.input.Peek() != "jqlang/jq" {
		t.Fatal("navigation lost query input")
	}
	click(t, tt, "展开或折叠侧栏")
	click(t, tt, "下载任务")
	click(t, tt, "进行中")
	if !tt.HasText("active.zip") || tt.HasText("failed.zip") {
		t.Fatal("sidebar collapse reset the task filter")
	}
	click(t, tt, "失败")
	v.tasks.Set([]downloader.Task{{ID: "b", State: "Completed", Path: "failed.zip"}})
	tt.Frame()
	if tt.HasText("failed.zip") {
		t.Fatal("task completion did not update filtered list")
	}
}

func TestReleaseActionsAndNavigationPreserveScroll(t *testing.T) {
	tt, v := shellFixture(t)
	assets := make([]github.Asset, 40)
	for i := range assets {
		assets[i] = github.Asset{ID: int64(i + 1), Name: fmt.Sprintf("asset-%02d.zip", i), URL: fmt.Sprintf("https://github.com/o/r/releases/download/v1/asset-%02d.zip", i), Size: 1234}
	}
	v.release.Set(github.Release{Tag: "v1", Assets: assets})
	var got downloader.Resource
	var name string
	v.download = func(r downloader.Resource, n string) { got = r; name = n }
	tt.Frame()
	// Scope by the file row's first download button, not by screen coordinates.
	click(t, tt, "下载")
	if got.AssetID != 1 || got.URL != assets[0].URL || name != assets[0].Name {
		t.Fatalf("wrong download resource: %+v %q", got, name)
	}
	r, _ := tt.Find("asset-00.zip")
	tt.Scroll(ui.Point{X: r.X + 10, Y: r.Y + 10}, 0, 400)
	tt.Frame()
	before, ok := tt.Find("asset-10.zip")
	if !ok {
		t.Fatal("missing scrolled asset")
	}
	click(t, tt, "应用设置")
	click(t, tt, "Release")
	after, ok := tt.Find("asset-10.zip")
	if !ok || before.Y != after.Y {
		t.Fatalf("navigation reset Release scroll position: %v -> %v", before, after)
	}
}

func TestWebAssetsWithUnknownIDsStaySeparate(t *testing.T) {
	tt, v := shellFixture(t)
	v.release.Set(github.Release{Tag: "v1", Provider: "official-web", Assets: []github.Asset{
		{Name: "a.zip", URL: "https://github.com/a/b/releases/download/v1/a.zip", Size: -1, Digest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{Name: "b.zip", URL: "https://github.com/a/b/releases/download/v1/b.zip", Size: -1},
	}})
	var source string
	v.download = func(r downloader.Resource, _ string) { source = r.DigestSource }
	tt.Frame()
	if !tt.HasText("a.zip") || !tt.HasText("b.zip") || !tt.HasText("官方网页") {
		t.Fatal("web assets with zero IDs collided")
	}
	click(t, tt, "下载")
	if source != "official-web" {
		t.Fatal("official digest provenance lost")
	}
}

func TestDownloadTabCountsUpdateAndShareHeader(t *testing.T) {
	tt, v := shellFixture(t)
	states := []string{"Downloading", "Queued", "Verifying", "Failed", "Failed", "Completed", "Paused"}
	tasks := make([]downloader.Task, len(states))
	for i, state := range states {
		tasks[i] = downloader.Task{ID: fmt.Sprint(i), Path: fmt.Sprintf("asset-%d.zip", i), State: state}
	}
	v.tasks.Set(tasks)
	click(t, tt, "下载任务")
	for _, count := range []string{"7", "3", "2", "1"} {
		if !tt.HasText(count) {
			t.Fatal("missing live count", count)
		}
	}
	title, ok := tt.Find("下载")
	if !ok {
		t.Fatal("missing compact download title")
	}
	tab, ok := tt.Find("全部")
	if !ok || tab.X < title.X+title.W || tab.Y > title.Y+title.H || title.Y > tab.Y+tab.H || (tab.Y+tab.H/2-title.Y-title.H/2) > 2 || (title.Y+title.H/2-tab.Y-tab.H/2) > 2 {
		t.Fatal("tabs do not share title row", title, tab)
	}
	click(t, tt, "进行中")
	tasks[0].State = "Completed"
	tasks[1].State = "Completed"
	tasks[2].State = "Failed"
	v.tasks.Set(tasks)
	tt.Frame()
	if !tt.HasText("0") || !tt.HasText("7") {
		t.Fatal("task update did not refresh counts")
	}
	// Header controls remain separate in English at the smallest supported size.
	tt.Resize(820, 600)
	v.language.Set("en")
	tt.Frame()
	tt.Drag(ui.Point{X: 208, Y: 250}, ui.Point{X: 280, Y: 250})
	v.checking.Set(true)
	tt.Frame()
	first, _ := tt.Find("All")
	tt.Scroll(ui.Point{X: first.X + 5, Y: first.Y + 15}, 500, 0)
	tt.Frame()
	last, ok := tt.Find("Completed")
	refresh, refreshOK := tt.Find("Refresh")
	if !ok || !refreshOK || last.X+last.W > refresh.X || refresh.X+refresh.W > 820 {
		t.Fatal("header overlaps at minimum size", last, refresh)
	}
}
