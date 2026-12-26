package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const multiFormatRepo = "gaozhangmin/boxplayer"
const upperAPKFormat = ".APK"

func TestSubscriptionNormalizedReference(t *testing.T) {
	f := editRule(assetmatch.Rule{ID: testR, Enabled: true, Policy: assetmatch.All})
	f.ext.Set(upperAPKFormat)
	r := github.Release{Tag: testV1, Assets: []github.Asset{{ID: sampleID1, Name: fileAppArm64V8AAPK}}}
	bound, err := assetmatch.Capture(r, []assetmatch.Rule{f.value()})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := assetmatch.NormalizeRules(bound)
	if err != nil || saved[firstIndex].Expected == nil {
		t.Fatal(saved, err)
	}
	f.original = saved[firstIndex]
	f.name.Set(sampleMeta)
	r.Assets = append(r.Assets, github.Asset{ID: sampleID2, Name: fileAppArmeabiV7AApk})
	again, err := assetmatch.Capture(r, []assetmatch.Rule{f.value()})
	if err != nil || again[firstIndex].Expected != f.original.Expected {
		t.Fatal(again, err)
	}
	f.include.Set(sampleV8A)
	if f.value().Expected != nil {
		t.Fatal(f.value())
	}
}

func TestSubscriptionAdjustment(t *testing.T) {
	current := github.Release{Assets: []github.Asset{
		{ID: sampleID1, Name: fileCmfa2115MetaArm64V8},
		{ID: sampleID2, Name: fileCmfa2115FossArm64V8},
		{ID: sampleID3, Name: fileCmfa2115MetaArm64V8Subscriptions},
	}}
	selected := current.Assets[:sampleCount2]
	rule := assetmatch.SuggestRules(selected, sampleV605)[firstIndex]
	rule.Include = append(rule.Include, sampleMeta)
	history := []github.Release{current, {Assets: []github.Asset{
		{ID: sampleID4, Name: fileCmfa2113MetaArm64Release},
		{ID: sampleID5, Name: fileCmfa2113FossArm64Release},
	}}}
	opt, removed := assetmatch.SuggestAdjustment(current, selected, history, rule)
	if len(removed) != wantCount2 || len(opt.Include) != singleItem || opt.Include[firstIndex] != ruleValueARM64 || len(rule.Include) != wantCount3 {
		t.Fatal(rule, opt, removed)
	}
	for _, r := range history {
		p, err := assetmatch.MatchSubscription(r, []assetmatch.Rule{opt}, true)
		if err != nil || p.Count != wantCount2 {
			t.Fatal(p, err)
		}
	}
	if c := assetmatch.Compare(current, selected, []assetmatch.Rule{rule}, false); c.Match != wantCount1 || c.Missing != wantCount1 || c.Extra != wantCount0 {
		t.Fatal(c)
	}
	current.Assets = append(current.Assets, github.Asset{ID: sampleID6, Name: fileCmfaArm64OtherApk})
	if opt, removed = assetmatch.SuggestAdjustment(current, selected, history, rule); len(removed) > singleItem || assetmatch.Compare(current, selected, []assetmatch.Rule{opt}, false).Extra > wantCount0 {
		t.Fatal(msgUnsafeWidening, opt)
	}
}

func officialRuleFixture(r github.Release, req *http.Request) *http.Response {
	path := r.Owner + pathSlash + r.Repo
	var data any
	switch req.URL.Path {
	case pathRepos + path:
		data = map[string]any{sampleId: testDIP42, sampleFullName: path, samplePrivate: false}
	case fmt.Sprintf(pathReposSReleasesDAssets, path, r.ID):
		var rows []any
		for _, a := range r.Assets {
			rows = append(rows, map[string]any{sampleId: a.ID, sampleName: a.Name, sampleSize: a.Size, sampleState: sampleUploaded, sampleBrowserDownloadUrl: githubBaseURL + path + pathReleasesDownload + r.Tag + pathSlash + a.Name})
		}
		data = rows
	default:
		return nil
	}
	b, _ := json.Marshal(data)
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b)))}
}

const (
	testRemovePrefix  = "boxplayer- ×"
	testFewestPreview = "fewest"
	testSmartCount    = 2
	testSmartPreview  = "smart"
	testRuleCounts    = "sub_counts"
	testRuleRestore   = "sub_restore_suggestion"
	testRuleExtra     = "sub_extra"
	testRuleMissing   = "sub_missing"
)

