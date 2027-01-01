//go:build android

package captain

import "github.com/safing/portmaster/spn/docks"

func homeLinkBytesIn(crane *docks.Crane) uint64 {
	if crane == nil || crane.NetState == nil {
		return 0
	}
	in, _, _, _, _, _ := crane.NetState.GetTrafficStats()
	return in
}

// homeLinkBusy returns whether data was received since bytesBefore was taken. A
// busy mobile link may delay a ping past its timeout although the hub is fine.
func homeLinkBusy(crane *docks.Crane, bytesBefore uint64) bool {
	return homeLinkBytesIn(crane) > bytesBefore
}
