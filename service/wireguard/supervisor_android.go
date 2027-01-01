//go:build android

package wireguard

import (
	"errors"
	"math/rand/v2"
	"time"

	"golang.zx2c4.com/wireguard/device"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/service/routing"
)

const (
	connectingInterval = 2 * time.Second
	connectedInterval  = 10 * time.Second
	idleInterval       = time.Minute

	degradedGrace = 30 * time.Second

	minBackoff = time.Second
	maxBackoff = time.Minute

	// Quickly switching targets should not cause a handshake per switch.
	wakeSettle    = 1500 * time.Millisecond
	wakeSettleMax = 5 * time.Second
)

// supervisor owns the device. Nothing else starts, stops or reconfigures it.
func (w *WireGuard) supervisor(ctx *mgr.WorkerCtx) error {
	defer w.teardown()

	timer := time.NewTimer(w.step(ctx))
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-w.wake:
			w.announce()
			if !w.settle(ctx) {
				return nil
			}
		case <-timer.C:
		}
		timer.Reset(w.step(ctx))
	}
}

// announce publishes that the device will connect after settling, as the app would
// otherwise warn about a tunnel that is down.
func (w *WireGuard) announce() {
	profile := w.wantedProfile()
	if Status().State == StateDown && w.wants(profile) {
		w.publish(&Snapshot{State: StateConnecting, Profile: profile.Meta()})
	}
}

// settle waits until the wakes pause. It returns false if the worker is stopping.
func (w *WireGuard) settle(ctx *mgr.WorkerCtx) bool {
	deadline := time.After(wakeSettleMax)
	quiet := time.NewTimer(wakeSettle)
	defer quiet.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-deadline:
			return true
		case <-quiet.C:
			return true
		case <-w.wake:
			quiet.Reset(wakeSettle)
		}
	}
}

// step moves the device towards the wanted state and returns when to check again.
func (w *WireGuard) step(ctx *mgr.WorkerCtx) time.Duration {
	profile := w.wantedProfile()

	switch {
	case !w.wants(profile):
		if w.session != nil {
			log.Info("wireguard: tunnel is no longer wanted, taking the device down")
			w.teardown()
		}
		w.failures = 0
		w.retryAt = time.Time{}
		w.updateSelection()
		w.publishDown(profile)
		return idleInterval

	case w.session != nil && w.session.profile != profile:
		log.Info("wireguard: profile replaced, restarting the device")
		w.failures = 0
		w.retryAt = time.Time{}
		w.teardown()
		fallthrough

	case w.session == nil:
		// The backoff only applies to the same profile on the same network.
		if changed := w.networkDirty.Swap(false); changed || w.tried != profile {
			w.failures = 0
			w.retryAt = time.Time{}
		}
		return w.bringUp(ctx, profile)

	default:
		if w.networkDirty.Swap(false) {
			// The backoff only applies to the same network.
			w.failures = 0
			// The MTU of a device is fixed, so a different one needs a new device.
			if mtu := tunnelMTU(); mtu != w.session.mtu {
				log.Infof("wireguard: link mtu changed, rebuilding the device with mtu %d", mtu)
				w.teardown()
				return w.bringUp(ctx, profile)
			}
			if err := w.rebind(ctx); err != nil {
				return w.rebuildLater()
			}
		}
		return w.check(ctx)
	}
}

func (w *WireGuard) wants(profile *Profile) bool {
	return profile != nil && profile == w.wantedProfile() &&
		routing.Current() == routing.TargetWireGuard && w.vpnUp()
}

func (w *WireGuard) rebuildLater() time.Duration {
	w.teardown()
	w.failures++
	w.retryAt = time.Now().Add(backoff(w.failures))
	return time.Until(w.retryAt)
}

func (w *WireGuard) bringUp(ctx *mgr.WorkerCtx, profile *Profile) time.Duration {
	if remaining := time.Until(w.retryAt); remaining > 0 {
		return remaining
	}

	w.publish(&Snapshot{State: StateConnecting, Profile: profile.Meta()})

	w.tried = profile
	session, err := startSession(ctx.Ctx(), profile, func() bool { return w.wants(profile) })
	if errors.Is(err, errNotWanted) {
		return 0
	}
	if err != nil {
		w.failures++
		w.retryAt = time.Now().Add(backoff(w.failures))
		log.Warningf("wireguard: bring-up failed (attempt %d): %s", w.failures, err)
		w.publish(&Snapshot{
			State:     StateFailed,
			Profile:   profile.Meta(),
			ErrCode:   errCodeFor(err),
			ErrDetail: err.Error(),
		})
		return time.Until(w.retryAt)
	}

	w.adopt(session)
	w.publishStats(session, StateConnecting, Stats{})
	return connectingInterval
}

// adopt makes a started device the current one. The failures are kept until the
// first handshake, so that a device that starts but never reaches its peer backs off.
func (w *WireGuard) adopt(s *session) {
	w.session = s
	w.liveStack.Store(s.net)
}

