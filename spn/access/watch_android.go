//go:build android

package access

import "github.com/safing/portmaster/service/mgr"

// AccountChanged returns a channel that is signaled once on the next account
// update.
func AccountChanged() <-chan struct{} {
	changed := make(chan struct{}, 1)
	module.EventAccountUpdate.AddCallback("notify account change", func(*mgr.WorkerCtx, struct{}) (bool, error) {
		select {
		case changed <- struct{}{}:
		default:
		}
		return true, nil
	})
	return changed
}

// WatchAccount calls fn on every account update.
func WatchAccount(fn func()) {
	module.EventAccountUpdate.AddCallback("watch account change", func(*mgr.WorkerCtx, struct{}) (bool, error) {
		fn()
		return false, nil
	})
}
