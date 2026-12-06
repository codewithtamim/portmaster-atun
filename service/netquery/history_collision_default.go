//go:build !android

package netquery

// keepSupersededHistoryRow does nothing: a connection with the same ID as an
// earlier one replaces its history row, as upstream does.
func (db *Database) keepSupersededHistoryRow(map[string]interface{}) error { return nil }
