package downloader

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	badGenerationSnapshot = `{"ID":"broken","Generation":"invalid"}`
	brokenSnapshotID      = "broken"
	mismatchedSnapshotKey = "alias"
	legacyDriver          = "sqlite"
	sqlOldDownloads       = `CREATE TABLE tasks(id TEXT PRIMARY KEY,payload BLOB NOT NULL);
	INSERT INTO tasks VALUES(?,?),(NULL,?),(CAST(? AS BLOB),?),(NULL,?)`
	sqlCountSavedDownloads = "SELECT count(*) FROM tasks"
)

func TestLegacyCheckpointResumeWithConflictingKeys(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerRange) != testBytes4 || r.Header.Get(headerIfRange) != quotedV1 {
			t.Errorf(msgBadResumeHeaders, r.Header)
		}
		w.Header().Set(headerETag, quotedV1)
		w.Header().Set(headerContentRange, testBytes4910)
		w.WriteHeader(http.StatusPartialContent)
		if _, err := fmt.Fprint(w, testAbcdefghij[sampleBytes4:]); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	r := Resource{URL: server.URL, Size: sampleBytes10, SHA256: digest(testAbcdefghij)}
	checkpoint := func(name string) Task {
		task, err := prepareTask(r, filepath.Join(dir, name), true)
		must(err)
		task.Generation = sampleCount3
		task.TempPath = tempPath(task)
		task.Committed = sampleBytes4
		task.PrefixSHA256 = digest(testAbcd)
		task.Validator = quotedV1
		task.State = StatePaused
		must(os.WriteFile(task.TempPath, []byte(testAbcd+testUncommittedGarbage), privateFileMode))
		return task
	}
	normal, repaired := checkpoint(testGood), checkpoint(testOld)
	shadow := normal
	shadow.State = StateCompleted
	data := func(task Task) []byte { b, err := json.Marshal(task); must(err); return b }
	path := filepath.Join(dir, databaseFilename)
	old, err := sql.Open(legacyDriver, path)
	must(err)
	_, err = old.Exec(sqlOldDownloads, normal.ID, data(normal), data(repaired), normal.ID, data(shadow), badGenerationSnapshot)
	must(err)
	must(old.Close())

	db, err := store.Open(path)
	must(err)
	engine, err := New(ctx, db, server.Client())
	must(err)
	if tasks := engine.StartupTasks(); len(tasks) != sampleCount2 {
		t.Fatal(tasks)
	}
	for _, task := range []Task{normal, repaired} {
		must(engine.RunQueued(ctx, task.ID, nil))
		got, err := os.ReadFile(task.Path)
		must(err)
		if string(got) != testAbcdefghij {
			t.Fatal(msgPrefixTailRecoveryFailed)
		}
	}
	engine.Shutdown()
	must(db.Close())
	db, err = store.Open(path)
	must(err)
	engine, err = New(ctx, db, server.Client())
	must(err)
	if len(engine.StartupTasks()) != emptyCount || len(engine.Tasks()) != sampleCount2 {
		t.Fatal(engine.Tasks())
	}
	engine.Shutdown()
	must(db.Close())
	old, err = sql.Open(legacyDriver, path)
	must(err)
	var count int
	must(old.QueryRow(sqlCountSavedDownloads).Scan(&count))
	must(old.Close())
	if count != sampleCount4 {
		t.Fatal(count)
	}
}

