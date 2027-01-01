//go:build !android

package firewall

import (
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/spn/crew"
	"github.com/safing/portmaster/spn/sluice"
)

func awaitTunnelRequest(conn *network.Connection) error {
	return sluice.AwaitRequest(conn, crew.HandleSluiceRequest)
}

func spnDownGoesDirect() bool { return false }

func spnNotReady(conn *network.Connection) {
	conn.Failed("SPN not ready for tunneling", "")
}
