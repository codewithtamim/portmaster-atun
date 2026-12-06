//go:build android

package access

import (
	"testing"
	"time"
)

// A sign-out must reach the watcher at once and at every later account change,
// not only the first.
func TestWatchAccountReportsEveryChange(t *testing.T) {
	calls := make(chan struct{}, 4)
	WatchAccount(func() { calls <- struct{}{} })

	for i := 0; i < 2; i++ {
		module.EventAccountUpdate.Submit(struct{}{})
		select {
		case <-calls:
		case <-time.After(2 * time.Second):
			t.Fatalf("change %d was not reported", i+1)
		}
	}
}