func TestRestoreIsolatesInvalidAndMismatchedSnapshots(t *testing.T) {
	e, server, _ := fixture(t, nil)
	ctx := t.Context()
	normal := Task{ID: testGood, State: StatePaused, Generation: sampleCount2, Committed: sampleBytes4, ResumeOnStartup: true}
	for _, row := range []struct {
		id      string
		payload any
	}{
		{testGood, normal},
		{brokenSnapshotID, json.RawMessage(badGenerationSnapshot)},
		{mismatchedSnapshotKey, Task{ID: testGood, State: StateCompleted}},
	} {
		if err := e.db.SaveTask(ctx, row.id, row.payload); err != nil {
			t.Fatal(err)
		}
	}
	next, err := New(ctx, e.db, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Shutdown()
	if got := next.StartupTasks(); len(got) != singleItem || got[firstIndex] != normal || len(next.Tasks()) != singleItem {
		t.Fatal(got)
	}
	if rows, err := e.db.Tasks(ctx); err != nil || len(rows) != sampleCount3 {
		t.Fatal(len(rows), err)
	}
}

func TestClearCompletedPreservesConflictingHistory(t *testing.T) {
	e, _, path := fixture(t, nil)
	ctx := t.Context()
	task := Task{ID: testGood, Path: path, State: StateCompleted, Resource: Resource{RepositoryID: sampleID9, ReleaseID: sampleID7, AssetID: sampleID1}}
	if err := e.save(ctx, task); err != nil {
		t.Fatal(err)
	}
	h := store.History{TaskID: task.ID, Path: path, ReleaseID: sampleID7, AssetID: sampleID2}
	if err := e.db.RecordDownload(ctx, testAbcXyz, sampleID9, h); err != nil {
		t.Fatal(err)
	}
	if err := e.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := e.db.Tasks(ctx); err != nil || len(rows) != singleItem || len(e.Tasks()) != singleItem {
		t.Fatal(len(rows), err)
	}
}

func TestSubscriptionMatchesCompletedContent(t *testing.T) {
	r := Resource{RepositoryID: sampleID9, ReleaseID: sampleID7, AssetID: sampleID1, Size: sampleBytes4, SHA256: digest(testGood)}
	for _, final := range []string{emptyString, digest(testData), r.SHA256} {
		task := Task{Resource: r, State: StateCompleted, FinalSHA256: final}
		h := store.History{Size: r.Size, SHA256: r.SHA256, FinalSHA256: final}
		want := final == r.SHA256
		if r.matchesSubscriptionTask(task) != want || r.MatchesHistory(h) != want {
			t.Fatal(final)
		}
	}
}

func TestClearPublishedHistoryKeepsFilesAndUnindexedTasks(t *testing.T) {
	ctx := t.Context()
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, testData); err != nil {
			t.Error(err)
		}
	})
	resource := Resource{URL: s.URL, Owner: testAbc, Repo: testXyz, RepositoryID: sampleID9, Tag: testV2, ReleaseID: sampleID7, Size: sampleBytes4}
	first, err := e.Enqueue(ctx, resource, path)
	if err != nil {
		t.Fatal(err)
	}
	if first.CreatedAt.IsZero() || !first.CompletedAt.IsZero() {
		t.Fatal(first)
	}
	if err = e.Run(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	complete := e.Tasks()[firstIndex]
	if complete.CompletedAt.IsZero() || complete.CompletedAt.Before(first.CreatedAt) || complete.Resource != resource {
		t.Fatal(complete)
	}
	restored, err := New(ctx, e.db, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Shutdown()
	if restored.Tasks()[firstIndex] != complete {
		t.Fatal(restored.Tasks())
	}
	other, err := e.Enqueue(ctx, resource, path+testAnother)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(ctx, other.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err = e.db.RecordDownload(ctx, testAbcXyz, sampleCount9, store.History{TaskID: complete.ID, CompletedAt: complete.CompletedAt, Path: path}); err != nil {
		t.Fatal(err)
	}
	if err = e.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if tasks := e.Tasks(); len(tasks) != singleItem || tasks[firstIndex].ID != other.ID {
		t.Fatal(tasks)
	}
	rows, err := e.db.Tasks(ctx)
	if err != nil || len(rows) != singleItem {
		t.Fatalf(msgTaskRows, len(rows), err)
	}
	entries, err := e.db.Library(ctx)
	if err != nil || len(entries) != singleItem || entries[firstIndex].History[firstIndex].Path != path {
		t.Fatalf(msgHistory, entries, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != testData {
		t.Fatal(msgPublishedFileChanged, err)
	}
}

func TestCompletedCleanupBeforeForgettingTask(t *testing.T) {
	for _, scenario := range []string{sampleClear, sampleRestart, sampleReplaced} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			e, server, path := fixture(t, nil)
			task, err := e.Enqueue(ctx, Resource{URL: server.URL, Size: sampleBytes4}, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(testData), privateFileMode); err != nil {
				t.Fatal(err)
			}
			if scenario == sampleReplaced {
				if err := os.WriteFile(task.TempPath, []byte(testEvil), privateFileMode); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Link(path, task.TempPath); err != nil {
				t.Fatal(err)
			}
			task.State, task.Error, task.FinalSHA256 = StateCompleted, codeTemporaryCleanupFailed, digest(testData)
			if err := e.save(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := e.db.RecordDownload(ctx, testAbcXyz, sampleCount9, store.History{TaskID: task.ID, Path: path}); err != nil {
				t.Fatal(err)
			}
			if scenario == sampleRestart {
				next, err := New(ctx, e.db, server.Client())
				if err != nil {
					t.Fatal(err)
				}
				defer next.Shutdown()
				if got := next.Tasks(); len(got) != singleItem || got[firstIndex].Error != emptyString || got[firstIndex].State != StateCompleted {
					t.Fatal(got)
				}
			} else if scenario == sampleReplaced {
				if err := e.ClearCompleted(ctx); err == nil {
					t.Fatal(msgUnrelatedFileWasAcceptedForCleanup)
				}
				if rows, err := e.db.Tasks(ctx); err != nil || len(rows) != singleItem || len(e.Tasks()) != singleItem {
					t.Fatal(msgCleanupLostItsTask, err)
				}
				if data, err := os.ReadFile(task.TempPath); err != nil || string(data) != testEvil {
					t.Fatal(msgUnrelatedFileChanged, err)
				}
				if err := os.Remove(task.TempPath); err != nil {
					t.Fatal(err)
				}
			}
			if scenario != sampleRestart {
				if err := e.ClearCompleted(ctx); err != nil || len(e.Tasks()) != emptyCount {
					t.Fatal(e.Tasks(), err)
				}
			}
			if _, err := os.Lstat(task.TempPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(msgTemporaryLinkRemains, err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != testData {
				t.Fatal(msgPublishedFileChanged, err)
			}
		})
	}
}

func TestAdmissionLimitRetainsActiveTransfers(t *testing.T) {
	started := make(chan struct{}, sampleCount4)
	release := make(chan struct{})
	unblocked := false
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
			if _, err := fmt.Fprint(w, testData); err != nil {
				t.Error(err)
			}
		case <-r.Context().Done():
		}
	})
	defer func() {
		if !unblocked {
			close(release)
		}
	}()
	var tasks []Task
	for i := firstIndex; i < wantCount4; i++ {
		task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: sampleBytes4}, filepath.Join(filepath.Dir(path), fmt.Sprintf(wantReleaseItems, i)))
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, task)
	}
	done := make(chan error, sampleCount3)
	run := func(i int) {
		go func() { done <- e.Run(t.Context(), tasks[i].ID, nil) }()
		select {
		case <-started:
		case err := <-done:
			t.Fatal(err)
		case <-time.After(testSeconds3 * time.Second):
			t.Fatal(msgStartTimeout)
		}
	}
	e.SetMaxActive(sampleCount2)
	run(sampleCount0)
	run(sampleCount1)
	if err := e.Run(t.Context(), tasks[thirdIndex].ID, nil); !errors.Is(err, ErrCapacity) {
		t.Fatalf(msgCapacity, err)
	}
	e.SetMaxActive(sampleCount3)
	run(sampleCount2)
	e.SetMaxActive(sampleCount2)
	if err := e.Run(t.Context(), tasks[fourthIndex].ID, nil); !errors.Is(err, ErrCapacity) {
		t.Fatalf(msgCapacity, err)
	}
	close(release)
	unblocked = true
	for range sampleCount3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Run(t.Context(), tasks[fourthIndex].ID, nil); err != nil {
		t.Fatal(err)
	}
}

const (
	msgCleanupLostItsTask                 = "cleanup lost its task"
	msgTemporaryLinkRemains               = "temporary link remains"
	msgUnrelatedFileChanged               = "unrelated file changed"
	msgUnrelatedFileWasAcceptedForCleanup = "unrelated file was accepted for cleanup"
	sampleClear                           = "clear"
	sampleReplaced                        = "replaced"
	sampleRestart                         = "restart"
)
