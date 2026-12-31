package ui

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const delayedPublish = 30 * time.Millisecond
const privateProjectParent = `{"id":42,"full_name":"Org/tool","private":true}`
const changedProjectParent = `{"id":43,"full_name":"Org/tool","private":false,"default_branch":"main"}`

type searchSessionFixture struct {
	tt           *ui.Tester
	v            *desktopShell
	parent       string
	latestStatus int
	stable       string
	calls        map[string]int
	translation  introMock
	submitted    []downloader.Resource
}

func searchSession(t *testing.T) *searchSessionFixture {
	t.Helper()
	tt, v := projectFixture(t, languageChinese)
	f := &searchSessionFixture{tt: tt, v: v, parent: introProjectParent, latestStatus: http.StatusOK, stable: nativeProjectReleaseFixture(), calls: make(map[string]int)}
	v.app.Introductions = readme.New(t.TempDir(), v.app.GitHub, &f.translation)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		f.calls[r.URL.Path]++
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, f.parent), nil
		case fixtureProjectLatest:
			return projectResponse(f.latestStatus, f.stable), nil
		case fixtureProjectReleases:
			return projectResponse(http.StatusOK, fixtureProjectVersions), nil
		case fixtureProjectTag:
			return projectResponse(http.StatusNotFound, emptyString), nil
		}
		if r.URL.Host == introRawHost {
			return projectResponse(http.StatusOK, introSampleEnglish), nil
		}
		t.Fatal(r.URL)
		return nil, github.ErrSearchResponse
	})
	v.download = func(r downloader.Resource, _ string) { f.submitted = append(f.submitted, r) }
	v.downloadBatch = func(items []downloader.Selection) {
		for _, item := range items {
			f.submitted = append(f.submitted, item.Resource)
		}
	}
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	clear(f.calls)
	return f
}

func (f *searchSessionFixture) open() {
	f.tt.ClickAt(f.v.projects.list.buttons[sampleID42].about.Bounds().Center())
	f.tt.Advance(time.Second)
	f.tt.Frame()
}

func (f *searchSessionFixture) seedRelease(t *testing.T) github.Release {
	t.Helper()
	f.tt.ClickAt(f.v.projects.list.buttons[sampleID42].LayoutBounds().Center())
	f.tt.Advance(time.Second)
	f.tt.Frame()
	r := f.v.projects.release.Peek()
	if r.Tag != testV2 {
		t.Fatal(r.Tag)
	}
	click(t, f.tt, f.v.tr(keyDismiss)())
	f.tt.Frame()
	clear(f.calls)
	return r
}

func TestProjectSessionDownload(t *testing.T) {
	for _, action := range []string{keyMarketDownload, keyIntroRevoked, keyIntroRefresh, keyResourceChanged} {
		t.Run(action, func(t *testing.T) {
			f := searchSession(t)
			r := f.seedRelease(t)
			v := f.v
			if action == keyIntroRevoked {
				f.parent = changedProjectParent
			}
			f.open()
			if f.v.projects.detail.Peek() == nil {
				if action != keyIntroRevoked {
					t.Fatal(action)
				}
				return
			}
			git := v.app.GitHub
			switch action {
			case keyIntroRefresh:
				if err := git.InvalidateReleasePreview(t.Context(), r.Owner, r.Repo); err != nil {
					t.Fatal(err)
				}
			case keyResourceChanged:
				if err := git.WithdrawRelease(t.Context(), r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
					t.Fatal(err)
				}
			}
			clear(f.calls)
			click(t, f.tt, v.tr(keyMarketDownload)())
			f.tt.Frame()
			if len(f.calls) != emptyCount {
				t.Fatal(f.calls)
			}
			if action == keyMarketDownload {
				if len(f.submitted) != singleItem || f.submitted[firstIndex].Tag != r.Tag {
					t.Fatal(f.submitted)
				}
			} else if len(f.submitted) != emptyCount {
				t.Fatal(f.submitted)
			}
		})
	}
}

