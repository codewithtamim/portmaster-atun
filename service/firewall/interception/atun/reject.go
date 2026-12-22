//go:build android

package atun

import (
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// rejectUDP rebuilds the datagram quoted in the ICMP error, as the original is already consumed.
func rejectUDP(s *stackSession, id stack.TransportEndpointID) {
	udp := header.UDP(make([]byte, header.UDPMinimumSize))
	udp.Encode(&header.UDPFields{
		SrcPort: id.RemotePort,
		DstPort: id.LocalPort,
		Length:  header.UDPMinimumSize,
	})

	if id.RemoteAddress.Len() == header.IPv6AddressSize {
		ip := header.IPv6(make([]byte, header.IPv6MinimumSize))
		ip.Encode(&header.IPv6Fields{
			PayloadLength:     header.UDPMinimumSize,
			TransportProtocol: header.UDPProtocolNumber,
			HopLimit:          64,
			SrcAddr:           id.RemoteAddress,
			DstAddr:           id.LocalAddress,
		})
		icmp := header.ICMPv6(make([]byte, header.ICMPv6DstUnreachableMinimumSize))
		icmp.SetType(header.ICMPv6DstUnreachable)
		icmp.SetCode(header.ICMPv6PortUnreachable)
		sendICMP(s, id, append(append(icmp, ip...), udp...))
		return
	}

	ip := header.IPv4(make([]byte, header.IPv4MinimumSize))
	ip.Encode(&header.IPv4Fields{
		TotalLength: header.IPv4MinimumSize + header.UDPMinimumSize,
		TTL:         64,
		Protocol:    uint8(header.UDPProtocolNumber),
		SrcAddr:     id.RemoteAddress,
		DstAddr:     id.LocalAddress,
	})
	ip.SetChecksum(^ip.CalculateChecksum())
	icmp := header.ICMPv4(make([]byte, header.ICMPv4MinimumSize))
	icmp.SetType(header.ICMPv4DstUnreachable)
	icmp.SetCode(header.ICMPv4PortUnreachable)
	sendICMP(s, id, append(append(icmp, ip...), udp...))
}
