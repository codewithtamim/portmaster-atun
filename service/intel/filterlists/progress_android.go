//go:build android

package filterlists

import (
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/database/storage/pebble"
	"github.com/safing/portmaster/service/updates"
)

var cacheBytesRead atomic.Int64

func beginCacheLoad(files []*updates.Artifact) {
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
		return
	}
	updater.BeginFilterListCache(total)
}

func endCacheLoad() {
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
