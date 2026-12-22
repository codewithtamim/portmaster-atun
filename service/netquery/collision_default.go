//go:build !android

package netquery

func (db *Database) keepSupersededHistoryRow(map[string]interface{}) error { return nil }
