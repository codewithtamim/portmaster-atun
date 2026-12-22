//go:build android

package firewall

import "github.com/safing/portmaster/service/network"

// awaitTunnelRequest does nothing: atun hands the connection to crew directly.
func awaitTunnelRequest(_ *network.Connection) error {
	return nil
}
