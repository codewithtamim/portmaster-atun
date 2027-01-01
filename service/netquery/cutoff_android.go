//go:build android

package netquery

import (
	"context"
	"fmt"
	"time"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/safing/portmaster/service/netquery/orm"
)

// installHistoryCutoff keeps late updates from saving cleared connections again.
// The caller must hold the database lock.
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

// recordHistoryCutoff saves the current time as the history cutoff of the given
// profile, or of all profiles if profileID is empty.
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
