//go:build android

package atun

import (
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/safing/portmaster/base/log"
	pmpacket "github.com/safing/portmaster/service/network/packet"
)

var icmpSlots = make(chan struct{}, 64)

// newICMPHandler answers echo requests itself, they are not forwarded to the destination.
func newICMPHandler(s *stackSession) func(stack.TransportEndpointID, *stack.PacketBuffer) bool {
	return func(id stack.TransportEndpointID, pkt *stack.PacketBuffer) bool {
		if !isEchoRequest(pkt) {
			return false
		}

		select {
		case icmpSlots <- struct{}{}:
		default:
			flowLimitLog.Do(func() {
				log.Warningf("atun: icmp echo limit reached, dropping echo to %s", id.LocalAddress)
			})
			return true
		}

		// Copy the message, as the packet is only valid until the handler returns.
		view := stack.PayloadSince(pkt.TransportHeader())
		msg := view.ToSlice()
		view.Release()

		if !s.runWorker("atun ICMP flow", func() {
			defer func() { <-icmpSlots }()
			handleEcho(s, id, msg)
		}) {
			<-icmpSlots
		}

		return true
	}
}

func isEchoRequest(pkt *stack.PacketBuffer) bool {
	hdr := pkt.TransportHeader().Slice()
	if pkt.NetworkProtocolNumber == header.IPv4ProtocolNumber {
		return header.ICMPv4(hdr).Type() == header.ICMPv4Echo
	}
	return header.ICMPv6(hdr).Type() == header.ICMPv6EchoRequest
}

func handleEcho(s *stackSession, id stack.TransportEndpointID, msg []byte) {
	v6 := id.RemoteAddress.Len() == header.IPv6AddressSize
	protocol := pmpacket.ICMP
	if v6 {
		protocol = pmpacket.ICMPv6
	}

	q := s.queueFor(v6)
	if q == nil {
		return
	}
	f, err := flows.begin(newPacketInfo(id, protocol))
	if err != nil {
		return
	}
	defer f.close()

	if mark, _ := q.decide(f); !markIsAccept(mark) {
		return
	}

	// Replies must not come from these (RFC 1122 3.2.1.3), so let the stack select an address.
	if id.LocalAddress == header.IPv4Broadcast || header.IsV4MulticastAddress(id.LocalAddress) || header.IsV6MulticastAddress(id.LocalAddress) {
		id.LocalAddress = tcpip.Address{}
	}
	if v6 {
		header.ICMPv6(msg).SetType(header.ICMPv6EchoReply)
	} else {
		header.ICMPv4(msg).SetType(header.ICMPv4EchoReply)
	}
	sendICMP(s, id, msg)
}

func sendICMP(s *stackSession, id stack.TransportEndpointID, msg []byte) {
	v6 := id.RemoteAddress.Len() == header.IPv6AddressSize
	netProto := header.IPv4ProtocolNumber
	if v6 {
		netProto = header.IPv6ProtocolNumber
	}
	r, err := s.stack.FindRoute(tunNICID, id.LocalAddress, id.RemoteAddress, netProto, false /* multicastLoop */)
	if err != nil {
		return
	}
	defer r.Release()

	params := stack.NetworkHeaderParams{TTL: r.DefaultTTL()}
	if v6 {
		params.Protocol = header.ICMPv6ProtocolNumber
		header.ICMPv6(msg).SetChecksum(header.ICMPv6Checksum(header.ICMPv6ChecksumParams{
			Header: msg,
			Src:    r.LocalAddress(),
			Dst:    r.RemoteAddress(),
		}))
	} else {
		params.Protocol = header.ICMPv4ProtocolNumber
		header.ICMPv4(msg).SetChecksum(header.ICMPv4Checksum(msg, 0))
	}

	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
		ReserveHeaderBytes: int(r.MaxHeaderLength()),
		Payload:            buffer.MakeWithData(msg),
	})
	defer pkt.DecRef()

	_ = r.WritePacket(params, pkt)
}
