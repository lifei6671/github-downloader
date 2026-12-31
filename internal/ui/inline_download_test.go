package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	inlinePreview  = "inline-"
	darkGreenLimit = 128
	minBusyBlue    = 160
)

func checkInline(t *testing.T, tt *ui.Tester, v *desktopShell, percent int, preview string) {
	t.Helper()
	tt.Frame()
	tt.Frame()
	label := v.tr(keyDownloadProgress)() + fmt.Sprintf(paddedPercentFormat, percent)
	if !tt.HasExactText(label) {
		t.Fatal(label, tt.Texts())
	}
	menuPreview(t, tt, inlinePreview+preview+hyphen+v.language.Peek())
}

func TestInlineProgressRepaintsWithoutLayout(t *testing.T) {
	task := downloader.Task{ID: testA, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes100}, Transferred: testDIP10}
	current := ui.NewSignal(task)
	tt := ui.NewTester(func() {
		v := desktopShell{language: ui.NewSignal(languageChinese)}
		v.inlineDownload(func() progressSample { return taskSample(current.Get()) }, inlineAsset, nil, nil)
	}, testDIP320, testDIP80)
	defer tt.Close()
	tt.Frame()
	task.Transferred = testDIP70
	current.Set(task)
	tt.Frame()
	before := tt.Stats()
	tt.Advance(testMilliseconds90 * time.Millisecond)
	after := tt.Stats()
	if after.Painted <= before.Painted || before.Made != after.Made || before.Arranged != after.Arranged {
		t.Fatal(msgExpectedPaintWithoutChangingLayout, before, after)
	}
	checkDownloadShine(t, tt, current)
}

func TestInlineReleaseDownload(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
		}
		a := github.Asset{ID: sampleID1, URL: urlGithubComORReleasesDownloadAssetStatus, Name: testWinX64Zip, Size: sampleBytes100}
		r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{a}}
		v.input.Set(testOR)
		v.showTestRelease(r)
		task := downloader.Task{ID: testA, State: downloader.StateDownloading, Transferred: testDIP42, Path: testWinX64Zip}
		v.download = func(res downloader.Resource, name string) {
			if name != a.Name || res.AssetID != a.ID {
				t.Fatal(name, res)
			}
			task.Resource = res
			v.tasks.Set([]downloader.Task{task})
		}
		tt.Frame()
		click(t, tt, v.tr(keyDownload)())
		checkInline(t, tt, v, testDIP42, pageRelease)
		if v.page.Peek() != pageRelease {
			t.Fatal(v.page.Peek())
		}
		before := tt.Stats().Made
		task.Transferred = testDIP70
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if tt.Stats().Made != before || !tt.HasExactText(v.tr(keyDownloadProgress)()+fmt.Sprintf(paddedPercentFormat, testDIP70)) {
			t.Fatal(before, tt.Stats(), tt.Texts())
		}
		v.page.Set(pageDownloads)
		tt.Frame()
		if !tt.HasText(a.Name) {
			t.Fatal(tt.Texts())
		}
		v.page.Set(pageRelease)
		v.projects.exactOpen.Set(true)
		task.State, task.VerifiedBytes = downloader.StateVerifying, testDIP10
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if !tt.HasExactText(v.tr(downloader.StateVerifying)() + fmt.Sprintf(paddedPercentFormat, testDIP10)) {
			t.Fatal(tt.Texts())
		}
		task.State = downloader.StateCanceled
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if tt.HasText(v.tr(keyDownloadProgress)()) || !tt.HasExactText(v.tr(keyDownload)()) {
			t.Fatal(tt.Texts())
		}
		v.input.Set(a.URL)
		task.State, task.Resource.Size = downloader.StateDownloading, unknownSize
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if !tt.HasExactText(v.tr(keyDownloadProgress)()) || tt.HasExactText(v.tr(keyQuery)()) {
			t.Fatal(tt.Texts())
		}
		v.input.Set(testJqlangJq)
		tt.Frame()
		if !tt.HasExactText(v.tr(keyQuery)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func checkDigestHover(t *testing.T, tt *ui.Tester, v *desktopShell, source, digest string) {
	t.Helper()
	label := v.tr(keyTaskSha)()
	if v.page.Peek() == pageRelease {
		label += doubleSpace + digest
	}
	hint := v.tr(source)() + lineBreak + digest
	if !tt.HasExactText(label) || tt.HasText(v.tr(keyMarketDigestSource)()) || tt.HasText(v.tr(keyReleaseDigestSource)()) {
		t.Fatal(tt.Texts())
	}
	if err := tt.Hover(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasExactText(hint) {
		t.Fatal(hint, tt.Texts())
	}
	menuPreview(t, tt, source+v.language.Peek())
}

func TestMarketQuickInlineProgress(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
			tt.SetScale(testRatio1p5)
		}
		v.page.Set(pageMarket)
		v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
		tt.Frame()
		first := github.Asset{ID: sampleID1, Name: testWindowsX64Exe, Size: sampleBytes100 << mibShift, Digest: sampleSha256 + strings.Repeat(testA, testDIP64)}
		second := github.Asset{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes20 << mibShift}
		r := &marketRelease{tag: item.Display.Release.Tag, files: []marketFile{
			{Asset: first, platform: catalog.Windows, arch: catalog.X64, recommended: true},
			{Asset: second, platform: catalog.Windows, arch: catalog.X64},
		}}
		q := v.market.startQuick(&item, r, nil)
		q.dir.Set(testCDownloads)
		showQuickFixture(q, r)
		tt.Frame()
		task := downloader.Task{ID: testA, State: downloader.StateDownloading, Transferred: testDIP42 << mibShift, Resource: app.ReleaseResource(q.assets.RepositoryID, q.assets, first)}
		v.tasks.Set([]downloader.Task{task})
		checkInline(t, tt, v, testDIP42, keyMarketDownload)
		if q != v.market.quick.Peek() || v.page.Peek() != pageMarket || !tt.HasExactText(v.tr(keyDownload)()) {
			t.Fatal(tt.Texts())
		}
		checkDigestHover(t, tt, v, keyReleaseDigestSource, first.SHA256())
		firstRow, ok := tt.Find(first.Name)
		secondRow, found := tt.Find(second.Name)
		action, shown := tt.Find(v.tr(keyDownload)())
		if !ok || !found || !shown || firstRow.W <= dip0 || secondRow.W <= dip0 || action.X < secondRow.X+secondRow.W || action.Y <= firstRow.Y+firstRow.H {
			t.Fatal(firstRow, secondRow, action)
		}
		click(t, tt, v.tr(keyMultiSelect)())
		click(t, tt, second.Name)
		if q.selected.Len() != singleItem || !q.selected.Has(second.ID) {
			t.Fatal(q.selected.Keys())
		}
		task.State = downloader.StatePaused
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if !tt.HasExactText(v.tr(keyResume)()) || !q.selected.Has(second.ID) {
			t.Fatal(tt.Texts())
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		if v.market.quick.Peek() != nil || len(v.tasks.Peek()) != singleItem {
			t.Fatal(v.tasks.Peek())
		}
	}
}

func TestReleaseCatalogDigest(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	sum := strings.Repeat(testA, testDIP64)
	asset := github.Asset{ID: sampleID1, Name: fixtureNativeProjectFile, Size: sampleBytes2, CatalogSHA256: sum}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{asset}}
	v.showTestRelease(r)
	tt.Frame()
	checkDigestHover(t, tt, v, keyMarketDigestSource, sum)
	r.Assets = []github.Asset{asset}
	r.Assets[firstIndex].CatalogSHA256 = emptyString
	v.release.Set(r)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyReleaseUnverified)()) || tt.HasExactText(v.tr(keyTaskSha)()) {
		t.Fatal(tt.Texts())
	}
}

