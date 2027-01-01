//go:build android

package routing

import (
	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/intel/geoip"
	"github.com/safing/portmaster/service/mgr"
)

// restartSPNWithGeoIP starts the SPN when the GeoIP databases arrive. Without them no
// home hub is found, so the access module does not start it before.
func (r *Routing) restartSPNWithGeoIP() {
	available := geoip.AllAvailable()
	r.instance.IntelUpdates().EventResourcesUpdated.AddCallback(
		"restart SPN with GeoIP",
		func(w *mgr.WorkerCtx, _ struct{}) (bool, error) {
			if available || !geoip.AllAvailable() {
				return false, nil
			}
			if Current() == TargetSPN && !r.instance.SPNReady() {
				log.Info("routing: GeoIP is now available, starting SPN")
				if err := r.instance.SPNGroup().EnsureStoppedWorker(w); err != nil {
					return false, err
				}
				// The access module starts the SPN again, if it is still wanted.
				r.instance.Config().EventConfigChange.Submit(struct{}{})
			}
			return true, nil
		},
	)
}
