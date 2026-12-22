//go:build !android

package netquery

import "context"

func (db *Database) installHistoryCutoff() error { return nil }

func (db *Database) recordHistoryCutoff(context.Context, string) error { return nil }
