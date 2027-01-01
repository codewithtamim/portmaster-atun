//go:build android

package netquery

import (
	"sync/atomic"
	"time"
)

const (
	cleanerIntervalAwake  = 10 * time.Second
	cleanerIntervalAsleep = time.Minute
)

var cleanerAsleep atomic.Bool

// SetSleep slows the live database cleaner while the screen is off.
func (nq *NetQuery) SetSleep(enabled bool) {
	cleanerAsleep.Store(enabled)
}

func liveCleanerInterval() time.Duration {
	return cleanerIntervalFor(cleanerAsleep.Load())
}

func cleanerIntervalFor(asleep bool) time.Duration {
	if asleep {
		return cleanerIntervalAsleep
	}
	return cleanerIntervalAwake
}