func TestSubscriptionMultiFormatDraft(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP960)
	tt.SetScale(testRatio1p5)
	v.language.Set(languageChinese)
	ctx := t.Context()
	v.ctx = ctx
	db, err := store.Open(filepath.Join(t.TempDir(), sampleMixedDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id, err := db.AddRepository(ctx, multiFormatRepo, testDIP42, sampleCount0, nil)
	if err != nil {
		t.Fatal(err)
	}
	v.post = func(f func()) { f() }
	v.background = func(f func()) { f() }
	v.report = func(err error) { t.Fatal(err) }
	r := github.Release{ID: sampleID5, Owner: sampleGaozhangmin, Repo: sampleBoxplayer, Tag: sampleV605, Provider: sourceOfficialAPI}
	sizes := []float64{testDIP126, testDIP128p2, testDIP126, testDIP128p2, testDIP115, testDIP122p3, testDIP81p2, testDIP93}
	for i, suffix := range []string{conditionHistoryFirst, conditionLinuxX64, conditionLinuxArm, conditionLinuxRPM, conditionMacArm, conditionMacX64, testWinArm64Exe, conditionWinX64} {
		r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: sampleBoxplayer605 + suffix, Size: int64(sizes[i] * (bitUnit << mibShift))})
	}
	r.Assets = append(r.Assets, github.Asset{ID: sampleID9, Name: fileHelper605WinX64Exe, Size: bitUnit << mibShift})
	cards := sampleCards(cardCount1)
	cards[firstIndex].ID, cards[firstIndex].RepositoryID, cards[firstIndex].Repo, cards[firstIndex].Latest = id, testDIP42, multiFormatRepo, r
	v.artUsers[id] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	v.app = &app.App{Store: db, GitHub: &github.Client{Store: db, HTTP: releaseHTTPFunc(func(req *http.Request) (*http.Response, error) { return officialRuleFixture(r, req), nil })}}
	hit := func(k string) { t.Helper(); click(t, tt, v.tr(k)()) }
	shot := func(name string) {
		if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
			tt.Advance(testMilliseconds300 * time.Millisecond)
			tt.Frame()
			savePreview(t, filepath.Join(dir, sampleMixed+name+extPng), tt.Image())
		}
	}
	hit(keyAppDetails)
	hit(subTab)
	hit(keySubFromAssets)
	for _, a := range r.Assets[:sampleCount8] {
		click(t, tt, a.Name)
	}
	hit(keySubSelectedOnly)
	if tt.HasText(v.tr(sampleSubSplit)()) {
		t.Fatal(tt.Texts())
	}
	shot(sampleSelected)
	hit(keySubGenerate)
	if tt.HasText(v.tr(keySubCustom)()) || !tt.HasText(v.tr(keySubRecommended)()) || !tt.HasText(sampleBoxplayerPrefix) {
		t.Fatal(tt.Texts())
	}
	shot(sampleSpecific)
	hit(keyRuleFeatures)
	testConditionPicker(t, tt, v, shot)
	hit(testRuleRestore)
	click(t, tt, sampleRpm)
	if !tt.HasText(v.tr(keySubCustom)()) || !tt.HasText(v.tr(testRuleMissing)()) {
		t.Fatal(msgRemovingAFormatShouldFlagTheMissing, tt.Texts())
	}
	hit(testRuleRestore)
	if tt.HasText(v.tr(keySubCustom)()) || tt.HasText(v.tr(testRuleMissing)()) {
		t.Fatal(msgRestoringTheSuggestionLostAFormat, tt.Texts())
	}
	click(t, tt, testRemovePrefix)
	if !tt.HasText(r.Assets[ninthIndex].Name) || !slices.Contains(tt.Texts(), v.tr(testRuleExtra)()) || !tt.HasText(v.tr(keyReviewSelection)()) {
		t.Fatal(tt.Texts())
	}
	hit(testRuleRestore)
	hit(keyAddRuleGroup)
	shot(sampleDraft)
	cfg, err := v.app.Subscription(ctx, id, sampleID42)
	if err != nil || len(cfg.Rules()) != emptyCount {
		t.Fatal(msgSuggestionSavedBeforeConfirmation, cfg, err)
	}
	hit(keySubSave)
	cfg, err = v.app.Subscription(ctx, id, sampleID42)
	if err != nil || cfg.Enabled || len(cfg.Rules()) != singleItem {
		t.Fatal(cfg, err)
	}
	rule := cfg.Rules()[firstIndex]
	if rule.Expected == nil || rule.Expected.Tag != r.Tag || len(rule.Expected.Names) != len(sizes) {
		t.Fatal(rule.Expected)
	}
	if rule.Extension != sampleRpmSubscriptions || !slices.Equal(rule.OtherExtensions, []string{sampleDeb, sampleDmg, sampleExe}) || !slices.Equal(rule.Include, []string{sampleBoxplayerPrefix}) {
		t.Fatal(rule)
	}
	p, err := assetmatch.MatchSubscription(r, cfg.Rules(), true)
	if err != nil || p.Count != wantCount8 {
		t.Fatal(p, err)
	}
	hit(keyAddRuleGroup)
	hit(keySubFromAssets)
	click(t, tt, r.Assets[firstIndex].Name)
	click(t, tt, r.Assets[sixthIndex].Name)
	hit(keySubSelectedOnly)
	hit(keySubGenerate)
	if !tt.HasText(fmt.Sprintf(v.tr(keySubInferCount)(), sampleCount2)) || !tt.HasText(fmt.Sprintf(v.tr(testRuleCounts)(), sampleCount2, sampleCount0, sampleCount0)) {
		t.Fatal(tt.Texts())
	}
	shot(testSmartPreview)
	click(t, tt, fmt.Sprintf(v.tr(keyFewestRules)(), ruleSingleChoice))
	if !tt.HasText(fmt.Sprintf(v.tr(testRuleCounts)(), testSmartCount, ruleFirstIndex, ruleFirstIndex)) || slices.Contains(tt.Texts(), v.tr(testRuleExtra)()) {
		t.Fatal(tt.Texts())
	}
	shot(testFewestPreview)
	click(t, tt, fmt.Sprintf(v.tr(keySmartMerge)(), testSmartCount))
	click(t, tt, fmt.Sprintf(v.tr(keySubRule)(), sampleCount2))
	shot(sampleTwoRules)
	if err := tt.Focus(v.tr(keySubName)() + singleSpace + v.tr(keySubInclude)()); err != nil {
		t.Fatal(err)
	}
	tt.Type(sampleMissing)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf(v.tr(testRuleCounts)(), sampleCount1, sampleCount0, sampleCount1)) {
		t.Fatal(tt.Texts())
	}
	hit(testRuleRestore)
	hit(keyAddRuleGroup)
	hit(keySubSave)
	cfg, err = v.app.Subscription(ctx, id, sampleID42)
	if err != nil || len(cfg.Rules()) != wantCount3 {
		t.Fatal(cfg, err)
	}
	comparison := assetmatch.Compare(r, []github.Asset{r.Assets[firstIndex], r.Assets[sixthIndex]}, cfg.Rules()[secondIndex:], true)
	if comparison == nil || comparison.Match != wantCount2 || comparison.Extra != wantCount0 {
		t.Fatal(comparison)
	}

}

const (
	testMissingTitleAction = "missing title action %s"
	testMovedTitleAction   = "switching to %s moved %s from %v to %v"
	testRecheckAlignment   = "expected GitHub, recheck and close in one row, got %v %v %v"
	testWrongReleaseLink   = "on %s expected %s, opened %s"
)

