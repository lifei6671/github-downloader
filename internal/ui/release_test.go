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
		tt.SetTitleBar(ui.TitleBar{Height: testDIP64, Left: testDIP78})
		var finish func()
		v.background = func(f func()) { finish = f }
		v.post = func(f func()) { f() }
		v.query = func(string) {
			if !v.beginQuery() {
				t.Fatal(msgQueryUnexpectedlyBlocked)
			}
			v.work(func() { v.querying.Set(false) })
		}
		v.requery = func() { v.query(v.input.Peek()) }
		for _, name := range []string{wantQuery, wantRefreshPage} {
			click(t, tt, name)
			tt.Advance(testMilliseconds300 * time.Millisecond)
			if tt.HasText(v.tr(keyWorking)()) {
				t.Fatal(msgDuplicateQueryStatusInHeader)
			}
			for _, label := range []string{wantQuery, wantRefreshPage} {
				button, ok := tt.AccessNamed(label)
				if !ok || !button.Disabled || button.Busy != (label == name) {
					t.Fatalf(msgClickedQGotV, name, button)
				}
			}
			spinner, ok := tt.Find(v.tr(keyWaitingIo)())
			button, _ := tt.Find(name)
			if !ok || !button.Contains(spinner.Center()) {
				t.Fatalf(msgSpinnerVOutsideQV, spinner, name, button)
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
			t.Fatal(msgMissingStatusForAQueryWithoutA)
		}
		if _, ok := tt.Find(v.tr(keyWaitingIo)()); ok {
			t.Fatal(msgUnexpectedSpinnerNextToRefresh)
		}
		finish()
	}
}

func TestReleaseRefreshNeverSubmitsAssetURL(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		queries, refreshes := sampleCount0, sampleCount0
		v.query = func(string) { queries++ }
		v.requery = func() { refreshes++ }
		v.input.Set(urlGithubComORReleasesDownloadV1AppZip)
		tt.Frame()
		button, ok := tt.Find(wantRefreshPage)
		if !ok {
			t.Fatal(msgMissingReleaseRefreshControl)
		}
		tt.ClickAt(ui.Point{X: button.X + button.W/testDIP2, Y: button.Y + button.H/testDIP2})
		tt.Frame()
		if queries != wantCount0 || refreshes != wantCount0 {
			t.Fatal(msgRefreshSubmittedADirectDownload)
		}
		click(t, tt, wantQuery)
		v.input.Set(testORReleasesTagV1)
		tt.Frame()
		click(t, tt, wantRefreshPage)
		if queries != wantCount1 || refreshes != wantCount1 {
			t.Fatalf(msgQueriesRefreshes, queries, refreshes)
		}
	}
}

func TestDownloadPreservesOfficialPrereleaseFlag(t *testing.T) {
	_, v := shellFixture(t)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV300, ID: sampleID8, Provider: sourceOfficialAPI, Prerelease: true})
	var got downloader.Resource
	v.download = func(res downloader.Resource, _ string) { got = res }
	v.downloadRelease(v.release.Peek(), github.Asset{ID: sampleID12, Name: testAppZip})
	if !got.Prerelease || got.ReleaseID != sampleID8 || got.AssetID != sampleID12 {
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
		{testSampleWin32X86Exe, systemWindows, arch386, false},
	} {
		row := assetmatch.Rank(github.Release{Assets: []github.Asset{{Name: tc.name}}}, tc.system, tc.arch)[firstIndex]
		if row.System != tc.system || row.Arch != tc.arch || row.Recommended != tc.recommend {
			t.Errorf(msgReleaseRecommendations, tc.name, row)
		}
	}
}

const recentPanelPreview = "query-recent-"

