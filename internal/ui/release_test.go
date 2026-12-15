package ui

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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

func TestReleaseProgressStaysOnTrigger(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetTitleBar(ui.TitleBar{Height: 64, Left: 78})
		var finish func()
		v.background = func(f func()) { finish = f }
		v.post = func(f func()) { f() }
		v.query = func() {
			if !v.beginQuery() {
				t.Fatal("query unexpectedly blocked")
			}
			v.work(func() { v.querying.Set(false) })
		}
		v.requery = v.query
		for _, name := range []string{wantQuery, wantRefreshPage} {
			click(t, tt, name)
			tt.Advance(300 * time.Millisecond)
			if tt.HasText(v.tr(keyWorking)()) {
				t.Fatal("duplicate query status in header")
			}
			for _, label := range []string{wantQuery, wantRefreshPage} {
				button, ok := tt.AccessNamed(label)
				if !ok || !button.Disabled || button.Busy != (label == name) {
					t.Fatalf("clicked %q, got %+v", name, button)
				}
			}
			spinner, ok := tt.Find(v.tr(keyWaitingIo)())
			button, _ := tt.Find(name)
			if !ok || !button.Contains(spinner.Center()) {
				t.Fatalf("spinner %v outside %q %v", spinner, name, button)
			}
			finish()
			tt.Frame()
			if _, ok := tt.Find(v.tr(keyWaitingIo)()); ok {
				t.Fatal(msgProgressDidNotEnd)
			}
		}
		v.queryRelease(v.input.Peek())
		tt.Frame()
		if !tt.HasText(v.tr(keyWorking)()) {
			t.Fatal("missing status for a query without a button")
		}
		if _, ok := tt.Find(v.tr(keyWaitingIo)()); ok {
			t.Fatal("unexpected spinner next to Refresh")
		}
		finish()
	}
}

func TestReleaseRefreshNeverSubmitsAssetURL(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		queries, refreshes := 0, 0
		v.query = func() { queries++ }
		v.requery = func() { refreshes++ }
		v.input.Set(urlGithubComORReleasesDownloadV1AppZip)
		tt.Frame()
		button, ok := tt.Find(wantRefreshPage)
		if !ok {
			t.Fatal(msgMissingReleaseRefreshControl)
		}
		tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
		tt.Frame()
		if queries != 0 || refreshes != 0 {
			t.Fatal(msgRefreshSubmittedADirectDownload)
		}
		click(t, tt, wantQuery)
		v.input.Set(testORReleasesTagV1)
		tt.Frame()
		click(t, tt, wantRefreshPage)
		if queries != 1 || refreshes != 1 {
			t.Fatalf(msgQueriesRefreshes, queries, refreshes)
		}
	}
}

func TestDownloadPreservesOfficialPrereleaseFlag(t *testing.T) {
	_, v := shellFixture(t)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV300, ID: 8, Provider: sourceOfficialAPI, Prerelease: true})
	var got downloader.Resource
	v.download = func(res downloader.Resource, _ string) { got = res }
	v.downloadRelease(v.release.Peek(), github.Asset{ID: 12, Name: testAppZip})
	if !got.Prerelease || got.ReleaseID != 8 || got.AssetID != 12 {
		t.Fatal(got)
	}
}

func TestReleaseRecommendations(t *testing.T) {
	for _, tc := range []struct {
		name, system, arch string
		recommend          bool
	}{
		{testSampleDarwinX8664Zip, systemDarwin, archAmd64, true},
		{testSampleLinuxAarch64TarGz, systemLinux, archArm64, true},
		{testSampleWinX64Msi, systemWindows, archAmd64, true},
		{testSampleWinX64MsiSig, systemWindows, archAmd64, false},
		{testSampleWinX64DebugZip, systemWindows, archAmd64, false},
		{testSampleWin32X86Exe, systemWindows, systemOther, false},
	} {
		row := assetmatch.Rank(github.Release{Assets: []github.Asset{{Name: tc.name}}}, tc.system, tc.arch)[0]
		if row.System != tc.system || row.Arch != tc.arch || row.Recommended != tc.recommend {
			t.Errorf(msgReleaseRecommendations, tc.name, row)
		}
	}
}