func TestSubscriptionEditor(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := shellWithTheme(t, lang == languageEnglish)
			tt.SetReduceMotion(true)
			v.language.Set(lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
				tt.SetScale(testRatio1p5)
			}
			ctx := t.Context()
			v.ctx = ctx
			path := filepath.Join(t.TempDir(), sampleDemoDb)
			db, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { db.Close() }()
			id, err := db.AddRepository(ctx, testOR, testDIP42, sampleCount0, nil)
			if err != nil {
				t.Fatal(err)
			}
			v.post = func(f func()) { f() }
			v.background = func(f func()) { f() }
			v.report = func(err error) { t.Fatal(err) }
			cards := sampleCards(cardCount1)
			cards[firstIndex].Repo = testOR
			cards[firstIndex].ID = id
			cards[firstIndex].RepositoryID = sampleID42
			r := github.Release{ID: sampleID1, Owner: testO, Repo: testR, Tag: testV1, Body: sampleNotes, Provider: sourceOfficialAPI, FetchedAt: v.clock.Peek(), PublishedAt: v.clock.Peek().Add(-time.Hour)}
			for i, name := range []string{fileAppArm64Dmg, fileAppAarch64Dmg, fileAppArm64DmgSha256, fileAppArm64V8AAPK, fileAppArmeabiV7AApk, fileAppV8ADebugApk} {
				r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: name, Size: bitUnit << mibShift})
			}
			cards[firstIndex].Latest = r
			v.artUsers[id] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
			v.cards.Set(cards)
			v.page.Set(pageLibrary)
			tt.Frame()
			calls, checks := sampleCount0, sampleCount0
			client := &github.Client{Store: db, HTTP: releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				if resp := officialRuleFixture(r, req); resp != nil {
					checks++
					return resp, nil
				}
				calls++
				body := fixtureReleasePickerFetchesOnlyOnDemand
				if req.URL.Path != testReposORReleases {
					body = jsonSubscriptionEditorTagNameV2
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			v.app = &app.App{Store: db, GitHub: client}
			key := func(k string) string { return v.tr(k)() }
			hit := func(k string) { t.Helper(); click(t, tt, key(k)) }
			shot := func(name string) {
				if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
					tt.Advance(testMilliseconds300 * time.Millisecond)
					tt.Frame()
					savePreview(t, filepath.Join(dir, lang+hyphen+name+extPng), tt.Image())
				}
			}
			hit(keyAppDetails)
			hit(subTab)
			tt.Frame()
			checkTabLayout := func(state string) {
				t.Helper()
				actions := make(map[string]ui.Rect)
				for _, label := range []string{key(keyOpenRepo), key(keyReleaseVersions), key(keyReleaseGithub), key(keyRecheck), key(keyDismiss)} {
					bounds, found := tt.Find(label)
					if !found {
						t.Fatalf(testMissingTitleAction, label)
					}
					actions[label] = bounds
				}
				page, recheck, dismiss := actions[key(keyReleaseGithub)], actions[key(keyRecheck)], actions[key(keyDismiss)]
				if page.X+page.W > recheck.X || recheck.X+recheck.W > dismiss.X ||
					page.Center().Y != recheck.Center().Y || recheck.Center().Y != dismiss.Center().Y {
					t.Fatalf(testRecheckAlignment, page, recheck, dismiss)
				}
				originalOpen := v.openPolicy
				defer func() { v.openPolicy = originalOpen }()
				var opened string
				v.openPolicy = func(link string) { opened = link }
				dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
				strip, found := tt.Find(key(subTab))
				if !ok || !found || dialog.Bounds.W == testDIP0 {
					t.Fatal(msgMissingDetailsDialogOrTabStrip)
				}
				size := v.viewport.Get()
				if math.Abs(float64(dialog.Bounds.W)-float64(readingWidth(size))) > testDIP0p5 || math.Abs(float64(dialog.Bounds.H)-float64(readingHeight(size))) > testDIP0p5 {
					t.Fatalf(msgDetailsAtVExpectedReadingSizeV, size, readingWidth(size), readingHeight(size), dialog.Bounds)
				}
				for _, next := range []string{keyReleaseNotes, keyReleaseAssets, keyAppDetails, subTab} {
					hit(next)
					shot(state + hyphen + next)
					now, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
					button, found := tt.Find(key(subTab))
					if !ok || !found || now.Bounds != dialog.Bounds || button != strip {
						t.Fatalf(msgSwitchingToSMovedDialogVV, next, dialog.Bounds, now.Bounds, strip, button)
					}
					for label, want := range actions {
						if got, found := tt.Find(label); !found || got != want {
							t.Fatalf(testMovedTitleAction, next, label, want, got)
						}
					}
					opened = emptyString
					hit(keyReleaseGithub)
					if want := releaseURL(r); want == emptyString || opened != want {
						t.Fatalf(testWrongReleaseLink, next, want, opened)
					}
				}
			}
			checkTabLayout(sampleNormal)
			if lang == languageChinese {
				original := v.viewport.Get()
				tt.Resize(testDIP1920, testDIP1080)
				tt.Frame()
				checkTabLayout(sampleWide)
				tt.Resize(original.Width, original.Height)
				tt.Frame()
			}
			hit(keyAddRuleGroup)
			hit(keySubFromAssets)
			click(t, tt, fileAppArm64V8AAPK)
			shot(sampleSelectAssets)
			hit(keySubGenerate)
			shot(sampleSpecific)
			if err := tt.Focus(key(keySubName) + singleSpace + key(keySubInclude)); err != nil {
				t.Fatal(err, tt.Texts())
			}
			tt.Type(sampleMeta)
			tt.Frame()
			if !tt.HasText(key(keySubCustom)) || !tt.HasText(key(testRuleMissing)) {
				t.Fatal(msgMissingCustomRuleFeedback, tt.Texts())
			}
			shot(sampleCustomSubscriptions)
			hit(testRuleRestore)
			if slices.Contains(tt.Texts(), key(testRuleExtra)) || tt.HasText(key(testRuleMissing)) || !tt.HasText(fmt.Sprintf(key(keySmartMerge), ruleSingleChoice)) {
				t.Fatal(tt.Texts())
			}
			hit(keySubReselect)
			if !tt.HasText(fmt.Sprintf(key(keySubSelection), sampleCount1, testDIP6, size(bitUnit<<mibShift))) {
				t.Fatal(msgLostSelection, tt.Texts())
			}
			hit(keySubGenerate)
			hit(keyAddRuleGroup)
			if !tt.HasText(key(keySubMatched)) {
				t.Fatal(tt.Texts())
			}
			if err := tt.Focus(fmt.Sprintf(key(keySubRule), sampleCount1) + singleSpace + key(keySubInclude)); err != nil {
				t.Fatal(err)
			}
			tt.Type(sampleMissing)
			tt.Frame()
			if !tt.HasText(key(keySubNoMatches)) {
				t.Fatal(tt.Texts())
			}
			shot(sampleNoMatch)
			hit(keyCancel)
			if !tt.HasText(key(keySubRulesEmpty)) || calls != wantCount0 || checks != wantCount2 {
				t.Fatal(msgUnsavedRuleWasNotDiscarded, calls, tt.Texts())
			}
			hit(keyAddRuleGroup)
			hit(keySubManual)
			for _, pair := range [][pairLength]string{{keySubFormat, upperAPKFormat}, {keySubInclude, sampleV8A}, {keySubExclude, conditionBuildDebug}} {
				if err := tt.Focus(fmt.Sprintf(key(keySubRule), sampleCount1) + singleSpace + key(pair[firstIndex])); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Type(pair[secondIndex])
				tt.Frame()
			}
			shot(iconEdit)
			if !tt.HasText(fileAppV8ADebugApk) || !tt.HasText(key(keySubUnmatched)) {
				t.Fatal(msgMissingUnmatchedPreview, tt.Texts())
			}
			hit(keySubOnlyMatches)
			shot(sampleMatchesOnly)
			drags := tt.WindowDrags()
			tt.ClickAt(ui.Point{X: testDIP5, Y: testDIP280})
			if v.inspecting.Peek().id != id || tt.WindowDrags() != drags || !tt.HasText(key(keySubDirty)) {
				t.Fatal(msgBackgroundClickClosedTheDialogDiscardedThe)
			}
			title := ui.Point{X: testDIP210, Y: testDIP6}
			dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
			if !ok || !tt.DragRegionAt(title) || tt.DragRegionAt(ui.Point{X: testDIP5, Y: testDIP280}) || tt.DragRegionAt(ui.Point{X: testDIP210, Y: float32(dialog.Bounds.Y) + testDIP4}) {
				t.Fatal(msgOnlyTheExposedTitleBarShouldMove)
			}
			tt.ClickAt(title)
			if tt.WindowDrags() != drags+unitStep || v.inspecting.Peek().id != id || v.page.Peek() != pageLibrary {
				t.Fatal(msgTitleBarDidNotMoveTheWindow)
			}
			if !tt.HasText(fileAppArm64V8AAPK) || tt.HasText(fileAppV8ADebugApk) {
				t.Fatal(tt.Texts())
			}
			hit(keySubDuplicate)
			hit(keySubRemove)
			hit(keySubActive)
			if tt.HasExactText(fileAppArm64V8AAPK) {
				t.Fatal(msgDisabledRuleMatched)
			}
			hit(keySubActive)
			hit(keySubSave)
			tt.Frame()
			cfg, err := v.app.Subscription(ctx, id, sampleID42)
			if err != nil || cfg.Enabled || len(cfg.Rules()) != singleItem || cfg.Rules()[firstIndex].Extension != apkFormat || tt.HasText(key(keySubDirty)) {
				t.Fatal(cfg, err, tt.Texts())
			}
			scrollRules := func(dy float32) {
				dialog, _ := tt.AccessByRole(ui.RoleDialog, emptyString)
				for _, area := range tt.AccessAll() {
					if area.Role == ui.RoleScroll && area.Bounds.H > dip80 && area.Bounds.X >= dialog.Bounds.X && area.Bounds.Center().X < dialog.Bounds.Center().X {
						tt.Scroll(area.Bounds.Center(), dip0, dy)
						tt.Frame()
						return
					}
				}
				t.Fatal(dialog.Bounds, tt.Texts())
			}
			scrollRules(testDIP1000)
			if lang == languageChinese {
				tt.Resize(testDIP1280, testDIP1024)
				tt.Frame()
			}
			hit(keySubAdvanced)
			scrollRules(testDIP1000)
			shot(keyAdvanced)
			checkTabLayout(keyAdvanced)
			scrollRules(testDIP1000)
			// In a short dialog the expanded fields fill the rules viewport.
			if lang == languageEnglish {
				scrollRules(-dip80)
			}
			hit(keySubAdvanced)
			scrollRules(-testDIP1000)
			hit(keyAddRuleGroup)
			hit(keySubManual)
			tt.Key(noModifiers, ui.KeyEscape)
			if v.inspecting.Peek().id != unsetID {
				t.Fatal(msgEscapeDidNotDismissTheDetailsDialog)
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			v.app.Store = db
			client.Store = db
			hit(keyAppDetails)
			hit(subTab)
			tt.Frame()
			if !tt.HasText(fileAppArm64V8AAPK) || tt.HasText(fmt.Sprintf(key(keySubRule), sampleCount2)) {
				t.Fatal(tt.Texts())
			}
			hit(keyDismiss)
			rules := []assetmatch.Rule{}
			for i, txt := range []string{armArchitecture, sampleV8A, sampleV7A, ruleValueARM64} {
				ext := apkFormat
				if i == firstIndex {
					ext = sampleDmg
				}
				rules = append(rules, assetmatch.Rule{ID: txt, Extension: ext, Enabled: true, Policy: assetmatch.All, Include: []string{txt}, Exclude: []string{conditionBuildDebug}})
			}
			if _, err = v.app.SaveSubscription(ctx, cfg, rules, nil); err != nil {
				t.Fatal(err)
			}
			hit(keyAppDetails)
			hit(subTab)
			tt.Frame()
			if !tt.HasText(fmt.Sprintf(key(keySubResult), testDIP3, size(testDIP3<<mibShift))) {
				t.Fatal(tt.Texts())
			}
			rect, ok := tt.Find(key(keyAddRuleGroup))
			if !ok {
				t.Fatal(tt.Texts())
			}
			tt.Scroll(ui.Point{X: rect.X + testDIP5, Y: rect.Y + testDIP12}, testDIP0, testDIP1200)
			tt.Frame()
			shot(samplePreview)
			if tt.HasText(key(keySubRematch)) {
				t.Fatal(tt.Texts())
			}
			hit(historyKeyPrefix + string(app.StartFuture))
			hit(historyKeyPrefix + string(app.StartCurrent))
			tt.Frame()
			if !tt.HasText(key(keySubRematch)) {
				t.Fatal(tt.Texts())
			}
			hit(keySubRematch)
			if calls != wantCount0 {
				t.Fatal(msgPreviewFetchedMetadata)
			}
			hit(keyReleaseVersions)
			click(t, tt, testV2)
			tt.Advance(testMilliseconds250 * time.Millisecond)
			tt.Frame()
			if tt.HasText(key(keySubRematch)) || !tt.HasText(fileTestV8AApk) || !tt.HasText(key(keySubPreview)) || v.cards.Peek()[firstIndex].Latest.ID != sampleID1 {
				t.Fatal(calls, tt.Texts())
			}
			if recent, err := v.app.Recent(ctx); err != nil || len(recent) != emptyCount {
				t.Fatal(recent, err)
			}
			tasks, err := db.Tasks(ctx)
			if err != nil || len(tasks) != emptyCount {
				t.Fatal(tasks, err)
			}
			hit(keySubEnabled)
			hit(keySubApply)
			tt.Frame()
			cfg, err = v.app.Subscription(ctx, id, sampleID42)
			if err != nil || !cfg.Enabled || cfg.Activated.IsZero() || len(cfg.Overrides) != emptyCount {
				t.Fatal(cfg, err)
			}
			changed := slices.Clone(cards)
			changed[firstIndex].Tracking = false
			v.cards.Set(changed)
			tt.Frame()
			if !tt.HasExactText(key(keyTrackingPaused)) || tt.HasExactText(key(keySubRunning)) || tt.HasExactText(key(keySubPausedAuto)) {
				t.Fatal(tt.Texts())
			}
			shot(keyTrackingPaused)
			prefs := v.prefs.Peek()
			prefs.Library.Auto = false
			v.prefs.Set(prefs)
			tt.Frame()
			if !tt.HasExactText(key(keyTrackingPaused)) || tt.HasExactText(key(keySubPausedAuto)) {
				t.Fatal(tt.Texts())
			}
			v.cards.Set(cards)
			tt.Frame()
			if !tt.HasExactText(key(keySubPausedAuto)) {
				t.Fatal(tt.Texts())
			}
			prefs.Library.Auto = true
			v.prefs.Set(prefs)
			tt.Frame()
			if !tt.HasExactText(key(keySubRunning)) {
				t.Fatal(tt.Texts())
			}
			v.subscriptionNotice.Set(&app.SubscriptionResult{EntryID: id, Reason: sampleSubChanged, Checked: time.Now()})
			tt.Frame()
			if !tt.HasText(key(sampleSubChanged)) || v.page.Peek() != pageLibrary {
				t.Fatal(tt.Texts())
			}
			hit(keySubEnabled)
			hit(keySubApply)
			tt.Frame()
			if updated, err := v.app.Subscription(ctx, id, sampleID42); err != nil || updated.Enabled {
				t.Fatal(updated, err)
			}
			hit(keyDismiss)
			other, err := db.AddRepository(ctx, sampleOOther, testDIP43, sampleCount0, nil)
			if err != nil {
				t.Fatal(err)
			}
			card := cards[firstIndex]
			card.ID = other
			card.RepositoryID = sampleID43
			card.Repo = sampleOOther
			card.Latest = github.Release{}
			v.artUsers[other] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
			v.cards.Set([]library.Card{card})
			tt.Frame()
			hit(keyAppDetails)
			hit(subTab)
			tt.Frame()
			if !tt.HasText(key(keySubWait)) || tt.HasText(fmt.Sprintf(key(keySubRule), sampleCount1)) {
				t.Fatal(tt.Texts())
			}
		})
	}
}

