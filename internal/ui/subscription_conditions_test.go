package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	conditionTestWidth    = 790
	conditionTestHeight   = 608
	conditionPreviewEnv   = "GHD_SUBSCRIPTION_PREVIEW"
	conditionPickerShot   = "multiselect"
	conditionSummaryShot  = "multiselect-summary"
	conditionUniqueShot   = "unique-help"
	conditionHistoryShot  = "expanded-history.png"
	conditionHistoryTag   = "v6.0.%d"
	conditionFilename     = "boxplayer-6.0.%d-%s"
	conditionVersion      = 5
	conditionOlder        = 4
	conditionMiB          = 1 << 20
	conditionUniversal    = "mac-universal.dmg"
	conditionHistoryDate  = "2026-12-06"
	conditionHistoryFirst = "linux-aarch64.rpm"
	conditionMacX64       = "mac-x64.dmg"
	conditionWinX64       = "win-x64.exe"
	conditionWinArm       = "win-arm64.exe"
	conditionMacArm       = "mac-arm64.dmg"
	conditionLinuxArm     = "linux-arm64.deb"
	conditionLinuxX64     = "linux-amd64.deb"
	conditionLinuxRPM     = "linux-x86_64.rpm"
	conditionTestError    = "condition selection or disclosure mismatch"
	conditionMoreFiles    = "sub_more_files"
	conditionVisibleRatio = 2
	conditionNoModifiers  = 0
	conditionOneDay       = 24 * time.Hour
	conditionBuildDebug   = "debug"
	conditionBuildBeta    = "beta"
)

func testConditionPicker(t *testing.T, tt *ui.Tester, v *desktopShell, shot func(string)) {
	t.Helper()
	click(t, tt, v.tr(keyRuleOS)())
	for _, value := range []string{systemLinux, systemWindows, systemDarwin} {
		click(t, tt, v.conditionName(value))
	}
	shot(conditionPickerShot)
	tt.Key(conditionNoModifiers, ui.KeyEscape)
	tt.Frame()
	summary := strings.Join(v.conditionNames([]string{systemLinux, systemWindows, systemDarwin}), ruleValueSeparator)
	if !tt.HasText(summary) {
		t.Fatal(conditionTestError, tt.Texts())
	}
	for _, selection := range []struct {
		key    string
		values []string
	}{
		{keyRuleArch, []string{ruleValueAMD64, ruleValueARM64}},
		{keyRuleBuild, []string{conditionBuildDebug, conditionBuildBeta}},
	} {
		click(t, tt, v.tr(selection.key)())
		for _, value := range selection.values {
			click(t, tt, v.conditionName(value))
		}
		tt.Key(conditionNoModifiers, ui.KeyEscape)
		tt.Frame()
		if !tt.HasText(strings.Join(v.conditionNames(selection.values), ruleValueSeparator)) {
			t.Fatal(conditionTestError, tt.Texts())
		}
	}
	click(t, tt, v.tr(keyRuleBuild)())
	click(t, tt, v.tr(keyRuleAny)())
	tt.Key(conditionNoModifiers, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText(v.tr(keyRuleAny)()) {
		t.Fatal(conditionTestError, tt.Texts())
	}
	shot(conditionSummaryShot)
	if err := tt.Hover(v.tr(keyRuleUnique)()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText(v.tr(keyRuleUniqueHelp)()) {
		t.Fatal(tt.Texts())
	}
	shot(conditionUniqueShot)
	click(t, tt, v.tr(keyRuleUnique)())
	if !tt.HasText(v.tr(string(historyConflict))()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyRuleUnique)())
	if tt.HasText(v.tr(string(historyConflict))()) {
		t.Fatal(tt.Texts())
	}
}

func TestRuleHistoryRows(t *testing.T) {
	ctx := t.Context()
	release := func(n int) github.Release {
		r := github.Release{ID: int64(n), Tag: fmt.Sprintf(conditionHistoryTag, n)}
		r.PublishedAt, _ = time.ParseInLocation(time.DateOnly, conditionHistoryDate, time.Local)
		r.PublishedAt = r.PublishedAt.Add(time.Duration(n-conditionOlder) * conditionOneDay)
		names := []string{conditionHistoryFirst, conditionLinuxX64, conditionLinuxArm, conditionLinuxRPM, conditionMacArm, conditionMacX64, conditionWinArm, conditionWinX64}
		if n == conditionOlder {
			names = append(names, conditionUniversal)
		}
		for i, name := range names {
			r.Assets = append(r.Assets, github.Asset{ID: int64(i + ruleSingleChoice), Name: fmt.Sprintf(conditionFilename, n, name), Size: int64(conditionMiB * (conditionOlder + i))})
		}
		return r
	}
	current := release(conditionVersion)
	var rows []github.Release
	for n := conditionOlder; n > ruleFirstIndex; n-- {
		rows = append(rows, release(n))
	}
	rules := assetmatch.InferRules(current, current.Assets, nil)[ruleFirstIndex].Rules
	var v *desktopShell
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		v = &desktopShell{language: ui.NewSignal(languageChinese)}
		ui.Column().Style(s.Width(s.Fill), s.Padding(ruleFieldInset), s.Background(panelColor)).Children(func() {
			v.ruleValidation(ctx, nil, current, func() []assetmatch.Rule { return rules }, current.Assets, ui.NewSignalFunc(rows, nil), ui.NewSignal(true))
		})
	}, conditionTestWidth, conditionTestHeight)
	t.Cleanup(tt.Close)
	tt.SetReduceMotion(true)
	tt.Frame()
	file := fmt.Sprintf(conditionFilename, conditionOlder, conditionUniversal)
	press := func(text string) {
		t.Helper()
		rect, ok := tt.Find(text)
		if !ok {
			t.Fatal(text, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: rect.X + rect.W/conditionVisibleRatio, Y: rect.Y + rect.H/conditionVisibleRatio})
		tt.Frame()
	}
	press(conditionHistoryDate)
	if !tt.HasText(file) {
		t.Fatal(conditionTestError, tt.Texts())
	}
	if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
		savePreview(t, filepath.Join(dir, conditionHistoryShot), tt.Image())
	}
	press(fmt.Sprintf(v.tr(conditionMoreFiles)(), ruleSingleChoice))
	if tt.HasText(file) {
		t.Fatal(conditionTestError, tt.Texts())
	}
	press(v.tr(keyHistoryDetailsTitle)())
	if tt.HasText(rows[ruleFirstIndex].Tag) {
		t.Fatal(conditionTestError, tt.Texts())
	}
	press(v.tr(keyHistoryDetailsTitle)())
	if !tt.HasText(rows[ruleFirstIndex].Tag) {
		t.Fatal(conditionTestError, tt.Texts())
	}
}

func TestRuleRefreshOutcome(t *testing.T) {
	initial := []assetmatch.RuleSet{{Rules: []assetmatch.Rule{{Enabled: true}}}}
	changed := slices.Clone(initial)
	changed[ruleFirstIndex].Rules = []assetmatch.Rule{{Enabled: false}}
	if refreshResult(initial, nil) != refreshFailed || refreshResult(initial, initial) != refreshUnchanged || refreshResult(initial, changed) != refreshUpdated {
		t.Fatal(conditionTestError)
	}
}
