//go:build android

package access

import "github.com/safing/portmaster/service/mgr"

// SubscribeAccountUpdates subscribes to account updates. Unlike a callback, the
// subscription has received an update once the call that caused it returns.
func SubscribeAccountUpdates() *mgr.EventSubscription[struct{}] {
	return module.EventAccountUpdate.Subscribe("retry connecting", 1)
}

// WatchAccount calls fn on every account update.
func WatchAccount(fn func()) {
	module.EventAccountUpdate.AddCallback("watch account change", func(*mgr.WorkerCtx, struct{}) (bool, error) {
		fn()
		return false, nil
	})
}