func TestProjectSessionConflictAfterRefresh(t *testing.T) {
	f := searchSession(t)
	f.open()
	f.parent = changedProjectParent
	click(t, f.tt, f.v.tr(keyIntroRefresh)())
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if f.calls[fixtureProjectParent] != wantCount2 {
		t.Fatal(f.calls)
	}
	if f.v.projects.detail.Peek() != nil {
		click(t, f.tt, f.v.tr(keyReleaseAssets)())
		f.tt.Frame()
	}
	if f.calls[fixtureProjectLatest] != emptyCount || f.tt.HasExactText(fixtureNativeProjectFile) {
		t.Fatal(f.calls)
	}
}

func TestProjectSessionStaleVersionColdIntro(t *testing.T) {
	f := searchSession(t)
	r := f.seedRelease(t)
	if err := f.v.app.GitHub.InvalidateReleasePreview(t.Context(), r.Owner, r.Repo); err != nil {
		t.Fatal(err)
	}
	f.open()
	click(t, f.tt, f.v.tr(keyReleaseAssets)())
	if f.calls[fixtureProjectParent] != singleItem || f.calls[fixtureProjectLatest] != singleItem || !f.tt.HasExactText(fixtureNativeProjectFile) {
		t.Fatal(f.calls)
	}
}

func TestProjectSessionResolveUnknownID(t *testing.T) {
	f := searchSession(t)
	r := f.seedRelease(t)
	p := f.v.projects
	row := p.matches.Peek().Items[firstIndex]
	row.ID, row.EntryID = unsetID, sampleID42
	p.choose(row, projectAbout)
	f.tt.Frame()
	f.tt.Advance(time.Second)
	if p.detail.Peek().ID != r.RepositoryID || p.release.Peek().Tag != r.Tag || !p.release.Peek().Cached || f.calls[fixtureProjectParent] != singleItem || f.calls[fixtureProjectLatest] != emptyCount {
		t.Fatal(p.release.Peek().Tag, f.calls)
	}
}

func TestProjectSessionMenuBeforeLatest(t *testing.T) {
	f := searchSession(t)
	f.latestStatus = http.StatusNotFound
	f.open()
	click(t, f.tt, f.v.tr(keyReleaseVersions)())
	f.tt.KeyPress(noModifiers, ui.KeyEscape)
	f.tt.Frame()
	click(t, f.tt, f.v.tr(keyReleaseAssets)())
	if f.calls[fixtureProjectParent] != singleItem || f.calls[fixtureProjectReleases] != singleItem || f.calls[fixtureProjectLatest] != singleItem || !f.tt.HasExactText(testV1) {
		t.Fatal(f.calls)
	}
}

func TestProjectSessionWithdrawnTag(t *testing.T) {
	f := searchSession(t)
	f.latestStatus = http.StatusNotFound
	f.open()
	click(t, f.tt, f.v.tr(keyReleaseAssets)())
	click(t, f.tt, testV1)
	f.tt.Frame()
	if f.calls[fixtureProjectTag] != singleItem {
		t.Fatal(f.calls)
	}
	clear(f.calls)
	click(t, f.tt, f.v.tr(keyReleaseVersions)())
	if f.tt.HasExactText(testV1) || len(f.calls) != emptyCount {
		t.Fatal(f.calls, f.tt.Texts())
	}
}

func TestProjectSessionCancelTranslation(t *testing.T) {
	f := searchSession(t)
	f.open()
	v := f.v
	background := v.background
	var pending []func()
	v.background = func(fn func()) { pending = append(pending, fn) }
	click(t, f.tt, v.tr(keyIntroTranslate)())
	v.background = background
	if len(pending) != singleItem {
		t.Fatal(len(pending))
	}
	click(t, f.tt, v.tr(keyReleaseAssets)())
	clear(f.calls)
	pending[firstIndex]()
	f.tt.Frame()
	click(t, f.tt, v.tr(keyAppDetails)())
	if f.translation.calls != emptyCount || len(f.calls) != emptyCount || !f.tt.HasExactText(introSampleEnglish) {
		t.Fatal(f.translation.calls, f.calls)
	}
}

