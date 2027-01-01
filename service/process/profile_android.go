//go:build android

package process

import (
	"os"

	"github.com/safing/portmaster/service/profile"
)

var ownUID = os.Getuid()

// Fixed UIDs of Android, called AIDs in the platform source.
const (
	rootUID             = 0
	androidSystemUID    = 1000
	androidGPSUID       = 1021
	androidDNSUID       = 1051 // Lookups for apps have the UID of the app.
	androidDNSTetherUID = 1052
)

// IsAndroidSystemUID returns whether the UID belongs to a service of Android, except for root.
func IsAndroidSystemUID(uid int) bool {
	switch uid {
	case androidSystemUID, androidDNSUID, androidGPSUID, androidDNSTetherUID:
		return true
	}
	return false
}

func (p *Process) getSpecialProfileID() (specialProfileID string) {
	// Special processes use their PID as UID.
	switch p.UserID {
	case UndefinedProcessID, UnidentifiedProcessID:
		specialProfileID = profile.UnidentifiedProfileID
	case UnsolicitedProcessID:
		specialProfileID = profile.UnsolicitedProfileID
	case rootUID:
		specialProfileID = profile.SystemProfileID
	case ownUID:
		specialProfileID = profile.PortmasterProfileID
	default:
		if IsAndroidSystemUID(p.UserID) {
			specialProfileID = profile.SystemProfileID
		}
	}

	return specialProfileID
}

func (p *Process) hasIdentifiedOwner() bool {
	switch p.UserID {
	case UndefinedProcessID, UnidentifiedProcessID, UnsolicitedProcessID:
		return false
	default:
		return p.UserID >= 0
	}
}

func (p *Process) ownerID() int {
	return p.UserID
}