const (
	historyTestRetryHeader  = "Retry-After"
	historyTestRetrySeconds = "60"
	historyTestRetryShot    = "history-retry.png"
	historyTestAfterReset   = 2 * time.Minute
)

const removedAssetMenu = "附件操作"

func TestSubscriptionUnboundEntry(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	v.ctx = t.Context()
	v.background, v.post = func(f func()) { f() }, func(f func()) { f() }
	v.artUsers[sampleID1] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP960)
	db, err := store.Open(filepath.Join(t.TempDir(), sampleSubDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cards := sampleCards(cardCount1)
	cards[firstIndex].Repo = testOR
	cards[firstIndex].Latest = github.Release{ID: sampleID1, Owner: testO, Repo: testR, Tag: sampleV251, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: sampleID8, Name: fileApp251Arm64V8A, Size: sampleBytes100, URL: urlGithubComORReleasesDownloadSubscriptions}}}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	v.app = &app.App{Store: db}
	click(t, tt, v.tr(keyAppDetails)())
	click(t, tt, v.tr(keyReleaseAssets)())
	hasSubscriptionTab := func() bool {
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleTab && node.Name == v.tr(subTab)() {
				return true
			}
		}
		return false
	}
	if _, menu := tt.Find(removedAssetMenu); hasSubscriptionTab() || menu || !tt.HasText(fileApp251Arm64V8A) {
		t.Fatal(tt.Texts())
	}
	bound := slices.Clone(cards)
	bound[firstIndex].RepositoryID = sampleID42
	v.cards.Set(bound)
	tt.Frame()
	if _, menu := tt.Find(removedAssetMenu); !hasSubscriptionTab() || menu || !tt.HasText(fileApp251Arm64V8A) {
		t.Fatal(tt.Texts())
	}
}

