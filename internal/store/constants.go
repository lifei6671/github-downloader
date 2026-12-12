package store

// Errors
const (
	errMsgDataDirectoryIsAlreadyOpenOrUnavailableUseDataDir = "data directory is already open or unavailable; use --data-dir for another instance: %w"
	errMsgGitHubRepositoryIdentityChanged                   = "GitHub repository identity changed"
	errMsgInitializeDatabase                                = "initialize database: %w"
	errMsgMigrateToSchema                                   = "migrate to schema %d: %w"
	errMsgMissingGitHubRepositoryID                         = "missing GitHub repository ID"
	errMsgRollBackTransaction                               = "roll back transaction: %w"
	errMsgUnsupportedDatabaseVersion                        = "unsupported database version %d"
)

// library.go
const (
	pathReleaseRepository = "release_repository/"
)

// lock_windows.go
const (
	kernelDLL      = "kernel32.dll"
	textLockFileEx = "LockFileEx"
)

// store.go
const (
	extLock      = ".lock"
	sqliteDriver = "sqlite"
)
