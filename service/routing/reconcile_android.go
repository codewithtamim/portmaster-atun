//go:build android

package routing

import (
	"sync"

	"github.com/safing/portmaster/base/config"
	"github.com/safing/portmaster/base/log"
)

var (
	reconcileLock sync.Mutex
	seeded        bool
	lastTarget    Target
	lastSPN       bool
)

// reconcile syncs the target with spn/enable, which spn/access also changes on its own.
func (r *Routing) reconcile() {
	reconcileLock.Lock()
	defer reconcileLock.Unlock()

	target := Current()
	spnNow := config.GetAsBool(cfgOptionEnableSPNKey, false)()

	if !seeded {
		seeded = true
		lastTarget, lastSPN = target, spnNow
		r.applySPN(target, spnNow)
		r.EventTargetChanged.Submit(target)
		return
	}

	switch {
	case target != lastTarget:
		lastTarget = target
		r.applySPN(target, spnNow)
		log.Infof("routing: target is now %s", target)
		r.EventTargetChanged.Submit(target)

	case spnNow != lastSPN:
		lastSPN = spnNow
		adopted := TargetDirect
		if spnNow {
			adopted = TargetSPN
		}
		if adopted == target {
			return
		}
		if err := config.SetConfigOption(CfgOptionTargetKey, string(adopted)); err != nil {
			log.Warningf("routing: failed to adopt external spn/enable change: %s", err)
			return
		}
		lastTarget = adopted
		log.Infof("routing: adopted external spn/enable change, target is now %s", adopted)
		r.EventTargetChanged.Submit(adopted)
	}
}

func (r *Routing) applySPN(target Target, spnNow bool) {
	want := target == TargetSPN
	if want == spnNow {
		lastSPN = spnNow
		return
	}
	if err := config.SetConfigOption(cfgOptionEnableSPNKey, want); err != nil {
		log.Warningf("routing: failed to set spn/enable to %v: %s", want, err)
		return
	}
	lastSPN = want
}
