//go:build android

package atun

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/log"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

var (
	bandwidthAsleep atomic.Bool
	bandwidthWake   = make(chan struct{}, 1)
)

// SetBandwidthSleep switches the bandwidth worker to its sleep interval and back.
func SetBandwidthSleep(enabled bool) {
	if bandwidthAsleep.Swap(enabled) == enabled {
		return
	}
	select {
	case bandwidthWake <- struct{}{}:
	default:
	}
}

// BandwidthStatsWorker reports the byte totals of all flows.
func BandwidthStatsWorker(ctx context.Context, collectInterval, sleepInterval time.Duration, bandwidthUpdates chan *pmpacket.BandwidthUpdate) error {
	interval := func() time.Duration {
		if bandwidthAsleep.Load() {
			return sleepInterval
		}
		return collectInterval
	}

	timer := time.NewTimer(interval())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-bandwidthWake:
		case <-timer.C:
			if !reportBandwidth(ctx, bandwidthUpdates) {
				return nil
			}
		}
		timer.Reset(interval())
	}
}

func reportBandwidth(ctx context.Context, bandwidthUpdates chan *pmpacket.BandwidthUpdate) bool {
	// With an empty queue, the connections have the totals of all earlier updates.
	upToDate := len(bandwidthUpdates) == 0
	queueFull := false

	for _, f := range flows.all() {
		// Read closed before the counters, or the last bytes before a close are lost.
		f.mu.Lock()
		closed := f.closed
		received, sent := f.rx.Load(), f.tx.Load()
		lastReceived, lastSent := f.reportedRx.Load(), f.reportedTx.Load()
		f.mu.Unlock()

		changed := received != lastReceived || sent != lastSent
		if changed && !queueFull {
			update := &pmpacket.BandwidthUpdate{
				ConnID:        f.id,
				BytesReceived: received,
				BytesSent:     sent,
				Method:        pmpacket.Absolute,
			}

			select {
			case bandwidthUpdates <- update:
				f.reportedRx.Store(received)
				f.reportedTx.Store(sent)
			case <-ctx.Done():
				return false
			default:
				log.Warningf("atun: bandwidth update queue is full, skipping the rest of this batch")
				queueFull = true
			}
		}

		// Keep the totals for a new flow with the same ID until the connection has them. If the queue
		// is full, remove the flow anyway, or the retired list grows without bound.
		if closed && ((upToDate && !changed) || queueFull) {
			flows.removeRetired(f)
		}
	}

	return true
}
