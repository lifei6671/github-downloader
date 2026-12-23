package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testSearchName             = "clashverge"
	testSearchSplit            = "clash verge"
	testSearchCamel            = "ClashVerge"
	testSearchCamelSplit       = "Clash Verge"
	testSearchHyphen           = "clash-verge"
	testSearchUnder            = "clash_verge"
	testSearchSpace            = "  clash    verge "
	testSearchZip              = "7-zip"
	testSearchPlayer           = "mpv.net"
	testSearchCpp              = "C++"
	testSearchSharp            = "C#"
	testSearchCN               = "截"
	testSearchShort            = "gh"
	testSearchPath             = "cli/cli"
	testSearchBase             = "https://github.com/cli/cli/"
	testSearchIssue            = testSearchBase + "issues/23?filter=closed"
	testSearchTag              = testSearchBase + "releases/tag/some/tag"
	testSearchAsset            = testSearchBase + "releases/download/v2/file.zip"
	testSearchUnknown          = "a/b/unknown"
	testSearchBare             = "github.com/a/b"
	testSearchSigned           = testSearchAsset + "?signature=sample"
	testSearchMail             = "x@example.org"
	testSearchToken            = "ghp_example"
	testSearchFilter           = "foo is:private"
	testSearchBroken           = "foo/"
	testSearchExclude          = "foo -bar"
	testSearchBool             = "a OR b"
	testSearchLine             = "one\ntwo"
	testSearchDir              = "C:\\folder"
	testSearchDots             = "..."
	testSearchOwner            = "team"
	testSearchRepo             = "clash-verge-rev"
	testSearchAmbiguous        = "clashv-erge"
	testSearchProjectID        = 101
	testSearchAltID            = 202
	testSearchCount            = 2
	testSearchWeak             = "team/weak-%d"
	testSearchResult           = `{"total_count":1,"incomplete_results":false,"items":[{"private":false,"id":101,"owner":{"login":"team"},"name":"tool","full_name":"team/tool"}]}`
	testSearchPartial          = `{"total_count":1,"incomplete_results":true,"items":[]}`
	testSearchMarketplace      = "exampleapp"
	testSearchMarketplaceSplit = "example app"
	testSearchPage             = 1
	testSearchOtherPage        = 2
	testSearchWord             = "tool"
	testSearchWait             = 3 * time.Second
	testSearchMaxItems         = 20000
	testSearchLibraryItems     = 10000
	testSearchMarketRepo       = "market-app-%d"
	testSearchBuild            = "Build"
	testSearchMatch            = "Match"
)

func TestProjectSearchClassification(t *testing.T) {
	for _, text := range []string{testSearchPath, testSearchIssue, testSearchTag, testSearchAsset} {
		q, err := github.Parse(text)
		if got := ClassifySearch(text); err != nil || got.Kind != SearchExact || got.Query != q {
			t.Fatal(text, got, err)
		}
	}
	for _, text := range []string{testSearchUnknown, testSearchBare, testSearchSigned, testSearchMail, testSearchToken, testSearchFilter, testSearchBroken, testSearchExclude, testSearchBool, testSearchLine, testSearchDir, testSearchDots} {
		if got := ClassifySearch(text); got.Kind != SearchInvalid || got.Term != emptyString {
			t.Fatal(text, got)
		}
	}
	if got := ClassifySearch(strings.Repeat(testSearchCN, network.SearchTermLimit+indexStep)); got.Issue != SearchTooLong {
		t.Fatal(got)
	}
	for text, want := range map[string]string{testSearchSpace: testSearchSplit, testSearchCamel: testSearchCamelSplit, testSearchUnder: testSearchSplit, testSearchHyphen: testSearchSplit, testSearchZip: testSearchZip, testSearchPlayer: testSearchPlayer, testSearchCpp: testSearchCpp, testSearchSharp: testSearchSharp, testSearchCN: testSearchCN, testSearchShort: testSearchShort} {
		if got := ClassifySearch(text); got.Kind != SearchKeyword || got.Term != want {
			t.Fatal(text, got)
		}
	}
}