func TestProjectSessionLateDownload(t *testing.T) {
	f := searchSession(t)
	f.seedRelease(t)
	f.open()
	v := f.v
	post := v.post
	var replies []func()
	v.post = func(fn func()) { replies = append(replies, fn) }
	clear(f.calls)
	click(t, f.tt, v.tr(keyMarketDownload)())
	v.post = post
	if len(replies) != singleItem {
		t.Fatal(len(replies))
	}
	click(t, f.tt, v.tr(keyDismiss)())
	f.tt.Frame()
	replies[firstIndex]()
	if len(f.submitted) != emptyCount || len(f.calls) != emptyCount {
		t.Fatal(f.submitted, f.calls)
	}
}

func TestProjectSessionHiddenTranslation(t *testing.T) {
	f := searchSession(t)
	v := f.v
	pref := v.prefs.Peek()
	pref.AutoTranslateIntro = true
	pref.Translator = network.Google
	v.prefs.Set(pref)
	post := v.post
	var queue []func()
	v.post = func(fn func()) { queue = append(queue, fn) }
	f.open()
	queue[firstIndex]()
	f.tt.Frame()
	v.post = post
	click(t, f.tt, v.tr(keyReleaseAssets)())
	clear(f.calls)
	queue[indexStep]()
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if !f.tt.Checked(v.tr(keyReleaseAssets)()) || f.translation.calls != emptyCount {
		t.Fatal(f.translation.calls)
	}
	click(t, f.tt, v.tr(keyAppDetails)())
	if f.translation.calls != singleItem || len(f.calls) != emptyCount || !f.tt.HasText(introTranslated) {
		t.Fatal(f.translation.calls, f.calls)
	}
}

func (f *searchSessionFixture) versions() {
	f.tt.ClickAt(f.v.projects.list.buttons[sampleID42].LayoutBounds().Center())
	f.tt.Advance(time.Second)
	f.tt.Frame()
}

func (f *searchSessionFixture) click(t *testing.T, key string) {
	t.Helper()
	click(t, f.tt, f.v.tr(key)())
	f.tt.Frame()
}

func TestProjectSessionReplacedAttachment(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		f := searchSession(t)
		r := f.seedRelease(t)
		next := r
		next.Assets = append([]github.Asset(nil), r.Assets...)
		next.Assets[firstIndex].ID = sampleID43
		next.FetchedAt = time.Now()
		tag := r.Tag
		if mixed {
			tag = emptyString
		}
		if err := f.v.app.GitHub.SaveRepositoryRelease(t.Context(), r.RepositoryID, next, tag, mixed); err != nil {
			t.Fatal(err)
		}
		f.open()
		clear(f.calls)
		f.click(t, keyMarketDownload)
		if len(f.submitted) != emptyCount || len(f.calls) != emptyCount {
			t.Fatal(mixed, f.submitted, f.calls)
		}
	}
}

func TestProjectSessionConflictConsumers(t *testing.T) {
	for _, key := range []string{keyMarketSave, keyReleaseNotes, keyAppDetails} {
		t.Run(key, func(t *testing.T) {
			f := searchSession(t)
			r := f.seedRelease(t)
			if key == keyAppDetails {
				f.open()
				f.click(t, keyDismiss)
			}
			f.versions()
			if key != keyMarketSave {
				f.click(t, key)
			}
			f.parent = changedProjectParent
			clear(f.calls)
			if key == keyMarketSave {
				f.click(t, key)
			} else {
				f.click(t, keyIntroTranslate)
			}
			f.tt.Advance(time.Second)
			f.tt.Frame()
			if f.v.projects.detail.Peek() != nil || f.calls[fixtureProjectParent] != singleItem ||
				f.v.app.GitHub.CheckRepositoryIdentity(t.Context(), r.Owner, r.Repo, r.RepositoryID) == nil {
				t.Fatal(f.calls, f.tt.Texts())
			}
		})
	}
}