func TestMarketQuickRequiresExpectedDigest(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{})
	tt.Frame()
	item := &app.CatalogItem{}
	item.Package.Name = testNeovim
	a := github.Asset{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes2}
	expected, other := strings.Repeat(testA, testDIP64), strings.Repeat(testB, testDIP64)
	plan := &app.CatalogPlan{RepoID: sampleID8, Owner: testO, Repo: testR, Tag: testV2,
		Files: []app.CatalogFile{{Asset: a, Expected: expected}}}
	r := &marketRelease{tag: plan.Tag, plan: plan, files: []marketFile{{Asset: a}}}
	q := v.market.startQuick(item, r, nil)
	q.dir.Set(testCDownloads)
	q.prepare(r, false)
	q.assets, q.matches = r.quickAssets()
	q.release.Set(r)
	tt.Frame()
	task := downloader.Task{ID: testA, State: downloader.StatePaused, Resource: app.ReleaseResource(plan.RepoID, q.assets, a)}
	check := func(key string) {
		t.Helper()
		tt.Frame()
		if !tt.HasExactText(v.tr(key)()) || !tt.HasExactText(v.tr(keyTaskSha)()) || tt.HasExactText(v.tr(keyReleaseUnverified)()) {
			t.Error(key, tt.Texts())
		}
	}
	checkDigestHover(t, tt, v, keyMarketDigestSource, expected)
	for _, digest := range []string{emptyString, other, strings.ToUpper(expected)} {
		task.ExpectedSHA256 = digest
		v.tasks.Set([]downloader.Task{task})
		if strings.EqualFold(digest, expected) {
			check(keyResume)
		} else {
			check(keyDownload)
		}
	}
	official := task
	official.ExpectedSHA256 = emptyString
	official.Resource.DigestSource, official.Resource.SHA256 = sourceOfficialAPI, expected
	v.tasks.Set([]downloader.Task{official})
	check(keyResume)
	task.State, task.FinalSHA256 = downloader.StateCompleted, other
	v.tasks.Set([]downloader.Task{task})
	check(keyDownload)
	task.FinalSHA256 = expected
	v.tasks.Set([]downloader.Task{task})
	check(keyAssetDownloaded)
	v.tasks.Set(nil)
	for _, digest := range []string{other, expected} {
		h := store.History{TaskID: testB, Tag: plan.Tag, AssetID: a.ID, Size: a.Size, FinalSHA256: digest}
		v.cards.Set([]library.Card{{Entry: store.Entry{Repo: testOR, RepositoryID: plan.RepoID, History: []store.History{h}}}})
		if digest == expected {
			check(keyAssetDownloaded)
		} else {
			check(keyDownload)
		}
	}
}

func TestMarketQuickResumeRequiresLiveDigest(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{})
	tt.Frame()
	sum := strings.Repeat(testA, testDIP64)
	a := github.Asset{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes2, Digest: sampleSha256 + sum}
	plan := &app.CatalogPlan{RepoID: sampleID8, Owner: testO, Repo: testR, Tag: testV2, Provider: sourceOfficialAPI,
		Files: []app.CatalogFile{{Asset: a}}}
	r := &marketRelease{tag: plan.Tag, plan: plan, files: []marketFile{{Asset: a}}}
	item := &app.CatalogItem{}
	item.Package.Name = testNeovim
	q := v.market.startQuick(item, r, nil)
	q.dir.Set(testCDownloads)
	q.prepare(r, false)
	q.assets, q.matches = r.quickAssets()
	q.release.Set(r)
	tt.Frame()
	old := app.ReleaseResource(plan.RepoID, q.assets, a)
	old.SHA256, old.DigestSource = emptyString, emptyString
	for _, expected := range []string{emptyString, strings.Repeat(testB, testDIP64), strings.ToUpper(sum)} {
		for _, state := range []string{downloader.StatePaused, downloader.StateFailed} {
			v.tasks.Set([]downloader.Task{{ID: testA, State: state, Resource: old, ExpectedSHA256: expected}})
			tt.Frame()
			compatible := strings.EqualFold(expected, sum)
			if tt.HasExactText(v.tr(keyDownload)()) == compatible ||
				(tt.HasExactText(v.tr(keyResume)()) || tt.HasExactText(v.tr(keyAssetRetry)())) != compatible {
				t.Error(expected, state, tt.Texts())
			}
		}
	}
}

func TestInlineBatchQueue(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	p := a.Preferences()
	p.Directory = t.TempDir()
	if err = a.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	v.app, v.ctx = a, ctx
	v.background = func(f func()) { f() }
	v.post = v.background
	v.report = func(err error) { t.Fatal(err) }
	v.showDownloads = func() { t.Fatal(pageDownloads) }
	var launched []string
	v.resume = func(id string) { launched = append(launched, id) }
	v.downloadBatch = func(items []downloader.Selection) { v.enqueueDownloads(items, v.navigation, v.cardView) }
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes100, URL: urlGithubComORReleasesDownloadAssetStatus},
		{ID: sampleID2, Name: testLinuxX64Zip, Size: sampleBytes100, URL: urlGithubComORReleasesDownload},
	}}
	v.input.Set(testOR)
	v.showTestRelease(r)
	tt.Frame()
	click(t, tt, v.tr(keyMultiSelect)())
	click(t, tt, v.tr(keyReleaseWindows)())
	click(t, tt, v.tr(keySelectVisible)())
	click(t, tt, v.tr(keyReleaseLinux)())
	click(t, tt, v.tr(keySelectVisible)())
	click(t, tt, v.tr(keyReleasePlatform)())
	click(t, tt, v.tr(keyDownloadSelected)())
	tasks := a.Downloads.Tasks()
	if v.page.Peek() != pageRelease || len(tasks) != wantCount2 || len(launched) != wantCount2 || len(v.tasks.Peek()) != wantCount2 {
		t.Fatal(v.page.Peek(), tasks, launched, tt.Texts())
	}
	if err := os.WriteFile(tasks[firstIndex].Path, make([]byte, sampleBytes100), privateFileMode); err != nil {
		t.Fatal(err)
	}
	tasks[firstIndex].State = downloader.StateCompleted
	tasks[secondIndex].State = downloader.StateDownloading
	tasks[secondIndex].Transferred = testDIP40
	v.tasks.Set(tasks)
	checkInline(t, tt, v, testDIP70, sampleBatch)
}

func TestInlineLibraryDownload(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(cardCount1)
	card := &cards[firstIndex]
	card.RepositoryID = sampleID87
	card.Latest.Owner, card.Latest.Repo, _ = strings.Cut(card.Repo, pathSlash)
	card.Latest.Assets = []github.Asset{{ID: sampleID95, Name: testWinX64Zip, Size: sampleBytes100}}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keyDownloadUpdate)())
	v.download = func(res downloader.Resource, _ string) {
		v.tasks.Set([]downloader.Task{{ID: testA, Resource: res, State: downloader.StateDownloading, Transferred: testDIP42}})
	}
	click(t, tt, v.tr(keyDownload)())
	if v.page.Peek() != pageLibrary || v.inspecting.Peek().id != card.ID || !tt.HasText(testWinX64Zip) {
		t.Fatal(tt.Texts())
	}
	checkInline(t, tt, v, testDIP42, keyReleaseAssets)
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	checkInline(t, tt, v, testDIP42, pageLibrary)
	task := v.tasks.Peek()[firstIndex]
	task.Resource.AssetID += indexStep
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	if tt.HasExactText(v.tr(keyDownloadProgress)() + fmt.Sprintf(paddedPercentFormat, testDIP42)) {
		t.Fatal(tt.Texts())
	}
}

func TestInlineGroupCompletion(t *testing.T) {
	a := downloader.Task{ID: testA, State: downloader.StateDownloading, Resource: downloader.Resource{RepositoryID: sampleID1, Tag: testV2, Size: sampleBytes100}}
	b := a
	b.ID, b.Transferred, b.Resource.Size = testB, testDIP20, testDIP50
	unrelated := a
	unrelated.ID, unrelated.State = testC, downloader.StateCompleted
	previous := inlineTasks([]downloader.Task{a, b, unrelated}, nil)
	a.State = downloader.StateCompleted
	next := inlineTasks([]downloader.Task{a, b, unrelated}, previous)
	sample := transferSample(next, func(downloader.Task) bool { return true })
	if len(next) != wantCount2 || !sample.known || int(sample.percent) != testDIP80 {
		t.Fatal(next, sample)
	}
	b.State = downloader.StateCompleted
	if tasks := inlineTasks([]downloader.Task{a, b}, next); len(tasks) != emptyCount {
		t.Fatal(tasks)
	}
}

