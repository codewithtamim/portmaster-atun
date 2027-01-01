//go:build android

package firewall

import (
	"context"
	"slices"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/base/utils/aconn"
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/network/packet"
	"github.com/safing/portmaster/service/process"
	"github.com/safing/portmaster/service/profile"
)

const androidFirstAppUID = 10000

// pushDeliveryIdentities holds package names and shared user IDs.
var pushDeliveryIdentities = []string{
	"com.google.android.gms",
	"com.google.android.gsf",
	"com.google.uid.shared",
}

// googlePushSigners holds SHA-256 digests, as any app can take an unused package name.
var googlePushSigners = []string{
	"5f2391277b1dbd489000467e4c2fa6af802430080457dce2f618992e9dfb5402", // Play Services
	"7ce83c1b71f3d572fed04c8d40c5cb10ff75e6d87d9df6fbd53f0468c2905053", // Services Framework
}

// exemptWhileLocked exempts push services, as blocking them would silence all other apps.
func exemptWhileLocked(proc *process.Process) bool {
	// Negative IDs mark connections without a known app, which are not exempt.
	if proc.UserID < 0 {
		return false
	}
	if proc.UserID < androidFirstAppUID {
		return true
	}
	if !slices.Contains(pushDeliveryIdentities, proc.ExecName) &&
		!slices.Contains(pushDeliveryIdentities, proc.Path) {
		return false
	}
	info, err := aconn.GetAppInfo(proc.UserID)
	if err != nil {
		return false
	}
	return info.SystemApp || slices.ContainsFunc(googlePushSigners, info.SignedBySameDeveloper)
}

func checkDevicePolicy(ctx context.Context, conn *network.Connection, p *profile.LayeredProfile, pkt packet.Packet) bool {
	if conn.Inbound {
		return false
	}
	proc := conn.Process()
	if proc == nil {
		return false
	}

	// Let the user sign in to captive portals.
	if conn.Entity != nil && checkConnectivityDomain(ctx, conn, p, pkt) {
		return true
	}

	state := aconn.CurrentDeviceState()
	// Metered Wi-Fi, such as a hotspot, counts as mobile.
	onMobile := state.Metered || state.Cellular
	onWifi := state.Wifi && !onMobile
	switch {
	case state.Locked && p.BlockOnLock() && !exemptWhileLocked(proc):
		log.Tracer(ctx).Infof("filter: blocking %s while the phone is locked", conn)
		conn.Block("blocked while the phone is locked", profile.CfgOptionBlockOnLockKey)
		return true
	case onMobile && p.BlockOnMobile():
		log.Tracer(ctx).Infof("filter: blocking %s on mobile data", conn)
		conn.Block("blocked on mobile data", profile.CfgOptionBlockOnMobileKey)
		return true
	case onWifi && p.BlockOnWifi():
		log.Tracer(ctx).Infof("filter: blocking %s on Wi-Fi", conn)
		conn.Block("blocked on Wi-Fi", profile.CfgOptionBlockOnWifiKey)
		return true
	default:
		return false
	}
}
