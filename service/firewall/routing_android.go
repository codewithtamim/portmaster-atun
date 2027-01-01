//go:build android

package firewall

import (
	"context"
	"net"
	"net/netip"
	"strings"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/routing"
	"github.com/safing/portmaster/service/wireguard"
	"github.com/safing/portmaster/spn/captain"
)

func routeActive() bool {
	// spn/enable follows the target with a delay, so relying on it would leak connections.
	return routing.Current() != routing.TargetDirect
}

func spnDownGoesDirect() bool {
	return !routing.Lockdown()
}

func spnNotReady(conn *network.Connection) {
	// Apps notice a block immediately, but not a failed connection.
	conn.Block("SPN not ready for tunneling", routing.CfgOptionLockdownKey)
}

func bypassOwnConnection(conn *network.Connection) bool {
	if routing.Current() == routing.TargetWireGuard {
		// Only the tunnel's own transport may bypass it. Other own connections to the
		// endpoint IP, such as a resolver on the same address, follow routing and lockdown.
		return conn.IPProtocol == packet.UDP &&
			wireguard.IsEndpoint(conn.Entity.IP) &&
			endpointListHas(wireguard.Status().Endpoint, conn.Entity.IP, conn.Entity.Port)
	}
	if !captain.ClientReady() {
		return true
	}
	return captain.IsExcepted(conn.Entity.IP)
}

// endpointListHas returns whether ip and port are in a comma separated list of endpoint addresses.
func endpointListHas(list string, ip net.IP, port uint16) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	for entry := range strings.SplitSeq(list, ",") {
		ap, err := netip.ParseAddrPort(strings.TrimSpace(entry))
		if err == nil && ap.Addr().Unmap() == addr && ap.Port() == port {
			return true
		}
	}
	return false
}

func checkAlternateRouting(ctx context.Context, conn *network.Connection) bool {
	if routing.Current() != routing.TargetWireGuard {
		// The SPN tunnel is only requested if there is no tunnel context.
		if _, ok := conn.TunnelContext.(*network.WireGuardRoute); ok {
			conn.TunnelContext = nil
		}
		return false
	}

	// Connect directly until the user selects a config.
	if !wireguard.WantsTunnel() {
		return true
	}

	// Check if tunneling is enabled for this app at all.
	if layered := conn.Process().Profile(); layered != nil && !layered.UseSPN() {
		return true
	}

	switch wireguard.RouteFor(conn.Entity.IP) {
	case wireguard.RouteTunnel:
		conn.SetVerdict(
			network.VerdictRerouteToWireGuard,
			"tunneling via WireGuard",
			routing.CfgOptionTargetKey,
			nil,
		)
		conn.Tunneled = true
		configName, host, address, country := wireguard.ActivePeer()
		conn.TunnelContext = &network.WireGuardRoute{
			Kind:       "wireguard",
			ConfigName: configName,
			Country:    country,
			Endpoint:   host,
			Address:    address,
		}
		conn.SaveWhenFinished()

	case wireguard.RouteBlockFamily:
		// Block, as the connection would leak otherwise.
		family := "IPv6"
		if conn.Entity.IP.To4() != nil {
			family = "IPv4"
		}
		conn.Block("WireGuard config does not carry "+family, routing.CfgOptionTargetKey)

	case wireguard.RouteBlock:
		if !routing.Lockdown() {
			log.Tracer(ctx).Trace("firewall: wireguard tunnel is down, sending directly")
			return true
		}
		log.Tracer(ctx).Trace("firewall: wireguard tunnel is not connected")
		conn.Block("WireGuard tunnel is not connected", routing.CfgOptionLockdownKey)
	}

	return true
}
