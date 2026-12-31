package ui

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	notesTestLink       = "https://github.com/owner0/Motrix"
	notesTestBody       = "## Changes\n\nDownload the latest version.\n\n[the guide](" + notesTestLink + ")\n\n~~~sh\necho example\n~~~"
	notesTestCode       = "echo example"
	notesLatestPath     = "/releases/latest"
	notesLatestJSON     = `{"id":1,"tag_name":"` + testV1 + `","body":"` + introSampleEnglish + `","published_at":"2026-12-15T11:00:00Z","assets":[]}`
	notesTagLocation    = "https://github.com/" + introSampleRepo + "/releases/tag/" + testV1
	notesLocationHeader = "Location"
)

func TestDetailNotesProse(t *testing.T) {
	doc := notesProse(notesTestBody)
	for _, text := range doc.text {
		if strings.Contains(text, notesTestLink) || strings.Contains(text, notesTestCode) {
			t.Fatal(text)
		}
	}
	out := renderIntroPieces(doc.pieces, readme.Translation{introSampleGuide: introSamplePayload})
	if !strings.Contains(out, notesTestLink) || !strings.Contains(out, notesTestCode) || strings.Contains(out, introSamplePayload) || strings.Contains(out, introSampleGuide) {
		t.Fatal(out)
	}
}

func TestDetailNotesTranslation(t *testing.T) {
	mock := &introMock{}
	tt, v := introFixture(t, introSampleMain, mock)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.RepositoryID = sampleID42
	c.Repo = introSampleRepo
	owner, name, _ := strings.Cut(c.Repo, pathSlash)
	c.Latest = github.Release{Owner: owner, Repo: name, Tag: testV1, Body: notesTestBody, Provider: sourceOfficialAPI, PublishedAt: v.clock.Peek(), FetchedAt: v.clock.Peek(), Cached: true}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)
	if mock.calls != emptyCount || !tt.HasExactText(v.tr(keyIntroMicrosoft)()) || !tt.HasExactText(v.tr(keyNotesLink)()) || !tt.HasText(introSampleEnglish) {
		t.Fatal(mock.calls, tt.Texts())
	}
	menuPreview(t, tt, keyReleaseNotes+hyphen+pageLibrary)
	click(t, tt, v.tr(keyIntroTranslate)())
	tt.Frame()
	if mock.calls != singleItem || !tt.HasText(introTranslated) || !tt.HasText(notesTestCode) {
		t.Fatal(mock.calls, tt.Texts())
	}
	menuPreview(t, tt, keyReleaseNotes+hyphen+keyIntroTranslation)
	click(t, tt, v.tr(keyReleaseAssets)())
	click(t, tt, v.tr(keyReleaseNotes)())
	if !tt.HasText(introTranslated) || mock.calls != singleItem {
		t.Fatal(mock.calls, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroSource)())
	if !tt.HasText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyIntroChineseText)())
	if mock.calls != singleItem || !tt.HasText(introTranslated) {
		t.Fatal(mock.calls, tt.Texts())
	}
	next := sampleCards(singleItem)
	next[firstIndex] = *c
	next[firstIndex].Latest.Tag = testV2
	v.cards.Set(next)
	tt.Frame()
	if tt.HasText(introTranslated) || !tt.HasText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	background := v.background
	var pending func()
	v.background = func(run func()) { pending = run }
	click(t, tt, v.tr(keyIntroTranslate)())
	if pending == nil {
		t.Fatal(tt.Texts())
	}
	// Let the next edition prepare normally without replacing the old
	// translation callback that must observe cancellation.
	v.background = background
	v.cards.Set(cards)
	tt.Frame()
	pending()
	tt.Frame()
	if mock.calls != singleItem || tt.HasText(introTranslated) || !tt.HasText(introSampleEnglish) {
		t.Fatal(mock.calls, tt.Texts())
	}
}

