//go:build android

package access

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/spn/conf"
)

// tunnelUp is whether the VPN tunnel is running. Without it no app traffic
// reaches the engine, so an SPN connection would only cost battery: hub
// gossip, health checks and keepalives with nothing to route.
var tunnelUp atomic.Bool

// spnWanted reports whether the SPN should run: enabled by the user and
// needed, because protection is on.
func spnWanted(enabled bool) bool {
	return enabled && tunnelUp.Load()
}

// tunnelDownGrace is how long the tunnel must stay down before the SPN stops.
// The app rebuilds the tunnel on network changes with StopTun then StartTun;
// stopping the SPN for that gap would drop every SPN connection and pay for a
// new connection to the home hub each time.
const tunnelDownGrace = 30 * time.Second

var (
	stopTimerLock sync.Mutex
	stopTimer     *time.Timer
)

// SetTunnelUp records whether the VPN tunnel runs and starts or stops the SPN
// to match. The spn/enable setting is left alone: it is the user's routing
// choice and comes back into effect when protection is turned on again.
func SetTunnelUp(up bool) {
	// Swap under the lock, so overlapping calls apply in the order they set
	// the state and the grace timer always matches the last one.
	stopTimerLock.Lock()
	defer stopTimerLock.Unlock()
	if tunnelUp.Swap(up) == up {
		return
	}

	if stopTimer != nil {
		stopTimer.Stop()
		stopTimer = nil
	}

	if up {
		applySPNState()
		return
	}
	stopTimer = time.AfterFunc(tunnelDownGrace, applySPNState)
}

// applySPNState starts or stops the SPN group to match spnWanted.
func applySPNState() {
	if module == nil || !conf.Integrated() || module.instance.IsShuttingDown() {
		return
	}
	if spnWanted(config.GetAsBool("spn/enable", false)()) {
		log.Info("spn: tunnel is up, starting SPN")
		ensureSPNState(true)
	} else {
		log.Info("spn: tunnel is down, stopping SPN")
		ensureSPNState(false)
	}
}

// spnApplyLock lets one worker at a time start or stop the SPN group.
var spnApplyLock sync.Mutex

// ensureSPNState brings the SPN group to the wanted state. The argument is
// only the state that was wanted when the change came in: starts and stops
// queued by quick changes would otherwise finish in any order, and a stop
// queued first could end after a later start and leave the SPN off while it
// is enabled. Each worker therefore takes its turn and applies what is wanted
// by then.
func ensureSPNState(_ bool) {
	group := module.instance.SPNGroup()
	module.mgr.Go("apply SPN state", func(w *mgr.WorkerCtx) error {
		return reconcileSPN(w, currentSPNWanted, group.EnsureStartedWorker, group.EnsureStoppedWorker)
	})
}

func currentSPNWanted() bool {
	return spnWanted(config.GetAsBool("spn/enable", false)())
}

// reconcileSPN starts or stops the SPN until the state it reached is still
// the wanted one, so a change that came in while it worked is not lost.
func reconcileSPN(w *mgr.WorkerCtx, wanted func() bool, start, stop func(*mgr.WorkerCtx) error) error {
	spnApplyLock.Lock()
	defer spnApplyLock.Unlock()

	for {
		want := wanted()
		var err error
		if want {
			err = start(w)
		} else {
			err = stop(w)
		}
		if err != nil {
			return err
		}
		if wanted() == want {
			return nil
		}
	}
}
