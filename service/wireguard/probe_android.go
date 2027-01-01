//go:build android

package wireguard

import (
	"context"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
)

const (
	probeTimeout = 5 * time.Second

	probeRetryInterval = 5 * time.Minute
	probeRetryMax      = time.Hour
)

type v6Reach int32

const (
	v6Unknown v6Reach = iota
	v6Usable
	v6Broken
)

// The probe targets have different operators, in case one is down. No data is sent to them.
var (
	probeTargetsV6 = []netip.AddrPort{
		netip.MustParseAddrPort("[2606:4700:4700::1111]:443"),
		netip.MustParseAddrPort("[2001:4860:4860::8888]:443"),
		netip.MustParseAddrPort("[2620:fe::fe]:443"),
	}
	probeTargetsV4 = []netip.AddrPort{
		netip.MustParseAddrPort("1.1.1.1:443"),
		netip.MustParseAddrPort("8.8.8.8:443"),
		netip.MustParseAddrPort("9.9.9.9:443"),
	}
)

type probeState struct {
	reach   atomic.Int32
	running atomic.Bool
	// nextAt and rounds are only used by the supervisor.
	nextAt time.Time
	rounds int
}

func (p *probeState) get() v6Reach { return v6Reach(p.reach.Load()) }

// maybeProbeV6 checks whether the server carries IPv6. Some silently drop it, and
// apps would hang instead of falling back to IPv4.
func (w *WireGuard) maybeProbeV6(s *session) {
	if _, v6 := s.profile.Captures(); !v6 {
		return
	}
	// Do not wake the radio for a probe while sleeping.
	if w.sleeping.Load() || s.probe.running.Load() || time.Now().Before(s.probe.nextAt) {
		return
	}
	if s.probe.get() == v6Usable {
		return
	}

	s.probe.running.Store(true)
	s.probe.nextAt = time.Now().Add(probeRetryDelay(s.probe.rounds))
	s.probe.rounds++
	name := s.profile.Name
	w.mgr.Go("wireguard ipv6 probe", func(wc *mgr.WorkerCtx) error {
		defer s.probe.running.Store(false)

		reach := probeV6(wc.Ctx(), w.mgr, s.net)
		previous := v6Reach(s.probe.reach.Swap(int32(reach)))
		if reach != previous {
			switch reach {
			case v6Usable:
				log.Infof("wireguard: ipv6 works through %q", name)
			case v6Broken:
				log.Warningf("wireguard: %q does not carry ipv6, blocking ipv6 so apps use ipv4", name)
			case v6Unknown:
				log.Infof("wireguard: ipv6 probe through %q was inconclusive, retrying later", name)
			}
			w.nudge()
		}
		return nil
	})
}

func (s *session) resetProbe() {
	s.probe.reach.Store(int32(v6Unknown))
	s.probe.nextAt = time.Time{}
	s.probe.rounds = 0
}

func probeRetryDelay(rounds int) time.Duration {
	return min(probeRetryInterval<<min(rounds, 10), probeRetryMax)
}

// probeV6 only reports IPv6 as broken if IPv4 works, as the tunnel may be down.
func probeV6(ctx context.Context, m *mgr.Manager, stack *netStack) v6Reach {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	v6Results := dialAll(ctx, m, stack, probeTargetsV6)
	v4Results := dialAll(ctx, m, stack, probeTargetsV4)
	if anySucceeds(v6Results) {
		return v6Usable
	}
	if anySucceeds(v4Results) {
		return v6Broken
	}
	return v6Unknown
}

func dialAll(ctx context.Context, m *mgr.Manager, stack *netStack, targets []netip.AddrPort) <-chan bool {
	results := make(chan bool, len(targets))
	for _, target := range targets {
		m.Go("wireguard probe dial", func(_ *mgr.WorkerCtx) error {
			conn, err := stack.dialTCP(ctx, target)
			if err == nil {
				_ = conn.Close()
			}
			results <- err == nil
			return nil
		})
	}
	return results
}

func anySucceeds(results <-chan bool) bool {
	for range cap(results) {
		if <-results {
			return true
		}
	}
	return false
}

func (s *session) effectiveMeta() Meta {
	meta := s.profile.Meta()
	if s.probe.get() == v6Broken {
		meta.CapturesV6 = false
	}
	return meta
}
