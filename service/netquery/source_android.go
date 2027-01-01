//go:build android

package netquery

import "fmt"

// platformSource takes connections that are in both databases only from history.
// Selecting them by ID is much faster than comparing whole rows with UNION.
func platformSource(databases []DatabaseName, whereClause string) string {
	if len(databases) != 2 || !hasBoth(databases) {
		return ""
	}
	liveOnly := "WHERE id NOT IN (SELECT id FROM history.connections)"
	if whereClause != "" {
		liveOnly = whereClause + " AND id NOT IN (SELECT id FROM history.connections)"
	}
	return fmt.Sprintf(
		"SELECT * FROM %s.connections %s UNION ALL SELECT * FROM %s.connections %s",
		HistoryDatabase, whereClause, LiveDatabase, liveOnly,
	)
}

func hasBoth(databases []DatabaseName) bool {
	var live, history bool
	for _, db := range databases {
		switch db {
		case LiveDatabase:
			live = true
		case HistoryDatabase:
			history = true
		}
	}
	return live && history
}
