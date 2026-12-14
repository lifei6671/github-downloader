package store

import (
	"database/sql"
	"fmt"
)

// History retains the published resource snapshot even when a task is cleared.
// Local entry IDs are never reused: they also key the metadata and icon caches.
var migrations = [...]string{
	sqlCreateSettings,
	sqlCreateLibraryEntries,
	sqlAlterDownloadHistory,
	sqlCreateCategories,
	sqlCategoryAppearance,
}

func initialize(db *sql.DB) (returnErr error) {
	if _, err := db.Exec(sqlConfigureConnection); err != nil {
		return err
	}
	var version int
	if err := db.QueryRow(sqlReadSchemaVersion).Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(migrations) {
		return fmt.Errorf(errMsgUnsupportedDatabaseVersion, version)
	}
	if version == len(migrations) {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	for ; version < len(migrations); version++ {
		if _, err := tx.Exec(migrations[version]); err != nil {
			return fmt.Errorf(errMsgMigrateToSchema, version+1, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(sqlSetSchemaVersion, version)); err != nil {
		return err
	}
	return tx.Commit()
}