func TestReleaseActionsWithFilters(t *testing.T) {
	tt, v := shellFixture(t)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, URL: urlExampleOrg, Body: fixtureReleaseActionsWithFilters, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: 1, Name: testLinuxX64Zip}, {ID: 2, Name: testWinArm64Zip}, {ID: 3, Name: testWinX64Zip},
	}}
	v.release.Set(r)
	v.cards.Set([]library.Card{{Entry: store.Entry{Repo: testORReleaseActionsWithFilters, RepositoryID: 9}}})
	v.recent.Set([]string{testOtherRepo})
	var link, query string
	v.query = func() { query = v.input.Peek() }
	v.openPolicy = func(url string) { link = url }
	var got downloader.Resource
	v.download = func(res downloader.Resource, _ string) { got = res }
	tt.Frame()
	click(t, tt, wantReleasePlatform)
	click(t, tt, wantReleaseWindows)
	click(t, tt, wantReleaseArch)
	click(t, tt, wantReleaseAmd64)
	if tt.HasText(testLinuxX64Zip) || tt.HasText(testWinArm64Zip) || !tt.HasText(testWinX64Zip) {
		t.Fatalf(msgUnexpectedFilteredRows, tt.Texts())
	}
	click(t, tt, wantDownload)
	if got.AssetID != 3 || got.RepositoryID != 9 || got.ReleaseID != 8 || got.Tag != testV2 || got.Owner != testO || got.Repo != testR || got.DigestSource != sourceOfficialAPI {
		t.Fatalf(msgUnexpectedDownload, got)
	}
	click(t, tt, wantReleaseNotes)
	if tt.HasText(fixtureReleaseActionsWithFilters2) || tt.HasText(testFixes) || !tt.HasText(testFixes2) {
		t.Fatalf(msgExpectedRenderedNotes, tt.Texts())
	}
	click(t, tt, wantReleaseCopyCode)
	if strings.TrimSpace(tt.Clipboard()) != testGhReleaseList || !tt.HasText(wantCopied) {
		t.Fatalf(msgCopyFeedback, tt.Clipboard(), tt.Texts())
	}
	click(t, tt, wantReleaseClose)
	click(t, tt, wantReleaseGithub)
	if link != urlGithubComORReleasesTagV2 {
		t.Fatalf(msgUnsafeReleaseLink, link)
	}
	click(t, tt, wantReleaseLinux)
	click(t, tt, wantReleaseArm64)
	tt.Frame()
	if !tt.HasText(wantReleaseNoMatches) {
		t.Fatal(msgUnmatchedFileRemained)
	}
	click(t, tt, "显示全部 5 个文件")
	if !tt.HasText(testLinuxX64Zip) || !tt.HasText(testWinArm64Zip) || !tt.HasText(testWinX64Zip) || tt.HasText(testOtherRepo) {
		t.Fatalf("show all should clear both filters and keep history collapsed: %v", tt.Texts())
	}
	tt.SetClipboard(testExampleTool)
	click(t, tt, wantPaste)
	if v.input.Peek() != testExampleTool2 {
		t.Fatal(msgPasteMissedEditor)
	}
	click(t, tt, v.tr(keyReleaseRecent)())
	tt.Advance(300 * time.Millisecond)
	click(t, tt, testOtherRepo)
	if query != testOtherRepo {
		t.Fatal(msgHistoryDidNotRerunQuery)
	}
	r.Repo = systemOther
	r.Assets = []github.Asset{{Name: testLinuxX64Zip}, {Name: testReadmeTxt}}
	v.release.Set(r)
	tt.Frame()
	if !tt.HasText(testLinuxX64Zip) {
		t.Fatal(msgNewRepositoryInheritedStaleFilters)
	}
}

type releaseHTTPFunc func(*http.Request) (*http.Response, error)

