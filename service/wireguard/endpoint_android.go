//go:build android

package wireguard

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aprotect"
	"github.com/safing/portmaster/service/nameserver/nsutil"
)

var errNameserverNotListening = errors.New("wireguard: nameserver is not listening yet")

const (
	// The nameserver may not be listening yet when the VPN comes up, so retry.
	resolveAttempts = 10
	resolveInterval = time.Second
	resolveTimeout  = 5 * time.Second

	// protectedLookupTimeout leaves time within resolveTimeout for the fallback.
	protectedLookupTimeout = 3 * time.Second

	stragglerAttempts = 1

	missingRetryMin = 10 * time.Second
	missingRetryMax = 10 * time.Minute
)

var errNotWanted = errors.New("wireguard: tunnel is no longer wanted")

func lookupEndpoint(ctx context.Context, host string) ([]net.IP, error) {
	protectedCtx, cancel := context.WithTimeout(ctx, protectedLookupTimeout)
	defer cancel()
	ips, protectedErr := lookupProtected(protectedCtx, host)
	if protectedErr == nil {
		return ips, nil
	}
	ips, err := lookupViaNameserver(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("protected lookup: %w; nameserver: %w", protectedErr, err)
	}
	return ips, nil
}

// resolveEndpoints returns the endpoints by peer index. One is enough to succeed,
// so that a dead backup peer does not prevent connecting.
func resolveEndpoints(ctx context.Context, profile *Profile, wanted func() bool) (map[int]netip.AddrPort, error) {
	resolved := make(map[int]netip.AddrPort, len(profile.Peers))

	stragglersLeft := stragglerAttempts
	for range resolveAttempts {
		if !wanted() {
			return nil, errNotWanted
		}
		maps.Copy(resolved, lookupMissing(ctx, profile, resolved, wanted))

		if len(resolved) == len(profile.Peers) {
			return resolved, nil
		}
		if len(resolved) > 0 {
			if stragglersLeft == 0 {
				break
			}
			stragglersLeft--
		}

		select {
		case <-ctx.Done():
			if len(resolved) > 0 {
				return resolved, nil
			}
			return nil, ctx.Err()
		case <-time.After(resolveInterval):
		}
	}

	if len(resolved) > 0 {
		log.Warningf("wireguard: only %d of %d peer endpoints resolved", len(resolved), len(profile.Peers))
		return resolved, nil
	}
	return nil, ErrResolve
}

func lookupMissing(ctx context.Context, profile *Profile, resolved map[int]netip.AddrPort, wanted func() bool) map[int]netip.AddrPort {
	found := make(map[int]netip.AddrPort)
	for i, peer := range profile.Peers {
		if _, ok := resolved[i]; ok {
			continue
		}
		if !wanted() {
			break
		}
		addr, err := resolveHost(ctx, peer.EndpointHost)
		if err != nil {
			log.Tracef("wireguard: resolve peer %d: %s", i, err)
			continue
		}
		found[i] = netip.AddrPortFrom(addr, peer.EndpointPort)
	}
	return found
}

func missingRetryDelay(rounds int) time.Duration {
	return min(missingRetryMin<<min(rounds, 10), missingRetryMax)
}

// endpointHost returns the host without the brackets of an IPv6 literal, as
// WireGuard writes "[2001:db8::1]:51820".
func endpointHost(host string) string {
	if inner, ok := strings.CutPrefix(host, "["); ok {
		if inner, ok := strings.CutSuffix(inner, "]"); ok {
			if addr, err := netip.ParseAddr(inner); err == nil && addr.Is6() {
				return inner
			}
		}
	}
	return host
}

func resolveHost(ctx context.Context, host string) (netip.Addr, error) {
	host = endpointHost(host)
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap(), nil
	}

	lookupCtx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()

	ips, err := lookupEndpoint(lookupCtx, host)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%w: %w", ErrResolve, err)
	}
	return preferIPv4(ips)
}

// preferIPv4 only returns an IPv6 address if there is no other, as tunnels over
// NAT64 often connect without carrying any traffic.
func preferIPv4(ips []net.IP) (netip.Addr, error) {
	var fallback netip.Addr

	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.IsUnspecified() {
			continue
		}
		if addr.Is4() {
			return addr, nil
		}
		if !fallback.IsValid() {
			fallback = addr
		}
	}

	if fallback.IsValid() {
		return fallback, nil
	}
	return netip.Addr{}, ErrResolve
}

func lookupViaNameserver(ctx context.Context, host string) ([]net.IP, error) {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			addr := nsutil.BoundAddress()
			if addr == "" {
				return nil, errNameserverNotListening
			}
			d := aprotect.NewDialer()
			d.Timeout = resolveTimeout
			return d.DialContext(ctx, "udp", addr)
		},
	}

	addrs, err := resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}

	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		ips = append(ips, a.IP)
	}
	return ips, nil
}