func TestMarketAssetHistoryWithoutMembership(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	file := &item.Display.Profiles[firstIndex].Assets[firstIndex]
	data := []byte(testA)
	file.Size = int64(len(data))
	path := filepath.Join(t.TempDir(), file.Name)
	if err = os.WriteFile(path, data, privateFileMode); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	sum := hex.EncodeToString(hash[:])
	item.Market.Assets = []catalog.Asset{{ID: file.ID, Name: file.Name, Size: file.Size, SHA: sum}, {ID: otherMarketAsset, Name: testWindowsX64Exe, Size: file.Size}}
	r := snapshotRelease(&item)
	release := r.identity(&item)
	h := store.History{TaskID: testA, Tag: r.tag, ReleaseID: release.ID, AssetID: r.files[firstIndex].ID, Size: file.Size, Path: path, FinalSHA256: sum}
	tt, v := shellWithTheme(t, false)
	v.ctx = t.Context()
	tt.SetReduceMotion(true)
	v.background = func(f func()) { f() }
	v.post = v.background
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
	tt.Frame()
	setHistory := func(history store.History) {
		v.market.removedDownloads.Set(map[int64]store.Entry{release.RepositoryID: {RepositoryID: release.RepositoryID, Repo: marketRepo(item.Package), History: []store.History{history}}})
		tt.Frame()
	}
	setHistory(h)
	if _, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyShowFile)()); !ok {
		t.Error(keyLibraryDownloaded, tt.Texts())
	}
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	tt.Frame()
	if !tt.HasExactText(file.Name) || !tt.HasExactText(testWindowsX64Exe) || !tt.HasExactText(v.tr(keyAssetDownloaded)()) || !tt.HasExactText(v.tr(keyDownload)()) {
		t.Fatal(tt.Texts())
	}
	if !tt.HasExactText(v.tr(keyOpenDownload)()) || !tt.HasExactText(v.tr(keyOpenDir)()) {
		t.Fatal(tt.Texts())
	}
	for _, lang := range []string{languageEnglish, languageChinese} {
		v.language.Set(lang)
		tt.Resize(testDIP820, testDIP600)
		tt.Frame()
		open, ok := tt.Find(v.tr(keyOpenDownload)())
		dir, found := tt.Find(v.tr(keyOpenDir)())
		if !ok || !found || open.X+open.W > dir.X || dir.X+dir.W > testDIP820 {
			t.Fatal(lang, open, dir, tt.Texts())
		}
		menuPreview(t, tt, t.Name()+hyphen+lang)
	}
	// Replace the saved copy after the view has verified it. Opening must
	// revalidate the bytes, including when the task was cleared from the queue.
	if err := os.WriteFile(path, []byte(testB), privateFileMode); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyOpenDownload)())
	tt.Advance(time.Second)
	if !tt.HasExactText(v.tr(keyAssetMissing)()) || tt.HasExactText(v.tr(keyOpenDownload)()) || tt.HasExactText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	otherRelease, missingDigest := h, h
	otherRelease.ReleaseID += indexStep
	missingDigest.FinalSHA256 = emptyString
	for _, wrong := range []store.History{otherRelease, missingDigest} {
		setHistory(wrong)
		if tt.HasExactText(v.tr(keyAssetDownloaded)()) || tt.HasExactText(v.tr(keyOpenDownload)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestCompactMarketVersionOpensAttachments(t *testing.T) {
	for _, recommended := range []bool{true, false} {
		a, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		file := item.Display.Profiles[firstIndex].Assets[firstIndex]
		item.Market.Assets = []catalog.Asset{{ID: file.ID, Name: file.Name, Size: file.Size}}
		if !recommended {
			item.Package.Profiles, item.Display.Profiles = nil, nil
		}
		tt, v := shellWithTheme(t, recommended)
		tt.SetReduceMotion(true)
		prefs := v.prefs.Peek()
		prefs.CompactMarket = true
		v.prefs.Set(prefs)
		v.market.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		v.app, v.ctx = a, t.Context()
		v.background = func(func()) {}
		r := v.market.releaseFor(item)
		tag, ok := tt.Find(r.tag)
		button, found := tt.AccessByRole(ui.RoleButton, v.tr(keyReleaseAssets)())
		if !ok || !found || !button.Bounds.Contains(tag.Center()) {
			t.Fatal(tag, button)
		}
		tt.SetReduceMotion(false)
		tt.Press(tag.Center(), primaryPointerButton)
		tt.Advance(buttonTiming.Duration)
		if pressed, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyReleaseAssets)()); !ok || pressed.Bounds.Empty() || pressed.Bounds.W >= button.Bounds.W {
			t.Fatal(button.Bounds, pressed.Bounds)
		}
		tt.Release(tag.Center())
		tt.Frame()
		tt.Advance(time.Second)
		tt.SetReduceMotion(true)
		if opened := v.market.item.Peek(); opened == nil || opened.Package.ID != item.Package.ID || v.market.quick.Peek() != nil || v.admitting.PeekHas(r.installer().ID) ||
			!tt.Checked(v.tr(keyReleaseAssets)()) || !tt.HasExactText(file.Name) || len(a.Downloads.Tasks()) != emptyCount {
			t.Fatal(recommended, tt.Texts())
		}
		menuPreview(t, tt, fmt.Sprint(t.Name(), hyphen, recommended))
		click(t, tt, v.tr(keyMarketBack)())
		click(t, tt, item.Package.Name)
		if !tt.Checked(v.tr(keyAppDetails)()) || tt.Checked(v.tr(keyReleaseAssets)()) {
			t.Fatal(recommended, tt.Texts())
		}
	}
}

func TestCompactMarketVersionWaitsForRelease(t *testing.T) {
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	item.Display.Profiles = nil
	item.Market.Assets = nil
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	prefs := v.prefs.Peek()
	prefs.CompactMarket = true
	v.prefs.Set(prefs)
	v.market.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	v.app, v.ctx = a, t.Context()
	v.post = func(f func()) { f() }
	var jobs []func()
	v.background = func(job func()) { jobs = append(jobs, job) }
	a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) { return nil, network.ErrBudget })
	click(t, tt, item.Display.Release.Tag)
	if !v.market.busy.Peek() || !tt.Checked(v.tr(keyReleaseAssets)()) || !tt.HasExactText(v.tr(keyProjectLoading)()) || tt.HasExactText(v.tr(catNoFiles)()) {
		t.Fatal(tt.Texts())
	}
	for _, job := range jobs {
		job()
	}
	tt.Frame()
	if v.market.busy.Peek() || !tt.Checked(v.tr(keyReleaseAssets)()) || tt.HasExactText(v.tr(keyProjectLoading)()) || v.market.quick.Peek() != nil {
		t.Fatal(tt.Texts())
	}
}

func TestCompactMarketVersionClick(t *testing.T) {
	for _, tc := range []struct {
		recommended, alternative bool
		state                    string
	}{
		{true, true, downloader.StateCompleted},
		{true, true, downloader.StateDownloading},
		{false, false, downloader.StateCompleted},
		{true, false, downloader.StateDownloading},
		{true, false, downloader.StatePaused},
		{true, false, downloader.StateFailed},
		{false, false, downloader.StateQueued},
		{false, false, downloader.StateDownloading},
		{false, false, downloader.StateVerifying},
	} {
		a, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		file := &item.Display.Profiles[firstIndex].Assets[firstIndex]
		data := []byte(testA)
		file.Size = int64(len(data))
		hash := sha256.Sum256(data)
		sum := hex.EncodeToString(hash[:])
		item.Market.Assets = []catalog.Asset{
			{ID: file.ID, Name: file.Name, Size: file.Size, SHA: sum},
			{ID: otherMarketAsset, Name: testWindowsX64Exe, Size: file.Size, SHA: sum},
		}
		if !tc.recommended {
			item.Package.Profiles, item.Display.Profiles = nil, nil
		}
		r := snapshotRelease(item)
		release := r.identity(item)
		asset := r.files[firstIndex].Asset
		if tc.alternative {
			asset = r.files[singleItem].Asset
		}
		tt, v := shellWithTheme(t, true)
		tt.SetReduceMotion(true)
		v.ctx = t.Context()
		v.background = func(f func()) { f() }
		v.post = v.background
		prefs := v.prefs.Peek()
		prefs.CompactMarket = true
		v.prefs.Set(prefs)
		v.market.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		if tc.recommended && !tc.alternative || tc.state == downloader.StateCompleted {
			path := filepath.Join(t.TempDir(), asset.Name)
			if err := os.WriteFile(path, data, privateFileMode); err != nil {
				t.Fatal(err)
			}
			h := store.History{TaskID: testA, Tag: r.tag, ReleaseID: release.ID, AssetID: asset.ID, Size: asset.Size, Path: path, FinalSHA256: sum}
			v.market.removedDownloads.Set(map[int64]store.Entry{release.RepositoryID: {RepositoryID: release.RepositoryID, Repo: marketRepo(item.Package), History: []store.History{h}}})
		}
		if tc.state != downloader.StateCompleted {
			v.tasks.Set([]downloader.Task{{ID: testB, State: tc.state, Resource: app.ReleaseResource(release.RepositoryID, release, asset), ExpectedSHA256: sum}})
		}
		tt.Frame()
		tt.Advance(time.Second)
		if tt.HasText(v.tr(keyDownloadProgress)()) || tt.HasExactText(v.tr(downloader.StateQueued)()) || tt.HasExactText(v.tr(downloader.StateVerifying)()) {
			t.Fatal(tt.Texts())
		}
		if tc.state == downloader.StateFailed && tt.HasExactText(v.tr(keyAssetRetry)()) {
			t.Fatal(tt.Texts())
		}
		if (tc.alternative || !tc.recommended) && tc.state == downloader.StateCompleted {
			v.assetFiles.unreadable.Add(testA)
			tt.Frame()
		}
		if tt.HasExactText(v.tr(keyAssetRetry)()) || tt.HasExactText(v.tr(keyResume)()) {
			t.Fatal(tc, tt.Texts())
		}
		tag, ok := tt.Find(r.tag)
		if !ok {
			t.Error(tc, tt.Texts())
			continue
		}
		v.app = a
		v.background = func(func()) {}
		tt.ClickAt(tag.Center())
		tt.Frame()
		if v.market.item.Peek() == nil || v.market.quick.Peek() != nil || v.admitting.PeekHas(r.installer().ID) || !tt.Checked(v.tr(keyReleaseAssets)()) {
			t.Error(tc, tt.Texts())
		}
	}
}