func TestSubscriptionPartialConfirmation(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	prefs := a.Preferences()
	prefs.Library.Auto = false
	if err = a.Save(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	id, err := a.Store.AddRepository(ctx, testOR, sampleID42, uncategorizedID, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := a.Subscription(ctx, id, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Directory, err = filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Enabled, cfg.MaxFiles, cfg.Start = true, singleItem, app.StartCurrent
	cfg, err = a.SaveSubscription(ctx, cfg, []assetmatch.Rule{{ID: testR, Enabled: true, Extension: sampleDmg, Policy: assetmatch.All}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := github.Release{ID: sampleID1, Owner: testO, Repo: testR, Tag: testV1, PublishedAt: time.Now().UTC(), Assets: []github.Asset{
		{ID: sampleID1, Name: fileAppArm64Dmg, Size: sampleBytes100},
		{ID: sampleID2, Name: fileAppAarch64Dmg, Size: sampleBytes100},
	}}
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == pathReposORReleasesLatest {
			data, err := json.Marshal(r)
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(data)))}, err
		}
		return officialRuleFixture(r, req), nil
	})
	check := func() {
		t.Helper()
		if err := a.CheckSubscriptions(ctx, id, true, app.SubscriptionRunner{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	check()
	status := func() *app.SubscriptionResult {
		t.Helper()
		result, err := a.SubscriptionStatus(ctx, sampleID42)
		if err != nil || len(result.Pending) != wantCount2 {
			t.Fatal(result, err)
		}
		return &result
	}
	var editor *subEditor
	run := func(f func()) { f() }
	var v *desktopShell
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		v = &desktopShell{window: ui.Current(), app: a, language: ui.NewSignal(languageChinese), background: run, post: run}
		editor = newSubEditor(cfg, ui.NewSignal(false))
		editor.status.Set(status())
		ui.Column().Children(func() { v.subscriptionReview(ctx, editor) })
	}, conditionTestWidth, feedbackHeight)
	t.Cleanup(tt.Close)
	tt.Frame()
	click(t, tt, fileAppArm64Dmg)
	click(t, tt, v.tr(keySubApprove)())
	checkRemaining := func() {
		t.Helper()
		if _, ok := tt.Find(fileAppAarch64Dmg); !ok {
			t.Fatal(tt.Texts())
		}
		if _, ok := tt.Find(fileAppArm64Dmg); ok {
			t.Fatal(tt.Texts())
		}
	}
	checkRemaining()
	editor.status.Set(status())
	tt.Frame()
	checkRemaining()
	click(t, tt, fileAppAarch64Dmg)
	click(t, tt, v.tr(keySubApprove)())
	if len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(a.Downloads.Tasks())
	}
	check()
	if len(a.Downloads.Tasks()) != wantCount2 {
		t.Fatal(a.Downloads.Tasks())
	}
}

func TestHistoryPreviewKeepsSelection(t *testing.T) {
	var editor *subEditor
	var v *desktopShell
	release := github.Release{ID: sampleID1, Tag: testV1}
	item := app.HistoryItem{State: app.HistoryItemPending}
	item.Planned.Resource.ReleaseID = release.ID
	item.Planned.Resource.Tag = release.Tag
	item.Planned.Asset = github.Asset{ID: sampleID1, Name: fileAppArm64Dmg, Size: sampleBytes100}
	initial := app.HistoryBatch{ID: testA, Status: app.HistoryPreview, Releases: []github.Release{release}, Index: singleItem, Items: []app.HistoryItem{item}}
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		v = &desktopShell{language: ui.NewSignal(languageChinese), clock: ui.NewSignal(time.Now()), page: ui.NewSignal(pageLibrary)}
		v.initAccount()
		editor = newSubEditor(app.Subscription{}, ui.NewSignal(false))
		editor.history.Set(&initial)
		ui.Column().Style(pageFill).Children(func() { v.historyForm(t.Context(), editor, func() github.Release { return release }) })
	}, conditionTestWidth, feedbackHeight)
	t.Cleanup(tt.Close)
	tt.SetReduceMotion(true)
	tt.Frame()
	click(t, tt, v.tr(keySubAllSafe)())
	check := func(batch app.HistoryBatch, count int) {
		t.Helper()
		editor.history.Set(&batch)
		tt.Frame()
		if !tt.HasText(fmt.Sprintf(v.tr(keySubBatchTotal)(), count, count, size(int64(count)*sampleBytes100))) {
			t.Fatal(tt.Texts())
		}
	}
	check(initial, singleItem)
	next := initial
	next.Status = app.HistoryReady
	added := item
	added.Planned.Asset.ID = sampleID2
	added.Planned.Asset.Name = fileAppAarch64Dmg
	next.Items = []app.HistoryItem{added, item}
	check(next, singleItem)
	check(initial, singleItem)
	changed := item
	changed.Planned.Asset.UpdatedAt = sampleChanged
	next.Items = []app.HistoryItem{changed}
	check(next, emptyCount)
	click(t, tt, v.tr(keySubAllSafe)())
	next.ID = testB
	check(next, emptyCount)
}

func TestSearchResultDoesNotReusePathOnlyCard(t *testing.T) {
	r := github.Release{RepositoryID: sampleID42, Owner: testO, Repo: testR}
	cards := []library.Card{
		{Entry: store.Entry{Repo: testOR, RepositoryID: sampleID1}},
		{Entry: store.Entry{Repo: testOR}},
	}
	if c := releaseCard(r, cards); c != nil {
		t.Fatal(c)
	}
	cards = append(cards, library.Card{Entry: store.Entry{Repo: testOR, RepositoryID: r.RepositoryID}})
	if c := releaseCard(r, cards); c == nil || c.RepositoryID != r.RepositoryID {
		t.Fatal(c)
	}
}

