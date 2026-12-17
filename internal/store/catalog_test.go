package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sampleCatalog       = "github:1"
	catalogHashA        = "hash-a"
	catalogHashB        = "hash-b"
	explainCatalog      = "EXPLAIN QUERY PLAN "
	searchCatalog       = "SEARCH catalog_packages"
	badCatalogMigration = `CREATE TABLE catalog_packages(broken INTEGER NOT NULL); PRAGMA user_version=7`
	noSourceTable       = `SELECT count(*) FROM sqlite_schema WHERE name='catalog_sources'`
)

func TestCatalogCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleTestDb)
	db, e := Open(path)
	requireOK(t, e)
	ctx := t.Context()
	c := CatalogSource{RepoID: sampleID1, OwnerID: sampleID1, Revision: singleItem, Hash: catalogHashA, Snapshot: []byte(catalogHashA)}
	p := CatalogPackage{ID: sampleCatalog, Definition: []byte(sampleEmptyObject), Display: []byte(sampleEmptyObject), Hash: catalogHashA}
	requireOK(t, db.ReplaceCatalog(ctx, c, []CatalogPackage{p}))
	c, e = db.CatalogSource(ctx)
	requireOK(t, e)
	requireOK(t, db.VerifyCatalogItem(ctx, c.ID, p, sampleID1))
	for query, args := range map[string][]any{sqlReadPage: {c.ID, emptyString, singleItem}, sqlReadItem: {c.ID, p.ID}} {
		var a, b, d int
		var plan string
		requireOK(t, db.db.QueryRow(explainCatalog+query, args...).Scan(&a, &b, &d, &plan))
		if !strings.Contains(plan, searchCatalog) {
			t.Fatal(plan)
		}
	}
	next := c
	next.Revision++
	next.Hash = catalogHashB
	if db.ReplaceCatalog(ctx, next, []CatalogPackage{p, {ID: catalogHashB}}) == nil {
		t.Fatal(ErrCatalogStale)
	}
	requireOK(t, db.Close())
	db = openLibrary(t, path)
	current, e := db.CatalogSource(ctx)
	requireOK(t, e)
	items, e := db.CatalogPage(ctx, c.ID, emptyString, singleItem)
	requireOK(t, e)
	if current.Hash != c.Hash || len(items) != singleItem || items[firstIndex].VerifiedRepo != sampleID1 {
		t.Fatal(current, items)
	}
	requireOK(t, db.ReplaceCatalog(ctx, next, []CatalogPackage{p}))
	if !errors.Is(db.RemoveCatalog(ctx, c), ErrCatalogStale) {
		t.Fatal(ErrCatalogStale)
	}
	current, e = db.CatalogSource(ctx)
	requireOK(t, e)
	requireOK(t, db.RemoveCatalog(ctx, current))
	if _, e = db.CatalogItem(ctx, c.ID, p.ID); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal(e)
	}
}
func TestCatalogMigrationRollback(t *testing.T) {
	db, e := sql.Open(sqliteDriver, filepath.Join(t.TempDir(), sampleTestDb))
	requireOK(t, e)
	defer db.Close()
	_, e = db.Exec(sqlTablesV7 + sqlIndexesV7 + badCatalogMigration)
	requireOK(t, e)
	if initialize(db) == nil {
		t.Fatal(ErrCatalogStale)
	}
	var version, n int
	requireOK(t, db.QueryRow(sqlReadSchemaVersion).Scan(&version))
	requireOK(t, db.QueryRow(noSourceTable).Scan(&n))
	if n != emptyCount || version != schemaV7 {
		t.Fatal(n, version)
	}
}
