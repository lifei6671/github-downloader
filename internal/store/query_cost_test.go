package store_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

type workflow string

const (
	firstEntry               = 0
	smallLibrary             = 30
	mediumLibrary            = 100
	largeLibrary             = 300
	historyPerEntry          = 20
	firstRepo                = 1
	noID                     = 0
	noQueries                = 0
	oneRead                  = 1
	batchBudget              = 10
	demoOwner                = "demo"
	demoRepo                 = "r%d"
	demoTask                 = "%d-1"
	demoURL                  = "https://github.com/demo/r%d/releases/download/v1/file.zip"
	missingTag               = "v21"
	nextRelease              = historyPerEntry + firstRepo
	checkHours               = 12
	loadCards       workflow = "Cards"
	checkLibrary    workflow = "Maintenance"
	filterProjects  workflow = "Presence"
	reconcile       workflow = "Reconcile"
	checkTag        workflow = "Tag"
	costLabel                = "%s/%d"
	historyRead              = "h.path"
	stateRead                = "FROM refresh_state"
	seedLibrary              = `WITH RECURSIVE t(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM t WHERE x<?)
    INSERT INTO library_entries(id,repository_id,repo,added_at) SELECT x,x,'demo/r'||x,1 FROM t`
	seedMetadata = `INSERT INTO settings(key,value) SELECT 'repository_metadata/'||id,cast(json_object('id',id,'full_name',repo) as blob) FROM library_entries`
	seedDeferred = `INSERT INTO refresh_state(entry_id,kind,last_success_at,failure_count,last_error) SELECT id,'market_import',?,0,'' FROM library_entries`
	seedHistory  = `WITH RECURSIVE t(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM t WHERE x<?)
    INSERT INTO download_history(task_id,entry_id,path,tag,release_id,asset_id,completed_at,size,source,verified,updated_at,sha256,digest_source,final_sha256)
    SELECT e.id||'-'||x,e.id,'path','v'||x,x,x,x,1,'src',1,'','','','' FROM library_entries e CROSS JOIN t`
)

type costCase struct {
	name workflow
	run  func(testing.TB)
}

func queryCases(t testing.TB, n int, observe func(string)) []costCase {
	s, db := store.QueryFixture(t, observe)
	exec := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(seedLibrary, n)
	exec(seedMetadata)
	exec(seedDeferred, time.Now().UnixNano())
	exec(seedHistory, historyPerEntry)
	c := &github.Client{Store: s}
	a := &app.App{Store: s, GitHub: c, Library: library.New(s, c, nil)}
	rows := make([]github.SearchResult, n)
	tasks := make([]downloader.Task, n)
	for i := range rows {
		id := i + firstRepo
		rows[i] = github.SearchResult{Owner: demoOwner, Repo: fmt.Sprintf(demoRepo, id), ID: int64(id)}
		tasks[i] = downloader.Task{State: downloader.StateCompleted, ID: fmt.Sprintf(demoTask, id), Resource: downloader.Resource{URL: fmt.Sprintf(demoURL, id), RepositoryID: int64(id)}}
	}
	policy := library.Schedule{Auto: true, CheckHours: checkHours}
	return []costCase{
		{loadCards, func(t testing.TB) {
			cards, err := a.Library.Cards(t.Context(), policy)
			if err != nil || len(cards) != n || len(cards[firstEntry].History) != historyPerEntry || cards[firstEntry].Metadata.ID != firstRepo {
				t.Fatal(len(cards), err)
			}
		}},
		{checkLibrary, func(t testing.TB) {
			if err := a.Library.Check(t.Context(), policy, false, noID, nil); err != nil {
				t.Fatal(err)
			}
		}},
		{filterProjects, func(t testing.TB) {
			if facts := a.CachedProjectReleases(t.Context(), auth.Snapshot{}, rows); len(facts) != n {
				t.Fatal(len(facts))
			}
		}},
		{reconcile, func(t testing.TB) {
			if err := a.Library.Reconcile(t.Context(), tasks); err != nil {
				t.Fatal(err)
			}
		}},
		{checkTag, func(t testing.TB) {
			if found, err := s.HasOtherReleaseTag(t.Context(), firstRepo, nextRelease, missingTag); err != nil || found {
				t.Fatal(found, err)
			}
		}},
	}
}
func TestBoundedLibraryReads(t *testing.T) {
	var reads, states, histories int
	cases := queryCases(t, largeLibrary, func(q string) {
		reads++
		if strings.Contains(q, stateRead) {
			states++
		}
		if strings.Contains(q, historyRead) {
			histories++
		}
	})
	for _, tc := range cases {
		t.Run(string(tc.name), func(t *testing.T) {
			reads, states, histories = noQueries, noQueries, noQueries
			tc.run(t)
			t.Log(tc.name, reads, states, histories)
			if reads > batchBudget || tc.name == reconcile && reads != oneRead || tc.name == checkLibrary && (states != oneRead || histories != noQueries) {
				t.Error(tc.name, reads, states, histories)
			}
		})
	}
}

const (
	noTag                 = ""
	officialCacheProvider = "official-api"
	mixedTaskID           = "missing"
	pausedTaskID          = "paused"
	existingTaskID        = "indexed"
	expectedHistory       = 2
	cachedTag             = "v1"
)

