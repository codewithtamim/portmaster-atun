//go:build !android

package filterlists

import (
	"context"
	"io"
	"time"

	"github.com/safing/portmaster/service/updates"
)

func runListUpdate(ctx context.Context) error { return performUpdate(ctx) }

func beginCacheLoad([]*updates.Artifact) error { return nil }

func endCacheLoad() {}

func countCacheBytes(r io.Reader) io.Reader { return r }

// cacheUpdatedAt returns zero to leave LastUpdatedUnix out of the record.
func cacheUpdatedAt(string, time.Time) int64 { return 0 }

func persistCache() error { return nil }
