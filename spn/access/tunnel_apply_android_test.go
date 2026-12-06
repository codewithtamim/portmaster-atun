//go:build android

package access

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safing/portmaster/service/mgr"
)

// A stop that is still running when the setting turns back on must not be the
// last thing that happens: the SPN has to end up started.
func TestReconcileSPNEndsInTheWantedState(t *testing.T) {
	t.Parallel()

	var wanted atomic.Bool
	var running atomic.Bool
	stopEntered := make(chan struct{})
	releaseStop := make(chan struct{})
	var once sync.Once

	start := func(*mgr.WorkerCtx) error { running.Store(true); return nil }
	stop := func(*mgr.WorkerCtx) error {
		once.Do(func() { close(stopEntered) })
		<-releaseStop
		running.Store(false)
		return nil
	}

	done := make(chan error, 2)
	go func() { done <- reconcileSPN(nil, wanted.Load, start, stop) }()
	<-stopEntered

	// The user turns SPN back on while the stop is still working.
	wanted.Store(true)
	go func() { done <- reconcileSPN(nil, wanted.Load, start, stop) }()
	close(releaseStop)

	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("workers did not finish")
		}
	}
	if !running.Load() {
		t.Fatal("SPN was left stopped while it is wanted")
	}
}
