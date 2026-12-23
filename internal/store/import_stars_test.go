package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestStarImportKeepsUnconfirmedHistorySeparate(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), sampleAppDb))
	requireOK(t, db.RecordDownload(ctx, sampleOwnerRepo, unsetID, History{TaskID: testOld, CompletedAt: time.Now()}))
	old := entries(t, db, singleItem)[firstIndex]
	requireOK(t, db.SetPinned(ctx, old.ID, true))
	cat, err := db.SaveCategory(ctx, Category{Name: sampleKeep})
	requireOK(t, err)
	items := []StarEntry{{ID: sampleID42, Repo: sampleOwnerRepo, Metadata: sampleAdded, Fetched: time.Now()}}
	result, err := db.ImportBatch(ctx, items, cat.ID, func() bool { return true })
	requireOK(t, err)
	if result.Added != singleItem || result.Skipped != emptyCount {
		t.Fatal(result)
	}
	rows := entries(t, db, wantCount2)
	prior, added := rows[firstIndex], rows[secondIndex]
	if prior.ID != old.ID || prior.RepositoryID != unsetID || !prior.Pinned || prior.CategoryID != unsetID ||
		len(prior.History) != singleItem || prior.History[firstIndex].TaskID != testOld ||
		added.RepositoryID != sampleID42 || added.CategoryID != cat.ID || added.Pinned || len(added.History) != emptyCount {
		t.Fatal(rows)
	}
}

func TestStarBatchAtomicIdentity(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), sampleAppDb))
	cat, e := db.SaveCategory(ctx, Category{Name: sampleKeep})
	requireOK(t, e)
	id, e := db.AddRepository(ctx, sampleOwnerRepo, sampleCount1, cat.ID, sampleExisting)
	requireOK(t, e)
	requireOK(t, db.SetPinned(ctx, id, true))
	requireOK(t, db.SetTracking(ctx, id, false))
	now := time.Now()
	ok := func() bool { return true }
	items := []StarEntry{{sampleCount1, sampleRenamedRepo, testNew, now}, {sampleCount2, sampleOwnerRepo, sampleConflict, now}, {sampleCount3, sampleOwnerPublic, sampleAdded, now}}
	r, e := db.ImportBatch(ctx, items, sampleCount0, ok)
	requireOK(t, e)
	if r.Added != wantCount1 || r.Skipped != wantCount1 || r.Conflicts != wantCount1 {
		t.Fatal(r)
	}
	first := entries(t, db, sampleCount2)[firstIndex]
	var meta string
	requireOK(t, db.Get(ctx, RepositoryMetadataKey(id), &meta))
	if !first.Pinned || first.Tracking || first.CategoryID != cat.ID || meta != sampleExisting {
		t.Fatal(msgOverwroteUserState)
	}
	bad := []StarEntry{{sampleCount4, sampleAY, sampleGood, now}, {sampleCount5, sampleAZ, func() {}, now}}
	if _, e = db.ImportBatch(ctx, bad, sampleCount0, ok); e == nil {
		t.Fatal(msgBatchDidNotFail)
	}
	entries(t, db, sampleCount2)
	if _, e = db.ImportBatch(ctx, bad[:sampleCount1], sampleCount0, func() bool { return false }); !errors.Is(e, context.Canceled) {
		t.Fatal(msgLateCommit)
	}
	entries(t, db, sampleCount2)
}

const (
	msgBatchDidNotFail    = "batch did not fail"
	msgLateCommit         = "late commit"
	msgOverwroteUserState = "overwrote user state"
	sampleAY              = "a/y"
	sampleAZ              = "a/z"
	sampleAdded           = "added"
	sampleAppDb           = "app.db"
	sampleConflict        = "conflict"
	sampleExisting        = "existing"
	sampleGood            = "good"
	sampleKeep            = "keep"
	sampleOwnerPublic     = "owner/public"
	sampleOwnerRepo       = "owner/repo"
	sampleRenamedRepo     = "renamed/repo"
)
