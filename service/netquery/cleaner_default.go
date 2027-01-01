//go:build !android

package netquery

import "time"

func liveCleanerInterval() time.Duration { return 10 * time.Second }