func TestWarmReleaseReadsAreBatched(t *testing.T) {
	reads := noQueries
	s, db := store.QueryFixture(t, func(string) { reads++ })
	if _, err := db.Exec(seedLibrary, smallLibrary); err != nil {
		t.Fatal(err)
	}
	c := &github.Client{Store: s}
	now := time.Now().UTC().Add(-time.Minute)
	for i := range smallLibrary {
		id := int64(i + firstRepo)
		r := github.Release{Owner: demoOwner, Repo: fmt.Sprintf(demoRepo, id), ID: id, Tag: cachedTag, Provider: officialCacheProvider, FetchedAt: now, PublishedAt: now.Add(-time.Hour)}
		if err := c.SaveRepositoryRelease(t.Context(), id, r, noTag, false); err != nil {
			t.Fatal(err)
		}
	}
	reads = noQueries
	cards, err := library.New(s, c, nil).Cards(t.Context(), library.Schedule{})
	if err != nil || len(cards) != smallLibrary || reads > batchBudget {
		t.Fatal(err, len(cards), reads)
	}
	for _, card := range cards {
		if card.Latest.ID != card.RepositoryID {
			t.Fatal(card.RepositoryID, card.Latest.ID)
		}
	}
}

func TestReconcileFiltersOnlyExistingCompletedTasks(t *testing.T) {
	s, _ := store.QueryFixture(t, nil)
	l := library.New(s, nil, nil)
	ctx := t.Context()
	first := downloader.Task{ID: existingTaskID, State: downloader.StateCompleted, Resource: downloader.Resource{URL: fmt.Sprintf(demoURL, firstRepo), RepositoryID: firstRepo}}
	if err := l.Record(ctx, first); err != nil {
		t.Fatal(err)
	}
	missing, paused := first, first
	missing.ID = mixedTaskID
	paused.ID, paused.State = pausedTaskID, downloader.StatePaused
	if err := l.Reconcile(ctx, []downloader.Task{first, missing, paused, missing}); err != nil {
		t.Fatal(err)
	}
	entries, err := s.Library(ctx)
	if err != nil || len(entries) != oneRead || len(entries[firstEntry].History) != expectedHistory {
		t.Fatal(err, entries)
	}
	for _, h := range entries[firstEntry].History {
		if h.TaskID == pausedTaskID {
			t.Fatal(h)
		}
	}
}

func BenchmarkSQLiteWorkflows(b *testing.B) {
	for _, n := range []int{smallLibrary, mediumLibrary, largeLibrary} {
		for _, tc := range queryCases(b, n, nil) {
			b.Run(fmt.Sprintf(costLabel, tc.name, n), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					tc.run(b)
				}
			})
		}
	}
}

const (
	seedUnbound   = "UPDATE library_entries SET repository_id=0"
	pathOnlyCost  = "Paths/%d/Warm=%t"
	menuFirstPage = 1
	extraEntry    = 1
	readUnit      = "queries/op"
)

func unboundLibrary(t testing.TB, n int, observe func(string), warm bool) *library.Library {
	t.Helper()
	s, db := store.QueryFixture(t, observe)
	if _, err := db.Exec(seedLibrary, n); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(seedUnbound); err != nil {
		t.Fatal(err)
	}
	if warm {
		c := github.Client{Store: s, HTTP: cachedMenuAPI{}}
		for i := range n {
			if _, err := c.MenuReleases(t.Context(), demoOwner, fmt.Sprintf(demoRepo, i+firstRepo), menuFirstPage, github.ReleasesPageSize); err != nil {
				t.Fatal(err)
			}
		}
	}
	return library.New(s, &github.Client{Store: s}, nil)
}

func TestBoundedUnboundPrereleaseReads(t *testing.T) {
	for _, n := range []int{smallLibrary, largeLibrary, largeLibrary + extraEntry} {
		reads := noQueries
		l := unboundLibrary(t, n, func(string) { reads++ }, false)
		for _, mixed := range []bool{false, true} {
			reads = noQueries
			cards, err := l.Cards(t.Context(), library.Schedule{IncludePrereleases: mixed})
			t.Log(n, mixed, reads)
			if err != nil || len(cards) != n || reads > batchBudget {
				t.Error(n, mixed, reads, err)
			}
		}
	}
}

func BenchmarkUnboundPrereleaseCards(b *testing.B) {
	for _, n := range []int{smallLibrary, largeLibrary} {
		for _, warm := range []bool{false, true} {
			b.Run(fmt.Sprintf(pathOnlyCost, n, warm), func(b *testing.B) {
				reads := noQueries
				l := unboundLibrary(b, n, func(string) { reads++ }, warm)
				reads = noQueries
				b.ReportAllocs()
				for b.Loop() {
					cards, err := l.Cards(b.Context(), library.Schedule{IncludePrereleases: true})
					if err != nil || len(cards) != n {
						b.Fatal(len(cards), err)
					}
				}
				b.ReportMetric(float64(reads)/float64(b.N), readUnit)
			})
		}
	}
}

const menuPrerelease = `[{"id":1,"tag_name":"v1","published_at":"2026-12-14T11:00:00Z","prerelease":true}]`

type cachedMenuAPI struct{}

func (cachedMenuAPI) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(menuPrerelease))}, nil
}

func TestWarmUnboundPrereleaseReads(t *testing.T) {
	reads := noQueries
	l := unboundLibrary(t, smallLibrary, func(string) { reads++ }, true)
	reads = noQueries
	cards, err := l.Cards(t.Context(), library.Schedule{IncludePrereleases: true})
	if err != nil || len(cards) != smallLibrary || reads > batchBudget {
		t.Fatal(len(cards), reads, err)
	}
	for _, card := range cards {
		if card.RepositoryID != noID || card.Latest.Tag != cachedTag || !card.Latest.Prerelease {
			t.Fatal(card.RepositoryID, card.Latest)
		}
	}
}
