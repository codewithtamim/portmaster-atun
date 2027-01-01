//go:build !android

package crew

import (
	"context"

	"github.com/safing/portmaster/spn/navigator"
)

type hopProfile struct{}

func fitStickiedHub(_ context.Context, _ *Tunnel, sticksTo *stickyHub) *stickyHub {
	return sticksTo
}

func publishEstablishedRoute(_ *navigator.Route, _ *navigator.Pin) {}
