//go:build android

package firewall

import (
	"github.com/safing/portmaster/service/network"
	"github.com/safing/portmaster/service/profile"
)

func denyDNSForBlockedInternet(conn *network.Connection, p *profile.LayeredProfile) bool {
	if p == nil || !p.BlockScopeInternet() {
		return false
	}
	// Otherwise, the lookup would still leave the device.
	conn.Deny("Internet access blocked", profile.CfgOptionBlockScopeInternetKey)
	return true
}
