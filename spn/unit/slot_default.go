//go:build !android

package unit

import (
	"time"

	"github.com/safing/portmaster/service/mgr"
)

type slotWaitState struct{}

func waitSlot(_ *Scheduler, ticker *time.Ticker, _ *mgr.WorkerCtx, _ *time.Time) bool {
	_, ok := <-ticker.C

	return ok
}

func wakeSlotWait(_ *Scheduler) {}

func initSlotWait(_ *Scheduler) {}

func noteUnit(_ *Scheduler) {}
