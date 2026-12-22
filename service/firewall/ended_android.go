//go:build android

package firewall

import (
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/network/packet"
)

// reevaluateEnded reports whether to re-evaluate an ended connection, as a new
// flow with the same ID takes over its verdict. Without one, conn is forgotten.
func reevaluateEnded(conn *network.Connection) bool {
	// The flow belongs to a new connection if this one was forgotten.
	if conn.Type != network.IPConnection || conn.Meta().IsDeleted() {
		return false
	}
	switch conn.IPProtocol { //nolint:exhaustive
	case packet.ICMP, packet.ICMPv6:
		return true
	case packet.TCP, packet.UDP:
		if conn.FlowIsOpen() {
			return true
		}
		conn.Forget()
	}
	return false
}