func (f releaseHTTPFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestAddAppErrorKeepsLayout(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellWithTheme(t, lang == languageEnglish)
		tt.SetReduceMotion(true)
		tt.Resize(820, 600)
		tt.SetScale(1.5)
		v.ctx = t.Context()
		v.language.Set(lang)
		v.page.Set(pageLibrary)
		tt.Frame()
		click(t, tt, v.tr(keyAddApp)())
		tt.Type("invalid")
		tt.Frame()
		positions := func() [4]ui.Rect {
			var result [4]ui.Rect
			for i, key := range []string{keyRepoInput, keyAppCategory, keyCancel, keyAddRepo} {
				r, ok := tt.Find(v.tr(key)())
				if !ok {
					t.Fatal(key, tt.Texts())
				}
				result[i] = r
			}
			return result
		}
		before := positions()
		click(t, tt, v.tr(keyAddRepo)())
		if !tt.HasText(v.tr(keyInvalidRepo)()) {
			t.Fatal(tt.Texts())
		}
		if dir := os.Getenv(testStitchPreview); dir != "" {
			savePreview(t, filepath.Join(dir, "repo-error-"+lang+".png"), tt.Image())
		}
		if after := positions(); before != after {
			t.Errorf("%s: changed on error: %v -> %v", lang, before, after)
		}
		click(t, tt, v.tr(keyRepoInput)())
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("https://github.com/gelenmedya/rustyfiles/issues")
		tt.Frame()
		if tt.HasText(v.tr(keyInvalidRepo)()) || before != positions() {
			t.Errorf("%s: stale error or layout shift after editing", lang)
		}
	}
}

