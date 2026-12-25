package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	feedbackLegacy   = "legacy-mac-x64.dmg"
	feedbackAlias    = "linux-arm64.rpm"
	feedbackShot     = "history-feedback.png"
	feedbackHeight   = 780
	feedbackSelected = 2
)

func TestHistoryOptimizationReport(t *testing.T) {
	release := func(n int, names ...string) github.Release {
		r := github.Release{ID: int64(n), Tag: fmt.Sprintf(conditionHistoryTag, n)}
		r.PublishedAt, _ = time.ParseInLocation(time.DateOnly, conditionHistoryDate, time.Local)
		for i, name := range names {
			r.Assets = append(r.Assets, github.Asset{ID: int64(i + ruleSingleChoice), Name: fmt.Sprintf(conditionFilename, n, name), Size: conditionMiB})
		}
		return r
	}
	r := release(conditionVersion, conditionHistoryFirst, conditionMacX64, conditionLinuxRPM, conditionMacArm)
	old := release(conditionOlder, feedbackAlias, conditionMacX64, conditionLinuxRPM, conditionMacArm, feedbackLegacy)
	selected := r.Assets[:feedbackSelected]
	initial := assetmatch.InferRules(r, selected, nil)
	if len(initial) != feedbackSelected {
		t.Fatal(initial)
	}
	var v *desktopShell
	var report *ui.Signal[[]assetmatch.HistoryDelta]
	var plans *ui.Signal[[]assetmatch.RuleSet]
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		sync := func(f func()) { f() }
		v = &desktopShell{window: ui.Current(), language: ui.NewSignal(languageChinese), background: sync, post: sync}
		plans = ui.NewSignalFunc(initial, nil)
		report = ui.NewSignalFunc([]assetmatch.HistoryDelta(nil), nil)
		history := ui.NewSignalFunc([]github.Release{old}, nil)
		e := newSubEditor(app.Subscription{}, ui.NewSignal(false))
		signal := ui.NewSignal(emptyString)
		refresh := ruleRefresh{feedback: signal, notify: signal.Set, report: report, update: func(p []assetmatch.RuleSet, i int) { plans.Set(p) }}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(ruleFieldInset), s.Gap(ruleFieldGap), s.Background(panelColor)).Children(func() {
			ui.DynamicOn(func() *assetmatch.RuleSet { return &plans.Get()[ruleFirstIndex] }, func(_ *assetmatch.RuleSet) {
				v.confirmRule(t.Context(), e, r, selected, plans.Peek(), func() {}, func() {}, history, refresh)
			})
		})
	}, conditionTestWidth, feedbackHeight)
	t.Cleanup(tt.Close)
	tt.SetReduceMotion(true)
	tt.Frame()
	click(t, tt, v.tr(keyHistoryInfer)())
	tt.Frame()
	deltas := report.Peek()
	if len(deltas) != len(initial) || !tt.HasText(v.tr(string(refreshUpdated))()) {
		t.Fatal(deltas, tt.Texts())
	}
	for _, d := range deltas {
		if d.Before.Extra != ruleSingleChoice || d.After.Extra+d.After.Missing != ruleFirstIndex ||
			!tt.HasText(fmt.Sprintf(v.tr(keyHistoryDelta)(), d.Before.Extra, d.After.Extra, d.Before.Missing, d.After.Missing)) {
			t.Fatal(deltas, tt.Texts())
		}
	}
	if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
		savePreview(t, filepath.Join(dir, feedbackShot), tt.Image())
	}
	click(t, tt, v.tr(keyHistoryInfer)())
	tt.Frame()
	if !tt.HasText(v.tr(string(refreshUnchanged))()) {
		t.Fatal(tt.Texts())
	}
	for _, d := range report.Peek() {
		if d.Before != d.After {
			t.Fatal(d)
		}
	}
}
