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
	_, err = old.Exec(migrations[0] + migrations[1] + migrations[2] + `
 INSERT INTO library_entries(id,repo,repository_id,added_at,pinned,tracking) VALUES(1,'o/a',101,1,1,0);
 PRAGMA user_version=3;`)
	requireOK(t, err)
	requireOK(t, old.Close())

	db, err := Open(path)
	requireOK(t, err)
	if e := entries(t, db, 1)[0]; e.CategoryID != 0 || !e.Pinned || e.Tracking {
		t.Fatal(e)
	}
	a, err := db.SaveCategory(ctx, Category{Name: "One"})
	requireOK(t, err)
	b, err := db.SaveCategory(ctx, Category{Name: "Two", Icon: "music-2", Color: "#4B72C8D9"})
	requireOK(t, err)
	requireOK(t, db.OrderCategories(ctx, []Category{b, a}))
	a.Name, a.Icon, a.Color = "Renamed", "terminal", "teal"
	_, err = db.SaveCategory(ctx, a)
	requireOK(t, err)
	requireOK(t, db.MoveApps(ctx, []CategoryMove{{EntryID: 1, To: a.ID}}))
	requireOK(t, db.RecordDownload(ctx, "o/a", 101, History{TaskID: "download"}))
	requireOK(t, db.RecordDownload(ctx, "o/b", 102, History{TaskID: "other"}))
	requireOK(t, db.Close())

	db = openLibrary(t, path)
	list, err := db.Categories(ctx)
	requireOK(t, err)
	a.SortOrder, b.SortOrder = 1, 0
	if !slices.Equal(list, []Category{b, a}) {
		t.Fatal(list)
	}
	apps := entries(t, db, 2)
	if apps[0].CategoryID != a.ID || apps[1].CategoryID != 0 {
		t.Fatal(apps)
	}
	if err := db.MoveApps(ctx, []CategoryMove{{EntryID: 1, From: a.ID, To: b.ID}, {EntryID: apps[1].ID, From: a.ID, To: b.ID}}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if got := entries(t, db, 2)[0]; got.CategoryID != a.ID {
		t.Fatal("partial write", got)
	}
	deleted, err := db.DeleteCategory(ctx, a.ID)
	requireOK(t, err)
	e := entries(t, db, 2)[0]
	if e.CategoryID != 0 || len(e.History) != 1 || !e.Pinned || e.Tracking {
		t.Fatal(e)
	}
	if _, err := db.AddRepository(ctx, "o/c", 103, a.ID, nil); err == nil {
		t.Fatal("accepted deleted category")
	}
	entries(t, db, 2)
	conflict, err := db.SaveCategory(ctx, Category{Name: a.Name})
	requireOK(t, err)
	if _, err = db.RestoreCategory(ctx, deleted); err == nil {
		t.Fatal("restored duplicate name")
	}
	if entries(t, db, 2)[0].CategoryID != 0 {
		t.Fatal("partial undo")
	}
	_, err = db.DeleteCategory(ctx, conflict.ID)
	requireOK(t, err)
	requireOK(t, db.MoveApps(ctx, []CategoryMove{{EntryID: 1, To: b.ID}}))
	moves, err := db.RestoreCategory(ctx, deleted)
	requireOK(t, err)
	if len(moves) != 0 || entries(t, db, 2)[0].CategoryID != b.ID {
		t.Fatal("undo overwrote a new category")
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
	c, err := db.SaveCategory(ctx, Category{Name: "Projects"})
	requireOK(t, err)
	requireOK(t, db.RecordDownload(ctx, "o/old", 0, History{TaskID: "old"}))
	id := entries(t, db, 1)[0].ID
	requireOK(t, db.MoveApps(ctx, []CategoryMove{{EntryID: id, To: c.ID}}))
	requireOK(t, db.RecordDownload(ctx, "o/new", 123, History{TaskID: "new"}))
	_, err = db.Identify(ctx, id, 123, "o/renamed")
	requireOK(t, err)
	e := entries(t, db, 1)[0]
	if e.CategoryID != c.ID || len(e.History) != 2 || e.Repo != "o/renamed" {
		t.Fatal(e)
	}
	requireOK(t, db.RecordDownload(ctx, "o/renamed", 456, History{TaskID: "other"}))
	if entries(t, db, 2)[1].CategoryID != 0 {
		t.Fatal("path reuse inherited category")
	}
}

func TestCategoryAppearanceMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	old, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	_, err = old.Exec(migrations[0] + migrations[1] + migrations[2] + migrations[3] + `
 INSERT INTO library_categories(id,name,sort_order) VALUES(42,'Archive',8);
 INSERT INTO library_entries(id,repo,repository_id,added_at,pinned,tracking,category_id) VALUES(1,'o/a',101,1,1,0,42);
 PRAGMA user_version=4;`)
	requireOK(t, err)
	requireOK(t, old.Close())
	db := openLibrary(t, path)
	list, err := db.Categories(t.Context())
	requireOK(t, err)
	if !slices.Equal(list, []Category{{ID: 42, Name: "Archive", SortOrder: 8, Icon: "folder"}}) || entries(t, db, 1)[0].CategoryID != 42 {
		t.Fatal("migration changed existing category", list)
	}
}
