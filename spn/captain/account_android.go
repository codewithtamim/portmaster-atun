//go:build android

package captain

import (
	"sync"

	"github.com/safing/portmaster/spn/access"
)

// watchAccountOnce prevents duplicate callbacks, as the captain is started again
// every time the SPN is enabled.
var watchAccountOnce sync.Once

// watchAccountChanges triggers a health check on account updates. Otherwise, the
// SPN would continue to carry traffic after a logout until the next check. It also
// watches for events that end the wait before connecting again.
func watchAccountChanges() {
	watchAccountOnce.Do(func() {
		access.WatchAccount(triggerClientHealthCheck)
		watchRetryEvents()
	})
}
