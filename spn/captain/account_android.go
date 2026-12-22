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
// SPN would continue to carry traffic after a logout until the next check.
func watchAccountChanges() {
	watchAccountOnce.Do(func() {
		access.WatchAccount(triggerClientHealthCheck)
	})
}
