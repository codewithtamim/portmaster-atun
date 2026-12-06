//go:build android

package netquery

import (
	"fmt"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// keepSupersededHistoryRow keeps an earlier connection's history row when a
// new connection reuses its ID. The ID comes from the addresses and ports, and
// a phone reuses a local port for the same remote often enough that the new
// connection overwrote the older one and moved it to the new time. The older
// row gets its start time added to its ID, so both are kept.
//
// The caller holds the database lock.
func (db *Database) keepSupersededHistoryRow(values map[string]interface{}) error {
	id, hasID := values[":id"]
	started, hasStarted := values[":started"]
	if !hasID || !hasStarted {
		return nil
	}
	err := sqlitex.Execute(db.writeConn,
		fmt.Sprintf(
			`UPDATE %s.connections SET id = id || '~' || strftime('%%s', started)
			 WHERE id = :id AND started != :started`,
			HistoryDatabase,
		),
		&sqlitex.ExecOptions{
			Named:      map[string]interface{}{":id": id, ":started": started},
			ResultFunc: func(*sqlite.Stmt) error { return nil },
		},
	)
	if err != nil {
		return fmt.Errorf("keeping the history row a new connection replaces: %w", err)
	}
	return nil
}
