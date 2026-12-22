//go:build android

package netquery

const maxRetentionDays int64 = 30

// cappedRetentionDays limits the retention to maxRetentionDays, also if history
// should be kept forever (0), as storage is limited on phones.
func cappedRetentionDays(days int64) int64 {
	if days <= 0 || days > maxRetentionDays {
		return maxRetentionDays
	}
	return days
}

// historyPurgeQuery also deletes active connections, as their end may not have been
// recorded. Wrapping started in datetime() would skip its index.
const historyPurgeQuery = "DELETE FROM history.connections WHERE profile = :profile AND started < datetime(:threshold)"