func TestProjectSearchLocalSources(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	reader := marketReader(t)
	a.catalog.reader = reader
	term := ClassifySearch(testSearchMarketplace)
	local, err := a.LocalProjects(ctx, nil)
	if err != nil || len(local.rows) != emptyCount || reader.calls.Load() != emptyCount {
		t.Fatal(local, err)
	}
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	before := reader.calls.Load()
	p := view.Items[firstIndex].Package.Repository
	cards := []library.Card{{Entry: store.Entry{ID: singleItem, RepositoryID: p.NumericID(), Repo: p.Owner + slash + p.Name}}}
	local, err = a.LocalProjects(ctx, cards)
	mustCatalog(t, err)
	got := local.Match(term, nil, false)
	if len(got.Items) != singleItem || got.Suggestion != testSearchMarketplaceSplit || !got.Items[firstIndex].Owned || !got.Items[firstIndex].Market || !slices.Equal(got.Items[firstIndex].Platforms, []catalog.Platform{catalog.Windows}) {
		t.Fatal(got)
	}
	prefs := a.Preferences()
	prefs.Recommendations = false
	mustCatalog(t, a.Save(ctx, prefs))
	local, err = a.LocalProjects(ctx, cards)
	mustCatalog(t, err)
	got = local.Match(term, nil, false)
	if len(got.Items) != singleItem || !got.Items[firstIndex].Owned || got.Items[firstIndex].Market || len(got.Items[firstIndex].Platforms) != emptyCount || reader.calls.Load() != before {
		t.Fatal(got, reader.calls.Load(), before)
	}
}

func TestProjectSearchMerge(t *testing.T) {
	a := &App{}
	cards := []library.Card{{Entry: store.Entry{RepositoryID: testSearchProjectID, Repo: testSearchOwner + slash + testSearchRepo}}}
	for i := range github.SearchPageSize + singleItem {
		cards = append(cards, library.Card{Entry: store.Entry{Repo: fmt.Sprintf(testSearchWeak, i), RepositoryID: int64(i + indexStep)}, Metadata: github.Repository{ID: int64(i + indexStep), Description: testSearchName}})
	}
	local, err := a.LocalProjects(t.Context(), cards)
	mustCatalog(t, err)
	term := ClassifySearch(testSearchName)
	pages := []github.SearchPage{{Items: []github.SearchResult{{ID: testSearchAltID, Owner: testSearchOwner, Repo: testSearchName}, {ID: testSearchProjectID, Owner: testSearchOwner, Repo: testSearchRepo}}}}
	pages = append(pages, pages[firstIndex])
	got := local.Match(term, pages, false)
	if got.Suggestion != testSearchSplit || !got.MoreLocal || len(got.Items) != github.SearchPageSize+testSearchCount || got.Items[firstIndex].ID != testSearchAltID || got.Items[firstIndex].Owned || !got.Items[indexStep].Owned {
		t.Fatal(got)
	}
	local.add(Project{SearchResult: github.SearchResult{Repo: testSearchAmbiguous}}, nil)
	got = local.Match(term, pages, true)
	if got.MoreLocal || got.Suggestion != emptyString || len(got.Items) != len(cards)+testSearchCount {
		t.Fatal(got)
	}
}

type testSearchServer struct {
	generation atomic.Uint64
	calls      atomic.Int32
	started    chan struct{}
	release    chan struct{}
}

