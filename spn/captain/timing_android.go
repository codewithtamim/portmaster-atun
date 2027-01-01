//go:build android

package captain

import "time"

func init() {
	// Reduce radio wakeups, but stay below typical TCP timeouts of mobile NATs.
	clientHealthCheckTickDuration = 3 * time.Minute
}
