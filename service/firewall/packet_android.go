//go:build android

package firewall

import (
	"sync/atomic"

	"github.com/safing/portmaster/service/network/packet"
)

func skipDNSInspection(pkt packet.Packet) bool {
	// atun reports flows, which have no payload.
	return len(pkt.Payload()) == 0
}

func packetHasLayers(pkt packet.Packet) bool {
	return pkt.Layers() != nil
}

type wireGuardRerouter interface {
	RerouteToWireGuard() error
}

func rerouteToWireGuard(pkt packet.Packet) error {
	if r, ok := pkt.(wireGuardRerouter); ok {
		return r.RerouteToWireGuard()
	}
	atomic.AddUint64(packetsDropped, 1)
	return pkt.Drop()
}