func TestReleaseRecentPanel(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := shellWithTheme(t, lang == languageEnglish)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			v.language.Set(lang)
			v.input.Set(emptyString)
			tt.Frame()
			tt.Advance(time.Second)
			search := v.tr(keyCatSearch)()
			before, ok := tt.Find(search)
			if !ok || !tt.HasText(v.tr(keyReleaseRecent)()) || tt.HasText(testJqlangJq) {
				t.Fatal(tt.Texts())
			}
			v.recent.Set([]string{testJqlangJq, testCliCli, testNeovimNeovim, testOtherRepo, fixtureProjectPath})
			tt.Frame()
			if tt.HasText(testJqlangJq) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyReleaseRecent)())
			tt.Advance(time.Second)
			tt.Frame()
			after, ok := tt.Find(search)
			recent, visible := tt.Find(testJqlangJq)
			if !ok || before != after || !visible || recent.Y < after.Y+after.H+dip12 || !tt.HasText(v.tr(keyReleaseRecent)()) {
				t.Fatal(before, after, recent, tt.Texts())
			}
			menuPreview(t, tt, recentPanelPreview+lang)
			v.input.Set(testTool)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			if tt.HasText(testJqlangJq) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyReleaseRecent)())
			tt.Advance(time.Second)
			tt.Frame()
			if restored, found := tt.Find(testJqlangJq); !found || restored != recent {
				t.Fatal(recent, restored, tt.Texts())
			}
		})
	}
}

func TestReleaseActionsWithFilters(t *testing.T) {
	tt, v := shellFixture(t)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, URL: urlExampleOrg, Body: fixtureReleaseActionsWithFilters, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: sampleID1, Name: testLinuxX64Zip}, {ID: sampleID2, Name: testWinArm64Zip}, {ID: sampleID3, Name: testWinX64Zip},
	}}
	v.showTestRelease(r)
	v.cards.Set([]library.Card{{Entry: store.Entry{Repo: testORReleaseActionsWithFilters, RepositoryID: sampleID9}}})
	v.recent.Set([]string{testOtherRepo})
	var link, query string
	v.query = func(input string) { query = input }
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
	if got.AssetID != sampleID3 || got.RepositoryID != sampleID9 || got.ReleaseID != sampleID8 || got.Tag != testV2 || got.Owner != testO || got.Repo != testR || got.DigestSource != sourceOfficialAPI {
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
	click(t, tt, wantReleaseAssets)
	click(t, tt, wantReleaseGithub)
	if link != urlGithubComORReleasesTagV2 {
		t.Fatalf(msgUnsafeReleaseLink, link)
	}
	click(t, tt, wantReleaseLinux)
	if tt.HasExactText(wantReleaseArch) || tt.HasExactText(wantReleaseArm64) || !tt.HasText(testLinuxX64Zip) {
		t.Fatalf(msgUnexpectedFilteredRows, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type(testWinArm64Zip)
	tt.Frame()
	if !tt.HasText(wantReleaseNoMatches) {
		t.Fatal(msgUnmatchedFileRemained)
	}
	click(t, tt, text显示全部5个文件)
	if !tt.HasText(testLinuxX64Zip) || !tt.HasText(testWinArm64Zip) || !tt.HasText(testWinX64Zip) || tt.HasText(testOtherRepo) {
		t.Fatalf(msgShowAllShouldClearBothFiltersAnd, tt.Texts())
	}
	click(t, tt, wantDismiss)
	tt.SetClipboard(testExampleTool)
	click(t, tt, wantPaste)
	if v.input.Peek() != testExampleTool2 {
		t.Fatal(msgPasteMissedEditor)
	}
	click(t, tt, v.tr(keyReleaseRecent)())
	tt.Advance(testMilliseconds300 * time.Millisecond)
	click(t, tt, testOtherRepo)
	if query != testOtherRepo {
		t.Fatal(msgHistoryDidNotRerunQuery)
	}
	r.Repo = systemOther
	r.Assets = []github.Asset{{Name: testLinuxX64Zip}, {Name: testReadmeTxt}}
	v.showTestRelease(r)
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
		tt.Resize(testDIP820, testDIP600)
		tt.SetScale(testRatio1p5)
		v.ctx = t.Context()
		v.language.Set(lang)
		v.page.Set(pageLibrary)
		tt.Frame()
		click(t, tt, v.tr(keyAddApp)())
		tt.Type(sampleInvalid)
		tt.Frame()
		positions := func() [repositoryDialogFieldCount]ui.Rect {
			var result [repositoryDialogFieldCount]ui.Rect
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
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if !tt.HasText(v.tr(keyInvalidRepo)()) || !tt.HasText(v.tr(keyDismiss)()) {
			t.Fatal(tt.Texts())
		}
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, sampleRepoError+lang+extPng), tt.Image())
		}
		if after := positions(); before != after {
			t.Errorf(msgSChangedOnErrorVV, lang, before, after)
		}
		click(t, tt, v.tr(keyDismiss)())
		if tt.HasText(v.tr(keyInvalidRepo)()) || before != positions() {
			t.Fatal(msgToastLeftBehind, tt.Texts())
		}
		click(t, tt, v.tr(keyAddRepo)())
		if !tt.HasText(v.tr(keyInvalidRepo)()) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyRepoInput)())
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(urlGithubComGelenmedyaRustyfilesIssues)
		tt.Frame()
		if tt.HasText(v.tr(keyInvalidRepo)()) || before != positions() {
			t.Errorf(msgSStaleErrorOrLayoutShiftAfter, lang)
		}
	}
}