func checkNotesTranslationAfterRefresh(t *testing.T, tt *ui.Tester, v *desktopShell, mock *introMock, want int) {
	t.Helper()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyIntroTranslate)())
	tt.Advance(time.Second)
	if mock.calls != want || tt.HasText(introTranslated) != (want > emptyCount) {
		t.Fatal(mock.calls, want, tt.Texts())
	}
}

func TestRefreshTrackedNotesEnablesTranslation(t *testing.T) {
	mock := &introMock{}
	tt, v := introBeforeOpen(t, introSampleEnglish, mock)
	ctx, a := v.ctx, v.app
	owner, name, _ := strings.Cut(introSampleRepo, pathSlash)
	id, err := a.Library.AddVerified(ctx, github.Query{Owner: owner, Repo: name}, unsetID, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	r := github.Release{ID: sampleID1, Owner: owner, Repo: name, Tag: testV1, Body: introSampleEnglish,
		FetchedAt: time.Now().Add(-testHours3 * time.Hour), Provider: sourceOfficialAPI}
	if err := a.GitHub.SaveRepositoryRelease(ctx, sampleID42, r, emptyString, false); err != nil {
		t.Fatal(err)
	}
	publish := func() {
		cards, err := a.Library.Cards(ctx, a.Preferences().Library)
		if err != nil || len(cards) != singleItem {
			t.Fatal(err, cards)
		}
		v.cards.Set(cards)
		tt.Frame()
	}
	publish()
	v.inspecting.Set(appInspection{id: id, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	parent := a.GitHub.HTTP
	reads := emptyCount
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, notesLatestPath) {
			return parent.Do(req)
		}
		if req.Method == http.MethodHead {
			res := projectResponse(http.StatusFound, emptyString)
			res.Header.Set(notesLocationHeader, notesTagLocation)
			return res, nil
		}
		reads++
		return projectResponse(http.StatusOK, notesLatestJSON), nil
	})
	click(t, tt, v.tr(keyRefreshPage)())
	publish()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyIntroTranslate)())
	tt.Advance(time.Second)
	if reads != singleItem || mock.calls != singleItem || !tt.HasText(introTranslated) {
		t.Fatal(reads, mock.calls, tt.Texts())
	}
}

func TestAutoTranslateVisibleNotes(t *testing.T) {
	mock := &introMock{}
	tt, v := introFixture(t, introSampleEnglish, mock)
	p := v.prefs.Peek()
	p.AutoTranslateNotes = true
	v.prefs.Set(p)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.RepositoryID = sampleID42
	c.Repo = introSampleRepo
	owner, name, _ := strings.Cut(c.Repo, pathSlash)
	c.Latest = github.Release{Owner: owner, Repo: name, Tag: testV1, Body: notesTestBody, FetchedAt: time.Now()}
	v.cards.Set(cards)
	tt.Frame()
	if mock.calls != emptyCount {
		t.Fatal(mock.calls)
	}
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)
	if mock.calls != singleItem || !tt.HasText(introTranslated) || !tt.HasText(notesTestCode) {
		t.Fatal(mock.calls, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroMicrosoft)())
	click(t, tt, v.tr(keyIntroGoogle)())
	click(t, tt, v.tr(keyReleaseAssets)())
	next := sampleCards(singleItem)
	next[firstIndex] = *c
	next[firstIndex].Latest.Tag = testV2
	next[firstIndex].Latest.Body = introSampleGuide
	v.cards.Set(next)
	tt.Frame()
	if mock.calls != singleItem {
		t.Fatal(mock.calls)
	}
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)
	if mock.calls != singleItem+singleItem || mock.engine != network.Google || !tt.HasText(introTranslated) {
		t.Fatal(mock.calls, tt.Texts())
	}
}

