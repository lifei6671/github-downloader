package store

const sqlCatalogV9 = `ALTER TABLE catalog_packages RENAME TO catalog_packages_v8;
ALTER TABLE catalog_sources RENAME TO catalog_sources_v8;
CREATE TABLE catalog_sources (
 id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
 local INTEGER NOT NULL DEFAULT 0,
 generation INTEGER NOT NULL DEFAULT 1, repo_id INTEGER NOT NULL, owner_id INTEGER NOT NULL,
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

 INSERT INTO catalog_sources(id,generation,repo_id,owner_id,canonical,commit_sha,representation,etag,modified,catalog_id,revision,schema_version,match_version,snapshot_hash,snapshot,enabled,success,due,retry,reason) SELECT id,generation,repo_id,owner_id,canonical,commit_sha,representation,etag,modified,catalog_id,revision,schema_version,match_version,snapshot_hash,snapshot,enabled,success,due,retry,reason FROM catalog_sources_v8;
 INSERT INTO sqlite_sequence(name,seq) SELECT 'catalog_sources',seq FROM sqlite_sequence WHERE name='catalog_sources_v8' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='catalog_sources');
 UPDATE sqlite_sequence SET seq=max(seq,coalesce((SELECT seq FROM sqlite_sequence WHERE name='catalog_sources_v8'),0)) WHERE name='catalog_sources';
 INSERT INTO catalog_packages SELECT * FROM catalog_packages_v8;
 DROP TABLE catalog_packages_v8;
 DROP TABLE catalog_sources_v8;
 CREATE UNIQUE INDEX catalog_remote ON catalog_sources(repo_id) WHERE local=0;
 CREATE INDEX catalog_due ON catalog_sources(due,id) WHERE local=0 AND enabled=1;
 CREATE TABLE catalog_drafts(
 id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL, version INTEGER NOT NULL DEFAULT 1, uuid TEXT NOT NULL UNIQUE,
 body BLOB NOT NULL, modified INTEGER NOT NULL, revision INTEGER NOT NULL DEFAULT 0,
 digest TEXT NOT NULL DEFAULT '', snapshot BLOB NOT NULL DEFAULT X'', pending BLOB NOT NULL DEFAULT X''
 );`
