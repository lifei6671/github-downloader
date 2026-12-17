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

// Shared values
const (
	fourthIndex = 3
	secondIndex = 1
	singleItem  = 1
	thirdIndex  = 2
)

// Test inputs and expectations
const (
	sampleBytes42  = 42
	sampleCount0   = 0
	sampleCount1   = 1
	sampleCount2   = 2
	sampleCount3   = 3
	sampleCount4   = 4
	sampleCount5   = 5
	sampleCount7   = 7
	sampleCount8   = 8
	sampleCount41  = 41
	sampleCount42  = 42
	sampleCount80  = 80
	sampleCount99  = 99
	sampleCount101 = 101
	sampleCount102 = 102
	sampleCount103 = 103
	sampleCount123 = 123
	sampleCount456 = 456
	sampleID1      = 1
	sampleID2      = 2
	sampleID3      = 3
	sampleID8      = 8
	sampleID12     = 12
	sampleID23     = 23
	sampleID42     = 42
	sampleID45     = 45
	testHours2     = 2
	wantCount0     = 0
	wantCount1     = 1
	wantCount2     = 2
	wantCount4     = 4
	wantCount5     = 5
	wantCount7     = 7
)