func TestCompactMarketManualCopyDuringCheck(t *testing.T) {
	for _, failed := range []bool{false, true} {
		a, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		file := item.Display.Profiles[firstIndex].Assets[firstIndex]
		data := []byte(testA)
		hash := sha256.Sum256(data)
		sum := hex.EncodeToString(hash[:])
		item.Market.Assets = []catalog.Asset{
			{ID: file.ID, Name: file.Name, Size: file.Size},
			{ID: otherMarketAsset, Name: testWindowsX64Exe, Size: int64(len(data)), SHA: sum},
		}
		tt, v := shellWithTheme(t, true)
		tt.SetReduceMotion(true)
		v.ctx = t.Context()
		v.post = func(f func()) { f() }
		v.background = v.post
		prefs := v.prefs.Peek()
		prefs.CompactMarket = true
		v.prefs.Set(prefs)
		v.market.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		r := v.market.releaseFor(item)
		release := r.identity(item)
		manual := r.files[singleItem].Asset
		path := filepath.Join(t.TempDir(), manual.Name)
		h := store.History{TaskID: testA, Tag: r.tag, ReleaseID: release.ID, AssetID: manual.ID, Size: manual.Size, Path: path, FinalSHA256: sum}
		v.market.removedDownloads.Set(map[int64]store.Entry{release.RepositoryID: {RepositoryID: release.RepositoryID, Repo: marketRepo(item.Package), History: []store.History{h}}})
		tt.Frame()
		if !v.assetFiles.missing.PeekHas(h.TaskID) {
			t.Fatal(tt.Texts())
		}
		if err := os.WriteFile(path, data, privateFileMode); err != nil {
			t.Fatal(err)
		}
		var checks []func()
		if failed {
			v.tasks.Set([]downloader.Task{{ID: testB, State: downloader.StateFailed, Resource: app.ReleaseResource(release.RepositoryID, release, manual), ExpectedSHA256: sum}})
			tt.Frame()
			v.assetFiles.missing.Delete(h.TaskID)
			v.assetFiles.unreadable.Add(h.TaskID)
			tt.Frame()
			if tt.HasExactText(v.tr(keyAssetRetry)()) || !tt.HasExactText(r.tag) {
				t.Error(tt.Texts())
			}
		} else {
			tt.SetWindowActive(false)
			tt.Frame()
			v.background = func(job func()) { checks = append(checks, job) }
			tt.SetWindowActive(true)
			tt.Frame()
			if len(checks) != singleItem || tt.HasExactText(v.tr(keyMarketDownload)()) {
				t.Fatal(len(checks), tt.Texts())
			}
		}
		a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) { return nil, network.ErrBudget })
		v.app = a
		v.background = func(job func()) { checks = append(checks, job) }
		click(t, tt, r.tag)
		if opened := v.market.item.Peek(); opened == nil || opened.Package.ID != item.Package.ID || v.market.quick.Peek() != nil || v.admitting.PeekHas(r.installer().ID) {
			t.Fatal(failed, tt.Texts())
		}
		// The attachment list may supersede the initial activation check.
		v.background = v.post
		for _, check := range checks {
			check()
			tt.Frame()
		}
		if v.assetFiles.missing.PeekHas(h.TaskID) || v.assetFiles.rechecking.PeekHas(h.TaskID) || len(a.Downloads.Tasks()) != emptyCount {
			t.Error(tt.Texts())
		}
	}
}

func TestCompactMarketRemovedTransfer(t *testing.T) {
	tt, v, view, c := compactTrackedFixture(t)
	item := &view.Items[firstIndex]
	item.Package.Profiles, item.Display.Profiles = nil, nil
	file := c.Latest.Assets[firstIndex]
	file.Size = sampleBytes100
	c.Latest.Assets = []github.Asset{file}
	setCompactTrackedCard(t, tt, v, view, c)
	task := downloader.Task{ID: testA, Resource: app.ReleaseResource(c.RepositoryID, c.Latest, file), State: downloader.StateDownloading, Transferred: testDIP42}
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	if tt.HasText(v.tr(keyDownloadProgress)()) || !tt.HasExactText(c.Latest.Tag) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, item.Package.Name)
	checkInline(t, tt, v, testDIP42, catalogDetail)
	file.ID += indexStep
	c.Latest.Assets = []github.Asset{file}
	setCompactTrackedCard(t, tt, v, view, c)
	if tt.HasExactText(v.tr(keyDownloadProgress)()+fmt.Sprintf(paddedPercentFormat, testDIP42)) || !tt.HasExactText(v.tr(keyMarketDownload)()) {
		t.Fatal(tt.Texts())
	}
}

func TestMarketAttachmentRefreshPosition(t *testing.T) {
	tt, v, view, c := compactTrackedFixture(t)
	tt.Resize(testDIP1040, testDIP760)
	tt.SetScale(testRatio1p5)
	tt.Frame()
	file := c.Latest.Assets[firstIndex]
	c.Latest.Assets = nil
	for n := range sampleCount30 {
		file.ID += indexStep
		file.Name = fmt.Sprintf(testAssetZip, n)
		c.Latest.Assets = append(c.Latest.Assets, file)
	}
	setCompactTrackedCard(t, tt, v, view, c)
	click(t, tt, view.Items[firstIndex].Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	click(t, tt, v.tr(keyMultiSelect)())
	click(t, tt, v.tr(keySelectVisible)())
	name := c.Latest.Assets[firstIndex].Name
	start, ok := tt.Find(name)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Scroll(start.Center(), dip0, testDIP650)
	tt.Frame()
	tt.Advance(time.Second)
	before, ok := tt.Find(name)
	if !ok || before.Y >= start.Y {
		t.Fatal(start, before)
	}
	c.Latest.FetchedAt = time.Now()
	c.Checked = c.Latest.FetchedAt
	setCompactTrackedCard(t, tt, v, view, c)
	tt.Advance(time.Second)
	after, ok := tt.Find(name)
	if !ok || before.Y != after.Y || !tt.HasExactText(fmt.Sprintf(v.tr(keyMarketBulk)(), len(c.Latest.Assets))) {
		t.Fatal(before, after, tt.Texts())
	}
}

func compactTrackedFixture(t *testing.T) (*ui.Tester, *desktopShell, *app.CatalogView, library.Card) {
	t.Helper()
	a, view := libraryMarketFixture(t)
	a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return nil, network.ErrBudget
	})
	item := &view.Items[firstIndex]
	tt, v := shellWithTheme(t, true)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	prefs := v.prefs.Peek()
	prefs.CompactMarket = true
	prefs.Library.IncludePrereleases = item.Package.Policy.Channel == catalog.Mixed
	v.prefs.Set(prefs)
	v.market.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	snapshot := v.market.releaseFor(item)
	r := snapshot.identity(item)
	r.ID += indexStep
	r.Tag = testV2
	file := snapshot.files[firstIndex].Asset
	file.ID += indexStep
	file.Name = testWinX64Zip
	r.Assets = []github.Asset{file}
	v.app = a
	v.post = func(f func()) { f() }
	v.background = v.post
	return tt, v, view, library.Card{Entry: store.Entry{ID: sampleID1, Repo: marketRepo(item.Package), RepositoryID: r.RepositoryID, Tracking: true}, Latest: r, Checked: time.Now()}
}

