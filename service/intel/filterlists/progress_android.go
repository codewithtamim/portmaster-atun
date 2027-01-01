//go:build android

package filterlists

import (
	"context"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/safing/portmaster/base/database/storage/pebble"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/updates"
)

var cacheBytesRead atomic.Int64

var (
	listUpdateRunning   atomic.Bool
	listUpdateRequested atomic.Bool
)

// runListUpdate runs performUpdate, and again if another update was requested
// meanwhile, as new files may have been installed after it looked for them.
func runListUpdate(ctx context.Context) (err error) {
	listUpdateRequested.Store(true)
	// Check again after unlocking, or a request made just before would be lost.
	for listUpdateRequested.Load() && listUpdateRunning.CompareAndSwap(false, true) {
		func() {
			defer listUpdateRunning.Store(false)
			if listUpdateRequested.Swap(false) {
				err = performUpdate(ctx)
			}
		}()
	}
	if errors.Is(err, syscall.ENOSPC) {
		// Do not return the error, or it is retried at once. The updater requests the
		// next pass when there is enough storage.
		log.Warningf("intel/filterlists: import is waiting for free storage: %s", err)
		return nil
	}
	return err
}

func beginCacheLoad(files []*updates.Artifact) error {
	var total int64
	for _, file := range files {
		if file == nil {
			continue
		}
		info, err := os.Stat(file.Path())
		if err != nil {
			continue
		}
		total += info.Size()
	}
	cacheBytesRead.Store(0)
	updater := intelUpdater()
	if updater == nil {
		return nil
	}
	if err := updater.CheckImportStorage(total); err != nil {
		return err
	}
	updater.BeginFilterListCache(total)
	return nil
}

func endCacheLoad() {
	if listUpdateRequested.Load() {
		// The next pass follows at once and ends the import.
		return
	}
	updater := intelUpdater()
	if updater == nil {
		return
	}
	updater.EndFilterListCache()
}

func noteCacheBytes(n int64) {
	if n <= 0 {
		return
	}
	done := cacheBytesRead.Add(n)
	updater := intelUpdater()
	if updater == nil {
		return
	}
	updater.NoteFilterListCache(done)
}

func intelUpdater() *updates.Updater {
	if module == nil || module.instance == nil {
		return nil
	}
	return module.instance.IntelUpdates()
}

type cacheProgressReader struct {
	r io.Reader
}

func (c cacheProgressReader) Read(p []byte) (int, error) {
	if updater := intelUpdater(); updater != nil {
		if err := updater.CheckRunningImport(); err != nil {
			return 0, err
		}
	}
	n, err := c.r.Read(p)
	if n > 0 {
		noteCacheBytes(int64(n))
	}
	return n, err
}

func countCacheBytes(r io.Reader) io.Reader {
	return cacheProgressReader{r: r}
}

// cacheUpdatedAt returns when the lists last changed. Importing the same version
// again keeps the previous time.
func cacheUpdatedAt(ver string, now time.Time) int64 {
	if prev, err := loadCacheVersionRecord(); err == nil && prev.Version == ver && prev.LastUpdatedUnix > 0 {
		return prev.LastUpdatedUnix
	}
	return now.Unix()
}

// persistCache syncs the cache database to disk, as it does not sync single
// writes. Otherwise, the version record is lost if Android kills the process.
func persistCache() error {
	return pebble.Sync("cache")
}
