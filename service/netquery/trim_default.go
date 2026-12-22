//go:build !android

package netquery

import "context"

func trimLiveDB(context.Context, *Database) {}