func setCompactTrackedCard(t *testing.T, tt *ui.Tester, v *desktopShell, view *app.CatalogView, card library.Card) {
	t.Helper()
	cards := []library.Card{card}
	v.market.tracked = prepareTrackedMarketReleases(t.Context(), view, cards, v.prefs.Peek().Library.IncludePrereleases, v.market.tracked)
	v.cards.Set(cards)
	tt.Frame()
}

func TestCompactMarketEmptyRelease(t *testing.T) {
	tt, v, view, card := compactTrackedFixture(t)
	card.Latest.Assets = nil
	setCompactTrackedCard(t, tt, v, view, card)
	click(t, tt, card.Latest.Tag)
	if v.market.quick.Peek() != nil || v.market.item.Peek() == nil || !tt.Checked(v.tr(keyReleaseAssets)()) || !tt.HasExactText(v.tr(catNoFiles)()) ||
		tt.HasExactText(v.market.marketSnapshot(&view.Items[firstIndex]).tag) {
		t.Fatal(tt.Texts())
	}
}

func TestCompactLibraryVersionRecovery(t *testing.T) {
	for _, state := range []string{downloader.StatePaused, downloader.StateFailed, downloader.StateCompleted} {
		tt, v, view, card := compactTrackedFixture(t)
		v.app = nil
		prefs := v.prefs.Peek()
		prefs.CompactLibrary = true
		v.prefs.Set(prefs)
		v.page.Set(pageLibrary)
		r := card.Latest
		file := r.Assets[firstIndex]
		if state == downloader.StateCompleted {
			card.History = []store.History{{TaskID: testA, Tag: r.Tag, ReleaseID: r.ID, AssetID: file.ID, Size: file.Size, Path: filepath.Join(t.TempDir(), file.Name)}}
		} else {
			v.tasks.Set([]downloader.Task{{ID: testA, State: state, Resource: app.ReleaseResource(card.RepositoryID, r, file)}})
		}
		setCompactTrackedCard(t, tt, v, view, card)
		tt.Advance(time.Second)
		if tt.HasExactText(v.tr(keyResume)()) || tt.HasExactText(v.tr(keyAssetRetry)()) {
			t.Fatal(state, tt.Texts())
		}
		click(t, tt, r.Tag)
		want := emptyString
		if state == downloader.StateCompleted {
			// The history entry points at a missing file. Use the normal download entry.
			want = keyReleaseAssets
		}
		if got := v.inspecting.Peek(); got.id != card.ID || got.tab != want {
			t.Error(state, got, want)
		}
	}
}

func TestCompactLibraryDuringMarketRetry(t *testing.T) {
	tt, v, view, card := compactTrackedFixture(t)
	prefs := v.prefs.Peek()
	prefs.CompactLibrary = true
	v.prefs.Set(prefs)
	a := v.app
	v.app = nil
	v.page.Set(pageLibrary)
	setCompactTrackedCard(t, tt, v, view, card)
	r := card.Latest
	task := downloader.Task{ID: testA, State: downloader.StateFailed, Resource: app.ReleaseResource(card.RepositoryID, r, r.Assets[firstIndex])}
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	v.page.Set(pageMarket)
	v.app = a
	tt.Frame()
	click(t, tt, view.Items[firstIndex].Package.Name)
	for _, state := range []string{downloader.StateQueued, downloader.StateDownloading} {
		task.State = state
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
	}
	if v.market.item.Peek() == nil {
		t.Fatal(tt.Texts())
	}
	v.market.item.Set(nil)
	v.app = nil
	v.page.Set(pageLibrary)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText(v.tr(keyDownloadProgress)()) || !tt.HasExactText(r.Tag) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, r.Tag)
	if v.inspecting.Peek().id != card.ID || v.inspecting.Peek().tab != emptyString {
		t.Fatal(v.inspecting.Peek())
	}
}

func TestCompactMarketTrackedDetail(t *testing.T) {
	tt, v, view, card := compactTrackedFixture(t)
	item := &view.Items[firstIndex]
	r := card.Latest
	file := r.Assets[firstIndex]
	snapshot := v.market.marketSnapshot(item)
	setCompactTrackedCard(t, tt, v, view, card)
	var jobs []func()
	v.background = func(job func()) { jobs = append(jobs, job) }
	click(t, tt, item.Package.Name)
	if !tt.HasExactText(r.Tag) || tt.HasExactText(snapshot.tag) || !v.market.busy.Peek() {
		t.Fatal(tt.Texts())
	}
	for _, run := range jobs {
		run()
	}
	tt.Frame()
	if v.market.busy.Peek() || tt.HasExactText(snapshot.tag) || !tt.HasExactText(r.Tag) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseAssets)())
	if !tt.HasExactText(file.Name) {
		t.Fatal(tt.Texts())
	}
	// An edited asset must also invalidate the open attachment list when
	// the tag and release ID stay the same.
	file.ID += indexStep
	file.Name = testAppZip
	card.Latest.Assets = []github.Asset{file}
	setCompactTrackedCard(t, tt, v, view, card)
	if !tt.HasExactText(file.Name) || tt.HasExactText(testWinX64Zip) {
		t.Error(tt.Texts())
	}
	card.Latest.Tag = testV1
	card.Latest.ID += indexStep
	setCompactTrackedCard(t, tt, v, view, card)
	if tt.HasExactText(r.Tag) || !tt.HasExactText(card.Latest.Tag) {
		t.Error(tt.Texts())
	}
	q := v.market.startQuick(item, &v.market.tracked[item].matched, nil)
	if q == nil || q.history != card.Latest.ID || q.historyTag != card.Latest.Tag {
		t.Fatal(q)
	}
}

func TestCompactMarketChangedRecommendation(t *testing.T) {
	if !marketDeviceTarget(catalog.Windows, catalog.X64) {
		t.Skip(testWinX64Zip)
	}
	tt, v, view, card := compactTrackedFixture(t)
	item := &view.Items[firstIndex]
	snapshot := v.market.marketSnapshot(item)
	asset := snapshot.installer()
	asset.ID += indexStep
	asset.Name = strings.ReplaceAll(asset.Name, snapshot.tag, card.Latest.Tag)
	card.Latest.Assets = []github.Asset{asset}
	card.Checked = time.Now().Add(-time.Minute)
	setCompactTrackedCard(t, tt, v, view, card)
	click(t, tt, item.Package.Name)
	if !tt.HasExactText(asset.Name) {
		t.Fatal(tt.Texts())
	}
	// A newer cache entry can be discovered by admission before the
	// library observer publishes its next card snapshot.
	next := card.Latest
	next.ID += indexStep
	next.Tag = testV1
	next.FetchedAt, next.PublishedAt, next.Provider = time.Now(), card.Checked, sourceOfficialAPI
	replacement := asset
	replacement.ID += indexStep
	replacement.State = sampleUploaded
	replacement.Name = strings.ReplaceAll(asset.Name, card.Latest.Tag, next.Tag)
	replacement.URL = githubBaseURL + card.Repo + pathReleasesDownload + next.Tag + pathSlash + replacement.Name
	next.Assets = []github.Asset{replacement}
	if err := v.app.GitHub.SaveRepositoryRelease(t.Context(), card.RepositoryID, next, emptyString, v.prefs.Peek().Library.IncludePrereleases); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyMarketDownload)())
	tt.Frame()
	if tt.HasExactText(asset.Name) || !tt.HasExactText(replacement.Name) || !tt.HasExactText(v.tr(keyMarketChanged)()) || len(v.app.Downloads.Tasks()) != emptyCount {
		t.Fatal(tt.Texts())
	}
}