func TestPathOnlySearchSelectsUniqueVerifiedCard(t *testing.T) {
	r := github.Release{Owner: testO, Repo: testR}
	old := library.Card{Entry: store.Entry{Repo: testOR}, Problem: keyIdentityChanged}
	verified := library.Card{Entry: store.Entry{Repo: testOR, RepositoryID: sampleID42}}
	for _, cards := range [][]library.Card{{old, verified}, {verified, old}} {
		if c := releaseCard(r, cards); c == nil || c.RepositoryID != verified.RepositoryID {
			t.Fatal(c)
		}
	}
	other := library.Card{Entry: store.Entry{Repo: testOR, RepositoryID: sampleID1}}
	for _, cards := range [][]library.Card{{old}, {verified, other}} {
		if c := releaseCard(r, cards); c != nil {
			t.Fatal(c)
		}
	}
}

func TestSubscriptionReenableUsesBoundRepository(t *testing.T) {
	for _, latest := range []github.Release{{}, {Owner: testO, Repo: testR, Tag: testV1, Cached: true}} {
		tt, v := projectFixture(t, languageChinese)
		ctx := t.Context()
		id, err := v.app.Store.AddRepository(ctx, testOR, sampleID42, uncategorizedID, nil)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := v.app.Subscription(ctx, id, sampleID42)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Enabled = true
		cfg, err = v.app.SaveSubscription(ctx, cfg, []assetmatch.Rule{{ID: testR, Enabled: true, Extension: sampleDmg, Policy: assetmatch.All}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		calls := emptyCount
		v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != pathReposOR {
				t.Fatal(req.URL)
			}
			calls++
			return projectResponse(http.StatusNotFound, emptyString), nil
		})
		v.artUsers[id] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
		v.cards.Set([]library.Card{{Entry: store.Entry{ID: id, Repo: testOR, RepositoryID: sampleID42, Tracking: true}, Latest: latest}})
		v.page.Set(pageLibrary)
		tt.Frame()
		click(t, tt, v.tr(keyAppDetails)())
		click(t, tt, v.tr(subTab)())
		toggle := func() app.Subscription {
			t.Helper()
			click(t, tt, v.tr(keySubEnabled)())
			click(t, tt, v.tr(keySubApply)())
			tt.Frame()
			saved, err := v.app.Subscription(ctx, id, cfg.RepositoryID)
			if err != nil {
				t.Fatal(err)
			}
			return saved
		}
		disabled := toggle()
		if disabled.Enabled || calls != emptyCount {
			t.Fatal(disabled, calls)
		}
		if blocked := toggle(); blocked.Enabled || blocked.Revision != disabled.Revision || calls != singleItem || !tt.HasText(v.tr(keySubIdentity)()) {
			t.Fatal(latest, blocked, calls, tt.Texts())
		}
		v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
			return projectResponse(http.StatusOK, jsonSubscriptionSuggestionId42Full), nil
		})
		click(t, tt, v.tr(keySubApply)())
		tt.Frame()
		if enabled, err := v.app.Subscription(ctx, id, cfg.RepositoryID); err != nil || !enabled.Enabled {
			t.Fatal(enabled, err)
		}
	}
}

