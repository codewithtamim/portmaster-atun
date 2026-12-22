//go:build android

package captain

import (
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/spn/access"
)

// signedOutRetryLimit is the maximum wait while logged out, in case an account
// update is missed.
const signedOutRetryLimit = 10 * time.Minute

// clientRetryWait returns the delay before connecting again and a channel that ends it
// early. While logged out, it waits for an account update.
func clientRetryWait() (time.Duration, <-chan struct{}) {
	user, err := access.GetUser()
	if err == nil && user.IsLoggedIn() {
		return connectRetryDelay(int(clientRetryFailures.Add(1)) - 1), networkReturned()
	}
	return signedOutRetryLimit, access.AccountChanged()
}

var clientRetryFailures atomic.Int32

func clientRetryReset() {
	clientRetryFailures.Store(0)
}

const connectRetryMax = 5 * time.Minute

// connectRetryDelay doubles the delay with every failure, up to connectRetryMax.
func connectRetryDelay(failures int) time.Duration {
	delay := clientRetryConnectBackoffDuration
	for i := 0; i < failures && delay < connectRetryMax; i++ {
		delay *= 2
	}
	if delay > connectRetryMax {
		return connectRetryMax
	}
	return delay
}