func TestMarketRecommendationRechecksOpenPlan(t *testing.T) {
	if !marketDeviceTarget(catalog.Windows, catalog.X64) {
		t.Skip(testWinX64Zip)
	}
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	_, v := shellWithTheme(t, false)
	v.app, v.ctx = a, t.Context()
	v.market.view.Set(view)
	choice := v.market.choice(item)
	shown, err := v.market.marketRelease(v.ctx, item, choice, false)
	if err != nil {
		t.Fatal(err)
	}
	file := shown.installer()
	r := shown.identity(item)
	if file.ID == unsetID {
		t.Fatal(shown)
	}
	r.FetchedAt, r.Provider = time.Now(), sourceOfficialAPI
	r.Cached = false
	file.State = sampleUploaded
	file.URL = githubBaseURL + marketRepo(item.Package) + pathReleasesDownload + r.Tag + pathSlash + file.Name
	other := file
	other.ID += indexStep
	other.Name = testA + hyphen + file.Name
	other.URL = githubBaseURL + marketRepo(item.Package) + pathReleasesDownload + r.Tag + pathSlash + other.Name
	r.Assets = []github.Asset{file, other}
	if err := a.GitHub.SaveRepositoryRelease(v.ctx, r.RepositoryID, r, r.Tag, false); err != nil {
		t.Fatal(err)
	}
	for _, current := range []*marketRelease{shown, v.market.marketSnapshot(item)} {
		updated, err := v.market.resolveRecommendation(v.ctx, item, choice, current, current.installer())
		if err != catalog.ErrChanged || updated == nil || updated.installer().ID != unsetID {
			t.Fatal(err, updated)
		}
	}
}

func TestMarketCardRecommendedDownload(t *testing.T) {
	for _, compact := range []bool{false, true} {
		a, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		tt, v := shellWithTheme(t, compact)
		tt.SetReduceMotion(true)
		prefs := v.prefs.Peek()
		prefs.Directory = t.TempDir()
		v.prefs.Set(prefs)
		v.market.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		tt.Advance(time.Second)
		v.app, v.ctx = a, t.Context()
		v.post = func(f func()) { f() }
		var jobs []func()
		v.background = func(job func()) { jobs = append(jobs, job) }
		var started []string
		v.resume = func(id string) { started = append(started, id) }
		label := v.tr(keyMarketDownload)()
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || button.Bounds.Empty() {
			t.Fatal(tt.Texts())
		}
		tt.SetReduceMotion(false)
		tt.Press(button.Bounds.Center(), primaryPointerButton)
		tt.Frame()
		tt.Advance(buttonTiming.Duration)
		pressed, ok := tt.AccessByRole(ui.RoleButton, label)
		// Only the recommended download has a press scale on standard cards.
		direct := marketDeviceTarget(catalog.Windows, catalog.X64)
		if !ok || pressed.Disabled || pressed.Bounds.Empty() || direct && pressed.Bounds.W >= button.Bounds.W {
			t.Fatal(button.Bounds, pressed.Bounds)
		}
		tt.Release(button.Bounds.Center())
		tt.Frame()
		tt.Advance(time.Second)
		if !direct {
			if v.market.quick.Peek() == nil || len(started) != emptyCount || len(a.Downloads.Tasks()) != emptyCount {
				t.Fatal(tt.Texts())
			}
			continue
		}
		waiting, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || !waiting.Busy || !waiting.Disabled || len(jobs) != singleItem || v.market.quick.Peek() != nil {
			t.Fatal(waiting, len(jobs), tt.Texts())
		}
		v.background = v.post
		jobs[firstIndex]()
		tt.Frame()
		tasks := a.Downloads.Tasks()
		file := item.Display.Profiles[firstIndex].Assets[firstIndex]
		if len(tasks) != singleItem || len(started) != singleItem || started[firstIndex] != tasks[firstIndex].ID ||
			tasks[firstIndex].Path != filepath.Join(prefs.Directory, file.Name) || v.market.item.Peek() != nil || v.market.quick.Peek() != nil {
			t.Fatal(tasks, started, tt.Texts())
		}
		task := tasks[firstIndex]
		task.State, task.Transferred = downloader.StateDownloading, task.Resource.Size/centerDivisor
		v.tasks.Set([]downloader.Task{task})
		if compact {
			prefs.CompactMarket = true
			v.prefs.Set(prefs)
			tt.Frame()
			if tt.HasText(v.tr(keyDownloadProgress)()) || !tt.HasExactText(task.Resource.Tag) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, t.Name())
		} else {
			checkInline(t, tt, v, percentScale/centerDivisor, fmt.Sprint(t.Name(), compact))
		}
		task.State = downloader.StateFailed
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if compact {
			if tt.HasExactText(v.tr(keyAssetRetry)()) || !tt.HasExactText(task.Resource.Tag) {
				t.Fatal(tt.Texts())
			}
			v.background = func(func()) {}
			click(t, tt, task.Resource.Tag)
			if v.market.item.Peek() == nil || !tt.Checked(v.tr(keyReleaseAssets)()) || !tt.HasExactText(v.tr(keyAssetRetry)()) {
				t.Fatal(tt.Texts())
			}
		} else if !tt.HasExactText(v.tr(keyAssetRetry)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestMarketCardMenuOpensPicker(t *testing.T) {
	for _, compact := range []bool{false, true} {
		_, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		tt, v := shellWithTheme(t, compact)
		tt.SetReduceMotion(true)
		prefs := v.prefs.Peek()
		prefs.CompactMarket = compact
		v.prefs.Set(prefs)
		v.market.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		r := v.market.releaseFor(item)
		file := r.files[firstIndex].Asset
		release := r.identity(item)
		v.tasks.Set([]downloader.Task{{ID: testA, State: downloader.StateCompleted, Resource: app.ReleaseResource(release.RepositoryID, release, file)}})
		tt.Frame()
		title, found := tt.Find(item.Package.Name)
		if !found {
			t.Fatal(tt.Texts())
		}
		tt.RightClickAt(title.Center())
		tt.Frame()
		click(t, tt, v.tr(keyCopyName)())
		if tt.Clipboard() != item.Package.Name {
			t.Fatal(tt.Clipboard())
		}
		tt.RightClickAt(title.Center())
		tt.Frame()
		click(t, tt, v.tr(keyMarketDownload)())
		if v.market.quick.Peek() == nil || v.admitting.PeekHas(file.ID) || v.market.item.Peek() != nil {
			t.Fatal(compact, tt.Texts())
		}
	}
}

func TestMarketRedownloadColor(t *testing.T) {
	_, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	setup := github.Asset{ID: sampleID1, Name: marketTestSetup, Size: sampleBytes100}
	plan := &app.CatalogPlan{Tag: marketTestTag, RepoID: item.Package.Repository.NumericID(), ReleaseID: sampleID8,
		Files: []app.CatalogFile{{Asset: setup}}}
	r := &marketRelease{tag: marketTestTag, plan: plan, files: []marketFile{{Asset: setup, recommended: true}}}
	task := downloader.Task{ID: testA, State: downloader.StateCompleted, Resource: app.ReleaseResource(plan.RepoID, r.identity(item), setup)}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		v.market.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		v.market.rememberRelease(item, r)
		v.tasks.Set([]downloader.Task{task})
		label := v.tr(keyDownloadAgain)()
		check := func(name string) ui.Point {
			t.Helper()
			tt.Frame()
			tt.Advance(time.Second)
			btn, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || btn.Bounds.Empty() {
				t.Fatal(name, tt.Texts())
			}
			menuPreview(t, tt, name)
			// Check the dominant channel across the button, independent of text and icon rendering.
			img := tt.Image()
			scale := float32(img.Bounds().Dx()) / v.viewport.Peek().Width
			b := btn.Bounds
			var red, green, blue int
			for y := int(b.Y * scale); y < int((b.Y+b.H)*scale); y++ {
				for x := int(b.X * scale); x < int((b.X+b.W)*scale); x++ {
					c := img.RGBAAt(x, y)
					red += int(c.R)
					green += int(c.G)
					blue += int(c.B)
				}
			}
			pixels := (int((b.X+b.W)*scale) - int(b.X*scale)) * (int((b.Y+b.H)*scale) - int(b.Y*scale))
			if green <= max(red, blue) || dark && green > darkGreenLimit*pixels {
				t.Error(name, red, green, blue)
			}
			return b.Center()
		}
		probe := func(name string) {
			t.Helper()
			name = fmt.Sprint(t.Name(), hyphen, dark, hyphen, name)
			center := check(name)
			if err := tt.Focus(label); err != nil {
				t.Fatal(err)
			}
			check(name + hyphen + keyDownloadAgain)
			tt.MoveTo(center)
			check(name + hyphen + keyActive)
			tt.Press(center, primaryPointerButton)
			check(name + hyphen + keyDownload)
			tt.Release(ui.Point{})
			tt.MoveTo(ui.Point{})
			tt.Frame()
			if dark {
				v.admitting.Add(setup.ID)
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				menuPreview(t, tt, name+hyphen+keyWaitingIo)
				// The spinner is the only feedback during admission. Its
				// brightest stroke must survive the disabled button state.
				img := tt.Image()
				scale := float32(img.Bounds().Dx()) / v.viewport.Peek().Width
				var brightest uint8
				for y := int((center.Y - dip10) * scale); y < int((center.Y+dip10)*scale); y++ {
					for x := int((center.X - dip10) * scale); x < int((center.X+dip10)*scale); x++ {
						brightest = max(brightest, img.RGBAAt(x, y).B)
					}
				}
				if brightest < minBusyBlue {
					t.Error(name, brightest)
				}
				v.admitting.Delete(setup.ID)
				tt.Frame()
			}
		}
		probe(pageMarket)
		prefs := v.prefs.Peek()
		prefs.CompactMarket = true
		v.prefs.Set(prefs)
		tt.Frame()
		tt.Advance(time.Second)
		tag, found := tt.Find(marketTestTag)
		title, named := tt.Find(item.Package.Name)
		if !found || !named || tag.Y <= title.Y || tt.HasExactText(label) {
			t.Fatal(title, tag, tt.Texts())
		}
		tt.MoveTo(tag.Center())
		tt.Frame()
		menuPreview(t, tt, fmt.Sprint(t.Name(), hyphen, dark, hyphen, keyCompactPreview))
		tt.RightClickAt(title.Center())
		tt.Frame()
		if !tt.HasExactText(v.tr(keyMarketSave)()) || tt.HasExactText(label) {
			t.Fatal(tt.Texts())
		}
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		tt.ClickAt(tag.Center())
		tt.Frame()
		if v.market.item.Peek() == nil || v.market.quick.Peek() != nil || !tt.Checked(v.tr(keyReleaseAssets)()) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyAppDetails)())
		probe(keyAppDetails)
	}
}

