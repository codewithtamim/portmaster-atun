//go:build android

package netquery

import (
	"context"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/netquery/orm"
)

const compactFreePages = 1024 // 4 KiB each

// compactLiveDB releases the memory of deleted rows, which SQLite otherwise
// keeps on the free list of the in-memory database. It also compacts the history, as
// it runs after every pass of the live database cleaner.
func compactLiveDB(ctx context.Context, db *Database) {
	compactHistory(ctx, db)

	var free []struct {
		Count int `sqlite:"freelist_count"`
	}
	if err := db.Execute(
		ctx,
		"PRAGMA main.freelist_count;",
		orm.WithTransient(),
		orm.WithResult(&free),
	); err != nil || len(free) != 1 {
		return
	}
	if free[0].Count < compactFreePages {
		return
	}

	if err := db.ExecuteWrite(ctx, "VACUUM main;"); err != nil {
		// VACUUM fails while a reader is active. The next cleaner run tries again.
		log.Debugf("netquery: failed to compact live db: %s", err)
		return
	}
	log.Debugf("netquery: compacted live db, released %d free pages", free[0].Count)
}
