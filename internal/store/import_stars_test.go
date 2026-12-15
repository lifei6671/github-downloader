package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestStarBatchAtomicIdentity(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), "app.db"))
	cat, e := db.SaveCategory(ctx, Category{Name: "keep"})
	requireOK(t, e)
	id, e := db.AddRepository(ctx, "owner/repo", 1, cat.ID, "existing")
	requireOK(t, e)
	requireOK(t, db.SetPinned(ctx, id, true))
	requireOK(t, db.SetTracking(ctx, id, false))
	now := time.Now()
	ok := func() bool { return true }
	items := []StarEntry{{1, "renamed/repo", "new", now}, {2, "owner/repo", "conflict", now}, {3, "owner/public", "added", now}}
	r, e := db.ImportBatch(ctx, items, 0, ok)
	requireOK(t, e)
	if r.Added != 1 || r.Skipped != 1 || r.Conflicts != 1 {
		t.Fatal(r)
	}
	first := entries(t, db, 2)[0]
	var meta string
	requireOK(t, db.Get(ctx, RepositoryMetadataKey(id), &meta))
	if !first.Pinned || first.Tracking || first.CategoryID != cat.ID || meta != "existing" {
		t.Fatal("overwrote user state")
	}
	bad := []StarEntry{{4, "a/y", "good", now}, {5, "a/z", func() {}, now}}
	if _, e = db.ImportBatch(ctx, bad, 0, ok); e == nil {
		t.Fatal("batch did not fail")
	}
	entries(t, db, 2)
	if _, e = db.ImportBatch(ctx, bad[:1], 0, func() bool { return false }); !errors.Is(e, context.Canceled) {
		t.Fatal("late commit")
	}
	entries(t, db, 2)
}
