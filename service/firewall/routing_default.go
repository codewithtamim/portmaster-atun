//go:build !android

package firewall

import (
	"context"
	"net"

	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/spn/captain"
)

func routeActive() bool {
	return tunnelEnabled()
}

func bypassOwnConnection(ip net.IP) bool {
	if !captain.ClientReady() {
		return true
	}
	return captain.IsExcepted(ip)
}

func checkAlternateRouting(_ context.Context, _ *network.Connection) bool {
	return false
}
