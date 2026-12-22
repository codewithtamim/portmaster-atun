//go:build android

package wireguard

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/device"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aprotect"
)

var errRebind = errors.New("wireguard: failed to rebind")

// session is a running device. It is only used by the supervisor.
type session struct {
	dev *device.Device
	net *netStack

	profile   *Profile
	mtu       int
	resolved  map[int]netip.AddrPort
	endpoints []netip.Addr

	missingRounds  int
	missingRetryAt time.Time

	startedAt      time.Time
	everHandshaked bool
	lastRx, lastTx uint64
	staleSince     time.Time

	probe probeState
}

func startSession(ctx context.Context, profile *Profile, wanted func() bool) (*session, error) {
	// aprotect allows any socket without a protector, and the tunnel would loop.
	if !aprotect.HasProtector() {
		return nil, ErrNoProtector
	}

	resolved, err := resolveEndpoints(ctx, profile, wanted)
	if err != nil {
		return nil, err
	}

	mtu := tunnelMTU()
	net, err := newNetStack(profile.InterfaceAddrs(), mtu)
	if err != nil {
		return nil, fmt.Errorf("failed to create network stack: %w", err)
	}

	dev := device.NewDevice(net, newProtectedBind(), &device.Logger{
		Verbosef: func(format string, args ...any) {
			log.Tracef("wireguard: %s", redact(format, args...))
		},
		Errorf: func(format string, args ...any) {
			log.Warningf("wireguard: %s", redact(format, args...))
		},
	})
	dev.DisableSomeRoamingForBrokenMobileSemantics()

	if err := dev.IpcSet(profile.UAPI(resolved)); err != nil {
		dev.Close()
		return nil, fmt.Errorf("failed to apply config: %w", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, fmt.Errorf("failed to bring the device up: %w", err)
	}
	startHandshakes(dev, profile, resolved)

	s := &session{
		dev:       dev,
		net:       net,
		profile:   profile,
		mtu:       mtu,
		resolved:  resolved,
		endpoints: endpointAddrs(resolved),
		startedAt: time.Now(),
	}

	log.Infof("wireguard: device up for %q via %s, mtu %d", profile.Name, s.endpointString(), mtu)
	return s, nil
}

// startHandshakes connects peers without a persistent keepalive, as wireguard-go
// waits for outgoing traffic to do so.
func startHandshakes(dev *device.Device, profile *Profile, resolved map[int]netip.AddrPort) {
	for i, peer := range profile.Peers {
		if peer.Keepalive > 0 {
			continue
		}
		if _, ok := resolved[i]; !ok {
			continue
		}
		var key device.NoisePublicKey
		if err := key.FromHex(mustHex(peer.PublicKey)); err != nil {
			continue
		}
		if p := dev.LookupPeer(key); p != nil {
			p.SendKeepalive()
		}
	}
}

// rebind re-resolves the endpoints and opens new sockets. The device must be
// rebuilt after errRebind and is unchanged after any other error.
func (s *session) rebind(ctx context.Context, wanted func() bool) error {
	resolved, err := resolveEndpoints(ctx, s.profile, wanted)
	if err != nil {
		return err
	}

	if err := s.dev.BindUpdate(); err != nil {
		return fmt.Errorf("%w: %w", errRebind, err)
	}
	if err := s.dev.IpcSet(s.profile.EndpointUAPI(resolved)); err != nil {
		return fmt.Errorf("%w: failed to reapply endpoint: %w", errRebind, err)
	}

	s.resolved = resolved
	s.endpoints = endpointAddrs(resolved)
	s.missingRounds, s.missingRetryAt = 0, time.Time{}
	s.resetProbe()

	log.Infof("wireguard: rebound to %s", s.endpointString())
	return nil
}

func (s *session) resolveMissing(ctx context.Context, wanted func() bool) error {
	if len(s.resolved) == len(s.profile.Peers) || time.Now().Before(s.missingRetryAt) {
		return nil
	}
	found := lookupMissing(ctx, s.profile, s.resolved, wanted)
	s.missingRetryAt = time.Now().Add(missingRetryDelay(s.missingRounds))
	s.missingRounds++
	if len(found) == 0 {
		return nil
	}

	if err := s.dev.IpcSet(s.profile.EndpointUAPI(found)); err != nil {
		return fmt.Errorf("failed to set endpoints: %w", err)
	}
	startHandshakes(s.dev, s.profile, found)

	maps.Copy(found, s.resolved)
	s.resolved = found
	s.endpoints = endpointAddrs(found)
	log.Infof("wireguard: %d of %d peer endpoints resolved", len(found), len(s.profile.Peers))
	return nil
}

func (s *session) stats() Stats {
	uapi, err := s.dev.IpcGet()
	if err != nil {
		return Stats{}
	}
	return parseStats(uapi)
}

func (s *session) peerHost() string {
	for i, peer := range s.profile.Peers {
		if _, ok := s.resolved[i]; ok {
			return peer.EndpointHost
		}
	}
	return ""
}

func (s *session) endpointString() string {
	parts := make([]string, 0, len(s.resolved))
	for i := range s.profile.Peers {
		if ap, ok := s.resolved[i]; ok {
			parts = append(parts, ap.String())
		}
	}
	return strings.Join(parts, ", ")
}

func endpointAddrs(resolved map[int]netip.AddrPort) []netip.Addr {
	addrs := make([]netip.Addr, 0, len(resolved))
	for _, i := range slices.Sorted(maps.Keys(resolved)) {
		addrs = append(addrs, resolved[i].Addr().Unmap())
	}
	return addrs
}

// redact formats a log line of the device and removes key material from it.
func redact(format string, args ...any) string {
	msg := fmt.Sprintf(format, args...)
	for _, marker := range []string{"private_key=", "preshared_key="} {
		if i := strings.Index(msg, marker); i >= 0 {
			msg = msg[:i+len(marker)] + "[redacted]"
		}
	}
	return msg
}
