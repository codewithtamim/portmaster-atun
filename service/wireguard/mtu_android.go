//go:build android

package wireguard

import (
	"net"

	"github.com/safing/portmaster/base/utils/anet"
)

// tunnelMTU returns the MTU that fits the smallest uplink, so that packets are
// not fragmented on any network the phone may switch to.
func tunnelMTU() int {
	ifaces, err := anet.Interfaces()
	if err != nil {
		return maxTunnelMTU
	}

	link := 0
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 ||
			iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 ||
			iface.MTU <= 0 {
			continue
		}
		if link == 0 || iface.MTU < link {
			link = iface.MTU
		}
	}
	if link == 0 {
		return maxTunnelMTU
	}
	return min(max(link-wireGuardOverhead, minMTU), maxTunnelMTU)
}
