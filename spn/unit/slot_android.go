//go:build android

package unit

import (
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/service/mgr"
)

// idleParkAfter is how long there must be no new units before the slot ticker is
// parked. Every tick costs battery, even if there is nothing to schedule.
const idleParkAfter = 100 * time.Millisecond

type slotWaitState struct {
	wake     chan struct{}
	lastUnit atomic.Int64
	started  atomic.Int64
	parked   atomic.Bool
}

func initSlotWait(s *Scheduler) {
	s.idle.wake = make(chan struct{}, 1)
	s.idle.started.Store(time.Now().UnixNano())
}

func noteUnit(s *Scheduler) {
	s.idle.lastUnit.Store(time.Now().UnixNano())
	wakeSlotWait(s)
}

func wakeSlotWait(s *Scheduler) {
	if s.idle.parked.CompareAndSwap(true, false) {
		select {
		case s.idle.wake <- struct{}{}:
		default:
		}
	}
}

func shouldPark(s *Scheduler, st *slotWaitState) bool {
	if s.stopping.IsSet() {
		return false
	}
	// Units waiting for a slot need the scheduler to continue.
	if s.clearanceUpTo.Load() < s.currentUnitID.Load() {
		return false
	}
	last := st.lastUnit.Load()
	if last == 0 {
		last = st.started.Load()
	}

	return time.Since(time.Unix(0, last)) >= idleParkAfter
}

// waitSlot blocks until the next half-slot is due. The ticker is parked while
// there is nothing to schedule.
func waitSlot(s *Scheduler, ticker *time.Ticker, ctx *mgr.WorkerCtx, slotStartedAt *time.Time) bool {
	st := &s.idle

	// Check again after setting parked, as a new unit may have arrived in between.
	if shouldPark(s, st) && st.parked.CompareAndSwap(false, true) {
		if shouldPark(s, st) {
			ticker.Stop()
			select {
			case <-st.wake:
				ticker.Reset(s.config.SlotDuration / 2)
				// Do not count the parked time as slot duration.
				*slotStartedAt = time.Now()
			case <-ctx.Done():
				return true
			}
		} else if !st.parked.CompareAndSwap(true, false) {
			// The new unit already sends a wake signal. Consume it, or it would end
			// the next park immediately.
			<-st.wake
		}
	}

	_, ok := <-ticker.C

	return ok
}
