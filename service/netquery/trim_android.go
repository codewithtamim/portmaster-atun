//go:build android

package netquery

import (
	"context"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/netquery/orm"
)

// maxEndedLiveRows caps the ended connections kept in the in-memory live
// database, as a flood of connections would otherwise use too much memory.
const maxEndedLiveRows = 5000

func trimLiveDB(ctx context.Context, db *Database) {
	trimLiveDBTo(ctx, db, maxEndedLiveRows)
}

func trimLiveDBTo(ctx context.Context, db *Database, keep int) {
	// Get the end time of the oldest connection to keep.
	var oldest []struct {
		Ended string `sqlite:"ended"`
	}
	if err := db.Execute(
		ctx,
		"SELECT ended FROM main.connections WHERE ended IS NOT NULL ORDER BY ended DESC LIMIT 1 OFFSET :offset",
		orm.WithNamedArgs(map[string]any{":offset": keep - 1}),
		orm.WithResult(&oldest),
	); err != nil {
		log.Debugf("netquery: failed to find old live rows: %s", err)
		return
	}
	if len(oldest) == 0 {
		return
	}
	threshold, err := time.Parse(orm.SqliteTimeFormat, oldest[0].Ended)
	if err != nil {
		log.Debugf("netquery: failed to parse end time of live row: %s", err)
		return
	}

	// A fixed threshold makes sure that the bandwidth data and the connections
	// are deleted for the same rows, even if new rows are saved in between.
	if _, err := db.Cleanup(ctx, threshold); err != nil {
		log.Debugf("netquery: failed to trim old live rows: %s", err)
	}
}