func TestMarketRecommendedProgress(t *testing.T) {
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.market.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	setup := github.Asset{ID: sampleID1, Name: marketTestSetup, Size: sampleBytes100}
	zip := github.Asset{ID: sampleID2, Name: marketTestPortable, Size: sampleBytes100}
	plan := &app.CatalogPlan{Tag: marketTestTag, RepoID: item.Package.Repository.NumericID(), ReleaseID: sampleID8,
		Files: []app.CatalogFile{{Asset: setup}, {Asset: zip}}}
	r := &marketRelease{tag: marketTestTag, publishedAt: time.Now(), plan: plan, files: []marketFile{{Asset: setup, recommended: true}, {Asset: zip}}}
	resolver := catalogUI{v: &desktopShell{app: a}}
	changed := setup
	changed.Size++
	if _, err := resolver.resolveRecommendation(t.Context(), item, v.market.choice(item), r, changed); err != catalog.ErrChanged {
		t.Fatal(err)
	}
	// The selected file is still listed, but is no longer the sole recommendation.
	for _, alternative := range []bool{false, true} {
		updated := *r
		updated.files = []marketFile{{Asset: setup}, {Asset: zip, recommended: alternative}}
		if _, err := resolver.resolveRecommendation(t.Context(), item, v.market.choice(item), &updated, setup); err != catalog.ErrChanged {
			t.Error(alternative, err)
		}
	}
	v.market.rememberRelease(item, r)
	v.market.item.Set(item)
	tt.Frame()
	tt.Advance(time.Second)
	button := v.tr(keyMarketDownload)()
	normal, ok := tt.AccessByRole(ui.RoleButton, button)
	if !ok || !tt.HasExactText(setup.Name) || !tt.HasExactText(date(r.publishedAt)) {
		t.Fatal(tt.Texts())
	}
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	menuPreview(t, tt, t.Name()+hyphen+keyMarketPublishedTime)
	stamp, hasTime := tt.Find(date(r.publishedAt))
	version, found := tt.Find(v.tr(keyDetailVersion)())
	if !hasTime || !found || stamp.Y <= version.Y {
		t.Fatal(stamp, version, tt.Texts())
	}
	tt.Resize(testDIP1180, testDIP840)
	tt.Frame()
	tt.SetReduceMotion(false)
	tt.Press(normal.Bounds.Center(), primaryPointerButton)
	tt.Frame()
	tt.Advance(buttonTiming.Duration)
	pressed, ok := tt.AccessByRole(ui.RoleButton, button)
	if !ok || pressed.Bounds.W >= normal.Bounds.W {
		t.Error(normal.Bounds, pressed.Bounds)
	}
	tt.Release(normal.Bounds.Center())
	tt.Frame()
	if v.market.quick.Peek() != nil {
		t.Fatal(tt.Texts())
	}
	tt.SetReduceMotion(true)
	release := r.identity(item)
	task := downloader.Task{ID: testA, State: downloader.StateDownloading, Transferred: testDIP42,
		Resource: app.ReleaseResource(release.RepositoryID, release, zip)}
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	if !tt.HasExactText(button) {
		t.Fatal(tt.Texts())
	}
	task.Resource = app.ReleaseResource(release.RepositoryID, release, setup)
	// Exercise the actual reveal in the narrow layout. Byte updates must not
	// restart it, and the next row must remain at its original position.
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	start, ok := tt.AccessByRole(ui.RoleButton, button)
	link := fmt.Sprintf(v.tr(keyDetailFiles)(), len(r.files))
	before, linked := tt.Find(link)
	if !ok || !linked {
		t.Fatal(tt.Texts())
	}
	tt.SetReduceMotion(false)
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	progress := func() ui.Rect {
		t.Helper()
		label := v.tr(keyDownloadProgress)() + fmt.Sprintf(paddedPercentFormat, task.Transferred)
		bar, found := tt.AccessByRole(ui.RoleProgress, label)
		if !found {
			t.Fatal(label, tt.Texts())
		}
		return bar.Bounds
	}
	tt.Advance(testMilliseconds50 * time.Millisecond)
	mid := progress()
	menuPreview(t, tt, t.Name()+hyphen+keyCancelDownload+hyphen+keyWorking)
	task.Transferred++
	v.tasks.Set([]downloader.Task{task})
	tt.Advance(testMilliseconds200 * time.Millisecond)
	end := progress()
	after, linked := tt.Find(link)
	if !linked || before != after || mid.W >= start.Bounds.W || mid.W <= end.W || end.X != start.Bounds.X || end.H != start.Bounds.H {
		t.Fatal(start.Bounds, mid, end, before, after)
	}
	menuPreview(t, tt, t.Name()+hyphen+keyCancelDownload)
	task.Transferred--
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1180, testDIP840)
	tt.Frame()
	set := func(state, label string) {
		t.Helper()
		task.State = state
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if !tt.HasExactText(v.tr(label)()) {
			t.Fatal(label, tt.Texts())
		}
	}
	set(downloader.StateQueued, downloader.StateQueued)
	tt.Resize(testDIP820, testDIP600)
	set(downloader.StateResolving, downloader.StateResolving)
	for _, lang := range []string{languageEnglish, languageChinese} {
		v.language.Set(lang)
		tt.Frame()
		menuPreview(t, tt, t.Name()+hyphen+downloader.StateResolving+hyphen+lang)
		spinner, found := tt.AccessByRole(ui.RoleProgress, v.tr(downloader.StateResolving)())
		cancel, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyCancelDownload)())
		if !found || !ok || spinner.Bounds.Center().Y < cancel.Bounds.Center().Y-dip1 || spinner.Bounds.Center().Y > cancel.Bounds.Center().Y+dip1 {
			t.Error(lang, spinner.Bounds, cancel.Bounds)
		}
	}
	tt.Resize(testDIP1180, testDIP840)
	task.State = downloader.StateDownloading
	v.tasks.Set([]downloader.Task{task})
	checkInline(t, tt, v, testDIP42, t.Name())
	sibling := task
	sibling.ID = testB
	sibling.Resource = app.ReleaseResource(release.RepositoryID, release, zip)
	checkDetailCancel(t, tt, v, task, sibling, testDIP42, keyMarketDownload)
	// A replacement generation cannot complete a previous cancellation.
	set(downloader.StateResolving, downloader.StateResolving)
	click(t, tt, v.tr(keyCancelDownload)())
	task.Generation++
	task.State = downloader.StateDownloading
	v.tasks.Set([]downloader.Task{task})
	v.stopping.Delete(task.ID)
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if !tt.HasExactText(v.tr(keyCancelingDownload)()) {
		t.Error(tt.Texts())
	}
	tt.Advance(time.Second)
	if tt.HasExactText(v.tr(downloader.StateCanceled)()) || !tt.HasExactText(v.tr(keyDownloadProgress)()+fmt.Sprintf(paddedPercentFormat, testDIP42)) {
		t.Fatal(tt.Texts())
	}
	set(downloader.StatePaused, keyResume)
	set(downloader.StateFailed, keyAssetRetry)
	set(downloader.StateFinalizing, downloader.StateFinalizing)
	set(downloader.StateCompleted, keyDownloadAgain)
	set(downloader.StateCanceled, keyMarketDownload)
	v.market.item.Set(nil)
	tt.Frame()
	// With no recommendation the card must still let the user choose.
	ambiguous := *r
	ambiguous.files = []marketFile{{Asset: setup}, {Asset: zip}}
	v.market.rememberRelease(item, &ambiguous)
	v.market.item.Set(item)
	tt.Frame()
	tt.Advance(time.Second)
	task.State = downloader.StateDownloading
	sibling.Resource.Tag = testOlderRelease
	v.window.SetTheme(v.dark)
	checkDetailCancel(t, tt, v, task, sibling, testDIP42, keyMarketDownload)
	v.market.item.Set(nil)
	v.tasks.Set(nil)
	tt.Frame()
	click(t, tt, button)
	if v.market.quick.Peek() == nil {
		t.Fatal(tt.Texts())
	}
}