func TestNotesFallbackCancelsQueuedTranslation(t *testing.T) {
	mock := &introMock{}
	tt, v := introFixture(t, introSampleEnglish, mock)
	cards := sampleCards(singleItem)
	card := &cards[firstIndex]
	card.RepositoryID, card.Repo = sampleID42, introSampleRepo
	owner, name, _ := strings.Cut(card.Repo, pathSlash)
	card.Latest = github.Release{Owner: owner, Repo: name, Tag: testV1, Body: notesTestBody, FetchedAt: time.Now()}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)

	var pending func()
	background := v.background
	v.background = func(fn func()) { pending = fn }
	click(t, tt, v.tr(keyIntroTranslate)())
	v.background = background
	if pending == nil {
		t.Fatal(tt.Texts())
	}
	retained := *card
	retained.Latest.Fallback = true
	v.cards.Set([]library.Card{retained})
	tt.Frame()
	pending()
	tt.Advance(time.Second)
	if mock.calls != emptyCount || !tt.HasText(introSampleEnglish) || !tt.HasExactText(v.tr(keyIntroTranslate)()) {
		t.Fatal(mock.calls, tt.Texts())
	}
}

func TestStaleSearchNotesStayLocal(t *testing.T) {
	mock := &introMock{}
	tt, v := introBeforeOpen(t, introSampleEnglish, mock)
	p := v.prefs.Peek()
	p.AutoTranslateNotes = true
	v.prefs.Set(p)
	v.cards.Set(nil)
	v.page.Set(pageRelease)
	v.query = func(input string) {
		owner, name, _ := strings.Cut(input, pathSlash)
		v.acceptQuery(v.input.Peek(), input, github.Release{Owner: owner, Repo: name, Tag: testV1, Body: notesTestBody, Provider: sourceOfficialAPI, Cached: true, FetchedAt: time.Now().Add(-github.ReleaseCacheTTL)})
	}
	v.queryRelease(introSampleRepo)
	tt.Frame()
	tt.Frame()
	click(t, tt, v.tr(keyProjectView)())
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)
	if mock.calls != emptyCount || !tt.HasText(introSampleEnglish) {
		t.Fatal(mock.calls, tt.Texts())
	}
}

func TestSearchReleaseNotesTranslation(t *testing.T) {
	mock := &introMock{}
	tt, v := introBeforeOpen(t, introSampleEnglish, mock)
	v.cards.Set(nil)
	v.page.Set(pageRelease)
	v.query = func(input string) {
		owner, name, _ := strings.Cut(input, pathSlash)
		v.acceptQuery(v.input.Peek(), input, github.Release{
			Owner: owner, Repo: name, Tag: testV1, Body: notesTestBody, Provider: sourceOfficialAPI, FetchedAt: time.Now(),
		})
	}
	v.queryRelease(introSampleRepo)
	tt.Frame()
	tt.Frame()
	click(t, tt, v.tr(keyProjectView)())
	click(t, tt, v.tr(keyReleaseNotes)())
	if mock.calls != emptyCount || !tt.HasText(introSampleEnglish) {
		t.Fatal(mock.calls, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroTranslate)())
	if mock.calls != singleItem || !tt.HasText(introTranslated) || !tt.HasText(notesTestCode) {
		t.Fatal(mock.calls, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroSource)())
	if !tt.HasText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
}

func TestDetailNotesWithoutTranslatableProse(t *testing.T) {
	const codeOnly = "~~~go\nfunc main() {}\n~~~"
	for _, body := range []string{introSampleChinese, codeOnly, notesTestLink} {
		mock := &introMock{}
		tt, v := introFixture(t, introSampleMain, mock)
		cards := sampleCards(singleItem)
		c := &cards[firstIndex]
		c.RepositoryID = sampleID42
		c.Repo = introSampleRepo
		c.Latest = github.Release{Tag: testV1, Body: body, Provider: sourceOfficialAPI}
		v.cards.Set(cards)
		tt.Frame()
		click(t, tt, v.tr(keyReleaseNotes)())
		tt.Advance(time.Second)
		tt.Frame()
		if tt.HasExactText(v.tr(keyIntroTranslate)()) || tt.HasExactText(v.tr(keyIntroMicrosoft)()) || mock.calls != emptyCount {
			t.Fatal(body, mock.calls, tt.Texts())
		}
	}
}
