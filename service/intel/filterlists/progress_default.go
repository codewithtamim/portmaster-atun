//go:build !android

package filterlists

import (
	"io"
	"time"

	"github.com/safing/portmaster/service/updates"
)

func beginCacheLoad([]*updates.Artifact) {}

func endCacheLoad() {}

func countCacheBytes(r io.Reader) io.Reader { return r }

// cacheUpdatedAt returns zero to leave LastUpdatedUnix out of the record.
func cacheUpdatedAt(string, time.Time) int64 { return 0 }

func persistCache() error { return nil }
