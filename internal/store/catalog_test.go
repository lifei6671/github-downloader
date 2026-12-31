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

const (
	failMarketArtwork = `CREATE TRIGGER fail_artwork BEFORE INSERT ON settings WHEN NEW.key='` + MarketArtworkKey + `'
 BEGIN SELECT RAISE(ABORT,'cannot save artwork'); END`
	allowMarketArtwork = "DROP TRIGGER fail_artwork"
	countSeedPackages  = "SELECT count(*) FROM catalog_packages"
)

func TestSeedMarketAtomicCommit(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	c := CatalogSource{RepoID: MarketRepository, OwnerID: MarketOwner, UUID: MarketCatalog, Hash: catalogHashA, Snapshot: []byte(catalogHashA)}
	items := []CatalogPackage{{ID: sampleCatalog, Definition: []byte(sampleEmptyObject), Display: []byte(sampleEmptyObject)}}
	before := db.ArtworkRevision()
	_, err := db.db.Exec(failMarketArtwork)
	requireOK(t, err)
	if err = db.SeedMarket(ctx, c, items, []byte(sampleEmptyObject)); err == nil {
		t.Fatal(ErrCatalogStale)
	}
	if _, err = db.CatalogSource(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	var count int
	requireOK(t, db.db.QueryRow(countSeedPackages).Scan(&count))
	if count != emptyCount || db.ArtworkRevision() != before {
		t.Fatal(count, db.ArtworkRevision())
	}
	_, err = db.db.Exec(allowMarketArtwork)
	requireOK(t, err)
	requireOK(t, db.SeedMarket(ctx, c, items, []byte(sampleEmptyObject)))
	c.Hash = catalogHashB
	if err = db.SeedMarket(ctx, c, items, []byte(catalogHashB)); err == nil {
		t.Fatal(ErrCatalogStale)
	}
	current, err := db.CatalogSource(ctx)
	requireOK(t, err)
	var saved map[string]any
	requireOK(t, db.Get(ctx, MarketArtworkKey, &saved))
	if current.Hash != catalogHashA || db.ArtworkRevision() != before+oneRow {
		t.Fatal(current.Hash, db.ArtworkRevision())
	}
}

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

const fixtureV8 = `PRAGMA user_version=8;
 INSERT INTO catalog_sources(id,repo_id,owner_id,canonical,commit_sha,representation,etag,modified,catalog_id,revision,schema_version,match_version,snapshot_hash,snapshot,success,due,retry,reason,enabled)
 VALUES(7,1,2,'a/b','a','','etag','','x',1,1,1,'h',X'61',1,2,3,'paused',0);
 INSERT INTO catalog_packages VALUES(7,'p',X'61',X'62','p','d',1);
 UPDATE sqlite_sequence SET seq=99 WHERE name='catalog_sources';`
const (
	oldSourceID = 7
	highWater   = 99
	oldPackage  = "p"
	breakDrafts = "CREATE TABLE catalog_drafts(a INTEGER)"
	fixDrafts   = "DROP TABLE catalog_drafts"
)

func TestMultiSourceUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleTestDb)
	db, e := sql.Open(sqliteDriver, path)
	requireOK(t, e)
	_, e = db.Exec(sqlTablesV7 + sqlIndexesV7 + sqlCatalog + fixtureV8 + breakDrafts)
	requireOK(t, e)
	if initialize(db) == nil {
		t.Fatal(ErrCatalogStale)
	}
	var version int
	requireOK(t, db.QueryRow(sqlReadSchemaVersion).Scan(&version))
	if version != schemaV7+migrationStep {
		t.Fatal(version)
	}
	_, e = db.Exec(fixDrafts)
	requireOK(t, e)
	requireOK(t, db.Close())
	s := openLibrary(t, path)
	assertNonNullSchema(t, s.db)
	ctx := t.Context()
	c, e := s.CatalogSource(ctx, oldSourceID)
	requireOK(t, e)
	p, e := s.CatalogItem(ctx, c.ID, oldPackage)
	requireOK(t, e)
	if c.Local || c.Enabled || p.VerifiedRepo != sampleID1 || c.Retry.IsZero() || string(c.Snapshot) != testA {
		t.Fatal(c, p)
	}
	c.ID = newSource
	if s.ReplaceCatalog(ctx, c, nil) == nil {
		t.Fatal(ErrCatalogStale)
	}
	c.RepoID++
	requireOK(t, s.ReplaceCatalog(ctx, c, nil))
	c.Local = true
	c.RepoID = unsetID
	requireOK(t, s.ReplaceCatalog(ctx, c, nil))
	requireOK(t, s.ReplaceCatalog(ctx, c, nil))
	list, e := s.CatalogSources(ctx)
	requireOK(t, e)
	if len(list) != sampleCount3+singleItem || list[secondIndex].ID <= highWater || list[firstIndex].Snapshot != nil {
		t.Fatal(list)
	}
}

