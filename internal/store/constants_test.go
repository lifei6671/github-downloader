package store

// Shared test data
const (
	databaseFilename = "state.db"
)

// library_test.go
const (
	fixtureMigrateV1AndReopen                                                    = `{"State":"Completed"}`
	latestRef                                                                    = "latest"
	msgGotEntriesWant                                                            = "got %d entries, want %d: %#v"
	msgIncorrectHistoryAfterConfirmation                                         = "incorrect history after confirmation: %+v"
	msgInvalidLegacyHistory                                                      = "invalid legacy history %+v"
	msgMigratedHistory                                                           = "migrated history: %+v"
	msgOldTaskUndidRename                                                        = "old task undid rename"
	msgSilentIdentityChange                                                      = "silent identity change"
	msgUnconfirmedPathRestoredRemovedHistory                                     = "unconfirmed path restored removed history: %+v"
	msgUnexpectedUpgrade                                                         = "unexpected upgrade"
	msgUnsafeMigrationVersionCount                                               = "unsafe migration: version=%d count=%d"
	msgVersionEnabledTasks                                                       = "version=%d enabled=%t tasks=%s"
	oneText                                                                      = "1"
	sourceOfficial                                                               = "official"
	sourceOfficialAPI                                                            = "official-api"
	test2                                                                        = "2"
	test20261211                                                                 = "2026-12-11"
	test3                                                                        = "3"
	test4                                                                        = "4"
	testA                                                                        = "a"
	testAB                                                                       = "a/b"
	testAaa                                                                      = "aaa"
	testAfterRepo                                                                = "after/repo"
	testAfterRepo2                                                               = "After/Repo"
	testAliceTOOL                                                                = "ALICE/TOOL"
	testAliceTool                                                                = "alice/tool"
	testAttachmentFallback                                                       = "attachment_fallback"
	testB                                                                        = "b"
	testBeforeRepo                                                               = "before/repo"
	testDelayed                                                                  = "delayed"
	testExampleProject                                                           = "Example/Project"
	testExampleProject2                                                          = "example/project"
	testLegacy                                                                   = "legacy"
	testMetadata                                                                 = "metadata"
	testMetadataFailed                                                           = "metadata_failed"
	testNew                                                                      = "new"
	testOR                                                                       = "o/r"
	testOR2                                                                      = "O/R"
	testOld                                                                      = "old"
	testRecycledPath                                                             = "recycled path"
	testReturn                                                                   = "return"
	testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaCreateDownloadHistory = "CREATE TABLE download_history (legacy TEXT); PRAGMA user_version=1;"
	testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaPragmaUserVersion99   = "PRAGMA user_version=99"
	testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaSelectSqliteMaster    = "SELECT COUNT(*) FROM sqlite_master WHERE name='library_entries'"
	testSQLMigrateV1AndReopenPragmaSettings                                      = `PRAGMA user_version=1;
 INSERT INTO settings VALUES ('attachment_fallback',CAST('true' AS BLOB));
 INSERT INTO tasks VALUES ('old',CAST('{"State":"Completed"}' AS BLOB));`
	testSQLMigrateV2PreservesHistoryInsertLibraryEntries = `
	INSERT INTO library_entries(id,repo,added_at) VALUES(1,'o/r',1);
	INSERT INTO download_history(task_id,entry_id,path,tag,size,source,verified,updated_at,sha256,digest_source,final_sha256)
	VALUES('old',1,'app.zip','v1',42,'official',0,'','','','');
	PRAGMA user_version=2;`
	testSameRepository = "same repository"
	testTestTest       = "test/test"
	testV1             = "v1"
	testV2             = "v2"
	testXZip           = "x.zip"
	testYZip           = "y.zip"
)

// store_test.go
const (
	emptyString                            = ""
	envStoreTESTExpect                     = "GHD_STORE_TEST_EXPECT="
	envStoreTESTExpectStoreLockChild       = "GHD_STORE_TEST_EXPECT"
	envStoreTESTPATH                       = "GHD_STORE_TEST_PATH="
	envStoreTESTPATHStoreLockChild         = "GHD_STORE_TEST_PATH"
	msgChild                               = "child: %s %v"
	msgLostDurableSetting                  = "lost durable setting: %v %v"
	msgSecondProcessObtainedWriteOwnership = "second process obtained write ownership"
	msgSubprocessHelper                    = "subprocess helper"
	testBlocked                            = "blocked"
	testN                                  = "n"
	testOpen                               = "open"
	testSample                             = "sample"
	testTestRunTestStoreLockChild          = "-test.run=^TestStoreLockChild$"
)