func TestAddAppAndReadReleaseAfterRestart(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	existing := sampleCards(cardCount100)
	for i := range existing {
		existing[i].ID += testDIP100
	}
	v.cards.Set(existing)
	v.page.Set(pageLibrary)
	tt.Frame()
	first, ok := tt.Find(existing[firstIndex].Repo)
	if !ok {
		t.Fatal(msgFirstGridRowMissing)
	}
	tt.Scroll(first.Center(), testDIP0, testDIP8*(appCellHeight+appCellGap))
	tt.Frame()
	tt.Frame()
	if r, ok := tt.Find(existing[firstIndex].Repo); ok && r.Y > testDIP0 {
		t.Fatal(msgGridDidNotScroll, r)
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
	calls := sampleCount0
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		var body string
		if req.URL.RawQuery != emptyString || req.URL.Fragment != emptyString {
			t.Fatalf(msgPageParametersLeakedS, req.URL)
		}
		switch req.URL.Path {
		case pathReposOR:
			body = jsonAddAppAndReadReleaseAfterRestartId101Full
		case pathReposORReleasesLatest:
			body = jsonAddAppAndReadReleaseAfterRestartId12Tag
		default:
			t.Fatalf(msgUnexpectedRequest, req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	add := func(input string) {
		click(t, tt, v.tr(keyAddApp)())
		tt.Frame()
		tt.Type(input)
		click(t, tt, v.tr(keyAddRepo)())
	}
	add(sampleInvalid)
	if calls != wantCount0 || !tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal(tt.Texts(), calls)
	}
	click(t, tt, v.tr(keyCancel)())
	add(urlGithubComORIssues17)
	if calls != wantCount2 || v.page.Peek() != pageLibrary || tt.HasText(v.tr(keyRepoInput)()) {
		t.Fatal(tt.Texts(), calls)
	}
	add(testORReleaseActionsWithFilters)
	if calls != wantCount2 || !tt.HasText(v.tr(keyAppExists)()) || !tt.HasText(v.tr(keyDismiss)()) {
		t.Fatal(tt.Texts(), calls)
	}
	tt.Advance(testMilliseconds300 * time.Millisecond)
	menuPreview(t, tt, keyAppExists)
	tt.Advance(testSeconds7 * time.Second)
	if tt.HasText(v.tr(keyAppExists)()) || !tt.HasText(v.tr(keyRepoInput)()) {
		t.Fatal(msgToastLeftBehind, tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	v.app = nil
	added, err := a.Library.Cards(v.ctx, a.Preferences().Library)
	if err != nil || len(added) != singleItem {
		t.Fatal(added, err)
	}
	v.cards.Set(append(existing, added...))
	tt.Frame()
	tt.Frame()
	if r, ok := tt.Find(added[firstIndex].Repo); !ok || r.Y < testDIP0 || r.Y > testDIP840 {
		t.Fatal(msgNewAppWasNotRevealed, r)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = app.Open(v.ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		t.Fatalf(msgReadingTheLibraryWentOnlineS, req.URL)
		return nil, nil
	})
	cards, err := a.Library.Cards(v.ctx, a.Preferences().Library)
	if err != nil || len(cards) != singleItem || len(cards[firstIndex].History) != emptyCount || !cards[firstIndex].Latest.Cached {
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
		if entry == keySeeVersions && !tt.HasText(testWinX64Zip) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyReleaseNotes)())
		if !tt.HasText(sampleCachedChanges) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyReleaseAssets)())
		if !tt.HasText(testWinX64Zip) || v.page.Peek() != pageLibrary {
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
	v.query = func(input string) { query = input }
	v.app = &app.App{GitHub: &github.Client{HTTP: releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != testReposORReleases || r.URL.Query().Get(testPage) != oneText {
			t.Fatalf(msgUnexpectedRequest, r.URL)
		}
		body := fixtureReleasePickerFetchesOnlyOnDemand
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV1})
	tt.Frame()
	if len(jobs) != emptyCount {
		t.Fatal(msgRenderingStartedANetworkCall)
	}
	click(t, tt, wantReleaseVersions)
	if len(jobs) != singleItem {
		t.Fatalf(msgOpenQueuedJobs, len(jobs))
	}
	jobs[firstIndex]()
	tt.Frame()
	first, firstOK := tt.Find(testOlderRelease)
	preview, previewOK := tt.Find(testV3Beta1)
	stable, stableOK := tt.Find(testV2)
	current, currentOK := tt.Find(testV1)
	if !firstOK || !previewOK || !stableOK || !currentOK || first.Y >= preview.Y || preview.Y >= stable.Y || stable.Y >= current.Y {
		t.Fatal(msgReleasePickerOrder, first, preview, stable, current)
	}
	tt.MoveTo(stable.Center())
	tt.Frame()
	trailingCheck(t, tt, ui.RoleButton, testV1)
	menuPreview(t, tt, sampleReleaseOptions)
	click(t, tt, testOlderRelease)
	if query != urlGithubComORReleasesTagOlderRelease {
		t.Fatalf(msgUnexpectedTagQuery, query)
	}
}

func TestAppReleasePickerRevokesOpenDetails(t *testing.T) {
	for _, code := range []int{http.StatusOK, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			tt, v := projectFixture(t, languageChinese)
			cards := sampleCards(cardCount1)
			card := &cards[firstIndex]
			card.Repo, card.RepositoryID = testOR, sampleID43
			card.State, card.History[firstIndex].Tag = keyDownloadedLatest, testV1
			card.Latest = github.Release{Owner: testO, Repo: testR, RepositoryID: card.RepositoryID,
				ID: sampleID1, Tag: testV1, Provider: sourceOfficialAPI, FetchedAt: time.Now(),
				Assets: []github.Asset{{ID: sampleID7, Name: testWinX64Zip, Size: sampleBytes100}}}
			v.artUsers[card.ID] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
			v.cards.Set(cards)
			v.page.Set(pageLibrary)
			tt.Frame()
			click(t, tt, v.tr(keySeeVersions)())
			tt.Frame()
			if !tt.HasText(testWinX64Zip) {
				t.Fatal(tt.Texts())
			}
			select {
			case <-v.app.Library.Changed:
			default:
			}
			var reported error
			v.report = func(err error) { reported = err }
			v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != pathReposOR {
					t.Fatal(req.URL)
				}
				// A successful lookup now returns a different public repository.
				return projectResponse(code, jsonSubscriptionSuggestionId42Full), nil
			})
			click(t, tt, v.tr(keyReleaseVersions)())
			tt.Frame()
			revoked := code != http.StatusServiceUnavailable
			if reported == nil || (v.inspecting.Peek().id == unsetID) != revoked ||
				tt.HasText(testWinX64Zip) == revoked || (len(v.app.Library.Changed) != emptyCount) != revoked {
				t.Fatal(reported, v.inspecting.Peek(), len(v.app.Library.Changed), tt.Texts())
			}
		})
	}
}

