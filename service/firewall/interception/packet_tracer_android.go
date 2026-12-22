//go:build android

package interception

// RerouteToWireGuard permanently reroutes the connection to the WireGuard tunnel.
func (p *tracedPacket) RerouteToWireGuard() error {
	defer p.markServed("reroute-wireguard")
	if r, ok := p.Packet.(interface{ RerouteToWireGuard() error }); ok {
		return r.RerouteToWireGuard()
	}
	return p.Packet.Drop()
}
