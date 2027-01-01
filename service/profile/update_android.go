//go:build android

package profile

import "sync"

// lastRoutingAlgorithm holds the global routing algorithm that was last applied
// to the active layered profiles.
var (
	lastRoutingAlgorithm   string
	lastRoutingAlgorithmMu sync.Mutex
)

// refreshLayeredProfilesForRoutingAlgorithm must not be called with cfgLock held, as
// the firewall takes cfgLock while holding a layered profile lock.
func refreshLayeredProfilesForRoutingAlgorithm() {
	applyRoutingAlgorithm(cfgOptionRoutingAlgorithm())
}

func applyRoutingAlgorithm(next string) {
	lastRoutingAlgorithmMu.Lock()
	if next == lastRoutingAlgorithm {
		lastRoutingAlgorithmMu.Unlock()
		return
	}
	lastRoutingAlgorithm = next
	lastRoutingAlgorithmMu.Unlock()

	for _, active := range getAllActiveProfiles() {
		if active.layeredProfile != nil {
			active.layeredProfile.increaseRevisionCounter(true)
		}
	}
}
