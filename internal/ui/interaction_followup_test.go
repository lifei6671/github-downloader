package ui

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestKeyboardMoveAndEmpty(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	if err := tt.Focus(v.tr(keyOrganizeApps)()); err != nil {
		t.Fatal(err)
	}
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Advance(time.Second)
	tt.Key(noModifiers, ui.KeyHome)
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Advance(time.Second)
	run()
	list, err := db.Library(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.CategoryID != unsetID {
			t.Fatal(msgMoveMissing, c.ID, c.CategoryID)
		}
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type(sampleNoMatchingApp)
	tt.Frame()
	click(t, tt, v.tr(keyResetSearch)())
	tt.Frame()
	if len(v.categories.filtered()) != wantCount6 {
		t.Fatal(msgResetFailed)
	}
	click(t, tt, v.tr(keyAddApp)())
	tt.Type(sampleA)
	tt.Key(noModifiers, ui.KeyBackspace)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != testA {
		t.Fatal(msgIncompleteGraphemeDeletion, tt.Clipboard())
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type(testB)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != testB {
		t.Fatal(msgStaleDraft, tt.Clipboard())
	}
}

const (
	testTaskOriginalAsset  = "https://github.com/o/r/releases/download/older%2Frelease/tool.zip"
	testTaskReleasePreview = "task-release-"
	testTaskSignedQuery    = "?signature=temporary"
	testTaskRedirectURL    = "https://release-assets.githubusercontent.com/file"
	testTaskCredentialURL  = "https://user@github.com/o/r/releases/download/v1/app.zip"
	testTaskTraversalURL   = "https://github.com/o/r/releases/download/v1/%2e%2e/app.zip"
)

func TestTaskDetailCopySafeFields(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	task := downloader.Task{ID: testA, State: downloader.StateFailed, Path: testDownloadsToolZip, Error: sampleHTTP503, Source: testGhProxy, Resource: downloader.Resource{Tag: testOlderRelease, Owner: testO, Repo: testR, URL: testTaskOriginalAsset}}
	var opened string
	v.openPolicy = func(link string) { opened = link }
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	tt.Frame()
	click(t, tt, v.tr(keyTaskDetails)())
	menuPreview(t, tt, testTaskReleasePreview+languageChinese)
	tt.Resize(testDIP820, testDIP600)
	v.language.Set(languageEnglish)
	tt.Frame()
	tt.Advance(time.Second)
	menuPreview(t, tt, testTaskReleasePreview+languageEnglish)
	tag, ok := tt.Find(task.Resource.Tag)
	options, found := tt.Find(v.tr(keyTaskCopyRelease)())
	if !ok || !found || tag.W <= dip0 || tag.X+tag.W > options.X || options.X+options.W > testDIP820 {
		t.Fatal(tag, options, tt.Texts())
	}
	if tt.HasExactText(v.tr(keyCopyVersion)()) {
		t.Fatal(tt.Texts())
	}
	for key, want := range map[string]string{
		keyCopyReason:      v.taskError(task.Error),
		keyTaskCopyPath:    task.Path,
		keyTaskCopyRelease: testO + pathSlash + testR + singleSpace + testOlderRelease,
		keyTaskCopyLink:    testTaskOriginalAsset,
	} {
		click(t, tt, v.tr(key)())
		if tt.Clipboard() != want {
			t.Fatal(key, tt.Clipboard())
		}
	}
	click(t, tt, v.tr(keyReleaseGithub)())
	if opened != urlGithubComORReleasesTagOlderRelease {
		t.Fatal(opened)
	}
}

func TestTaskContextMenu(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	hash := strings.Repeat(testAb, testDIP32)
	task := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: testDownloadsToolZip, FinalSHA256: hash,
		Resource: downloader.Resource{Owner: testO, Repo: testR, Tag: testOlderRelease, URL: testTaskOriginalAsset, SHA256: hash, DigestSource: sourceOfficialAPI}}
	var opened, resumed, restarted string
	var batch []downloader.Selection
	v.openPolicy = func(link string) { opened = link }
	v.resume = func(id string) { resumed = id }
	v.restartDownload = func(id string) { restarted = id }
	v.downloadBatch = func(items []downloader.Selection) { batch = items }
	set := func() {
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		tt.Frame()
	}
	menu := func() {
		t.Helper()
		r, ok := tt.Find(filepath.Base(task.Path))
		if !ok {
			t.Fatal(tt.Texts())
		}
		tt.RightClickAt(r.Center())
		tt.Frame()
		if !tt.HasExactText(v.tr(keyTaskCopyPath)()) || tt.HasExactText(v.tr(keyTaskVersion)()) {
			t.Fatal(tt.Texts())
		}
	}
	set()
	menu()
	menuPreview(t, tt, t.Name()+languageChinese)
	if !tt.HasExactText(v.tr(keyOpenDownload)()) || !tt.HasExactText(v.tr(keyTaskOpenDir)()) || tt.HasExactText(v.tr(keyAssetRetry)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyDownloadAgain)())
	if len(batch) != singleItem || !batch[firstIndex].Redownload || batch[firstIndex].Resource != task.Resource || batch[firstIndex].Name != filepath.Base(task.Path) {
		t.Fatal(batch)
	}
	tt.Resize(testDIP820, testDIP600)
	v.language.Set(languageEnglish)
	tt.Frame()
	menu()
	menuPreview(t, tt, t.Name()+languageEnglish)
	click(t, tt, v.tr(keyOpenGithubRepo)())
	repo := testO + pathSlash + testR
	if opened != githubBaseURL+repo {
		t.Fatal(opened)
	}
	for key, value := range map[string]string{
		keyCopyVersion: task.Resource.Tag, keyCopyRepoName: repo, keyTaskCopyPath: task.Path,
		keyTaskCopyHash: hash, keyTaskCopyLink: task.Resource.URL,
	} {
		menu()
		click(t, tt, v.tr(key)())
		if tt.Clipboard() != value {
			t.Fatal(key, tt.Clipboard())
		}
	}
	menu()
	task.State, task.Error, task.FinalSHA256 = downloader.StateFailed, sampleHTTP503, emptyString
	set()
	if tt.HasExactText(v.tr(keyTaskCopyPath)()) {
		t.Fatal(tt.Texts())
	}
	menu()
	if tt.HasExactText(v.tr(keyOpenDownload)()) || tt.HasExactText(v.tr(keyTaskCopyHash)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	if resumed != task.ID {
		t.Fatal(resumed)
	}
	task.Error = network.ErrNoRange.Error()
	set()
	menu()
	click(t, tt, v.tr(keyDownloadAgain)())
	if restarted != task.ID {
		t.Fatal(restarted)
	}
	var paused string
	v.pause = func(id string) { paused = id }
	task.State, task.Error = downloader.StateDownloading, emptyString
	set()
	menu()
	task.Transferred = sampleBytes43
	set()
	click(t, tt, v.tr(keyPause)())
	if paused != task.ID {
		t.Fatal(paused)
	}
	task.State, resumed = downloader.StatePaused, emptyString
	set()
	menu()
	click(t, tt, v.tr(keyResume)())
	if resumed != task.ID {
		t.Fatal(resumed)
	}
	task.State, task.Error = downloader.StateCanceled, emptyString
	task.CatalogOrigin, task.ExpectedSHA256 = testTool, hash
	batch = nil
	set()
	menu()
	if tt.HasExactText(v.tr(keyOpenDownload)()) || tt.HasExactText(v.tr(keyAssetRetry)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyDownloadAgain)())
	if len(batch) != singleItem || !batch[firstIndex].Redownload || batch[firstIndex].CatalogOrigin != task.CatalogOrigin || batch[firstIndex].ExpectedSHA256 != hash {
		t.Fatal(batch)
	}
}

func TestTaskDirectLinkActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP820, testDIP600)
	tt.SetReduceMotion(true)
	v.language.Set(languageEnglish)
	v.page.Set(pageDownloads)
	task := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: testDownloadsToolZip, Resource: downloader.Resource{URL: urlGithubComORReleasesDownloadV1AppZip}}
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	tt.Frame()
	row, ok := tt.Find(filepath.Base(task.Path))
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.RightClickAt(row.Center())
	tt.Frame()
	if tt.HasExactText(v.tr(keyCopyVersion)()) || tt.HasExactText(v.tr(keyTaskCopyHash)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyCopyRepoName)())
	if tt.Clipboard() != testO+pathSlash+testR {
		t.Fatal(tt.Clipboard())
	}
	click(t, tt, v.tr(keyTaskDetails)())
	for _, key := range []string{keyTaskCopyRelease, keyCopyVersion, keyReleaseGithub} {
		if _, ok := tt.Find(v.tr(key)()); ok {
			t.Fatal(key, tt.Texts())
		}
	}
	click(t, tt, v.tr(keyTaskCopyLink)())
	if tt.Clipboard() != task.Resource.URL {
		t.Fatal(tt.Clipboard())
	}
}

func TestTaskDownloadLink(t *testing.T) {
	for _, raw := range []string{urlGithubComORArchiveRefsTagsV1Zip, urlGithubComORReleasesDownloadV1AppZip} {
		if link, repo := taskDownloadLink(raw); link != raw || repo != testO+pathSlash+testR {
			t.Fatal(link)
		}
	}
	for _, raw := range []string{
		emptyString, urlGithubComORReleasesTagV2, testTaskRedirectURL + testTaskSignedQuery, testTaskCredentialURL, testTaskTraversalURL,
		urlExampleOrg + pathSlash + urlGithubComORReleasesDownloadV1AppZip,
		urlGithubComORArchiveRefsTagsV1Zip + testTaskSignedQuery, urlGithubComORReleasesDownloadV1AppZip + testTaskSignedQuery,
	} {
		if link, repo := taskDownloadLink(raw); link != emptyString || repo != emptyString {
			t.Fatal(link)
		}
	}
}

