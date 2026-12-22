//go:build !android

package firewall

import (
	"sync/atomic"

	"github.com/safing/portmaster/service/network/packet"
)

func skipDNSInspection(packet.Packet) bool {
	return false
}

func packetHasLayers(packet.Packet) bool {
	return true
}

func rerouteToWireGuard(pkt packet.Packet) error {
	atomic.AddUint64(packetsDropped, 1)
	return pkt.Drop()
}