func TestMarketProofAndCatalogAtomic(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	c := CatalogSource{RepoID: MarketRepository, OwnerID: MarketOwner, UUID: MarketCatalog, Hash: catalogHashA, Commit: catalogHashA, Snapshot: []byte(sampleEmptyObject)}
	c.MarketProof = []byte(sampleEmptyObject)
	_, err := db.db.Exec(strings.Replace(failMarketArtwork, MarketArtworkKey, MarketProofKey, singleRow))
	requireOK(t, err)
	if err = db.ReplaceCatalog(ctx, c, nil); err == nil {
		t.Fatal(ErrCatalogStale)
	}
	if _, err = db.CatalogSource(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	// An older publication can gain a descriptor without changing commit.
	c.MarketProof = nil
	requireOK(t, db.ReplaceCatalog(ctx, c, nil))
	current, err := db.CatalogSource(ctx)
	requireOK(t, err)
	current.MarketProof = []byte(sampleEmptyObject)
	if err = db.CheckCatalog(ctx, current); err == nil {
		t.Fatal(ErrCatalogStale)
	}
	_, err = db.db.Exec(allowMarketArtwork)
	requireOK(t, err)
	requireOK(t, db.CheckCatalog(ctx, current))
	var saved map[string]any
	requireOK(t, db.Get(ctx, MarketProofKey, &saved))
}

func TestMarketProofAndArtworkRejectionAtomic(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	c := CatalogSource{RepoID: MarketRepository, OwnerID: MarketOwner, UUID: MarketCatalog, Hash: catalogHashA, Commit: catalogHashA, Snapshot: []byte(sampleEmptyObject)}
	requireOK(t, db.ReplaceCatalog(ctx, c, nil))
	requireOK(t, db.Put(ctx, MarketArtworkKey, catalogHashA))
	requireOK(t, db.Put(ctx, MarketLegacyStatsKey, catalogHashA))
	rev := db.ArtworkRevision()
	current, err := db.CatalogSource(ctx)
	requireOK(t, err)
	current.MarketProof = []byte(sampleEmptyObject)
	current.RejectedArtwork = []byte(sampleEmptyObject)
	_, err = db.db.Exec(failMarketArtwork)
	requireOK(t, err)
	if err := db.CheckCatalog(ctx, current); err == nil {
		t.Fatal(ErrCatalogStale)
	}
	var old string
	for _, key := range []string{MarketArtworkKey, MarketLegacyStatsKey} {
		requireOK(t, db.Get(ctx, key, &old))
		if old != catalogHashA {
			t.Fatal(key, old)
		}
	}
	var marker map[string]any
	if err := db.Get(ctx, MarketProofKey, &marker); !errors.Is(err, sql.ErrNoRows) || db.ArtworkRevision() != rev {
		t.Fatal(err, db.ArtworkRevision())
	}
	_, err = db.db.Exec(allowMarketArtwork)
	requireOK(t, err)
	requireOK(t, db.CheckCatalog(ctx, current))
	requireOK(t, db.Get(ctx, MarketProofKey, &marker))
	requireOK(t, db.Get(ctx, MarketArtworkKey, &marker))
	if err := db.Get(ctx, MarketLegacyStatsKey, &old); !errors.Is(err, sql.ErrNoRows) || db.ArtworkRevision() != rev+oneRow {
		t.Fatal(err, db.ArtworkRevision())
	}
}

func TestMarketReleaseAndCatalogAtomic(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), sampleTestDb)
	db := openLibrary(t, path)
	c := CatalogSource{RepoID: MarketRepository, OwnerID: MarketOwner, UUID: MarketCatalog, Hash: catalogHashA, Commit: catalogHashA, Snapshot: []byte(sampleEmptyObject)}
	c.MarketRelease = &MarketRelease{Head: sampleEmptyObject, Commit: c.Commit, Index: []byte(catalogHashB)}
	_, err := db.db.Exec(strings.Replace(failMarketArtwork, MarketArtworkKey, MarketReleaseKey, singleRow))
	requireOK(t, err)
	if err = db.ReplaceCatalog(ctx, c, nil); err == nil {
		t.Fatal(ErrCatalogStale)
	}
	if _, err = db.CatalogSource(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	_, err = db.db.Exec(allowMarketArtwork)
	requireOK(t, err)
	requireOK(t, db.ReplaceCatalog(ctx, c, nil))
	var saved MarketRelease
	requireOK(t, db.Get(ctx, MarketReleaseKey, &saved))
	if saved.Commit != c.Commit || string(saved.Index) != catalogHashB || saved.Head != sampleEmptyObject {
		t.Fatal(saved)
	}
	current, err := db.CatalogSource(ctx)
	requireOK(t, err)
	current.MarketRelease = &MarketRelease{Head: catalogHashA, Commit: current.Commit, Index: saved.Index}
	requireOK(t, db.CheckCatalog(ctx, current))
	requireOK(t, db.Get(ctx, MarketReleaseKey, &saved))
	after, err := db.CatalogSource(ctx)
	requireOK(t, err)
	if saved.Head != catalogHashA || after.Generation != current.Generation+oneRow || after.Hash != current.Hash {
		t.Fatal(saved, after.Generation)
	}
}
