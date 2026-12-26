package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const inlinePreview = "inline-"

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
	asset := github.Asset{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes2, CatalogSHA256: sum}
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
