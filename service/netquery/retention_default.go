//go:build !android

package netquery

func cappedRetentionDays(days int64) int64 {
	return days
}

const historyPurgeQuery = "DELETE FROM history.connections WHERE profile = :profile AND active = FALSE AND datetime(started) < datetime(:threshold)"
