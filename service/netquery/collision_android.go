//go:build android

package netquery

import (
	"fmt"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// keepSupersededHistoryRow renames an earlier history row with the same ID, so that
// it is not overwritten. The caller must hold the database lock.
func (db *Database) keepSupersededHistoryRow(values map[string]interface{}) error {
	id, hasID := values[":id"]
	started, hasStarted := values[":started"]
	if !hasID || !hasStarted {
		return nil
	}
	// The new ID may be taken if an update of the earlier connection arrives late.
	err := sqlitex.Execute(db.writeConn,
		fmt.Sprintf(
			`UPDATE OR REPLACE %s.connections SET id = id || '~' || strftime('%%s', started)
			 WHERE id = :id AND started != :started`,
			HistoryDatabase,
		),
		&sqlitex.ExecOptions{
			Named:      map[string]interface{}{":id": id, ":started": started},
			ResultFunc: func(*sqlite.Stmt) error { return nil },
		},
	)
	if err != nil {
		return fmt.Errorf("failed to keep superseded history row: %w", err)
	}
	return nil
}