func TestProjectSessionWithdrawnDownloads(t *testing.T) {
	for _, exact := range []bool{false, true} {
		for _, sidebar := range []bool{true, false} {
			f := searchSession(t)
			r := f.seedRelease(t)
			if exact {
				f.v.showTestRelease(r)
				f.tt.Frame()
			} else {
				f.versions()
			}
			if sidebar {
				f.click(t, keyAppDetails)
			}
			if err := f.v.app.GitHub.WithdrawRelease(t.Context(), r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
				t.Fatal(err)
			}
			clear(f.calls)
			if sidebar {
				f.click(t, keyMarketDownload)
			} else {
				click(t, f.tt, wantDownload)
			}
			f.tt.Advance(time.Second)
			f.tt.Frame()
			if f.tt.HasExactText(f.v.tr(keyProjectLoading)()) || len(f.submitted) != emptyCount || len(f.calls) != emptyCount {
				t.Fatal(exact, sidebar, f.submitted, f.calls)
			}
		}
	}
}

func TestProjectSessionDelayedAdmission(t *testing.T) {
	for _, key := range []string{keyReleaseAssets, keyAppDetails, keyResourceChanged, keyIntroRevoked} {
		t.Run(key, func(t *testing.T) {
			f := searchSession(t)
			f.versions()
			f.click(t, keyAppDetails)
			v := f.v
			r := v.projects.release.Peek()
			post := v.post
			var queued []func()
			v.post = func(fn func()) { queued = append(queued, fn) }
			if key == keyReleaseAssets {
				if err := v.app.GitHub.WithdrawRelease(t.Context(), r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
					t.Fatal(err)
				}
			}
			f.click(t, keyMarketDownload)
			v.post = post
			if len(queued) != singleItem {
				t.Fatal(len(queued))
			}
			switch key {
			case keyIntroRevoked:
				f.parent = changedProjectParent
				if _, err := v.app.GitHub.ReadmeParent(t.Context(), fixtureProjectPath, r.RepositoryID); err == nil {
					t.Fatal(f.calls)
				}
			case keyResourceChanged:
				if err := v.app.GitHub.WithdrawRelease(t.Context(), r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
					t.Fatal(err)
				}
			default:
				f.click(t, keyReleaseAssets)
				if key == keyAppDetails {
					f.click(t, keyAppDetails)
				}
			}
			clear(f.calls)
			queued[firstIndex]()
			f.tt.Frame()
			if len(f.submitted) != emptyCount || len(f.calls) != emptyCount || f.tt.HasExactText(v.tr(keyProjectLoading)()) {
				t.Fatal(f.submitted, f.calls, f.tt.Texts())
			}
		})
	}
}

func TestProjectSessionReturnAfterMissing(t *testing.T) {
	f := searchSession(t)
	f.versions()
	f.click(t, keyAppDetails)
	r := f.v.projects.release.Peek()
	if err := f.v.app.GitHub.WithdrawRelease(t.Context(), r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
		t.Fatal(err)
	}
	f.click(t, keyMarketDownload)
	f.latestStatus = http.StatusNotFound
	f.click(t, keyReleaseAssets)
	f.tt.KeyPress(noModifiers, ui.KeyEscape)
	f.tt.Frame()
	if f.tt.HasExactText(f.v.tr(keyProjectLoading)()) || !f.tt.Checked(f.v.tr(keyAppDetails)()) {
		t.Fatal(f.calls, f.tt.Texts())
	}
}

func TestProjectSessionMenuAfterCache(t *testing.T) {
	f := searchSession(t)
	f.seedRelease(t)
	f.open()
	f.click(t, keyReleaseAssets)
	f.click(t, keyReleaseVersions)
	if f.calls[fixtureProjectParent] != singleItem || f.calls[fixtureProjectReleases] != singleItem || f.calls[fixtureProjectLatest] != emptyCount {
		t.Fatal(f.calls)
	}
}

