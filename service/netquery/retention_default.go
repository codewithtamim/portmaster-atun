//go:build !android

package netquery

// cappedRetentionDays returns the configured days unchanged on desktop, where 0
// keeps history forever.
func cappedRetentionDays(days int64) int64 {
	return days
}

// historyPurgeQuery deletes an app's ended history rows that started before
// the retention threshold.
const historyPurgeQuery = "DELETE FROM history.connections WHERE profile = :profile AND active = FALSE AND datetime(started) < datetime(:threshold)"