func (s *testSearchServer) Snapshot() auth.Snapshot {
	return auth.Snapshot{Generation: s.generation.Load()}
}
func (s *testSearchServer) Bind(ctx context.Context, _ uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (s *testSearchServer) Get(context.Context, uint64, string) (*http.Response, error) {
	return nil, auth.ErrChanged
}
func (s *testSearchServer) Do(req *http.Request) (*http.Response, error) {
	calls := s.calls.Add(singleItem)
	if calls == singleItem && s.started != nil {
		close(s.started)
		select {
		case <-s.release:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	body := testSearchResult
	if strings.Contains(req.URL.RawQuery, testSearchName) {
		body = testSearchPartial
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestProjectSearchCache(t *testing.T) {
	s := &testSearchServer{}
	a := &App{GitHub: &github.Client{HTTP: s, Account: s}}
	read := func(term string, page int) github.SearchPage {
		got, err := a.SearchProjects(t.Context(), term, page)
		mustCatalog(t, err)
		return got
	}
	got := read(testSearchWord, testSearchPage)
	got.Items[firstIndex].Repo = emptyString
	read(testSearchWord, testSearchOtherPage)
	got = read(testSearchWord, testSearchPage)
	if got.Items[firstIndex].Repo != testSearchWord || s.calls.Load() != testSearchCount {
		t.Fatal(got, s.calls.Load())
	}
	s.generation.Add(singleItem)
	before := s.calls.Load()
	read(testSearchWord, testSearchPage)
	if s.calls.Load() != before+singleItem {
		t.Fatal(s.calls.Load())
	}
	a.InvalidateProjectSearch(testSearchProjectID)
	if len(a.search.pages) != emptyCount {
		t.Fatal(a.search.pages)
	}
	before = s.calls.Load()
	read(testSearchName, testSearchPage)
	read(testSearchName, testSearchPage)
	if s.calls.Load() != before+testSearchCount || len(a.search.pages) != emptyCount {
		t.Fatal(s.calls.Load())
	}
}

func TestProjectSearchCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testSearchWait)
	defer cancel()
	s := &testSearchServer{started: make(chan struct{}), release: make(chan struct{})}
	a := &App{GitHub: &github.Client{HTTP: s}}
	first, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, singleItem)
	go func() { _, err := a.SearchProjects(first, testSearchWord, testSearchPage); done <- err }()
	select {
	case <-s.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	_, err := a.SearchProjects(ctx, testSearchWord, testSearchPage)
	if firstErr := <-done; !errors.Is(firstErr, context.Canceled) || err != nil || s.calls.Load() != testSearchCount {
		t.Fatal(firstErr, err, s.calls.Load())
	}
}

func TestProjectSearchSingleFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &testSearchServer{started: make(chan struct{}), release: make(chan struct{})}
		a := &App{GitHub: &github.Client{HTTP: s}}
		first, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, testSearchCount)
		run := func(ctx context.Context) {
			_, err := a.SearchProjects(ctx, testSearchWord, testSearchPage)
			done <- err
		}
		go run(first)
		<-s.started
		go run(t.Context())
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		close(s.release)
		mustCatalog(t, <-done)
		if s.calls.Load() != singleItem {
			t.Fatal(s.calls.Load())
		}
		time.Sleep(searchResultLifetime)
		run(t.Context())
		mustCatalog(t, <-done)
		if s.calls.Load() != testSearchCount {
			t.Fatal(s.calls.Load())
		}
		a.ClearProjectSearch()
		if len(a.search.pages) != emptyCount || len(a.search.pending) != emptyCount {
			t.Fatal(a.search.pages)
		}
	})
}

func BenchmarkProjectSearchLocal(b *testing.B) {
	cards := make([]library.Card, testSearchLibraryItems)
	for i := range cards {
		cards[i].Entry = store.Entry{Repo: fmt.Sprintf(testSearchWeak, i), RepositoryID: int64(i + indexStep)}
	}
	market := make([]Project, testSearchMaxItems-testSearchLibraryItems)
	for i := range market {
		market[i] = Project{SearchResult: github.SearchResult{
			ID: int64(len(cards) + i + indexStep), Owner: testSearchOwner, Repo: fmt.Sprintf(testSearchMarketRepo, i),
		}, Name: testSearchMarketplaceSplit, Market: true}
	}
	a := &App{}
	build := func() LocalProjects {
		local, err := a.LocalProjects(b.Context(), cards)
		if err != nil {
			b.Fatal(err)
		}
		local.rows = slices.Grow(local.rows, len(market))
		for _, item := range market {
			local.add(item, nil)
		}
		return local
	}
	b.Run(testSearchBuild, func(b *testing.B) {
		for b.Loop() {
			build()
		}
	})
	local := build()
	b.Run(testSearchMatch, func(b *testing.B) {
		term := ClassifySearch(testSearchMarketplace)
		for b.Loop() {
			local.Match(term, nil, false)
		}
	})
}
