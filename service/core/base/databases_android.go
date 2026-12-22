//go:build android

package base

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/safing/portmaster/base/database/storage/bbolt"
	"github.com/safing/portmaster/base/database/storage/pebble"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils"
)

func init() {
	DefaultDatabaseStorageType = "pebble"

	// Do not sync every cached DNS answer, as all cached data can be fetched again.
	pebble.UnsyncedDatabases["cache"] = true
}

// coreStorageType returns the storage type to use for the core database.
func coreStorageType() string {
	return migratedStorageType("core")
}

// cacheStorageType returns the storage type to use for the cache database.
func cacheStorageType() string {
	return migratedStorageType("cache")
}

// migratedStorageType migrates an existing bbolt database to pebble. If that fails,
// bbolt is used until the next start.
func migratedStorageType(name string) string {
	dbDir := filepath.Join(module.instance.DataDir(), "databases", name)
	bboltDir := filepath.Join(dbDir, "bbolt")
	pebbleDir := filepath.Join(dbDir, "pebble")

	if !utils.PathExists(filepath.Join(bboltDir, "db.bbolt")) {
		return "pebble"
	}
	if utils.PathExists(filepath.Join(pebbleDir, "db")) {
		// The last migration finished, but did not remove the bbolt database.
		removeOldBBolt(name, bboltDir)
		return "pebble"
	}

	copied, err := migrateToPebble(name, bboltDir, pebbleDir)
	if err != nil {
		log.Errorf("base: failed to migrate %s database to pebble, using bbolt until the next start: %s", name, err)
		return "bbolt"
	}
	log.Infof("base: migrated %d records of the %s database from bbolt to pebble", copied, name)
	removeOldBBolt(name, bboltDir)
	return "pebble"
}

// migrateToPebble copies the bbolt database to a new pebble database. It is only
// moved to pebbleDir when complete.
func migrateToPebble(name, bboltDir, pebbleDir string) (int, error) {
	tmpDir := pebbleDir + ".migrating"
	// Remove an incomplete copy of a previous migration.
	if err := os.RemoveAll(tmpDir); err != nil {
		return 0, fmt.Errorf("clear %s: %w", tmpDir, err)
	}

	src, err := bbolt.NewBBolt(name, bboltDir)
	if err != nil {
		return 0, fmt.Errorf("open bbolt: %w", err)
	}
	copied, err := pebble.Import(name, tmpDir, src)
	if closeErr := src.Shutdown(); err == nil && closeErr != nil {
		err = fmt.Errorf("close bbolt: %w", closeErr)
	}
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return copied, err
	}

	// Remove the directory if it exists without a database.
	if err := os.RemoveAll(pebbleDir); err != nil {
		return copied, fmt.Errorf("clear %s: %w", pebbleDir, err)
	}
	if err := os.Rename(tmpDir, pebbleDir); err != nil {
		return copied, fmt.Errorf("move pebble into place: %w", err)
	}
	return copied, nil
}

func removeOldBBolt(name, dir string) {
	if err := os.RemoveAll(dir); err != nil {
		log.Warningf("base: failed to remove migrated bbolt %s database: %s", name, err)
	}
}
