package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestCategoriesMigrateAndPersist(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	old, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	_, err = old.Exec(migrations[firstIndex] + migrations[secondIndex] + migrations[thirdIndex] + sampleCategoriesMigrateAndPersistINSERTINTOLibrary)
	requireOK(t, err)
	requireOK(t, old.Close())

	db, err := Open(path)
	requireOK(t, err)
	if e := entries(t, db, sampleCount1)[firstIndex]; e.CategoryID != unsetID || !e.Pinned || e.Tracking {
		t.Fatal(e)
	}
	a, err := db.SaveCategory(ctx, Category{Name: sampleOne})
	requireOK(t, err)
	b, err := db.SaveCategory(ctx, Category{Name: sampleTwo, Icon: sampleMusic2, Color: sample4B72C8D9})
	requireOK(t, err)
	requireOK(t, db.OrderCategories(ctx, []Category{b, a}))
	a.Name, a.Icon, a.Color = sampleRenamed, sampleTerminal, sampleTeal
	_, err = db.SaveCategory(ctx, a)
	requireOK(t, err)
	requireOK(t, db.MoveApps(ctx, []CategoryMove{{EntryID: sampleID1, To: a.ID}}))
	requireOK(t, db.RecordDownload(ctx, sampleOA, sampleCount101, History{TaskID: sampleDownload}))
	requireOK(t, db.RecordDownload(ctx, sampleOB, sampleCount102, History{TaskID: sampleOther}))
	requireOK(t, db.Close())

	db = openLibrary(t, path)
	list, err := db.Categories(ctx)
	requireOK(t, err)
	a.SortOrder, b.SortOrder = sampleCount1, sampleCount0
	if !slices.Equal(list, []Category{b, a}) {
		t.Fatal(list)
	}
	apps := entries(t, db, sampleCount2)
	if apps[firstIndex].CategoryID != a.ID || apps[secondIndex].CategoryID != unsetID {
		t.Fatal(apps)
	}
	if err := db.MoveApps(ctx, []CategoryMove{{EntryID: sampleID1, From: a.ID, To: b.ID}, {EntryID: apps[secondIndex].ID, From: a.ID, To: b.ID}}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if got := entries(t, db, sampleCount2)[firstIndex]; got.CategoryID != a.ID {
		t.Fatal(msgPartialWrite, got)
	}
	deleted, err := db.DeleteCategory(ctx, a.ID)
	requireOK(t, err)
	e := entries(t, db, sampleCount2)[firstIndex]
	if e.CategoryID != unsetID || len(e.History) != singleItem || !e.Pinned || e.Tracking {
		t.Fatal(e)
	}
	if _, err := db.AddRepository(ctx, sampleOC, sampleCount103, a.ID, nil); err == nil {
		t.Fatal(msgAcceptedDeletedCategory)
	}
	entries(t, db, sampleCount2)
	conflict, err := db.SaveCategory(ctx, Category{Name: a.Name})
	requireOK(t, err)
	if _, err = db.RestoreCategory(ctx, deleted); err == nil {
		t.Fatal(msgRestoredDuplicateName)
	}
	if entries(t, db, sampleCount2)[firstIndex].CategoryID != unsetID {
		t.Fatal(msgPartialUndo)
	}
	_, err = db.DeleteCategory(ctx, conflict.ID)
	requireOK(t, err)
	requireOK(t, db.MoveApps(ctx, []CategoryMove{{EntryID: sampleID1, To: b.ID}}))
	moves, err := db.RestoreCategory(ctx, deleted)
	requireOK(t, err)
	if len(moves) != emptyCount || entries(t, db, sampleCount2)[firstIndex].CategoryID != b.ID {
		t.Fatal(msgUndoOverwroteANewCategory)
	}
	list, err = db.Categories(ctx)
	requireOK(t, err)
	if !slices.Equal(list, []Category{b, a}) {
		t.Fatal(list)
	}
}

func TestCategoryFollowsRepositoryIdentity(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	c, err := db.SaveCategory(ctx, Category{Name: sampleProjects})
	requireOK(t, err)
	requireOK(t, db.RecordDownload(ctx, sampleOOld, sampleCount0, History{TaskID: testOld}))
	id := entries(t, db, sampleCount1)[firstIndex].ID
	requireOK(t, db.MoveApps(ctx, []CategoryMove{{EntryID: id, To: c.ID}}))
	requireOK(t, db.RecordDownload(ctx, sampleONew, sampleCount123, History{TaskID: testNew}))
	_, err = db.Identify(ctx, id, sampleCount123, sampleORenamed)
	requireOK(t, err)
	e := entries(t, db, sampleCount1)[firstIndex]
	if e.CategoryID != c.ID || len(e.History) != wantCount2 || e.Repo != sampleORenamed {
		t.Fatal(e)
	}
	requireOK(t, db.RecordDownload(ctx, sampleORenamed, sampleCount456, History{TaskID: sampleOther}))
	if entries(t, db, sampleCount2)[secondIndex].CategoryID != unsetID {
		t.Fatal(msgPathReuseInheritedCategory)
	}
}

func TestCategoryAppearanceMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	old, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	_, err = old.Exec(migrations[firstIndex] + migrations[secondIndex] + migrations[thirdIndex] + migrations[fourthIndex] + sampleCategoryAppearanceMigrationINSERTINTOLibrary)
	requireOK(t, err)
	requireOK(t, old.Close())
	db := openLibrary(t, path)
	list, err := db.Categories(t.Context())
	requireOK(t, err)
	if !slices.Equal(list, []Category{{ID: sampleID42, Name: sampleArchive, SortOrder: sampleCount8, Icon: defaultCategoryIcon}}) || entries(t, db, sampleCount1)[firstIndex].CategoryID != sampleID42 {
		t.Fatal(msgMigrationChangedExistingCategory, list)
	}
}

const (
	msgAcceptedDeletedCategory                         = "accepted deleted category"
	msgMigrationChangedExistingCategory                = "migration changed existing category"
	msgPartialUndo                                     = "partial undo"
	msgPartialWrite                                    = "partial write"
	msgPathReuseInheritedCategory                      = "path reuse inherited category"
	msgRestoredDuplicateName                           = "restored duplicate name"
	msgUndoOverwroteANewCategory                       = "undo overwrote a new category"
	sample4B72C8D9                                     = "#4B72C8D9"
	sampleArchive                                      = "Archive"
	sampleCategoriesMigrateAndPersistINSERTINTOLibrary = `
 INSERT INTO library_entries(id,repo,repository_id,added_at,pinned,tracking) VALUES(1,'o/a',101,1,1,0);
 PRAGMA user_version=3;`
	sampleCategoryAppearanceMigrationINSERTINTOLibrary = `
 INSERT INTO library_categories(id,name,sort_order) VALUES(42,'Archive',8);
 INSERT INTO library_entries(id,repo,repository_id,added_at,pinned,tracking,category_id) VALUES(1,'o/a',101,1,1,0,42);
 PRAGMA user_version=4;`
	sampleDownload = "download"
	sampleMusic2   = "music-2"
	sampleOA       = "o/a"
	sampleOB       = "o/b"
	sampleOC       = "o/c"
	sampleONew     = "o/new"
	sampleOOld     = "o/old"
	sampleORenamed = "o/renamed"
	sampleOne      = "One"
	sampleOther    = "other"
	sampleProjects = "Projects"
	sampleRenamed  = "Renamed"
	sampleTeal     = "teal"
	sampleTerminal = "terminal"
	sampleTwo      = "Two"
)
