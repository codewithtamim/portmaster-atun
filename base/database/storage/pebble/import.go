//go:build android

package pebble

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	crdb "github.com/cockroachdb/pebble/v2"

	"github.com/safing/portmaster/base/database/query"
	"github.com/safing/portmaster/base/database/storage"
)

// ErrImportTarget is returned when Import would write into an existing database.
var ErrImportTarget = errors.New("pebble: import target already holds a database")

// Import copies all valid records of src to a new database at location. After an
// error, the caller must delete the incomplete new database.
func Import(name, location string, src storage.Interface) (copied int, err error) {
	if _, statErr := os.Stat(filepath.Join(location, "db")); statErr == nil {
		return 0, ErrImportTarget
	}

	dst, err := open(name, location, crdb.NoSync)
	if err != nil {
		return 0, fmt.Errorf("open target: %w", err)
	}
	defer func() {
		if closeErr := dst.Shutdown(); err == nil && closeErr != nil {
			err = fmt.Errorf("close target: %w", closeErr)
		}
	}()

	it, err := src.Query(query.New(name+":"), true, true)
	if err != nil {
		return 0, fmt.Errorf("query source: %w", err)
	}

	batch, errs := dst.PutMany(false)
	for r := range it.Next {
		batch <- r
		copied++
	}
	close(batch)
	if putErr := <-errs; putErr != nil {
		return copied, fmt.Errorf("write target: %w", putErr)
	}
	if queryErr := it.Err(); queryErr != nil {
		return copied, fmt.Errorf("read source: %w", queryErr)
	}

	// Flush to disk, as the writes were not synced.
	if err := dst.db.Flush(); err != nil {
		return copied, fmt.Errorf("flush target: %w", err)
	}

	return copied, nil
}
