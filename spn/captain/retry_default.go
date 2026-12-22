//go:build !android

package captain

import "time"

func clientRetryWait() (time.Duration, <-chan struct{}) {
	return clientRetryConnectBackoffDuration, nil
}

func clientRetryReset() {}
