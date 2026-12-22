//go:build !android

package network

import (
	"github.com/safing/portmaster/service/process"
	"github.com/safing/portmaster/spn/access"
	"github.com/safing/portmaster/spn/access/account"
)

func bandwidthEnabled(_ *Connection, user *access.UserRecord) bool {
	return user.MayUse(account.FeatureBWVis)
}

func historyFeatureAllowed(user *access.UserRecord) bool {
	return user.MayUse(account.FeatureHistory)
}

func dnsRequestOwnerUnidentified(conn *Connection) bool {
	return conn.PID < 0
}

func skipDNSRequestSave(conn *Connection) bool {
	return conn.PID == process.UndefinedProcessID || conn.PID == process.SystemProcessID
}

func processContextUID(*process.Process) *int {
	return nil
}