func TestAddAppAndReadReleaseAfterRestart(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	existing := sampleCards(100)
	for i := range existing {
		existing[i].ID += 100
	}
	v.cards.Set(existing)
	v.page.Set(pageLibrary)
	tt.Frame()
	first, ok := tt.Find(existing[0].Repo)
	if !ok {
		t.Fatal(msgFirstGridRowMissing)
	}
	tt.Scroll(first.Center(), 0, 8*(appCellHeight+appCellGap))
	tt.Frame()
	tt.Frame()
	if r, ok := tt.Find(existing[0].Repo); ok && r.Y > 0 {
		t.Fatal("grid did not scroll", r)
	}
	dir := t.TempDir()
	a, err := app.Open(v.ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	v.app = a
	v.post = func(fn func()) { fn() }
	v.background = v.post
	v.report = func(err error) { t.Error(err) }
	calls := 0
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		var body string
		if req.URL.RawQuery != "" || req.URL.Fragment != "" {
			t.Fatalf("page parameters leaked: %s", req.URL)
		}
		switch req.URL.Path {
		case "/repos/o/r":
			body = `{"id":101,"full_name":"o/r"}`
		case "/repos/o/r/releases/latest":
			body = `{"id":12,"tag_name":"v2","body":"Cached changes","assets":[{"id":21,"name":"win-x64.zip","size":123,"browser_download_url":"https://github.com/o/r/releases/download/v2/win-x64.zip"}]}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	add := func(input string) {
		click(t, tt, v.tr(keyAddApp)())
		tt.Frame()
		tt.Type(input)
		click(t, tt, v.tr(keyAddRepo)())
	}
	add("invalid")
	if calls != 0 || !tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal(tt.Texts(), calls)
	}
	click(t, tt, v.tr(keyCancel)())
	add("https://github.com/o/r/issues/17?q=is%3Aopen#issuecomment-2")
	if calls != 2 || v.page.Peek() != pageLibrary || tt.HasText(v.tr(keyRepoInput)()) {
		t.Fatal(tt.Texts(), calls)
	}
	add("O/R")
	if calls != 2 || !tt.HasText(v.tr(keyAppExists)()) {
		t.Fatal(tt.Texts(), calls)
	}
	click(t, tt, v.tr(keyCancel)())
	v.app = nil
	added, err := a.Library.Cards(v.ctx, a.Preferences().Library)
	if err != nil || len(added) != 1 {
		t.Fatal(added, err)
	}
	v.cards.Set(append(existing, added...))
	tt.Frame()
	tt.Frame()
	if r, ok := tt.Find(added[0].Repo); !ok || r.Y < 0 || r.Y > 840 {
		t.Fatal("new app was not revealed", r)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = app.Open(v.ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("reading the library went online: %s", req.URL)
		return nil, nil
	})
	cards, err := a.Library.Cards(v.ctx, a.Preferences().Library)
	if err != nil || len(cards) != 1 || len(cards[0].History) != 0 || !cards[0].Latest.Cached {
		t.Fatal(cards, err)
	}
	v.cards.Set(cards)
	tt.Frame()
	v.app = a
	if !tt.HasText(v.tr(keyNotDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	for _, entry := range []string{keySeeVersions, keyAppDetails} {
		click(t, tt, v.tr(entry)())
		if entry == keyAppDetails {
			click(t, tt, v.tr(keyReleaseNotes)())
		}
		if !tt.HasText("Cached changes") {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyReleaseAssets)())
		if !tt.HasText("win-x64.zip") || v.page.Peek() != pageLibrary {
			t.Fatal(tt.Texts())
		}
		click(t, tt, wantDismiss)
	}
}

func TestReleasePickerFetchesOnlyOnDemand(t *testing.T) {
	tt, v := shellFixture(t)
	var jobs []func()
	var query string
	v.ctx = t.Context()
	v.background = func(fn func()) { jobs = append(jobs, fn) }
	v.post = func(fn func()) { fn() }
	v.report = func(err error) { t.Error(err) }
	v.query = func() { query = v.input.Peek() }
	v.app = &app.App{GitHub: &github.Client{HTTP: releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != testReposORReleases || r.URL.Query().Get(testPage) != oneText {
			t.Fatalf(msgUnexpectedRequest, r.URL)
		}
		body := fixtureReleasePickerFetchesOnlyOnDemand
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV1})
	tt.Frame()
	if len(jobs) != 0 {
		t.Fatal(msgRenderingStartedANetworkCall)
	}
	click(t, tt, wantReleaseVersions)
	if len(jobs) != 1 {
		t.Fatalf(msgOpenQueuedJobs, len(jobs))
	}
	jobs[0]()
	tt.Frame()
	current, ok := tt.Find(testV1)
	stable, ok2 := tt.Find(testV2)
	preview, ok3 := tt.Find(testV3Beta1)
	if !ok || !ok2 || !ok3 || current.Y >= stable.Y || stable.Y >= preview.Y {
		t.Fatal(msgReleasePickerOrder, current, stable, preview)
	}
	tt.MoveTo(stable.Center())
	tt.Frame()
	trailingCheck(t, tt, ui.RoleButton, testV1)
	menuPreview(t, tt, "release-options")
	click(t, tt, testOlderRelease)
	if query != urlGithubComORReleasesTagOlderRelease {
		t.Fatalf(msgUnexpectedTagQuery, query)
	}
}

func TestAppReleasePicker(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := shellWithTheme(t, lang == languageEnglish)
			tt.SetReduceMotion(true)
			v.language.Set(lang)
			if lang == languageEnglish {
				tt.Resize(820, 600)
				tt.SetScale(1.5)
			}
			v.ctx = t.Context()
			db, err := store.Open(filepath.Join(t.TempDir(), "app.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var calls []string
			client := &github.Client{Store: db, HTTP: releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				calls = append(calls, req.URL.Path)
				body := fixtureReleasePickerFetchesOnlyOnDemand
				switch req.URL.Path {
				case "/repos/o/r/releases":
				case "/repos/o/r/releases/tags/older/release":
					body = `{"tag_name":"older/release","id":2,"prerelease":true,"published_at":"2024-12-01T12:00:00Z","body":"## Changes\n- Fixed export","assets":[{"id":7,"name":"win-x64.zip","size":123,"browser_download_url":"https://github.com/o/r/releases/download/older%2Frelease/win-x64.zip"}]}`
				case "/repos/o/r/releases/tags/v2":
					body = `{"tag_name":"v2","id":4}`
				default:
					return &http.Response{StatusCode: 404, Header: make(http.Header), Body: http.NoBody}, nil
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			v.post = func(f func()) { f() }
			var reported error
			v.report = func(err error) { reported = err }
			var link string
			v.openPolicy = func(url string) { link = url }
			var got downloader.Resource
			v.download = func(res downloader.Resource, _ string) { got = res }
			cards := sampleCards(1)
			cards[0].Repo, cards[0].RepositoryID = "o/r", 42
			cards[0].State, cards[0].History[0].Tag = keyDownloadedLatest, testV1
			cards[0].Latest = github.Release{Owner: "o", Repo: "r", ID: 1, Tag: "v1", Body: "Current notes"}
			cards[0].Checked = v.clock.Peek()
			// Keep icon discovery out of the queue of user requests.
			v.artUsers[1] = &artLease{users: 1, image: ui.NewSignal[*ui.Bitmap](nil)}
			var jobs []func()
			v.background = func(f func()) { jobs = append(jobs, f) }
			run := func() {
				t.Helper()
				if len(jobs) != 1 {
					t.Fatalf("expected one request, got %d: %v", len(jobs), tt.Texts())
				}
				job := jobs[0]
				jobs = nil
				job()
				tt.Frame()
			}
			v.cards.Set(cards)
			v.release.Set(github.Release{ID: 123})
			v.page.Set(pageLibrary)
			tt.Frame()
			v.app = &app.App{Store: db, GitHub: client}
			clickKey := func(key string) { t.Helper(); click(t, tt, v.tr(key)()) }
			clickKey(keyAppDetails)
			clickKey(keyReleaseNotes)
			clickKey(keyAppDetails)
			if len(jobs) != 0 {
				t.Fatal("opening details or changing tabs queried releases")
			}
			open := func() {
				t.Helper()
				clickKey(keyReleaseVersions)
				run()
			}
			open()
			trailingCheck(t, tt, ui.RoleButton, "v1")
			menuPreview(t, tt, "app-versions-"+lang)
			click(t, tt, testOlderRelease)
			tt.Advance(250 * time.Millisecond)
			run()
			if reported != nil || !tt.HasText("Fixed export") || !tt.HasText(v.tr(keyReleasePreview)()+doubleSpace+testOlderRelease) || !tt.HasText("2024") {
				t.Fatal(reported, calls, tt.Texts())
			}
			menuPreview(t, tt, "app-changes-"+lang)
			updated := append([]library.Card(nil), cards...)
			updated[0].Latest.Body = "Refreshed notes"
			v.cards.Set(updated)
			tt.Frame()
			if !tt.HasText("Fixed export") {
				t.Fatal("background refresh replaced the chosen version", tt.Texts())
			}
			clickKey(keyReleaseGithub)
			if link != urlGithubComORReleasesTagOlderRelease {
				t.Fatal(link)
			}
			open()
			trailingCheck(t, tt, ui.RoleButton, testOlderRelease)
			click(t, tt, testV3Beta1)
			run()
			if reported == nil || !tt.HasText("Fixed export") {
				t.Fatal("failed switch lost displayed release", reported, tt.Texts())
			}
			reported = nil
			clickKey(keyReleaseAssets)
			clickKey(keyDownload)
			if got.AssetID != 7 || got.ReleaseID != 2 || got.RepositoryID != 42 || got.Tag != testOlderRelease || !got.Prerelease {
				t.Fatal(got)
			}
			open()
			click(t, tt, testV1)
			clickKey(keyReleaseNotes)
			if !tt.HasText("Refreshed notes") || len(jobs) != 0 {
				t.Fatal("did not return to the tracked snapshot", tt.Texts())
			}
			open()
			click(t, tt, testV2)
			run()
			if !tt.HasText(v.tr(keyReleaseStable)()+doubleSpace+testV2) || tt.HasText(v.tr(keyReleaseNotes)()) || !tt.HasText(v.tr(keyReleaseSources)()) {
				t.Fatal("release without notes should show its assets", tt.Texts())
			}
			open()
			click(t, tt, testOlderRelease)
			var late func()
			v.post = func(f func()) { late = f }
			run()
			v.post = func(f func()) { f() }
			clickKey(keyDismiss)
			clickKey(keySeeVersions)
			late()
			tt.Frame()
			if reported != nil || !tt.HasText("Refreshed notes") || v.cards.Peek()[0].Latest.ID != 1 || v.page.Peek() != pageLibrary || v.input.Peek() != testJqlangJq || v.release.Peek().ID != 123 {
				t.Fatal("closed dialog changed the new view or query", reported, tt.Texts())
			}
			open()
			click(t, tt, testOlderRelease)
			run()
			if !tt.HasText("Fixed export") || !tt.HasText(v.tr(keyCached)()) || len(calls) != 4 {
				t.Fatal("expected a cached tag lookup", calls, tt.Texts())
			}
			changed := append([]library.Card(nil), updated...)
			changed[0].Problem = keyIdentityChanged
			v.cards.Set(changed)
			tt.Frame()
			if tt.HasText("Fixed export") || tt.HasText(v.tr(keyReleaseVersions)()) || tt.HasText(v.tr(keyReleaseGithub)()) {
				t.Fatal("release actions survived repository identity change", tt.Texts())
			}
			if recent, err := v.app.Recent(v.ctx); err != nil || len(recent) != 0 {
				t.Fatal("viewing an app changed recent searches", recent, err)
			}
		})
	}
}

func TestNativeFiltersWithUnmarkedWindowsInstaller(t *testing.T) {
	r := github.Release{Repo: testArke, Tag: testV0123, Assets: []github.Asset{
		{Name: testArke0123Arm64SetupExe},
		{Name: testArke0123SetupExeMinisig},
		{Name: testArke0123SetupExe},
	}}
	for _, cpu := range []string{archAmd64, archArm64} {
		rows := assetmatch.Rank(r, systemWindows, cpu)
		system, arch := nativeFilters(rows)
		if system != keyReleaseWindows || arch != prefixRelease+cpu || rows[0].Inferred != (cpu == archAmd64) {
			t.Fatalf(msgIncorrectDefaultFor, cpu, system, arch, rows)
		}
	}
}

func TestNativeReleaseSelection(t *testing.T) {
	editions := assetmatch.Rank(github.Release{Assets: []github.Asset{{Name: testAppCliWindowsAmd64Exe}, {Name: testAppWindowsAmd64Exe}}}, systemWindows, archAmd64)
	if editions[0].Name != testAppWindowsAmd64Exe || !editions[0].Recommended || editions[1].Recommended {
		t.Fatal(editions)
	}
	assets := []github.Asset{{Name: testToolLinuxArm64}, {Name: testToolWinX64MsiSig}, {Name: testToolWinAmd64Zip}, {Name: testToolWindowsX8664Msi}}
	rows := assetmatch.Rank(github.Release{Assets: assets}, systemWindows, archAmd64)
	if os, cpu := nativeFilters(rows); os != keyReleaseWindows || cpu != keyReleaseAmd64 || rows[0].Name != assets[3].Name || rows[3].Recommended {
		t.Fatal(os, cpu, rows)
	}
	rows = assetmatch.Rank(github.Release{Assets: assets}, systemLinux, archArm64)
	if os, cpu := nativeFilters(rows); os != keyReleaseLinux || cpu != keyReleaseArm64 {
		t.Fatal(os, cpu)
	}
	for _, test := range []struct {
		os, arch string
		items    []github.Asset
	}{{systemDarwin, archArm64, assets}, {systemWindows, archAmd64, assets[:2]}, {systemWindows, archArm64, assets}} {
		if os, cpu := nativeFilters(assetmatch.Rank(github.Release{Assets: test.items}, test.os, test.arch)); os != keyReleasePlatform || cpu != keyReleaseArch {
			t.Fatal(os, cpu)
		}
	}
}

func TestSourceOnlyRelease(t *testing.T) {
	tt, v := shellFixture(t)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV1SourceOnlyRelease})
	var got downloader.Resource
	var name string
	v.download = func(r downloader.Resource, n string) { got, name = r, n }
	tt.Frame()
	click(t, tt, wantDownload)
	if got.URL != urlGithubComORArchiveRefsTagsV1Zip || got.SHA256 != emptyString || got.Size != -1 || name != testRV1Zip {
		t.Fatal(got, name)
	}
	if len(sourceArchives(github.Release{Owner: testO, Repo: testR, Tag: testOutside})) != 0 {
		t.Fatal(msgUnsafeTag)
	}
}

func TestDownloadDirectory(t *testing.T) {
	base, err := systemDownloads()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := downloadDirectory(emptyString)
	if err != nil || dir != filepath.Join(base, downloadFolder) {
		t.Fatal(dir, err)
	}
	custom := t.TempDir()
	dir, err = downloadDirectory(custom)
	if err != nil || dir != custom {
		t.Fatal(dir, err)
	}
}

func TestAuxiliaryGroupsAndLibraryMatch(t *testing.T) {
	if runtime.GOARCH != archAmd64 && runtime.GOARCH != archArm64 {
		t.Skip(msgNoNativeTargetInThePlatformTabs)
	}
	tt, v := shellFixture(t)
	tt.Resize(1280, 980)
	tt.SetReduceMotion(true)
	name := testMotrix2 + runtime.GOOS + hyphen + runtime.GOARCH + extZip
	patch := testMotrix2 + runtime.GOOS + hyphen + runtime.GOARCH + testDeltaZip
	r := github.Release{Owner: testOwner0, Repo: testMotrix, Tag: testV200, Assets: []github.Asset{{ID: 11, Name: patch}, {ID: 12, Name: name}, {ID: 13, Name: name + extSha256}, {ID: 14, Name: testSha256SumsTxt}}}
	v.release.Set(r)
	tt.Frame()
	if !tt.HasText(name) || tt.HasText(patch) || tt.HasText(name+extSha256) || !tt.HasText(wantReleaseCompanion) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantReleaseComponents)
	click(t, tt, wantReleaseChecks)
	if !tt.HasText(patch) || !tt.HasText(name+extSha256) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantReleasePlatform)
	click(t, tt, wantReleaseArch)
	if !tt.HasText(testSha256SumsTxt) || strings.Contains(strings.Join(tt.Texts(), singleSpace), prefixRelease) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantReleaseComponents)
	tt.Advance(time.Second)
	if tt.HasText(patch) {
		t.Fatal(msgGroupFailedToCollapse)
	}
	cards := sampleCards(1)
	cards[0].Latest = r
	v.cards.Set(cards)
	click(t, tt, wantMyApps)
	click(t, tt, testOwner0Motrix)
	if !tt.HasText(wantHistory) || tt.HasText(patch) {
		t.Fatal(tt.Texts())
	}
	v.query = func() { t.Fatal("unexpected release query") }
	click(t, tt, wantReleaseAssets)
	if v.page.Peek() != pageLibrary || !tt.HasText(name) || tt.HasText(patch) || tt.HasText(wantHistory) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantReleaseComponents)
	if !tt.HasText(patch) {
		t.Fatal(tt.Texts())
	}
}

func TestInstallerAliasesExpand(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	digest := "sha256:" + strings.Repeat("a", 64)
	r := github.Release{Owner: "example", Repo: "desktop", Tag: "v1.2.3", Assets: []github.Asset{
		{ID: 1, Name: "App-Setup.exe", Digest: digest},
		{ID: 2, Name: "App-Setup-1.2.3.exe", Digest: digest},
	}}
	if os, cpu := nativeFilters(assetmatch.Rank(r, "windows", "amd64")); os != keyReleaseWindows || cpu != keyReleaseArch {
		t.Fatal(os, cpu)
	}
	v.release.Set(r)
	tt.Frame()
	tt.Frame()
	if tt.HasText(r.Assets[0].Name) || !tt.HasText(r.Assets[1].Name) {
		t.Fatal("expected versioned installer only")
	}
	click(t, tt, v.tr(keyReleaseAliases)())
	tt.Frame()
	if !tt.HasText(r.Assets[0].Name) {
		t.Fatal("missing alternate installer")
	}
}
