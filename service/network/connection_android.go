//go:build android

package network

import (
	"github.com/safing/portmaster/service/process"
	"github.com/safing/portmaster/spn/access"
)

// bandwidthEnabled skips unsaved connections, as netquery would never remove their data.
func bandwidthEnabled(conn *Connection, _ *access.UserRecord) bool {
	return !skipLocalNetworkSave(conn)
}

func historyFeatureAllowed(*access.UserRecord) bool {
	return true
}

func dnsRequestOwnerUnidentified(conn *Connection) bool {
	return conn.PID < 0 && conn.UID == nil
}

func skipDNSRequestSave(conn *Connection) bool {
	return (conn.PID == process.UndefinedProcessID || conn.PID == process.SystemProcessID) &&
		conn.UID == nil
}

func processContextUID(proc *process.Process) *int {
	if proc.UserID < 0 {
		return nil
	}
	uid := proc.UserID
	return &uid
}
