//go:build android

package firewall

import (
	"github.com/safing/portmaster/service/compat"
	"github.com/safing/portmaster/service/network"
)

func reportUnblockedSecureDNS(conn *network.Connection) {
	if conn.Inbound || conn.Type == network.DNSRequest {
		return
	}
	proc := conn.Process()
	// Skip the system: Android's Private DNS has its own warning.
	if proc == nil || proc.UserID < androidFirstAppUID || proc.IsSystemResolver() {
		return
	}
	if conn.Entity.Port == 853 || conn.Entity.MatchLists(resolverFilterLists) {
		compat.ReportSecureDNSSkipped(proc)
	}
}