func TestInlineMarketDownload(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
		}
		item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
		item.Display.Profiles[firstIndex].Assets[firstIndex].Size = sampleBytes100
		v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
		v.page.Set(pageMarket)
		tt.Frame()
		r := v.market.releaseFor(&item)
		task := downloader.Task{ID: testA, Resource: app.ReleaseResource(item.Package.Repository.NumericID(), github.Release{Tag: r.tag}, r.files[firstIndex].Asset), State: downloader.StateDownloading, Transferred: testDIP42}
		v.tasks.Set([]downloader.Task{task})
		checkInline(t, tt, v, testDIP42, pageMarket)
		click(t, tt, item.Package.Name)
		checkInline(t, tt, v, testDIP42, catalogDetail)
		click(t, tt, v.tr(keyReleaseAssets)())
		checkInline(t, tt, v, testDIP42, catalogDetail+hyphen+keyReleaseAssets)
		if tt.HasExactText(v.tr(keyDownload)()) {
			t.Fatal(tt.Texts())
		}
		task.Resource.Tag = sampleChanged
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if !tt.HasExactText(v.tr(keyDownload)()) || tt.HasText(v.tr(keyDownloadProgress)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func checkDetailCancel(t *testing.T, tt *ui.Tester, v *desktopShell, task, sibling downloader.Task, percent int, restored string) {
	t.Helper()
	v.tasks.Set([]downloader.Task{task, sibling})
	tt.Frame()
	var calls []string
	v.cancel = func(id string) {
		calls = append(calls, id)
		v.stopping.Add(id)
	}
	label := v.tr(keyDownloadProgress)() + fmt.Sprintf(paddedPercentFormat, percent)
	menuPreview(t, tt, t.Name()+hyphen+restored+hyphen+keyDownloadProgress)
	progress, found := tt.AccessByRole(ui.RoleProgress, label)
	button, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyCancelDownload)())
	if !found || !ok || progress.Bounds.X+progress.Bounds.W+dip8 > button.Bounds.X+dip1 || button.Bounds.W != dip40 ||
		button.Bounds.H != progress.Bounds.H || button.Bounds.Y != progress.Bounds.Y {
		t.Fatal(progress.Bounds, button.Bounds, tt.Texts())
	}
	tt.ClickAt(progress.Bounds.Center())
	tt.Frame()
	if len(calls) != emptyCount {
		t.Fatal(calls)
	}
	click(t, tt, v.tr(keyCancelDownload)())
	if len(calls) != singleItem || calls[firstIndex] != task.ID || !tt.HasExactText(v.tr(keyCancelingDownload)()) {
		t.Fatal(calls, tt.Texts())
	}
	checkTint := func(key string) {
		t.Helper()
		img := tt.Image()
		scale := float32(img.Bounds().Dx()) / v.viewport.Peek().Width
		ink := img.RGBAAt(int((progress.Bounds.X+dip16)*scale), int(progress.Bounds.Center().Y*scale))
		if ink.R <= ink.B || ink.R <= ink.G {
			t.Error(key, ink)
		}
	}
	tt.Advance(time.Second)
	checkTint(keyCancelingDownload)
	menuPreview(t, tt, t.Name()+hyphen+keyCancelingDownload)
	if _, visible := tt.AccessByRole(ui.RoleButton, v.tr(keyCancelDownload)()); visible || !tt.HasExactText(v.tr(keyCancelingDownload)()) {
		t.Fatal(tt.Texts())
	}
	task.State = downloader.StateCanceled
	v.tasks.Set([]downloader.Task{task, sibling})
	v.stopping.Delete(task.ID)
	tt.Frame()
	if !tt.HasExactText(v.tr(downloader.StateCanceled)()) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(testMilliseconds300 * time.Millisecond)
	checkTint(downloader.StateCanceled)
	menuPreview(t, tt, t.Name()+hyphen+downloader.StateCanceled)
	tt.Advance(resultDuration)
	if !tt.HasExactText(v.tr(downloader.StateCanceled)()) {
		t.Error(tt.Texts())
	}
	tt.Advance(time.Second)
	if !tt.HasExactText(v.tr(restored)()) || tt.HasExactText(v.tr(downloader.StateCanceled)()) {
		t.Fatal(tt.Texts())
	}
}

func TestCompactDownloadingMark(t *testing.T) {
	for _, page := range []string{pageLibrary, pageMarket} {
		tt, v, view, c := compactTrackedFixture(t)
		c.History = []store.History{{Tag: testV1}}
		c.State = library.Schedule{}.Version(c.Latest, c.History)
		v.app = nil
		prefs := v.prefs.Peek()
		prefs.CompactLibrary = true
		v.prefs.Set(prefs)
		v.page.Set(page)
		setCompactTrackedCard(t, tt, v, view, c)
		tt.Advance(time.Second)
		checkUpdate := func() {
			t.Helper()
			_, arrow := tt.AccessNamed(v.tr(keyUpdateAvailableHint)())
			_, cloud := tt.AccessByRole(ui.RoleButton, v.tr(keyDownloadUpdate)())
			if arrow || cloud != (page == pageLibrary) {
				t.Error(page, c.State, arrow, cloud)
			}
		}
		checkUpdate()
		task := downloader.Task{ID: testA, State: downloader.StateDownloading, Resource: app.ReleaseResource(c.RepositoryID, c.Latest, c.Latest.Assets[firstIndex])}
		task.Resource.Tag = testOlderRelease
		label := v.tr(downloader.StateDownloading)()
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		checkUpdate()
		if _, ok := tt.AccessNamed(label); !ok || tt.HasText(v.tr(keyDownloadProgress)()) || !tt.HasExactText(c.Latest.Tag) {
			t.Fatal(page, tt.Texts())
		}
		tt.SetReduceMotion(false)
		tt.Frame()
		title, _ := tt.Find(c.Latest.Tag)
		for frame, ms := range []int{testMilliseconds300, testMilliseconds300, testMilliseconds250} {
			tt.Advance(time.Duration(ms) * time.Millisecond)
			if current, found := tt.Find(c.Latest.Tag); !found || current != title {
				t.Fatal(page, title, current)
			}
			menuPreview(t, tt, fmt.Sprint(t.Name(), hyphen, page, hyphen, frame))
		}
		for _, state := range []string{downloader.StatePaused, downloader.StateFailed, downloader.StateCanceled, downloader.StateCompleted} {
			task.State = state
			v.tasks.Set([]downloader.Task{task})
			tt.Frame()
			if _, ok := tt.AccessNamed(label); ok {
				t.Fatal(page, state, tt.Texts())
			}
		}
		task.Resource.RepositoryID++
		task.State = downloader.StateDownloading
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if _, ok := tt.AccessNamed(label); ok {
			t.Fatal(page, tt.Texts())
		}
	}
}