func TestGridDeletionKeyboardTarget(t *testing.T) {
	tt, v := categoryFixture(t, false)
	list := v.categories.filtered()
	v.inspecting.Set(appInspection{id: list[secondIndex].ID})
	tt.Advance(time.Second)
	next := list[thirdIndex].ID
	cards := append([]library.Card(nil), list[:sampleCount1]...)
	cards = append(cards, list[thirdIndex:]...)
	v.cards.Set(cards)
	tt.Frame()
	v.inspecting.Set(appInspection{})
	tt.Advance(time.Second)
	if !v.categories.grid.Focused() {
		t.Fatal(msgNoGridFocus)
	}
	tt.Key(noModifiers, ui.KeyEnter)
	if v.inspecting.Peek().id != next {
		t.Fatal(msgWrongNewTarget, v.inspecting.Peek().id, next)
	}
}

func TestGridHitAndEscapeDuringDrag(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, v.tr(keyOrganizeApps)())
	label := fmt.Sprintf(v.tr(keySelectApp)(), testMotrix)
	rect, ok := tt.Find(label)
	if !ok {
		t.Fatal(label)
	}
	for _, p := range []ui.Point{{X: rect.X + testDIP4, Y: rect.Center().Y}, rect.Center(), {X: rect.X + rect.W - testDIP4, Y: rect.Center().Y}} {
		was := a.selected.PeekHas(sampleCount1)
		tt.ClickAt(p)
		tt.Frame()
		if a.selected.PeekHas(sampleCount1) == was || v.inspecting.Peek().id != unsetID {
			t.Fatal(msgOverlap, rect, p)
		}
	}
	list := make([]store.Category, testDIP80)
	for i := range list {
		list[i] = store.Category{ID: int64(i + indexStep), Name: fmt.Sprintf(formatFolder02D, i)}
	}
	a.list.Set(list)
	tt.Frame()
	tt.Frame()
	from := categoryPoint(t, tt, testMotrix)
	// Category names also appear on the cards. Measure the rail itself.
	target := a.categoryAnchors[secondIndex].Shown()
	if target.Empty() {
		t.Fatal(msgFirstCategoryNotVisibleBeforeDrag)
	}
	tt.Press(from, primaryPointerButton)
	tt.MoveTo(ui.Point{X: target.Center().X, Y: testDIP806})
	for range testDIP45 {
		tt.Advance(testMilliseconds16 * time.Millisecond)
	}
	if !a.dragging.Peek() || !a.categoryAnchors[secondIndex].Shown().Empty() {
		t.Fatal(msgEdgeScrollMissing)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	labelAtTop := func() string {
		for _, c := range list {
			if !a.categoryAnchors[c.ID].Shown().Empty() {
				return c.Name
			}
		}
		return emptyString
	}
	first := labelAtTop()
	tt.Advance(time.Second)
	if a.dragging.Peek() || first == emptyString || first != labelAtTop() || a.busy.Peek() {
		t.Fatal(msgDragDidNotStop, first, labelAtTop())
	}
}

