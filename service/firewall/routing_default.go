//go:build !android

package firewall

import (
	"context"

	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/spn/captain"
)

func routeActive() bool {
	return tunnelEnabled()
}

func bypassOwnConnection(conn *network.Connection) bool {
	if !captain.ClientReady() {
		return true
	}
	return captain.IsExcepted(conn.Entity.IP)
}

func checkAlternateRouting(_ context.Context, _ *network.Connection) bool {
	return false
}
