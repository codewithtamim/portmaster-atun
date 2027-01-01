//go:build android

package netenv

import (
	"sync"
	"time"

	"github.com/safing/portmaster/base/utils/anotif"
)

// getDynamicStatusTrigger checks rarely on limited networks and behind portals,
// as every check wakes the radio.
func getDynamicStatusTrigger() <-chan time.Time {
	switch GetOnlineStatus() {
	case StatusOffline:
		// Network changes reported by Android do not trigger a check.
		return time.After(10 * time.Second)
	case StatusLimited:
		return time.After(30 * time.Second)
	case StatusPortal, StatusSemiOnline:
		return time.After(60 * time.Second)
	case StatusOnline:
		// Don't check until resolver reports problems.
		return nil
	case StatusUnknown:
		fallthrough
	default:
		return time.After(5 * time.Minute)
	}
}

// DNSCheckFailedEventID is the event sent to the app while only the failed dns check makes the device offline.
// Resolvers are not marked as failing while offline, so the app would not notice an unreachable DNS server.
const DNSCheckFailedEventID = "netenv:dns-check-failed"

func platformOnlineStatusUpdated(status OnlineStatus, dnsCheckFailed bool) {
	if status == StatusOffline && dnsCheckFailed {
		anotif.Deliver(DNSCheckFailedEventID, "DNS check failed", "The DNS check failed.")
		return
	}
	if anotif.AlreadyDelivered(DNSCheckFailedEventID) {
		anotif.Retract(DNSCheckFailedEventID)
	}
}

// notificationLock guards the online status notification, as captive portals are reported from another thread.
type notificationLock = sync.Mutex
