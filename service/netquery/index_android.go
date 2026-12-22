//go:build android

package netquery

func platformIndexes() []string {
	return []string{
		`CREATE INDEX IF NOT EXISTS %sstarted_index ON %s (started)`,
		`CREATE INDEX IF NOT EXISTS %sactive_index ON %s (active) WHERE active = TRUE`,
	}
}
