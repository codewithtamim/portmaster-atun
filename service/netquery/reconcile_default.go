//go:build !android

package netquery

import "context"

func reconcileActive(context.Context, *Database) {}

func repairStaleHistory(context.Context, *Database) {}