// noteHandshake records a handshake of the session, which ends the backoff.
func (w *WireGuard) noteHandshake(s *session, stats Stats) {
	if stats.LastHandshake.IsZero() || s.everHandshaked {
		return
	}
	s.everHandshaked = true
	w.failures = 0
	w.retryAt = time.Time{}
}

func (w *WireGuard) check(ctx *mgr.WorkerCtx) time.Duration {
	s := w.session
	if err := s.resolveMissing(ctx.Ctx(), func() bool { return w.wants(s.profile) }); err != nil {
		log.Warningf("wireguard: %s", err)
	}
	stats := s.stats()
	w.noteHandshake(s, stats)
	working := s.working(stats)

	switch {
	case !s.everHandshaked:
		if time.Since(s.startedAt) > maxBackoff {
			log.Warning("wireguard: no handshake, rebuilding the device")
			retryIn := w.rebuildLater()
			w.publish(&Snapshot{
				State:     StateFailed,
				Profile:   s.profile.Meta(),
				ErrCode:   ErrCodeHandshake,
				ErrDetail: "no handshake with the peer",
			})
			return retryIn
		}
		w.publishStats(s, StateConnecting, stats)
		return connectingInterval

	case working:
		s.staleSince = time.Time{}
		w.maybeProbeV6(s)
		w.publishStats(s, StateConnected, stats)
		return w.connectedCheckInterval()

	default:
		if s.staleSince.IsZero() {
			s.staleSince = time.Now()
			log.Warning("wireguard: peer stopped answering, re-resolving the endpoint")
			if err := w.rebind(ctx); err != nil {
				return w.rebuildLater()
			}
		} else if time.Since(s.staleSince) > degradedGrace {
			log.Warning("wireguard: peer still quiet, rebuilding the device")
			return w.rebuildLater()
		}
		w.publishStats(s, StateDegraded, stats)
		return connectingInterval
	}
}

// working returns whether the tunnel works, based on what changed since the last call.
func (s *session) working(stats Stats) bool {
	receiving := stats.RxBytes > s.lastRx
	sending := stats.TxBytes > s.lastTx
	s.lastRx, s.lastTx = stats.RxBytes, stats.TxBytes

	// Keepalives get no reply and idle tunnels rarely rekey, so a handshake
	// counts for as long as its keys are valid.
	fresh := !stats.LastHandshake.IsZero() && time.Since(stats.LastHandshake) < device.RejectAfterTime
	if fresh || receiving {
		return true
	}

	// An idle tunnel works, unless apps only stopped sending because the peer is stale.
	return !sending && s.staleSince.IsZero()
}

func (w *WireGuard) connectedCheckInterval() time.Duration {
	if w.sleeping.Load() {
		return idleInterval
	}
	return connectedInterval
}

// rebind only returns an error if the device must be rebuilt.
func (w *WireGuard) rebind(ctx *mgr.WorkerCtx) error {
	profile := w.session.profile
	err := w.session.rebind(ctx.Ctx(), func() bool { return w.wants(profile) })
	if err != nil {
		log.Warningf("wireguard: rebind failed: %s", err)
	}
	if errors.Is(err, errRebind) {
		return err
	}
	return nil
}

func (w *WireGuard) teardown() {
	if w.session == nil {
		return
	}
	// Remove the stack first, so that nothing dials through a closing device.
	w.liveStack.Store(nil)
	w.session.dev.Close()
	w.session = nil
}

func (w *WireGuard) publishStats(s *session, state State, stats Stats) {
	w.publish(&Snapshot{
		State:         state,
		Profile:       s.effectiveMeta(),
		Endpoint:      s.endpointString(),
		LastHandshake: stats.LastHandshake,
		RxBytes:       stats.RxBytes,
		TxBytes:       stats.TxBytes,
		endpoints:     s.endpoints,
		peerHost:      s.peerHost(),
	})
}

func (w *WireGuard) publishDown(profile *Profile) {
	snapshot := &Snapshot{State: StateDown}
	if profile != nil {
		snapshot.Profile = profile.Meta()
	} else {
		snapshot.ErrCode = ErrCodeNoProfileC
		if routing.Current() == routing.TargetWireGuard && ConfigSelected() {
			snapshot.ErrCode = ErrCodeConfigRemoved
		}
	}

	current := Status()
	if current.State == snapshot.State &&
		current.Profile == snapshot.Profile &&
		current.ErrCode == snapshot.ErrCode {
		return
	}

	w.publish(snapshot)
}

func backoff(failures int) time.Duration {
	d := min(minBackoff<<min(failures-1, 8), maxBackoff)
	//nolint:gosec // backoff jitter, not a secret
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}

func errCodeFor(err error) string {
	switch {
	case errors.Is(err, ErrNoProtector), errors.Is(err, ErrProtect):
		return ErrCodeNoProtect
	case errors.Is(err, ErrResolve):
		return ErrCodeResolve
	case errors.Is(err, ErrBadProfile):
		return ErrCodeConfig
	default:
		return ErrCodeDeviceUp
	}
}