func TestProjectSessionMatchingStableMenu(t *testing.T) {
	f := searchSession(t)
	git := f.v.app.GitHub
	httpClient := git.HTTP
	git.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fixtureProjectReleases {
			f.calls[req.URL.Path]++
			return projectResponse(http.StatusOK, strings.Replace(fixtureProjectVersions, fixtureProjectPreview, f.stable, singleItem)), nil
		}
		return httpClient.Do(req)
	})
	f.open()
	f.click(t, keyReleaseVersions)
	f.tt.KeyPress(noModifiers, ui.KeyEscape)
	f.tt.Frame()
	f.click(t, keyReleaseAssets)
	clear(f.calls)
	f.click(t, keyReleaseVersions)
	if len(f.calls) != emptyCount || !f.tt.HasExactText(testV2) {
		t.Fatal(f.calls, f.tt.Texts())
	}
}

func TestProjectSessionQuickReplacement(t *testing.T) {
	for _, exact := range []bool{false, true} {
		f := searchSession(t)
		r := f.seedRelease(t)
		if exact {
			f.v.input.Set(fixtureProjectPath)
			f.v.acceptQuery(fixtureProjectPath, fixtureProjectPath, r)
			f.tt.Frame()
			f.tt.Frame()
		}
		next := r
		next.Assets = append([]github.Asset(nil), r.Assets...)
		next.Assets[firstIndex].ID = sampleID43
		next.FetchedAt = time.Now()
		if err := f.v.app.GitHub.SaveRepositoryRelease(t.Context(), r.RepositoryID, next, r.Tag, false); err != nil {
			t.Fatal(err)
		}
		clear(f.calls)
		f.click(t, keyMarketDownload)
		if len(f.calls) != emptyCount || len(f.submitted) != emptyCount {
			t.Fatal(exact, f.submitted, f.calls)
		}
		if !f.tt.Checked(f.v.tr(keyReleaseAssets)()) {
			t.Fatal(exact, f.tt.Texts())
		}
		click(t, f.tt, wantDownload)
		if len(f.submitted) != singleItem || f.submitted[firstIndex].AssetID != sampleID43 || len(f.calls) != emptyCount {
			t.Fatal(exact, f.submitted, f.calls)
		}
	}
}

func TestProjectSessionBatchAdmission(t *testing.T) {
	for _, withdrawn := range []bool{false, true} {
		f := searchSession(t)
		f.stable = fixtureProjectStable
		r := f.seedRelease(t)
		next := r.Assets[firstIndex]
		next.ID = sampleID43
		next.Name = testLinuxX64Zip
		next.URL = strings.ReplaceAll(next.URL, fixtureProjectFile, next.Name)
		r.Assets = append(r.Assets, next)
		f.v.showTestRelease(r)
		f.tt.Frame()
		f.click(t, keyMultiSelect)
		for _, key := range []string{keyReleaseWindows, keyReleaseLinux} {
			f.click(t, key)
			f.click(t, keySelectVisible)
		}
		clear(f.calls)
		post := f.v.post
		var queued []func()
		f.v.post = func(fn func()) { queued = append(queued, fn) }
		f.click(t, keyDownloadSelected)
		f.click(t, keyDownloadSelected)
		f.v.post = post
		if len(queued) != singleItem {
			t.Fatal(len(queued))
		}
		want := wantCount2
		if withdrawn {
			want = emptyCount
			if err := f.v.app.GitHub.WithdrawRelease(t.Context(), r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
				t.Fatal(err)
			}
		}
		queued[firstIndex]()
		f.tt.Frame()
		if len(f.submitted) != want || len(f.calls) != emptyCount {
			t.Fatal(withdrawn, f.submitted, f.calls)
		}
	}
}

func TestProjectSessionUnavailableOnSave(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden, http.StatusOK, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		f := searchSession(t)
		r := f.seedRelease(t)
		f.versions()
		git := f.v.app.GitHub
		prev := git.HTTP
		git.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == fixtureProjectParent {
				f.calls[req.URL.Path]++
				return projectResponse(status, privateProjectParent), nil
			}
			return prev.Do(req)
		})
		clear(f.calls)
		f.click(t, keyMarketSave)
		f.tt.Advance(time.Second)
		f.tt.Frame()
		revoked := status != http.StatusTooManyRequests && status != http.StatusServiceUnavailable
		if (f.v.projects.detail.Peek() == nil) != revoked || (git.CheckRepositoryIdentity(t.Context(), r.Owner, r.Repo, r.RepositoryID) != nil) != revoked || f.calls[fixtureProjectParent] != singleItem {
			t.Fatal(status, f.calls)
		}
	}
}