func TestMoveIntoNewCategoryRechecksSelection(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	pressCard(t, tt, testLocalSend)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleProjects)
	v.categories.search.Set(testMotrix)
	tt.Frame()
	tt.Key(noModifiers, ui.KeyEnter)
	run()
	run()
	entries, err := db.Library(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.ID == sampleID1 && e.CategoryID <= sampleID2 || e.ID == sampleID2 && e.CategoryID != sampleID2 {
			t.Fatalf(msgUnexpectedCategoryDForD, e.CategoryID, e.ID)
		}
	}
}

func TestNavigationDuringQueue(t *testing.T) {
	tt, v := shellFixture(t)
	origin := v.navigation
	page := v.page.Peek()
	v.page.Set(pageSettings)
	tt.Frame()
	v.page.Set(page)
	tt.Frame()
	if v.navigation == origin {
		t.Fatal(msgStaleNavigation)
	}
}

func TestTrayJitter(t *testing.T) {
	icon := mygo.Rectangle{X: testDIP20, Y: testDIP10, Width: testDIP20, Height: testDIP20}
	p := trayPreview{panel: &mygo.Window{}}
	now := time.Now()
	outside := mygo.Point{}
	inside := mygo.Point{X: testDIP21, Y: testDIP11}
	if !p.previewVisible(now, outside, icon) || !p.previewVisible(now.Add(testMilliseconds80*time.Millisecond), inside, icon) || !p.previewVisible(now.Add(time.Second), outside, icon) || p.previewVisible(now.Add(testSeconds2*time.Second), outside, icon) {
		t.Fatal(msgPreviewFlickersOrSticks)
	}
}

