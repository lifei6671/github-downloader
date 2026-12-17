package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	ruleLayoutCase = "%s/%d"
	ruleLayoutShot = "rule-editor-%s-%d-%s.png"
)

func TestRuleEditorLayout(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		for _, count := range []int{singleItem, sampleCount2, sampleCount4} {
			t.Run(fmt.Sprintf(ruleLayoutCase, lang, count), func(t *testing.T) {
				r := github.Release{ID: sampleID5, Tag: sampleV605}
				r.PublishedAt, _ = time.ParseInLocation(time.DateOnly, conditionHistoryDate, time.Local)
				plan := assetmatch.RuleSet{ID: assetmatch.SmartMerge}
				files := []string{conditionLinuxRPM, conditionLinuxArm, conditionMacX64, conditionWinX64}
				for i, name := range files[:count] {
					r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: name, Size: conditionMiB})
					plan.Rules = append(plan.Rules, assetmatch.Rule{
						ID: name, Enabled: true, Policy: assetmatch.All,
						Extension: strings.TrimPrefix(filepath.Ext(name), dot),
					})
					if count == sampleCount2 {
						plan.Rules[i].OS = systemLinux
					}
				}
				var v *desktopShell
				tt := ui.NewTester(func() {
					light, _ := themes()
					ui.Current().SetTheme(light)
					v = &desktopShell{language: ui.NewSignal(lang)}
					e := newSubEditor(app.Subscription{}, ui.NewSignal(false))
					feedback := ui.NewSignal(emptyString)
					refresh := ruleRefresh{feedback: feedback, notify: feedback.Set, report: ui.NewSignalFunc([]assetmatch.HistoryDelta(nil), nil)}
					history := ui.NewSignalFunc([]github.Release{r}, nil)
					ui.Column().Style(pageFill, s.Padding(dip14), s.Gap(dip10), s.Background(panelColor)).Children(func() {
						v.confirmRule(t.Context(), e, r, r.Assets, []assetmatch.RuleSet{plan}, func() {}, func() {}, history, refresh)
					})
				}, conditionTestWidth, feedbackHeight)
				t.Cleanup(tt.Close)
				tt.SetReduceMotion(count != sampleCount2)
				tt.Frame()
				tt.Advance(time.Second)
				label := func(key string) string { return v.tr(key)() }
				box := func(text string) ui.Rect {
					t.Helper()
					rect, ok := tt.Find(text)
					if !ok {
						t.Fatal(text, tt.Texts())
					}
					return rect
				}
				shot := func(key string) {
					t.Helper()
					tt.Advance(time.Second)
					if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
						savePreview(t, filepath.Join(dir, fmt.Sprintf(ruleLayoutShot, lang, count, key)), tt.Image())
					}
				}
				if count > singleItem {
					for j := range plan.Rules {
						tab := box(fmt.Sprintf(label(keySubRule), j+indexStep))
						if tab.H > testDIP24 {
							t.Error(tab)
						}
					}
				}
				before := box(label(keySubAny))
				name := box(label(keySubName))
				shot(keySubAll)
				click(t, tt, label(keySubAny))
				shot(keySubAny)
				if after := box(label(keySubAny)); before != after || name != box(label(keySubName)) {
					t.Error(before, after, name, box(label(keySubName)))
				}
				fold := box(label(keySubFold))
				for _, key := range []string{keySubCustom, keySubFold, keySubRestoreSuggestion} {
					action := box(label(key))
					if action.Y <= box(label(keySubConfirmRule)).Y || action.Y+action.H > name.Y {
						t.Error(key, action, name)
					}
					if count > singleItem {
						tab := box(fmt.Sprintf(label(keySubRule), count))
						if action.X < tab.X+tab.W && action.X+action.W > tab.X || action.Y >= tab.Y+tab.H || tab.Y >= action.Y+action.H {
							t.Error(key, action, tab)
						}
					}
				}
				if count == sampleCount2 {
					// With motion enabled, neither the editor nor the unchanged
					// comparison and validation panels should unfold on tab changes.
					result := box(label(keySubCurrentResult))
					history := box(label(keyHistoryDetailsTitle))
					for _, n := range []int{sampleCount2, singleItem} {
						click(t, tt, fmt.Sprintf(label(keySubRule), n))
						for _, ms := range []int{testMilliseconds50, testMilliseconds80, testMilliseconds200} {
							tt.Advance(time.Duration(ms) * time.Millisecond)
							if got, past := box(label(keySubCurrentResult)), box(label(keyHistoryDetailsTitle)); got != result || past != history {
								t.Error(n, ms, result, got, history, past)
							}
						}
					}
					click(t, tt, label(keyRuleFeatures))
					tt.Advance(time.Second)
					collapsed := box(label(keySubCurrentResult))
					if collapsed.Y >= result.Y {
						t.Fatal(collapsed, result)
					}
					click(t, tt, fmt.Sprintf(label(keySubRule), sampleCount2))
					if got := box(label(keySubCurrentResult)); got != result {
						t.Error(got, result)
					}
					click(t, tt, fmt.Sprintf(label(keySubRule), singleItem))
					if got := box(label(keySubCurrentResult)); got != collapsed {
						t.Error(got, collapsed)
					}
				}
				click(t, tt, label(keySubFold))
				shot(keySubFold)
				if expand := box(label(keySubExpand)); expand != fold {
					t.Error(fold, expand)
				}
				click(t, tt, label(keySubExpand))
				if box(label(keySubFold)) != fold || box(label(keySubAny)) != before {
					t.Fatal(fold, box(label(keySubFold)), before, box(label(keySubAny)))
				}
				click(t, tt, label(keySubRestoreSuggestion))
				if tt.HasText(label(keySubCustom)) || box(label(keySubAny)) != before {
					t.Fatal(before, tt.Texts())
				}
			})
		}
	}
}
