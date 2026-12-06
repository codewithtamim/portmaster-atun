//go:build !android

package firewall

import (
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/spn/crew"
	"github.com/safing/portmaster/spn/sluice"
)

// Desktop path. OS redirects to sluice.
func awaitTunnelRequest(conn *network.Connection) error {
	return sluice.AwaitRequest(conn, crew.HandleSluiceRequest)
}

// spnDownGoesDirect is false: desktop always blocks while the SPN is not ready.
func spnDownGoesDirect() bool { return false }

// spnNotReady keeps the upstream behavior: the connection fails.
func spnNotReady(conn *network.Connection) {
	conn.Failed("SPN not ready for tunneling", "")
}