func TestAppReleasePicker(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := shellWithTheme(t, lang == languageEnglish)
			tt.SetReduceMotion(true)
			v.language.Set(lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
				tt.SetScale(testRatio1p5)
			}
			v.ctx = t.Context()
			db, err := store.Open(filepath.Join(t.TempDir(), sampleAppDb))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var calls []string
			parentChecks := emptyCount
			client := &github.Client{Store: db, HTTP: releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				calls = append(calls, req.URL.Path)
				body := fixtureReleasePickerFetchesOnlyOnDemand
				switch req.URL.Path {
				case pathReposOR:
					parentChecks++
					body = jsonSubscriptionSuggestionId42Full
				case testReposORReleases:
				case pathReposORReleasesTagsOlder:
					body = jsonAppReleasePickerTagNameOlder
				case pathReposORReleasesTagsV2:
					body = jsonAppReleasePickerTagNameV2
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			v.post = func(f func()) { f() }
			var reported error
			v.report = func(err error) { reported = err }
			var link string
			v.openPolicy = func(url string) { link = url }
			var got downloader.Resource
			v.download = func(res downloader.Resource, _ string) { got = res }
			cards := sampleCards(cardCount1)
			cards[firstIndex].Repo, cards[firstIndex].RepositoryID = testOR, testDIP42
			cards[firstIndex].State, cards[firstIndex].History[firstIndex].Tag = keyDownloadedLatest, testV1
			cards[firstIndex].Latest = github.Release{Owner: testO, Repo: testR, ID: sampleID1, Tag: testV1, Body: sampleCurrentNotes}
			cards[firstIndex].Checked = v.clock.Peek()
			// Keep icon discovery out of the queue of user requests.
			v.artUsers[secondIndex] = &artLease{users: sampleCount1, image: ui.NewSignal[*ui.Bitmap](nil)}
			var jobs []func()
			v.background = func(f func()) { jobs = append(jobs, f) }
			run := func() {
				t.Helper()
				if len(jobs) != singleItem {
					t.Fatalf(msgExpectedOneRequestGotDV, len(jobs), tt.Texts())
				}
				job := jobs[firstIndex]
				jobs = nil
				job()
				tt.Frame()
			}
			v.cards.Set(cards)
			v.release.Set(github.Release{ID: sampleID123})
			v.page.Set(pageLibrary)
			tt.Frame()
			v.app = &app.App{Store: db, GitHub: client}
			clickKey := func(key string) { t.Helper(); click(t, tt, v.tr(key)()) }
			clickKey(keyAppDetails)
			clickKey(keyReleaseNotes)
			clickKey(keyAppDetails)
			if len(jobs) != emptyCount {
				t.Fatal(msgOpeningDetailsOrChangingTabsQueriedReleases)
			}
			open := func() {
				t.Helper()
				clickKey(keyReleaseVersions)
				run()
			}
			open()
			if len(calls) != wantCount2 || calls[firstIndex] != pathReposOR || calls[secondIndex] != testReposORReleases {
				t.Fatal(calls)
			}
			trailingCheck(t, tt, ui.RoleButton, testV1)
			menuPreview(t, tt, sampleAppVersions+lang)
			// The first page can refresh the tracked tag while the picker is open.
			refreshed := append([]library.Card(nil), cards...)
			refreshed[firstIndex].Latest.Tag = testV2
			refreshed[firstIndex].Latest.ID = sampleID4
			v.cards.Set(refreshed)
			tt.Frame()
			trailingCheck(t, tt, ui.RoleButton, testV2)
			click(t, tt, testOlderRelease)
			tt.Advance(testMilliseconds250 * time.Millisecond)
			run()
			if reported != nil || !tt.HasText(sampleFixedExport) || !tt.HasText(v.tr(keyReleasePreview)()+doubleSpace+testOlderRelease) || !tt.HasText(text2024) {
				t.Fatal(reported, calls, tt.Texts())
			}
			menuPreview(t, tt, sampleAppChanges+lang)
			updated := append([]library.Card(nil), cards...)
			updated[firstIndex].Latest.Body = sampleRefreshedNotes
			v.cards.Set(updated)
			tt.Frame()
			if !tt.HasText(sampleFixedExport) {
				t.Fatal(msgBackgroundRefreshReplacedTheChosenVersion, tt.Texts())
			}
			clickKey(keyReleaseGithub)
			if link != urlGithubComORReleasesTagOlderRelease {
				t.Fatal(link)
			}
			open()
			trailingCheck(t, tt, ui.RoleButton, testOlderRelease)
			click(t, tt, testV3Beta1)
			run()
			if reported == nil || !tt.HasText(sampleFixedExport) {
				t.Fatal(msgFailedSwitchLostDisplayedRelease, reported, tt.Texts())
			}
			reported = nil
			clickKey(keyReleaseAssets)
			clickKey(keyDownload)
			if got.AssetID != sampleID7 || got.ReleaseID != sampleID2 || got.RepositoryID != sampleID42 || got.Tag != testOlderRelease || !got.Prerelease {
				t.Fatal(got)
			}
			// The missing beta invalidates the menu containing it, even
			// though no detail had been cached for that tag.
			beforeReload := len(calls)
			open()
			if len(calls) != beforeReload+wantCount2 || calls[beforeReload] != pathReposOR || calls[beforeReload+singleItem] != testReposORReleases {
				t.Fatal(calls)
			}
			click(t, tt, testV1)
			clickKey(keyReleaseNotes)
			if !tt.HasText(sampleRefreshedNotes) || len(jobs) != emptyCount {
				t.Fatal(msgDidNotReturnToTheTrackedSnapshot, tt.Texts())
			}
			open()
			click(t, tt, testV2)
			run()
			if !tt.HasText(v.tr(keyReleaseStable)()+doubleSpace+testV2) || tt.HasText(v.tr(keyReleaseNotes)()) || !tt.HasText(v.tr(keyReleaseSources)()) {
				t.Fatal(msgReleaseWithoutNotesShouldShowItsAssets, tt.Texts())
			}
			beforeCachedLookup := len(calls)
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
			if !tt.HasText(v.tr(keyReleaseSources)()) {
				t.Fatal(tt.Texts())
			}
			clickKey(keyReleaseNotes)
			if reported != nil || !tt.HasText(sampleRefreshedNotes) || v.cards.Peek()[firstIndex].Latest.ID != sampleID1 || v.page.Peek() != pageLibrary || v.input.Peek() != testJqlangJq || v.release.Peek().ID != sampleID123 {
				t.Fatal(msgClosedDialogChangedTheNewViewOr, reported, tt.Texts())
			}
			open()
			click(t, tt, testOlderRelease)
			run()
			if !tt.HasText(sampleFixedExport) || !tt.HasText(v.tr(keyCached)()) ||
				len(calls) != beforeCachedLookup || parentChecks != wantCount5 || len(calls)-parentChecks != wantCount5 {
				t.Fatal(msgExpectedACachedTagLookup, calls, tt.Texts())
			}
			changed := append([]library.Card(nil), updated...)
			changed[firstIndex].Problem = keyIdentityChanged
			v.cards.Set(changed)
			tt.Frame()
			if tt.HasText(sampleFixedExport) || tt.HasText(v.tr(keyReleaseVersions)()) || tt.HasText(v.tr(keyReleaseGithub)()) {
				t.Fatal(msgReleaseActionsSurvivedRepositoryIdentityChange, tt.Texts())
			}
			if recent, err := v.app.Recent(v.ctx); err != nil || len(recent) != emptyCount {
				t.Fatal(msgViewingAnAppChangedRecentSearches, recent, err)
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
		if system != keyReleaseWindows || arch != prefixRelease+cpu || rows[firstIndex].Inferred != (cpu == archAmd64) {
			t.Fatalf(msgIncorrectDefaultFor, cpu, system, arch, rows)
		}
	}
}

func TestNativeReleaseSelection(t *testing.T) {
	editions := assetmatch.Rank(github.Release{Assets: []github.Asset{{Name: testAppCliWindowsAmd64Exe}, {Name: testAppWindowsAmd64Exe}}}, systemWindows, archAmd64)
	if editions[firstIndex].Name != testAppWindowsAmd64Exe || !editions[firstIndex].Recommended || editions[secondIndex].Recommended {
		t.Fatal(editions)
	}
	assets := []github.Asset{{Name: testToolLinuxArm64}, {Name: testToolWinX64MsiSig}, {Name: testToolWinAmd64Zip}, {Name: testToolWindowsX8664Msi}}
	rows := assetmatch.Rank(github.Release{Assets: assets}, systemWindows, archAmd64)
	if os, cpu := nativeFilters(rows); os != keyReleaseWindows || cpu != keyReleaseAmd64 || rows[firstIndex].Name != assets[fourthIndex].Name || rows[fourthIndex].Recommended {
		t.Fatal(os, cpu, rows)
	}
	rows = assetmatch.Rank(github.Release{Assets: assets}, systemLinux, archArm64)
	if os, cpu := nativeFilters(rows); os != keyReleaseLinux || cpu != keyReleaseArm64 {
		t.Fatal(os, cpu)
	}
	for _, test := range []struct {
		os, arch string
		items    []github.Asset
	}{{systemDarwin, archArm64, assets}, {systemWindows, archAmd64, assets[:sampleCount2]}, {systemWindows, archArm64, assets}} {
		if os, cpu := nativeFilters(assetmatch.Rank(github.Release{Assets: test.items}, test.os, test.arch)); os != keyReleasePlatform || cpu != keyReleaseArch {
			t.Fatal(os, cpu)
		}
	}
}

func TestSourceOnlyRelease(t *testing.T) {
	tt, v := shellFixture(t)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV1SourceOnlyRelease})
	var got downloader.Resource
	var name string
	v.download = func(r downloader.Resource, n string) { got, name = r, n }
	tt.Frame()
	click(t, tt, wantDownload)
	if got.URL != urlGithubComORArchiveRefsTagsV1Zip || got.SHA256 != emptyString || got.Size != -unitStep || name != testRV1Zip {
		t.Fatal(got, name)
	}
	if len(sourceArchives(github.Release{Owner: testO, Repo: testR, Tag: testOutside})) != emptyCount {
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
	tt.Resize(testDIP1280, testDIP980)
	tt.SetReduceMotion(true)
	name := testMotrix2 + runtime.GOOS + hyphen + runtime.GOARCH + extZip
	patch := testMotrix2 + runtime.GOOS + hyphen + runtime.GOARCH + testDeltaZip
	r := github.Release{Owner: testOwner0, Repo: testMotrix, Tag: testV200, Assets: []github.Asset{{ID: sampleID11, Name: patch}, {ID: sampleID12, Name: name}, {ID: sampleID13, Name: name + extSha256}, {ID: sampleID14, Name: testSha256SumsTxt}}}
	v.showTestRelease(r)
	tt.Frame()
	if !tt.HasText(name) || tt.HasText(patch) || tt.HasText(name+extSha256) || !tt.HasText(wantReleaseCompanion) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantReleaseComponents)
	click(t, tt, wantReleaseChecks)
	if !tt.HasText(patch) || !tt.HasText(name+extSha256) {
		t.Fatal(tt.Texts())
	}
	if tt.HasExactText(wantReleasePlatform) || tt.HasExactText(wantReleaseArch) || !tt.HasText(testSha256SumsTxt) || strings.Contains(strings.Join(tt.Texts(), singleSpace), prefixRelease) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantReleaseComponents)
	tt.Advance(time.Second)
	if tt.HasText(patch) {
		t.Fatal(msgGroupFailedToCollapse)
	}
	cards := sampleCards(cardCount1)
	cards[firstIndex].Latest = r
	v.cards.Set(cards)
	click(t, tt, wantDismiss)
	click(t, tt, wantMyApps)
	click(t, tt, testOwner0Motrix)
	if !tt.HasText(wantHistory) || tt.HasText(patch) {
		t.Fatal(tt.Texts())
	}
	v.query = func(string) { t.Fatal(msgUnexpectedReleaseQuery) }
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
	digest := sampleSha256 + strings.Repeat(testA, testDIP64)
	r := github.Release{Owner: sampleExample, Repo: sampleDesktop, Tag: sampleV123, Assets: []github.Asset{
		{ID: sampleID1, Name: fileAppSetupExe, Digest: digest},
		{ID: sampleID2, Name: fileAppSetup123Exe, Digest: digest},
	}}
	if os, cpu := nativeFilters(assetmatch.Rank(r, systemWindows, ruleValueAMD64)); os != keyReleaseWindows || cpu != keyReleaseArch {
		t.Fatal(os, cpu)
	}
	v.showTestRelease(r)
	tt.Frame()
	tt.Frame()
	if tt.HasText(r.Assets[firstIndex].Name) || !tt.HasText(r.Assets[secondIndex].Name) {
		t.Fatal(msgExpectedVersionedInstallerOnly)
	}
	click(t, tt, v.tr(keyReleaseAliases)())
	tt.Frame()
	if !tt.HasText(r.Assets[firstIndex].Name) {
		t.Fatal(msgMissingAlternateInstaller)
	}
}