func TestSubscriptionSaveRechecksCachedRepository(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	ctx := t.Context()
	r := github.Release{RepositoryID: sampleID42, ID: sampleID1, Owner: testO, Repo: testR, Tag: sampleV251,
		Provider: sourceOfficialAPI, FetchedAt: time.Now().Add(-github.ReleaseCacheTTL - time.Minute),
		Assets: []github.Asset{{ID: sampleID8, Name: fileApp251Arm64V8A, Size: sampleBytes100, URL: urlGithubComORReleasesDownloadSubscriptions}}}
	if err := v.app.GitHub.SaveRepositoryRelease(ctx, r.RepositoryID, r, emptyString, false); err != nil {
		t.Fatal(err)
	}
	meta := github.Repository{ID: r.RepositoryID, FullName: testOR}
	id, err := v.app.Store.AddRepository(ctx, testOR, r.RepositoryID, uncategorizedID, meta)
	if err != nil {
		t.Fatal(err)
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		return officialRuleFixture(r, req), nil
	})
	v.cards.Set([]library.Card{{Entry: store.Entry{ID: id, Repo: testOR, RepositoryID: r.RepositoryID}, Latest: r}})
	v.page.Set(pageLibrary)
	tt.Resize(testDIP1440, testDIP960)
	tt.Frame()
	for _, key := range []string{keyAppDetails, subTab, keySubFromAssets, keySubSelectVisible, keySubGenerate, keyAddRuleGroup} {
		click(t, tt, v.tr(key)())
		tt.Frame()
	}
	calls := emptyCount
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != pathRepos+testOR {
			t.Fatal(req.URL)
		}
		calls++
		return projectResponse(http.StatusNotFound, emptyString), nil
	})
	click(t, tt, v.tr(keySubSave)())
	tt.Frame()
	cfg, err := v.app.Subscription(ctx, id, r.RepositoryID)
	if err != nil || calls != singleItem || len(cfg.Rules()) != emptyCount || !tt.HasText(v.tr(keySubIdentity)()) || !tt.HasText(v.tr(keySubDirty)()) {
		t.Fatal(err, calls, cfg.Rules(), tt.Texts())
	}
	tt.Advance(testMilliseconds300 * time.Millisecond)
	menuPreview(t, tt, keyIdentityChanged)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return officialRuleFixture(r, req), nil
	})
	click(t, tt, v.tr(keySubSave)())
	tt.Frame()
	cfg, err = v.app.Subscription(ctx, id, r.RepositoryID)
	if err != nil || calls != wantCount2 || len(cfg.Rules()) != singleItem || tt.HasText(v.tr(keySubIdentity)()) {
		t.Fatal(err, calls, cfg.Rules())
	}
	applyToggle := func() app.Subscription {
		t.Helper()
		click(t, tt, v.tr(keySubEnabled)())
		click(t, tt, v.tr(keySubApply)())
		tt.Frame()
		current, err := v.app.Subscription(ctx, id, r.RepositoryID)
		if err != nil {
			t.Fatal(err)
		}
		return current
	}
	enabled := applyToggle()
	if !enabled.Enabled || calls != wantCount3 {
		t.Fatal(enabled, calls, tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, io.ErrUnexpectedEOF
	})
	// Changing a rule while switching off is still a configuration edit.
	click(t, tt, v.tr(keySubDuplicate)())
	if blocked := applyToggle(); !blocked.Enabled || blocked.Revision != enabled.Revision || calls != wantCount4 {
		t.Fatal(blocked, calls, tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Frame()
	before := calls
	disabled := applyToggle()
	if disabled.Enabled || calls != before || disabled.Revision != enabled.Revision+indexStep ||
		!reflect.DeepEqual(disabled.Versions, enabled.Versions) {
		t.Fatal(disabled, calls, tt.Texts())
	}
	if blocked := applyToggle(); blocked.Enabled || blocked.Revision != disabled.Revision || calls != before+singleItem {
		t.Fatal(blocked, calls, tt.Texts())
	}
}

func TestSubscriptionFromSelectedAsset(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	ctx := t.Context()
	v.ctx = ctx
	db, err := store.Open(filepath.Join(t.TempDir(), sampleSubDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v.post = func(f func()) { f() }
	v.background = func(f func()) { f() }
	v.report = func(err error) { t.Fatal(err) }
	calls := sampleCount0
	client := &github.Client{Store: db, HTTP: releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		body := jsonSubscriptionSuggestionId42Full
		switch req.URL.Path {
		case testReposORReleases:
			body = jsonSubscriptionSuggestionId2Tag
		case pathReposORReleases2Assets:
			body = jsonSubscriptionSuggestionId9Name
		case pathReposORReleases1Assets:
			body = jsonSubscriptionSuggestionId8Name
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	downloads, err := downloader.New(ctx, db, client.HTTP)
	if err != nil {
		t.Fatal(err)
	}
	defer downloads.Shutdown()
	v.app = &app.App{Store: db, GitHub: client, Library: library.New(db, client, nil), Downloads: downloads}
	v.app.Library.Icons = library.NewIcons(db, nil, t.TempDir())
	r := github.Release{ID: sampleID1, Owner: testO, Repo: testR, Tag: sampleV251, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: sampleID8, Name: fileApp251Arm64V8A, Size: sampleBytes100, URL: urlGithubComORReleasesDownloadSubscriptions}}}
	v.page.Set(pageRelease)
	v.showTestRelease(r)
	tt.Frame()
	hit := func(k string) { t.Helper(); click(t, tt, v.tr(k)()) }
	if _, menu := tt.Find(removedAssetMenu); menu || tt.HasExactText(v.tr(keyReleasePlatform)()) || !tt.HasText(fileApp251Arm64V8A) || !tt.HasExactText(v.tr(keyDownload)()) {
		t.Fatal(tt.Texts())
	}
	hit(keyDismiss)
	rows, err := db.Library(ctx)
	if err != nil || len(rows) != emptyCount || calls != wantCount0 {
		t.Fatal(err, rows, calls)
	}
	if _, err := v.app.Library.Add(ctx, github.Query{Owner: r.Owner, Repo: r.Repo}, uncategorizedID); err != nil {
		t.Fatal(err)
	}
	rows, err = db.Library(ctx)
	if err != nil || len(rows) != singleItem || rows[firstIndex].RepositoryID != sampleID42 {
		t.Fatal(err, rows)
	}
	tt.Resize(testDIP1440, testDIP960)
	v.cards.Set([]library.Card{{Entry: rows[firstIndex], Latest: r}})
	v.page.Set(pageLibrary)
	tt.Frame()
	hit(keyAppDetails)
	hit(subTab)
	hit(keySubFromAssets)
	hit(keySubSelectVisible)
	hit(keySubGenerate)
	hit(keyAddRuleGroup)
	cfg, err := v.app.Subscription(ctx, rows[firstIndex].ID, testDIP42)
	if err != nil || cfg.Enabled || len(cfg.Rules()) != emptyCount {
		t.Fatal(cfg, err)
	}
	hit(keySubSave)
	tt.Frame()
	cfg, err = v.app.Subscription(ctx, rows[firstIndex].ID, testDIP42)
	if err != nil || cfg.Enabled || len(cfg.Rules()) != singleItem || cfg.Rules()[firstIndex].Arch != ruleValueARM64 || cfg.Rules()[firstIndex].Extension != apkFormat || len(cfg.Rules()[firstIndex].Include) != emptyCount {
		t.Fatal(cfg, err)
	}
	hit(keyAddRuleGroup)
	hit(keySubFromAssets)
	hit(keySubSelectVisible)
	hit(keySubGenerate)
	current, ok := tt.Find(v.tr(keySubCurrentResult)())
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Scroll(current.Center(), testDIP0, testDIP200)
	tt.Frame()
	hit(keySubValidate)
	tt.Frame()
	if !tt.HasText(sample11) || !tt.HasText(v.tr(keySubRevalidate)()) {
		t.Fatal(msgSampleValidationFailed, tt.Texts())
	}
	hit(keyHistoryInfer)
	tt.Frame()
	if !tt.HasText(v.tr(string(refreshUnchanged))()) {
		t.Fatal(conditionTestError, tt.Texts())
	}
	if !tt.HasText(sample11) || !tt.HasText(v.tr(keySubConsistent)()) {
		t.Fatal(msgReInferenceLostTheSample, tt.Texts())
	}
	if b, err := v.app.History(ctx, testDIP42); err != nil || b.ID != emptyString {
		t.Fatal(msgValidationCreatedADownloadJob, b, err)
	}
	if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
		tt.Advance(testMilliseconds300 * time.Millisecond)
		tt.Frame()
		savePreview(t, filepath.Join(dir, fileValidationPng), tt.Image())
	}
	hit(keyCancel)
	hit(keySubBatch)
	tt.Frame()
	// Exercise a cold scan so the mock 429 is reached even after validation.
	if err := client.InvalidateReleasePreview(ctx, r.Owner, r.Repo); err != nil {
		t.Fatal(err)
	}
	normal := client.HTTP
	client.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		h := make(http.Header)
		h.Set(historyTestRetryHeader, historyTestRetrySeconds)
		return &http.Response{Request: req, StatusCode: http.StatusTooManyRequests, Header: h, Body: http.NoBody}, nil
	})
	v.clock.Set(time.Now())
	hit(keySubCreate)
	tt.Frame()
	if control, ok := tt.AccessNamed(v.tr(historyNextKey)()); !ok || !control.Disabled {
		t.Fatal(control, tt.Texts())
	}
	if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
		tt.Advance(time.Second)
		tt.Frame()
		savePreview(t, filepath.Join(dir, historyTestRetryShot), tt.Image())
	}
	client.HTTP = normal
	v.clock.Set(time.Now().Add(historyTestAfterReset))
	tt.Frame()
	hit(historyNextKey)
	tt.Frame()
	if !tt.HasText(v.tr(sampleSubStatusReady)()) {
		t.Fatal(tt.Texts())
	}
	hit(keySubBatchSafe)
	hit(keySubRefresh)
	if !tt.HasText(fmt.Sprintf(v.tr(keySubBatchTotal)(), sampleCount1, sampleCount1, size(testDIP100))) {
		t.Fatal(tt.Texts())
	}
	hit(keySubBatchSafe)
	if !tt.HasText(fmt.Sprintf(v.tr(keySubBatchTotal)(), sampleCount0, sampleCount0, size(sampleCount0))) {
		t.Fatal(tt.Texts())
	}
	hit(keySubAllSafe)
	tt.Frame()
	if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileHistoryPng), tt.Image())
	}
	hit(keySubApprove)
	tt.Frame()
	if !tt.HasText(v.tr(sampleSubApproved)()) {
		t.Fatal(msgQueuedGroupDisappearedAfterApproval, tt.Texts())
	}
	hit(keyPause)
	tt.Frame()
	hit(keyResume)
	tt.Frame()
	hit(keySubStop)
	tt.Frame()
	if !tt.HasText(v.tr(sampleSubStatusStopped)()) {
		t.Fatal(tt.Texts())
	}
	if stored, err := v.app.Subscription(ctx, rows[firstIndex].ID, testDIP42); err != nil || stored.Enabled || stored.Revision != cfg.Revision {
		t.Fatal(stored, err)
	}
	// The subscription tab stays open while the library refreshes tracking.
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	cards := []library.Card{{Entry: rows[firstIndex], Latest: r}}
	cards[firstIndex].Tracking = false
	v.cards.Set(cards)
	hit(keySubEnabled)
	hit(keySubApply)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyTrackingPaused)()) || tt.HasExactText(v.tr(keySubRunning)()) {
		t.Fatal(tt.Texts())
	}
	resumed := slices.Clone(cards)
	resumed[firstIndex].Tracking = true
	v.cards.Set(resumed)
	tt.Frame()
	if !tt.HasExactText(v.tr(keySubRunning)()) {
		t.Fatal(tt.Texts())
	}
}

