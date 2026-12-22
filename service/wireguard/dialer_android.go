//go:build android

package wireguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
)

var errUnsupportedDialNetwork = errors.New("wireguard: unsupported network")

// DialContext dials an IP address through the tunnel. It fails if the tunnel is
// not connected and never falls back to a direct connection.
func DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if module == nil {
		return nil, ErrUnsupported
	}
	stack, err := module.dialStack()
	if err != nil {
		return nil, err
	}

	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, fmt.Errorf("failed to dial %q: %w", address, err)
	}
	target = netip.AddrPortFrom(target.Addr().Unmap(), target.Port())

	switch network {
	case "tcp", "tcp4", "tcp6":
		conn, err := stack.dialTCP(ctx, target)
		if err != nil {
			return nil, fmt.Errorf("failed to dial tcp %s: %w", target, err)
		}
		return conn, nil

	case "udp", "udp4", "udp6":
		conn, err := stack.dialUDP(target)
		if err != nil {
			return nil, fmt.Errorf("failed to dial udp %s: %w", target, err)
		}
		return conn, nil

	default:
		return nil, fmt.Errorf("%w: %q", errUnsupportedDialNetwork, network)
	}
}

func (w *WireGuard) dialStack() (*netStack, error) {
	if Status().State != StateConnected {
		return nil, ErrNotConnected
	}

	stack := w.liveStack.Load()
	if stack == nil {
		return nil, ErrNotConnected
	}
	return stack, nil
}
