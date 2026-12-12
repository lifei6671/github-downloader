package downloader

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

func TestClearPublishedHistoryKeepsFilesAndUnindexedTasks(t *testing.T) {
	ctx := t.Context()
	e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if _, err := fmt.Fprint(w, testData); err != nil {
			t.Error(err)
		}
	})
	resource := Resource{URL: s.URL, Owner: testAbc, Repo: testXyz, RepositoryID: 9, Tag: testV2, ReleaseID: 7, Size: 4}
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
	complete := e.Tasks()[0]
	if complete.CompletedAt.IsZero() || complete.CompletedAt.Before(first.CreatedAt) || complete.Resource != resource {
		t.Fatal(complete)
	}
	restored, err := New(ctx, e.db, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Shutdown()
	if restored.Tasks()[0] != complete {
		t.Fatal(restored.Tasks())
	}
	other, err := e.Enqueue(ctx, resource, path+testAnother)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(ctx, other.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err = e.db.RecordDownload(ctx, testAbcXyz, 9, store.History{TaskID: complete.ID, CompletedAt: complete.CompletedAt, Path: path}); err != nil {
		t.Fatal(err)
	}
	if err = e.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if tasks := e.Tasks(); len(tasks) != 1 || tasks[0].ID != other.ID {
		t.Fatal(tasks)
	}
	rows, err := e.db.Tasks(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf(msgTaskRows, len(rows), err)
	}
	entries, err := e.db.Library(ctx)
	if err != nil || len(entries) != 1 || entries[0].History[0].Path != path {
		t.Fatalf(msgHistory, entries, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != testData {
		t.Fatal(msgPublishedFileChanged, err)
	}
}

func TestCompletedCleanupBeforeForgettingTask(t *testing.T) {
	for _, scenario := range []string{"clear", "restart", "replaced"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			e, server, path := fixture(t, nil)
			task, err := e.Enqueue(ctx, Resource{URL: server.URL, Size: 4}, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(testData), 0600); err != nil {
				t.Fatal(err)
			}
			if scenario == "replaced" {
				if err := os.WriteFile(task.TempPath, []byte(testEvil), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Link(path, task.TempPath); err != nil {
				t.Fatal(err)
			}
			task.State, task.Error, task.FinalSHA256 = StateCompleted, codeTemporaryCleanupFailed, digest(testData)
			if err := e.save(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := e.db.RecordDownload(ctx, testAbcXyz, 9, store.History{TaskID: task.ID, Path: path}); err != nil {
				t.Fatal(err)
			}
			if scenario == "restart" {
				next, err := New(ctx, e.db, server.Client())
				if err != nil {
					t.Fatal(err)
				}
				defer next.Shutdown()
				if got := next.Tasks(); len(got) != 1 || got[0].Error != emptyString || got[0].State != StateCompleted {
					t.Fatal(got)
				}
			} else if scenario == "replaced" {
				if err := e.ClearCompleted(ctx); err == nil {
					t.Fatal("unrelated file was accepted for cleanup")
				}
				if rows, err := e.db.Tasks(ctx); err != nil || len(rows) != 1 || len(e.Tasks()) != 1 {
					t.Fatal("cleanup lost its task", err)
				}
				if data, err := os.ReadFile(task.TempPath); err != nil || string(data) != testEvil {
					t.Fatal("unrelated file changed", err)
				}
				if err := os.Remove(task.TempPath); err != nil {
					t.Fatal(err)
				}
			}
			if scenario != "restart" {
				if err := e.ClearCompleted(ctx); err != nil || len(e.Tasks()) != 0 {
					t.Fatal(e.Tasks(), err)
				}
			}
			if _, err := os.Lstat(task.TempPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("temporary link remains", err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != testData {
				t.Fatal(msgPublishedFileChanged, err)
			}
		})
	}
}

func TestAdmissionLimitRetainsActiveTransfers(t *testing.T) {
	started := make(chan struct{}, 4)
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
	for i := 0; i < 4; i++ {
		task, err := e.Enqueue(t.Context(), Resource{URL: s.URL, Size: 4}, filepath.Join(filepath.Dir(path), fmt.Sprintf(wantReleaseItems, i)))
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, task)
	}
	done := make(chan error, 3)
	run := func(i int) {
		go func() { done <- e.Run(t.Context(), tasks[i].ID, nil) }()
		select {
		case <-started:
		case err := <-done:
			t.Fatal(err)
		case <-time.After(3 * time.Second):
			t.Fatal(msgStartTimeout)
		}
	}
	e.SetMaxActive(2)
	run(0)
	run(1)
	if err := e.Run(t.Context(), tasks[2].ID, nil); !errors.Is(err, ErrCapacity) {
		t.Fatalf(msgCapacity, err)
	}
	e.SetMaxActive(3)
	run(2)
	e.SetMaxActive(2)
	if err := e.Run(t.Context(), tasks[3].ID, nil); !errors.Is(err, ErrCapacity) {
		t.Fatalf(msgCapacity, err)
	}
	close(release)
	unblocked = true
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Run(t.Context(), tasks[3].ID, nil); err != nil {
		t.Fatal(err)
	}
}
