//go:build android

package netquery

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/netquery/orm"
)

const (
	compactHistoryRetry    = 10 * time.Second // doubles with every failure
	compactHistoryMaxRetry = time.Hour
)

// Only the live database cleaner uses these.
var (
	historyRetry        time.Duration
	nextHistoryCompact  time.Time
	historyNotTruncated bool
)

// compactHistory gives the space of deleted history rows back to the system. A
// running query can make it fail, so a later cleaner run tries again.
func compactHistory(ctx context.Context, db *Database) {
	if time.Now().Before(nextHistoryCompact) {
		return
	}
	err := compactHistoryDB(ctx, db, module.instance.DataDir())
	switch {
	case err == nil:
		historyRetry = 0
		return
	case ctx.Err() != nil:
		return
	}
	historyRetry = min(max(2*historyRetry, compactHistoryRetry), compactHistoryMaxRetry)
	nextHistoryCompact = time.Now().Add(historyRetry)
	log.Warningf("netquery: failed to compact the history, next try in %s: %s", historyRetry, err)
}

func compactHistoryDB(ctx context.Context, db *Database, dataDir string) error {
	vacuumed, err := vacuumAttachedHistory(ctx, db, dataDir)
	if err != nil {
		return err
	}
	if vacuumed {
		historyNotTruncated = true
	}
	if !historyNotTruncated {
		return nil
	}

	// The file only shrinks when the write-ahead log is written back to it.
	var result []struct {
		Busy int `sqlite:"busy"`
	}
	if err := db.ExecuteWrite(ctx, "PRAGMA history.wal_checkpoint(TRUNCATE);", orm.WithTransient(), orm.WithResult(&result)); err != nil {
		return fmt.Errorf("checkpoint: %w", err)
	}
	if len(result) == 1 && result[0].Busy != 0 {
		return errors.New("checkpoint: database is busy")
	}
	historyNotTruncated = false
	return nil
}

// vacuumAttachedHistory rewrites the history without its free pages, if they are at
// least a quarter of it. Writers wait meanwhile, so it is not done for less.
func vacuumAttachedHistory(ctx context.Context, db *Database, dataDir string) (bool, error) {
	free, err := historyPragma(ctx, db, "freelist_count")
	if err != nil {
		return false, err
	}
	pages, err := historyPragma(ctx, db, "page_count")
	if err != nil {
		return false, err
	}
	pageSize, err := historyPragma(ctx, db, "page_size")
	if err != nil {
		return false, err
	}
	if free < compactFreePages || free*4 < pages {
		return false, nil
	}

	// The remaining rows are written twice, to a temporary file and to the log. Leave
	// room for the other databases too, but let a nearly empty history always pass.
	need := 3 * (pages - free) * pageSize
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dataDir, &fs); err == nil && int64(fs.Bavail)*int64(fs.Bsize) < need {
		log.Debugf("netquery: not compacting the history, as it needs %d bytes of free storage", need)
		return false, nil
	}

	started := time.Now()
	if err := db.ExecuteWrite(ctx, "VACUUM history;", orm.WithTransient()); err != nil {
		return false, fmt.Errorf("vacuum: %w", err)
	}
	log.Infof("netquery: compacted the history from %d to %d pages in %s",
		pages, pages-free, time.Since(started).Round(time.Millisecond))
	return true, nil
}

func historyPragma(ctx context.Context, db *Database, name string) (int64, error) {
	var result []map[string]any
	if err := db.Execute(ctx, "PRAGMA history."+name+";", orm.WithTransient(), orm.WithResult(&result)); err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	if len(result) != 1 {
		return 0, fmt.Errorf("%s: got %d rows", name, len(result))
	}
	value, ok := result[0][name].(int)
	if !ok {
		return 0, fmt.Errorf("%s: got %T", name, result[0][name])
	}
	return int64(value), nil
}