const (
	fileApp251Arm64V8A                            = "App-2.5.1-arm64-v8a.apk"
	fileAppAarch64Dmg                             = "App-aarch64.dmg"
	fileAppArm64Dmg                               = "App-arm64.dmg"
	fileAppArm64DmgSha256                         = "App-arm64.dmg.sha256"
	fileAppArm64V8AAPK                            = "App-arm64-v8a.APK"
	fileAppArmeabiV7AApk                          = "App-armeabi-v7a.apk"
	fileAppV8ADebugApk                            = "App-v8a-debug.apk"
	fileCmfa2113FossArm64Release                  = "cmfa-2.11.3-foss-arm64-release.apk"
	fileCmfa2113MetaArm64Release                  = "cmfa-2.11.3-meta-arm64-release.apk"
	fileCmfa2115FossArm64V8                       = "cmfa-2.11.5-foss-arm64-v8a-release.apk"
	fileCmfa2115MetaArm64V8                       = "cmfa-2.11.5-meta-arm64-v8a-release.apk"
	fileCmfa2115MetaArm64V8Subscriptions          = "cmfa-2.11.5-meta-arm64-v8a-debug.apk"
	fileCmfaArm64OtherApk                         = "cmfa-arm64-other.apk"
	fileHelper605WinX64Exe                        = "helper-6.0.5-win-x64.exe"
	fileHistoryPng                                = "history.png"
	fileTestV8AApk                                = "test-v8a.apk"
	fileValidationPng                             = "validation.png"
	jsonSubscriptionEditorTagNameV2               = `{"tag_name":"v2","id":4,"published_at":"2026-12-14T00:00:00Z","assets":[{"id":42,"name":"test-v8a.apk","size":10,"browser_download_url":"https://github.com/o/r/releases/download/v2/test-v8a.apk"}]}`
	jsonSubscriptionSuggestionId2Tag              = `[{"id":2,"tag_name":"v2.5.0","published_at":"2026-11-30T01:00:00Z"}]`
	jsonSubscriptionSuggestionId8Name             = `[{"id":8,"name":"App-2.5.1-arm64-v8a.apk","size":100,"state":"uploaded","browser_download_url":"https://github.com/o/r/releases/download/v2.5.1/App-2.5.1-arm64-v8a.apk"}]`
	jsonSubscriptionSuggestionId9Name             = `[{"id":9,"name":"App-2.5.0-arm64-v8a.apk","size":100,"state":"uploaded","browser_download_url":"https://github.com/o/r/releases/download/v2.5.0/App-2.5.0-arm64-v8a.apk"}]`
	jsonSubscriptionSuggestionId42Full            = `{"id":42,"full_name":"o/r","private":false}`
	msgBackgroundClickClosedTheDialogDiscardedThe = "background click closed the dialog, discarded the draft or dragged the window"
	msgDetailsAtVExpectedReadingSizeV             = "details at %v: expected reading size %v x %v, got %v"
	msgDisabledRuleMatched                        = "disabled rule matched"
	msgEscapeDidNotDismissTheDetailsDialog        = "Escape did not dismiss the details dialog"
	msgLostSelection                              = "lost selection"
	msgMissingCustomRuleFeedback                  = "missing custom rule feedback"
	msgMissingDetailsDialogOrTabStrip             = "missing details dialog or tab strip"
	msgMissingUnmatchedPreview                    = "missing unmatched preview"
	msgOnlyTheExposedTitleBarShouldMove           = "only the exposed title bar should move the window"
	msgPreviewFetchedMetadata                     = "preview fetched metadata"
	msgQueuedGroupDisappearedAfterApproval        = "queued group disappeared after approval"
	msgReInferenceLostTheSample                   = "re-inference lost the sample"
	msgRemovingAFormatShouldFlagTheMissing        = "removing a format should flag the missing files"
	msgRestoringTheSuggestionLostAFormat          = "restoring the suggestion lost a format"
	msgSampleValidationFailed                     = "sample validation failed"
	msgSuggestionSavedBeforeConfirmation          = "suggestion saved before confirmation"
	msgSwitchingToSMovedDialogVV                  = "switching to %s moved dialog %v -> %v or tab %v -> %v"
	msgTitleBarDidNotMoveTheWindow                = "title bar did not move the window with the dialog open"
	msgUnsafeWidening                             = "unsafe widening"
	msgUnsavedRuleWasNotDiscarded                 = "unsaved rule was not discarded"
	msgValidationCreatedADownloadJob              = "validation created a download job"
	pathReleasesDownload                          = "/releases/download/"
	pathRepos                                     = "/repos/"
	pathReposORReleases1Assets                    = "/repos/o/r/releases/1/assets"
	pathReposORReleases2Assets                    = "/repos/o/r/releases/2/assets"
	pathReposSReleasesDAssets                     = "/repos/%s/releases/%d/assets"
	sample11                                      = "1 / 1"
	sampleBoxplayer                               = "boxplayer"
	sampleBoxplayer605                            = "boxplayer-6.0.5-"
	sampleBoxplayerPrefix                         = "boxplayer-"
	sampleBrowserDownloadUrl                      = "browser_download_url"
	sampleCustomSubscriptions                     = "custom"
	sampleDeb                                     = "deb"
	sampleDemoDb                                  = "demo.db"
	sampleDmg                                     = "dmg"
	sampleDraft                                   = "draft"
	sampleExe                                     = "exe"
	sampleFullName                                = "full_name"
	sampleGaozhangmin                             = "gaozhangmin"
	sampleId                                      = "id"
	sampleMatchesOnly                             = "matches-only"
	sampleMeta                                    = "meta"
	sampleMixed                                   = "mixed-"
	sampleMixedDb                                 = "mixed.db"
	sampleName                                    = "name"
	sampleNoMatch                                 = "no-match"
	sampleNormal                                  = "normal"
	sampleNotes                                   = "notes"
	sampleOOther                                  = "o/other"
	samplePreview                                 = "preview"
	sampleRpm                                     = "rpm ×"
	sampleRpmSubscriptions                        = "rpm"
	sampleSelectAssets                            = "select-assets"
	sampleSelected                                = "selected"
	sampleSize                                    = "size"
	sampleSpecific                                = "specific"
	sampleState                                   = "state"
	sampleSubApproved                             = "sub_approved"
	sampleSubChanged                              = "sub_changed"
	sampleSubDb                                   = "sub.db"
	sampleSubSplit                                = "sub_split"
	sampleSubStatusReady                          = "sub_status_ready"
	sampleSubStatusStopped                        = "sub_status_stopped"
	sampleTwoRules                                = "two-rules"
	sampleUploaded                                = "uploaded"
	sampleV7A                                     = "v7a"
	sampleV8A                                     = "v8a"
	sampleV251                                    = "v2.5.1"
	sampleV605                                    = "v6.0.5"
	sampleWide                                    = "wide"
	urlGithubComORReleasesDownloadSubscriptions   = "https://github.com/o/r/releases/download/v2.5.1/App-2.5.1-arm64-v8a.apk"
)
