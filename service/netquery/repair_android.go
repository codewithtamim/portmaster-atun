//go:build android

package netquery

import (
	"os"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/safing/portmaster/base/log"
)

// repairHistoryFile deletes a damaged history database, as the engine would
// otherwise fail to start.
func repairHistoryFile(historyFile string) {
	// Earlier versions kept the damaged file, out of reach of clearing the history.
	_ = os.Remove(historyFile + ".corrupt")

	if _, err := os.Stat(historyFile); err != nil {
		return
	}

	conn, err := sqlite.OpenConn(historyFile, sqlite.OpenReadOnly)
	if err == nil {
		defer conn.Close() //nolint:errcheck
		err = sqlitex.ExecuteTransient(conn, "SELECT count(*) FROM sqlite_master;", nil)
	}
	if err == nil {
		return
	}

	// Keep the file on all other errors, as they may be temporary.
	switch sqlite.ErrCode(err).ToPrimary() { //nolint:exhaustive
	case sqlite.ResultNotADB, sqlite.ResultCorrupt:
	default:
		return
	}

	log.Warningf("netquery: history database is damaged (%s); starting with an empty history", err)
	if err := os.Remove(historyFile); err != nil {
		log.Errorf("netquery: failed to delete the damaged history database: %s", err)
	}
	_ = os.Remove(historyFile + "-wal")
	_ = os.Remove(historyFile + "-shm")
}
