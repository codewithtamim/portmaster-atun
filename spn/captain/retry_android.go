//go:build android

package captain

import (
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/spn/access"
)

// signedOutRetryLimit caps the wait while nobody is signed in, so a missed
// account event does not leave the client parked for good.
const signedOutRetryLimit = 10 * time.Minute

// clientRetryWait returns how long to wait before connecting again, and a
// channel that ends the wait early. On Android the SPN stays the routing
// target after sign-out, so without an account there is nothing to retry
// until someone signs in: the client waits for the account to change
// instead of waking the phone every few seconds.
func clientRetryWait() (time.Duration, <-chan struct{}) {
	user, err := access.GetUser()
	if err == nil && user.IsLoggedIn() {
		// Signed in: back off while connecting keeps failing, and try at once
		// when the uplink changes, which is when a lost network comes back.
		return connectRetryDelay(int(clientRetryFailures.Add(1)) - 1), uplinkChanged()
	}
	return signedOutRetryLimit, access.AccountChanged()
}

// clientRetryFailures counts the failed connects in a row.
var clientRetryFailures atomic.Int32

// clientRetryReset ends the backoff once the client is connected.
func clientRetryReset() {
	clientRetryFailures.Store(0)
}

// connectRetryMax caps the wait between connects, so a phone with no network
// does not dial every hub every few seconds for as long as that lasts.
const connectRetryMax = 5 * time.Minute

// connectRetryDelay is the wait after the given number of failed connects in a
// row: the base wait, doubled each time up to connectRetryMax.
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
