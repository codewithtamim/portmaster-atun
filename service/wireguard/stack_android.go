//go:build android

package wireguard

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"syscall"

	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const (
	stackNICID     = 1
	stackQueueSize = 1024
)

// netStack is the userspace network stack that the device uses as its TUN. The one
// in wireguard-go panics on Close if gVisor is still sending a packet.
type netStack struct {
	stack *stack.Stack
	link  *channel.Endpoint
	mtu   int

	outgoing chan *stack.PacketBuffer
	events   chan tun.Event
	ctx      context.Context
	cancel   context.CancelFunc
}

func newNetStack(addrs []netip.Addr, mtu int) (*netStack, error) {
	ctx, cancel := context.WithCancel(context.Background())
	n := &netStack{
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6},
			HandleLocal:        true,
		}),
		link:     channel.New(stackQueueSize, uint32(mtu), ""),
		mtu:      mtu,
		outgoing: make(chan *stack.PacketBuffer),
		events:   make(chan tun.Event),
		ctx:      ctx,
		cancel:   cancel,
	}
	if err := n.configure(addrs); err != nil {
		_ = n.Close()
		return nil, err
	}
	return n, nil
}

func (n *netStack) configure(addrs []netip.Addr) error {
	n.link.AddNotify(n)
	if err := n.stack.CreateNIC(stackNICID, n.link); err != nil {
		return fmt.Errorf("failed to create NIC: %s", err)
	}
	for _, addr := range addrs {
		protoAddr := tcpip.ProtocolAddress{
			Protocol:          protocolOf(addr),
			AddressWithPrefix: tcpip.AddrFromSlice(addr.AsSlice()).WithPrefix(),
		}
		if err := n.stack.AddProtocolAddress(stackNICID, protoAddr, stack.AddressProperties{}); err != nil {
			return fmt.Errorf("failed to add address %s: %s", addr, err)
		}
	}
	n.stack.SetRouteTable([]tcpip.Route{
		{Destination: header.IPv4EmptySubnet, NIC: stackNICID},
		{Destination: header.IPv6EmptySubnet, NIC: stackNICID},
	})
	return nil
}

func protocolOf(addr netip.Addr) tcpip.NetworkProtocolNumber {
	if addr.Is4() {
		return ipv4.ProtocolNumber
	}
	return ipv6.ProtocolNumber
}

func fullAddress(target netip.AddrPort) tcpip.FullAddress {
	return tcpip.FullAddress{
		NIC:  stackNICID,
		Addr: tcpip.AddrFromSlice(target.Addr().AsSlice()),
		Port: target.Port(),
	}
}

func (n *netStack) dialTCP(ctx context.Context, target netip.AddrPort) (*gonet.TCPConn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Closing the stack does not abort dials that are just starting.
	stop := context.AfterFunc(n.ctx, cancel)
	defer stop()

	return gonet.DialContextTCP(ctx, n.stack, fullAddress(target), protocolOf(target.Addr()))
}

func (n *netStack) dialUDP(target netip.AddrPort) (*gonet.UDPConn, error) {
	raddr := fullAddress(target)
	return gonet.DialUDP(n.stack, nil, &raddr, protocolOf(target.Addr()))
}

// WriteNotify implements channel.Notification. It blocks senders instead of dropping packets.
func (n *netStack) WriteNotify() {
	pkt := n.link.Read()
	if pkt == nil {
		return
	}
	select {
	case n.outgoing <- pkt:
	case <-n.ctx.Done():
		pkt.DecRef()
	}
}

func (n *netStack) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	select {
	case pkt := <-n.outgoing:
		view := pkt.ToView()
		pkt.DecRef()
		defer view.Release()
		sizes[0] = copy(bufs[0][offset:], view.AsSlice())
		return 1, nil
	case <-n.ctx.Done():
		return 0, os.ErrClosed
	}
}

func (n *netStack) Write(bufs [][]byte, offset int) (int, error) {
	for _, buf := range bufs {
		packet := buf[offset:]
		if len(packet) == 0 {
			continue
		}

		var protocol tcpip.NetworkProtocolNumber
		switch header.IPVersion(packet) {
		case header.IPv4Version:
			protocol = ipv4.ProtocolNumber
		case header.IPv6Version:
			protocol = ipv6.ProtocolNumber
		default:
			return 0, syscall.EAFNOSUPPORT
		}
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
		n.link.InjectInbound(protocol, pkt)
		pkt.DecRef()
	}
	return len(bufs), nil
}

func (n *netStack) Close() error {
	// Release blocked senders first, as they may hold locks that the stack needs.
	n.cancel()
	close(n.events)
	n.link.Close()
	n.stack.RemoveNIC(stackNICID)
	n.stack.Close()
	return nil
}

func (n *netStack) Events() <-chan tun.Event { return n.events }

func (n *netStack) MTU() (int, error) { return n.mtu, nil }

func (n *netStack) Name() (string, error) { return "wireguard", nil }

func (n *netStack) File() *os.File { return nil }

func (n *netStack) BatchSize() int { return 1 }
