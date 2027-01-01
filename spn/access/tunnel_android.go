//go:build android

package access

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/intel/geoip"
	"github.com/safing/portmaster/service/mgr"
	"github.com/safing/portmaster/spn/conf"
)

// tunnelUp holds whether the VPN tunnel is running. Without it, there is nothing
// to route and the SPN would only use battery.
var tunnelUp atomic.Bool

// geoIPSeen stays set, as the databases are briefly missing while an update replaces them.
var geoIPSeen atomic.Bool

func spnWanted(enabled bool) bool {
	return enabled && tunnelUp.Load() && geoIPReady()
}

// geoIPReady returns whether the SPN can locate its hubs. Without GeoIP it finds no home
// hub and suggests a re-init, which does not help.
func geoIPReady() bool {
	if !geoIPSeen.Load() && geoip.AllAvailable() {
		geoIPSeen.Store(true)
	}
	return geoIPSeen.Load()
}

// tunnelDownGrace is how long the tunnel must be down before the SPN is stopped.
// The app briefly stops the tunnel to rebuild it on network changes.
const tunnelDownGrace = 30 * time.Second

var (
	stopTimerLock sync.Mutex
	stopTimer     *time.Timer
)

// SetTunnelUp sets whether the VPN tunnel is running and starts or stops the SPN
// accordingly. It does not change the spn/enable setting.
func SetTunnelUp(up bool) {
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

func applySPNState() {
	if module == nil || !conf.Integrated() || module.instance.IsShuttingDown() {
		return
	}
	if currentSPNWanted() {
		log.Info("spn/access: tunnel is up, starting SPN")
		ensureSPNState(true)
	} else {
		log.Info("spn/access: SPN is disabled, tunnel is down or GeoIP is missing, stopping SPN")
		ensureSPNState(false)
	}
}

var spnApplyLock sync.Mutex

// ensureSPNState starts or stops the SPN group. The given state is ignored in
// favor of the current one, as workers of quick changes may run in any order.
func ensureSPNState(_ bool) {
	group := module.instance.SPNGroup()
	module.mgr.Go("apply SPN state", func(w *mgr.WorkerCtx) error {
		return reconcileSPN(w, currentSPNWanted, group.EnsureStartedWorker, group.EnsureStoppedWorker)
	})
}

func currentSPNWanted() bool {
	return spnWanted(config.GetAsBool("spn/enable", false)())
}

// reconcileSPN starts or stops the SPN and repeats this if the wanted state
// changed in the meantime.
func reconcileSPN(w *mgr.WorkerCtx, wanted func() bool, start, stop func(*mgr.WorkerCtx) error) error {
	spnApplyLock.Lock()
	defer spnApplyLock.Unlock()

	for {
		if w.IsDone() {
			return nil
		}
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
