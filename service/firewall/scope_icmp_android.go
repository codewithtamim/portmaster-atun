//go:build android

package firewall

import (
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/process"
)

func skipUnattributedICMPScope(conn *network.Connection) bool {
	if conn == nil || conn.Process() == nil {
		return false
	}
	if conn.Process().Pid != process.UnidentifiedProcessID {
		return false
	}

	// Android cannot tell which app sent a ping.
	switch conn.IPProtocol { //nolint:exhaustive
	case packet.ICMP, packet.ICMPv6:
		return true
	default:
		return false
	}
}
