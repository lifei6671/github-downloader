package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const (
	sqlCatalog = `CREATE TABLE catalog_sources (
 id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
 singleton INTEGER NOT NULL UNIQUE DEFAULT 1 CHECK(singleton=1),
 generation INTEGER NOT NULL DEFAULT 1, repo_id INTEGER UNIQUE NOT NULL, owner_id INTEGER NOT NULL,
 canonical TEXT NOT NULL, commit_sha TEXT NOT NULL, representation TEXT NOT NULL, etag TEXT NOT NULL, modified TEXT NOT NULL,
 catalog_id TEXT NOT NULL, revision INTEGER NOT NULL, schema_version INTEGER NOT NULL, match_version INTEGER NOT NULL,
 snapshot_hash TEXT NOT NULL, snapshot BLOB NOT NULL, enabled INTEGER NOT NULL DEFAULT 1,
 success INTEGER NOT NULL, due INTEGER NOT NULL, retry INTEGER NOT NULL, reason TEXT NOT NULL
 );
 CREATE TABLE catalog_packages (
 source_id INTEGER NOT NULL REFERENCES catalog_sources(id) ON DELETE CASCADE,
 package_id TEXT NOT NULL, definition BLOB NOT NULL, display BLOB NOT NULL,
 package_hash TEXT NOT NULL, display_hash TEXT NOT NULL, verified_repo INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(source_id,package_id)
 ) WITHOUT ROWID;
 ALTER TABLE download_history ADD COLUMN catalog_origin TEXT NOT NULL DEFAULT '';
 ALTER TABLE download_history ADD COLUMN expected_sha256 TEXT NOT NULL DEFAULT '';`
	// The unique remote repository index allows a single built-in market
	// alongside the existing user sources, including local copies of its UUID.
	MaxCatalogSources = 20
	MarketRepository  = 1500376503
	MarketOwner       = 3665700
	MarketCatalog     = "96893f84-8b64-4537-aec9-70cef06f4ec2"
	sqlCatalogColumns = `SELECT local,id,generation,repo_id,owner_id,canonical,commit_sha,representation,etag,modified,catalog_id,revision,schema_version,match_version,snapshot_hash,`
	sqlCatalogTail    = `,enabled,success,due,retry,reason FROM catalog_sources`
	sqlCatalogFull    = sqlCatalogColumns + `snapshot` + sqlCatalogTail
	sqlCatalogByID    = sqlCatalogFull + ` WHERE id=?`
	sqlCatalogOnly    = sqlCatalogFull + ` WHERE (SELECT count(*) FROM catalog_sources)=1`
	sqlCatalogList    = sqlCatalogColumns + `NULL` + sqlCatalogTail + ` ORDER BY id`
	sqlNextCatalog    = sqlCatalogFull + ` WHERE local=0 AND enabled=1 AND repo_id<>? AND due<=? AND retry<=? ORDER BY due,id LIMIT 1`
	sqlCatalogCount   = `SELECT count(*) FROM catalog_sources
 WHERE NOT (local=0 AND repo_id=? AND owner_id=? AND catalog_id=?)`
	errCatalogLimit   = "software source limit reached"
	sqlInsertSource   = `INSERT INTO catalog_sources(local,repo_id,owner_id,canonical,commit_sha,representation,etag,modified,catalog_id,revision,schema_version,match_version,snapshot_hash,snapshot,success,due,retry,reason) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	sqlUpdateSource   = `UPDATE catalog_sources SET generation=generation+1,canonical=?,commit_sha=?,representation=?,etag=?,modified=?,revision=?,schema_version=?,match_version=?,snapshot_hash=?,snapshot=?,enabled=?,success=?,due=?,retry=?,reason=? WHERE id=? AND generation=? AND repo_id=? AND owner_id=? AND catalog_id=? AND (revision<? OR (revision=? AND snapshot_hash=?))`
	sqlUpdateCheck    = `UPDATE catalog_sources SET success=?,due=?,retry=?,reason=?,etag=?,modified=?,enabled=?,generation=generation+1 WHERE id=? AND generation=?`
	sqlTouchMarket    = `UPDATE catalog_sources SET success=?,due=?,retry=?,reason=? WHERE id=? AND generation=? AND commit_sha=? AND enabled=1`
	sqlRemoveSource   = `DELETE FROM catalog_sources WHERE id=? AND generation=?`
	sqlIndexIDs       = `SELECT package_id FROM catalog_packages WHERE source_id=?`
	sqlDropIndexEntry = `DELETE FROM catalog_packages WHERE source_id=? AND package_id=?`
	sqlIndexPackage   = `INSERT INTO catalog_packages(source_id,package_id,definition,display,package_hash,display_hash) VALUES(?,?,?,?,?,?)
 ON CONFLICT(source_id,package_id) DO UPDATE SET definition=excluded.definition,display=excluded.display,
 verified_repo=CASE WHEN verified_repo<0 OR package_hash=excluded.package_hash THEN verified_repo ELSE 0 END,
 package_hash=excluded.package_hash,display_hash=excluded.display_hash`
	sqlReadIndex     = `SELECT package_id,definition,display,package_hash,display_hash,verified_repo FROM catalog_packages WHERE source_id=?`
	sqlReadPage      = sqlReadIndex + ` AND package_id>? ORDER BY package_id LIMIT ?`
	sqlReadItem      = sqlReadIndex + ` AND package_id=?`
	sqlVerifyPackage = `UPDATE catalog_packages SET verified_repo=? WHERE source_id=? AND package_id=? AND package_hash=?`
	errCatalogStale  = "catalog subscription changed"
	newSource        = 0
	singleRow        = 1
)

var ErrCatalogLimit = errors.New(errCatalogLimit)
var ErrCatalogStale = errors.New(errCatalogStale)

const (
	MarketReleaseKey     = "market/signed-release"
	MarketProofKey       = "market/manifest"
	MarketLegacyStatsKey = "market/artwork-stats"
	sqlDropArtworkStats  = "DELETE FROM settings WHERE key=?"
)

// MarketRelease is written atomically with the accepted list. Keep it even
// when a subscription is removed so a new binding cannot reset the floor.
type MarketRelease struct {
	Head   string
	Commit string
	Index  []byte
}

type CatalogSource struct {
	RejectedArtwork                                    json.RawMessage `json:"-"`
	MarketRelease                                      *MarketRelease  `json:"-"`
	MarketProof                                        json.RawMessage `json:"-"`
	Local                                              bool
	ID, Generation, RepoID, OwnerID                    int64
	Name, Commit, Representation, ETag, Modified, UUID string
	Revision                                           int32
	Schema, Match                                      int
	Hash                                               string
	Snapshot                                           []byte
	Enabled                                            bool
	Success, Due, Retry                                time.Time
	Reason                                             string
}

func (c CatalogSource) IsMarket() bool {
	return !c.Local && c.RepoID == MarketRepository && c.OwnerID == MarketOwner && c.UUID == MarketCatalog
}

type CatalogPackage struct {
	ID                  string
	Definition, Display []byte
	Hash, DisplayHash   string
	VerifiedRepo        int64
}

// An omitted ID is only valid in a single-source database.
func (s *Store) CatalogSource(ctx context.Context, ids ...int64) (CatalogSource, error) {
	if len(ids) == singleRow {
		return scanCatalog(s.db.QueryRowContext(ctx, sqlCatalogByID, ids[newSource]))
	}
	return scanCatalog(s.db.QueryRowContext(ctx, sqlCatalogOnly))
}
func (s *Store) NextCatalog(ctx context.Context, now time.Time, excludeRepo int64) (CatalogSource, error) {
	return scanCatalog(s.db.QueryRowContext(ctx, sqlNextCatalog, excludeRepo, timestamp(now), timestamp(now)))
}
func (s *Store) CatalogSources(ctx context.Context) ([]CatalogSource, error) {
	rows, e := s.db.QueryContext(ctx, sqlCatalogList)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []CatalogSource
	for rows.Next() {
		c, e := scanCatalog(rows)
		if e != nil {
			return nil, e
		}
		list = append(list, c)
	}
	return list, rows.Err()
}
func scanCatalog(row interface{ Scan(...any) error }) (CatalogSource, error) {
	var c CatalogSource
	var success, due, retry int64
	e := row.Scan(&c.Local, &c.ID, &c.Generation, &c.RepoID, &c.OwnerID, &c.Name, &c.Commit, &c.Representation, &c.ETag, &c.Modified, &c.UUID, &c.Revision, &c.Schema, &c.Match, &c.Hash, &c.Snapshot, &c.Enabled, &success, &due, &retry, &c.Reason)
	if e != nil {
		return CatalogSource{}, e
	}
	c.Success, c.Due, c.Retry = instant(success), instant(due), instant(retry)
	return c, nil
}
func catalogChanged(res sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != singleRow {
		return ErrCatalogStale
	}
	return nil
}

// TouchMarket records a check with no change to the installed publication.
// Existing download selections still refer to exactly the same generation.
func (s *Store) TouchMarket(ctx context.Context, c CatalogSource) error {
	return catalogChanged(s.db.ExecContext(ctx, sqlTouchMarket, timestamp(c.Success), timestamp(c.Due), timestamp(c.Retry), c.Reason, c.ID, c.Generation, c.Commit))
}

func (s *Store) CheckCatalog(ctx context.Context, c CatalogSource) (err error) {
	args := []any{timestamp(c.Success), timestamp(c.Due), timestamp(c.Retry), c.Reason, c.ETag, c.Modified, c.Enabled, c.ID, c.Generation}
	if c.MarketProof == nil && c.MarketRelease == nil && c.RejectedArtwork == nil {
		return catalogChanged(s.db.ExecContext(ctx, sqlUpdateCheck, args...))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = catalogChanged(tx.ExecContext(ctx, sqlUpdateCheck, args...)); err != nil {
		return err
	}
	return s.commitCatalog(ctx, tx, c)
}
func (s *Store) RemoveCatalog(ctx context.Context, c CatalogSource) error {
	return catalogChanged(s.db.ExecContext(ctx, sqlRemoveSource, c.ID, c.Generation))
}

// ReplaceCatalog commits the raw snapshot and its complete ID index together.
// The caller has already parsed and serialized every package outside the transaction.
func (s *Store) ReplaceCatalog(ctx context.Context, c CatalogSource, items []CatalogPackage, replace ...CatalogSource) error {
	return s.replaceCatalog(ctx, c, items, nil, replace...)
}

// SeedMarket publishes the initial binding, package index and artwork together.
// A concurrent binding must win over the bundled snapshot.
func (s *Store) SeedMarket(ctx context.Context, c CatalogSource, items []CatalogPackage, artwork []byte) error {
	if c.ID != newSource {
		return ErrCatalogStale
	}
	return s.ReplaceMarket(ctx, c, items, artwork)
}

// ReplaceMarket keeps the catalog, package index and verified artwork at one revision.
func (s *Store) ReplaceMarket(ctx context.Context, c CatalogSource, items []CatalogPackage, artwork []byte) error {
	if !c.IsMarket() || len(artwork) == emptyCount {
		return ErrCatalogStale
	}
	if err := s.replaceCatalog(ctx, c, items, artwork); err != nil {
		return err
	}
	s.artworkRevision.Add(oneRow)
	return nil
}

func (s *Store) replaceCatalog(ctx context.Context, c CatalogSource, items []CatalogPackage, artwork []byte, replace ...CatalogSource) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if c.ID == newSource {
		if len(replace) == singleRow {
			old := replace[newSource]
			if err = catalogChanged(tx.ExecContext(ctx, sqlRemoveSource, old.ID, old.Generation)); err != nil {
				return err
			}
		}
		if !c.IsMarket() {
			var count int
			if err = tx.QueryRowContext(ctx, sqlCatalogCount, MarketRepository, MarketOwner, MarketCatalog).Scan(&count); err != nil {
				return err
			}
			if count >= MaxCatalogSources {
				return ErrCatalogLimit
			}
		}
		r, e := tx.ExecContext(ctx, sqlInsertSource, c.Local, c.RepoID, c.OwnerID, c.Name, c.Commit, c.Representation, c.ETag, c.Modified, c.UUID, c.Revision, c.Schema, c.Match, c.Hash, c.Snapshot, timestamp(c.Success), timestamp(c.Due), timestamp(c.Retry), c.Reason)
		if e != nil {
			return e
		}
		c.ID, err = r.LastInsertId()
		if err != nil {
			return err
		}
	} else {
		err = catalogChanged(tx.ExecContext(ctx, sqlUpdateSource, c.Name, c.Commit, c.Representation, c.ETag, c.Modified, c.Revision, c.Schema, c.Match, c.Hash, c.Snapshot, c.Enabled, timestamp(c.Success), timestamp(c.Due), timestamp(c.Retry), c.Reason, c.ID, c.Generation, c.RepoID, c.OwnerID, c.UUID, c.Revision, c.Revision, c.Hash))
		if err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, sqlIndexIDs, c.ID)
	if err != nil {
		return err
	}
	stale := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		stale[id] = true
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, sqlIndexPackage)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range items {
		if _, err = stmt.ExecContext(ctx, c.ID, p.ID, p.Definition, p.Display, p.Hash, p.DisplayHash); err != nil {
			return err
		}
		delete(stale, p.ID)
	}
	for id := range stale {
		if _, err = tx.ExecContext(ctx, sqlDropIndexEntry, c.ID, id); err != nil {
			return err
		}
	}
	if artwork != nil {
		if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, MarketArtworkKey, artwork); err != nil {
			return err
		}
	}
	return s.commitCatalog(ctx, tx, c)
}

func rejectArtwork(ctx context.Context, tx *sql.Tx, marker []byte) error {
	if _, err := tx.ExecContext(ctx, sqlDropArtworkStats, MarketLegacyStatsKey); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, sqlPutInsertSettings, MarketArtworkKey, marker)
	return err
}

// RejectMarketArtwork also retires observations derived from those bytes.
func (s *Store) RejectMarketArtwork(ctx context.Context, marker []byte) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = rejectArtwork(ctx, tx, marker); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.artworkRevision.Add(oneRow)
	}
	return err
}

// An interrupted refresh must never expose a new catalog without its
// descriptors, even when only the metadata for the same commit changed.
func (s *Store) commitCatalog(ctx context.Context, tx *sql.Tx, c CatalogSource) error {
	if c.MarketProof != nil {
		if !c.IsMarket() {
			return ErrCatalogStale
		}
		if _, err := tx.ExecContext(ctx, sqlPutInsertSettings, MarketProofKey, []byte(c.MarketProof)); err != nil {
			return err
		}
	}
	if r := c.MarketRelease; r != nil {
		if !c.IsMarket() || c.Commit != r.Commit {
			return ErrCatalogStale
		}
		data, e := json.Marshal(r)
		if e != nil {
			return e
		}
		if _, err := tx.ExecContext(ctx, sqlPutInsertSettings, MarketReleaseKey, data); err != nil {
			return err
		}
	}
	if c.RejectedArtwork != nil {
		if c.MarketProof == nil {
			return ErrCatalogStale
		}
		if err := rejectArtwork(ctx, tx, c.RejectedArtwork); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if c.RejectedArtwork != nil {
		s.artworkRevision.Add(oneRow)
	}
	return nil
}
func (s *Store) CatalogPage(ctx context.Context, id int64, after string, limit int) ([]CatalogPackage, error) {
	rows, e := s.db.QueryContext(ctx, sqlReadPage, id, after, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var items []CatalogPackage
	for rows.Next() {
		var p CatalogPackage
		if e = rows.Scan(&p.ID, &p.Definition, &p.Display, &p.Hash, &p.DisplayHash, &p.VerifiedRepo); e != nil {
			return nil, e
		}
		items = append(items, p)
	}
	return items, rows.Err()
}
func (s *Store) CatalogItem(ctx context.Context, id int64, key string) (CatalogPackage, error) {
	var p CatalogPackage
	e := s.db.QueryRowContext(ctx, sqlReadItem, id, key).Scan(&p.ID, &p.Definition, &p.Display, &p.Hash, &p.DisplayHash, &p.VerifiedRepo)
	return p, e
}
func (s *Store) VerifyCatalogItem(ctx context.Context, id int64, p CatalogPackage, repo int64) error {
	return catalogChanged(s.db.ExecContext(ctx, sqlVerifyPackage, repo, id, p.ID, p.Hash))
}

// Failed official identity checks survive a catalog refresh. Only a new
// successful upstream check may replace this marker with a repository ID.
const CatalogIdentityConflict int64 = -1

const sqlMarketIdentity = `SELECT e.repository_id, e.repo, coalesce(r.last_error,'')
 FROM library_entries e LEFT JOIN refresh_state r ON r.entry_id=e.id AND r.kind=?
 WHERE e.id IN (
   SELECT id FROM library_entries WHERE repo=? AND repository_id>0
   UNION ALL SELECT id FROM library_entries WHERE repository_id=? AND repository_id>0
 ) AND (e.removed_at=? OR r.last_error=?)
 ORDER BY r.last_success_at DESC, e.id DESC LIMIT 1`

// MarketIdentity returns the most recently confirmed identity for the path or ID.
func (s *Store) MarketIdentity(ctx context.Context, repo string, id int64, conflict string) (int64, string, string, error) {
	var current int64
	var name, problem string
	err := s.db.QueryRowContext(ctx, sqlMarketIdentity, repositoryKey, repo, id, noTimestamp, conflict).Scan(&current, &name, &problem)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return current, name, problem, err
}

const sqlResolveRemovedConflict = `UPDATE refresh_state SET last_error=?
 WHERE kind=? AND last_error=? AND entry_id IN (
 SELECT id FROM library_entries WHERE repository_id=? AND repository_id>0 AND removed_at<>?)`

// ResolveRemovedConflict follows the officially verified ID across renames.
// Active entries still require the library's own refresh to reconcile their data.
func (s *Store) ResolveRemovedConflict(ctx context.Context, id int64, conflict string) error {
	_, err := s.db.ExecContext(ctx, sqlResolveRemovedConflict, emptyString, repositoryKey, conflict, id, noTimestamp)
	return err
}