func TestLargeReleaseVirtualSearch(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI}
	for i := sampleCount1; i <= wantCount1000; i++ {
		name := fmt.Sprintf(fileSample04DWindowsX64Zip, i)
		r.Assets = append(r.Assets, github.Asset{ID: int64(i), Name: name, Size: sampleBytes20, URL: urlGithubComORReleasesDownloadPrefix + name})
	}
	var jobs []func()
	v.background = func(job func()) { jobs = append(jobs, job) }
	v.post = func(f func()) { f() }
	stale := r
	stale.Tag = testV1
	stale.Assets = r.Assets[:testDIP100]
	v.showTestRelease(stale)
	tt.Frame()
	v.showTestRelease(r)
	tt.Frame()
	if len(jobs) != wantCount2 || tt.HasExactText(r.Assets[firstIndex].Name) {
		t.Fatal(msgClassificationMustBeDeferred, len(jobs))
	}
	if tt.HasExactText(v.tr(keyReleasePlatform)()) || tt.HasExactText(v.tr(keyReleaseArch)()) {
		t.Fatal(tt.Texts())
	}
	jobs[secondIndex]()
	tt.Frame()
	if tt.HasExactText(v.tr(keyReleasePlatform)()) || tt.HasExactText(v.tr(keyReleaseArch)()) || !tt.HasExactText(r.Assets[firstIndex].Name) {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	jobs[firstIndex]()
	tt.Frame()
	if !tt.Focused(v.tr(keyFindAsset)()) {
		t.Fatal(msgManualFilterOverwrittenWhileRanking)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	last := r.Assets[testDIP999].Name
	if tt.HasExactText(last) || !tt.HasExactText(r.Assets[firstIndex].Name) {
		t.Fatal(msgUnexpectedMountedRows, len(tt.Texts()))
	}
	click(t, tt, v.tr(keyMultiSelect)())
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type(text1000)
	tt.Frame()
	tt.Frame()
	tt.ClickAt(categoryPoint(t, tt, last))
	tt.Frame()
	if !tt.Checked(fmt.Sprintf(v.tr(keySelectAsset)(), last)) {
		t.Fatal(msgLastItemNotSelectable)
	}
}
func TestDialogScrollOwnership(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(cardCount200)
	cards[firstIndex].Latest.Body = strings.Repeat(sampleLongTextNN, testDIP120)
	v.cards.Set(cards)
	tt.Frame()
	tt.Frame()
	before, ok := tt.Find(cards[firstIndex].Repo)
	if !ok {
		t.Fatal(msgMissingAnchor)
	}
	v.inspecting.Set(appInspection{id: cards[firstIndex].ID, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	p := ui.Point{X: testDIP520, Y: testDIP410}
	tt.SendScroll(p, ui.ScrollEvent{DY: testDIP83, Precise: true})
	tt.SendScroll(p, ui.ScrollEvent{DY: sampleCount27, Precise: true, Momentum: true})
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Advance(time.Second)
	after, ok := tt.Find(cards[firstIndex].Repo)
	if !ok || before != after {
		t.Fatal(msgBackgroundScrolled, before, after)
	}
	tt.SendScroll(p, ui.ScrollEvent{DY: testDIP83, Precise: true})
	tt.Advance(time.Second)
	if r, ok := tt.Find(cards[firstIndex].Repo); ok && r.Y >= before.Y {
		t.Fatal(msgTrackpadEventIgnored)
	}
}

func TestDirectoryPickerFallback(t *testing.T) {
	base := t.TempDir()
	current := t.TempDir()
	file := filepath.Join(base, sampleFile)
	if err := os.WriteFile(file, nil, privateFileMode); err != nil {
		t.Fatal(err)
	}
	look := func() (string, error) { return base, nil }
	if got := pickerDirectory(current, look); got != current {
		t.Fatal(got)
	}
	if got := pickerDirectory(file, look); got != base {
		t.Fatal(got)
	}
	preferred, err := prepareDownloadDirectory(base)
	if err != nil {
		t.Fatal(err)
	}
	if got := pickerDirectory(filepath.Join(current, sampleMissing), look); got != preferred {
		t.Fatal(got)
	}
	if got := pickerDirectory(emptyString, func() (string, error) { return emptyString, os.ErrNotExist }); got != emptyString {
		t.Fatal(got)
	}
}

func TestConcurrentControls(t *testing.T) {
	_, v := shellFixture(t)
	v.busy.Set(true)
	if !v.beginQuery() || v.beginQuery() || !v.busy.Peek() {
		t.Fatal(msgQueryIncorrectlySharesNetworkLock)
	}
	var work []func()
	calls := sampleCount0
	v.background = func(f func()) { work = append(work, f) }
	v.post = func(f func()) { f() }
	v.report = func(err error) {
		if !errors.Is(err, os.ErrPermission) {
			t.Fatal(err)
		}
	}
	stop := func() error { calls++; return os.ErrPermission }
	for i := firstIndex; i < wantCount20; i++ {
		v.stopTask(testA, stop)
	}
	if len(work) != singleItem || v.claimLaunch(testA) || !v.claimLaunch(testB) || v.claimLaunch(testB) {
		t.Fatal(msgDuplicateCommand)
	}
	work[firstIndex]()
	if calls != wantCount1 || !v.claimLaunch(testA) {
		t.Fatal(msgCannotRetry)
	}
}
func TestDiagnosticExportAndRecovery(t *testing.T) {
	tt, v := shellFixture(t)
	c := network.Check{Host: diagnosticTargets()[firstIndex], DNS: time.Millisecond, TLS: testMilliseconds10 * time.Millisecond, Error: urlPrivateTestTokenSignatureSecretTimeout, Issuer: sampleSecret, IP: sampleSecret}
	text := v.diagnosticSummaryText(c)
	if !strings.Contains(text, v.tr(keyTimeout)()) || !strings.Contains(text, v.tr(keyDiagnosticTls)()) || strings.Contains(text, sampleSecret) {
		t.Fatal(text)
	}
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1280, testDIP900)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	checks := append([]network.Check(nil), v.checks.Peek()...)
	for i := range checks {
		checks[i].Error = c.Error
	}
	v.checks.Set(checks)
	tt.Frame()
	click(t, tt, v.tr(keyDiagnosticApi)())
	if !tt.HasText(v.tr(keyTimeout)()) || tt.HasText(sampleSecret) {
		t.Fatal(msgUnsafeDiagnosticError)
	}
	c.Host = sampleEvilTest
	if v.diagnosticSummaryText(c) != emptyString {
		t.Fatal(msgUnrecognizedTarget)
	}
	for raw, key := range map[string]string{sampleHTTP503: keyServiceUnavailable, testHTTP403: keyPermissionDenied, testConnectTimeout: keyTimeout, reasonUnexpectedEOF: keyTransferInterrupted, reasonCleanup: keyCleanupRetry, sampleX509Secret: keyCheckCertificate} {
		if got := v.taskError(raw); !strings.Contains(got, v.tr(key)()) || strings.Contains(got, sampleSecret) {
			t.Fatal(raw, got)
		}
	}
	if got := errorText(v.language.Peek(), &url.Error{URL: sampleSecret, Err: &net.DNSError{Name: sampleSecret}}, false); got != v.tr(keyCheckDns)() {
		t.Fatal(got)
	}
}

func TestSelectionAcrossFiltersAndPages(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(ui.Cmd, ui.KeyA)
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(testMotrix)
	tt.Frame()
	if a.selected.PeekLen() != wantCount1 || len(a.dragCards(a.filtered()[firstIndex]).cards) != singleItem {
		t.Fatal(msgHiddenEntryBecameActionable)
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	v.cards.Set(v.cards.Peek()[:sampleCount5])
	tt.Frame()
	v.page.Set(pageLibrary)
	tt.Frame()
	if !a.organizing.Peek() || a.selected.PeekLen() != wantCount1 {
		t.Fatal(msgLostSelectionOnReturn)
	}
	click(t, tt, v.tr(keySearchApps)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(noModifiers, ui.KeyBackspace)
	tt.Frame()
	if a.selected.PeekLen() != wantCount5 {
		t.Fatal(a.selected.PeekKeys())
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if a.selected.PeekLen() != wantCount0 || len(a.parked) != emptyCount {
		t.Fatal(msgStaleSelection)
	}
}

func TestGridPageAndMoveShortcut(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	v.cards.Set(sampleCards(cardCount80))
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(noModifiers, ui.KeyHome)
	first := a.filtered()[firstIndex].ID
	if a.cardAnchors[first].Shown().Empty() {
		t.Fatal(msgHomeDidNotRevealTheFirstCard)
	}
	tt.Key(noModifiers, ui.KeyPageDown)
	if runtime.GOOS == systemDarwin {
		// On macOS Page Down scrolls the viewport without moving the cursor.
		tt.Advance(time.Second)
		if !a.cardAnchors[first].Shown().Empty() || a.selected.PeekLen() != wantCount0 {
			t.Fatal(msgPageDownDidNotScrollTheGrid)
		}
		tt.Key(noModifiers, ui.KeyDown)
	}
	tt.Key(noModifiers, ui.KeySpace)
	tt.Frame()
	if a.selected.PeekLen() != wantCount1 || a.selected.PeekHas(a.filtered()[firstIndex].ID) {
		t.Fatal(a.selected.PeekKeys())
	}
	tt.Key(ui.Shift, ui.KeyPageUp)
	tt.Frame()
	if a.selected.PeekLen() < wantCount2 || !a.selected.PeekHas(a.filtered()[firstIndex].ID) {
		t.Fatal(a.selected.PeekKeys())
	}
	menuItems := func() int {
		count := sampleCount0
		for _, label := range tt.Texts() {
			if label == sampleDev {
				count++
			}
		}
		return count
	}
	before := menuItems()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Advance(time.Second)
	if menuItems() <= before {
		t.Fatal(msgMoveMenuMissing)
	}
	if tt.HasExactText(checkMark) {
		t.Fatal(msgBatchMoveShouldNotMarkASingle)
	}
	tt.Key(noModifiers, ui.KeyDown)
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Advance(time.Second)
	if !a.organizing.Peek() || menuItems() != before {
		t.Fatal(msgMenuDismissal, a.organizing.Peek(), before, menuItems())
	}
}

func TestUserCategorySearch(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	a.list.Set([]store.Category{{ID: sampleID1, Name: text编程语言}, {ID: sampleID2, Name: sampleTools}})
	tt.Key(ui.Cmd, ui.KeyF)
	for _, term := range []string{sampleBCYY, sampleBianchengyuyan, sampleBcyyMtrx} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(term)
		tt.Frame()
		if !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) || !tt.HasText(v.tr(keyAppCategory)()+text编程语言InteractionFollowup) {
			t.Fatal(term, len(a.filtered()))
		}
	}
}
func TestComposeAndDraftSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyAddApp)())
	tt.Compose(sampleNi, sampleCount2)
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Frame()
	if tt.HasText(v.tr(keyInvalidRepo)()) {
		t.Fatal(msgCompositionSubmitted)
	}
	tt.Type(sampleOwnerName)
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != testE {
		t.Fatal(msgSelectionLost, tt.Clipboard())
	}
}

