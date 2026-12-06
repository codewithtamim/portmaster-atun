//go:build android

package netquery

import (
	"context"
	"fmt"
	"time"

	"github.com/safing/portmaster/service/netquery/orm"
	"zombiezen.com/go/sqlite/sqlitex"
)

// installHistoryCutoff makes a cleared history stay cleared.
//
// A clear empties the history table, but a connection that ended around then
// is saved to it again by a later update, so rows from before the clear came
// back, and survived a restart. The clear now records when it happened, and a
// trigger refuses any row that started before that time. Connections that
// start afterwards are not affected.
//
// The caller holds db.l.
func (db *Database) installHistoryCutoff() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS history.history_cutoff (
			profile TEXT PRIMARY KEY,
			before TEXT NOT NULL
		)`,
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS history.%[1]s_cutoff
			BEFORE INSERT ON %[1]s
			WHEN EXISTS (
				SELECT 1 FROM history_cutoff c
				WHERE (c.profile = '' OR c.profile = NEW.profile)
				AND datetime(NEW.started) < datetime(c.before)
			)
			BEGIN
				SELECT RAISE(IGNORE);
			END`, db.Schema.Name),
	}
	for _, stmt := range statements {
		if err := sqlitex.ExecuteTransient(db.writeConn, stmt, nil); err != nil {
			return fmt.Errorf("failed to set up the history cutoff: %w", err)
		}
	}
	return nil
}

// recordHistoryCutoff notes that the history of profileID, or of every app when
// it is empty, was cleared now.
func (db *Database) recordHistoryCutoff(ctx context.Context, profileID string) error {
	return db.ExecuteWrite(ctx,
		"INSERT INTO history.history_cutoff (profile, before) VALUES (:profile, :before) "+
			"ON CONFLICT(profile) DO UPDATE SET before = :before",
		orm.WithNamedArgs(map[string]any{
			":profile": profileID,
			":before":  time.Now().UTC().Format(orm.SqliteTimeFormat),
		}),
	)
}
