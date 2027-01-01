//go:build android

package process

import (
	"time"

	"github.com/safing/portmaster/base/log"
)

// CleanProcessStorage cleans the storage from old processes.
// Only processes with connections are active, as apps cannot list processes.
func CleanProcessStorage(activePIDs map[int]struct{}) {
	processesCopy := All()
	threshold := time.Now().Add(-deleteProcessesThreshold).Unix()

	for _, p := range processesCopy {
		switch p.ownerID() {
		case UnidentifiedProcessID, UnsolicitedProcessID, SystemProcessID:
			p.profile.MarkStillActive()
			continue
		}

		if _, active := activePIDs[p.Pid]; active {
			p.profile.MarkStillActive()
			continue
		}

		lastSeen := p.GetLastSeen()
		switch {
		case lastSeen == 0:
			p.SetLastSeen(time.Now().Unix())
		case lastSeen > threshold:
			// Within keep period.
		default:
			p.Delete()
			log.Tracef("process: cleaned %s", p.DatabaseKey())
		}
	}
}