func TestProjectSessionExactReadmeConflict(t *testing.T) {
	f := searchSession(t)
	r := f.seedRelease(t)
	r.RepositoryID = unsetID
	f.v.showTestRelease(r)
	f.tt.Frame()
	f.click(t, keyAppDetails)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	f.parent = changedProjectParent
	clear(f.calls)
	f.click(t, keyIntroRefresh)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if f.v.projects.exactOpen.Peek() {
		f.click(t, keyReleaseAssets)
		click(t, f.tt, wantDownload)
		f.tt.Frame()
	}
	if f.v.projects.exactOpen.Peek() || len(f.submitted) != emptyCount || f.calls[fixtureProjectParent] != singleItem || f.v.app.GitHub.CheckRepositoryIdentity(t.Context(), r.Owner, r.Repo, sampleID42) == nil {
		t.Fatal(f.submitted, f.calls)
	}
}

func TestProjectSessionLateSave(t *testing.T) {
	f := searchSession(t)
	r := f.seedRelease(t)
	f.versions()
	git := f.v.app.GitHub
	prev := git.HTTP
	git.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fixtureProjectParent {
			git.HTTP = prev
			if e := git.RejectRepositoryIdentity(t.Context(), r.Owner, r.Repo, r.RepositoryID); e != nil {
				t.Fatal(e)
			}
			if _, e := git.ReadmeParent(t.Context(), fixtureProjectPath, r.RepositoryID); e != nil {
				t.Fatal(e)
			}
		}
		return prev.Do(req)
	})
	clear(f.calls)
	f.click(t, keyMarketSave)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if err := git.CheckRepositoryIdentity(t.Context(), r.Owner, r.Repo, r.RepositoryID); err != nil || f.calls[fixtureProjectParent] != wantCount2 {
		t.Fatal(err, f.calls)
	}
}

func TestProjectSessionReopenDuringPublish(t *testing.T) {
	f := searchSession(t)
	v := f.v
	run := v.background
	var publish func()
	v.background = func(fn func()) {
		if v.projects.committed != nil && publish == nil {
			publish = fn
			return
		}
		run(fn)
	}
	f.versions()
	f.click(t, keyDismiss)
	v.background = run
	if publish == nil {
		t.Fatal(f.calls)
	}
	done := make(chan struct{})
	time.AfterFunc(delayedPublish, func() { publish(); close(done) })
	f.versions()
	<-done
	if f.calls[fixtureProjectParent] != singleItem || f.calls[fixtureProjectLatest] != singleItem || v.projects.detail.Peek() == nil {
		t.Fatal(f.calls)
	}
}

func TestProjectSessionAutoTranslationRoundTrip(t *testing.T) {
	f := searchSession(t)
	v := f.v
	pref := v.prefs.Peek()
	pref.AutoTranslateIntro = true
	pref.Translator = network.Google
	v.prefs.Set(pref)
	post := v.post
	var replies []func()
	v.post = func(fn func()) { replies = append(replies, fn) }
	f.open()
	replies[firstIndex]()
	f.tt.Frame()
	v.post = post
	run := v.background
	var queued []func()
	v.background = func(fn func()) { queued = append(queued, fn) }
	replies[secondIndex]()
	f.tt.Frame()
	v.background = run
	if len(queued) != singleItem {
		t.Fatal(len(queued))
	}
	f.click(t, keyReleaseAssets)
	clear(f.calls)
	f.click(t, keyAppDetails)
	queued[firstIndex]()
	f.tt.Frame()
	if f.translation.calls != singleItem || len(f.calls) != emptyCount || !f.tt.HasText(introTranslated) {
		t.Fatal(f.translation.calls, f.calls)
	}
}
