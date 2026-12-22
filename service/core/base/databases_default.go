//go:build !android

package base

import (
	"path/filepath"

	_ "github.com/safing/portmaster/base/database/storage/bbolt"
	_ "github.com/safing/portmaster/base/database/storage/sqlite"
	"github.com/safing/portmaster/base/utils"
)

// coreStorageType returns the storage type to use for the core database.
func coreStorageType() string {
	// If there is an existing bbolt core database, use it instead.
	coreStorageType := DefaultDatabaseStorageType
	if utils.PathExists(filepath.Join(module.instance.DataDir(), "databases", "core", "bbolt")) {
		coreStorageType = "bbolt"
	}

	return coreStorageType
}

// cacheStorageType returns the storage type to use for the cache database.
func cacheStorageType() string {
	// If there is an existing cache bbolt database, use it instead.
	cacheStorageType := DefaultDatabaseStorageType
	if utils.PathExists(filepath.Join(module.instance.DataDir(), "databases", "cache", "bbolt")) {
		cacheStorageType = "bbolt"
	}

	return cacheStorageType
}