func TestCategoryGraphemesAndErrorLayout(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyNewCategory)())
	name := strings.Repeat(sampleTestCategoryGraphemesAndErrorLayout, library.MaxCategoryNameLength)
	tt.Type(name + testA)
	before, _ := tt.Find(v.tr(keyUncategorized)())
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Frame()
	after, _ := tt.Find(v.tr(keyUncategorized)())
	if !tt.HasText(v.tr(keyCategoryLong)()) || before.Y != after.Y {
		t.Fatal(before, after)
	}
	tt.Key(noModifiers, ui.KeyBackspace)
	tt.Key(noModifiers, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[len(list)-lastIndexOffset].Name != name {
		t.Fatal(err, len(list))
	}
}

const (
	cardCount80                               = 80
	cardCount200                              = 200
	fileSample04DWindowsX64Zip                = "sample-%04d-windows-x64.zip"
	formatFolder02D                           = "Folder%02d"
	msgBackgroundScrolled                     = "background scrolled"
	msgBatchMoveShouldNotMarkASingle          = "batch move should not mark a single category"
	msgCannotRetry                            = "cannot retry"
	msgClassificationMustBeDeferred           = "classification must be deferred"
	msgCompositionSubmitted                   = "composition submitted"
	msgDragDidNotStop                         = "drag did not stop"
	msgDuplicateCommand                       = "duplicate command"
	msgEdgeScrollMissing                      = "edge scroll missing"
	msgFirstCategoryNotVisibleBeforeDrag      = "first category not visible before drag"
	msgHiddenEntryBecameActionable            = "hidden entry became actionable"
	msgHomeDidNotRevealTheFirstCard           = "Home did not reveal the first card"
	msgIncompleteGraphemeDeletion             = "incomplete grapheme deletion"
	msgLastItemNotSelectable                  = "last item not selectable"
	msgLostSelectionOnReturn                  = "lost selection on return"
	msgManualFilterOverwrittenWhileRanking    = "manual filter overwritten while ranking"
	msgMenuDismissal                          = "menu dismissal"
	msgMissingAnchor                          = "missing anchor"
	msgMoveMenuMissing                        = "move menu missing"
	msgMoveMissing                            = "move missing"
	msgNoGridFocus                            = "no grid focus"
	msgOverlap                                = "overlap"
	msgPageDownDidNotScrollTheGrid            = "Page Down did not scroll the grid independently"
	msgPreviewFlickersOrSticks                = "preview flickers or sticks"
	msgQueryIncorrectlySharesNetworkLock      = "query incorrectly shares network lock"
	msgSelectionLost                          = "selection lost"
	msgStaleDraft                             = "stale draft"
	msgStaleNavigation                        = "stale navigation"
	msgStaleSelection                         = "stale selection"
	msgTrackpadEventIgnored                   = "trackpad event ignored"
	msgUnexpectedCategoryDForD                = "unexpected category %d for %d"
	msgUnexpectedMountedRows                  = "unexpected mounted rows"
	msgUnrecognizedTarget                     = "unrecognized target"
	msgUnsafeDiagnosticError                  = "unsafe diagnostic error"
	msgWrongNewTarget                         = "wrong new target"
	sampleA                                   = "a👩‍💻"
	sampleBCYY                                = "BCYY"
	sampleBcyyMtrx                            = "bcyy  mtrx"
	sampleBianchengyuyan                      = "bianchengyuyan"
	sampleEvilTest                            = "evil.test"
	sampleFile                                = "file"
	sampleHTTP503                             = "HTTP 503"
	sampleLongTextNN                          = "long text\n\n"
	sampleNi                                  = "ni"
	sampleNoMatchingApp                       = "No_Matching_App"
	sampleOwnerName                           = "owner/name"
	sampleProjects                            = "Projects"
	sampleSecret                              = "secret"
	sampleTestCategoryGraphemesAndErrorLayout = "👩‍💻"
	sampleX509Secret                          = "x509: secret"
	text1000                                  = "1000"
	text编程语言                                  = "编程语言"
	text编程语言InteractionFollowup               = "  编程语言"
	urlGithubComORReleasesDownloadPrefix      = "https://github.com/o/r/releases/download/v2/"
	urlPrivateTestTokenSignatureSecretTimeout = "GET https://private.test/token?signature=secret: timeout"
)
