//go:build android

package netquery

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/netquery/orm"
	"github.com/safing/portmaster/service/network"
)

const (
	reconcileEvery = 30 * time.Second
	reconcileBatch = 400 // IDs per UPDATE statement
)

var (
	lastReconcile time.Time

	// processKeyPrefix matches the process key of a row ID, which is "uid-<uid>"
	// for apps and "<pid>-<createdAt>" for special processes.
	processKeyPrefix = regexp.MustCompile(`^(uid-\d+|-?\d+-\d+)-`)
)

// reconcileActive ends active rows whose connection is gone or has ended. The
// final update of a connection is lost if the feed is full.
func reconcileActive(ctx context.Context, db *Database) {
	if time.Since(lastReconcile) < reconcileEvery {
		return
	}
	lastReconcile = time.Now()

	var rows []struct {
		ID string `sqlite:"id"`
	}
	// Check IP connections only, as DNS requests are saved as already ended.
	if err := db.Execute(ctx, "SELECT id FROM main.connections WHERE active = TRUE AND type = 'ip'", orm.WithResult(&rows)); err != nil {
		log.Debugf("netquery: failed to list active connections: %s", err)
		return
	}

	var stale []string
	for _, row := range rows {
		if !connectionLive(row.ID) {
			stale = append(stale, row.ID)
		}
	}
	if len(stale) == 0 {
		return
	}

	for start := 0; start < len(stale); start += reconcileBatch {
		end := min(start+reconcileBatch, len(stale))
		if err := endRows(ctx, db, stale[start:end]); err != nil {
			log.Warningf("netquery: failed to end stale connections: %s", err)
			return
		}
	}
	log.Infof("netquery: ended %d connections whose end was not recorded", len(stale))
}

func connectionLive(rowID string) bool {
	return network.ConnectionStillOpen(connIDFromRow(rowID))
}

// connIDFromRow reverts makeNqIDFromParts.
func connIDFromRow(rowID string) string {
	return rowID[len(processKeyPrefix.FindString(rowID)):]
}

func endRows(ctx context.Context, db *Database, ids []string) error {
	params := make(map[string]any, len(ids))
	names := make([]string, len(ids))
	for i, id := range ids {
		name := fmt.Sprintf(":id%d", i)
		names[i] = name
		params[name] = id
	}
	in := strings.Join(names, ", ")

	for _, table := range []string{"main.connections", "history.connections"} {
		sql := "UPDATE " + table + " SET active = FALSE, ended = COALESCE(ended, datetime('now')) " +
			"WHERE active = TRUE AND id IN (" + in + ")"
		if err := db.ExecuteWrite(ctx, sql, orm.WithNamedArgs(params)); err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
	}
	return nil
}

// repairStaleHistory ends all active history rows. It must only be called on
// start, when no connection can be active yet.
func repairStaleHistory(ctx context.Context, db *Database) {
	err := db.ExecuteWrite(ctx,
		"UPDATE history.connections SET active = FALSE, ended = COALESCE(ended, started) WHERE active = TRUE")
	if err != nil {
		log.Warningf("netquery: failed to end stale history rows: %s", err)
	}
}