const (
	fileAppSetup123Exe                                = "App-Setup-1.2.3.exe"
	fileAppSetupExe                                   = "App-Setup.exe"
	jsonAddAppAndReadReleaseAfterRestartId12Tag       = `{"id":12,"tag_name":"v2","body":"Cached changes","assets":[{"id":21,"name":"win-x64.zip","size":123,"browser_download_url":"https://github.com/o/r/releases/download/v2/win-x64.zip"}]}`
	jsonAddAppAndReadReleaseAfterRestartId101Full     = `{"id":101,"full_name":"o/r"}`
	jsonAppReleasePickerTagNameOlder                  = `{"tag_name":"older/release","id":2,"prerelease":true,"published_at":"2024-12-01T12:00:00Z","body":"## Changes\n- Fixed export","assets":[{"id":7,"name":"win-x64.zip","size":123,"browser_download_url":"https://github.com/o/r/releases/download/older%2Frelease/win-x64.zip"}]}`
	jsonAppReleasePickerTagNameV2                     = `{"tag_name":"v2","id":4}`
	msgBackgroundRefreshReplacedTheChosenVersion      = "background refresh replaced the chosen version"
	msgClickedQGotV                                   = "clicked %q, got %+v"
	msgClosedDialogChangedTheNewViewOr                = "closed dialog changed the new view or query"
	msgDidNotReturnToTheTrackedSnapshot               = "did not return to the tracked snapshot"
	msgDuplicateQueryStatusInHeader                   = "duplicate query status in header"
	msgExpectedACachedTagLookup                       = "expected a cached tag lookup"
	msgExpectedOneRequestGotDV                        = "expected one request, got %d: %v"
	msgExpectedVersionedInstallerOnly                 = "expected versioned installer only"
	msgFailedSwitchLostDisplayedRelease               = "failed switch lost displayed release"
	msgGridDidNotScroll                               = "grid did not scroll"
	msgMissingAlternateInstaller                      = "missing alternate installer"
	msgMissingStatusForAQueryWithoutA                 = "missing status for a query without a button"
	msgNewAppWasNotRevealed                           = "new app was not revealed"
	msgOpeningDetailsOrChangingTabsQueriedReleases    = "opening details or changing tabs queried releases"
	msgPageParametersLeakedS                          = "page parameters leaked: %s"
	msgQueryUnexpectedlyBlocked                       = "query unexpectedly blocked"
	msgReadingTheLibraryWentOnlineS                   = "reading the library went online: %s"
	msgReleaseActionsSurvivedRepositoryIdentityChange = "release actions survived repository identity change"
	msgReleaseWithoutNotesShouldShowItsAssets         = "release without notes should show its assets"
	msgSChangedOnErrorVV                              = "%s: changed on error: %v -> %v"
	msgSStaleErrorOrLayoutShiftAfter                  = "%s: stale error or layout shift after editing"
	msgShowAllShouldClearBothFiltersAnd               = "show all should clear both filters and keep history collapsed: %v"
	msgSpinnerVOutsideQV                              = "spinner %v outside %q %v"
	msgUnexpectedReleaseQuery                         = "unexpected release query"
	msgUnexpectedSpinnerNextToRefresh                 = "unexpected spinner next to Refresh"
	msgViewingAnAppChangedRecentSearches              = "viewing an app changed recent searches"
	pathReposOR                                       = "/repos/o/r"
	pathReposORReleasesLatest                         = "/repos/o/r/releases/latest"
	pathReposORReleasesTagsOlder                      = "/repos/o/r/releases/tags/older/release"
	pathReposORReleasesTagsV2                         = "/repos/o/r/releases/tags/v2"
	sampleAppChanges                                  = "app-changes-"
	sampleAppVersions                                 = "app-versions-"
	sampleCachedChanges                               = "Cached changes"
	sampleCurrentNotes                                = "Current notes"
	sampleDesktop                                     = "desktop"
	sampleExample                                     = "example"
	sampleFixedExport                                 = "Fixed export"
	sampleRefreshedNotes                              = "Refreshed notes"
	sampleReleaseOptions                              = "release-options"
	sampleRepoError                                   = "repo-error-"
	text2024                                          = "2024"
	text显示全部5个文件                                      = "显示全部 5 个文件"
	urlGithubComGelenmedyaRustyfilesIssues            = "https://github.com/gelenmedya/rustyfiles/issues"
	urlGithubComORIssues17                            = "https://github.com/o/r/issues/17?q=is%3Aopen#issuecomment-2"
)

const repositoryDialogFieldCount = 4
