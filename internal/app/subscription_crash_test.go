package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/store"
)

// No in-process cleanup is allowed at the crash boundary. Only the child
// test process and its dedicated temporary library are involved.
func TestSubscriptionCrashRecovery(t *testing.T) {
	if root := os.Getenv(sampleGHDTESTCHILDSUBSCRIPTION); root != emptyString {
		phase := os.Getenv(sampleGHDTESTCHILDPHASE)
		a, e := Open(t.Context(), root, true)
		if e != nil {
			t.Fatal(e)
		}
		var f subscriptionFixture
		input, err := os.ReadFile(filepath.Join(root, sampleSampleJson))
		if err != nil {
			t.Fatal(err)
		}
		var sample struct {
			Now   time.Time
			Names []string
			ID    int64
		}
		if err = json.Unmarshal(input, &sample); err != nil {
			t.Fatal(err)
		}
		f = subscriptionFixture{a: a, ctx: t.Context(), dir: root, now: sample.Now, entries: sample.Names, repoID: sampleID42, version: sampleRevision3, latest: sampleRevision3, s: Subscription{EntryID: sample.ID}}
		a.GitHub.HTTP = &f
		a.Downloads, err = downloader.New(f.ctx, a.Store, &f)
		if err != nil {
			t.Fatal(err)
		}
		switch phase {
		case sampleBefore:
		case sampleTransaction:
			if e := a.Store.RecordCandidate(f.ctx, store.Authorization{RepositoryID: sampleID42, ReleaseID: sampleID3, AssetID: sampleID301, Kind: sampleRecurring, Job: recurringID(sampleID42), Revision: sampleRevision1, RuleRevision: sampleRevision1, Resource: []byte(sampleEmptyObject), Tag: guardTag, State: store.AuthorizationEligible, Fingerprint: sampleIncomplete}); e != nil {
				t.Fatal(e)
			}
			db, e := sql.Open(sampleSqlite, filepath.Join(root, databaseFilename))
			if e != nil {
				t.Fatal(e)
			}
			tx, e := db.BeginTx(t.Context(), nil)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = tx.Exec(sqlTestINSERTINTOTasksVALUESIncomplete); e != nil {
				t.Fatal(e)
			}
			change, e := tx.Exec(sqlTestUPDATESubscriptionAssetsSETTask)
			if e != nil {
				t.Fatal(e)
			}
			if n, e := change.RowsAffected(); e != nil || n != wantCount1 {
				t.Fatal(n, e)
			}
		case sampleQueued, samplePublished:
			result := f.check(t, true, sample.Now)
			if len(result.Tasks) != wantCount3 {
				t.Fatal(result)
			}
			if phase == samplePublished {
				if err = a.Downloads.PrepareQueued(f.ctx, result.Tasks[firstIndex], nil)(); err != nil {
					t.Fatal(err)
				}
			}
		default:
			t.Fatal(phase)
		}
		if err = os.WriteFile(filepath.Join(root, sampleReady), []byte(phase), privateFileMode); err != nil {
			t.Fatal(err)
		}
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if err = self.Kill(); err != nil {
			t.Fatal(err)
		}
		// Darwin can return from Kill before SIGKILL is delivered. Do not race
		// the signal by returning a successful test process to the parent.
		time.Sleep(time.Second)
		t.Fatal(msgCrashSignalNotDelivered)
	}
	for _, phase := range []string{sampleBefore, sampleTransaction, sampleQueued, samplePublished} {
		t.Run(phase, func(t *testing.T) {
			f := subscriptionSetup(t, ModeLatest, StartFuture)
			data, err := json.Marshal(struct {
				Now   time.Time
				Names []string
				ID    int64
			}{f.now, f.entries, f.s.EntryID})
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(f.dir, sampleSampleJson), data, privateFileMode); err != nil {
				t.Fatal(err)
			}
			if err = f.a.Close(); err != nil {
				t.Fatal(err)
			}
			f.a = nil
			ctx, stop := context.WithTimeout(t.Context(), testSeconds25*time.Second)
			defer stop()
			cmd := exec.CommandContext(ctx, os.Args[firstIndex], sampleTestRunTestSubscriptionCrashRecovery)
			cmd.Env = append(os.Environ(), sampleGHDTESTCHILDSUBSCRIPTIONUpper+f.dir, sampleGHDTESTCHILDPHASEUpper+phase)
			out, killErr := cmd.CombinedOutput()
			marker, e := os.ReadFile(filepath.Join(f.dir, sampleReady))
			if killErr == nil || e != nil || string(marker) != phase || ctx.Err() != nil || len(out) != emptyCount {
				t.Fatal(e, killErr, string(out))
			}
			f.a, err = Open(f.ctx, f.dir, true)
			if err != nil {
				t.Fatal(err)
			}
			f.a.GitHub.HTTP = f
			f.a.Downloads, err = downloader.New(f.ctx, f.a.Store, f)
			if err != nil {
				t.Fatal(err)
			}
			recovered := f.a.Downloads.StartupTasks()
			fresh := f.check(t, true, f.now)
			if len(f.a.Downloads.Tasks()) != wantCount3 {
				t.Fatal(f.a.Downloads.Tasks())
			}
			ids := fresh.Tasks
			for _, task := range recovered {
				ids = append(ids, task.ID)
			}
			want := sampleCount3
			if phase == samplePublished {
				want = sampleCount2
			}
			if len(ids) != want {
				t.Fatal(msgUnexpectedStartupAndFreshTasks, ids)
			}
			for _, id := range ids {
				if err = f.a.Downloads.PrepareQueued(f.ctx, id, nil)(); err != nil {
					t.Fatal(err)
				}
				if err = f.a.FinishDownload(f.ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := f.a.Store.Library(f.ctx)
			if err != nil || len(rows) != singleItem || len(rows[firstIndex].History) != wantCount3 {
				t.Fatal(rows, err)
			}
			if got := f.check(t, true, f.now); len(got.Tasks) != emptyCount {
				t.Fatal(got)
			}
		})
	}
}

const (
	msgCrashSignalNotDelivered                 = "crash signal not delivered"
	msgUnexpectedStartupAndFreshTasks          = "unexpected startup and fresh tasks"
	sampleBefore                               = "before"
	sampleGHDTESTCHILDPHASE                    = "GHD_TEST_CHILD_PHASE"
	sampleGHDTESTCHILDPHASEUpper               = "GHD_TEST_CHILD_PHASE="
	sampleGHDTESTCHILDSUBSCRIPTION             = "GHD_TEST_CHILD_SUBSCRIPTION"
	sampleGHDTESTCHILDSUBSCRIPTIONUpper        = "GHD_TEST_CHILD_SUBSCRIPTION="
	sampleIncomplete                           = "incomplete"
	samplePublished                            = "published"
	sampleQueued                               = "queued"
	sampleReady                                = "ready"
	sampleRevision1                            = 1
	sampleRevision3                            = 3
	sampleSampleJson                           = "sample.json"
	sampleSqlite                               = "sqlite"
	sampleTestRunTestSubscriptionCrashRecovery = "-test.run=^TestSubscriptionCrashRecovery$"
	sampleTransaction                          = "transaction"
	sqlTestINSERTINTOTasksVALUESIncomplete     = "INSERT INTO tasks VALUES ('incomplete','broken')"
	sqlTestUPDATESubscriptionAssetsSETTask     = "UPDATE subscription_assets SET task_id='incomplete'"
)
